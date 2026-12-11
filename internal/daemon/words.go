package daemon

import (
	"regexp"
	"strings"
)

// The service words its states and events in English, once, where they
// happen: the log, the tests and the code that compares them all read that
// text. What the apps show is the same text put into the reader's language
// here, on its way out (status, the journal, the sites that did not open).
// A text this file does not know goes out as it is, in English.
//
// Kept apart from i18n.T, as a table, because the English text is the one
// written where things happen and compared by the log and the tests; this
// file only translates it on the way out.
//
// It also drops what only a log needs. A failed check carries the whole
// error ("DoH (all resolvers): 1.1.1.1: Get \"https://1.1.1.1/dns-query?…\":
// context deadline exceeded …"); on a status line that buried the one thing
// the user has to know, in either language.

type wording struct {
	re *regexp.Regexp
	tr string // $1, $2: the pattern's groups, themselves put into Turkish first
	en string // empty: the English text stays as it is
}

var wordings = []wording{
	// states
	{re: regexp.MustCompile(`(?s)^capture disabled \(--no-tun\)$`), tr: "yakalama kapalı (--no-tun)"},
	{re: regexp.MustCompile(`(?s)^(.+) is running and rewrites the same packets; capture released$`), tr: "$1 çalışıyor ve aynı paketleri değiştiriyor; yakalama bırakıldı"},
	{re: regexp.MustCompile(`(?s)^(.+) is running and rewrites the same packets; engages once it is closed$`), tr: "$1 çalışıyor ve aynı paketleri değiştiriyor; o kapatılınca devreye girer"},
	{re: regexp.MustCompile(`(?s)^no default route; capture released$`), tr: "internet bağlantısı yok; yakalama bırakıldı", en: "no internet connection; capture released"},
	{re: regexp.MustCompile(`(?s)^no default route; the capture waits for it to come back$`), tr: "internet bağlantısı yok; gelince kaldığı yerden sürer", en: "no internet connection; it carries on once the connection is back"},
	{re: regexp.MustCompile(`(?s)^no default route$`), tr: "internet bağlantısı yok", en: "no internet connection"},
	{re: regexp.MustCompile(`(?s)^sing-box is not up yet; traffic is untouched meanwhile$`), tr: "yakalama henüz hazır değil; bu sırada trafiğe dokunulmuyor", en: "the capture is not up yet; traffic is untouched meanwhile"},
	{re: regexp.MustCompile(`(?s)^another tunnel owns the traffic \((.+)\); capture released$`), tr: "trafiği başka bir tünel (VPN) yönetiyor ($1); yakalama bırakıldı", en: "another tunnel (a VPN) owns the traffic ($1); capture released"},
	{re: regexp.MustCompile(`(?s)^another tunnel owns the traffic \((.+)\); engages once it is gone$`), tr: "trafiği başka bir tünel (VPN) yönetiyor ($1); o kapanınca devreye girer", en: "another tunnel (a VPN) owns the traffic ($1); engages once it is gone"},
	{re: regexp.MustCompile(`(?s)^verifying the capture before taking over DNS$`), tr: "DNS devralınmadan önce yakalama doğrulanıyor"},
	{re: regexp.MustCompile(`(?s)^capture starting$`), tr: "yakalama başlıyor"},
	{re: regexp.MustCompile(`(?s)^capture released earlier; next attempt in (\S+)$`), tr: "yakalama daha önce bırakıldı; sonraki deneme $1 sonra"},
	// The connection, not the capture: every resolver unreachable around it.
	{re: regexp.MustCompile(`(?s)^not engaging, health check failed: DoH \(all resolvers\).*$`),
		tr: "devreye girmiyor: DNS sunucularına (DoH) bu ağdan ulaşılamıyor; bağlantı yanıt vermiyor ya da ağ bunu engelliyor",
		en: "not engaging: the DNS servers (DoH) cannot be reached from this network; the connection is not answering or the network blocks them"},
	{re: regexp.MustCompile(`(?s)^not engaging, health check failed: (.*)$`), tr: "devreye girmiyor, bağlantı denetimi geçmedi: $1"},
	{re: regexp.MustCompile(`(?s)^fail-open: checks failing for (\S+): DoH \(all resolvers\).*; capture released, retry in (\S+)$`),
		tr: "internet bağlantısı $1 boyunca yanıt vermedi; yakalama bırakıldı, $2 sonra yeniden denenecek",
		en: "the internet connection gave no answer for $1; capture released, retry in $2"},
	{re: regexp.MustCompile(`(?s)^fail-open: checks failing for (\S+): (.*); capture released, retry in (\S+)$`),
		tr: "bağlantı denetimi $1 boyunca geçmedi ($2); yakalama bırakıldı, $3 sonra yeniden denenecek",
		en: "the checks failed for $1 ($2); capture released, retry in $3"},
	{re: regexp.MustCompile(`(?s)^sing-box did not bring the capture up in (\S+); capture released, retry in (\S+)$`),
		tr: "yakalama $1 içinde açılamadı; yakalama bırakıldı, $2 sonra yeniden denenecek",
		en: "the capture did not come up in $1; capture released, retry in $2"},
	{re: regexp.MustCompile(`(?s)^(.*); capture released, retry in (\S+)$`), tr: "$1; yakalama bırakıldı, $2 sonra yeniden denenecek"},
	{re: regexp.MustCompile(`(?s)^(.*); next attempt in (\S+)$`), tr: "$1; sonraki deneme $2 sonra"},
	{re: regexp.MustCompile(`(?s)^(.*); retry in (\S+)$`), tr: "$1; $2 sonra yeniden denenecek"},

	// events
	{re: regexp.MustCompile(`(?s)^manual$`), tr: "elle"},
	{re: regexp.MustCompile(`(?s)^requested$`), tr: "istendi"},
	{re: regexp.MustCompile(`(?s)^an engine's port changed, restarting capture$`), tr: "bir motorun portu değişti, yakalama yeniden başlatılıyor"},
	{re: regexp.MustCompile(`(?s)^gateway changed \((.*)\), restarting capture$`), tr: "ağ geçidi değişti ($1), yakalama yeniden başlatılıyor"},
	{re: regexp.MustCompile(`(?s)^network IPv6 changed \(true\), restarting capture$`), tr: "ağda IPv6 açıldı, yakalama yeniden başlatılıyor"},
	{re: regexp.MustCompile(`(?s)^network IPv6 changed \(false\), restarting capture$`), tr: "ağda IPv6 kapandı, yakalama yeniden başlatılıyor"},
	{re: regexp.MustCompile(`(?s)^TUN on, IPv4 only · network (.*)$`), tr: "TUN açık, yalnızca IPv4 · ağ $1"},
	{re: regexp.MustCompile(`(?s)^TUN on, (.*) · network (.*)$`), tr: "TUN açık, $1 · ağ $2"},
	{re: regexp.MustCompile(`(?s)^(.*) · network (.*)$`), tr: "$1 · ağ $2"},
	{re: regexp.MustCompile(`(?s)^TUN off$`), tr: "TUN kapalı"},
	{re: regexp.MustCompile(`(?s)^system resolver -> (\S+), answered by DoH$`), tr: "sistem DNS'i → $1, yanıtlar DoH ile"},
	{re: regexp.MustCompile(`(?s)^engine (\S+)$`), tr: "motor: $1"},
	{re: regexp.MustCompile(`(?s)^real path works again$`), tr: "doğrudan yol yeniden çalışıyor"},
	{re: regexp.MustCompile(`(?s)^(\S+) no longer opens it, now (\S+)$`), tr: "$1 artık açmıyor, şimdi $2"},
	{re: regexp.MustCompile(`(?s)^(\S+) opens it only with TLS 1.3, now (\S+)$`), tr: "$1 yalnızca TLS 1.3 ile açıyor, şimdi $2"},
	{re: regexp.MustCompile(`(?s)^(\d+) auto entries removed \(all networks: true\)$`), tr: "$1 otomatik kayıt silindi (bütün ağlarda)"},
	{re: regexp.MustCompile(`(?s)^(\d+) auto entries removed \(all networks: false\)$`), tr: "$1 otomatik kayıt silindi (bu ağda)"},
	{re: regexp.MustCompile(`(?s)^updated from (\S+)$`), tr: "$1 sürümünden güncellendi"},
	{re: regexp.MustCompile(`(?s)^rolled back to (\S+)$`), tr: "$1 sürümüne geri dönüldü"},
	{re: regexp.MustCompile(`(?s)^could not go back to (\S+): (.*)$`), tr: "$1 sürümüne geri dönülemedi: $2"},
	{re: regexp.MustCompile(`(?s)^the download does not match the release's signature(: .*)?$`), tr: "indirilen dosya sürümün imzasıyla uyuşmuyor"},
	{re: regexp.MustCompile(`(?s)^the new version failed its self test: (.*)$`), tr: "yeni sürüm bu bilgisayardaki denetimden geçemedi: $1"},
	{re: regexp.MustCompile(`(?s)^the new version's self test did not finish in 2 minutes$`), tr: "yeni sürümün denetimi 2 dakikada bitmedi"},
	{re: regexp.MustCompile(`(?s)^the new version's self test could not run: (.*)$`), tr: "yeni sürüm denetlenemedi: $1"},
	{re: regexp.MustCompile(`(?s)^the downloaded version is gone(: .*)?$`), tr: "indirilen sürüm yerinde değil"},
	{re: regexp.MustCompile(`(?s)^the update was only partly put in place(: .*)?$`), tr: "güncelleme yalnızca kısmen yerine kondu"},
	{re: regexp.MustCompile(`(?s)^the last update is still being confirmed$`), tr: "son güncelleme hâlâ doğrulanıyor"},
	{re: regexp.MustCompile(`(?s)^(\S+): the download stood still for (\S+)$`), tr: "$1: indirme $2 boyunca ilerlemedi"},
	{re: regexp.MustCompile(`(?s)^the new version stopped again and again$`), tr: "yeni sürüm üst üste durdu"},
	{re: regexp.MustCompile(`(?s)^the new version was taken back$`), tr: "yeni sürüm geri alındı"},
	{re: regexp.MustCompile(`(?s)^installing, restarting$`), tr: "kuruluyor, yeniden başlatılıyor"},
	{re: regexp.MustCompile(`(?s)^install failed: (.*)$`), tr: "kurulamadı: $1"},
	{re: regexp.MustCompile(`(?s)^install interrupted, restarting to settle it: (.*)$`), tr: "kurulum yarıda kaldı, tamamlamak için yeniden başlatılıyor: $1"},
	{re: regexp.MustCompile(`(?s)^install interrupted and the program is not at its place yet; trying again shortly: (.*)$`), tr: "kurulum yarıda kaldı ve program henüz yerinde değil; birazdan yeniden denenecek: $1"},
}

// An attempt's summary ("via tlsrec, direct reset 7608ms, tlsrec closed
// 7287ms", "1.2.3.4:443, direct timeout 12000ms, tlsrec error 5005ms"):
// engine names and times stay, the few words around them are put across.
var (
	attempts   = regexp.MustCompile(`(^|, )(direct|[a-z0-9]+) (ok|reset|timeout|closed|refused|injected|alert|cert-mismatch|error)( \d+ms)?`)
	viaEngine  = regexp.MustCompile(`^via (\S+), `)
	outcomesTR = map[string]string{
		"ok": "açtı", "reset": "kesildi", "timeout": "yanıt yok", "closed": "kapandı", "refused": "reddedildi",
		"injected": "sahte yanıt", "alert": "TLS uyarısı", "cert-mismatch": "sertifika uyuşmuyor", "error": "hata",
	}
)

func attemptsTR(s string) (string, bool) {
	if !attempts.MatchString(s) {
		return s, false
	}
	s = attempts.ReplaceAllStringFunc(s, func(m string) string {
		g := attempts.FindStringSubmatch(m)
		who := g[2]
		if who == "direct" {
			who = "doğrudan"
		}
		return g[1] + who + " " + outcomesTR[g[3]] + g[4]
	})
	s = viaEngine.ReplaceAllString(s, "$1 ile açıldı; ")
	s = strings.Replace(s, ", engines skipped (no path opened it lately)", ", motorlar atlandı (son zamanlarda hiçbir yol açamadı)", 1)
	return s, true
}

// worded is detail as the apps show it: in Turkish when turkish is set, and
// in either language without what only the log needs.
func worded(detail string, turkish bool) string {
	if detail == "" {
		return ""
	}
	for _, w := range wordings {
		m := w.re.FindStringSubmatchIndex(detail)
		if m == nil {
			continue
		}
		tmpl := w.en
		if turkish {
			tmpl = w.tr
		}
		if tmpl == "" {
			return detail
		}
		if !turkish {
			return string(w.re.ExpandString(nil, tmpl, detail, m))
		}
		// The parts taken from the text are texts themselves ("no default
		// route; capture released" inside a wait): put those across first.
		for i := 1; i*2 < len(m); i++ {
			if m[i*2] < 0 {
				continue
			}
			part := detail[m[i*2]:m[i*2+1]]
			tmpl = strings.ReplaceAll(tmpl, "$"+string(rune('0'+i)), strings.ReplaceAll(worded(part, true), "$", "$$"))
		}
		return strings.ReplaceAll(tmpl, "$$", "$")
	}
	if turkish {
		if s, ok := attemptsTR(detail); ok {
			return s
		}
	}
	return detail
}
