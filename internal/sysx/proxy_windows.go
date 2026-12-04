package sysx

import (
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The proxy browsers and most programs use is this user's WinINET setting
// (Settings › Network › Proxy), kept under HKCU: read and changed as the
// user, with no permission prompt. The tray app does it, never the service.
const inetKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

var (
	wininet              = windows.NewLazySystemDLL("wininet.dll")
	pInternetSetOptionW  = wininet.NewProc("InternetSetOptionW")
	optionSettingsChange = uintptr(39) // INTERNET_OPTION_SETTINGS_CHANGED
	optionRefresh        = uintptr(37) // INTERNET_OPTION_REFRESH
)

// LeftProxy returns the user's proxy setting when it is on and points at
// this computer; nil otherwise.
func LeftProxy() *LocalProxy {
	k, err := registry.OpenKey(registry.CURRENT_USER, inetKey, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	if on, _, err := k.GetIntegerValue("ProxyEnable"); err != nil || on == 0 {
		return nil
	}
	server, _, err := k.GetStringValue("ProxyServer")
	if err != nil {
		return nil
	}
	host, port, ok := loopbackProxy(server)
	if !ok {
		return nil
	}
	return &LocalProxy{Host: host, Port: port, Alive: answers(host, port)}
}

// ClearUserProxy turns the user's proxy setting off (the address stays, as
// when it is switched off in Settings) and tells the running programs.
func ClearUserProxy() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, inetKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetDWordValue("ProxyEnable", 0); err != nil {
		return err
	}
	if pInternetSetOptionW.Find() == nil {
		_, _, _ = pInternetSetOptionW.Call(0, optionSettingsChange, 0, 0)
		_, _, _ = pInternetSetOptionW.Call(0, optionRefresh, 0, 0)
	}
	return nil
}
