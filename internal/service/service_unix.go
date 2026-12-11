//go:build !windows

package service

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/fsx"
	"github.com/Shuushi0/AutoDPI/internal/i18n"
	"github.com/Shuushi0/AutoDPI/internal/launchd"
	"github.com/Shuushi0/AutoDPI/internal/paths"
	"github.com/Shuushi0/AutoDPI/internal/update"
)

// Kind names the service manager entry in doctor's output.
func Kind() string { return i18n.T("launchd görevi", "launchd job") }

// InstallHint is how the service is installed.
func InstallHint() string { return i18n.T("AutoDPI'da Kur'a basın", "press Install in AutoDPI") }

// LogPath is where the installed daemon writes its log.
func LogPath(paths.Set) string { return launchd.DaemonLog }

func Install(p paths.Set, self string) error { return launchd.Install(p, self) }

func Uninstall(p paths.Set, purge bool) error {
	err := launchd.Uninstall(p, purge)
	if err == nil {
		_ = os.Remove(agentPath) // the app is no longer opened at login
		if purge {
			// Purge means nothing of AutoDPI stays: the app that install
			// put into /Applications goes too (it stays on a plain
			// uninstall, where the lists are kept for the next install), and
			// so does what it keeps in the users' folders.
			removeApp()
		}
		removeUserTraces(purge)
	}
	return err
}

// removeApp closes the menu bar app and deletes it. Only the copy install
// put down (update.AppPath), never one somewhere else.
func removeApp() {
	if _, err := os.Stat(update.AppPath); err != nil {
		return
	}
	_ = runApp("/usr/bin/pkill", "-f", "^"+regexp.QuoteMeta(update.AppPath)+"/Contents/MacOS/")
	waitAppGone()
	_ = os.RemoveAll(update.AppPath)
}

// agentPath is the launchd agent that opens the menu bar app when a user
// logs in. Without it the app was gone after every restart of the computer
// until someone opened it from /Applications by hand. It is an ordinary login
// item: it shows under System Settings > General > Login Items, where it can
// be switched off. A variable so that tests write elsewhere.
var agentPath = "/Library/LaunchAgents/com.autodpi.menubar.plist"

// The entry runs the app's own program, not `open -g <app>`: macOS names a
// login item after the program it runs, so with `open` it showed as "open",
// with a gear, both in Login Items and in the "can run in the background"
// notice every install brings up. AssociatedBundleIdentifiers ties the entry
// to the app as well, for the macOS versions that go by it.
const agentPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>com.autodpi.menubar</string>
	<key>AssociatedBundleIdentifiers</key>
	<array>
		<string>com.autodpi.menubar</string>
	</array>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>--login</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>ProcessType</key>
	<string>Interactive</string>
	<key>LimitLoadToSessionType</key>
	<string>Aqua</string>
</dict>
</plist>
`

// agentProgram is the program inside the app that the login entry runs.
func agentProgram() string {
	return filepath.Join(update.AppPath, "Contents", "MacOS", "AutoDPI")
}

// agentXML is the login entry as this version writes it.
func agentXML() []byte {
	esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(agentProgram())
	return []byte(fmt.Sprintf(agentPlist, esc))
}

// agentIsOld reports an entry an earlier version wrote: it opened the app
// with /usr/bin/open (see agentPlist). Anything else, the user's own edit
// included, is left as it is.
func agentIsOld(b []byte) bool {
	s := string(b)
	return strings.Contains(s, "<string>com.autodpi.menubar</string>") &&
		strings.Contains(s, "<string>/usr/bin/open</string>")
}

// EnsureLoginAgent gives an install that predates the login agent one, once:
// a copy that updated itself never ran `install` again. The mark keeps it to
// that one time, so an agent the user removed stays removed.
//
// An entry an earlier version wrote is brought up to date at every start,
// mark or not: a copy that updated itself kept the one that showed as "open".
func EnsureLoginAgent(p paths.Set) {
	if os.Geteuid() != 0 || !p.System || p.Support == "" {
		return
	}
	if b, err := os.ReadFile(agentPath); err == nil && agentIsOld(b) {
		if _, err := os.Stat(agentProgram()); err == nil { // not for an app that is gone
			installAgent()
		}
	}
	mark := filepath.Join(p.Support, ".login-agent")
	if _, err := os.Stat(mark); err == nil {
		return
	}
	if _, err := os.Stat(update.AppPath); err != nil {
		return // no app here: nothing to open
	}
	if _, err := os.Stat(agentPath); err != nil {
		installAgent()
		if p.Support != "" && os.Geteuid() == 0 {
			_ = os.WriteFile(filepath.Join(p.Support, ".login-agent"), nil, 0o644) // see EnsureLoginAgent
		}
	}
	_ = os.WriteFile(mark, nil, 0o644)
}

// RefreshJob brings the service manager's entry up to date for a copy that
// updated itself (see launchd.Refresh).
func RefreshJob(p paths.Set) {
	if p.System {
		launchd.Refresh(p)
	}
}

// installAgent writes the login agent. Best effort: the app is installed and
// opens from /Applications either way.
func installAgent() {
	if os.Geteuid() != 0 {
		return
	}
	if err := fsx.WriteFile(agentPath, agentXML(), 0o644); err != nil {
		return
	}
	_ = os.Chown(agentPath, 0, 0)
}

// runApp runs the commands that restart the menu bar app; tests replace it.
var runApp = func(name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second) // none of them takes a second, unless it hangs
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Run()
}

// InstallTray puts the menu bar app from next to self into /Applications. The
// running copy is closed only after the new one is in place, so a failed copy
// leaves it alone. It reports ErrTrayAbsent when there is nothing to install,
// as with `sudo autodpi install` from the installed binary.
func InstallTray(p paths.Set, self string) error {
	src := filepath.Join(filepath.Dir(self), filepath.Base(update.AppPath))
	if _, err := os.Stat(src); err != nil || src == update.AppPath {
		return ErrTrayAbsent
	}
	uid, user := sudoUser()
	// Theirs to delete, like a dragged copy.
	if err := update.ReplaceTree(p, src, update.AppPath, uid); err != nil {
		return err
	}
	installAgent()
	if user != "" {
		restartApp(uid, user)
	}
	return nil
}

// InstallAppFrom is InstallTray for an install the app itself started (its
// Install button): app is the bundle that asked, uid the user it runs as.
// The app carries the program inside it, so there is nothing "next to self".
//
// An app that already sits in /Applications (dragged there from the disk
// image) only gets its login entry: it is the copy that is running and
// asking. One opened from anywhere else (the disk image itself, Downloads)
// is put into /Applications and opened from there for that user; the copy
// that asked closes itself.
func InstallAppFrom(p paths.Set, app string, uid int) error {
	app = filepath.Clean(app)
	if fi, err := os.Stat(filepath.Join(app, "Contents", "MacOS")); err != nil || !fi.IsDir() || filepath.Ext(app) != ".app" {
		return fmt.Errorf(i18n.T("%s bir uygulama paketi değil", "%s is not an app bundle"), app)
	}
	if same, _ := sameFile(app, update.AppPath); same {
		installAgent()
		return nil
	}
	if err := update.ReplaceTree(p, app, update.AppPath, uid); err != nil { // theirs to delete, like a dragged copy
		return err
	}
	installAgent()
	// A second copy beside the installed one ("AutoDPI 2.app", from Finder's
	// "Keep Both") has done its work: left there, there would be two
	// AutoDPIs in Applications from now on, one of which is the old name.
	if filepath.Dir(app) == filepath.Dir(update.AppPath) && strings.HasPrefix(filepath.Base(app), "AutoDPI") {
		_ = os.RemoveAll(app)
	}
	if uid > 0 {
		restartApp(uid, "#"+strconv.Itoa(uid))
	}
	return nil
}

// sameFile reports whether two paths are the same place (also through a
// link, or written differently).
func sameFile(a, b string) (bool, error) {
	fa, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	fb, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	return os.SameFile(fa, fb), nil
}

// TrayInstalledText is what install says once the app is in place.
func TrayInstalledText() string {
	return i18n.T("menü çubuğu uygulaması kuruldu: ", "menu bar app installed: ") + update.AppPath
}

// TrayFailedText is install's warning when the app could not be put in place.
func TrayFailedText() string {
	return i18n.T("menü çubuğu uygulaması kurulamadı", "the menu bar app was not installed")
}

// sudoUser is the person behind sudo; "" for a plain root shell, where there
// is no way to tell whose session the app belongs in.
func sudoUser() (int, string) {
	uid, err := strconv.Atoi(os.Getenv("SUDO_UID"))
	user := os.Getenv("SUDO_USER")
	if err != nil || uid <= 0 || user == "" {
		return 0, ""
	}
	return uid, user
}

// restartApp closes the running copy and opens the new one in the user's
// session and as the user, never as root. A failure is not worth a warning:
// the app is installed and opens from /Applications.
func restartApp(uid int, user string) {
	running := "^" + regexp.QuoteMeta(update.AppPath) + "/Contents/MacOS/"
	if runApp("/usr/bin/pkill", "-f", running) == nil {
		// open would only bring a copy that is still closing to the front.
		for range 30 {
			if runApp("/usr/bin/pgrep", "-f", running) != nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	// --takeover: the copy that asked for the install may still be running
	// (from the disk image, say) and quits in a moment; the new one waits
	// for it instead of handing over to it (see the app's main.swift).
	_ = runApp("/bin/launchctl", "asuser", strconv.Itoa(uid), "/usr/bin/sudo", "-u", user, "/usr/bin/open", update.AppPath, "--args", "--takeover")
}

// Describe returns the job's state, "" when it is not installed.
func Describe() string {
	jp := launchd.Print()
	if jp == "" {
		return ""
	}
	if st := jobState(jp); st != "" {
		return stateText(st)
	}
	return i18n.T("yüklü", "loaded")
}

// jobState picks the job's own state ("running") out of `launchctl print`:
// the line indented by exactly one tab. Nested blocks (resource and jetsam
// coalitions) have "state =" lines of their own.
func jobState(print string) string {
	for _, ln := range strings.Split(print, "\n") {
		if v, ok := strings.CutPrefix(ln, "\tstate ="); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// Supervised reports whether launchd runs this process as the installed job,
// which it starts again after a non-zero exit (KeepAlive). launchd sets
// XPC_SERVICE_NAME to the job's label; a shell has it unset, Terminal sets it
// to "0".
func Supervised() bool { return os.Getenv("XPC_SERVICE_NAME") == paths.Label }

// Run runs the daemon body. launchd needs nothing special: it signals the
// process, which ends ctx.
func Run(ctx context.Context, body func(context.Context) error) error { return body(ctx) }

// AfterTrial cleans up after a trial run (the app's "Try for 5 minutes") of
// a copy that was never installed: the helpers it unpacked and its run
// directory. The learned list stays for a later install, as on Windows.
// With AutoDPI installed meanwhile nothing is touched.
func AfterTrial(p paths.Set) {
	if Describe() != "" {
		return
	}
	_ = os.RemoveAll(p.Bin)
	_ = os.RemoveAll(p.Run)
	_ = os.Remove(p.Support) // only when nothing else is in it
}

// IsRestart is Windows': launchd restarts the job itself after the exit.
var IsRestart func(error) bool

// RestartService is Windows' helper; launchd needs none.
func RestartService() error { return nil }

// StopConflicts has nothing to stop on macOS: the DPI tools there are
// proxies and do not get in the way (sysx.ConflictingTool).
func StopConflicts() ([]string, error) { return nil, nil }
