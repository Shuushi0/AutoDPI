package ui

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Shuushi0/AutoDPI/internal/domain"
)

// What people paste into the page's fields, through the page's own code
// (common.js, run with node) and then through what the service makes of it.
func TestWhatTheFieldsMakeOfAnAddress(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	src, err := os.ReadFile(filepath.Join("web", "common.js"))
	if err != nil {
		t.Fatal(err)
	}
	fn := regexp.MustCompile(`(?s)function asciiName\(s\) \{.*?\n\}\n`).Find(src)
	if fn == nil {
		t.Fatal("asciiName is not in common.js")
	}
	// want: the name listed; "" for "refused, with what was typed in the message"
	cases := []struct{ in, want string }{
		{"example.com", "example.com"}, {" Example.COM ", "example.com"}, {"example.com.", "example.com"}, {"*.example.com", "example.com"},
		{"örnek.com.tr", "xn--rnek-4qa.com.tr"}, {" ÖRNEK.com.tr ", "xn--rnek-4qa.com.tr"}, {"örnek.com.tr.", "xn--rnek-4qa.com.tr"}, {"*.örnek.com.tr", "xn--rnek-4qa.com.tr"},
		{"xn--rnek-4qa.com.tr", "xn--rnek-4qa.com.tr"}, {"ışık.com", "xn--k-ekaa7p.com"},
		{"örnek.com/yol?a=ş", "xn--rnek-4qa.com"}, {"örnek.com:8080", "xn--rnek-4qa.com"},
		{"https://example.com", "example.com"}, {"https://example.com/yol", "example.com"},
		{"https://örnek.com.tr", "xn--rnek-4qa.com.tr"}, {"https://örnek.com.tr/yol", "xn--rnek-4qa.com.tr"}, {"http://örnek.com", "xn--rnek-4qa.com"}, {"https://www.örnek.com.tr/", "www.xn--rnek-4qa.com.tr"}, {"https://example.com/şarkı", "example.com"},
		{"example.com/şarkı", "example.com"},
		{"örnek com", ""}, {"ö", ""}, {"", ""}, {"HTTPS://Example.com:8443/a?b#c", "example.com"}, {"https://user:pw@example.com/", "example.com"}, {"https://example.com./", "example.com"}, {"https://", ""}, {"https:// example.com", ""}, {"http://[::1]/", ""}, {"ftp://example.com", ""}, {"ftp://örnek.com", ""}, {"//örnek.com/x", "xn--rnek-4qa.com"}, {"example.com/yol", "example.com"}, {"example.com:443", "example.com"}, {"192.0.2.1", ""}, {"https://192.0.2.1", ""}, {"::1", ""}, {"[::1]", ""}, {"１.２.３.４", ""}, {"ö@example.com", "example.com"},
	}
	var in []string
	for _, c := range cases {
		in = append(in, strings.TrimSpace(c.in))
	}
	arg, _ := json.Marshal(in)
	out, err := exec.Command(node, "-e", string(fn)+"console.log(JSON.stringify("+string(arg)+".map(asciiName)))").Output()
	if err != nil {
		t.Fatal(err)
	}
	var sent []string
	if err := json.Unmarshal(out, &sent); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		got, ok := domain.Normalize(sent[i])
		t.Logf("%-28q sent %-28q listed %q", c.in, sent[i], got)
		if ok != (c.want != "") || got != c.want {
			t.Errorf("%q: the page sends %q, the service lists %q; want %q", c.in, sent[i], got, c.want)
		}
		if !ok && (sent[i] == "http" || sent[i] == "https") {
			t.Errorf("%q: refused as %q, which nobody typed", c.in, sent[i])
		}
	}
}

// The same in "local domains", where a single word is a name: the page sends
// "https" for https://şirket.local, and the service saves it.
func TestASchemeDoesNotBecomeALocalDomain(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	common, _ := os.ReadFile(filepath.Join("web", "common.js"))
	app, _ := os.ReadFile(filepath.Join("web", "app.js"))
	fn := regexp.MustCompile(`(?s)function asciiName\(s\) \{.*?\n\}\n`).Find(common)
	expr := regexp.MustCompile(`local_domains: (\$\("local_domains"\)\.value.*),\n`).FindSubmatch(app)
	if fn == nil || expr == nil {
		t.Fatal("the page's code reads differently now")
	}
	out, err := exec.Command(node, "-e", `const $ = () => ({value: "https://şirket.local"});`+string(fn)+"console.log(JSON.stringify({local_domains: "+string(expr[1])+"}))").Output()
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)
	code, body := h.do(t, "POST", "/api/config", string(out), nil)
	saved, _ := os.ReadFile(h.cfg)
	if code == 200 && strings.Contains(string(saved), `"https"`) {
		t.Errorf("the page sends %s and it is saved: %s", out, body)
	}
}
