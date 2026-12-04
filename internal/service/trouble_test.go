package service

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func newTestTrouble(fire func() error) *trouble {
	return &trouble{after: 60 * time.Millisecond, retry: 60 * time.Millisecond, fire: fire}
}

// The icon is called up once per error, only for one that lasts, and not
// at all once the error is over in time.
func TestTroubleCallsTheIconOncePerLastingError(t *testing.T) {
	var fired atomic.Int32
	tr := newTestTrouble(func() error { fired.Add(1); return nil })

	tr.note("error")
	time.Sleep(20 * time.Millisecond)
	tr.note("active") // over in time
	time.Sleep(100 * time.Millisecond)
	if n := fired.Load(); n != 0 {
		t.Fatalf("a short error called the icon up %d times", n)
	}

	tr.note("error")
	time.Sleep(30 * time.Millisecond)
	tr.note("error") // the same error, reported again
	time.Sleep(150 * time.Millisecond)
	if n := fired.Load(); n != 1 {
		t.Fatalf("a lasting error called the icon up %d times, want 1", n)
	}

	tr.note("active")
	tr.note("error") // a new error
	time.Sleep(150 * time.Millisecond)
	if n := fired.Load(); n != 2 {
		t.Fatalf("a new lasting error: %d calls, want 2", n)
	}

	tr.note("active")
	tr.note("error")
	tr.stop() // the service is stopping
	time.Sleep(150 * time.Millisecond)
	if n := fired.Load(); n != 2 {
		t.Fatalf("called up after the service stopped: %d", n)
	}
}

// The service tries again through "starting" on every attempt: that is
// the same error, not a new one: the icon must not come and go each time.
func TestTroubleStartingIsTheSameError(t *testing.T) {
	var fired atomic.Int32
	tr := newTestTrouble(func() error { fired.Add(1); return nil })
	tr.note("error")
	time.Sleep(20 * time.Millisecond)
	tr.note("starting")
	time.Sleep(20 * time.Millisecond)
	tr.note("error")
	time.Sleep(100 * time.Millisecond)
	if n := fired.Load(); n != 1 {
		t.Fatalf("an error with attempts in between: %d calls, want 1", n)
	}
	for range 3 { // more attempts while the icon is up
		tr.note("starting")
		tr.note("error")
	}
	time.Sleep(150 * time.Millisecond)
	if n := fired.Load(); n != 1 {
		t.Fatalf("the attempts called the icon up again: %d", n)
	}
	tr.note("starting") // a start with no error before it is no error
	tr.stop()
	tr.note("starting")
	time.Sleep(100 * time.Millisecond)
	if n := fired.Load(); n != 1 {
		t.Fatalf("starting alone called the icon up: %d", n)
	}
}

// Nobody to show it to (the sign-in screen): tried again while the error
// lasts, and no more once it is over.
func TestTroubleTriesAgainWhenNobodyIsThere(t *testing.T) {
	var tries atomic.Int32
	tr := newTestTrouble(func() error {
		if tries.Add(1) < 3 {
			return errors.New("nobody is logged in")
		}
		return nil
	})
	tr.note("error")
	time.Sleep(250 * time.Millisecond)
	if n := tries.Load(); n != 3 {
		t.Fatalf("%d tries, want 3 (two failed, then shown)", n)
	}
	time.Sleep(150 * time.Millisecond)
	if n := tries.Load(); n != 3 {
		t.Fatalf("tried again after it was shown: %d", n)
	}

	tries.Store(-100) // fails from now on
	tr.note("active")
	tr.note("error")
	time.Sleep(100 * time.Millisecond)
	tr.note("active")
	got := tries.Load()
	time.Sleep(200 * time.Millisecond)
	if n := tries.Load(); n != got {
		t.Fatalf("kept trying after the error was over: %d → %d", got, n)
	}
}
