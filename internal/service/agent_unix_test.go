//go:build !windows

package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Shuushi0/AutoDPI/internal/update"
)

// The login entry runs the app's own program, so macOS calls the login item
// "AutoDPI" and not "open" (the name it showed with in Login Items and in the
// "can run in the background" notice).
func TestLoginAgentRunsTheAppItself(t *testing.T) {
	x := string(agentXML())
	want := "<string>" + filepath.Join(update.AppPath, "Contents", "MacOS", "AutoDPI") + "</string>"
	if !strings.Contains(x, want) {
		t.Fatalf("the entry does not run %s:\n%s", want, x)
	}
	for _, s := range []string{"<string>--login</string>", "<key>AssociatedBundleIdentifiers</key>", "<string>Aqua</string>"} {
		if !strings.Contains(x, s) {
			t.Errorf("the entry lacks %s", s)
		}
	}
	if strings.Contains(x, "/usr/bin/open") {
		t.Error("the entry still goes through /usr/bin/open")
	}
	if agentIsOld([]byte(x)) {
		t.Error("this version's own entry counts as an old one")
	}
	// A well formed property list (plutil is on every Mac).
	if _, err := exec.LookPath("plutil"); err == nil {
		f := filepath.Join(t.TempDir(), "agent.plist")
		if err := os.WriteFile(f, []byte(x), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("plutil", "-lint", f).CombinedOutput(); err != nil {
			t.Fatalf("plutil: %v %s", err, out)
		}
	}
}

// An entry an earlier version wrote is recognised (and rewritten at the
// service's start); one the user wrote is not touched.
func TestOldLoginAgentIsRecognised(t *testing.T) {
	old := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>com.autodpi.menubar</string>
	<key>ProgramArguments</key>
	<array>
		<string>/usr/bin/open</string>
		<string>-g</string>
		<string>/Applications/AutoDPI.app</string>
		<string>--args</string>
		<string>--login</string>
	</array>
</dict>
</plist>
`
	if !agentIsOld([]byte(old)) {
		t.Fatal("the entry 0.1.2 wrote is not recognised")
	}
	mine := strings.Replace(old, "<string>com.autodpi.menubar</string>", "<string>my.own.label</string>", 1)
	if agentIsOld([]byte(mine)) {
		t.Fatal("an entry with another label counts as AutoDPI's")
	}
}
