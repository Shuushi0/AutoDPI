//go:build !windows

package service

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoveUserTracesOnMacOS(t *testing.T) {
	root := t.TempDir()
	oldUsers, oldLogs, oldRun, oldTemps := usersDir, trialLogs, runApp, tempDirs
	t.Cleanup(func() { usersDir, trialLogs, runApp, tempDirs = oldUsers, oldLogs, oldRun, oldTemps })
	tempDirs = filepath.Join(root, "folders", "*", "*")
	put(t, root, "folders/ab/cd/T/autodpi-lab-1/f", "folders/ab/cd/T/config.json.broken-20261210-100000", "folders/ab/cd/T/other")
	usersDir = filepath.Join(root, "Users")
	trialLogs = []string{filepath.Join(root, "log", "trial.log")}
	var calls []string
	runApp = func(name string, args ...string) error {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return nil
	}
	ours := []string{
		"Library/Caches/AutoDPI/bin/sing-box", "Library/Caches/com.autodpi.menubar/Cache.db",
		"Library/HTTPStorages/com.autodpi.menubar/httpstorages.sqlite", "Library/HTTPStorages/com.autodpi.menubar.binarycookies",
		"Library/Preferences/com.autodpi.menubar.plist", "Library/Saved Application State/com.autodpi.menubar.savedState/f",
	}
	theirs := []string{"Library/Caches/com.example/f", "Library/Preferences/com.example.plist", "Desktop/autodpi-rapor.zip"}
	put(t, root, "log/trial.log")
	for _, u := range []string{"a", "b c"} {
		put(t, filepath.Join(usersDir, u), append(ours, theirs...)...)
	}
	put(t, usersDir, "Shared/f")

	// "Keep the lists": caches only, the settings stay.
	removeUserTraces(false)
	for _, u := range []string{"a", "b c"} {
		want(t, filepath.Join(usersDir, u), false, ours[0])
		want(t, filepath.Join(usersDir, u), true, append(ours[1:], theirs...)...)
	}
	want(t, root, true, "log/trial.log", "folders/ab/cd/T/config.json.broken-20261210-100000")
	want(t, root, false, "folders/ab/cd/T/autodpi-lab-1")
	if len(calls) != 0 {
		t.Errorf("the app's settings were touched: %q", calls)
	}

	removeUserTraces(true)
	want(t, root, true, "folders/ab/cd/T/other")
	want(t, root, false, "folders/ab/cd/T/config.json.broken-20261210-100000")
	for _, u := range []string{"a", "b c"} {
		want(t, filepath.Join(usersDir, u), false, ours...)
		want(t, filepath.Join(usersDir, u), false, "Library/Caches/AutoDPI", "Library/Caches/com.autodpi.menubar")
		want(t, filepath.Join(usersDir, u), true, theirs...)
	}
	want(t, root, false, "log/trial.log")
	want(t, usersDir, true, "Shared/f")
	if len(calls) != 2 || !strings.HasSuffix(calls[0], "/usr/bin/defaults delete com.autodpi.menubar") {
		t.Errorf("preferences were not dropped through defaults once per user: %q", calls)
	}
}
