package ui

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A request still being answered (a save waiting for the administrator
// prompt) keeps the page in use however long it takes.
func TestIdleForCountsOpenRequests(t *testing.T) {
	s := &Server{}
	s.lastUse.Store(time.Now().Add(-time.Hour).UnixNano())
	if s.IdleFor() < time.Hour {
		t.Fatalf("idle %v, want an hour", s.IdleFor())
	}
	s.busy.Add(1)
	if s.IdleFor() != 0 {
		t.Fatalf("idle %v while a request is open", s.IdleFor())
	}
}

// A tab holds /api/hold open: the server answers at once, keeps it open
// past its ordinary time limits, and counts it as use until it is closed.
func TestHoldKeepsThePageInUse(t *testing.T) {
	s := New("tok", t.TempDir()+"/config.json", nil, nil)
	ln, url, err := s.Listen()
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = s.Serve(ln) }()
	defer ln.Close()
	base := strings.TrimSuffix(url[:strings.Index(url, "/?")], "/")
	req, _ := http.NewRequest("GET", base+"/api/hold", nil)
	req.Header.Set("X-Token", "tok")
	ctx, cancel := context.WithCancel(context.Background())
	resp, err := http.DefaultClient.Do(req.WithContext(ctx))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !s.Held() {
		t.Fatalf("status %d, held %v", resp.StatusCode, s.Held())
	}
	time.Sleep(200 * time.Millisecond)
	if s.IdleFor() != 0 {
		t.Fatalf("idle %v while held", s.IdleFor())
	}
	cancel()
	deadline := time.Now().Add(2 * time.Second)
	for s.busy.Load() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if s.busy.Load() != 0 {
		t.Fatal("the hold did not end with its tab")
	}
}
