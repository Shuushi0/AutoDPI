//go:build !windows

package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The odd states a machine may be in when an update begins: for each, whether
// the update goes through, and that the program is whole either way, the next
// quiet one too.
func TestUpdateFromOddLayouts(t *testing.T) {
	mk := func(t *testing.T, d string) { must(t, os.MkdirAll(d, 0o755)) }
	wr := func(t *testing.T, f, s string) { mk(t, filepath.Dir(f)); must(t, os.WriteFile(f, []byte(s), 0o644)) }
	for _, c := range []struct {
		name  string
		setup func(t *testing.T, r rig)
		fails bool // the update is refused, whole
		app   string
	}{
		{"as it should be", func(t *testing.T, r rig) {}, false, "B"},
		{"staging open to all", func(t *testing.T, r rig) {
			mk(t, stagingDir(r.p))
			must(t, os.Chmod(stagingDir(r.p), 0o777))
		}, false, "B"},
		{"staging shut", func(t *testing.T, r rig) { mk(t, stagingDir(r.p)); must(t, os.Chmod(stagingDir(r.p), 0)) }, false, "B"},
		{"staging has an older half-made copy", func(t *testing.T, r rig) {
			wr(t, filepath.Join(stagingDir(r.p), "AutoDPI.app", "Contents", "old"), "x")
		}, false, "B"},
		{"a file where staging goes", func(t *testing.T, r rig) { wr(t, stagingDir(r.p), "x") }, true, "A"},
		{"a dangling link where staging goes", func(t *testing.T, r rig) {
			must(t, os.Symlink(filepath.Join(r.p.Support, "nowhere"), stagingDir(r.p)))
		}, true, "A"},
		{"a file where the new app waits", func(t *testing.T, r rig) { wr(t, filepath.Join(stagingDir(r.p), "AutoDPI.app"), "x") }, false, "B"},
		{"no app", func(t *testing.T, r rig) { must(t, os.RemoveAll(AppPath)) }, false, "<missing>"},
		{"no Applications folder", func(t *testing.T, r rig) { must(t, os.RemoveAll(filepath.Dir(AppPath))) }, false, "<missing>"},
		{"the app is a link", func(t *testing.T, r rig) {
			must(t, os.Rename(AppPath, filepath.Join(r.p.Support, "Elsewhere.app")))
			must(t, os.Symlink(filepath.Join(r.p.Support, "Elsewhere.app"), AppPath))
		}, false, "B"},
		{"the app is a dangling link", func(t *testing.T, r rig) {
			must(t, os.RemoveAll(AppPath))
			must(t, os.Symlink("/nowhere/AutoDPI.app", AppPath))
		}, false, "<missing>"},
		{"the app is a plain file", func(t *testing.T, r rig) { must(t, os.RemoveAll(AppPath)); wr(t, AppPath, "x") }, true, "<missing>"},
		{"the app is an empty folder", func(t *testing.T, r rig) { must(t, os.RemoveAll(AppPath)); mk(t, AppPath) }, false, "B"},
		{"leftovers of 0.2.3 beside the app", func(t *testing.T, r rig) {
			wr(t, filepath.Join(newPath(AppPath), "Contents", "v"), "0")
			wr(t, filepath.Join(oldPath(AppPath), "Contents", "v"), "0")
			wr(t, filepath.Join(failedPath(AppPath), "Contents", "v"), "0")
			wr(t, newPath(r.p.Installed), "0")
		}, false, "B"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			c.setup(t, r)
			t.Cleanup(func() { _ = os.Chmod(stagingDir(r.p), 0o755) })
			var s State
			err := Swap(r.p, r.stageVersion(t, "B"), "A", &s)
			if (err != nil) != c.fails {
				t.Fatalf("Swap: %v", err)
			}
			_ = s.Save(r.file)
			want := "B"
			if c.fails {
				t.Log(err)
				want = "A"
				if s.Swap != nil || s.Pending != nil {
					t.Errorf("a refused update is on record: %s", dump(s))
				}
			}
			v, a, s2 := r.reboot(t)
			if v != want || r.app() != c.app {
				t.Errorf("program %s, app %s", v, r.app())
			}
			if !c.fails {
				if a != Confirm {
					t.Errorf("action %v", a)
				}
				must(t, Commit(r.p, &s2))
			}
			for _, d := range []string{r.p.Support, filepath.Dir(AppPath), stagingDir(r.p)} {
				ents, _ := os.ReadDir(d)
				for _, e := range ents {
					if strings.HasPrefix(e.Name(), ".") || d == stagingDir(r.p) && !c.fails {
						t.Errorf("left: %s", filepath.Join(d, e.Name()))
					}
				}
			}
		})
	}
}

// Installing by hand (ReplaceTree), stopped at every step, then done again.
func TestReplaceTreeCrashAtEveryStep(t *testing.T) {
	for at := 1; ; at++ {
		r := newRig(t)
		src := filepath.Join(r.stageVersion(t, "B").Dir, "AutoDPI.app")
		j := &injector{at: at}
		j.hook(t)
		crashed, op := j.run(func() { must(t, ReplaceTree(r.p, src, AppPath, os.Getuid())) })
		j.at = 0
		if !crashed {
			t.Logf("%d steps", at-1)
			break
		}
		if a := r.app(); a != "A" && a != "B" {
			t.Logf("stopped before %q: the app is %s until the next start or install", op, a)
		}
		// the service starts in between (the app's own repair is another install)
		r.reboot(t)
		t.Logf("stopped before %q, after the service's start: app %s", op, r.app())
		must(t, ReplaceTree(r.p, filepath.Join(r.stageVersion(t, "B").Dir, "AutoDPI.app"), AppPath, os.Getuid()))
		if r.app() != "B" {
			t.Errorf("stopped before %q, installed again: %s", op, r.app())
		}
		ents, _ := os.ReadDir(filepath.Dir(AppPath))
		if len(ents) != 1 {
			t.Errorf("stopped before %q: left %v", op, ents)
		}
	}
}

// A state file that a disk error, an editor or another version left: the
// service starts, and the program stays.
func TestResumeWithAnyStateFile(t *testing.T) {
	for _, s := range []string{"", "{", "null", "[]", "\x00\x00", `{"pending":{}}`, `{"swap":{}}`, `{"pending":{"from":"A","to":"B","starts":-5}}`, `{"pending":{"from":"A","to":"A","starts":99}}`,
		`{"swap":{"from":"A","to":"A"}}`, `{"pending":{"from":"A","to":"B"},"swap":{"from":"A","to":"C"}}`, `{"finish_rollback":true}`, `{"pending":"x"}`, strings.Repeat(" ", 1<<20)} {
		r := newRig(t)
		must(t, os.WriteFile(r.file, []byte(s), 0o644))
		for range 6 {
			r.reboot(t)
			if r.installed() != "A" || r.app() != "A" {
				t.Fatalf("%.60q: program %s, app %s", s, r.installed(), r.app())
			}
		}
	}
}

// The update to this version, begun by 0.2.3 (its new app waits beside the old
// one) and cut off: finished by the new version's start, which may be cut off
// itself, at every step, and the start after that as well.
func TestFinishingAnUpdateBegunBy023CutOffTwice(t *testing.T) {
	n := 0
	for first := 1; ; first++ {
		ended := false
		for second := 0; ; second++ {
			r := newRig(t)
			must(t, os.Rename(r.p.Installed, oldPath(r.p.Installed)))
			must(t, os.WriteFile(r.p.Installed, []byte("B"), 0o755))
			must(t, os.MkdirAll(filepath.Join(newPath(AppPath), "Contents"), 0o755))
			must(t, os.WriteFile(filepath.Join(newPath(AppPath), "Contents", "v"), []byte("B"), 0o644))
			must(t, State{Swap: &Pending{From: "A", To: "B"}}.Save(r.file))
			j := &injector{at: first}
			j.hook(t)
			crashed, op := j.run(func() { r.reboot(t) })
			crashed2, op2 := false, ""
			if second > 0 {
				j.n, j.at = 0, second
				crashed2, op2 = j.run(func() { r.reboot(t) })
			}
			j.at = 0
			v, a, s := r.reboot(t)
			n++
			if v != "B" || r.app() != "B" || a != Confirm || s.Pending == nil || r.kept() != "A" {
				t.Errorf("cut before %q and %q: program %s, app %s, %s, kept %s", op, op2, v, r.app(), dump(s), r.kept())
			}
			must(t, Commit(r.p, &s))
			if ents, _ := os.ReadDir(filepath.Dir(AppPath)); len(ents) != 1 || r.kept() != "<none>" {
				t.Errorf("cut before %q and %q: left %v", op, op2, ents)
			}
			ended = !crashed
			if second > 0 && !crashed2 || ended {
				break
			}
		}
		if ended {
			break
		}
	}
	t.Logf("%d arrangements", n)
}
