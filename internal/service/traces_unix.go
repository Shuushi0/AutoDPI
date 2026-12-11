//go:build !windows

package service

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"syscall"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/selfcheck"
	"github.com/Shuushi0/AutoDPI/internal/update"
)

// appID is the menu bar app's bundle identifier.
const appID = "com.autodpi.menubar"

// usersDir holds the home folders; a variable so that tests use their own.
var usersDir = "/Users"

// trialLogs are written by the app's "Try for 5 Minutes" (AppStore.trialLog).
var trialLogs = []string{"/var/log/autodpi-deneme.log", "/var/log/autodpi-deneme.log.1"}

// tempDirs matches the users' own folders for temporary files (their T).
// The level above belongs to root, so nobody can put a link in its place.
var tempDirs = "/var/folders/*/*"

// cacheTraces are what a removal that keeps the lists deletes as well: it
// holds no choice of the user's.
var cacheTraces = []trace{
	{path: "Library/Caches/AutoDPI"}, // the helpers doctor and lab unpack (embedded.UserDir)
}

var homeTraces = []trace{
	{path: "Library/Caches/AutoDPI"},
	{path: "Library/Caches/" + appID},
	{path: "Library/HTTPStorages/" + appID + "*"},
	{path: "Library/WebKit/" + appID},
	{path: "Library/Saved Application State/" + appID + ".savedState"},
	{path: "Library/Preferences/" + appID + ".plist"},
}

// tempTraces: what a run that was cut short left, and with everything the
// copies of a settings file that could not be read (ui.KeepOld).
var tempTraces = []trace{
	{path: "T/autodpi-config-*.json"},
	{path: "T/autodpi-lab-*"},
	{path: "T/" + selfcheck.Prefix + "*"},
}

// removeUserTraces removes what the menu bar app and its tools keep outside
// the service's folder, for every user: the caches, and with everything the
// app's settings and the trial's log. The app is closed by then.
func removeUserTraces(everything bool) {
	temps, _ := filepath.Glob(tempDirs)
	removeTracesWithin(temps, tempTraces, 0)
	ents, _ := os.ReadDir(usersDir)
	var homes []string
	for _, e := range ents {
		fi, err := e.Info()
		if err != nil || !fi.IsDir() {
			continue
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok {
			continue
		}
		home := filepath.Join(usersDir, e.Name())
		homes = append(homes, home)
		if !everything {
			continue
		}
		// Through the user's own preferences service first: it keeps a copy
		// in memory and would write the file again.
		if _, err := os.Lstat(filepath.Join(home, "Library", "Preferences", appID+".plist")); err == nil && st.Uid != 0 {
			uid := strconv.Itoa(int(st.Uid))
			_ = runApp("/bin/launchctl", "asuser", uid, "/usr/bin/sudo", "-u", "#"+uid, "/usr/bin/defaults", "delete", appID)
		}
	}
	if !everything {
		removeTracesWithin(homes, cacheTraces, time.Second)
		return
	}
	removeTracesWithin(homes, homeTraces, 2*time.Second)
	removeTracesWithin(temps, []trace{{path: "T/" + brokenConfigs}}, 0)
	for _, f := range trialLogs {
		_ = os.Remove(f)
	}
}

// waitAppGone gives the app that was just told to quit time to do so: it
// would otherwise write its settings again behind the removal.
func waitAppGone() {
	running := "^" + regexp.QuoteMeta(update.AppPath) + "/Contents/MacOS/"
	for i := 0; i < 50 && runApp("/usr/bin/pgrep", "-f", running) == nil; i++ {
		time.Sleep(100 * time.Millisecond)
	}
}
