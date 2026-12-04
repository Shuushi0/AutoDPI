package netx

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// slowDoH is an HTTPS (HTTP/2) DoH server that answers after delay, built
// on the real transport NewDoHServers makes (its timeouts included).
func slowDoH(t *testing.T, delay time.Duration) (*DoH, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
		fmt.Fprint(w, `{"Status":0,"Answer":[{"type":1,"data":"192.0.2.7"}]}`)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	d := NewDoHServers(&Dialer{}, []string{"127.0.0.1"})
	tr := d.Client.Transport.(*http.Transport)
	tr.TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	tr.TLSClientConfig.NextProtos = []string{"h2"}
	d.Bases = []string{srv.URL}
	return d, &hits
}

// A line whose resolver answers in 6 s: the daemon's second check gives each
// request 8 s (checkWait), so the lookup should pass.
func TestASixSecondAnswerPassesTheSecondCheck(t *testing.T) {
	if testing.Short() {
		t.Skip("real time")
	}
	d, _ := slowDoH(t, 6*time.Second)
	start := time.Now()
	ips, err := d.LookupIPv4Within(context.Background(), "example.com", 8*time.Second)
	t.Logf("wait=8s: %v %v after %v", ips, err, time.Since(start).Round(time.Millisecond))
	if err != nil {
		t.Fatalf("a 6 s answer with an 8 s wait failed: %v", err)
	}
}

// And the third check, which gives it 12 s.
func TestASixSecondAnswerPassesTheThirdCheck(t *testing.T) {
	if testing.Short() {
		t.Skip("real time")
	}
	d, _ := slowDoH(t, 6*time.Second)
	ips, err := d.LookupIPv4Within(context.Background(), "example.com", 12*time.Second)
	if err != nil {
		t.Fatalf("a 6 s answer with a 12 s wait failed: %v (%v)", err, ips)
	}
}
