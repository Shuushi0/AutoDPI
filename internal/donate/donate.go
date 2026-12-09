// Package donate holds where AutoDPI can be supported: the GitHub Sponsors
// page and two crypto addresses. The pages (internal/ui/web) get them from
// here; the macOS app keeps its own copy (macos-app/Sources/Donate.swift),
// and a test keeps the two the same.
package donate

const (
	// SponsorsURL is the GitHub Sponsors page.
	SponsorsURL = "https://github.com/sponsors/Shuushi0"
	// BTC is a native SegWit address (bc1q…). Not set yet: the apps say "Soon".
	BTC = ""
	// USDT is a TRON address (T…), for USDT on TRON (TRC-20) only. Not set
	// yet: the apps say "Soon".
	USDT = ""
)
