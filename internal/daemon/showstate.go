package daemon

import (
	"fmt"
	"slices"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/ipc"
)

// "Try the states" on the settings page: the service reports a state of the
// user's choice for a while, so the icon, the window and the page can be
// seen in it, and an error brings a hidden icon back as a real one would.
// Only what status says changes; the capture and the traffic go on as they
// are.

// showStateFor is how long a shown state lasts (a variable for the tests).
var showStateFor = 20 * time.Second

// ShowableStates are the states a test can show. "unreachable" is not one:
// it is the service not answering, which the service cannot show.
var ShowableStates = []string{StateActive, StateStarting, StateStandby, StatePaused, StateOffline, StateError}

func (d *Daemon) showState(r ipc.Request) (any, error) {
	if !slices.Contains(ShowableStates, r.State) {
		return nil, fmt.Errorf(r.T("gösterilemeyen durum %q (olanlar: %v)", "cannot show the state %q (have %v)"), r.State, ShowableStates)
	}
	d.mu.Lock()
	if d.shownEnd != nil {
		d.shownEnd.Stop()
	}
	d.shownGen++
	gen := d.shownGen
	d.shown, d.shownUntil = r.State, time.Now().Add(showStateFor)
	d.shownEnd = time.AfterFunc(showStateFor, func() { d.endShow(gen) })
	d.mu.Unlock()
	d.logOnly("show-state", r.State, "a test, for "+showStateFor.String())
	if d.opt.OnState != nil {
		d.opt.OnState(r.State)
	}
	return map[string]any{"state": r.State, "seconds": int(showStateFor / time.Second)}, nil
}

// endShow ends the test numbered gen (not a later one) and tells the hook
// the real state again.
func (d *Daemon) endShow(gen uint64) {
	d.mu.Lock()
	if d.shownGen != gen || d.shown == "" {
		d.mu.Unlock()
		return
	}
	d.shown, d.shownEnd = "", nil
	real := d.state
	d.mu.Unlock()
	if d.opt.OnState != nil {
		d.opt.OnState(real)
	}
}

// shownNow is the test's state and what status says of it, "" when no test
// runs; d.mu is held.
func (d *Daemon) shownNow(T func(tr, en string) string) (state, detail string) {
	if d.shown == "" {
		return "", ""
	}
	left := max(int(time.Until(d.shownUntil).Round(time.Second)/time.Second), 1)
	return d.shown, fmt.Sprintf(T("deneme: gerçek durum değil, %d sn içinde biter", "a test, not the real state; ends in %d s"), left)
}
