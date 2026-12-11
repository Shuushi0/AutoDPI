//go:build !windows

package daemon

import (
	"context"
	"errors"
	"math/rand"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/ipc"
	"github.com/Shuushi0/AutoDPI/internal/observer"
	"github.com/Shuushi0/AutoDPI/internal/sysdns"
)

// userDNS is what the rig's user has set; whatever happens, it comes back.
var userDNS = []string{"192.168.1.1"}

func eventually(t *testing.T, what string, within time.Duration, ok func() bool) bool {
	t.Helper()
	for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if ok() {
			return true
		}
	}
	t.Errorf("not within %v: %s", within, what)
	return false
}

func quiet(before int) bool { return runtime.NumGoroutine() <= before }

// Pause and resume at random moments, hundreds of times, with checks of any
// length, checks that do not listen, failing checks, and status asked all the
// time. A pause leaves nothing captured and the user's own DNS; a resume
// brings it all back; nothing is left running.
func TestPauseAndResumeAtRandomMoments(t *testing.T) {
	before := runtime.NumGoroutine()
	for seed := range int64(3) {
		d, f := rig(t, Options{})
		d.obs = observer.New(observer.Options{})
		var rmu sync.Mutex
		r := rand.New(rand.NewSource(seed))
		pick := func(n int) int { rmu.Lock(); defer rmu.Unlock(); return r.Intn(n) }
		var failing atomic.Bool
		var passes atomic.Int64
		check := func(ctx context.Context) error {
			wait := time.After(time.Duration(pick(3000)) * time.Microsecond)
			if pick(4) == 0 { // one that does not listen
				<-wait
			} else {
				select {
				case <-wait:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			if failing.Load() && pick(3) == 0 {
				return errors.New("no answer")
			}
			return nil
		}
		d.sys.healthy, d.sys.captureHealthy = check, check
		oldF, oldM := standbyFirst, standbyMost
		standbyFirst, standbyMost = time.Millisecond, 2*time.Millisecond
		ctx, cancel := context.WithCancel(context.Background())
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { // engageLoop, with the wait between checks lifted as in pass
			defer wg.Done()
			for ctx.Err() == nil {
				d.lastHealth = time.Time{}
				d.reconcile(ctx)
				passes.Add(1)
				select {
				case <-d.kick:
				case <-ctx.Done():
				}
			}
		}()
		go func() { // the 3 s tick and the route events, faster; and status
			defer wg.Done()
			for ctx.Err() == nil {
				d.kickReconcile()
				_, _ = d.reply(ctx, ipc.Request{Cmd: "status"})
				time.Sleep(700 * time.Microsecond)
			}
		}()
		do := func(cmd string) {
			if _, err := d.reply(ctx, ipc.Request{Cmd: cmd}); err != nil {
				t.Error(err)
			}
		}
		free := func() bool {
			g := f.get()
			s, _ := state(d)
			return s == StatePaused && !d.running() && g.running == 0 && slices.Equal(g.dns["Wi-Fi"], userDNS) && !d.dns.Holding()
		}
		held := func() bool {
			g := f.get()
			s, _ := state(d)
			return s == StateActive && g.running == 1 && slices.Equal(g.dns["Wi-Fi"], []string{sysdns.Capture})
		}
		for i := range 60 {
			failing.Store(i%4 == 3)
			time.Sleep(time.Duration(pick(5000)) * time.Microsecond)
			do("pause")
			switch pick(3) {
			case 0: // changes their mind at once, and again
				do("resume")
				do("pause")
			case 1: // two windows
				var two sync.WaitGroup
				two.Add(2)
				for range 2 {
					go func() { defer two.Done(); do("pause") }()
				}
				two.Wait()
			}
			// A pass that began between a resume and a pause may still start a
			// capture; the one after it ends that.
			from := passes.Load()
			settled := func() bool { return passes.Load() >= from+2 && free() }
			if !eventually(t, "paused, nothing captured, own DNS", 5*time.Second, settled) {
				s, det := state(d)
				t.Fatalf("seed %d round %d: %s %q %+v", seed, i, s, det, f.get().dns)
			}
			for range 10 { // and it stays so
				time.Sleep(300 * time.Microsecond)
				if !free() {
					st, det := state(d)
					t.Fatalf("seed %d round %d: captured again while paused: %s %q %+v", seed, i, st, det, f.get().dns)
				}
			}
			do("resume")
			failing.Store(false)
			if i%3 == 0 {
				if !eventually(t, "active again", 5*time.Second, held) {
					s, det := state(d)
					t.Fatalf("seed %d round %d: %s %q %+v", seed, i, s, det, f.get().dns)
				}
			}
		}
		// Stopped at a random moment, half the time while paused.
		if seed%2 == 0 {
			do("pause")
		}
		time.Sleep(time.Duration(pick(3000)) * time.Microsecond)
		cancel()
		wg.Wait()
		d.stopSingBox() // as Run does
		d.releaseDNS()
		d.obs.Close()
		standbyFirst, standbyMost = oldF, oldM
		if g := f.get(); g.running != 0 || !slices.Equal(g.dns["Wi-Fi"], userDNS) || d.dns.Holding() {
			t.Fatalf("seed %d after the stop: %d running, %v", seed, g.running, g.dns)
		}
	}
	if !eventually(t, "no goroutine left", 5*time.Second, func() bool { return quiet(before) }) {
		b := make([]byte, 1<<16)
		t.Logf("%d, %d before\n%s", runtime.NumGoroutine(), before, b[:runtime.Stack(b, true)])
	}
}

// The check ends in the very moment of the pause, its result being good: the
// capture it starts does not survive the next pass, and no failure is noted.
func TestACheckEndingWithThePause(t *testing.T) {
	for i := range 120 {
		d, f := rig(t, Options{})
		if i%2 == 0 {
			engage(t, d, f)
		}
		in := make(chan struct{})
		var once sync.Once
		d.sys.healthy = func(context.Context) error {
			once.Do(func() { close(in) })
			return nil
		}
		d.lastHealth, d.lastProbe, d.verified = time.Time{}, time.Time{}, false
		done := make(chan struct{})
		go func() { d.reconcile(context.Background()); close(done) }()
		<-in
		for range i % 7 {
			runtime.Gosched()
		}
		if _, err := d.reply(context.Background(), ipc.Request{Cmd: "pause"}); err != nil {
			t.Fatal(err)
		}
		<-done
		if len(d.kick) != 1 {
			t.Fatal("nothing wakes the loop for the pause")
		}
		if d.badChecks != 0 || d.standbyFails != 0 {
			t.Errorf("a failure was noted: %d %d", d.badChecks, d.standbyFails)
		}
		d.reconcile(context.Background())
		wantState(t, d, StatePaused)
		if g := f.get(); d.running() || g.running != 0 || !slices.Equal(g.dns["Wi-Fi"], userDNS) {
			t.Fatalf("run %d: still captured: %d %v", i, g.running, g.dns)
		}
		if _, err := d.reply(context.Background(), ipc.Request{Cmd: "resume"}); err != nil {
			t.Fatal(err)
		}
		engage(t, d, f)
		d.stopSingBox()
	}
}

// The system refuses to take the DNS setting back when Pause is pressed (a
// locked preferences file): it is tried again until it works, while paused.
func TestPauseWhileTheDNSSettingIsRefused(t *testing.T) {
	d, f := rig(t, Options{})
	engage(t, d, f)
	f.set(func(f *fakeSys) { f.setErr = errors.New("refused") })
	if _, err := d.reply(context.Background(), ipc.Request{Cmd: "pause"}); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		d.reconcile(context.Background())
	}
	wantState(t, d, StatePaused)
	if !d.dns.Holding() {
		t.Fatal("forgot that the setting is still ours")
	}
	f.set(func(f *fakeSys) { f.setErr = nil })
	d.dnsRetry = time.Time{} // the 30 s are over
	d.reconcile(context.Background())
	if g := f.get(); !slices.Equal(g.dns["Wi-Fi"], userDNS) || d.dns.Holding() {
		t.Fatalf("%v", g.dns)
	}
}
