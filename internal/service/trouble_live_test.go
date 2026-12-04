//go:build manual && darwin

package service

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Run by hand, as root, with the menu bar app closed: starts the app the
// way the service does for an error and checks that it runs in the user's
// session as that user. With the service healthy it leaves again in a
// second or two; the test then reports how it ended.
func TestShowIconLive(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root, as the service has")
	}
	cmd, err := iconCommand()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("command: %s", strings.Join(cmd.Args, " "))
	done := make(chan string, 1)
	go func() {
		out, err := cmd.CombinedOutput()
		done <- "exit: " + errString(err) + "; output: " + strings.TrimSpace(string(out))
	}()
	seen := ""
	deadline := time.After(15 * time.Second)
	for {
		select {
		case how := <-done:
			t.Logf("the command ended: %s", how)
			if seen == "" {
				t.Fatal("the app was never seen running")
			}
			t.Logf("seen running as: %s", seen)
			if strings.HasPrefix(seen, "root ") {
				t.Fatal("it ran as root")
			}
			return
		case <-deadline:
			t.Logf("still running after 15 s (seen: %q)", seen)
			return
		default:
		}
		if seen == "" {
			out, _ := exec.Command("/bin/ps", "-axo", "user=,command=").Output()
			for _, ln := range strings.Split(string(out), "\n") {
				// The app itself, not the sudo that starts it (whose own
				// line names the app too, and runs as root).
				f := strings.Fields(ln)
				if len(f) >= 2 && f[1] == appBinary() {
					seen = strings.TrimSpace(ln)
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func errString(err error) string {
	if err == nil {
		return "ok"
	}
	return err.Error()
}
