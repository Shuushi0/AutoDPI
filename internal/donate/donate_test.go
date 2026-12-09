package donate

import (
	"bytes"
	"crypto/sha256"
	"math/big"
	"os"
	"regexp"
	"strings"
	"testing"
)

// An address that is set must be one the wallets take for its network: a
// typo here sends people's money nowhere.
func TestAddressFormats(t *testing.T) {
	if BTC != "" && !regexp.MustCompile(`^bc1q[02-9ac-hj-np-z]{38,58}$`).MatchString(BTC) {
		t.Errorf("BTC %q is not a native SegWit (bc1q…) address", BTC)
	}
	if USDT != "" && !regexp.MustCompile(`^T[1-9A-HJ-NP-Za-km-z]{33}$`).MatchString(USDT) {
		t.Errorf("USDT %q is not a TRON (T…) address", USDT)
	}
	if !strings.HasPrefix(SponsorsURL, "https://github.com/sponsors/") {
		t.Errorf("SponsorsURL = %q", SponsorsURL)
	}
}

// The format alone lets a mistyped letter through; each kind of address
// carries a checksum that does not.
func TestAddressChecksums(t *testing.T) {
	if BTC != "" && !bech32OK(BTC) {
		t.Errorf("BTC %q: the checksum does not match, a character is wrong", BTC)
	}
	if USDT != "" && !base58OK(USDT) {
		t.Errorf("USDT %q: the checksum does not match, a character is wrong", USDT)
	}
	// The checks themselves: a real address passes, with one letter changed it does not.
	for addr, want := range map[string]bool{"bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4": true, "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t5": false} {
		if bech32OK(addr) != want {
			t.Errorf("bech32OK(%q) = %v", addr, !want)
		}
	}
	for addr, want := range map[string]bool{"TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t": true, "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6u": false} {
		if base58OK(addr) != want {
			t.Errorf("base58OK(%q) = %v", addr, !want)
		}
	}
}

// bech32OK checks a bc1q… address (BIP 173).
func bech32OK(addr string) bool {
	const set = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"
	values := []int{3, 3, 0, 2, 3} // "bc", expanded
	for _, c := range strings.TrimPrefix(addr, "bc1") {
		i := strings.IndexRune(set, c)
		if i < 0 {
			return false
		}
		values = append(values, i)
	}
	chk := 1
	for _, v := range values {
		top := chk >> 25
		chk = (chk&0x1ffffff)<<5 ^ v
		for i, g := range []int{0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3} {
			if top>>i&1 == 1 {
				chk ^= g
			}
		}
	}
	return chk == 1
}

// base58OK checks a TRON address: 0x41, 20 bytes and four of a double SHA-256.
func base58OK(addr string) bool {
	const set = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"
	n := new(big.Int)
	for _, c := range addr {
		i := strings.IndexRune(set, c)
		if i < 0 {
			return false
		}
		n.Add(n.Mul(n, big.NewInt(58)), big.NewInt(int64(i)))
	}
	b := n.Bytes()
	if len(b) != 25 || b[0] != 0x41 {
		return false
	}
	h := sha256.Sum256(b[:21])
	h = sha256.Sum256(h[:])
	return bytes.Equal(h[:4], b[21:])
}

// The macOS app has its own copy of the three; it must say the same.
func TestMacAppAgrees(t *testing.T) {
	b, err := os.ReadFile("../../macos-app/Sources/Donate.swift")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for name, want := range map[string]string{"sponsors": SponsorsURL, "btc": BTC, "usdt": USDT} {
		m := regexp.MustCompile(`static let ` + name + ` = "([^"]*)"`).FindStringSubmatch(src)
		if m == nil {
			t.Errorf("Donate.swift has no %s", name)
		} else if m[1] != want {
			t.Errorf("Donate.swift %s = %q, Go has %q", name, m[1], want)
		}
	}
}

// The pages' QR codes (scripts/gen-donate-qr.sh) must be drawn from the
// addresses as they are now; an address not set yet has none.
func TestQRCodesAgree(t *testing.T) {
	for file, addr := range map[string]string{"qr-btc.svg": BTC, "qr-usdt.svg": USDT} {
		b, err := os.ReadFile("../ui/web/" + file)
		if addr == "" {
			if err == nil {
				t.Errorf("%s is there, but its address is not set: run scripts/gen-donate-qr.sh", file)
			}
		} else if err != nil {
			t.Errorf("%s: %v: run scripts/gen-donate-qr.sh", file, err)
		} else if !strings.Contains(string(b), `data-addr="`+addr+`"`) {
			t.Errorf("%s was drawn for another address: run scripts/gen-donate-qr.sh", file)
		}
	}
}

// The QR drawings carry data-addr as the rows do. A page script that takes
// them for rows stops there, and the settings page stays on "Connecting".
func TestScriptsTakeOnlyRows(t *testing.T) {
	for _, file := range []string{"common.js", "app.js", "mini.js"} {
		b, err := os.ReadFile("../ui/web/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), `("[data-addr]")`) {
			t.Errorf("%s selects [data-addr]: the QR drawings match it too, use li[data-addr]", file)
		}
	}
}
