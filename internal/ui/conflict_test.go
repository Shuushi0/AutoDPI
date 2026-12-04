package ui

import (
	"strings"
	"testing"

	"github.com/Shuushi0/AutoDPI/internal/sysx"
)

// GoodbyeDPI and zapret: looked for and stopped through the page server,
// where the hosting program can (Windows); elsewhere there is no such thing.
func TestConflictEndpoints(t *testing.T) {
	h := newHarness(t)
	if c, _ := h.do(t, "POST", "/api/conflict", "", nil); c != 404 {
		t.Errorf("without a check: %d", c)
	}
	running := "GoodbyeDPI"
	h.srv.Conflict = func() string { return running }
	if c, _ := h.do(t, "POST", "/api/conflict/stop", "", nil); c != 404 {
		t.Errorf("stop without a way to stop: %d", c)
	}
	if c, b := h.do(t, "POST", "/api/conflict", "", nil); c != 200 || !strings.Contains(b, `"name":"GoodbyeDPI"`) {
		t.Errorf("check: %d %s", c, b)
	}
	h.srv.StopConflicts = func() error { running = ""; return nil }
	if c, b := h.do(t, "POST", "/api/conflict/stop", "", nil); c != 200 || !strings.Contains(b, `"name":""`) {
		t.Errorf("stop: %d %s", c, b)
	}
	if c, b := h.do(t, "GET", "/api/config", "", nil); c != 200 || !strings.Contains(b, `"conflict":true`) {
		t.Errorf("config does not say the page can check: %d %s", c, b)
	}
}

// A proxy setting left pointing at this computer: looked for and turned off
// through the page server where the host can (the Windows tray).
func TestProxyEndpoints(t *testing.T) {
	h := newHarness(t)
	if c, _ := h.do(t, "POST", "/api/proxy", "", nil); c != 404 {
		t.Errorf("without a check: %d", c)
	}
	left := &sysx.LocalProxy{Host: "127.0.0.1", Port: 8080}
	h.srv.Proxy = func() *sysx.LocalProxy { return left }
	if c, b := h.do(t, "POST", "/api/proxy", "", nil); c != 200 || !strings.Contains(b, `"port":8080`) {
		t.Errorf("check: %d %s", c, b)
	}
	if c, _ := h.do(t, "POST", "/api/proxy/clear", "", nil); c != 404 {
		t.Errorf("clear without a way to clear: %d", c)
	}
	h.srv.ClearProxy = func() error { left = nil; return nil }
	if c, b := h.do(t, "POST", "/api/proxy/clear", "", nil); c != 200 || !strings.Contains(b, `"proxy":null`) {
		t.Errorf("clear: %d %s", c, b)
	}
	if _, b := h.do(t, "GET", "/api/config", "", nil); !strings.Contains(b, `"proxy":true`) {
		t.Errorf("config does not offer the check: %s", b)
	}
}
