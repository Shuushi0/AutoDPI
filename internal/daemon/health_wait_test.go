package daemon

import (
	"testing"
	"time"
)

// A slow line gets more time after each failed check, up to a limit.
func TestCheckWaitGrows(t *testing.T) {
	d := &Daemon{}
	for _, c := range []struct {
		slow, standby int
		want          time.Duration
	}{
		{0, 0, 4 * time.Second},
		{1, 0, 8 * time.Second},
		{0, 2, 12 * time.Second},
		{5, 0, 12 * time.Second},
	} {
		d.slow, d.standbyFails = c.slow, c.standby
		if got := d.checkWait(); got != c.want {
			t.Errorf("slow=%d standby=%d: %v, want %v", c.slow, c.standby, got, c.want)
		}
	}
}
