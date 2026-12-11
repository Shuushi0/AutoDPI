package netx

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/Shuushi0/AutoDPI/internal/dohtest"
)

func rawName(labels ...string) (b []byte) {
	for _, l := range labels {
		b = append(append(b, byte(len(l))), l...)
	}
	return append(b, 0)
}

type rec struct {
	name  []byte
	typ   uint16
	class uint16
	data  []byte
	rdlen int // -1: the real one
}

func rawMsg(flags uint16, qd, an int, recs ...rec) []byte {
	b := binary.BigEndian.AppendUint16(nil, 0)
	b = binary.BigEndian.AppendUint16(b, flags)
	b = binary.BigEndian.AppendUint16(b, uint16(qd))
	b = binary.BigEndian.AppendUint16(b, uint16(an))
	b = append(b, 0, 0, 0, 0)
	if qd > 0 {
		b = append(append(b, rawName("x", "example")...), 0, 1, 0, 1)
	}
	for _, r := range recs {
		b = append(b, r.name...)
		b = binary.BigEndian.AppendUint16(b, r.typ)
		b = binary.BigEndian.AppendUint16(b, r.class)
		b = append(b, 0, 0, 0, 60)
		n := r.rdlen
		if n < 0 {
			n = len(r.data)
		}
		b = binary.BigEndian.AppendUint16(b, uint16(n))
		b = append(b, r.data...)
	}
	return b
}

var ptr = []byte{0xc0, 12} // the question's name

func TestAnswersTable(t *testing.T) {
	a := rec{ptr, 1, 1, []byte{1, 2, 3, 4}, -1}
	cname := rec{ptr, 5, 1, rawName("y", "example"), -1}
	long := bytes.Repeat([]byte("a"), 255)
	for _, c := range []struct {
		name string
		msg  []byte
		n    int // records kept; -1: refused
	}{
		{"empty", nil, -1},
		{"half a header", []byte{0, 0, 0x81}, -1},
		{"a query", rawMsg(0x0100, 1, 0), -1},
		{"no question", rawMsg(0x8180, 0, 1, rec{rawName("x"), 1, 1, []byte{1, 2, 3, 4}, -1}), 1},
		{"nothing", rawMsg(0x8180, 1, 0), 0},
		{"one", rawMsg(0x8180, 1, 1, a), 1},
		{"chain", rawMsg(0x8180, 1, 3, cname, rec{rawName("y", "example"), 5, 1, rawName("z", "example"), -1}, rec{rawName("z", "example"), 1, 1, []byte{4, 4, 4, 4}, -1}), 1},
		{"a chain that loops", rawMsg(0x8180, 1, 2, rec{ptr, 5, 1, ptr, -1}, rec{ptr, 5, 1, ptr, -1}), 0},
		{"a name pointing at itself", rawMsg(0x8180, 0, 1, rec{[]byte{0xc0, 12}, 1, 1, []byte{1, 2, 3, 4}, -1}), -1},
		{"more promised than there", rawMsg(0x8180, 1, 5, a), -1},
		{"AAAA, HTTPS, RRSIG, OPT beside", rawMsg(0x8180, 1, 5, rec{ptr, 28, 1, make([]byte, 16), -1}, rec{ptr, 65, 1, []byte{1, 2, 3}, -1}, rec{ptr, 46, 1, []byte{9}, -1}, a, rec{[]byte{0}, 41, 4096, nil, -1}), 1},
		{"an address of 3 bytes", rawMsg(0x8180, 1, 1, rec{ptr, 1, 1, []byte{1, 2, 3}, -1}), -1},
		{"a length past the end", rawMsg(0x8180, 1, 1, rec{ptr, 1, 1, []byte{1, 2, 3, 4}, 400}), 1}, // the parser takes the address, which is there
		{"text in three strings", rawMsg(0x8180, 1, 1, rec{ptr, 16, 1, append(append([]byte{2, 'a', 'b', 0, 255}, long...), 1, 'c'), -1}), 1},
		{"a string longer than its record", rawMsg(0x8180, 1, 1, rec{ptr, 16, 1, []byte{9, 'a'}, -1}), -1},
	} {
		_, got, err := answers(c.msg)
		if (err != nil) != (c.n < 0) || (err == nil && len(got) != c.n) {
			t.Errorf("%s: %d records, %v; want %d", c.name, len(got), err, c.n)
		}
	}
	// Every place a reply can be cut off at: an error, never half an answer
	// passed off as a whole one.
	whole := rawMsg(0x8180, 1, 3, cname, a, rec{ptr, 16, 1, []byte{2, 'a', 'b'}, -1})
	for i := range whole {
		if _, got, err := answers(whole[:i]); err == nil {
			t.Errorf("cut at %d: taken, %v", i, got)
		}
	}
	for code := range 16 {
		if got, _, err := answers(rawMsg(0x8180|uint16(code), 1, 0)); err != nil || int(got) != code {
			t.Errorf("rcode %d: %v %v", code, got, err)
		}
	}
}

func FuzzAnswers(f *testing.F) {
	f.Add(rawMsg(0x8180, 1, 1, rec{ptr, 1, 1, []byte{1, 2, 3, 4}, -1}))
	f.Add(rawMsg(0x8183, 1, 1, rec{ptr, 5, 1, ptr, -1}))
	f.Add(rawMsg(0x8180, 1, 1, rec{ptr, 16, 1, []byte{2, 'a', 'b', 0}, -1}))
	f.Add(rawMsg(0x8180, 1, 1, rec{[]byte{0xc0, 29}, 46, 1, []byte{2, 'a', 'b', 0}, -1}))
	f.Fuzz(func(t *testing.T, b []byte) {
		start := time.Now()
		_, got, err := answers(b)
		if time.Since(start) > 2*time.Second {
			t.Fatalf("%v for %d bytes", time.Since(start), len(b))
		}
		for _, r := range got {
			switch r.Body.(type) {
			case *dnsmessage.AResource, *dnsmessage.TXTResource:
			default:
				t.Fatalf("%T", r.Body)
			}
		}
		if err != nil && got != nil {
			t.Fatal("an error and records")
		}
		if err == nil && len(got)*11 > len(b) {
			t.Fatal("more records than bytes for them")
		}
	})
}

func FuzzQuestion(f *testing.F) {
	for _, s := range []string{"", ".", "..", "example.com", "örnek.com", "a b.com", "a\x00.com", strings.Repeat("a.", 127), "https://example.com/x?y"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		q, err := question(s, dnsmessage.TypeA)
		if err == nil && strings.ContainsAny(q, "/?&#+ ") {
			t.Fatalf("%q does not fit a URL: %q", s, q)
		}
	})
}

// A filter between here and the server, a server that is something else, one
// that is broken: whatever the first one does, the second one answers, and
// in time.
func TestABadServerNeverSpoilsAGoodOne(t *testing.T) {
	big := strings.Repeat("x", 1<<20)
	bad := map[string]http.HandlerFunc{
		"login page":       func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<html>log in</html>") },
		"redirect to self": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, r.URL.String(), http.StatusFound) },
		"redirect to page": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/login" {
				fmt.Fprint(w, "log in")
				return
			}
			http.Redirect(w, r, "/login", http.StatusTemporaryRedirect)
		},
		"204":       func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) },
		"429":       func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) },
		"503 huge":  func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503); fmt.Fprint(w, big) },
		"200 huge":  func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, big) },
		"200 empty": func(w http.ResponseWriter, r *http.Request) {},
		"hangs up": func(w http.ResponseWriter, r *http.Request) {
			c, _, _ := w.(http.Hijacker).Hijack()
			c.Close()
		},
		"half a reply": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "100")
			_, _ = w.Write(make([]byte, 20))
		},
		"a drop at a time": func(w http.ResponseWriter, r *http.Request) {
			for r.Context().Err() == nil {
				_, _ = w.Write([]byte{0})
				w.(http.Flusher).Flush()
				time.Sleep(20 * time.Millisecond)
			}
		},
		"silent":         stall,
		"SERVFAIL":       rcode(2),
		"REFUSED":        rcode(5),
		"rcode 15":       rcode(15),
		"not a response": func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(rawMsg(0x0100, 1, 0)) },
		"cut short":      func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(rawMsg(0x8180, 1, 3)) },
	}
	for name, h := range bad {
		t.Run(name, func(t *testing.T) {
			b, g := newFakeDoH(t, h), newFakeDoH(t, answerA("192.0.2.7"))
			d := client(400*time.Millisecond, b, g)
			start := time.Now()
			ips, err := d.LookupIPv4(context.Background(), "x.example")
			if err != nil || len(ips) != 1 || ips[0].String() != "192.0.2.7" || time.Since(start) > 2*time.Second {
				t.Fatalf("%v %v after %v", ips, err, time.Since(start))
			}
			// Alone it is an error, not an answer and not a wait without end.
			start = time.Now()
			if ips, err := client(400*time.Millisecond, b).LookupIPv4(context.Background(), "x.example"); err == nil || time.Since(start) > 2*time.Second {
				t.Errorf("alone: %v, %v after %v", ips, err, time.Since(start))
			}
		})
	}
}

func TestTXTInManyStringsThroughTheClient(t *testing.T) {
	s := newFakeDoH(t, func(w http.ResponseWriter, r *http.Request) {
		dohtest.TXT(w, r, "15897 | ", "", strings.Repeat("k", 255), " | TR")
	})
	got, err := client(time.Second, s).LookupTXT(context.Background(), "x.example")
	if err != nil || len(got) != 1 || got[0] != "15897 | "+strings.Repeat("k", 255)+" | TR" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestOddNamesAreRefusedOrAskedNeverHang(t *testing.T) {
	s := newFakeDoH(t, answerA("192.0.2.7"))
	d := client(time.Second, s)
	for _, n := range []string{"", ".", "..", "a..b", ".a", "a b", "a\x00b.example", "örnek.example", strings.Repeat("a", 63) + ".example",
		strings.Repeat("a", 64) + ".example", strings.Repeat("a.", 126) + "a", strings.Repeat("a.", 400), "https://x.example/y", "192.0.2.1", "::1", "_a._tcp.x.example", "*.example", "a\nb.example"} {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		ips, err := d.LookupIPv4(ctx, n)
		if ctx.Err() != nil {
			t.Errorf("%.40q took too long", n)
		}
		cancel()
		t.Logf("%.40q: %v %v", n, ips, err)
	}
}

// Many lookups at once through the real transport code's bookkeeping, with
// servers that come and go and with Reset in the middle: no race, and every
// lookup is answered while one server is good.
func TestManyLookupsAtOnceWithResets(t *testing.T) {
	before := runtime.NumGoroutine()
	var flip atomic.Int64
	flaky := newFakeDoH(t, func(w http.ResponseWriter, r *http.Request) {
		switch flip.Add(1) % 5 {
		case 0:
			w.WriteHeader(500)
		case 1:
			dohtest.RCode(w, r, 2)
		case 2:
			c, _, _ := w.(http.Hijacker).Hijack()
			c.Close()
		default:
			dohtest.A(w, r, "192.0.2.1")
		}
	})
	good := newFakeDoH(t, answerA("192.0.2.2"))
	d := NewDoHServers(&Dialer{}, nil)
	tr := d.Client.Transport.(*http.Transport)
	plain := &net.Dialer{}
	tr.DialContext = func(ctx context.Context, n, a string) (net.Conn, error) {
		c, err := plain.DialContext(ctx, n, a)
		if err != nil {
			return nil, err
		}
		tc := &dohConn{Conn: c, d: d}
		d.mu.Lock()
		d.conns[tc] = struct{}{}
		d.mu.Unlock()
		return tc, nil
	}
	d.Bases, d.Attempt = []string{flaky.URL, good.URL}, 3*time.Second
	var wg sync.WaitGroup
	var failed atomic.Int32
	for g := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := rand.New(rand.NewSource(int64(g)))
			for range 40 {
				ctx, cancel := context.Background(), context.CancelFunc(func() {})
				gaveUp := r.Intn(6) == 0
				if gaveUp {
					ctx, cancel = context.WithTimeout(ctx, time.Duration(r.Intn(2000))*time.Microsecond)
				}
				if _, err := d.LookupIPv4(ctx, "x.example"); err != nil && !gaveUp {
					failed.Add(1)
					t.Log(err)
				}
				cancel()
			}
		}()
	}
	wg.Wait()
	if failed.Load() > 0 {
		t.Errorf("%d lookups failed with a good server there", failed.Load())
	}
	for range 20 {
		d.Reset()
	}
	tr.CloseIdleConnections()
	for i := 0; i < 100; i++ {
		d.mu.Lock()
		n := len(d.conns)
		d.mu.Unlock()
		if n == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	d.mu.Lock()
	if len(d.conns) != 0 {
		t.Errorf("%d connections still counted", len(d.conns))
	}
	d.mu.Unlock()
	flaky.CloseClientConnections()
	good.CloseClientConnections()
	for i := 0; i < 100 && runtime.NumGoroutine() > before+12; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before+12 {
		t.Errorf("%d goroutines, %d before", n, before)
	}
}

// A server that takes the connection and then does nothing for the TLS part.
func TestAServerDeadAfterTheHandshakeBegins(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(io.Discard, c); c.Close() }()
		}
	}()
	good := newFakeDoH(t, answerA("192.0.2.2"))
	d := client(300*time.Millisecond, good)
	d.Bases = []string{"https://" + ln.Addr().String(), good.URL}
	for i := range 5 {
		start := time.Now()
		if _, err := d.LookupIPv4(context.Background(), "x.example"); err != nil {
			t.Fatal(err)
		}
		if i > 0 && time.Since(start) > 200*time.Millisecond {
			t.Errorf("lookup %d waited for the dead server again: %v", i, time.Since(start))
		}
	}
	d.Bases = d.Bases[:1]
	if _, err := d.LookupIPv4(context.Background(), "x.example"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v", err)
	}
}
