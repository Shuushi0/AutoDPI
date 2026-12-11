//go:build live

package netx

import (
	"context"
	"testing"
	"time"
)

// The servers the settings page names as examples, asked for real. Not part
// of an ordinary run, which must not depend on them: go test -tags live.
func TestServersWeNameAnswerLive(t *testing.T) {
	for _, s := range []string{"1.1.1.1", "1.0.0.1", "9.9.9.9", "8.8.8.8", "94.140.14.14"} {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		d := NewDoHServers(&Dialer{}, []string{s})
		ips, err := d.LookupIPv4(ctx, "example.com")
		txt, terr := d.LookupTXT(ctx, "AS13335.asn.cymru.com")
		ip, perr := d.PublicIP(ctx)
		cancel()
		if err != nil || len(ips) == 0 || perr != nil || !ip.IsValid() {
			t.Errorf("%s: %v %v; %v", s, ips, err, perr)
			continue
		}
		// The network's name: Quad9 does not always get this record, and
		// AutoDPI does without it.
		t.Logf("%s: %v %.40q %v", s, ips, txt, terr)
	}
}
