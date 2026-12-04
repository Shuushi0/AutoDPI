package main

import (
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/Shuushi0/AutoDPI/internal/i18n"
)

// The popup is the window the tray icon opens, the counterpart of the macOS
// menu bar popover: the compact page (/mini) in a WebView2 control. It runs
// in a process of its own (`autodpi-tray --popup URL`) so the browser engine
// only costs memory while it is in use: once hidden for popupLinger the
// process exits, and the next click starts a fresh one.
//
// Opened by "AutoDPI Setup.exe" from the unpacked folder it is an ordinary
// window instead (--window): in the middle of the screen, on the taskbar,
// with a title bar, and it stays when something else is clicked. The tray
// window hid on SmartScreen, on the permission prompt and on the Explorer
// window it was started from, and on a friend's PC the setup seemed to
// vanish a few seconds after it opened.

const (
	popupClass = "AutoDPIPopup"
	// setupClass is the setup's ordinary window (--window). A class of its
	// own: a copy updating the installed AutoDPI has its window open next to
	// the installed icon's, and each must find its own.
	setupClass  = "AutoDPISetup"
	popupLinger = 30 * time.Second
	popupWidth  = 372 // logical pixels, the macOS popover's size; scaled by the monitor's DPI
	popupHeight = 640
	lingerTimer = 1
)

type popup struct {
	hwnd     windows.Handle
	web      *edge.Chromium
	url      string
	hiddenAt time.Time
	window   bool // an ordinary window (the setup), not the tray's popover
	icons    []windows.Handle
}

var pop popup

func runPopup(url string, window bool) int {
	if pSetDpiAwarenessCtx.Find() == nil { // Windows 10 1703+
		_, _, _ = pSetDpiAwarenessCtx.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	}
	pop.url = url
	pop.window = window
	if !pop.create() {
		return 1
	}
	pop.show()
	var m msg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return 0
		}
		_, _, _ = pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (p *popup) class() string {
	if p.window {
		return setupClass
	}
	return popupClass
}

func (p *popup) create() bool {
	var inst windows.Handle
	_ = windows.GetModuleHandleEx(0, nil, &inst)
	cursor, _, _ := pLoadCursor.Call(0, idcArrow)
	wc := wndClassEx{
		Style:     csDropShadow,
		WndProc:   windows.NewCallback(popupProc),
		Instance:  inst,
		Cursor:    windows.Handle(cursor),
		ClassName: utf16(p.class()),
	}
	if p.window {
		wc.Style = 0
	}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, _ := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return false
	}
	exStyle, style, title := uintptr(wsExToolWindow|wsExTopmost), uintptr(wsPopup), "AutoDPI"
	if p.window {
		exStyle, style, title = wsExAppWindow, wsOverlapped|wsCaption|wsSysMenu|wsMinimizeBox, i18n.T("AutoDPI Kurulum", "AutoDPI Setup")
	}
	h, _, _ := pCreateWindowEx.Call(exStyle, uintptr(unsafe.Pointer(utf16(p.class()))),
		uintptr(unsafe.Pointer(utf16(title))), style, 0, 0, popupWidth, popupHeight, 0, 0, uintptr(inst), 0)
	if h == 0 {
		return false
	}
	p.hwnd = windows.Handle(h)
	if pDwmSetWindowAttr.Find() == nil {
		pref := uint32(dwmRound)
		_, _, _ = pDwmSetWindowAttr.Call(h, dwmCornerPrf, uintptr(unsafe.Pointer(&pref)), 4)
		if p.window && appsUseDarkTheme() {
			on := uint32(1)
			_, _, _ = pDwmSetWindowAttr.Call(h, dwmDarkMode, uintptr(unsafe.Pointer(&on)), 4)
		}
	}
	if p.window {
		p.setIcons()
	}
	p.place()

	web := edge.NewChromium()
	if dir, err := os.UserCacheDir(); err == nil { // %LOCALAPPDATA%: the install directory is not the user's
		web.DataPath = filepath.Join(dir, "AutoDPI", "WebView2")
	}
	if !web.Embed(h) {
		// No WebView2 runtime: the full panel in the browser is the next best thing.
		openURL(strings.Replace(p.url, "/mini?", "/?", 1))
		return false
	}
	if s, err := web.GetSettings(); err == nil {
		_ = s.PutAreDefaultContextMenusEnabled(false)
		_ = s.PutAreDevToolsEnabled(false)
		_ = s.PutIsStatusBarEnabled(false)
		_ = s.PutIsZoomControlEnabled(false)
		_ = s.PutAreBrowserAcceleratorKeysEnabled(false) // no Ctrl+P, F5 or Ctrl+F in a popup
	}
	// The page's own background (mini.css) while it loads, so the window does
	// not flash white in the dark theme.
	if c := web.GetController(); c != nil {
		if c2 := c.GetICoreWebView2Controller2(); c2 != nil {
			bg := edge.COREWEBVIEW2_COLOR{A: 255, R: 0xf5, G: 0xf5, B: 0xf7}
			if appsUseDarkTheme() {
				bg = edge.COREWEBVIEW2_COLOR{A: 255, R: 0x20, G: 0x21, B: 0x24}
			}
			_ = c2.PutDefaultBackgroundColor(bg)
		}
	}
	p.web = web
	web.Resize()
	web.Navigate(p.url)
	return true
}

// place puts the window next to the notification area: at the cursor (the
// click on the tray icon), pushed inside the work area, on whichever edge the
// taskbar is. The setup window goes in the middle of the screen instead.
func (p *popup) place() {
	scale := 1.0
	dpi := uintptr(96)
	if pGetDpiForWindow.Find() == nil {
		if d, _, _ := pGetDpiForWindow.Call(uintptr(p.hwnd)); d > 0 {
			dpi = d
			scale = float64(d) / 96
		}
	}
	w, h := int32(popupWidth*scale), int32(popupHeight*scale)
	margin := int32(12 * scale)

	var c point
	_, _, _ = pGetCursorPos.Call(uintptr(unsafe.Pointer(&c)))
	mon, _, _ := pMonitorFromPoint.Call(uintptr(*(*uint64)(unsafe.Pointer(&c))), monitorNear)
	mi := monitorInfo{}
	mi.Size = uint32(unsafe.Sizeof(mi))
	_, _, _ = pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
	work := mi.Work

	if p.window {
		// The page gets the same room as in the popover; the title bar and
		// the frame come on top of it.
		r := rect{0, 0, w, h}
		if pAdjustRectForDpi.Find() == nil {
			_, _, _ = pAdjustRectForDpi.Call(uintptr(unsafe.Pointer(&r)), wsOverlapped|wsCaption|wsSysMenu|wsMinimizeBox, 0, wsExAppWindow, dpi)
		} else {
			_, _, _ = pAdjustRect.Call(uintptr(unsafe.Pointer(&r)), wsOverlapped|wsCaption|wsSysMenu|wsMinimizeBox, 0, wsExAppWindow)
		}
		w, h = r.Right-r.Left, min(r.Bottom-r.Top, work.Bottom-work.Top)
		x := work.Left + (work.Right-work.Left-w)/2
		y := work.Top + (work.Bottom-work.Top-h)/2
		_, _, _ = pSetWindowPos.Call(uintptr(p.hwnd), 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpNoZOrder|swpNoActive)
		return
	}
	h = min(h, work.Bottom-work.Top-2*margin)

	// Opened from the Start menu, or from an icon in the hidden-icons
	// flyout, the cursor is somewhere on the screen and the window opened
	// there, a different place each time. It belongs at the notification
	// area: the corner of the taskbar's edge where the clock is.
	if c.X >= work.Left && c.X < work.Right && c.Y >= work.Top && c.Y < work.Bottom {
		mon := mi.Monitor
		switch {
		case work.Top > mon.Top:
			c = point{work.Right - 1, work.Top - 1}
		case work.Left > mon.Left:
			c = point{work.Left - 1, work.Bottom - 1}
		case work.Right < mon.Right:
			c = point{work.Right, work.Bottom - 1}
		default: // at the bottom, or hidden there
			c = point{work.Right - 1, work.Bottom}
		}
	}

	x, y := c.X-w/2, c.Y-h/2
	switch {
	case c.Y >= work.Bottom: // taskbar at the bottom (the usual case)
		y = work.Bottom - h - margin
	case c.Y < work.Top:
		y = work.Top + margin
	}
	switch {
	case c.X >= work.Right:
		x = work.Right - w - margin
	case c.X < work.Left:
		x = work.Left + margin
	}
	x = max(work.Left+margin, min(x, work.Right-w-margin))
	y = max(work.Top+margin, min(y, work.Bottom-h-margin))
	_, _, _ = pSetWindowPos.Call(uintptr(p.hwnd), hwndTopmost, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpNoActive)
}

func (p *popup) visible() bool {
	r, _, _ := pIsWindowVisible.Call(uintptr(p.hwnd))
	return r != 0
}

func (p *popup) show() {
	_, _, _ = pKillTimer.Call(uintptr(p.hwnd), lingerTimer)
	if p.window {
		// Placed once, when it opens; afterwards it stays where it was moved.
		if !p.visible() {
			p.place()
		}
		_, _, _ = pShowWindow.Call(uintptr(p.hwnd), swRestore)
	} else {
		p.place()
	}
	_, _, _ = pShowWindow.Call(uintptr(p.hwnd), swShow)
	_, _, _ = pSetForegroundWindow.Call(uintptr(p.hwnd))
	if p.web != nil {
		_ = p.web.Show()
		p.web.Resize()
		p.web.Focus()
	}
}

func (p *popup) hide() {
	if p.window || !p.visible() {
		return // the setup window closes only with its own close button
	}
	if p.web != nil {
		_ = p.web.Hide() // the page sees "hidden" and stops polling
	}
	_, _, _ = pShowWindow.Call(uintptr(p.hwnd), swHide)
	p.hiddenAt = time.Now()
	_, _, _ = pSetTimer.Call(uintptr(p.hwnd), lingerTimer, uintptr(popupLinger.Milliseconds()), 0)
}

func popupProc(hwnd, m, wp, lp uintptr) uintptr {
	p := &pop
	switch uint32(m) {
	case wmActivate:
		if wp&0xFFFF == waInactive {
			p.hide() // a click anywhere else closes it, like a menu
		} else if p.web != nil {
			// The page lives in another process's window. Without the focus
			// handed to it, the first click after the window came to the
			// front only activated it, and a button had to be pressed twice
			// (seen on Windows: "Try for 5 minutes", the power menu).
			p.web.Focus()
		}
	case msgToggle:
		switch {
		case p.window:
			p.show() // the tray icon brings it to the front

		case p.visible():
			p.hide()
		case time.Since(p.hiddenAt) < 300*time.Millisecond:
			// The click on the tray icon that took the focus away and hid it.
		default:
			p.show()
		}
		return 0
	case msgShow:
		p.show()
		return 0
	case msgHide:
		p.hide()
		return 0
	case wmTimer:
		if wp == lingerTimer {
			_, _, _ = pDestroyWindow.Call(hwnd)
		}
		return 0
	case wmDPIChanged:
		if p.window {
			// Moved to a screen with another scale (also right at the start,
			// from the primary screen to the one with the cursor): Windows
			// suggests the size that keeps the page the same.
			var r rect
			_, _, _ = pMoveMemory.Call(uintptr(unsafe.Pointer(&r)), lp, unsafe.Sizeof(r)) // lParam: the suggested RECT
			_, _, _ = pSetWindowPos.Call(hwnd, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), swpNoZOrder|swpNoActive)
		}
		if p.web != nil {
			p.web.Resize()
		}
	case wmSize:
		if p.web != nil {
			p.web.Resize()
		}
	case wmClose:
		_, _, _ = pDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		for _, i := range p.icons {
			_, _, _ = pDestroyIcon.Call(uintptr(i))
		}
		_, _, _ = pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, m, wp, lp)
	return r
}

// setIcons gives the setup window the shield on its title bar and taskbar
// button; the program has no icon resource of its own.
func (p *popup) setIcons() {
	ico := trayIcon("active")
	for _, want := range []struct {
		kind uintptr
		px   int
	}{{iconSmall, 16}, {iconBig, 32}} {
		img := icoImage(ico, want.px)
		if img == nil {
			continue
		}
		h, _, _ := pCreateIconFromRes.Call(uintptr(unsafe.Pointer(&img[0])), uintptr(len(img)), 1, 0x00030000, uintptr(want.px), uintptr(want.px), 0)
		if h == 0 {
			continue
		}
		p.icons = append(p.icons, windows.Handle(h))
		_, _, _ = pSendMessage.Call(uintptr(p.hwnd), wmSetIcon, want.kind, h)
	}
}

// icoImage returns the image of size px from an .ico file's bytes (the
// entry's own data, the form CreateIconFromResourceEx takes).
func icoImage(ico []byte, px int) []byte {
	if len(ico) < 6 {
		return nil
	}
	n := int(ico[4]) | int(ico[5])<<8
	for i := 0; i < n; i++ {
		e := 6 + 16*i
		if e+16 > len(ico) {
			return nil
		}
		w := int(ico[e])
		if w == 0 {
			w = 256
		}
		size := int(ico[e+8]) | int(ico[e+9])<<8 | int(ico[e+10])<<16 | int(ico[e+11])<<24
		off := int(ico[e+12]) | int(ico[e+13])<<8 | int(ico[e+14])<<16 | int(ico[e+15])<<24
		if w == px && off >= 0 && size > 0 && off+size <= len(ico) {
			return ico[off : off+size]
		}
	}
	return nil
}

// appsUseDarkTheme reports the Windows app theme (Settings > Personalization >
// Colors), the one WebView2 answers prefers-color-scheme from.
func appsUseDarkTheme() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AppsUseLightTheme")
	return err == nil && v == 0
}

// openURL hands url to the default browser.
func openURL(url string) {
	_ = windows.ShellExecute(0, utf16("open"), utf16(url), nil, nil, swShow)
}
