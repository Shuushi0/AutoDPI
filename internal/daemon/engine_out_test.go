//go:build !windows

package daemon

import (
	"github.com/Shuushi0/AutoDPI/internal/i18n"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/singbox"
	"github.com/Shuushi0/AutoDPI/internal/store"
)

// One crash is over with the restart a second later and moves nothing. An
// engine that is not there, or falls over at every start, loses its sites
// after engineOutAfter, and gets them back only once it has run for
// engineBackAfter without a break.
func TestEngineWatch(t *testing.T) {
	t0 := time.Date(2026, 11, 28, 16, 0, 0, 0, time.UTC)
	at := func(s float64) time.Time { return t0.Add(time.Duration(s * float64(time.Second))) }

	var w engineWatch
	if w.notRunning(at(0)) {
		t.Fatal("out at the first crash")
	}
	// Restarted at 1 s and running since.
	if w.running(at(5), at(1)) {
		t.Fatal("back after four seconds")
	}
	if !w.running(at(31.5), at(1)) {
		t.Fatal("not back after thirty seconds running")
	}
	// It ran well: a crash much later starts counting afresh.
	if w.notRunning(at(3600)) {
		t.Fatal("out at a crash an hour later")
	}

	// Falls over at every start: 1, 2, 4, 8 seconds apart.
	w = engineWatch{}
	for _, s := range []float64{0, 1, 3, 7} {
		if w.notRunning(at(s)) {
			t.Fatalf("out after %v s", s)
		}
		if w.running(at(s+0.5), at(s)) { // it ran for half a second
			t.Fatalf("back after half a second running (at %v s)", s)
		}
	}
	if !w.notRunning(at(15)) {
		t.Fatal("still not out after fifteen seconds of falling over")
	}
	if !w.notRunning(at(16)) {
		t.Fatal("out, then not")
	}
}

// With ciadpi out its sites are written to no engine's list (they go the
// unlisted way, through the observer), the other engines keep theirs, and
// status says why. Back, the list is as before.
func TestCiadpiOutTakesItsSitesOffTheList(t *testing.T) {
	english(t)
	d, f := rig(t, Options{})
	key := f.get().net.Key
	pass(t, d)
	pass(t, d)
	if st, _ := state(d); st != StateActive {
		t.Fatalf("state %s", st)
	}
	for site, eng := range map[string]string{"one-site.com": "tlsrec", "two-site.net": "ciadpi", "three-site.org": "ciadpi"} {
		if _, err := d.st.Add(key, store.Entry{Domain: site, Engine: eng, Source: "manual"}); err != nil {
			t.Fatal(err)
		}
	}
	set := func(engine string) string {
		b, err := os.ReadFile(singbox.RuleSetPath(d.p.Run, engine))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	d.applyList()
	if !strings.Contains(set("ciadpi"), "two-site.net") || !strings.Contains(set("tlsrec"), "one-site.com") {
		t.Fatalf("lists before:\nciadpi %s\ntlsrec %s", set("ciadpi"), set("tlsrec"))
	}
	line := func() string {
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.engineLine(i18n.T)
	}
	if l := line(); l != "" {
		t.Fatalf("says %q with ciadpi running", l)
	}

	d.setCiadpiOut(true)
	if c := set("ciadpi"); strings.Contains(c, "two-site.net") || strings.Contains(c, "three-site.org") {
		t.Fatalf("ciadpi's list still has its sites:\n%s", c)
	}
	for _, e := range []string{"tlsrec"} {
		if c := set(e); strings.Contains(c, "two-site.net") || strings.Contains(c, "three-site.org") {
			t.Fatalf("ciadpi's sites were handed to %s:\n%s", e, c)
		}
	}
	if !strings.Contains(set("tlsrec"), "one-site.com") {
		t.Fatalf("tlsrec lost its own site:\n%s", set("tlsrec"))
	}
	if l := line(); !strings.Contains(l, "ciadpi is not running") {
		t.Fatalf("status line %q", l)
	}
	// The store still knows which engine opened them.
	for _, e := range d.st.List(key) {
		if e.Domain == "two-site.net" && e.Engine != "ciadpi" {
			t.Fatalf("the entry changed: %+v", e)
		}
	}

	d.setCiadpiOut(false)
	if !strings.Contains(set("ciadpi"), "two-site.net") || !strings.Contains(set("ciadpi"), "three-site.org") {
		t.Fatalf("ciadpi's sites did not return:\n%s", set("ciadpi"))
	}
	if l := line(); l != "" {
		t.Fatalf("says %q with ciadpi back", l)
	}
}
