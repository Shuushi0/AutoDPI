//go:build !windows

package daemon

import (
	"context"
	"testing"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/ipc"
)

// Pause is pressed when nothing answers, which is when a health check takes
// longest. It used to wait for the check: the network came back up to 40 s
// later.
func TestPauseEndsACheckUnderWay(t *testing.T) {
	for _, engaged := range []bool{true, false} {
		d, f := rig(t, Options{})
		if engaged {
			engage(t, d, f)
		}
		started := make(chan struct{})
		d.sys.healthy = func(ctx context.Context) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		}
		d.lastHealth, d.lastProbe, d.verified = time.Time{}, time.Time{}, false
		done := make(chan struct{})
		go func() { d.reconcile(context.Background()); close(done) }()
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("no check ran")
		}
		if _, err := d.reply(context.Background(), ipc.Request{Cmd: "pause"}); err != nil {
			t.Fatal(err)
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("the check went on after the pause")
		}
		if d.badChecks != 0 || d.standbyFails != 0 {
			t.Errorf("a check the pause ended counts as a failed one: %d, %d", d.badChecks, d.standbyFails)
		}
		pass(t, d)
		wantState(t, d, StatePaused)
		if d.running() {
			t.Error("still capturing")
		}
	}
}
