//go:build !windows

package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/audit"
	"github.com/Shuushi0/AutoDPI/internal/i18n"
	"github.com/Shuushi0/AutoDPI/internal/observer"
)

func english(t *testing.T) {
	t.Helper()
	t.Setenv("AUTODPI_LANG", "en")
	i18n.Reload()
	t.Cleanup(i18n.Reload)
}

func healthLineOf(d *Daemon) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.healthLine(i18n.T)
}

// While the capture is up and nothing opens, "active" alone reads as AutoDPI
// having broken the internet (2026-11-28: a phone's line gave no answer for
// two and a half minutes, the apps showed "Active" throughout). Status says
// which side does not answer: the connection, when the requests that go
// around the capture fail too, or the capture.
func TestStatusSaysWhichSideDoesNotAnswer(t *testing.T) {
	english(t)
	d, f := rig(t, Options{})
	d.obs = observer.New(observer.Options{})
	t.Cleanup(func() { d.obs.Close() })
	pass(t, d)
	pass(t, d)
	if st, _ := state(d); st != StateActive || !d.verified {
		t.Fatalf("state %s, verified %v", st, d.verified)
	}
	if l := healthLineOf(d); l != "" {
		t.Fatalf("healthy capture says %q", l)
	}

	// Every resolver silent on the physical interface: the line.
	f.set(func(f *fakeSys) { f.healthErr = lineDown{errors.New("DoH (all resolvers): timeout")} })
	pass(t, d)
	if l := healthLineOf(d); !strings.Contains(l, "internet connection is not answering") {
		t.Fatalf("line down: %q", l)
	}
	if st, _ := state(d); st != StateActive {
		t.Fatalf("one failed check changed the state to %s", st)
	}
	if got := d.status().Detail; !strings.Contains(got, "internet connection is not answering") {
		t.Fatalf("status detail %q", got)
	}

	// The resolvers answer, the path through the capture does not.
	f.set(func(f *fakeSys) { f.healthErr, f.capErr = nil, errors.New("TLS through the capture: reset") })
	pass(t, d)
	if l := healthLineOf(d); !strings.Contains(l, "not getting through the tunnel") {
		t.Fatalf("capture down: %q", l)
	}

	// A wrapped line failure is still the line.
	f.set(func(f *fakeSys) {
		f.healthErr, f.capErr = fmt.Errorf("check: %w", lineDown{errors.New("DoH (all resolvers): reset")}), nil
	})
	pass(t, d)
	if l := healthLineOf(d); !strings.Contains(l, "internet connection") {
		t.Fatalf("wrapped: %q", l)
	}

	// It passes again: nothing to say.
	f.set(func(f *fakeSys) { f.healthErr = nil })
	pass(t, d)
	if l := healthLineOf(d); l != "" {
		t.Fatalf("after a passing check: %q", l)
	}
	if got := d.status().Detail; got != "" {
		t.Fatalf("status detail %q after a passing check", got)
	}
}

// The line is about the capture that is up. Once the capture is released, or
// nothing has re-checked for longer than a failure stays current, the state's
// own detail is all there is to say.
func TestHealthLineOnlyWhileActiveAndCurrent(t *testing.T) {
	english(t)
	d, _ := rig(t, Options{})
	pass(t, d)
	pass(t, d)
	d.recordHealth(lineDown{errors.New("down")})
	if healthLineOf(d) == "" {
		t.Fatal("no line for a failure just now")
	}

	d.mu.Lock()
	d.badAt = time.Now().Add(-healthStale - time.Second)
	d.mu.Unlock()
	if l := healthLineOf(d); l != "" {
		t.Fatalf("stale failure still says %q", l)
	}

	d.recordHealth(lineDown{errors.New("down")})
	for _, st := range []string{StateStandby, StateOffline, StatePaused, StateStarting, StateError} {
		d.mu.Lock()
		d.state = st
		d.mu.Unlock()
		if l := healthLineOf(d); l != "" {
			t.Fatalf("state %s says %q", st, l)
		}
	}
}

func TestHealthLineIsTurkishToo(t *testing.T) {
	t.Setenv("AUTODPI_LANG", "tr")
	i18n.Reload()
	t.Cleanup(i18n.Reload)
	d, _ := rig(t, Options{})
	pass(t, d)
	pass(t, d)
	d.recordHealth(lineDown{errors.New("down")})
	if l := healthLineOf(d); !strings.Contains(l, "internet bağlantısı yanıt vermiyor") {
		t.Fatalf("%q", l)
	}
	d.recordHealth(errors.New("TLS through the capture: reset"))
	if l := healthLineOf(d); !strings.Contains(l, "tünelden geçmiyor") {
		t.Fatalf("%q", l)
	}
}

// A connection that stops answering does so in the middle of a health period:
// the flows carried before it must not stand in for the probe when more flows
// arrived and went nowhere. (Measured: flows failing from 15:17:06, the check
// at 15:17:32 skipped, the first failed check logged at 15:18:18.)
func TestLostFlowsTakeTheShortcutAway(t *testing.T) {
	d, f := rig(t, Options{})
	var carried, arrived, probes atomic.Int64
	d.sys.flows = carried.Load
	d.sys.arrived = arrived.Load
	d.sys.healthy = func(context.Context) error {
		probes.Add(1)
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.healthErr
	}
	pass(t, d)
	pass(t, d)
	if !d.verified {
		t.Fatal("capture not verified")
	}
	base := probes.Load()

	// Ordinary traffic: everything that arrives is carried, a flow or two
	// still under way. No probing.
	for i := 0; i < 4; i++ {
		carried.Add(10)
		arrived.Add(11)
		pass(t, d)
	}
	if n := probes.Load() - base; n != 0 {
		t.Fatalf("probed %d times while traffic flowed", n)
	}

	// One host that never opens among the traffic changes nothing.
	carried.Add(5)
	arrived.Add(7)
	pass(t, d)
	if n := probes.Load() - base; n != 0 {
		t.Fatalf("two lost flows among five carried: probed %d times", n)
	}

	// The line goes quiet four seconds into the period: two flows carried
	// before it, twenty arrived after it and went nowhere.
	f.set(func(f *fakeSys) { f.healthErr = lineDown{errors.New("DoH (all resolvers): timeout")} })
	carried.Add(2)
	arrived.Add(22)
	pass(t, d)
	if n := probes.Load() - base; n != 1 {
		t.Fatalf("flows going nowhere: %d probes, want 1", n)
	}
	if d.badChecks != 1 {
		t.Fatalf("badChecks=%d, want 1", d.badChecks)
	}

	// Many flows under way at once, as many carried: still traffic.
	f.set(func(f *fakeSys) { f.healthErr = nil })
	pass(t, d) // passes, counters taken afresh
	base = probes.Load()
	carried.Add(20)
	arrived.Add(40)
	pass(t, d)
	if n := probes.Load() - base; n != 0 {
		t.Fatalf("twenty carried, twenty under way: probed %d times", n)
	}
}

// A settings file that could not be read leaves every setting on its default.
// Status says so in every app, not only the log.
func TestStatusSaysTheSettingsFileWasNotUsed(t *testing.T) {
	d, _ := rig(t, Options{})
	if l := d.configLine(i18n.T); l != "" {
		t.Fatalf("a daemon with its settings says %q", l)
	}
	d.opt.ConfigErr = "config.json: invalid character '}' looking for beginning of object key string"
	l := d.configLine(i18n.T)
	if l == "" {
		t.Fatal("nothing said about the settings file")
	}
	if got := statusDetail("", []string{"", l}, nil); got != l {
		t.Fatalf("status detail %q, want %q", got, l)
	}
	if got := statusDetail("waiting", []string{"line down", l}, []audit.Finding{nrptProblem}); got != "waiting · line down · "+l+" · "+nrptProblem.Title {
		t.Fatalf("order: %q", got)
	}
}
