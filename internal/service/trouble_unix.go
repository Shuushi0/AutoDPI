//go:build !windows

package service

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/Shuushi0/AutoDPI/internal/paths"
	"github.com/Shuushi0/AutoDPI/internal/update"
)

func appBinary() string { return filepath.Join(update.AppPath, "Contents", "MacOS", "AutoDPI") }

func canShowIcon(paths.Set) bool {
	if os.Geteuid() != 0 {
		return false
	}
	_, err := os.Stat(appBinary())
	return err == nil
}

// showIcon starts the menu bar app with --problem in the session of whoever
// is at the screen, as that user, never as root. A copy that runs already
// leaves at once without a word (the app's main.swift).
func showIcon(paths.Set) error {
	cmd, err := iconCommand()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // the app runs until the error is over
	return nil
}

// iconCommand is the command that starts the app for whoever is at the screen.
func iconCommand() (*exec.Cmd, error) {
	fi, err := os.Stat("/dev/console")
	if err != nil {
		return nil, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || st.Uid == 0 {
		return nil, errors.New("nobody is logged in")
	}
	uid := strconv.Itoa(int(st.Uid))
	cmd := exec.Command("/bin/launchctl", "asuser", uid, "/usr/bin/sudo", "-u", "#"+uid, appBinary(), "--problem")
	// A process group of its own: launchd ends the service's whole group
	// when the service stops, and the app (which may be removing or
	// restarting the service just then) must outlive that.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd, nil
}
