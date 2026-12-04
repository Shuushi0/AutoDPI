package sysx

import "testing"

func TestLoopbackProxy(t *testing.T) {
	for _, c := range []struct {
		in   string
		host string
		port int
		ok   bool
	}{
		{"127.0.0.1:8080", "127.0.0.1", 8080, true},
		{"localhost:1080", "localhost", 1080, true},
		{"http=127.0.0.1:8080;https=127.0.0.1:8443", "127.0.0.1", 8443, true},
		{"http=127.0.0.1:8080", "127.0.0.1", 8080, true},
		{"socks=127.0.0.1:1080", "127.0.0.1", 1080, true},
		{"[::1]:9050", "::1", 9050, true},
		{"127.0.0.1", "127.0.0.1", 80, true},
		{"http://127.0.0.1:8080", "127.0.0.1", 8080, true},
		{"proxy.example.com:3128", "", 0, false}, // a company proxy is not ours to touch
		{"10.0.0.5:8080", "", 0, false},
		{"", "", 0, false},
		{"127.0.0.1:0", "", 0, false},
	} {
		h, p, ok := loopbackProxy(c.in)
		if h != c.host || p != c.port || ok != c.ok {
			t.Errorf("%q: %q %d %v, want %q %d %v", c.in, h, p, ok, c.host, c.port, c.ok)
		}
	}
}
