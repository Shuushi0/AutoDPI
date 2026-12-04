package lab

import (
	"strings"
	"testing"

	"github.com/Shuushi0/AutoDPI/internal/i18n"
	"github.com/Shuushi0/AutoDPI/internal/probe"
)

// The table has a TLS 1.2 row under each target, and the verdict tells a
// technique that opens only the TLS 1.3 handshake from one that opens both.
func TestMatrixShowsTLS12(t *testing.T) {
	t.Setenv("AUTODPI_LANG", "en")
	i18n.Reload()
	t.Cleanup(i18n.Reload)

	m := newMatrix([]string{"discord.com", "example.org"}, []string{"192.0.2.1", "192.0.2.2"}, []string{"direct", "sb:tlsrec", "sb:tlsspoof"})
	// discord.com: blocked directly; tlsrec opens TLS 1.3 only, tlsspoof both.
	m.set(0, 0, 0, 0, probe.Reset)
	m.set(1, 0, 0, 0, probe.Reset)
	m.set(0, 0, 1, 2, 0)
	m.set(1, 0, 1, 0, probe.Reset)
	m.set(0, 0, 2, 2, 0)
	m.set(1, 0, 2, 2, 0)
	// example.org: open everywhere.
	for v := range 2 {
		for c := range 3 {
			m.set(v, 1, c, 2, 0)
		}
	}
	var b strings.Builder
	m.print(&b)
	out := b.String()

	lines := strings.Split(out, "\n")
	var row12 string
	for i, l := range lines {
		if strings.HasPrefix(l, "discord.com") && i+1 < len(lines) {
			row12 = lines[i+1]
		}
	}
	if !strings.Contains(row12, "with TLS 1.2") || strings.Count(row12, "rst") != 2 || !strings.Contains(row12, "ok") {
		t.Fatalf("TLS 1.2 row under discord.com: %q\n%s", row12, out)
	}
	if !strings.Contains(out, "✓ sb:tlsrec (not with TLS 1.2)") {
		t.Errorf("tlsrec not marked as TLS 1.3 only:\n%s", out)
	}
	if !strings.Contains(out, "✓ sb:tlsspoof\n") {
		t.Errorf("tlsspoof not listed as opening both:\n%s", out)
	}
	if !strings.Contains(out, "1 targets do not open directly") {
		t.Errorf("verdict count:\n%s", out)
	}
}

// A target that opens directly with TLS 1.3 but not with TLS 1.2 still counts
// as blocked: programs that speak TLS 1.2 cannot reach it.
func TestMatrixBlockedOnlyForTLS12(t *testing.T) {
	t.Setenv("AUTODPI_LANG", "en")
	i18n.Reload()
	t.Cleanup(i18n.Reload)

	m := newMatrix([]string{"discord.com"}, []string{"192.0.2.1"}, []string{"direct", "sb:tlsspoof"})
	m.set(0, 0, 0, 2, 0)
	m.set(1, 0, 0, 0, probe.Reset)
	m.set(0, 0, 1, 2, 0)
	m.set(1, 0, 1, 2, 0)
	var b strings.Builder
	m.print(&b)
	if out := b.String(); !strings.Contains(out, "1 targets do not open directly") || !strings.Contains(out, "✓ sb:tlsspoof\n") {
		t.Fatalf("got:\n%s", out)
	}
}
