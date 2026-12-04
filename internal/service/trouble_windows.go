package service

import (
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/Shuushi0/AutoDPI/internal/paths"
)

func canShowIcon(p paths.Set) bool {
	_, err := os.Stat(TrayPath(p))
	return err == nil
}

// showIcon starts the tray app with --problem in the session of whoever is
// at the screen, with that user's own (unelevated) token: the service runs
// as SYSTEM, and a tray app of SYSTEM's would show on no one's screen. A
// copy that runs already leaves at once without a word (the tray's main).
func showIcon(p paths.Set) error {
	session := windows.WTSGetActiveConsoleSessionId()
	if session == 0xFFFFFFFF {
		return errors.New("no one is at the screen")
	}
	var tok windows.Token
	if err := windows.WTSQueryUserToken(session, &tok); err != nil {
		return err // nobody signed in (the sign-in screen), for one
	}
	defer tok.Close()
	// The user's own environment: without it the tray app would get the
	// service's (SYSTEM's), and look for its settings in the wrong place.
	var env *uint16
	if err := windows.CreateEnvironmentBlock(&env, tok, false); err != nil {
		return err
	}
	defer windows.DestroyEnvironmentBlock(env)
	exe := TrayPath(p)
	line, err := windows.UTF16PtrFromString(windows.EscapeArg(exe) + " --problem")
	if err != nil {
		return err
	}
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
	desk, _ := windows.UTF16PtrFromString(`winsta0\default`)
	si := windows.StartupInfo{Desktop: desk}
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	flags := uint32(windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_NEW_PROCESS_GROUP)
	// Out of the service's job, if it has one: the icon is the user's and
	// must not end with a restart of the service.
	err = windows.CreateProcessAsUser(tok, nil, line, nil, nil, false, flags|windows.CREATE_BREAKAWAY_FROM_JOB, env, dir, &si, &pi)
	if err != nil {
		err = windows.CreateProcessAsUser(tok, nil, line, nil, nil, false, flags, env, dir, &si, &pi)
	}
	if err != nil {
		return err
	}
	windows.CloseHandle(pi.Thread)
	windows.CloseHandle(pi.Process)
	return nil
}
