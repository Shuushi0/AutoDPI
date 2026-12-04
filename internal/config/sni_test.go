package config

import "testing"

func TestValidSNI(t *testing.T) {
	for s, want := range map[string]bool{"www.google.com": true, "localhost": true, "4": false, "1.2.3.4": false, "a.b.c.123": false, "": false} {
		if got := ValidSNI(s); got != want {
			t.Errorf("ValidSNI(%q) = %v, want %v", s, got, want)
		}
	}
}
