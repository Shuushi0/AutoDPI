package daemon

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// sing-box runs at level error so that tls_spoof can say why its decoy was
// not sent. Its other errors (one per failed connection) must not reach the
// log, its last line or its exit reason; a fatal line still does.
func TestSingBoxErrorsOnlyForTLSSpoof(t *testing.T) {
	var buf bytes.Buffer
	d := &Daemon{log: slog.New(slog.NewTextHandler(&buf, nil))}
	tap := slog.New(helperTap{d.log.Handler(), d})
	start := time.Now()

	// As sing-box prints them (timestamp on, colors on).
	tap.Info("+0300 2026-12-02 18:41:31 \x1b[31mERROR\x1b[0m [\x1b[38;5;138m3674197370\x1b[0m 1ms] connection: open connection to 127.0.0.1:9 using outbound/direct[direct]: dial tcp 127.0.0.1:9: connect: connection refused")
	if d.sbLastLine != "" || buf.Len() != 0 {
		t.Fatalf("a connection error got through: last line %q, log %q", d.sbLastLine, buf.String())
	}

	spoof := "+0300 2026-12-02 18:41:32 \x1b[31mERROR\x1b[0m [\x1b[38;5;138m1234\x1b[0m 0ms] tls_spoof setup: tls_spoof: open WinDivert: access denied"
	tap.Info(spoof)
	tap.Info(spoof) // the same reason is logged once
	if got := d.spoofReason(start); got != "tls_spoof setup: tls_spoof: open WinDivert: access denied" {
		t.Fatalf("spoofReason = %q", got)
	}
	if n := strings.Count(buf.String(), "could not send its decoy"); n != 1 {
		t.Fatalf("the reason was logged %d times, want once:\n%s", n, buf.String())
	}
	if d.spoofReason(time.Now().Add(time.Minute)) != "" {
		t.Fatal("an older reason was given for a later measurement")
	}

	tap.Info("\x1b[35mFATAL\x1b[0m[0000] start service: initialize inbound[tun-in]: permission denied")
	if !strings.Contains(d.sbFatal, "permission denied") {
		t.Fatalf("a fatal line was dropped: sbFatal %q", d.sbFatal)
	}
	// A fatal line with a timestamp, and the trace after a panic, still count.
	tap.Info("+0300 2026-12-02 18:41:33 \x1b[35mFATAL\x1b[0m [0 0ms] router: something broke")
	if !strings.Contains(d.sbLastLine, "something broke") {
		t.Fatalf("a timestamped fatal line was dropped: last line %q", d.sbLastLine)
	}
	tap.Info("goroutine 1 [running]:")
	if d.sbLastLine != "goroutine 1 [running]:" {
		t.Fatalf("a panic trace line was dropped: last line %q", d.sbLastLine)
	}
	if !d.log.Enabled(context.Background(), slog.LevelInfo) {
		t.Fatal("test setup: the daemon log should take info")
	}
}
