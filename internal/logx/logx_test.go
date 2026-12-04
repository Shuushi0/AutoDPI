package logx

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRotation(t *testing.T) {
	p := filepath.Join(t.TempDir(), "d.log")
	r, err := Open(p, 100)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	line := strings.Repeat("x", 40) + "\n"
	for i := 0; i < 5; i++ {
		if _, err := r.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	old, err := os.ReadFile(p + ".1")
	if err != nil || len(old) == 0 {
		t.Fatalf("no rotated generation: %v", err)
	}
	cur, _ := os.ReadFile(p)
	if int64(len(cur)) > 100 || int64(len(old)) > 100 {
		t.Fatalf("files exceed cap: cur=%d old=%d", len(cur), len(old))
	}
}

// The log names the sites its owner opens: a new file, the one that was
// already there from an older version, and the rotated generation are all
// closed to other accounts.
func TestTheLogIsNotForEveryAccount(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the folder's ACL does this on Windows")
	}
	dir := t.TempDir()
	mode := func(p string) os.FileMode {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		return fi.Mode().Perm()
	}

	old := filepath.Join(dir, "old.log") // written by 0.1.2
	if err := os.WriteFile(old, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(old, 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Open(old, 10)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if m := mode(old); m != 0o640 {
		t.Fatalf("existing log: %v, want 0640", m)
	}
	if _, err := r.Write([]byte(strings.Repeat("y", 20))); err != nil { // rotates
		t.Fatal(err)
	}
	if m := mode(old + ".1"); m != 0o640 {
		t.Fatalf("rotated log: %v, want 0640", m)
	}
	if m := mode(old); m != 0o640 {
		t.Fatalf("new log after rotation: %v, want 0640", m)
	}

	crash := filepath.Join(dir, "crash.log") // launchd writes it 0644
	if err := os.WriteFile(crash, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	Private(crash)
	if m := mode(crash); m != 0o640 {
		t.Fatalf("crash log: %v, want 0640", m)
	}
	Private(filepath.Join(dir, "absent.log")) // nothing to do, nothing created
	if _, err := os.Stat(filepath.Join(dir, "absent.log")); err == nil {
		t.Fatal("Private created a file")
	}
	link := filepath.Join(dir, "link.log") // never through a link
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	Private(link)
	if m := mode(target); m != 0o644 {
		t.Fatalf("a link's target was changed: %v", m)
	}
}
