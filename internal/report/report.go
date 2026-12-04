// Package report collects what is needed to look into a problem on someone
// else's computer into one zip file: what the program says about itself and
// the service, the service's log, and how this computer resolves names.
//
// Windows had this in its menu (a PowerShell script, which also works when
// the program itself cannot run); macOS had nothing, so a user there could
// only describe what they saw. Nothing is sent anywhere: the file is written
// where the user can look at it first, which they are told to do, because it
// names the sites they opened.
package report

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/i18n"
	"github.com/Shuushi0/AutoDPI/internal/version"
)

// Name is the file a report is written to, in the user's language like the
// rest of what they see.
func Name() string { return i18n.T("autodpi-rapor.zip", "autodpi-report.zip") }

// Warning is what the user must read before the file leaves the computer.
func Warning() string {
	return i18n.T("Rapor, açtığınız sitelerin adlarını (liste ve günlük), ağınızın adını ve DNS ayarlarınızı içerir. Paylaşmadan önce içine bakın; herkese açık bir yere (GitHub sorunu, forum) koymayın, yalnızca yardım isteyeceğiniz kişiye gönderin.",
		"The report holds the names of sites you opened (the list and the log), the name of your network and your DNS settings. Look inside before you share it; do not put it anywhere public (a GitHub issue, a forum), send it only to the person you are asking for help.")
}

// Dir is where a report goes when no place is named: the desktop of the
// person at the keyboard (also under sudo), their home when there is no
// desktop.
func Dir() string {
	home, _ := os.UserHomeDir()
	if runtime.GOOS != "windows" && os.Geteuid() == 0 {
		if u := os.Getenv("SUDO_USER"); u != "" && !strings.ContainsAny(u, "/.") {
			if fi, err := os.Stat(filepath.Join("/Users", u)); err == nil && fi.IsDir() {
				home = filepath.Join("/Users", u)
			}
		}
	}
	if d := filepath.Join(home, "Desktop"); isDir(d) {
		return d
	}
	return home
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// tailBytes is how much of a log file goes in: the end, where the problem is.
const tailBytes = 1 << 20

// Write collects the report into file and returns it. self is the program to
// ask (this one); logs are the service's log files, read when this user may.
// A part that cannot be had is noted in the report and never fails it: a
// report from a computer where things are broken is the one that matters.
func Write(ctx context.Context, file, self string, logs []string) (string, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	add := func(name string, b []byte) {
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
		if err == nil {
			_, _ = w.Write(scrub(b))
		}
	}
	run := func(name string, limit time.Duration, cmd string, args ...string) {
		cctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		c := exec.CommandContext(cctx, cmd, args...)
		// English, whatever the user's language: the one who reads it may
		// not read Turkish, and the texts are then the ones in the code.
		c.Env = append(os.Environ(), "AUTODPI_LANG=en")
		out, err := c.CombinedOutput()
		if err != nil {
			out = append(out, []byte(fmt.Sprintf("\n[%s %s: %v]\n", filepath.Base(cmd), strings.Join(args, " "), err))...)
		}
		add(name, out)
	}

	// The program's name only: run from a download folder, its path held
	// the user's name.
	add("about.txt", []byte(fmt.Sprintf("AutoDPI %s\n%s/%s\nwritten %s\nby %s\n",
		version.Full(), runtime.GOOS, runtime.GOARCH, time.Now().Format(time.RFC3339), filepath.Base(self))))
	run("version.txt", 10*time.Second, self, "version")
	run("status.txt", 15*time.Second, self, "status")
	run("doctor.txt", 90*time.Second, self, "doctor")
	run("list.txt", 15*time.Second, self, "list", "--all")
	run("networks.txt", 15*time.Second, self, "networks")
	run("events.txt", 15*time.Second, self, "log", "-n", "300")
	for _, c := range system() {
		run(c.name, 15*time.Second, c.cmd, c.args...)
	}
	for _, f := range logs {
		b, err := tail(f, tailBytes)
		switch {
		case os.IsNotExist(err):
		case err != nil:
			add(filepath.Base(f)+".unreadable.txt", []byte(err.Error()+"\n"))
		default:
			add(filepath.Base(f), b)
		}
	}
	add("READ-ME-FIRST.txt", []byte(Warning()+"\n"))
	if err := z.Close(); err != nil {
		return "", err
	}
	if err := os.WriteFile(file, buf.Bytes(), 0o600); err != nil {
		return "", err
	}
	// Written under sudo, it must still be the user's to open and delete.
	if runtime.GOOS != "windows" && os.Geteuid() == 0 {
		if fi, err := os.Stat(filepath.Dir(file)); err == nil {
			chownLike(file, fi)
		}
	}
	return file, nil
}

// Home folders carry the user's name (Windows logs the path of a driver
// sing-box unpacked under one, for example); the name is left out of every
// part.
var homes = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b([a-z]:\\{1,2}users\\{1,2})[^\\\r\n"']+`), // also as quoted in the log, with doubled backslashes
	regexp.MustCompile(`(/Users/)[^/\r\n"']+`),
}

func scrub(b []byte) []byte {
	for _, re := range homes {
		b = re.ReplaceAll(b, []byte("${1}<user>"))
	}
	return b
}

func tail(file string, n int64) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	off := max(fi.Size()-n, 0)
	b := make([]byte, fi.Size()-off)
	if _, err := f.ReadAt(b, off); err != nil && err != io.EOF {
		return nil, err
	}
	if off > 0 {
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			b = b[i+1:] // not from the middle of a line
		}
	}
	return b, nil
}

type sysCmd struct {
	name string
	cmd  string
	args []string
}
