package ui

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/config"
)

// Whatever is in config.json, a save from the page goes through, gives a file
// the service reads, and keeps every key the page knows nothing of.
func TestASaveOverAnyFile(t *testing.T) {
	keep := `"ciadpi_args":"-s 1 & <x>","max_conn":4096,"first_byte_ms":9000,"future":{"a":[1,2.50,1e400,"ş\u0000"],"b":null},"":0,"İ":"ı"`
	usable := map[string]string{
		"plain": "{" + keep + "}", "CRLF": strings.ReplaceAll("{\n"+strings.ReplaceAll(keep, ",\"", ",\n\"")+"\n}\n", "\n", "\r\n"), "tabs and blanks after": "\t{" + keep + "}\r\n\r\n  ",
		"the same key twice": `{"hedge_ms":100,"future":1,"hedge_ms":700,` + keep + "}", "other case": `{"HEDGE_MS":100,"Language":"tr",` + keep + "}",
		"huge": `{"pad":"` + strings.Repeat("x", 5<<20) + `",` + keep + "}",
	}
	broken := map[string]string{"empty": "", "blank": " \n", "cut": `{"engines":["tlsr`, "BOM": "\xef\xbb\xbf{" + keep + "}", "UTF-16": "\xff\xfe{\x00}\x00", "wrong type": `{"engines":"tlsrec",` + keep + "}",
		"array": "[]", "a number": "3", "zeros": strings.Repeat("\x00", 4096), "a value out of range": `{"retest_hours":0}`, "invalid UTF-8 key": "{\"\xff\":1,\"hedge_ms\":\"x\"}", "deep": strings.Repeat("[", 20000)}
	save := func(t *testing.T, content string) (map[string]any, string) {
		h := newHarness(t)
		if err := os.WriteFile(h.cfg, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if code, body := h.do(t, "GET", "/api/config", "", nil); code != 200 || !json.Valid([]byte(body)) {
			t.Fatalf("GET %d %.200s", code, body)
		}
		code, body := h.do(t, "POST", "/api/config", `{"hedge_ms":900,"language":"en","local_domains":["corp.local"]}`, nil)
		if code != 200 {
			t.Fatalf("save: %d %.300s", code, body)
		}
		c, err := config.Load(h.cfg)
		if err != nil || c.HedgeMS != 900 || c.Language != "en" || len(c.LocalDomains) != 1 {
			t.Fatalf("after the save: %v %+v", err, c)
		}
		b, _ := os.ReadFile(h.cfg)
		var m map[string]any
		if err := json.Unmarshal([]byte(strings.Replace(string(b), "1e400", "1", 1)), &m); err != nil {
			t.Fatal(err)
		}
		return m, body
	}
	var want map[string]any
	if err := json.Unmarshal([]byte("{"+strings.Replace(keep, "1e400", "1", 1)+"}"), &want); err != nil {
		t.Fatal(err)
	}
	for name, c := range usable {
		t.Run(name, func(t *testing.T) {
			m, _ := save(t, c)
			for k, v := range want {
				if name == "the same key twice" && k == "future" {
					continue
				}
				if !reflect.DeepEqual(m[k], v) {
					t.Errorf("%q was %v, is %v", k, v, m[k])
				}
			}
		})
	}
	for name, c := range broken {
		t.Run(name, func(t *testing.T) {
			if _, msg := save(t, c); !strings.Contains(msg, ".broken-") {
				t.Errorf("the old file is not said to be kept: %s", msg)
			}
		})
	}
}

// Two pages save at once, each its own setting, for a while: no save is lost
// and the file is whole at every moment.
func TestTwoPagesSavingAtOnce(t *testing.T) {
	h := newHarness(t)
	h.srv.Save = saveDirect
	_ = os.WriteFile(h.cfg, []byte(`{"mine":7}`), 0o644)
	stop := make(chan struct{})
	var rd sync.WaitGroup
	rd.Add(1)
	go func() {
		defer rd.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			if b, err := os.ReadFile(h.cfg); err != nil || !json.Valid(b) {
				t.Errorf("half a file: %v %q", err, b)
				return
			}
			time.Sleep(200 * time.Microsecond)
		}
	}()
	var wg sync.WaitGroup
	for p := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 1; i <= 25; i++ {
				body := []string{fmt.Sprintf(`{"hedge_ms":%d}`, 1000+i), fmt.Sprintf(`{"retest_hours":%d}`, i), fmt.Sprintf(`{"direct_domains":["a%d.example.com"]}`, i), fmt.Sprintf(`{"spoof_sni":"www%d.example.com"}`, i)}[p]
				if code, b := h.do(t, "POST", "/api/config", body, nil); code != 200 {
					t.Errorf("%s: %d %s", body, code, b)
				}
			}
		}()
	}
	wg.Wait()
	close(stop)
	rd.Wait()
	c, err := config.Load(h.cfg)
	if err != nil || c.HedgeMS != 1025 || c.RetestHours != 25 || c.DirectDomains[0] != "a25.example.com" || c.SpoofSNI != "www25.example.com" {
		t.Errorf("%v %+v", err, c)
	}
}

// Anything at all sent to any endpoint: an answer, in JSON, and never a crash
// (which would end the connection and fail do).
func TestOddRequests(t *testing.T) {
	h := newHarness(t)
	_ = os.WriteFile(h.cfg, []byte(`{"mine":7}`), 0o644)
	bodies := []string{"", "null", "{}", "[]", "0", `"x"`, "{", `{"domain":null}`, `{"domain":""}`, `{"domain":" \t"}`, `{"domain":5}`, `{"domain":{"a":1}}`, `{"host":"\u0000"}`, `{"host":["a"]}`, `{"Host":"` + strings.Repeat("a", 60000) + `"}`,
		`{"state":"nonsense"}`, `{"name":"color","on":"yes"}`, `{"engines":null}`, `{"engines":[]}`, `{"engines":["tlsrec","tlsrec"]}`, `{"engines":[null]}`, `{"hedge_ms":-1}`, `{"hedge_ms":1e99}`, `{"hedge_ms":99999999999999999999}`, `{"doh_servers":["0.0.0.0"]}`, `{"doh_servers":["::"," 1.1.1.1 ","1.1.1.1"]}`, `{"doh_servers":["fe80::1%en0"]}`,
		`{"local_domains":[".."]}`, `{"local_domains":["com"]}`, `{"direct_domains":["com.tr"]}`, `{"direct_domains":[""]}`, `{"language":"xx"}`, `{"spoof_sni":"4"}`, `{"spoof_sni":""}`, `{"auto_update":1}`, `{"auto_update":1,"auto_update":2,"x":1}`, "\xff\xfe", strings.Repeat("[", 60000), strings.Repeat("x", 70<<10)}
	paths := []string{"/api/add", "/api/test", "/api/remove", "/api/lab", "/api/report", "/api/doctor", "/api/conflict", "/api/conflict/stop", "/api/menubar", "/api/show-state", "/api/proxy", "/api/proxy/clear", "/api/config",
		"/api/maint/restart", "/api/maint/..%2f..", "/api/maint/%00", "/api/update/install%20", "/api/update/" + strings.Repeat("a", 4000), "/api/tray/x", "/api/pause", "/api/open/reset"}
	n := 0
	for _, p := range paths {
		for _, b := range bodies {
			code, out := h.do(t, "POST", p, b, nil)
			n++
			if !json.Valid([]byte(out)) && code != 404 {
				t.Errorf("%.60s %.60s: %d %.100q", p, b, code, out)
			}
			if code == 500 {
				t.Errorf("%.60s %.60s: %d %.200s", p, b, code, out)
			}
			if c, err := config.Load(h.cfg); err != nil {
				t.Fatalf("%.60s %.60s: the file is broken now: %v %+v", p, b, err, c)
			}
		}
	}
	for _, p := range []string{"/", "/mini", "/%2e%2e/etc/passwd", "//", "/index.html", "/api/config/", "/?t=" + tok + "&t=x"} {
		h.do(t, "GET", p, "", nil)
	}
	r := rand.New(rand.NewSource(1))
	for range 1500 { // bytes of valid requests, shuffled
		b := []byte(bodies[r.Intn(len(bodies)-3)])
		for range 1 + r.Intn(3) {
			if len(b) > 0 {
				b[r.Intn(len(b))] = byte(r.Intn(256))
			}
		}
		code, out := h.do(t, "POST", paths[r.Intn(13)], string(b), nil)
		n++
		if code == 500 || !json.Valid([]byte(out)) {
			t.Errorf("%.80q: %d %.100s", b, code, out)
		}
	}
	if b, _ := os.ReadFile(h.cfg); !strings.Contains(string(b), `"mine": 7`) && !strings.Contains(string(b), `"mine":7`) {
		t.Errorf("a key of the user's went: %s", b)
	}
	t.Logf("%d requests", n)
}
