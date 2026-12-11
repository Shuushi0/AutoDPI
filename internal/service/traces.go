package service

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"time"
)

// "Remove and delete everything" also takes what AutoDPI wrote into the
// users' own folders: the window's browser data, the helpers a measurement
// unpacked, the app's settings, temporary files an interrupted run left.

// OutFile is the file `autodpi logged` writes this run's output to. It lies
// among the temporary files a removal deletes, and whoever started the
// removal still reads it when something goes wrong.
var OutFile string

// TrayIcons are the pictures of the Windows tray icon, by the MD5 of the .ico:
// the icon library writes each into the temporary folder under that name and
// leaves it there. A test in cmd/autodpi-tray compares them with what is
// drawn; when that changes, add the new ones and keep these.
var TrayIcons = []string{
	"0f5ed7a99bbf4f08a7e99058a5b6c325",
	"6ca17c2294cf67d61163a474186853e9",
	"7f5a39fca53bb38eb93238ba58a28f89",
	"b78062888e6943b459c598e5fd089b9c",
	"bd07e7d7e9515b33ebd31c284fd5188a",
	"f196dd6f946cf4bdaf8a137fd5f724d7",
}

// brokenConfigs matches ui.KeepOld's copies of a settings file.
const brokenConfigs = "config.json.broken-" + eightDigits + "-" + sixDigits

const (
	sixDigits   = "[0-9][0-9][0-9][0-9][0-9][0-9]"
	eightDigits = sixDigits + "[0-9][0-9]"
)

// trace is something AutoDPI may have left under a user's folder: a path
// with forward slashes whose last element may be a pattern.
type trace struct {
	path string
	// lock is a file under path that cannot be deleted while a program still
	// uses the folder (a browser's own lock). Such a folder is left whole
	// rather than emptied under a running window.
	lock string
	// onlyEmpty removes a folder others may keep things in, when nothing is
	// in it any more.
	onlyEmpty bool
	// once is for a file that may well be in use (the program that asked):
	// it goes if it can, and nothing waits for it.
	once bool
}

// removeTraces deletes traces under home and returns what could not be
// deleted. It runs as administrator in folders that belong to ordinary
// users, so it goes through os.Root: a link planted there cannot lead it out
// of home.
func removeTraces(home string, traces []trace) (left []trace) {
	r, err := os.OpenRoot(home)
	if err != nil {
		return nil // no such user folder, or none that can be read
	}
	defer r.Close()
	for _, t := range traces {
		if !removeTrace(r, t) {
			left = append(left, t)
		}
	}
	return left
}

func removeTrace(r *os.Root, t trace) bool {
	dir, pattern := path.Split(t.path)
	dir = path.Clean(dir) // "." for a name directly under home
	ents, err := fs.ReadDir(r.FS(), dir)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	ok := true
	for _, e := range ents {
		if m, _ := path.Match(pattern, e.Name()); !m {
			continue
		}
		p := path.Join(dir, e.Name())
		if OutFile != "" {
			if a, err := os.Stat(OutFile); err == nil {
				if b, err := r.Lstat(p); err == nil && os.SameFile(a, b) {
					continue
				}
			}
		}
		if t.onlyEmpty || t.once {
			_ = r.Remove(p)
			continue
		}
		if t.lock != "" {
			if err := r.Remove(path.Join(p, t.lock)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				ok = false
				continue
			}
		}
		if r.RemoveAll(p) != nil {
			ok = false
		}
	}
	return ok
}

// removeTracesWithin removes traces under each of homes and tries again until
// wait is over: a program that was ended a moment ago may still hold its
// files.
func removeTracesWithin(homes []string, traces []trace, wait time.Duration) {
	left := map[string][]trace{}
	for _, h := range homes {
		if l := removeTraces(h, traces); len(l) > 0 {
			left[h] = l
		}
	}
	for end := time.Now().Add(wait); len(left) > 0 && time.Now().Before(end); {
		time.Sleep(250 * time.Millisecond)
		for h, l := range left {
			if l = removeTraces(h, l); len(l) > 0 {
				left[h] = l
			} else {
				delete(left, h)
			}
		}
	}
	// What went on a later try may have been the last thing in its folder.
	var empty []trace
	for _, t := range traces {
		if t.onlyEmpty {
			empty = append(empty, t)
		}
	}
	for _, h := range homes {
		removeTraces(h, empty)
	}
}
