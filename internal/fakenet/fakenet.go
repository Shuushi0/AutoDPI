// Package fakenet builds loopback stand-ins for the hostile network, so the
// observer and validator can be exercised without touching a real DPI box.
package fakenet

import (
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/sni"
	"github.com/Shuushi0/AutoDPI/internal/socks"
)

// Mode is what a Censor does to a flow it dislikes.
type Mode int

const (
	Reset Mode = iota // RST the connection
	Drop              // swallow everything, never answer
	Close             // close it cleanly (FIN), the way some DPI boxes end a flow
)

// Censor is a transparent TCP middlebox that inspects only the *first segment*
// of a flow: if it parses as a ClientHello for a blocked name, the flow is
// reset (or black-holed). A ClientHello split across segments slips past, just
// like the weak DPI boxes this project is aimed at.
//
// A first segment whose ClientHello names a host ending in DecoySuffix is the
// decoy a tlsspoof-like engine sends ahead of the real one: the server never
// sees it (on a real network it carries a wrong sequence or acknowledgement
// number), and the censor takes the flow for that host and looks no further.
type Censor struct {
	ln      net.Listener
	Backend string
	Blocked func(name string) bool
	Mode    Mode
	Seen    chan string // SNI of every first flight that carried one
	// CertRule adds the second rule some real DPI boxes have: when the
	// ClientHello did not show its name in the first segment, the censor
	// reads the rest of it, and if the name is blocked it resets the flow as
	// soon as the server sends its certificate unencrypted (TLS 1.2). TLS 1.3
	// encrypts the certificate, so those flows pass.
	CertRule bool

	mu    sync.Mutex
	conns map[net.Conn]struct{}
}

func NewCensor(backend string, mode Mode, blocked func(string) bool) (*Censor, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	c := &Censor{ln: ln, Backend: backend, Blocked: blocked, Mode: mode, Seen: make(chan string, 64), conns: map[net.Conn]struct{}{}}
	go c.serve()
	return c, nil
}

func (c *Censor) Addr() string { return c.ln.Addr().String() }

func (c *Censor) Close() {
	c.ln.Close()
	c.mu.Lock()
	for k := range c.conns {
		k.Close()
	}
	c.mu.Unlock()
}

func (c *Censor) serve() {
	for {
		k, err := c.ln.Accept()
		if err != nil {
			return
		}
		c.mu.Lock()
		c.conns[k] = struct{}{}
		c.mu.Unlock()
		go c.handle(k)
	}
}

func (c *Censor) handle(k net.Conn) {
	defer func() {
		k.Close()
		c.mu.Lock()
		delete(c.conns, k)
		c.mu.Unlock()
	}()
	buf := make([]byte, 16<<10)
	n, err := k.Read(buf) // one segment's worth, the way a cheap DPI sees it
	if err != nil {
		return
	}
	if name, perr := sni.Parse(buf[:n]); perr == nil && strings.HasSuffix(name, DecoySuffix) {
		// The decoy: dropped before the server, and the flow is let be.
		up, err := net.Dial("tcp", c.Backend)
		if err != nil {
			return
		}
		defer up.Close()
		pipe(k, up)
		return
	}
	hidden := ""
	if name, perr := sni.Parse(buf[:n]); perr == nil {
		select {
		case c.Seen <- name:
		default:
		}
		if c.Blocked != nil && c.Blocked(name) {
			switch c.Mode {
			case Reset:
				if tc, ok := k.(*net.TCPConn); ok {
					_ = tc.SetLinger(0)
				}
				return
			case Drop:
				_, _ = io.Copy(io.Discard, k)
				return
			case Close:
				return
			}
		}
	} else if c.CertRule {
		// The name was not in the first segment: read on until it is.
		_ = k.SetReadDeadline(time.Now().Add(time.Second))
		for n < len(buf) {
			m, err := k.Read(buf[n:])
			n += m
			if name, perr := sni.Parse(buf[:n]); perr == nil {
				if c.Blocked != nil && c.Blocked(name) {
					hidden = name
				}
				break
			}
			if err != nil {
				break
			}
		}
		_ = k.SetReadDeadline(time.Time{})
	}
	up, err := net.Dial("tcp", c.Backend)
	if err != nil {
		return
	}
	defer up.Close()
	if _, err := up.Write(buf[:n]); err != nil {
		return
	}
	if hidden == "" {
		pipe(k, up)
		return
	}
	go func() { _, _ = io.Copy(up, k); up.Close() }()
	cutAtCertificate(k, up)
}

// cutAtCertificate passes the server's records to the client until one is an
// unencrypted handshake record holding a Certificate, then resets the client.
func cutAtCertificate(k, up net.Conn) {
	var pend []byte
	buf := make([]byte, 16<<10)
	for {
		m, err := up.Read(buf)
		pend = append(pend, buf[:m]...)
		for len(pend) >= 5 {
			n := int(pend[3])<<8 | int(pend[4])
			if len(pend)-5 < n {
				break
			}
			if pend[0] == 0x16 && n > 0 && pend[5] == 0x0b {
				if tc, ok := k.(*net.TCPConn); ok {
					_ = tc.SetLinger(0)
				}
				k.Close()
				return
			}
			if _, werr := k.Write(pend[:5+n]); werr != nil {
				return
			}
			pend = pend[5+n:]
		}
		if err != nil {
			_, _ = k.Write(pend)
			k.Close()
			return
		}
	}
}

// pipe copies both ways until both directions end; a clean EOF on one side is
// passed on as a half-close so the other side can still finish its reply.
func pipe(a, b net.Conn) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		_, err := io.Copy(dst, src)
		if cw, ok := dst.(interface{ CloseWrite() error }); ok && err == nil {
			_ = cw.CloseWrite()
		} else {
			dst.Close()
			src.Close()
		}
		done <- struct{}{}
	}
	go cp(b, a)
	go cp(a, b)
	<-done
	<-done
}

// DecoySuffix ends the name of a decoy ClientHello (see Censor).
const DecoySuffix = ".decoy"

// SplitEngine is a SOCKS5 proxy that connects where asked and forwards the
// client's first write as two TCP segments, the way a ciadpi --split would.
// With Decoy set it instead sends a decoy ClientHello for that name first and
// the real one whole after it, the way tlsspoof does.
type SplitEngine struct {
	ln net.Listener
	// Rewrite maps a requested address to the one actually dialled.
	Rewrite map[string]string
	Hits    chan string
	Decoy   string // a name ending in DecoySuffix
}

func NewSplitEngine() (*SplitEngine, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	e := &SplitEngine{ln: ln, Hits: make(chan string, 64)}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go e.handle(c)
		}
	}()
	return e, nil
}

func (e *SplitEngine) Addr() string { return e.ln.Addr().String() }
func (e *SplitEngine) Close()       { e.ln.Close() }

func (e *SplitEngine) handle(c net.Conn) {
	defer c.Close()
	bc, req, err := socks.Accept(c)
	if err != nil {
		return
	}
	target := req.Addr()
	if to, ok := e.Rewrite[target]; ok {
		target = to
	}
	up, err := net.Dial("tcp", target)
	if err != nil {
		_ = socks.Reply(bc, socks.RepRefused)
		return
	}
	defer up.Close()
	_ = socks.Reply(bc, socks.RepOK)
	select {
	case e.Hits <- target:
	default:
	}

	first := make([]byte, 16<<10)
	n, err := bc.Read(first)
	if err != nil {
		return
	}
	if e.Decoy != "" {
		_, _ = up.Write(DecoyHello(e.Decoy))
		time.Sleep(60 * time.Millisecond) // its own segment
		_, _ = up.Write(first[:n])
	} else if n > 1 {
		_, _ = up.Write(first[:1])
		time.Sleep(60 * time.Millisecond) // long enough that a busy machine does not coalesce the two segments in the censor's first read
		_, _ = up.Write(first[1:n])
	} else {
		_, _ = up.Write(first[:n])
	}
	pipe(bc, up)
}

// DecoyHello is a minimal ClientHello record naming host, enough for a censor
// to read the name from.
func DecoyHello(host string) []byte {
	name := []byte(host)
	sn := append([]byte{0, byte(len(name) + 3), 0, byte(len(name) >> 8), byte(len(name))}, name...)
	ext := append([]byte{0, 0, byte(len(sn) >> 8), byte(len(sn))}, sn...)
	body := []byte{3, 3}
	body = append(body, make([]byte, 32)...) // random
	body = append(body, 0)                   // session_id
	body = append(body, 0, 2, 0x13, 0x01)    // cipher_suites
	body = append(body, 1, 0)                // compression_methods
	body = append(body, byte(len(ext)>>8), byte(len(ext)))
	body = append(body, ext...)
	hs := append([]byte{1, 0, byte(len(body) >> 8), byte(len(body))}, body...)
	return append([]byte{0x16, 3, 1, byte(len(hs) >> 8), byte(len(hs))}, hs...)
}
