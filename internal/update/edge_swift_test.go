//go:build darwin

package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The menu bar app orders versions with code of its own (AppVersion in
// macos-app/Sources/Update.swift): whether the service is older than the app,
// which is when it offers to update it. It must agree with Compare.
func TestTheAppOrdersVersionsAsTheServiceDoes(t *testing.T) {
	if _, err := exec.LookPath("swiftc"); err != nil || testing.Short() {
		t.Skip("needs swiftc")
	}
	src, err := os.ReadFile("../../macos-app/Sources/Update.swift")
	if err != nil {
		t.Fatal(err)
	}
	_, typ, ok := strings.Cut(string(src), "\nenum AppVersion {")
	if !ok {
		t.Fatal("AppVersion is not where it was")
	}
	typ, _, _ = strings.Cut(typ, "\n}\n")
	dir := t.TempDir()
	main := "import Foundation\nenum AppVersion {" + typ + "\n}\nlet v = CommandLine.arguments.dropFirst()\nfor a in v { for b in v { print(a, b, AppVersion.isNewer(a, than: b)) } }\n"
	if err := os.WriteFile(filepath.Join(dir, "main.swift"), []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("swiftc", "-module-cache-path", filepath.Join(dir, "m"), "-o", filepath.Join(dir, "v"), filepath.Join(dir, "main.swift")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	out, err := exec.Command(filepath.Join(dir, "v"), "0.2.2", "0.2.3-rc", "0.2.3", "0.2.4-rc", "0.2.4", "0.2.10", "0.3.0", "1.0.0-rc", "1.0.0").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Fields(l)
		if want := Compare(f[0], f[1]) > 0; (f[2] == "true") != want {
			t.Errorf("%s newer than %s: the app says %s, the service %v", f[0], f[1], f[2], want)
		}
	}
}
