package ui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Shuushi0/AutoDPI/internal/config"
)

// A decoy name that is no host name is refused when saving, with a reason;
// loading used to swap in the default and the file kept the bad value.
func TestMergeConfigRefusesBadSNI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	in := settingsOf(config.Default())
	in.SpoofSNI = "4"
	if _, err := MergeConfig(path, in); err == nil || !strings.Contains(err.Error(), "4") {
		t.Fatalf("err = %v, want a refusal naming the value", err)
	}
	in.SpoofSNI = "www.google.com"
	if _, err := MergeConfig(path, in); err != nil {
		t.Fatalf("a good name: %v", err)
	}
}
