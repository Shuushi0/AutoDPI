//go:build !darwin && !windows

package report

import "os"

// system: only what the program itself knows goes in here.
func system() []sysCmd { return nil }

func chownLike(string, os.FileInfo) {}
