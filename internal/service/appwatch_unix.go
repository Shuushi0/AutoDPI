//go:build !windows

package service

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/i18n"
	"github.com/Shuushi0/AutoDPI/internal/launchd"
	"github.com/Shuushi0/AutoDPI/internal/paths"
	"github.com/Shuushi0/AutoDPI/internal/update"
)

// Throwing AutoDPI.app into the Trash looks like removing AutoDPI and is not:
// the service goes on running, and the only thing that could remove it has
// just been thrown away. The service is what is left to notice: when the app
// that was in /Applications is gone, it asks the person at the screen
// whether the service should go too, and removes itself on a yes. On a no it
// stays and does not ask again (until the app has been back and gone again).
//
// Never by itself: an app that was moved to another folder, or is being
// replaced by hand, is not a wish to remove the service.

const (
	// appGoneAfter is how long the app must have been missing: replacing it
	// (an update, a drag over the old copy) takes it away for a moment.
	appGoneAfter = 2 * time.Minute
	// appAskAgain is when the question comes again after nobody answered it
	// (nobody at the screen, the dialog timed out).
	appAskAgain   = time.Hour
	appWatchEvery = 30 * time.Second
	appAskFor     = 10 * time.Minute
)

// appWatch decides when to ask. Its marks are files, so that a restart of
// the service (or of the computer) between the app going and the question
// does not lose the question, and a "no" stays a no.
type appWatch struct {
	seenMark  string // the app was there at some point: only then is its absence news
	askedMark string // the user said to keep the service
	exists    func() bool
	goneSince time.Time
	retryAt   time.Time
}

func newAppWatch(p paths.Set) *appWatch {
	return &appWatch{
		seenMark:  filepath.Join(p.Support, ".app-seen"),
		askedMark: filepath.Join(p.Support, ".app-gone-kept"),
		exists: func() bool {
			_, err := os.Stat(filepath.Join(update.AppPath, "Contents", "MacOS"))
			return err == nil
		},
	}
}

// due reports whether the user must be asked now.
func (w *appWatch) due(now time.Time) bool {
	if w.exists() {
		if _, err := os.Stat(w.seenMark); err != nil {
			_ = os.WriteFile(w.seenMark, nil, 0o644)
		}
		_ = os.Remove(w.askedMark) // it is back: the next time it goes is a new question
		w.goneSince = time.Time{}
		return false
	}
	if _, err := os.Stat(w.seenMark); err != nil {
		return false // never had the app (installed from the command line without it)
	}
	if _, err := os.Stat(w.askedMark); err == nil {
		return false
	}
	if w.goneSince.IsZero() {
		w.goneSince = now
		return false
	}
	return now.Sub(w.goneSince) >= appGoneAfter && !now.Before(w.retryAt)
}

// answered records what the user said; it reports whether the service is to
// remove itself.
func (w *appWatch) answered(now time.Time, remove, said bool) bool {
	switch {
	case !said:
		w.retryAt = now.Add(appAskAgain)
		return false
	case remove:
		return true
	}
	_ = os.WriteFile(w.askedMark, nil, 0o644)
	return false
}

// askRemove puts the question on the screen of whoever is logged in; tests
// replace it. said is false when there was nobody to answer.
var askRemove = func(ctx context.Context) (remove, said bool) {
	fi, err := os.Stat("/dev/console")
	if err != nil {
		return false, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || st.Uid == 0 {
		return false, false // the login window: nobody to ask
	}
	uid := strconv.Itoa(int(st.Uid))
	script, gone := removeQuestion()
	cctx, cancel := context.WithTimeout(ctx, appAskFor+time.Minute)
	defer cancel()
	// In the user's session and as the user, never a window owned by root.
	out, err := exec.CommandContext(cctx, "/bin/launchctl", "asuser", uid, "/usr/bin/sudo", "-u", "#"+uid, "/usr/bin/osascript", "-e", script).CombinedOutput()
	return readAnswer(string(out), err, gone)
}

// removeQuestion is the dialog as AppleScript, and the label of the button
// that means "remove".
func removeQuestion() (script, gone string) {
	keep := i18n.T("Servisi bırak", "Keep the Service")
	gone = i18n.T("Servisi de kaldır", "Remove the Service Too")
	text := i18n.T("AutoDPI uygulaması Uygulamalar klasöründen kaldırılmış, ama AutoDPI servisi hâlâ çalışıyor.\n\nServis de kaldırılsın mı? Öğrendiği listeler saklanır; AutoDPI'ı yeniden kurarsanız geri gelir.",
		"The AutoDPI app was removed from the Applications folder, but the AutoDPI service is still running.\n\nRemove the service too? The lists it learned are kept and come back if you install AutoDPI again.")
	return "display dialog " + appleString(text) + " with title \"AutoDPI\" buttons {" + appleString(keep) + ", " + appleString(gone) + "} default button 2 cancel button 1 with icon caution giving up after " + strconv.Itoa(int(appAskFor/time.Second)), gone
}

// readAnswer reads osascript's result: the button pressed, "gave up:true"
// when nobody did, an error -128 for the cancel button (keep).
func readAnswer(out string, err error, gone string) (remove, said bool) {
	if strings.Contains(out, "gave up:true") {
		return false, false
	}
	if strings.Contains(out, "button returned:"+gone) {
		return true, true
	}
	if strings.Contains(out, "button returned:") || strings.Contains(out, "-128") {
		return false, true
	}
	_ = err
	return false, false // the dialog could not be shown at all
}

// appleString is s as an AppleScript string literal.
func appleString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + strings.ReplaceAll(s, "\n", `\n`) + `"`
}

// WatchApp watches for the app going away and returns true once the user
// has said that the service should go too; false when ctx ends first. Only
// for the installed service.
func WatchApp(ctx context.Context, p paths.Set, log *slog.Logger) bool {
	if os.Geteuid() != 0 || !p.System || p.Support == "" {
		<-ctx.Done()
		return false
	}
	w := newAppWatch(p)
	t := time.NewTicker(appWatchEvery)
	defer t.Stop()
	for {
		if w.due(time.Now()) {
			log.Info("the app is gone from /Applications: asking whether the service should go too")
			remove, said := askRemove(ctx)
			if ctx.Err() != nil {
				return false
			}
			log.Info("asked about the missing app", "answered", said, "remove", remove)
			if w.answered(time.Now(), remove, said) {
				return true
			}
		}
		select {
		case <-t.C:
		case <-ctx.Done():
			return false
		}
	}
}

// RemoveSelf is the service removing itself after it has shut down cleanly
// (the resolver given back, the capture released): what install put down
// goes, the learned lists stay, and the job is unloaded last, which ends
// this process.
func RemoveSelf(p paths.Set) {
	_ = launchd.RemoveInstalled(p)
	_ = os.Remove(agentPath)
	_ = os.Remove(filepath.Join(p.Support, ".app-seen"))
	removeUserTraces(false)
	launchd.Bootout()
}
