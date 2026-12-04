package observer

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/fakenet"
	"github.com/Shuushi0/AutoDPI/internal/socks"
)

// fetchVersion is fetch with the TLS version capped at max.
func (r *rig) fetchVersion(target, name string, max uint16) (string, error) {
	r.t.Helper()
	host, portStr, _ := net.SplitHostPort(target)
	port, _ := net.LookupPort("tcp", portStr)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := socks.Dial(ctx, nil, r.addr, host, port)
	if err != nil {
		return "", err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	tc := tls.Client(c, &tls.Config{ServerName: name, InsecureSkipVerify: true, MaxVersion: max})
	if err := tc.Handshake(); err != nil {
		return "", err
	}
	if _, err := io.WriteString(tc, "GET / HTTP/1.0\r\nHost: x\r\n\r\n"); err != nil {
		return "", err
	}
	body, err := io.ReadAll(tc)
	if len(body) == 0 && err != nil {
		return "", err
	}
	return string(body), nil
}

// certRig is a network whose DPI also cuts TLS 1.2 flows at the server's
// certificate when the ClientHello hid the name, with a splitting engine
// first and a decoy engine (tlsspoof's way) second.
func certRig(t *testing.T) (*rig, *fakenet.Censor) {
	t.Helper()
	decoy, err := fakenet.NewSplitEngine()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(decoy.Close)
	decoy.Decoy = "www.example" + fakenet.DecoySuffix
	r, censor := newRig(t, fakenet.Reset, func(o *Options) {
		inner := o.Engines
		o.Engines = func() []Engine {
			return append(inner(), Engine{Name: "decoy", Addr: decoy.Addr()})
		}
	})
	censor.CertRule = true
	return r, censor
}

// A TLS 1.2-only client (Discord's updater on Windows) through an engine that
// splits the name: the DPI lets the ClientHello through and cuts the flow at
// the certificate. The attempt must count as failed, so the next engine gets
// its turn and the client's handshake completes.
func TestTLS12CutAtCertificateMovesToNextEngine(t *testing.T) {
	r, censor := certRig(t)
	body, err := r.fetchVersion(censor.Addr(), "blocked.test", tls.VersionTLS12)
	if err != nil || !strings.HasSuffix(body, "hello") {
		t.Fatalf("TLS 1.2 fetch: %v %q", err, body)
	}
	e := r.event()
	if e.Outcome != Fallback || e.Engine != "decoy" {
		t.Fatalf("event = %+v", e)
	}
	if e.Results["split"] == "" || e.Results["split"] == "ok" {
		t.Fatalf("the split attempt was cut at the certificate, want it failed: %+v", e.Results)
	}
}

// TLS 1.3 encrypts the certificate: the splitting engine opens it, and the
// observer does not wait for more than the first record.
func TestTLS13StaysOnSplitEngine(t *testing.T) {
	r, censor := certRig(t)
	body, err := r.fetchVersion(censor.Addr(), "blocked.test", 0)
	if err != nil || !strings.HasSuffix(body, "hello") {
		t.Fatalf("TLS 1.3 fetch: %v %q", err, body)
	}
	if e := r.event(); e.Outcome != Fallback || e.Engine != "split" {
		t.Fatalf("event = %+v", e)
	}
}

func TestServerFlightDone(t *testing.T) {
	hs := func(typ byte, n int) []byte { return append([]byte{typ, 0, byte(n >> 8), byte(n)}, make([]byte, n)...) }
	recd := func(typ byte, body ...[]byte) []byte {
		var b []byte
		for _, x := range body {
			b = append(b, x...)
		}
		return append([]byte{typ, 3, 3, byte(len(b) >> 8), byte(len(b))}, b...)
	}
	sh, cert, ske, done := hs(2, 70), hs(11, 2400), hs(12, 300), hs(14, 0)
	full := append(append(append(recd(0x16, sh), recd(0x16, cert)...), recd(0x16, ske)...), recd(0x16, done)...)
	oneRecord := recd(0x16, sh, cert, ske, done)
	// One handshake message spread over two records, as a server may send it.
	certAll := append(append([]byte{}, sh...), cert...)
	spread := append(recd(0x16, certAll[:1000]), recd(0x16, append(certAll[1000:], done...))...)
	for _, c := range []struct {
		name string
		b    []byte
		want bool
	}{
		{"nothing", nil, false},
		{"server hello only", recd(0x16, sh), false},
		{"cut inside the certificate", full[:1428], false},
		{"whole flight", full, true},
		{"whole flight in one record", oneRecord, true},
		{"message spread over records", spread, true},
		{"spread, last record not in yet", spread[:len(spread)-2], false},
		{"resumed session", append(recd(0x16, sh), recd(0x14, []byte{1})...), true},
		{"alert", recd(0x15, []byte{2, 40}), true},
	} {
		if got := serverFlightDone(c.b); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// With only an engine that splits the name, a TLS 1.2-only client cannot get
// through. That must not park the name as "turned away by the server": the
// server answered, and a browser's TLS 1.3 handshake still opens it.
func TestTLS12CutDoesNotParkTheName(t *testing.T) {
	r, censor := newRig(t, fakenet.Reset, nil)
	censor.CertRule = true
	if _, err := r.fetchVersion(censor.Addr(), "blocked.test", tls.VersionTLS12); err == nil {
		t.Fatal("TLS 1.2 fetch opened with no engine that could open it")
	}
	if n := r.obs.DeadLen(); n != 0 {
		t.Fatalf("a cut at the certificate parked %d name(s) as unopenable", n)
	}
	body, err := r.fetchVersion(censor.Addr(), "blocked.test", 0)
	if err != nil || !strings.HasSuffix(body, "hello") {
		t.Fatalf("TLS 1.3 fetch after the TLS 1.2 failure: %v %q", err, body)
	}
}

// A cut after the server's first bytes is DPI evidence: even when the direct
// attempt only went silent, the ladder goes on to the next engine.
func TestTLS12CutOpensTheLadderAfterSilence(t *testing.T) {
	r, censor := certRig(t)
	censor.Mode = fakenet.Drop
	body, err := r.fetchVersion(censor.Addr(), "blocked.test", tls.VersionTLS12)
	if err != nil || !strings.HasSuffix(body, "hello") {
		t.Fatalf("TLS 1.2 fetch: %v %q", err, body)
	}
	for {
		e := r.event()
		if e.Outcome == Fallback {
			if e.Engine != "decoy" {
				t.Fatalf("event = %+v", e)
			}
			return
		}
	}
}
