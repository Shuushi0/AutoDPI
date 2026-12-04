package sysx

import (
	"net"
	"strconv"
	"strings"
	"time"
)

// LocalProxy is a system proxy setting that points at this computer. Tools
// that work as a local proxy (SpoofDPI, Psiphon, Ultrasurf, ByeDPI's proxy
// mode) set one, and leave it behind when they are killed: then no site
// opens, with AutoDPI or without it. Alive says whether something still
// answers there.
type LocalProxy struct {
	Host  string `json:"host"`
	Port  int    `json:"port"`
	Alive bool   `json:"alive"`
}

// loopbackProxy reads a WinINET-style proxy server value ("127.0.0.1:8080",
// or per scheme "http=127.0.0.1:8080;https=127.0.0.1:8080") and returns the
// address when it is on this computer (https, then http, then the first).
func loopbackProxy(server string) (host string, port int, ok bool) {
	server = strings.TrimSpace(server)
	if server == "" {
		return "", 0, false
	}
	pick := server
	if strings.Contains(server, "=") {
		by := map[string]string{}
		first := ""
		for _, part := range strings.Split(server, ";") {
			k, v, found := strings.Cut(strings.TrimSpace(part), "=")
			if !found || v == "" {
				continue
			}
			k = strings.ToLower(strings.TrimSpace(k))
			by[k] = strings.TrimSpace(v)
			if first == "" {
				first = by[k]
			}
		}
		pick = by["https"]
		if pick == "" {
			pick = by["http"]
		}
		if pick == "" {
			pick = first
		}
	}
	pick = strings.TrimPrefix(strings.TrimPrefix(pick, "http://"), "https://")
	h, p, err := net.SplitHostPort(pick)
	if err != nil {
		h, p = strings.Trim(pick, "[]"), "80"
	}
	n, err := strconv.Atoi(p)
	if err != nil || n <= 0 || n > 65535 {
		return "", 0, false
	}
	switch {
	case strings.EqualFold(h, "localhost"):
	case net.ParseIP(h) != nil && net.ParseIP(h).IsLoopback():
	default:
		return "", 0, false
	}
	return h, n, true
}

// answers reports whether something accepts connections at host:port.
func answers(host string, port int) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 400*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}
