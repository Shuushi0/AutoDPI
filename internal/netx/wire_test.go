package netx

import (
	"strings"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

func TestQuestionNames(t *testing.T) {
	for _, bad := range []string{strings.Repeat("a", 64) + ".example", "a..example", strings.Repeat("abcdefgh.", 40) + "example"} {
		if _, err := question(bad, dnsmessage.TypeA); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	a, err := question("example.com", dnsmessage.TypeA)
	b, _ := question("example.com.", dnsmessage.TypeA)
	if err != nil || a != b {
		t.Errorf("%q, %q, %v", a, b, err)
	}
}

// "No such name" comes with the zone's SOA record, and a mailbox name in one
// may have a dot inside a label. It is final all the same.
func TestNoSuchNameWithAnOddSOARecord(t *testing.T) {
	name := func(labels ...string) (b []byte) {
		for _, l := range labels {
			b = append(append(b, byte(len(l))), l...)
		}
		return append(b, 0)
	}
	soa := append(name("ns", "example"), name("host.master", "example")...)
	soa = append(soa, make([]byte, 20)...)
	msg := []byte{0, 0, 0x81, 0x83, 0, 1, 0, 0, 0, 1, 0, 0}
	msg = append(append(msg, name("nope", "example")...), 0, 1, 0, 1)
	msg = append(append(msg, name("example")...), 0, 6, 0, 1, 0, 0, 0, 60, 0, byte(len(soa)))
	msg = append(msg, soa...)
	code, ans, err := answers(msg)
	if err != nil || code != dnsmessage.RCodeNameError || len(ans) != 0 {
		t.Fatalf("%v %v %v", code, ans, err)
	}
}
