//go:build !windows

package update

import (
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// A model of weeks of use: updates, starts, confirmations and rollbacks in a
// random order, with a crash, a passing error or a full disk at random
// file-system calls. Whatever happened, there is a whole program at its path,
// the app is whole, nothing outside was touched, and once the trouble is over
// and an update is confirmed the two match and nothing is left behind.

type chaos struct {
	rnd            *rand.Rand
	pCrash, pFail  float64
	full           bool // the disk is full: whatever makes a file fails
	crashed        bool
	log            []string
	appRenameAlone bool
}

func (c *chaos) op(name string, makes bool) error {
	if c.crashed {
		panic(crash{name})
	}
	x := c.rnd.Float64()
	switch {
	case x < c.pCrash:
		c.log = append(c.log, "CRASH before "+name)
		panic(crash{name})
	case makes && c.full:
		c.log = append(c.log, "FULL "+name)
		return syscall.ENOSPC
	case x < c.pCrash+c.pFail:
		c.log = append(c.log, "FAIL "+name)
		return syscall.EIO
	}
	c.log = append(c.log, "ok "+name)
	return nil
}

func (c *chaos) hook(t *testing.T) {
	r, ra, w, o, m, l, bt, bp := fsRename, fsRemoveAll, fsWriteFile, fsOpenFile, fsMkdirAll, fsLink, backTries, backPause
	t.Cleanup(func() {
		fsRename, fsRemoveAll, fsWriteFile, fsOpenFile, fsMkdirAll, fsLink, backTries, backPause = r, ra, w, o, m, l, bt, bp
	})
	backTries, backPause = 2, 0
	b := filepath.Base
	fsLink = func(a, d string) error {
		if err := c.op("link "+b(a)+" "+b(d), true); err != nil {
			return err
		}
		return l(a, d)
	}
	fsRename = func(a, d string) error {
		if err := c.op("rename "+b(a)+" "+b(d), false); err != nil {
			return err
		}
		return r(a, d)
	}
	fsRemoveAll = func(a string) error {
		if _, err := os.Lstat(a); err != nil {
			return nil
		}
		if err := c.op("remove "+b(a), false); err != nil {
			// What a removal that is cut short does: part of it is gone.
			_ = filepath.WalkDir(a, func(p string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() && c.rnd.Intn(2) == 0 && p != a {
					_ = os.Remove(p)
				}
				return nil
			})
			return err
		}
		return ra(a)
	}
	fsWriteFile = func(n string, data []byte, p os.FileMode) error {
		if err := c.op("write "+b(n), true); err != nil {
			return err
		}
		// Without forcing it to disk: that is most of the time of a run here.
		if err := os.WriteFile(n+".tmp", data, p); err != nil {
			return err
		}
		return os.Rename(n+".tmp", n)
	}
	_ = w
	fsOpenFile = func(n string, f int, p os.FileMode) (*os.File, error) {
		if err := c.op("create "+b(n), true); err != nil {
			if c.rnd.Intn(2) == 0 {
				return nil, err
			}
			g, e := o(n, f, p) // made, and then nothing can be written to it
			if e != nil {
				return nil, e
			}
			g.Close()
			return o(n, os.O_RDONLY, 0)
		}
		return o(n, f, p)
	}
	fsMkdirAll = func(n string, p os.FileMode) error {
		if err := c.op("mkdir "+b(n), true); err != nil {
			return err
		}
		return m(n, p)
	}
}

func (c *chaos) run(f func()) (crashed bool) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(crash); !ok {
				panic(r)
			}
			crashed = true
		}
	}()
	f()
	return false
}

const appFiles = 4

// body is a program's or a file's content: long enough for half of it to be
// told from all of it.
func body(v string) []byte { return []byte(strings.Repeat(v+" ", 200) + "end") }

func versionOf(b []byte) string {
	v, _, _ := strings.Cut(string(b), " ")
	if string(b) != string(body(v)) {
		return "<broken>"
	}
	return v
}

func writeApp(t testing.TB, dir, v string) {
	for i := range appFiles {
		f := filepath.Join(dir, "Contents", fmt.Sprintf("d%d", i%2), fmt.Sprintf("f%d", i))
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, body(v), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func appVersion(dir string) string {
	if _, err := os.Lstat(dir); err != nil {
		return "<missing>"
	}
	got := ""
	for i := range appFiles {
		b, err := os.ReadFile(filepath.Join(dir, "Contents", fmt.Sprintf("d%d", i%2), fmt.Sprintf("f%d", i)))
		if err != nil {
			return "<part missing>"
		}
		v := versionOf(b)
		if got != "" && v != got {
			return "<mixed " + got + "/" + v + ">"
		}
		got = v
	}
	return got
}

func (r rig) program() string {
	b, err := os.ReadFile(r.p.Installed)
	if err != nil {
		return "<missing>"
	}
	return versionOf(b)
}

func snapshot(dir string) string {
	var s []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		b, _ := os.ReadFile(p)
		s = append(s, p+"="+string(b))
		return nil
	})
	return strings.Join(s, "\n")
}

func chaosRun(t *testing.T, seed int64, twoRenames bool, verify func(*chaos, string, ...any)) {
	r := newRig(t)
	if inPlaceWas := inPlace; twoRenames {
		inPlace = false
		defer func() { inPlace = inPlaceWas }()
	}
	must(t, os.RemoveAll(AppPath))
	writeApp(t, AppPath, "v1")
	must(t, os.WriteFile(r.p.Installed, body("v1"), 0o755))
	others := filepath.Join(filepath.Dir(AppPath), "AutoDPI Other.app")
	writeApp(t, others, "x")
	must(t, os.WriteFile(filepath.Join(r.p.Support, "config.json"), []byte("mine"), 0o644))
	before := snapshot(others)

	rnd := rand.New(rand.NewSource(seed))
	c := &chaos{rnd: rnd}
	c.hook(t)
	confirmed := "v1"
	next := 2
	var s State
	must(t, s.Save(r.file))
	check := func(when string) {
		p := r.program()
		if p == "<broken>" || (p == "<missing>" && !twoRenames) {
			verify(c, "seed %d: %s: the program is %s", seed, when, p)
		}
		if a := appVersion(AppPath); strings.HasPrefix(a, "<") && a != "<missing>" {
			verify(c, "seed %d: %s: the app is %s", seed, when, a)
		}
	}
	// start is the daemon's: Resume, then a save, and a restart when rolled back.
	start := func() bool {
		for range 6 {
			v := r.program()
			if strings.HasPrefix(v, "<") {
				if v == "<missing>" && twoRenames {
					return false // Windows' moment without a program: nothing can start
				}
				verify(c, "seed %d: nothing to start: %s", seed, v)
				return false
			}
			s = LoadState(r.file)
			var a Action
			if c.run(func() { a = Resume(r.p, v, &s); _ = s.Save(r.file) }) {
				check("crash in Resume")
				continue
			}
			check("after Resume")
			if a == RolledBack {
				continue
			}
			return true
		}
		return false
	}
	for range 12 {
		// One kind of trouble per run: power cuts, or errors. Both at once (CHAOS
		// set, and BOTH=1) finds double faults, which are known and accepted:
		// see Resume and replace.
		c.pCrash, c.pFail, c.full = 0.03*rnd.Float64(), 0.08*rnd.Float64(), rnd.Intn(6) == 0
		if os.Getenv("BOTH") == "" {
			if seed%2 == 0 {
				c.pCrash *= 2
				c.pFail, c.full = 0, false
			} else {
				c.pCrash = 0
			}
		}
		if !start() {
			if twoRenames {
				return
			}
			continue
		}
		v := r.program()
		switch rnd.Intn(5) {
		case 0, 1, 2:
			to := fmt.Sprintf("v%d", next)
			next++
			stage := filepath.Join(r.p.Support, "update", "stage")
			must(t, os.RemoveAll(stage))
			writeApp(t, filepath.Join(stage, "AutoDPI.app"), to)
			must(t, os.WriteFile(filepath.Join(stage, "autodpi"), body(to), 0o755))
			c.run(func() {
				_ = Swap(r.p, Staged{Version: to, Dir: stage}, v, &s)
				_ = s.Save(r.file)
			})
			check("after Swap to " + to)
		case 3:
			if s.Pending != nil && s.Pending.To == v {
				if !c.run(func() { _ = Commit(r.p, &s) }) && s.Pending == nil {
					confirmed = v
				}
				check("after Commit")
			}
		case 4:
			if s.Pending != nil {
				c.run(func() { _ = Rollback(r.p, &s, "chaos"); _ = s.Save(r.file) })
				check("after Rollback")
			}
		}
		_ = confirmed
	}
	// The trouble is over: the same machine, two quiet starts, one quiet
	// update that is confirmed.
	c.pCrash, c.pFail, c.full = 0, 0, false
	c.log = append(c.log, "--- quiet")
	for range MaxStarts + 2 {
		start()
	}
	if twoRenames && r.program() == "<missing>" {
		return
	}
	if p, a := r.program(), appVersion(AppPath); a != p {
		verify(c, "seed %d: QUIET: program %s, app %s", seed, p, a)
	}
	v, to := r.program(), "v99"
	stage := filepath.Join(r.p.Support, "update", "stage")
	writeApp(t, filepath.Join(stage, "AutoDPI.app"), to)
	must(t, os.WriteFile(filepath.Join(stage, "autodpi"), body(to), 0o755))
	if err := Swap(r.p, Staged{Version: to, Dir: stage}, v, &s); err != nil {
		verify(c, "seed %d: the quiet update failed: %v", seed, err)
		return
	}
	_ = s.Save(r.file)
	start()
	must(t, Commit(r.p, &s))
	if p, a := r.program(), appVersion(AppPath); p != to || a != to {
		verify(c, "seed %d: after the quiet update: program %s, app %s", seed, p, a)
	}
	if snapshot(others) != before {
		verify(c, "seed %d: another app was touched", seed)
	}
	for dir, allowed := range map[string]string{
		filepath.Dir(AppPath): " AutoDPI.app AutoDPI Other.app ",
		r.p.Support:           " autodpi update.json config.json Applications app-staging ",
		stagingDir(r.p):       "",
	} {
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			if !strings.Contains(allowed, " "+e.Name()+" ") {
				verify(c, "seed %d: left behind: %s", seed, filepath.Join(dir, e.Name()))
			}
		}
	}
}

func TestChaosOfUpdates(t *testing.T) {
	first, n := int64(1), int64(60)
	if v := os.Getenv("CHAOS"); v != "" { // CHAOS=1000-2000: seeds to run
		fmt.Sscanf(v, "%d-%d", &first, &n)
	}
	for _, two := range []bool{false, true} {
		t.Run(fmt.Sprintf("twoRenames=%v", two), func(t *testing.T) {
			bad := 0
			for seed := first; seed <= n; seed++ {
				t.Run("", func(t *testing.T) {
					chaosRun(t, seed, two, func(c *chaos, f string, a ...any) {
						bad++
						t.Errorf(f, a...)
						if bad <= 3 {
							t.Log(strings.Join(c.log, "\n"))
						}
					})
				})
				if bad > 25 {
					t.Fatal("enough")
				}
			}
		})
	}
}

// One thing going wrong, at every step of a life with two updates, the first
// confirmed and the second taken back: a power cut, an error that passes, or a
// disk that is full until the next start.
func TestOneFaultAtEveryStep(t *testing.T) {
	for _, two := range []bool{false, true} {
		for _, kind := range []string{"cut", "error", "full"} {
			n := 0
			for at := 1; ; at++ {
				if !oneFault(t, two, kind, at) {
					break
				}
				n++
			}
			t.Logf("twoRenames=%v %s: %d steps", two, kind, n)
		}
	}
}

func oneFault(t *testing.T, two bool, kind string, at int) (hit bool) {
	r := newRig(t)
	was := inPlace
	inPlace = !two
	defer func() { inPlace = was }()
	must(t, os.RemoveAll(AppPath))
	writeApp(t, AppPath, "v1")
	must(t, os.WriteFile(r.p.Installed, body("v1"), 0o755))
	r1, ra, w, o, m, l, bp := fsRename, fsRemoveAll, fsWriteFile, fsOpenFile, fsMkdirAll, fsLink, backPause
	restoreAll := func() {
		fsRename, fsRemoveAll, fsWriteFile, fsOpenFile, fsMkdirAll, fsLink, backPause = r1, ra, w, o, m, l, bp
	}
	defer restoreAll()
	backPause = 0
	n, full, what := 0, false, ""
	step := func(op string, makes bool) error {
		n++
		if n == at {
			hit, what = true, op
			switch kind {
			case "cut":
				panic(crash{op})
			case "error":
				return syscall.EIO
			}
			full = true
		}
		if full && makes {
			return syscall.ENOSPC
		}
		return nil
	}
	two2 := func(op string, makes bool, f func(a, b string) error) func(a, b string) error {
		return func(a, b string) error {
			if err := step(op+" "+filepath.Base(a)+" "+filepath.Base(b), makes); err != nil {
				return err
			}
			return f(a, b)
		}
	}
	fsRename, fsLink = two2("rename", false, r1), two2("link", true, l)
	fsRemoveAll = func(a string) error {
		if _, err := os.Lstat(a); err != nil {
			return nil
		}
		if err := step("remove "+filepath.Base(a), false); err != nil {
			return err
		}
		return ra(a)
	}
	fsWriteFile = func(a string, b []byte, p os.FileMode) error {
		if err := step("write "+filepath.Base(a), true); err != nil {
			return err
		}
		return os.WriteFile(a, b, p)
	}
	fsOpenFile = func(a string, f int, p os.FileMode) (*os.File, error) {
		if err := step("create "+filepath.Base(a), true); err != nil {
			return nil, err
		}
		return o(a, f, p)
	}
	fsMkdirAll = func(a string, p os.FileMode) error {
		if err := step("mkdir "+filepath.Base(a), true); err != nil {
			return err
		}
		return m(a, p)
	}
	c := &chaos{}
	var s State
	start := func() {
		for range 3 {
			full = false
			v := r.program()
			if strings.HasPrefix(v, "<") {
				return
			}
			s = LoadState(r.file)
			var a Action
			if !c.run(func() { a = Resume(r.p, v, &s); _ = s.Save(r.file) }) && a != RolledBack {
				return
			}
		}
	}
	swap := func(to string) {
		stage := filepath.Join(r.p.Support, "update", "stage")
		writeApp(t, filepath.Join(stage, "AutoDPI.app"), to)
		must(t, os.WriteFile(filepath.Join(stage, "autodpi"), body(to), 0o755))
		c.run(func() { _ = Swap(r.p, Staged{Version: to, Dir: stage}, r.program(), &s); _ = s.Save(r.file) })
		start()
	}
	start()
	swap("v2")
	c.run(func() { _ = Commit(r.p, &s) })
	start()
	if s.Pending != nil {
		c.run(func() { _ = Commit(r.p, &s) })
	}
	swap("v3")
	if s.Pending != nil {
		c.run(func() { _ = Rollback(r.p, &s, "test"); _ = s.Save(r.file) })
	}
	start()
	restoreAll()
	start()
	start()
	p, a := r.program(), appVersion(AppPath)
	if p == "<missing>" && two && kind == "cut" && strings.HasPrefix(what, "rename") {
		return hit // Windows: the moment between two renames (see replace)
	}
	if p != a || strings.HasPrefix(p, "<") {
		t.Errorf("twoRenames=%v %s at step %d, %s: program %s, app %s, %s", two, kind, at, what, p, a, dump(s))
	}
	return hit
}
