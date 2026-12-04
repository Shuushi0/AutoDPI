//go:build !windows

package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/i18n"
	"github.com/Shuushi0/AutoDPI/internal/paths"
)

func watchFixture(t *testing.T) (w *appWatch, there *bool) {
	t.Helper()
	dir := t.TempDir()
	on := true
	return &appWatch{
		seenMark:  filepath.Join(dir, ".app-seen"),
		askedMark: filepath.Join(dir, ".app-gone-kept"),
		exists:    func() bool { return on },
	}, &on
}

// The app in the Trash is not a removed AutoDPI: the service notices and
// asks. Not at once (replacing the app takes it away for a moment), not for
// an install that never had the app, once per time it goes, and again later
// when nobody was there to answer.
func TestTheServiceAsksWhenTheAppIsGone(t *testing.T) {
	t0 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	at := func(d time.Duration) time.Time { return t0.Add(d) }

	// Never had the app: its absence is no news.
	w, there := watchFixture(t)
	*there = false
	for _, d := range []time.Duration{0, appGoneAfter, 24 * time.Hour} {
		if w.due(at(d)) {
			t.Fatalf("asked after %v about an app that was never there", d)
		}
	}

	// Had it, and it is replaced: gone for a moment only.
	w, there = watchFixture(t)
	if w.due(at(0)) {
		t.Fatal("asked with the app in place")
	}
	if _, err := os.Stat(w.seenMark); err != nil {
		t.Fatal("did not note that the app was there")
	}
	*there = false
	if w.due(at(10*time.Second)) || w.due(at(40*time.Second)) {
		t.Fatal("asked within the first minute")
	}
	*there = true
	if w.due(at(50 * time.Second)) {
		t.Fatal("asked with the app back")
	}
	*there = false
	if w.due(at(60*time.Second)) || w.due(at(60*time.Second+appGoneAfter-time.Second)) {
		t.Fatal("the time it was gone before counted again")
	}
	if !w.due(at(60*time.Second + appGoneAfter)) {
		t.Fatal("not asked after it had been gone long enough")
	}

	// Nobody answered: again in an hour, not every half minute.
	now := at(60*time.Second + appGoneAfter)
	if w.answered(now, false, false) {
		t.Fatal("removing without an answer")
	}
	if w.due(now.Add(time.Minute)) || w.due(now.Add(appAskAgain-time.Second)) {
		t.Fatal("asked again before the hour was over")
	}
	if !w.due(now.Add(appAskAgain)) {
		t.Fatal("not asked again after the hour")
	}

	// "Keep the service": stays, and is not asked again, also after a restart.
	if w.answered(now.Add(appAskAgain), false, true) {
		t.Fatal("removing after a no")
	}
	if w.due(now.Add(48 * time.Hour)) {
		t.Fatal("asked again after a no")
	}
	again := &appWatch{seenMark: w.seenMark, askedMark: w.askedMark, exists: w.exists}
	if again.due(now.Add(49*time.Hour)) || again.due(now.Add(50*time.Hour)) {
		t.Fatal("asked again after a no and a restart")
	}
	// The app comes back and goes again: a new question.
	*there = true
	_ = again.due(now.Add(51 * time.Hour))
	*there = false
	_ = again.due(now.Add(52 * time.Hour))
	if !again.due(now.Add(52*time.Hour + appGoneAfter)) {
		t.Fatal("not asked when the app went a second time")
	}
	if !again.answered(now.Add(53*time.Hour), true, true) {
		t.Fatal("a yes did not remove")
	}

	// The question survives a restart between the app going and the asking:
	// the mark that it was there is a file.
	w, there = watchFixture(t)
	_ = w.due(at(0))
	*there = false
	after := &appWatch{seenMark: w.seenMark, askedMark: w.askedMark, exists: w.exists}
	_ = after.due(at(time.Hour))
	if !after.due(at(time.Hour + appGoneAfter)) {
		t.Fatal("the restart lost the question")
	}
}

func TestReadingTheAnswer(t *testing.T) {
	const gone = "Remove the Service Too"
	for _, c := range []struct {
		out          string
		err          error
		remove, said bool
	}{
		{"button returned:Remove the Service Too, gave up:false\n", nil, true, true},
		{"button returned:Keep the Service, gave up:false\n", nil, false, true},
		{"button returned:, gave up:true\n", nil, false, false},
		{"0:120: execution error: User canceled. (-128)\n", errors.New("exit status 1"), false, true},
		{"Could not connect to the window server\n", errors.New("exit status 1"), false, false},
		{"", errors.New("signal: killed"), false, false},
	} {
		if remove, said := readAnswer(c.out, c.err, gone); remove != c.remove || said != c.said {
			t.Errorf("%q: remove %v said %v, want %v %v", c.out, remove, said, c.remove, c.said)
		}
	}
	if got := appleString("a \"b\" \\ c\nd"); got != `"a \"b\" \\ c\nd"` {
		t.Errorf("appleString: %s", got)
	}
}

// Not root, or a scratch install: there is nothing for it to remove, so it
// watches nothing and asks nobody.
func TestWatchAppDoesNothingForAScratchRun(t *testing.T) {
	asked := false
	old := askRemove
	askRemove = func(context.Context) (bool, bool) { asked = true; return true, true }
	t.Cleanup(func() { askRemove = old })
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if WatchApp(ctx, paths.Set{Support: t.TempDir()}, slog.New(slog.NewTextHandler(io.Discard, nil))) || asked {
		t.Fatalf("a scratch run asked (%v) or removed", asked)
	}
}

// The question is AppleScript put together from our texts: macOS itself says
// whether it is well formed, in both languages, without showing anything.
func TestTheQuestionIsValidAppleScript(t *testing.T) {
	if _, err := os.Stat("/usr/bin/osacompile"); err != nil {
		t.Skip("no osacompile here")
	}
	for _, lang := range []string{"tr", "en"} {
		t.Setenv("AUTODPI_LANG", lang)
		i18n.Reload()
		script, gone := removeQuestion()
		if gone == "" || !strings.Contains(script, gone) || !strings.Contains(script, "giving up after") {
			t.Fatalf("%s: %s", lang, script)
		}
		out, err := exec.Command("/usr/bin/osacompile", "-e", script, "-o", filepath.Join(t.TempDir(), "q.scpt")).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: the question does not compile: %v\n%s\n%s", lang, err, out, script)
		}
	}
	i18n.Reload()
}
