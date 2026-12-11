package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"github.com/Shuushi0/AutoDPI/internal/i18n"
	"github.com/Shuushi0/AutoDPI/internal/ipc"
	"github.com/Shuushi0/AutoDPI/internal/paths"
	"github.com/Shuushi0/AutoDPI/internal/report"
	"github.com/Shuushi0/AutoDPI/internal/selfcheck"
	"github.com/Shuushi0/AutoDPI/internal/service"
	"github.com/Shuushi0/AutoDPI/internal/sysx"
	"github.com/Shuushi0/AutoDPI/internal/ui"
	"github.com/Shuushi0/AutoDPI/internal/update"
	"github.com/Shuushi0/AutoDPI/internal/version"
)

// Setup from this window. Installing, updating, removing, the five-minute
// trial, the support report, the emergency brake and stopping GoodbyeDPI or
// zapret were the keys of a console menu, now gone; here they are buttons of
// the window that opens when "AutoDPI Setup.exe" is double-clicked in the
// folder it was unpacked into, and of the tray window after that. Each runs autodpi.exe (the program next to this
// one) as administrator, through the Windows permission prompt.

// cli is autodpi.exe next to this program: the unpacked folder's, or the
// installed one when this is the installed tray app.
func (a *app) cli() (string, error) {
	if a.self != "" {
		p := filepath.Join(filepath.Dir(a.self), "autodpi.exe")
		// Not this program itself: Windows does not tell "AutoDPI.exe" from
		// "autodpi.exe", and a copy of the tray app under that name found
		// itself here, ran itself elevated and reported "installed".
		if fi, err := os.Stat(p); err == nil && !(a.selfFile != nil && os.SameFile(fi, a.selfFile)) {
			return p, nil
		}
	}
	// It is going to run as administrator: not what somebody else put in the
	// install folder before there was an install.
	if p := paths.Default().Installed; p != "" && sysx.TrustedProgram(p) == nil {
		return p, nil
	}
	return "", errors.New(i18n.T("program dosyaları eksik: \"AutoDPI Setup\"ı, indirdiğiniz klasörün içinden açın (klasörün tamamı çıkarılmış olmalı)",
		"program files are missing: open \"AutoDPI Setup\" from inside the folder you downloaded (the whole folder must be extracted)"))
}

// inFolder reports whether this is a copy run from an unpacked folder, as
// against the tray app that install put into the service's folder.
func (a *app) inFolder() bool {
	if a.self == "" {
		return false
	}
	return !strings.EqualFold(filepath.Clean(a.self), filepath.Clean(service.TrayPath(paths.Default())))
}

// folderUpdate is what a copy opened from an unpacked folder knows about the
// AutoDPI already installed, when it can update it.
type folderUpdate struct {
	have   string // the installed version
	same   bool   // the same version, another build
	repair bool   // the installed program is gone (an antivirus took it)
}

// updateFrom tells whether this copy, opened from an unpacked folder, should
// offer to update the installed AutoDPI: it is a newer version, or the same
// version built differently. Never an older one. Before, opening "AutoDPI
// Setup" from a newer download only brought up the installed copy's window,
// and a version downloaded by hand went in only after removing the old one
// (the command-line menu's "install / update" did it).
func updateFrom(self string) *folderUpdate {
	p := paths.Default()
	if self == "" || strings.EqualFold(filepath.Clean(self), filepath.Clean(service.TrayPath(p))) || service.Describe() == "" {
		return nil
	}
	mine := filepath.Join(filepath.Dir(self), "autodpi.exe")
	if _, err := os.Stat(mine); err != nil {
		return nil // not the unpacked folder: there is nothing here to install
	}
	if _, err := os.Stat(p.Installed); errors.Is(err, os.ErrNotExist) {
		// The service is there and its program is not. The installed window
		// can do nothing without it and sends people here; this copy used to
		// bring up that same window again.
		return &folderUpdate{have: version.Version, repair: true}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.Installed, "version")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.Output()
	f := strings.Fields(string(out))
	if err != nil || len(f) < 2 || f[0] != "autodpi" {
		return nil
	}
	switch c := update.Compare(version.Version, f[1]); {
	case c > 0:
		return &folderUpdate{have: f[1]}
	case c == 0 && !sameFile(mine, p.Installed):
		return &folderUpdate{have: f[1], same: true}
	}
	return nil
}

// sameFile reports whether two files hold the same bytes.
func sameFile(a, b string) bool {
	sum := func(path string) []byte {
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return nil
		}
		return h.Sum(nil)
	}
	x, y := sum(a), sum(b)
	return x != nil && bytes.Equal(x, y)
}

// commandLine joins arguments into the one string the permission prompt
// takes, each quoted the way Windows programs read them back.
func commandLine(args ...string) string {
	q := make([]string, len(args))
	for i, s := range args {
		q[i] = syscall.EscapeArg(s)
	}
	return strings.Join(q, " ")
}

// elevated runs a command of autodpi.exe as administrator and waits for it.
// What the program printed comes back as the error when it failed: the
// prompt itself returns only an exit code.
func (a *app) elevated(args ...string) error {
	exe, err := a.cli()
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("", "autodpi-setup-*.txt")
	if err != nil {
		return err
	}
	out := f.Name()
	f.Close()
	defer os.Remove(out)
	code, err := ui.RunElevated(exe, commandLine(append([]string{"logged", out}, args...)...), true)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return denied{errors.New(i18n.T("yönetici izni verilmedi; hiçbir şey değiştirilmedi", "administrator permission was not given; nothing was changed"))}
	}
	if err != nil {
		return err
	}
	if code != 0 {
		return errors.New(said(out, code))
	}
	return nil
}

// elevatedOut is elevated for a command whose output is the answer (the
// checks, a measurement): what it printed, when it worked.
func (a *app) elevatedOut(args ...string) (string, error) {
	exe, err := a.cli()
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "autodpi-setup-*.txt")
	if err != nil {
		return "", err
	}
	out := f.Name()
	f.Close()
	defer os.Remove(out)
	code, err := ui.RunElevated(exe, commandLine(append([]string{"logged", out}, args...)...), true)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return "", denied{errors.New(i18n.T("yönetici izni verilmedi", "administrator permission was not given"))}
	}
	if err != nil {
		return "", err
	}
	b, _ := os.ReadFile(out)
	if code != 0 && !(len(args) > 0 && args[0] == "doctor") { // doctor exits 1 when a check failed, and still answers
		return "", errors.New(said(out, code))
	}
	return string(b), nil
}

// checks runs `autodpi doctor` for the settings page (Maintenance), as
// administrator: several checks need it, and the page's own copy of the
// program, the tray app, cannot run them.
func (a *app) checks() []ui.Check {
	out, err := a.elevatedOut("doctor", "--json")
	var cs []ui.Check
	if err == nil {
		err = json.Unmarshal([]byte(out), &cs)
	}
	if err != nil {
		return []ui.Check{{Name: i18n.T("denetimler", "the checks"), Detail: err.Error()}}
	}
	return cs
}

// lab measures a site for the settings page (List > Check a site >
// Measure in detail), as administrator: tlsspoof's decoys need it. It works
// before the install too, and during the five-minute trial.
func (a *app) lab(_ context.Context, host string) (string, error) {
	return a.elevatedOut("lab", host)
}

// stopConflicts stops GoodbyeDPI and zapret through the permission prompt.
func (a *app) stopConflicts() error {
	return a.elevated("stop-conflicts")
}

// denied is the permission prompt answered with No, or left until it went
// away by itself.
type denied struct{ error }

// said is the end of what a failed command printed, without the program's
// own "error: " in front; the exit code when it printed nothing.
func said(file string, code uint32) string {
	b, _ := os.ReadFile(file)
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(b), "\r\n", "\n")), "\n")
	if len(lines) > 4 {
		lines = lines[len(lines)-4:]
	}
	s := strings.TrimSpace(strings.Join(lines, " "))
	for _, p := range []string{"hata: ", "error: "} {
		s = strings.TrimPrefix(s, p)
	}
	if s == "" {
		return fmt.Sprintf(i18n.T("işlem tamamlanamadı (kod %d)", "it did not finish (code %d)"), code)
	}
	return s
}

// install installs the service with the program in this folder. A copy run
// from the folder then hands over to the tray app the install put in place,
// so the folder can be deleted.
func (a *app) install() error {
	if err := a.elevated("install"); err != nil {
		return err
	}
	if a.inFolder() {
		// The service went in; the icon's program may not have (install
		// only warns about it). Handing over to the old icon then ran the
		// old program against the new service without a word.
		tray := service.TrayPath(paths.Default())
		if !sameFile(filepath.Join(filepath.Dir(a.self), "autodpi-tray.exe"), tray) {
			return errors.New(i18n.T("servis kuruldu, ama simge programı yerine konamadı (açık bir AutoDPI penceresi tutuyor olabilir). Pencereleri kapatıp yeniden deneyin.",
				"the service was installed, but the icon's program could not be put in place (an open AutoDPI window may hold it). Close the windows and try again."))
		}
		go func() { time.Sleep(1200 * time.Millisecond); a.handOver(tray) }()
	} else {
		go func() { time.Sleep(3 * time.Second); a.refresh() }()
	}
	return nil
}

// handOver starts the tray app at path, which opens its window, and closes
// this one. When it cannot be started this copy stays.
func (a *app) handOver(path string) {
	if _, err := os.Stat(path); err != nil {
		a.refresh()
		return
	}
	cmd := exec.Command(path, "--restarted", "--open")
	if err := cmd.Start(); err != nil {
		a.refresh()
		return
	}
	a.selfFile = nil // once
	windows.CloseHandle(trayMutex)
	trayMutex = 0
	a.quit()
}

// uninstall removes the service; with purge the learned lists and the logs
// go too. The installed tray app goes with it, so that copy closes.
func (a *app) uninstall(purge bool) error {
	exe, err := a.cli()
	if err != nil {
		exe = "" // its own program is gone: see removal
	}
	if err := removal(exe, purge); err != nil {
		return err
	}
	if !a.inFolder() {
		go func() { time.Sleep(1200 * time.Millisecond); a.quit() }()
	} else {
		a.removed.Store(true) // see removeOwn
		a.purged.Store(purge)
		go func() { time.Sleep(2 * time.Second); a.refresh() }()
	}
	return nil
}

// removal removes AutoDPI through the permission prompt: with the program at
// exe, or, when there is none (an antivirus took it), with the installed tray
// app, which carries the same code. Whoever wants AutoDPI gone is not sent to
// look for the folder it came from.
//
// The tray app also steps in when the program is there and Windows will not
// start it (an antivirus holds it).
func removal(exe string, purge bool) error {
	err := removeWith(exe, purge)
	if err == nil || errors.As(err, new(denied)) || errors.As(err, new(refused)) {
		return err
	}
	tray := service.TrayPath(paths.Default())
	if exe != "" && sysx.TrustedProgram(tray) == nil {
		return removeWith("", purge)
	}
	if _, serr := os.Stat(tray); serr != nil && service.Describe() == "" {
		return nil // nothing is left: it was removed meanwhile (asked for twice)
	}
	return err
}

// refused is a removal that ran and said why it could not finish.
type refused struct{ error }

func removeWith(exe string, purge bool) error {
	f, err := os.CreateTemp("", "autodpi-uninstall-*.txt")
	if err != nil {
		return err
	}
	out := f.Name()
	f.Close()
	defer os.Remove(out)
	args := []string{"logged", out, "uninstall"}
	if exe == "" {
		// Only the installed one: nobody else can have changed it.
		exe = service.TrayPath(paths.Default())
		if err := sysx.TrustedProgram(exe); err != nil {
			return err
		}
		args = []string{"--remove", out}
	}
	if purge {
		args = append(args, "--purge")
	}
	code, err := ui.RunElevated(exe, commandLine(args...), true)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return denied{errors.New(i18n.T("yönetici izni verilmedi; hiçbir şey değiştirilmedi", "administrator permission was not given; nothing was changed"))}
	}
	if err != nil {
		return err
	}
	if code != 0 {
		return refused{errors.New(said(out, code))}
	}
	return nil
}

// runRemove is the elevated half of removal when the tray app does it.
func runRemove(out string, purge bool) int {
	service.OutFile = out
	p := paths.Default()
	if err := service.Uninstall(p, purge); err != nil {
		_ = os.WriteFile(out, []byte(err.Error()), 0o600)
		return 1
	}
	selfcheck.Sweep(p.Support, 0)
	_ = os.Remove(out) // whoever asked may be gone with the rest
	return 0
}

// removeOwn runs as this program ends. When AutoDPI was removed from the
// window of an unpacked folder, that window was still using its browser data
// in the user's profile: it goes now. Not when AutoDPI was installed again
// in the meantime.
func (a *app) removeOwn() {
	if a.removed.Load() && service.Describe() == "" {
		service.RemoveOwnTraces(a.purged.Load(), 8*time.Second)
	}
}

// trial runs the service for five minutes without installing it: it stops by
// itself and puts everything back. Only from an unpacked folder.
func (a *app) trial() error {
	exe, err := a.cli()
	if err != nil {
		return err
	}
	if service.Describe() != "" {
		return errors.New(i18n.T("AutoDPI zaten kurulu; deneme, kurmadan önce içindir", "AutoDPI is installed already; the trial is for before installing"))
	}
	log := filepath.Join(filepath.Dir(exe), "deneme.log")
	_, err = ui.RunElevated(exe, commandLine("daemon", "--for", "5m", "-v", "--log-file", log), false)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return errors.New(i18n.T("yönetici izni verilmedi; deneme başlamadı", "administrator permission was not given; the trial did not start"))
	}
	if err != nil {
		return err
	}
	go func() { time.Sleep(4 * time.Second); a.refresh() }()
	return nil
}

// stopTrial ends a running five-minute trial the clean way: the service's
// own shutdown, which puts the network back and tidies up after itself, and
// needs no permission prompt. It waits until the trial's program is gone:
// that tidying up, run beside an install, would remove what the install
// had just put down.
func (a *app) stopTrial() error {
	exe, err := a.cli()
	if err != nil {
		return err
	}
	_ = ipc.Call(paths.Default().Sock, ipc.Request{Cmd: "maint", Action: "shutdown"}, nil, 5*time.Second)
	for i := 0; i < 60 && sysx.RunningFrom(exe); i++ {
		time.Sleep(500 * time.Millisecond)
	}
	if sysx.RunningFrom(exe) {
		return errors.New(i18n.T("deneme durmadı; birkaç saniye sonra yeniden deneyin", "the trial did not stop; try again in a few seconds"))
	}
	go a.refresh()
	return nil
}

// brake runs the emergency brake: it stops everything and puts DNS back.
func (a *app) brake() error {
	const name = "restore-network.ps1"
	var script string
	for _, dir := range []string{filepath.Dir(a.self), paths.Default().Support} {
		if dir == "" || dir == "." {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			script = filepath.Join(dir, name)
			break
		}
	}
	if script == "" {
		return errors.New(i18n.T("acil fren betiği (restore-network.ps1) bulunamadı", "the emergency brake script (restore-network.ps1) was not found"))
	}
	sys, err := windows.GetSystemDirectory() // not from PATH: this runs elevated
	if err != nil {
		return err
	}
	ps := filepath.Join(sys, "WindowsPowerShell", "v1.0", "powershell.exe")
	code, err := ui.RunElevated(ps, commandLine("-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script), true)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return errors.New(i18n.T("yönetici izni verilmedi; hiçbir şey değiştirilmedi", "administrator permission was not given; nothing was changed"))
	}
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf(i18n.T("acil fren tamamlanamadı (kod %d)", "the emergency brake did not finish (code %d)"), code)
	}
	go func() { time.Sleep(2 * time.Second); a.refresh() }()
	return nil
}

// supportReport writes the support report to the desktop. As administrator:
// the service's log is not for other accounts to read.
func (a *app) supportReport() error {
	_, err := a.writeReport()
	return err
}

// writeReport writes the support report to the desktop through the
// permission prompt and returns where it went. The settings page's
// Maintenance row comes here too.
func (a *app) writeReport() (string, error) {
	desktop, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0)
	if err != nil || desktop == "" {
		if desktop, err = os.UserHomeDir(); err != nil {
			return "", err
		}
	}
	name := report.Name()
	file := filepath.Join(desktop, name)
	if err := a.elevated("report", "-o", file); err != nil {
		if errors.As(err, new(denied)) { // "nothing was changed" says nothing about the report
			return "", errors.New(i18n.T("yönetici izni verilmedi; rapor oluşturulmadı", "administrator permission was not given; no report was made"))
		}
		return "", err
	}
	setupErrMu.Lock()
	doneReport = name
	setupErrMu.Unlock()
	return file, nil
}

// runUninstall is "Uninstall" in Settings > Apps: it asks, then removes the
// service through the permission prompt, keeping the learned lists for a
// later install (the window's power menu offers to delete them too). The
// removal ends every copy of the installed tray app, this one as well, so
// a message afterwards shows only when something went wrong.
func runUninstall() int {
	// The removal ends every running copy of the installed tray app, this
	// one too, so it could never say that it was done. It goes on from a
	// copy in the temp folder, which is left alone, and that copy says so.
	if self, err := os.Executable(); err == nil && strings.EqualFold(filepath.Clean(self), filepath.Clean(service.TrayPath(paths.Default()))) {
		tmp := filepath.Join(os.TempDir(), "autodpi-uninstall.exe")
		if copyFile(self, tmp) == nil {
			if exec.Command(tmp, "--uninstall").Start() == nil {
				return 0
			}
		}
		// No copy: the removal still works, only without the last word.
	}
	// The temp copy goes too, once it has ended, whatever the answer was.
	defer func() {
		if self, err := os.Executable(); err == nil && strings.EqualFold(filepath.Base(self), "autodpi-uninstall.exe") {
			sysx.DeleteSoon(self, "")
		}
	}()
	p := paths.Default()
	exe := p.Installed
	if sysx.TrustedProgram(exe) != nil {
		exe = "" // the installed tray app removes the rest (removal)
		if _, err := os.Stat(service.TrayPath(p)); err != nil {
			_, _ = tell("AutoDPI", i18n.T("AutoDPI bu bilgisayarda kurulu görünmüyor.", "AutoDPI does not seem to be installed on this computer."))
			return 1
		}
	}
	if !askNo("AutoDPI", i18n.T("AutoDPI kaldırılsın mı?\n\nServis durdurulur ve kaldırılır, ağ ayarlarınız eski hâline döner.",
		"Remove AutoDPI?\n\nThe service is stopped and removed, and your network settings go back to what they were.")) {
		return 1
	}
	purge := askNo("AutoDPI", i18n.T("Öğrenilen listeler, günlükler ve ayarlar da silinsin mi?\n\nEvet: AutoDPI'ın bu bilgisayarda tuttuğu her şey silinir.\nHayır: sonraki bir kurulum için saklanır.",
		"Delete the learned lists, the logs and the settings too?\n\nYes: everything AutoDPI keeps on this computer is deleted.\nNo: they are kept for a later install."))
	if err := removal(exe, purge); errors.As(err, new(denied)) {
		_, _ = tell("AutoDPI", i18n.T("Yönetici izni verilmedi; AutoDPI kaldırılmadı.", "Administrator permission was not given; AutoDPI was not removed."))
		return 1
	} else if err != nil {
		_, _ = tell("AutoDPI", i18n.T("AutoDPI kaldırılamadı: ", "AutoDPI was not removed: ")+err.Error())
		return 1
	}
	// A tester never saw this box although the copy went on to delete
	// itself: it closed, or never opened, before anyone could read it. Such
	// a box is shown once more; the log, which the removal keeps, says what
	// became of it.
	msg := i18n.T("AutoDPI kaldırıldı. Ağ ayarlarınız eski hâline döndü.", "AutoDPI was removed. Your network settings are back to what they were.")
	if purge {
		msg = i18n.T("AutoDPI ve bütün verileri kaldırıldı. Ağ ayarlarınız eski hâline döndü.", "AutoDPI and all its data were removed. Your network settings are back to what they were.")
	}
	shown := time.Now()
	r, err := tell("AutoDPI", msg)
	if r == 0 || time.Since(shown) < 500*time.Millisecond {
		shown = time.Now()
		r, err = tell("AutoDPI", msg)
	}
	if f, ferr := os.OpenFile(paths.Default().Log, os.O_WRONLY|os.O_APPEND, 0); ferr == nil {
		fmt.Fprintf(f, "time=%s level=INFO msg=uninstalled message=%d after=%s err=%q\n",
			time.Now().Format("2006-01-02T15:04:05.000-07:00"), r, time.Since(shown).Round(100*time.Millisecond), fmt.Sprint(err))
		f.Close()
	}
	return 0
}

// copyFile copies src to dst, replacing it.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// The tray window is a process of its own that closes itself after half a
// minute out of sight, and it goes out of sight whenever something else is
// clicked (the permission prompt, for one). What a setup action said when it
// failed is kept here, for the window that opens next; so is the emergency
// brake or the support report having been done, which the window would
// otherwise forget along with its "done" line.
var (
	setupErrMu sync.Mutex
	setupErr   string
	errCount   int    // failed setup actions so far (setupErrCount)
	setupDone  string // "brake" or "report", until it is clicked away
	doneAt     time.Time
	doneReport string // the report's file name, as it was written
)

// setupErrCount counts the setup actions that failed so far.
func setupErrCount() int {
	setupErrMu.Lock()
	defer setupErrMu.Unlock()
	return errCount
}

func (a *app) setSetupErr(s string) {
	setupErrMu.Lock()
	setupErr = s
	if s == "" {
		setupDone, doneReport = "", ""
	}
	setupErrMu.Unlock()
}

// remember wraps a setup action so that its outcome outlives the window.
func (a *app) remember(name string, fn func() error) func() error {
	return func() error {
		a.busy.Add(1)
		defer a.busy.Add(-1)
		a.setSetupErr("")
		err := fn()
		setupErrMu.Lock()
		switch {
		case err != nil:
			setupErr = err.Error()
			errCount++
		case name == "brake" || name == "report":
			setupDone, doneAt = name, time.Now()
		}
		setupErrMu.Unlock()
		return err
	}
}

// underTemp reports whether path is in the temp folder.
func underTemp(path string) bool {
	tmp := strings.ToLower(filepath.Clean(os.TempDir())) + `\`
	return path != "" && strings.HasPrefix(strings.ToLower(filepath.Clean(path)), tmp)
}

// setupState is what the window needs to know to offer the right buttons.
func (a *app) setupState() map[string]any {
	_, err := a.cli()
	setupErrMu.Lock()
	last, done, name := setupErr, setupDone, doneReport
	// The report's line is news for a while, not for good: it stood in the
	// window for half an hour.
	if done == "report" && time.Since(doneAt) > 2*time.Minute {
		setupDone, done = "", ""
	}
	setupErrMu.Unlock()
	if name == "" {
		name = report.Name()
	}
	installed := service.Describe() != ""
	m := map[string]any{
		// Removing works without the program itself (removal).
		"remove":    err == nil || sysx.TrustedProgram(service.TrayPath(paths.Default())) == nil,
		"error":     last,
		"done":      done,
		"setup":     err == nil,
		"installed": installed,
		// Opened from inside the zip: Explorer unpacked this one file into
		// the temp folder, and the rest of the program is not beside it.
		"zip":     err != nil && !installed && underTemp(a.self),
		"folder":  a.inFolder(),
		"version": version.Version,
		"report":  name,
	}
	if a.upd != nil && m["installed"] == true { // removed meanwhile: a plain setup again
		m["update"], m["same"], m["repair"] = a.upd.have, a.upd.same, a.upd.repair
	}
	return m
}
