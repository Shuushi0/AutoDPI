//go:build !windows

package daemon

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/embedded"
	"github.com/Shuushi0/AutoDPI/internal/ipc"
	"github.com/Shuushi0/AutoDPI/internal/observer"
)

// ciadpi is not there at the start, appears, is taken away while it runs, and
// comes back; with pauses in between. Its sites leave it and return, a pause
// ends it, and nothing is left behind. Takes a minute and a half of waiting.
func TestCiadpiMissingVanishingAndComingBack(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for real time")
	}
	self := filepath.Join(t.TempDir(), "autodpi") // its guard runs the helpers
	if b, err := exec.Command("go", "build", "-o", self, "../../cmd/autodpi").CombinedOutput(); err != nil {
		t.Skipf("%v: %s", err, b)
	}
	before := runtime.NumGoroutine()
	d, _ := rig(t, Options{})
	d.self = self
	d.obs = observer.New(observer.Options{})
	bin := filepath.Join(t.TempDir(), "ciadpi-edge-test")
	d.bins = embedded.Bins{Ciadpi: bin}
	put := func() {
		if err := os.WriteFile(bin+".tmp", []byte("#!/bin/sh\nexec /bin/sleep 987654\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.Rename(bin+".tmp", bin)
	}
	count := func() int {
		out, _ := exec.Command("/bin/ps", "-axo", "command").Output()
		return strings.Count(string(out), "sleep 987654")
	}
	out := func() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.ciadpiOut }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { d.ciadpiLoop(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	eventually(t, "its sites leave it", 20*time.Second, out)
	put()
	eventually(t, "started once it is there", 20*time.Second, func() bool { return count() == 1 })
	eventually(t, "its sites return", 35*time.Second, func() bool { return !out() })
	_ = os.Remove(bin)
	_ = exec.Command("/usr/bin/pkill", "-f", "sleep 987654").Run() // this test's own
	eventually(t, "its sites leave it again", 20*time.Second, out)
	put()
	eventually(t, "started again", 25*time.Second, func() bool { return count() == 1 })
	for range 10 {
		if _, err := d.reply(ctx, ipc.Request{Cmd: "pause"}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "a pause ends it", 8*time.Second, func() bool { return count() == 0 })
		if _, err := d.reply(ctx, ipc.Request{Cmd: "resume"}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "a resume starts it", 8*time.Second, func() bool { return count() == 1 })
	}
	cancel()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		t.Fatal("the loop did not end")
	}
	if n := count(); n != 0 {
		t.Errorf("%d left running", n)
	}
	d.obs.Close()
	eventually(t, "no goroutine left", 3*time.Second, func() bool { return runtime.NumGoroutine() <= before })
}
