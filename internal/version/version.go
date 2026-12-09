// Package version holds the release number every AutoDPI binary carries: the
// daemon reports it, the tray and the updater compare against it.
package version

import "runtime/debug"

const Version = "0.2.3-rc"

// Build tells one build of a version from another: the commit it was made
// from, and "-dirty" when the tree had changes that are in no commit. The
// release number alone could not: a build made on the way to a release and
// the release itself both said "0.1.2", in status, in the log and in a
// report, and the only way to tell them apart was the file's checksum.
// Empty for a build that carries no such stamp (go run, a source archive).
func Build() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	rev, dirty := "", false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return ""
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	if dirty {
		rev += "-dirty"
	}
	return rev
}

// Full is the release number with the build after it, when there is one.
func Full() string {
	if b := Build(); b != "" {
		return Version + " (" + b + ")"
	}
	return Version
}
