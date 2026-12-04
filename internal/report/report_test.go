package report

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestTheReportHoldsWhatItSaysAndWarnsFirst(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in program is a shell script")
	}
	dir := t.TempDir()
	self := filepath.Join(dir, "autodpi")
	// A stand-in for the program: it answers what it was asked, and fails
	// for the service being down as the real one does.
	script := "#!/bin/sh\nif [ \"$1\" = status ]; then echo 'error: the service is not running' >&2; exit 1; fi\necho \"$@ lang=$AUTODPI_LANG\"\n"
	if err := os.WriteFile(self, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "autodpi.log")
	if err := os.WriteFile(log, []byte(strings.Repeat("old line\n", 200000)+"the last line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "r.zip")
	got, err := Write(context.Background(), out, self, []string{log, filepath.Join(dir, "absent.log")})
	if err != nil || got != out {
		t.Fatalf("Write: %q, %v", got, err)
	}
	if fi, _ := os.Stat(out); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v: the report names sites, it is its owner's", fi.Mode().Perm())
	}
	z, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	files := map[string]string{}
	for _, f := range z.File {
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		r.Close()
		files[f.Name] = string(b)
	}
	for _, name := range []string{"about.txt", "version.txt", "status.txt", "doctor.txt", "list.txt", "networks.txt", "events.txt", "autodpi.log", "READ-ME-FIRST.txt"} {
		if _, ok := files[name]; !ok {
			t.Errorf("no %s in the report (has %v)", name, keys(files))
		}
	}
	if _, ok := files["absent.log"]; ok {
		t.Error("a log that is not there is in the report")
	}
	if s := files["list.txt"]; !strings.Contains(s, "list --all lang=en") {
		t.Errorf("list.txt = %q: asked for every network, in English", s)
	}
	// A part that fails is in the report with its failure: that is the part
	// that matters.
	if s := files["status.txt"]; !strings.Contains(s, "the service is not running") || !strings.Contains(s, "exit status 1") {
		t.Errorf("status.txt = %q", s)
	}
	// The end of the log, from the start of a line.
	l := files["autodpi.log"]
	if len(l) > tailBytes || !strings.HasSuffix(l, "the last line\n") || !strings.HasPrefix(l, "old line\n") {
		t.Errorf("log: %d bytes, starts %q, ends %q", len(l), l[:min(20, len(l))], l[max(0, len(l)-20):])
	}
	if !strings.Contains(files["READ-ME-FIRST.txt"], Warning()) {
		t.Error("the warning is not in the report")
	}
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestWhereAReportGoes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("HOME")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SUDO_USER", "")
	if got := Dir(); got != home {
		t.Fatalf("no desktop: %q, want the home %q", got, home)
	}
	if err := os.Mkdir(filepath.Join(home, "Desktop"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := Dir(); got != filepath.Join(home, "Desktop") {
		t.Fatalf("with a desktop: %q", got)
	}
}

func TestHomeFoldersLoseTheUserName(t *testing.T) {
	in := "Service File Name:  C:\\Users\\Ayşe Yılmaz\\AppData\\Local\\sing-box\\WinDivert64.sys\n" +
		"log-file c:\\users\\mehmet\\Downloads\\deneme.log\n" +
		"app /Users/samet/Applications/AutoDPI.app\n" +
		"plain C:\\ProgramData\\AutoDPI\\config.json\n" +
		`quoted path="C:\\Users\\Ayşe\\Downloads\\x\\deneme.log"` + "\n"
	want := "Service File Name:  C:\\Users\\<user>\\AppData\\Local\\sing-box\\WinDivert64.sys\n" +
		"log-file c:\\users\\<user>\\Downloads\\deneme.log\n" +
		"app /Users/<user>/Applications/AutoDPI.app\n" +
		"plain C:\\ProgramData\\AutoDPI\\config.json\n" +
		`quoted path="C:\\Users\\<user>\\Downloads\\x\\deneme.log"` + "\n"
	if got := string(scrub([]byte(in))); got != want {
		t.Fatalf("scrub:\n%s\nwant:\n%s", got, want)
	}
}
