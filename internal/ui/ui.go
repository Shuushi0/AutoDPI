// Package ui serves a small local settings and status page. It talks to the
// daemon only through the control socket and writes config.json through an
// injectable saver (an administrator prompt on a real install).
package ui

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/donate"
	"github.com/Shuushi0/AutoDPI/internal/i18n"
	"github.com/Shuushi0/AutoDPI/internal/ipc"
	"github.com/Shuushi0/AutoDPI/internal/sysx"
)

//go:embed web
var webFS embed.FS

// CallFunc sends one control-socket request and decodes the response data.
type CallFunc func(req ipc.Request, out any, timeout time.Duration) error

// SaveFunc replaces the config file at path with data.
type SaveFunc func(path string, data []byte) error

type Server struct {
	Token      string
	ConfigPath string
	Call       CallFunc
	Save       SaveFunc
	// Tray holds the actions of the app hosting this server (POST
	// /api/tray/{action}): the Windows tray app's, or in a plain `autodpi ui`
	// only "start-service" when the service is installed.
	Tray map[string]func() error
	// TrayState is what the hosting app adds to the answer of GET /api/tray,
	// for the page to decide what to offer (the Windows window: whether the
	// service is installed, whether this copy can install it).
	TrayState func() map[string]any
	// Report writes the support report (package report) and returns its
	// path; nil where this server cannot (the tray app is not the program
	// that is asked: there the Windows menu has the report).
	Report func(ctx context.Context) (string, error)
	// Doctor runs the checks of `autodpi doctor`, and Lab measures which
	// technique opens a site on this network (`autodpi lab`); both were
	// command-line only, and nobody is asked to open a terminal any more.
	// The Windows tray app runs them through the permission prompt.
	Doctor func() []Check
	Lab    func(ctx context.Context, host string) (string, error)
	// Conflict names a running program that gets in AutoDPI's way (GoodbyeDPI,
	// zapret; "" for none) and StopConflicts stops it. Windows only: nil
	// elsewhere, and the page then has no such button.
	Conflict      func() string
	StopConflicts func() error
	// MenuBar reads how the macOS menu bar icon looks ("color": the colored
	// shield, "text": the state written beside it) and SetMenuBar changes
	// one. These are the menu bar app's own preferences, not config.json:
	// they apply at once and ask for no password. macOS only: nil
	// elsewhere, and the page has no such switches.
	MenuBar    func() map[string]bool
	SetMenuBar func(name string, on bool) error
	// Proxy finds a proxy setting left pointing at this computer (nil for
	// none) and ClearProxy turns it off. Windows' tray app, which runs as
	// the user whose setting it is; nil elsewhere (the macOS app has a card
	// of its own), and the page then has no such row.
	Proxy      func() *sysx.LocalProxy
	ClearProxy func() error

	saveMu sync.Mutex // serialises config saves

	lastUse atomic.Int64 // when the page last asked for anything (unix nanoseconds)
	busy    atomic.Int32 // requests being answered now
	held    atomic.Bool  // a tab has held /api/hold open: a closed tab can be told from a slow one

	// hosts are the accepted Host header values (set by Listen or by tests).
	hosts map[string]bool
	web   fs.FS
}

// NewToken returns 128 random bits as hex.
func NewToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// New builds a server; call AllowPort (or Listen) before serving.
func New(token, configPath string, call CallFunc, save SaveFunc) *Server {
	sub, _ := fs.Sub(webFS, "web")
	return &Server{Token: token, ConfigPath: configPath, Call: call, Save: save, web: sub, hosts: map[string]bool{}}
}

// AllowPort accepts Host headers 127.0.0.1:port and localhost:port.
func (s *Server) AllowPort(port string) {
	s.hosts["127.0.0.1:"+port] = true
	s.hosts["localhost:"+port] = true
}

// Listen binds a random loopback port and returns the listener and its URL.
func (s *Server) Listen() (net.Listener, string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", err
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	s.AllowPort(port)
	return ln, "http://127.0.0.1:" + port + "/?t=" + s.Token, nil
}

// IdleFor is how long the page has asked for nothing (an open page asks
// every few seconds while it is in view). A request still being answered
// (a save waiting for the administrator prompt, say) is use.
func (s *Server) IdleFor() time.Duration {
	if s.busy.Load() > 0 {
		return 0
	}
	return time.Since(time.Unix(0, s.lastUse.Load()))
}

// Touch counts as use: the computer slept, and no tab could ask meanwhile.
func (s *Server) Touch() { s.lastUse.Store(time.Now().UnixNano()) }

// hold is the request an open tab keeps open (app.js): it ends when the tab
// is closed, and the page stops soon after (cmd/autodpi/ui.go). A hidden tab
// keeps it, so it is still connected when it is looked at again.
func (s *Server) hold(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{}) // the server's limits are for ordinary requests
	_ = rc.SetWriteDeadline(time.Time{})
	s.held.Store(true)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = rc.Flush()
	<-r.Context().Done()
}

// Held tells whether a tab has ever held the page (see hold).
func (s *Server) Held() bool { return s.held.Load() }

// Serve runs the HTTP server on ln until it is closed.
func (s *Server) Serve(ln net.Listener) error {
	s.lastUse.Store(time.Now().UnixNano())
	h := s.Handler()
	used := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.busy.Add(1)
		defer func() {
			s.lastUse.Store(time.Now().UnixNano())
			s.busy.Add(-1)
		}()
		h.ServeHTTP(w, r)
	})
	srv := &http.Server{Handler: used, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Minute} // a save waits for the administrator prompt, which has no limit of its own: cut off earlier, a save that went through showed as "not saved"
	err := srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) || errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.page("index.html"))
	mux.HandleFunc("GET /mini", s.page("mini.html"))
	mux.HandleFunc("GET /common.js", s.asset("common.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /app.js", s.asset("app.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /mini.js", s.asset("mini.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /style.css", s.asset("style.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /mini.css", s.asset("mini.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /api/hold", s.hold)
	mux.HandleFunc("GET /api/tray", s.trayActions)
	mux.HandleFunc("POST /api/tray/{action}", s.trayAction)
	mux.HandleFunc("GET /api/status", s.passthrough(ipc.Request{Cmd: "status"}, 10*time.Second))
	mux.HandleFunc("GET /api/list", s.passthrough(ipc.Request{Cmd: "list", All: true}, 10*time.Second))
	mux.HandleFunc("POST /api/open/reset", s.passthrough(ipc.Request{Cmd: "open-reset"}, 10*time.Second))
	mux.HandleFunc("GET /api/log", s.passthrough(ipc.Request{Cmd: "log", N: 100}, 10*time.Second))
	mux.HandleFunc("POST /api/pause", s.passthrough(ipc.Request{Cmd: "pause"}, 10*time.Second))
	mux.HandleFunc("POST /api/resume", s.passthrough(ipc.Request{Cmd: "resume"}, 10*time.Second))
	mux.HandleFunc("POST /api/maint/{action}", s.maint)
	mux.HandleFunc("POST /api/update/{action}", s.update)
	mux.HandleFunc("POST /api/add", s.add)
	mux.HandleFunc("POST /api/test", s.test)
	mux.HandleFunc("POST /api/report", s.report)
	mux.HandleFunc("POST /api/doctor", s.doctor)
	mux.HandleFunc("POST /api/lab", s.lab)
	mux.HandleFunc("POST /api/conflict", s.conflict)
	mux.HandleFunc("POST /api/conflict/stop", s.stopConflict)
	mux.HandleFunc("POST /api/menubar", s.menuBar)
	mux.HandleFunc("POST /api/show-state", s.showState)
	mux.HandleFunc("POST /api/proxy", s.proxy)
	mux.HandleFunc("POST /api/proxy/clear", s.clearProxy)
	mux.HandleFunc("GET /api/unopened", s.passthrough(ipc.Request{Cmd: "unopened"}, 10*time.Second))
	mux.HandleFunc("POST /api/remove", s.remove)
	mux.HandleFunc("GET /api/config", s.getConfig)
	mux.HandleFunc("POST /api/config", s.putConfig)
	return s.guard(mux)
}

// guard enforces the Host allow-list, the token, a same-origin check on
// browser-initiated writes, and restrictive response headers.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")

		if !s.hosts[r.Host] {
			http.Error(w, i18n.T("yasak: tanınmayan Host", "forbidden host"), http.StatusForbidden)
			return
		}
		tok := r.URL.Query().Get("t")
		if tok == "" {
			tok = r.Header.Get("X-Token")
		}
		if subtle.ConstantTimeCompare([]byte(tok), []byte(s.Token)) != 1 {
			http.Error(w, i18n.T("yasak: anahtar (t) eksik ya da yanlış", "forbidden"), http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet {
			if o := r.Header.Get("Origin"); o != "" && !s.hosts[strings.TrimPrefix(o, "http://")] {
				http.Error(w, i18n.T("yasak: başka bir sayfanın isteği (Origin)", "forbidden origin"), http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	// The language the pages are served in now: a page loaded in another
	// one reloads (common.js api). The tray window stayed half English,
	// half Turkish after the language was set back to the system's.
	w.Header().Set("X-AutoDPI-Lang", i18n.Lang())
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func (s *Server) page(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, err := fs.ReadFile(s.web, name)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// The QR codes are drawn ahead by scripts/gen-donate-qr.sh.
		btcQR, _ := fs.ReadFile(s.web, "qr-btc.svg")
		usdtQR, _ := fs.ReadFile(s.web, "qr-usdt.svg")
		page := strings.NewReplacer("{{TOKEN}}", s.Token, "{{LANG}}", i18n.Lang(),
			"{{SPONSORS}}", donate.SponsorsURL, "{{BTC}}", donate.BTC, "{{USDT}}", donate.USDT,
			"{{BTC_QR}}", string(btcQR), "{{USDT_QR}}", string(usdtQR)).Replace(string(b))
		_, _ = w.Write([]byte(localize(page, i18n.Turkish())))
	}
}

// pairRE matches the pages' text pairs, [[Türkçe|English]].
var pairRE = regexp.MustCompile(`\[\[([^|\]]*)\|([^\]]*)\]\]`)

// localize keeps one side of every [[Türkçe|English]] pair of a page; the
// scripts pick their texts themselves from the page's lang attribute.
func localize(page string, turkish bool) string {
	side := "$2"
	if turkish {
		side = "$1"
	}
	return pairRE.ReplaceAllString(page, side)
}

// trayActions lists the tray actions this server offers, so the compact view
// shows only the buttons that work here.
func (s *Server) trayActions(w http.ResponseWriter, r *http.Request) {
	names := make([]string, 0, len(s.Tray))
	for name := range s.Tray {
		names = append(names, name)
	}
	slices.Sort(names)
	out := map[string]any{"actions": names}
	if s.TrayState != nil {
		for k, v := range s.TrayState() {
			if k != "actions" {
				out[k] = v
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) trayAction(w http.ResponseWriter, r *http.Request) {
	fn := s.Tray[r.PathValue("action")]
	if fn == nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf(i18n.T("bilinmeyen tepsi eylemi %q", "unknown tray action %q"), r.PathValue("action")))
		return
	}
	if err := fn(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) asset(name, ctype string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, err := fs.ReadFile(s.web, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", ctype)
		_, _ = w.Write(b)
	}
}
