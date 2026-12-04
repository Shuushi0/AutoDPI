//go:build !windows

package sysx

// LeftProxy is Windows'; the macOS app looks at the system proxy itself.
func LeftProxy() *LocalProxy { return nil }

// ClearUserProxy is Windows'.
func ClearUserProxy() error { return nil }
