//go:build !windows

package daemon

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/dohtest"
	"github.com/Shuushi0/AutoDPI/internal/netx"
)

func slowResolver(t *testing.T, delay time.Duration) *netx.DoH {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
		dohtest.A(w, r, "192.0.2.7")
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	d := netx.NewDoHServers(&netx.Dialer{}, []string{"127.0.0.1"})
	tr := d.Client.Transport.(*http.Transport)
	tr.TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	d.Bases = []string{srv.URL}
	return d
}

// A line whose resolver answers in 6 s engages by the second check (8 s).
// It did not: the transport's 5 s ResponseHeaderTimeout ended every
// request first.
func TestASlowLineEngagesByTheSecondCheck(t *testing.T) {
	if testing.Short() {
		t.Skip("real time")
	}
	d, _ := rig(t, Options{})
	d.doh = slowResolver(t, 6*time.Second)
	d.sys.healthy = func(ctx context.Context) error {
		// d.healthy's DoH half; the observer half needs a SOCKS relay.
		wait := d.checkWait()
		cctx, cancel := context.WithTimeout(ctx, 4*wait+2*time.Second)
		defer cancel()
		if _, err := d.doh.LookupIPv4Within(cctx, "example.com", wait); err != nil {
			return lineDown{err}
		}
		return nil
	}
	for i := 0; i < 3 && !d.running(); i++ {
		d.standbyAt = time.Time{}
		t0 := time.Now()
		pass(t, d)
		s, det := state(d)
		t.Logf("pass %d wait=%v took %v: %s %s", i+1, min(time.Duration(i+1)*4*time.Second, 12*time.Second), time.Since(t0).Round(100*time.Millisecond), s, det)
	}
	if !d.running() {
		t.Fatal("a line that answers in 6 s never engaged after waits of 4, 8, 12 s")
	}
}

// A line that is only slow (6 s, 10 s) keeps the capture; one that does not
// answer (13 s, never) loses it after the third failed check.
func TestASlowLineKeepsTheCaptureADeadOneDoesNot(t *testing.T) {
	for _, c := range []struct {
		lat      time.Duration
		failOpen bool
	}{{6 * time.Second, false}, {10 * time.Second, false}, {13 * time.Second, true}, {time.Hour, true}} {
		d, _ := rig(t, Options{})
		lat := c.lat
		d.sys.healthy = func(context.Context) error {
			if lat >= d.checkWait() {
				return lineDown{errors.New("DoH (all resolvers): timeout")}
			}
			return nil
		}
		var seq []string
		for i := 0; i < 6 && !d.running(); i++ { // pre-engage checks
			d.standbyAt = time.Time{}
			pass(t, d)
		}
		if !d.running() {
			if c.failOpen {
				continue // a dead line does not engage at all
			}
			t.Fatalf("lat %v: never engaged", lat)
		}
		released := false
		for i := 0; i < 12; i++ {
			if !d.badSince.IsZero() {
				d.badSince = d.badSince.Add(-31 * time.Second) // 30 s health period
			}
			pass(t, d)
			s, _ := state(d)
			seq = append(seq, fmt.Sprintf("%d/%s", d.badChecks, s))
			if !d.running() {
				released = true
				break
			}
		}
		t.Logf("lat %v: %v", lat, seq)
		if released != c.failOpen {
			t.Errorf("lat %v: released=%v, want %v", lat, released, c.failOpen)
		}
	}
}

// On a slow line every other check fails (the wait drops back to 4 s after a
// pass), so status says "internet connection is not answering" for half of
// each minute although the line works.
func TestSlowLineFlapsHealthLine(t *testing.T) {
	english(t)
	d, _ := rig(t, Options{})
	lat := 6 * time.Second
	d.sys.healthy = func(context.Context) error {
		if lat >= d.checkWait() {
			return lineDown{errors.New("DoH (all resolvers): timeout")}
		}
		return nil
	}
	for i := 0; i < 4 && !d.running(); i++ {
		d.standbyAt = time.Time{}
		pass(t, d)
	}
	for i := 0; i < 3; i++ {
		pass(t, d)
	}
	var down int
	for i := 0; i < 6; i++ {
		pass(t, d)
		if healthLineOf(d) != "" {
			down++
		}
	}
	if down > 0 {
		t.Errorf("working 6 s line: %d of 6 checks left a 'not answering' line in status", down)
	}
}

// A line that dies after engaging lets the capture go within two minutes,
// with two resolvers or four: each check lasts servers*wait (DoH tries each
// server for wait), on a simulated clock, 30 s from the start of the last.
func TestADeadLineIsLetGoWithinTwoMinutes(t *testing.T) {
	for _, servers := range []int{2, 4} {
		d, f := rig(t, Options{})
		dead := false
		d.sys.healthy = func(context.Context) error {
			if dead {
				return lineDown{errors.New("timeout")}
			}
			return nil
		}
		engage(t, d, f)
		for i := 0; i < 2; i++ {
			pass(t, d)
		}
		dead = true
		now := time.Duration(0) // simulated
		var lastStart time.Duration
		var badSinceSim time.Duration
		for i := 0; i < 10 && d.running(); i++ {
			if i > 0 {
				now = max(now, lastStart+healthEvery)
			}
			lastStart = now
			wait := d.checkWait()
			dur := time.Duration(servers) * wait
			before := d.badChecks
			// The 90 s rule, on the simulated clock.
			now += dur
			if before == 0 {
				badSinceSim = now
			}
			if !d.badSince.IsZero() {
				d.badSince = time.Now().Add(-(now - badSinceSim))
			}
			d.lastHealth = time.Time{}
			d.reconcile(context.Background())
			t.Logf("servers=%d check %d wait=%v ends t=%v bad=%d running=%v", servers, i+1, wait, now, d.badChecks, d.running())
		}
		if d.running() || now > 2*time.Minute {
			t.Errorf("servers=%d: the capture was still held at %v (running %v)", servers, now, d.running())
		}
	}
}
