//go:build !windows

package update

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/paths"
)

// An app put into place keeps the times it was built with: Finder compares
// them when a newer AutoDPI is dragged over it, and a copy carrying the time
// of the install made the installed one look "newer".
func TestReplaceTreeKeepsModificationTimes(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src", "AutoDPI.app")
	must(t, os.MkdirAll(filepath.Join(src, "Contents", "MacOS"), 0o755))
	must(t, os.WriteFile(filepath.Join(src, "Contents", "MacOS", "AutoDPI"), []byte("x"), 0o755))
	built := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	for _, p := range []string{
		filepath.Join(src, "Contents", "MacOS", "AutoDPI"),
		filepath.Join(src, "Contents", "MacOS"),
		filepath.Join(src, "Contents"),
		src,
	} {
		must(t, os.Chtimes(p, built, built))
	}
	dst := filepath.Join(root, "Applications", "AutoDPI.app")
	must(t, os.MkdirAll(filepath.Dir(dst), 0o755))
	must(t, os.MkdirAll(dst, 0o755)) // an installed copy, replaced
	must(t, ReplaceTree(paths.Set{Support: filepath.Join(root, "support")}, src, dst, 0))
	for _, rel := range []string{"", "Contents", "Contents/MacOS", "Contents/MacOS/AutoDPI"} {
		fi, err := os.Stat(filepath.Join(dst, rel))
		must(t, err)
		if !fi.ModTime().Equal(built) {
			t.Errorf("%q: modified %v, want %v", rel, fi.ModTime(), built)
		}
	}
}

// An update keeps the times the archive carries, for the same reason.
func TestUnzipKeepsModificationTimes(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.zip")
	built := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	f, err := os.Create(src)
	must(t, err)
	zw := zip.NewWriter(f)
	for _, name := range []string{"root/", "root/AutoDPI.app/", "root/AutoDPI.app/Contents/", "root/AutoDPI.app/Contents/Info.plist"} {
		h := &zip.FileHeader{Name: name, Method: zip.Store, Modified: built}
		if strings.HasSuffix(name, "/") {
			h.SetMode(os.ModeDir | 0o755)
		} else {
			h.SetMode(0o644)
		}
		w, err := zw.CreateHeader(h)
		must(t, err)
		if !strings.HasSuffix(name, "/") {
			_, err = w.Write([]byte("x"))
			must(t, err)
		}
	}
	must(t, zw.Close())
	must(t, f.Close())
	out := filepath.Join(dir, "out")
	must(t, unzip(src, out, "root"))
	for _, rel := range []string{"AutoDPI.app", "AutoDPI.app/Contents", "AutoDPI.app/Contents/Info.plist"} {
		fi, err := os.Stat(filepath.Join(out, rel))
		must(t, err)
		if !fi.ModTime().Equal(built) {
			t.Errorf("%q: modified %v, want %v", rel, fi.ModTime(), built)
		}
	}
}
