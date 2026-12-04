//go:build !windows

package daemon

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/ipc"
)

// A site that did not open is kept where the page can show it: once per site,
// newest first, bounded, and not from the minutes in which the connection
// itself gave no answer.
func TestUnopenedSitesAreKeptForThePage(t *testing.T) {
	d, _ := rig(t, Options{})
	d.rememberUnopened("a.example", "1.2.3.4:443, direct timeout")
	time.Sleep(2 * time.Millisecond)
	d.rememberUnopened("b.example", "5.6.7.8:443, direct reset")
	time.Sleep(2 * time.Millisecond)
	d.rememberUnopened("a.example", "1.2.3.4:443, direct reset")

	got := d.unopenedList()
	if len(got) != 2 || got[0].Host != "a.example" || got[0].Count != 2 || got[0].Detail != "1.2.3.4:443, direct reset" || got[1].Host != "b.example" {
		t.Fatalf("list: %+v", got)
	}

	// Bounded: the oldest goes.
	for i := 0; i < unopenedMax+5; i++ {
		d.rememberUnopened(fmt.Sprintf("n%02d.example", i), "x")
		time.Sleep(time.Millisecond)
	}
	got = d.unopenedList()
	if len(got) != unopenedMax {
		t.Fatalf("%d entries, want %d", len(got), unopenedMax)
	}
	for _, u := range got {
		if u.Host == "a.example" || u.Host == "b.example" || u.Host == "n00.example" {
			t.Fatalf("%s outlived newer entries", u.Host)
		}
	}

	// The connection stops answering: what failed in the minutes before is
	// its doing, and nothing is taken down while that lasts.
	d.mu.Lock()
	d.unopened = map[string]*Unopened{
		"old.example":   {Host: "old.example", Time: time.Now().Add(-unopenedDoubt - time.Minute), Count: 1},
		"fresh.example": {Host: "fresh.example", Time: time.Now().Add(-30 * time.Second), Count: 1},
	}
	d.mu.Unlock()
	d.recordHealth(lineDown{errors.New("down")})
	d.rememberUnopened("during.example", "x")
	got = d.unopenedList()
	if len(got) != 1 || got[0].Host != "old.example" {
		t.Fatalf("after a failed health check: %+v", got)
	}
	d.recordHealth(nil)
	d.rememberUnopened("after.example", "x")
	if got = d.unopenedList(); len(got) != 2 || got[0].Host != "after.example" {
		t.Fatalf("after the checks pass again: %+v", got)
	}
}

func TestUnopenedOverTheControlSocket(t *testing.T) {
	d, _ := rig(t, Options{})
	d.rememberUnopened("a.example", "why")
	r, err := d.handle(context.Background(), ipc.Request{Cmd: "unopened"})
	if err != nil {
		t.Fatal(err)
	}
	l, ok := r.([]Unopened)
	if !ok || len(l) != 1 || l[0].Host != "a.example" {
		t.Fatalf("%T %+v", r, r)
	}
}
