package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/Shuushi0/AutoDPI/internal/paths"
	"github.com/Shuushi0/AutoDPI/internal/selfcheck"
	"github.com/Shuushi0/AutoDPI/internal/sysx"
)

const (
	profilesKey = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList`
	// approvedKey is where Windows notes that a sign-in entry was switched
	// off (Task Manager > Startup apps); it outlives the entry.
	approvedKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	// iconsKey lists every notification area icon Windows 11 has seen, for
	// Settings > Taskbar > Other system tray icons.
	iconsKey = `Control Panel\NotifyIconSettings`
	// toastsKey holds the notification settings per program, named by its
	// path with the known folder's ID in front (here C:\ProgramData).
	toastsKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\Notifications\Settings\{62AB5D82-FDC1-4DC3-A9DD-070D1D495D97}\AutoDPI`
)

// setupNames are the file names the tray app runs under.
var setupNames = []string{trayName, "AutoDPI Setup.exe"}

// tempTraces are files in a user's temporary folder that nobody needs once
// the program that wrote them is gone.
func tempTraces(temp string) []trace {
	out := []trace{
		{path: temp + "autodpi-setup-*.txt"},
		{path: temp + "autodpi-uninstall-*.txt"},
		{path: temp + "autodpi-config-*.json"},
		{path: temp + "autodpi-lab-*"},
		{path: temp + "autodpi-bin"},
		{path: temp + selfcheck.Prefix + "*"},
		{path: temp + "autodpi-uninstall.exe", once: true}, // it may be what asked for the removal, and deletes itself then
	}
	for _, sum := range TrayIcons {
		out = append(out, trace{path: temp + "systray_temp_icon_" + sum})
	}
	return out
}

const (
	userFolder = "AppData/Local/AutoDPI"
	userTemp   = "AppData/Local/Temp/"
	// browserLock is Chromium's, in the folder of the window's browser data.
	browserLock = "EBWebView/lockfile"
)

// cacheTraces are what a removal that keeps the lists deletes as well: it
// holds no choice of the user's.
var cacheTraces = append([]trace{
	{path: userFolder + "/WebView2", lock: browserLock}, // the window's browser data
	{path: userFolder + "/bin"},                         // helpers doctor and lab unpacked (embedded.UserDir)
	{path: userFolder, onlyEmpty: true},
}, tempTraces(userTemp)...)

// allTraces is for deleting everything: the icon's settings, and copies of
// the settings file that could not be read (ui.KeepOld), go too.
var allTraces = append([]trace{
	{path: userFolder, lock: "WebView2/" + browserLock},
	{path: userTemp + brokenConfigs},
}, tempTraces(userTemp)...)

// driverTraces are the packet driver sing-box unpacked (tlsspoof's decoys),
// in the cache of the account it ran as: the service's own (systemprofile is
// in ProfileList too), or a user's after a measurement. It is unpacked again
// by whatever sing-box wants it next.
var driverTraces = []trace{
	{path: "AppData/Local/sing-box/windivert"},
	{path: "AppData/Local/sing-box", onlyEmpty: true},
}

// removeUserTraces removes what AutoDPI keeps outside the service's folder,
// in every user's profile, and with everything also what Windows noted about
// it in the registry. The service, the installed tray app and the driver
// have been stopped by now.
func removeUserTraces(p paths.Set, everything bool) {
	traces := cacheTraces
	if everything {
		traces = allTraces
	}
	wait := 5 * time.Second
	if self, err := os.Executable(); OutFile != "" && err == nil && !strings.EqualFold(filepath.Dir(self), filepath.Clean(p.Support)) {
		// Asked for by the window of an unpacked folder, which is open and
		// uses its browser data: it deletes that itself when it closes
		// (RemoveOwnTraces).
		wait = time.Second
	}
	homes := profiles()
	removeDriverTraces(p, homes)
	removeTracesWithin(homes, traces, wait)
	removeOwnTemp(everything)
	if everything {
		purgeRegistry()
	}
}

// removeOwnTemp covers a temporary folder somewhere else (TEMP set by the
// user); the permission prompt keeps the user's own.
func removeOwnTemp(everything bool) {
	traces := tempTraces("")
	if everything {
		traces = append(traces, trace{path: brokenConfigs})
	}
	removeTraces(os.TempDir(), traces)
}

func removeDriverTraces(p paths.Set, homes []string) {
	if !sysx.ForeignSingBox(p.Bin) {
		removeTracesWithin(homes, driverTraces, time.Second)
	}
}

// RemoveOwnTraces deletes the signed-in user's own traces, for the window
// that asked for the removal and was using them.
func RemoveOwnTraces(everything bool, wait time.Duration) {
	home, err := windows.KnownFolderPath(windows.FOLDERID_Profile, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return
	}
	if !everything {
		removeTracesWithin([]string{home}, cacheTraces, wait)
		removeOwnTemp(false)
		return
	}
	removeTracesWithin([]string{home}, allTraces, wait)
	removeOwnTemp(true)
	purgeUserRegistry(registry.CURRENT_USER, "") // its icon was there until now
}

// profiles are the profile folders of the accounts on this computer, the
// service accounts' included.
func profiles() []string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, profilesKey, registry.READ)
	if err != nil {
		return nil
	}
	defer k.Close()
	sids, _ := k.ReadSubKeyNames(-1)
	var out []string
	for _, sid := range sids {
		s, err := registry.OpenKey(k, sid, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		dir, typ, err := s.GetStringValue("ProfileImagePath")
		s.Close()
		if err != nil || dir == "" {
			continue
		}
		if typ == registry.EXPAND_SZ {
			if x, err := registry.ExpandString(dir); err == nil {
				dir = x
			}
		}
		if filepath.IsAbs(dir) {
			out = append(out, dir)
		}
	}
	return out
}

// purgeRegistry removes what Windows noted about AutoDPI under its settings,
// for this computer and for every user who is signed in (the others' settings
// are not loaded).
func purgeRegistry() {
	deleteValue(registry.LOCAL_MACHINE, approvedKey, runValue)
	sids, _ := registry.USERS.ReadSubKeyNames(-1)
	for _, sid := range sids {
		if !strings.HasPrefix(sid, "S-1-5-21-") && !strings.HasPrefix(sid, "S-1-12-1-") || strings.HasSuffix(sid, "_Classes") {
			continue // people only: local and domain accounts, Entra ID accounts
		}
		purgeUserRegistry(registry.USERS, sid+`\`)
	}
}

func purgeUserRegistry(root registry.Key, prefix string) {
	deleteValue(root, prefix+approvedKey, runValue)
	deleteIcons(root, prefix+iconsKey)
	_ = deleteTree(root, prefix+toastsKey)
}

func deleteValue(root registry.Key, path, name string) {
	if k, err := registry.OpenKey(root, path, registry.SET_VALUE); err == nil {
		_ = k.DeleteValue(name)
		k.Close()
	}
}

// deleteIcons removes the entries of our icon from the list of notification
// area icons at path, told by the program's file name.
func deleteIcons(root registry.Key, path string) {
	k, err := registry.OpenKey(root, path, registry.READ)
	if err != nil {
		return
	}
	defer k.Close()
	ids, _ := k.ReadSubKeyNames(-1)
	for _, id := range ids {
		e, err := registry.OpenKey(k, id, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		exe, _, err := e.GetStringValue("ExecutablePath")
		e.Close()
		if err != nil {
			continue
		}
		for _, n := range setupNames {
			if strings.EqualFold(filepath.Base(exe), n) {
				_ = deleteTree(k, id)
				break
			}
		}
	}
}

// deleteTree deletes a key with everything under it.
func deleteTree(root registry.Key, path string) error {
	k, err := registry.OpenKey(root, path, registry.READ)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	subs, _ := k.ReadSubKeyNames(-1)
	k.Close()
	for _, s := range subs {
		if err := deleteTree(root, path+`\`+s); err != nil {
			return err
		}
	}
	return registry.DeleteKey(root, path)
}
