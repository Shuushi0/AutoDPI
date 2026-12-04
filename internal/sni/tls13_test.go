package sni

import (
	"crypto/tls"
	"io"
	"net"
	"testing"
	"time"
)

// helloOf returns the first flight a Go TLS client writes with cfg.
func helloOf(t *testing.T, cfg *tls.Config) []byte {
	t.Helper()
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	go func() { _ = tls.Client(a, cfg).Handshake() }()
	_ = b.SetReadDeadline(time.Now().Add(2 * time.Second))
	h := make([]byte, 5)
	if _, err := io.ReadFull(b, h); err != nil {
		t.Fatal(err)
	}
	body := make([]byte, int(h[3])<<8|int(h[4]))
	if _, err := io.ReadFull(b, body); err != nil {
		t.Fatal(err)
	}
	return append(h, body...)
}

func TestOffersTLS13(t *testing.T) {
	h13 := helloOf(t, &tls.Config{ServerName: "example.com"})
	h12 := helloOf(t, &tls.Config{ServerName: "example.com", MaxVersion: tls.VersionTLS12})
	if !OffersTLS13(h13) {
		t.Error("a TLS 1.3 ClientHello read as TLS 1.2 only")
	}
	if OffersTLS13(h12) {
		t.Error("a TLS 1.2-only ClientHello read as offering TLS 1.3")
	}
	// What cannot be read is answered true: the caller then changes nothing.
	for name, b := range map[string][]byte{
		"empty":     nil,
		"not TLS":   []byte("GET / HTTP/1.1\r\n\r\n"),
		"cut short": h12[:60],
	} {
		if !OffersTLS13(b) {
			t.Errorf("%s: want true", name)
		}
	}
}
