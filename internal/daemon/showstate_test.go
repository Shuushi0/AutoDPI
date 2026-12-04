//go:build !windows

package daemon

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/i18n"
	"github.com/Shuushi0/AutoDPI/internal/ipc"
)

// shownOrReal is what status reports as the state (statusIn).
func shownOrReal(d *Daemon) (state, detail string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if s, why := d.shownNow(i18n.T); s != "" {
		return s, why
	}
	return d.state, d.detail
}

// "Try the states": status reports the chosen state for a while, the hook
// hears it (an error brings a hidden icon back) and then the real one again.
func TestShowStateForAWhile(t *testing.T) {
	old := showStateFor
	showStateFor = 150 * time.Millisecond
	defer func() { showStateFor = old }()

	var mu sync.Mutex
	var heard []string
	d, _ := rig(t, Options{OnState: func(s string) { mu.Lock(); heard = append(heard, s); mu.Unlock() }})
	real, _ := shownOrReal(d)

	if _, err := call(t, d, ipc.Request{Cmd: "maint", Action: "show-state", State: "unreachable"}); err == nil {
		t.Fatal("unreachable was shown; the service cannot show that")
	}
	if _, err := call(t, d, ipc.Request{Cmd: "maint", Action: "show-state", State: "error"}); err != nil {
		t.Fatal(err)
	}
	if st, why := shownOrReal(d); st != "error" || why == "" {
		t.Fatalf("during the test: %q %q", st, why)
	}
	time.Sleep(300 * time.Millisecond)
	if st, _ := shownOrReal(d); st != real {
		t.Fatalf("after the test: %q, want the real %q", st, real)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(heard, []string{"error", real}) {
		t.Fatalf("the hook heard %v, want [error %s]", heard, real)
	}
}

// A second test replaces the first; the first one's end does not cut it short.
func TestShowStateAgainReplaces(t *testing.T) {
	old := showStateFor
	showStateFor = 200 * time.Millisecond
	defer func() { showStateFor = old }()
	d, _ := rig(t, Options{})
	if _, err := call(t, d, ipc.Request{Cmd: "maint", Action: "show-state", State: "paused"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(120 * time.Millisecond)
	if _, err := call(t, d, ipc.Request{Cmd: "maint", Action: "show-state", State: "offline"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(120 * time.Millisecond) // past the first one's end
	if st, _ := shownOrReal(d); st != "offline" {
		t.Fatalf("the first test's end cut the second short: %q", st)
	}
}
