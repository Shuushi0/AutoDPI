package observer

import (
	"net"
	"syscall"
	"testing"
	"time"
)

// tiredListener fails a few times first, as Accept does while the computer is
// out of file descriptors.
type tiredListener struct {
	net.Listener
	left int
}

func (l *tiredListener) Accept() (net.Conn, error) {
	if l.left > 0 {
		l.left--
		return nil, &net.OpError{Op: "accept", Err: syscall.ENFILE}
	}
	return l.Listener.Accept()
}

func TestServeOutlivesAFailedAccept(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	o := New(Options{})
	ended := make(chan error, 1)
	go func() { ended <- o.Serve(&tiredListener{Listener: ln, left: 3}) }()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write([]byte{5, 1, 0}); err != nil { // a SOCKS5 greeting
		t.Fatal(err)
	}
	b := make([]byte, 2)
	if _, err := c.Read(b); err != nil || b[0] != 5 {
		t.Fatalf("nobody behind the port: % x, %v", b, err)
	}
	o.Close()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not end")
	}
}
