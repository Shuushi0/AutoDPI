package report

import (
	"os"
	"syscall"
)

// system is what this computer says about itself: the version, how names are
// resolved, whether a proxy is set (another tool's, left behind), and the
// service as launchd sees it. No addresses of the machine, no hardware ids.
func system() []sysCmd {
	return []sysCmd{
		{"macos.txt", "/usr/bin/sw_vers", nil},
		{"dns.txt", "/usr/sbin/scutil", []string{"--dns"}},
		{"proxy.txt", "/usr/sbin/scutil", []string{"--proxy"}},
		{"launchd.txt", "/bin/launchctl", []string{"print", "system/com.autodpi.daemon"}},
	}
}

func chownLike(file string, dir os.FileInfo) {
	if st, ok := dir.Sys().(*syscall.Stat_t); ok {
		_ = os.Chown(file, int(st.Uid), int(st.Gid))
	}
}
