// Package logx is a size-capped log file: launchd never rotates what it
// redirects, so the daemon keeps its own.
package logx

import (
	"os"
	"sync"
)

type Rotating struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64
}

// The log names the sites that were repaired and the ones that did not open:
// what its owner visits. It is for the machine's administrators, not for
// every account on it (it was world-readable until 0.1.2; see Private).

// Open appends to path, keeping at most one previous generation (path.1).
func Open(path string, max int64) (*Rotating, error) {
	r := &Rotating{path: path, max: max}
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Rotating) open() error {
	f, err := os.OpenFile(r.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o640)
	if err != nil {
		return err
	}
	Private(r.path) // one that was there already, too
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	r.f, r.size = f, fi.Size()
	return nil
}

func (r *Rotating) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.size+int64(len(p)) > r.max {
		r.f.Close()
		_ = os.Rename(r.path, r.path+".1")
		if err := r.open(); err != nil {
			return 0, err
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

func (r *Rotating) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.f.Close()
}
