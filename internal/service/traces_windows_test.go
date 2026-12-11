package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"

	"github.com/Shuushi0/AutoDPI/internal/sysx"
)

func TestPurgeUserRegistry(t *testing.T) {
	const base = `Software\AutoDPI-test`
	defer deleteTree(registry.CURRENT_USER, base)
	set := func(path, name, val string) {
		t.Helper()
		k, _, err := registry.CreateKey(registry.CURRENT_USER, base+`\`+path, registry.SET_VALUE)
		if err != nil {
			t.Fatal(err)
		}
		defer k.Close()
		if err := k.SetStringValue(name, val); err != nil {
			t.Fatal(err)
		}
	}
	set(approvedKey, runValue, "x")
	set(approvedKey, "Other", "x")
	set(iconsKey+`\1`, "ExecutablePath", `{62AB5D82-FDC1-4DC3-A9DD-070D1D495D97}\AutoDPI\autodpi-tray.exe`)
	set(iconsKey+`\2`, "ExecutablePath", `C:\Program Files\Other\other.exe`)
	set(iconsKey+`\3`, "ExecutablePath", `C:\Users\A B\Downloads\x\AutoDPI Setup.exe`)
	set(toastsKey+`\autodpi-tray.exe`, "ShowInActionCenter", "0")
	set(filepath.Dir(toastsKey)+`\Other`, "x", "0")

	purgeUserRegistry(registry.CURRENT_USER, base+`\`)

	there := func(path string) bool {
		k, err := registry.OpenKey(registry.CURRENT_USER, base+`\`+path, registry.READ)
		if err == nil {
			k.Close()
		}
		return err == nil
	}
	for path, want := range map[string]bool{
		iconsKey + `\1`: false, iconsKey + `\2`: true, iconsKey + `\3`: false,
		toastsKey: false, filepath.Dir(toastsKey) + `\Other`: true,
	} {
		if there(path) != want {
			t.Errorf("%s: there = %v, want %v", path, !want, want)
		}
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, base+`\`+approvedKey, registry.READ)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if names, _ := k.ReadValueNames(-1); len(names) != 1 || names[0] != "Other" {
		t.Errorf("sign-in entries left: %q", names)
	}
}

func TestProfilesNamesTheServiceAccount(t *testing.T) {
	var system bool
	for _, p := range profiles() {
		if !filepath.IsAbs(p) {
			t.Errorf("not a path: %q", p)
		}
		if filepath.Base(p) == "systemprofile" {
			system = true
		}
	}
	if !system {
		t.Error("the account the service runs as is missing")
	}
}

// A path with a space, as a user name makes one, was left behind; the other
// characters mean something to cmd.exe too.
func TestDeleteSoon(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "A B & C %OS% 100%")
	f := filepath.Join(dir, "autodpi.exe.delete-me")
	put(t, dir, "autodpi.exe.delete-me")
	sysx.DeleteSoon(f, dir)
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			return
		}
	}
	t.Error("the file and its folder are still there")
}
