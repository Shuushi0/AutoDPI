package service

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/paths"
)

// A hidden icon (or a menu bar app the user quit) says nothing when AutoDPI
// runs into an error. The service is the one that is always there: when an
// error has lasted a while it starts the app in the user's session with
// --problem. The app shows its icon, and quits again by itself once the
// error is over. Nothing runs for this while all is well: the state change
// into an error sets one timer, and leaving the error stops it.

// troubleAfter is how long an error must last: one that is over in a few
// seconds is no reason to put an icon on the screen. troubleRetry is when
// the icon is tried again while the error lasts, if nobody was there to
// show it to (the sign-in screen, another user's session).
const (
	troubleAfter = 10 * time.Second
	troubleRetry = 30 * time.Second
)

// troubleOver reports whether a state ends an error. Not "starting": the
// service passes through it on every new attempt while the error lasts.
func troubleOver(state string) bool {
	return state != "error" && state != "starting"
}

var errNoApp = errors.New("no menu bar or tray app to show")

type trouble struct {
	after, retry time.Duration
	fire         func() error // nil when the icon is up

	mu    sync.Mutex
	timer *time.Timer // set for the current error; nil when there is none
	gen   uint64      // counts the timers: one fires only while it is the current
}

// note hears a state change. The timer stays set for as long as the error
// lasts, so one error calls the icon up once.
func (t *trouble) note(state string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if troubleOver(state) {
		if t.timer != nil {
			t.timer.Stop()
			t.timer = nil
			t.gen++
		}
		return
	}
	if t.timer != nil || state != "error" {
		return
	}
	t.arm(t.after)
}

// arm sets the timer; t.mu is held. When the icon could not be shown it
// tries again while the same error lasts.
func (t *trouble) arm(wait time.Duration) {
	t.gen++
	gen := t.gen
	t.timer = time.AfterFunc(wait, func() {
		t.mu.Lock()
		current := t.gen == gen // not stopped meanwhile by the error ending
		t.mu.Unlock()
		if !current || t.fire() == nil {
			return
		}
		t.mu.Lock()
		if t.gen == gen {
			t.arm(t.retry)
		}
		t.mu.Unlock()
	})
}

func (t *trouble) stop() { t.note("") }

// IconOnTrouble returns the hook for the daemon's state changes, which
// brings the icon back while AutoDPI is in an error, until ctx ends. nil for
// a service that is not the installed one. Whether there is an app to show
// is looked at when it is needed, not at start: on a first install the
// service starts before the tray program (or the app) is put in place.
func IconOnTrouble(ctx context.Context, p paths.Set, log *slog.Logger) func(string) {
	if !p.System {
		return nil
	}
	var said string // the last failure logged: a retry every 30 s logs only a new reason
	t := &trouble{after: troubleAfter, retry: troubleRetry, fire: func() error {
		if ctx.Err() != nil {
			return nil
		}
		var err error
		if canShowIcon(p) {
			err = showIcon(p)
		} else {
			err = errNoApp
		}
		switch {
		case err == nil:
			log.Info("in error for a while: the icon was brought back")
			said = ""
		case err.Error() != said:
			log.Info("the icon could not be brought back; trying again while the error lasts", "err", err)
			said = err.Error()
		}
		return err
	}}
	context.AfterFunc(ctx, t.stop)
	return t.note
}
