package service

import (
	"path/filepath"
	"strings"
)

// conflictExes are the program files of GoodbyeDPI and zapret (sysx's
// conflictingTools), for recognising the Windows services that start them.
var conflictExes = []string{"goodbyedpi.exe", "winws.exe"}

// conflictService tells whether a Windows service starts GoodbyeDPI or
// zapret: by the file name of its program (not by a folder that happens to
// contain one), or by the service's own name, which also catches one
// started through a wrapper such as nssm.
func conflictService(name, binPath string) bool {
	n := strings.ToLower(name)
	if n == "goodbyedpi" || strings.HasPrefix(n, "zapret") || strings.HasPrefix(n, "winws") {
		return true
	}
	exe := strings.ToLower(serviceProgram(binPath))
	for _, c := range conflictExes {
		if filepath.Base(strings.ReplaceAll(exe, `\`, "/")) == c {
			return true
		}
	}
	return false
}

// serviceProgram is the program of a service's command line: the quoted
// part, or up to the first ".exe" that ends a word.
func serviceProgram(bin string) string {
	bin = strings.TrimSpace(bin)
	if strings.HasPrefix(bin, `"`) {
		if i := strings.Index(bin[1:], `"`); i >= 0 {
			return bin[1 : i+1]
		}
		return bin[1:]
	}
	// The first ".exe" that ends a word: one inside a folder's name
	// (goodbyedpi.exe.old\svc.exe) is not the program.
	low := strings.ToLower(bin)
	for i := 0; ; {
		j := strings.Index(low[i:], ".exe")
		if j < 0 {
			break
		}
		end := i + j + 4
		if end == len(bin) || bin[end] == ' ' || bin[end] == '\t' {
			return bin[:end]
		}
		i = end
	}
	if f := strings.Fields(bin); len(f) > 0 {
		return f[0]
	}
	return ""
}
