//go:build !windows

// autodpi-tray is the Windows notification-area app; macOS has its own menu
// bar app (macos-app).
package main

import (
	"fmt"
	"os"

	"github.com/Shuushi0/AutoDPI/internal/i18n"
)

func main() {
	// The build of the Windows programs asks for their icon here (see
	// scripts/build-windows.sh).
	if len(os.Args) == 3 && os.Args[1] == "--write-icon" {
		if err := os.WriteFile(os.Args[2], appIcon(), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	fmt.Fprintln(os.Stderr, i18n.T("autodpi-tray yalnızca Windows içindir; macOS'ta menü çubuğu uygulamasını (AutoDPI.app) kullanın",
		"autodpi-tray is for Windows only; on macOS use the menu bar app (AutoDPI.app)"))
	os.Exit(1)
}
