//go:build !windows

package service

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func tree(root string) []string {
	var out []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && p != root {
			r, _ := filepath.Rel(root, p)
			out = append(out, fmt.Sprintf("%s %v", r, d.Type()))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// fakeMac points the removal at folders of its own.
func fakeMac(t *testing.T) (root string) {
	t.Helper()
	root = t.TempDir()
	oldUsers, oldLogs, oldRun, oldTemps := usersDir, trialLogs, runApp, tempDirs
	t.Cleanup(func() { usersDir, trialLogs, runApp, tempDirs = oldUsers, oldLogs, oldRun, oldTemps })
	tempDirs = filepath.Join(root, "folders", "*", "*")
	usersDir = filepath.Join(root, "Users")
	trialLogs = []string{filepath.Join(root, "log", "trial.log"), filepath.Join(root, "log", "trial.log.1")}
	runApp = func(string, ...string) error { return nil }
	_ = os.MkdirAll(usersDir, 0o755)
	return root
}

var oursInHome = []string{
	"Library/Caches/AutoDPI/bin/sing-box", "Library/Caches/com.autodpi.menubar/Cache.db",
	"Library/HTTPStorages/com.autodpi.menubar/h.sqlite", "Library/HTTPStorages/com.autodpi.menubar.binarycookies",
	"Library/WebKit/com.autodpi.menubar/x", "Library/Saved Application State/com.autodpi.menubar.savedState/f",
	"Library/Preferences/com.autodpi.menubar.plist",
}

var longName = strings.Repeat("u", 255)

// Nearly ours, and not ours.
var nearlyInHome = []string{
	"Library/Caches/AutoDPI2/f", "Library/Caches/AutoDPI.bak", "Library/Caches/MyAutoDPI/f", "Library/Caches/com.autodpi/f",
	"Library/HTTPStorages/com.autodpi.menuba", "Library/HTTPStorages/xcom.autodpi.menubar",
	"Library/Preferences/com.autodpi.menubar.plist.bak", "Library/Preferences/com.autodpi.menubar.plist\n", "Library/Saved Application State/com.autodpi.menubar",
	"Library/Caches/com.autodpi.menubar ", "AutoDPI/f", "autodpi-rapor.zip", "Belgeler/Library/Caches/AutoDPI/f", "Şarkılar/ığüşöç İ.txt", "a\nb/c\nd", longName,
}

var oursInTemp = []string{"T/autodpi-config-123.json", "T/autodpi-lab-9/bin/ciadpi", "T/autodpi-lab-ı ş\n/f", "T/config.json.broken-20261210-100000"}
var nearlyInTemp = []string{"T/autodpi-config-1.json.bak", "T/Xautodpi-config-1.json", "T/autodpi-conf", "T/config.json.broken-20261210-10000", "T/config.json.broken-20261210-1000000",
	"T/config.json.broken-2026121a-100000", "T/config.json", "C/autodpi-lab-1/f", "T/sub/autodpi-lab-1/f", "autodpi-config-1.json"}

func TestTracesOddNamesAndNearMisses(t *testing.T) {
	root := fakeMac(t)
	users := []string{"ayşe gül", "İlker", "a\nb", "-rf", "$(x)", "*", "[a", `back\slash`, strings.Repeat("k", 255)}
	for _, u := range users {
		put(t, filepath.Join(usersDir, u), append(oursInHome, nearlyInHome...)...)
	}
	for _, d := range []string{"ab/cd", "ş ş/i\ni"} {
		put(t, filepath.Join(root, "folders", d), append(oursInTemp, nearlyInTemp...)...)
	}
	removeUserTraces(true)
	for _, u := range users {
		want(t, filepath.Join(usersDir, u), false, oursInHome...)
		want(t, filepath.Join(usersDir, u), true, nearlyInHome...)
	}
	for _, d := range []string{"ab/cd", "ş ş/i\ni"} {
		want(t, filepath.Join(root, "folders", d), false, oursInTemp...)
		want(t, filepath.Join(root, "folders", d), true, nearlyInTemp...)
	}
}

// A link in the place of every folder on the way to every one of our files,
// out of the home (absolute and relative) and to another place inside it.
func TestTracesLinksAtEveryLevel(t *testing.T) {
	root := fakeMac(t) // one user for each arrangement, all removed at once
	type arrangement struct {
		name, outside string
		before        []string
	}
	var all []arrangement
	for _, f := range oursInHome {
		parts := strings.Split(f, "/")
		for depth := 1; depth <= len(parts); depth++ {
			for _, kind := range []string{"absolute", "relative", "user itself"} {
				u := fmt.Sprintf("u%d", len(all))
				outside := filepath.Join(root, "system", u)
				put(t, outside, f, "Caches/AutoDPI/f", "AutoDPI/f", "keep")
				if depth < len(parts) {
					put(t, outside, strings.Join(parts[depth:], "/"))
				}
				all = append(all, arrangement{fmt.Sprintf("%s, level %d, %s", f, depth, kind), outside, tree(outside)})
				link, target := filepath.Join(append([]string{usersDir, u}, parts[:depth]...)...), outside
				switch kind {
				case "relative":
					target = strings.Repeat("../", depth+1) + "system/" + u
				case "user itself":
					link = filepath.Join(usersDir, u)
				}
				if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, link); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Join(link, "keep")); err != nil {
					t.Fatal("the link leads nowhere: ", err)
				}
			}
		}
	}
	start := time.Now()
	removeUserTraces(true)
	if d := time.Since(start); d > 6*time.Second {
		t.Errorf("took %v", d)
	}
	for _, a := range all {
		if now := tree(a.outside); strings.Join(now, "\n") != strings.Join(a.before, "\n") {
			t.Errorf("%s: outside changed:\n%v\n%v", a.name, a.before, now)
		}
	}
	t.Logf("%d arrangements", len(all))
}

func TestTracesLinkInTemp(t *testing.T) {
	root := fakeMac(t)
	put(t, root, "system/autodpi-lab-1/f", "system/autodpi-config-1.json")
	if err := os.MkdirAll(filepath.Join(root, "folders/ab/cd"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(filepath.Join(root, "system"), filepath.Join(root, "folders/ab/cd/T"))
	removeUserTraces(true)
	want(t, root, true, "system/autodpi-lab-1/f", "system/autodpi-config-1.json")
	_ = os.Remove(filepath.Join(root, "folders/ab/cd/T"))
	put(t, root, "folders/ab/cd/T/x")
	_ = os.Symlink(filepath.Join(root, "system"), filepath.Join(root, "folders/ab/cd/T/autodpi-lab-link"))
	removeUserTraces(true)
	want(t, root, true, "system/autodpi-lab-1/f")
	want(t, root, false, "folders/ab/cd/T/autodpi-lab-link")
}

// Folders that cannot be read or written, a fifo, a socket's place, deep
// nesting: it ends, in time.
func TestTracesStubbornFolders(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip()
	}
	root := fakeMac(t)
	home := filepath.Join(usersDir, "u")
	put(t, home, oursInHome...)
	deep := filepath.Join(home, "Library/Caches/com.autodpi.menubar", strings.Repeat("d/", 200))
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(home, "Library/HTTPStorages/com.autodpi.menubar-fifo"), 0o644); err != nil {
		t.Fatal(err)
	}
	ro := filepath.Join(home, "Library/Caches/AutoDPI/bin")
	_ = os.Chmod(ro, 0o500)
	no := filepath.Join(home, "Library/WebKit")
	_ = os.Chmod(no, 0)
	t.Cleanup(func() { _ = os.Chmod(ro, 0o755); _ = os.Chmod(no, 0o755) })
	put(t, filepath.Join(usersDir, "closed"), oursInHome...)
	_ = os.Chmod(filepath.Join(usersDir, "closed"), 0)
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(usersDir, "closed"), 0o755) })
	put(t, filepath.Join(usersDir, "other"), oursInHome...)
	put(t, usersDir, "a file")
	start := time.Now()
	removeUserTraces(true)
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
	want(t, filepath.Join(usersDir, "other"), false, oursInHome...)
	want(t, home, false, "Library/Caches/com.autodpi.menubar", "Library/HTTPStorages/com.autodpi.menubar-fifo", "Library/Preferences/com.autodpi.menubar.plist")
	_ = root
}

func TestTracesNoUsersAtAll(t *testing.T) {
	fakeMac(t)
	removeUserTraces(true)
	_ = os.RemoveAll(usersDir)
	removeUserTraces(true)
	removeUserTraces(false)
	removeTracesWithin(nil, homeTraces, time.Second)
	removeTracesWithin([]string{"", "/no/such", "\x00"}, homeTraces, 50*time.Millisecond)
}

// Thousands of removals while the folder is a link out of the home half of the
// time: what it leads to is never touched, name by name.
func TestTracesLinkSwappedDuringARemoval(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	var there []string
	for i := range 30 {
		there = append(there, fmt.Sprintf("system/d%d/f", i), fmt.Sprintf("system/f%d", i))
	}
	put(t, root, there...)
	put(t, home, "Library/x")
	d := filepath.Join(home, "Library", "AutoDPI")
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			for i := range 30 { // the same names inside, to be walked into
				_ = os.MkdirAll(filepath.Join(home, "ready", fmt.Sprintf("d%d/f", i)), 0o755)
			}
			_ = os.Rename(filepath.Join(home, "ready"), d)
			time.Sleep(50 * time.Microsecond)
			_ = os.Rename(d, filepath.Join(home, "ready"))
			_ = os.Symlink(filepath.Join(root, "system"), d)
			time.Sleep(50 * time.Microsecond)
			_ = os.Remove(d)
		}
	}()
	n := 0
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); n++ {
		removeTraces(home, []trace{{path: "Library/AutoDPI"}, {path: "Library/AutoDPI/d*"}, {path: "Library/AutoDPI", lock: "f1"}})
	}
	close(stop)
	wg.Wait()
	want(t, root, true, there...)
	t.Logf("%d removals", n)
}
