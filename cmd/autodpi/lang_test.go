package main

import (
	"os"
	"testing"
)

// afterTests runs once every test is done: for what the tests share, which
// t.Cleanup would take away after the first of them.
var afterTests []func()

// The tests read the Turkish texts; the language must not follow the
// machine's (child processes inherit the variable).
func TestMain(m *testing.M) {
	os.Setenv("AUTODPI_LANG", "tr")
	code := m.Run()
	for _, f := range afterTests {
		f()
	}
	os.Exit(code)
}
