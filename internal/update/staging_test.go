//go:build !windows

package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Any program of an administrator may rename things in /Applications. So the
// service, which runs as root, makes the new app elsewhere (stagingDir) and
// does nothing in /Applications by name but rename and delete.
func TestNothingIsWrittenBesideTheApp(t *testing.T) {
	r := newRig(t)
	apps := filepath.Dir(AppPath)
	mk, op := fsMkdirAll, fsOpenFile
	t.Cleanup(func() { fsMkdirAll, fsOpenFile = mk, op })
	check := func(name string) {
		if strings.HasPrefix(name, apps+string(filepath.Separator)) {
			t.Errorf("made in a folder others may change: %s", name)
		}
		if strings.HasPrefix(name, stagingDir(r.p)+string(filepath.Separator)) {
			if fi, err := os.Stat(stagingDir(r.p)); err != nil || fi.Mode().Perm() != 0o700 {
				t.Errorf("the staging folder is open to others: %v %v", fi.Mode(), err)
			}
		}
	}
	fsMkdirAll = func(name string, perm os.FileMode) error { check(name); return mk(name, perm) }
	fsOpenFile = func(name string, flag int, perm os.FileMode) (*os.File, error) {
		check(name)
		return op(name, flag, perm)
	}
	must(t, os.MkdirAll(stagingDir(r.p), 0o755)) // left open by something
	s := State{}
	must(t, Swap(r.p, r.stageVersion(t, "B"), "A", &s))
	if b, _ := os.ReadFile(filepath.Join(AppPath, "Contents", "v")); string(b) != "B" {
		t.Fatalf("the app is %q", b)
	}
	must(t, ReplaceTree(r.p, filepath.Join(r.stageVersion(t, "C").Dir, "AutoDPI.app"), AppPath, os.Getuid()))
	if b, _ := os.ReadFile(filepath.Join(AppPath, "Contents", "v")); string(b) != "C" {
		t.Fatalf("the app is %q", b)
	}
	if left, _ := os.ReadDir(stagingDir(r.p)); len(left) != 0 {
		t.Errorf("left in the staging folder: %v", left)
	}
}

// 0.2.3 and earlier made the new app beside the old one. An update they began
// and a power cut ended is finished by the new version.
func TestResumeFinishesAnUpdateBegunByAnOlderVersion(t *testing.T) {
	r := newRig(t)
	must(t, os.MkdirAll(filepath.Join(newPath(AppPath), "Contents"), 0o755))
	must(t, os.WriteFile(filepath.Join(newPath(AppPath), "Contents", "v"), []byte("B"), 0o644))
	s := State{Swap: &Pending{From: "A", To: "B"}}
	if a := Resume(r.p, "B", &s); a != Confirm {
		t.Fatalf("action %v", a)
	}
	if b, _ := os.ReadFile(filepath.Join(AppPath, "Contents", "v")); string(b) != "B" {
		t.Errorf("the app is still %q", b)
	}
	must(t, Commit(r.p, &s))
	ents, _ := os.ReadDir(filepath.Dir(AppPath))
	if len(ents) != 1 {
		t.Errorf("left beside the app: %v", ents)
	}
}
