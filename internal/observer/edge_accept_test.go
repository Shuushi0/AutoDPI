package observer

import (
	"errors"
	"math/rand"
	"net"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// moodyListener fails in bursts; every connection it took is handed over.
type moodyListener struct {
	net.Listener
	calls atomic.Int64
	fail  func(n int64) bool
}

func (l *moodyListener) Accept() (net.Conn, error) {
	if n := l.calls.Add(1); l.fail(n) {
		return nil, &net.OpError{Op: "accept", Err: []error{syscall.EMFILE, syscall.ENFILE, syscall.ECONNABORTED, syscall.ENOBUFS}[n%4]}
	}
	return l.Listener.Accept()
}

func greet(addr string) error {
	c, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	if _, err := c.Write([]byte{5, 1, 0}); err != nil {
		return err
	}
	b := make([]byte, 2)
	if _, err := c.Read(b); err != nil || b[0] != 5 {
		return errors.Join(errors.New("no greeting"), err)
	}
	return nil
}

func settleAll(t *testing.T, before int) {
	t.Helper()
	for i := 0; i < 200 && runtime.NumGoroutine() > before; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		b := make([]byte, 1<<16)
		t.Errorf("%d goroutines, %d before\n%s", n, before, b[:runtime.Stack(b, true)])
	}
}

// Bursts of failed accepts between connections: each one is served.
func TestAcceptErrorsInBurstsLoseNobody(t *testing.T) {
	before := runtime.NumGoroutine()
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	o := New(Options{})
	l := &moodyListener{Listener: ln, fail: func(n int64) bool { return n%7 < 3 }}
	ended := make(chan error, 1)
	go func() { ended <- o.Serve(l) }()
	var wg sync.WaitGroup
	var bad atomic.Int32
	for range 100 { // fewer than the system keeps waiting (128)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := greet(ln.Addr().String()); err != nil {
				bad.Add(1)
				t.Log(err)
			}
		}()
	}
	wg.Wait()
	if bad.Load() > 0 {
		t.Errorf("%d connections were not served", bad.Load())
	}
	o.Close()
	<-ended
	settleAll(t, before)
}

// Failing for a long time: no busy loop, over within a second of the trouble,
// and Close in the middle of the wait is not held up.
func TestAcceptErrorsForALongTime(t *testing.T) {
	before := runtime.NumGoroutine()
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	o := New(Options{})
	var tired atomic.Bool
	tired.Store(true)
	l := &moodyListener{Listener: ln, fail: func(int64) bool { return tired.Load() }}
	ended := make(chan error, 1)
	go func() { ended <- o.Serve(l) }()
	time.Sleep(4 * time.Second)
	if n := l.calls.Load(); n > 15 || n < 5 {
		t.Errorf("%d accepts in 4 s", n)
	}
	tired.Store(false)
	start := time.Now()
	if err := greet(ln.Addr().String()); err != nil || time.Since(start) > 1500*time.Millisecond {
		t.Errorf("%v after %v", err, time.Since(start))
	}
	tired.Store(true)
	_ = greet(ln.Addr().String()) // ends the accept that waits; what follows fails
	time.Sleep(700 * time.Millisecond)
	start = time.Now()
	o.Close()
	if err := <-ended; err != nil || time.Since(start) > 300*time.Millisecond {
		t.Errorf("Serve ended with %v, %v after Close", err, time.Since(start))
	}
	settleAll(t, before)
}

func TestCloseAtAnyMomentOfServe(t *testing.T) {
	before := runtime.NumGoroutine()
	for i := range 400 {
		r := rand.New(rand.NewSource(int64(i)))
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		o := New(Options{})
		l := &moodyListener{Listener: ln, fail: func(n int64) bool { return (n+int64(i))%3 == 0 }}
		ended := make(chan error, 1)
		go func() { ended <- o.Serve(l) }()
		var wg sync.WaitGroup
		for range r.Intn(4) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if c, err := net.Dial("tcp", ln.Addr().String()); err == nil {
					_, _ = c.Write([]byte{5, 1, 0})
					_ = c.SetDeadline(time.Now().Add(5 * time.Second))
					b := make([]byte, 8)
					_, _ = c.Read(b)
					c.Close()
				}
			}()
		}
		time.Sleep(time.Duration(r.Intn(3000)) * time.Microsecond)
		for range 1 + r.Intn(2) { // twice at the same moment, too
			wg.Add(1)
			go func() { defer wg.Done(); o.Close() }()
		}
		select {
		case err := <-ended:
			if err != nil {
				t.Fatalf("run %d: Serve: %v", i, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("run %d: Serve did not end", i)
		}
		wg.Wait()
	}
	settleAll(t, before)
}
