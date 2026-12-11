package sysx

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// The folder above the one asked for is made as narrow as that one: it took
// what its own parent passes down, and any user could put files in it.
func TestEnsureTrustedDirMakesTheFolderAboveToo(t *testing.T) {
	if !IsRoot() {
		t.Skip("needs an elevated run")
	}
	top := filepath.Join(t.TempDir(), "AutoDPI")
	if err := EnsureTrustedDir(filepath.Join(top, "bin")); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{top, filepath.Join(top, "bin")} {
		if err := CheckTrustedDir(d); err != nil {
			t.Error(err)
		}
		if err := CheckProtectedDACL(d, windows.WinLocalSystemSid, windows.WinBuiltinAdministratorsSid, windows.WinBuiltinUsersSid); err != nil {
			t.Error(err)
		}
	}
	f := filepath.Join(top, "config.json")
	if err := os.WriteFile(f, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AdoptFiles(top); err != nil {
		t.Fatal(err)
	}
	if err := TrustedProgram(f); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(top, "bin")); err != nil {
		t.Errorf("a folder of our own was removed: %v", err)
	}
	if err := TrustedProgram(filepath.Join(top, "none.exe")); err == nil {
		t.Error("a program that is not there is trusted")
	}
}
