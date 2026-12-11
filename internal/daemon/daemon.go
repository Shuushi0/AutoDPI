// Package daemon wires everything together: it keeps ciadpi and the observer
// up, drives sing-box (the TUN capture) when conditions allow, turns what the
// observer sees into validated per-network list entries, and answers the CLI.
package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/audit"
	"github.com/Shuushi0/AutoDPI/internal/config"
	"github.com/Shuushi0/AutoDPI/internal/domain"
	"github.com/Shuushi0/AutoDPI/internal/embedded"
	"github.com/Shuushi0/AutoDPI/internal/hoststate"
	"github.com/Shuushi0/AutoDPI/internal/i18n"
	"github.com/Shuushi0/AutoDPI/internal/ipc"
	"github.com/Shuushi0/AutoDPI/internal/netid"
	"github.com/Shuushi0/AutoDPI/internal/netx"
	"github.com/Shuushi0/AutoDPI/internal/observer"
	"github.com/Shuushi0/AutoDPI/internal/paths"
	"github.com/Shuushi0/AutoDPI/internal/probe"
	"github.com/Shuushi0/AutoDPI/internal/singbox"
	"github.com/Shuushi0/AutoDPI/internal/store"
	"github.com/Shuushi0/AutoDPI/internal/supervise"
	"github.com/Shuushi0/AutoDPI/internal/sysdns"
	"github.com/Shuushi0/AutoDPI/internal/sysx"
	"github.com/Shuushi0/AutoDPI/internal/verdict"
	"github.com/Shuushi0/AutoDPI/internal/version"
)

// Version is the release this daemon belongs to.
const Version = version.Version

// Daemon states reported by status.
const (
	StateStarting = "starting"
	StateActive   = "active"  // TUN capture running
	StateStandby  = "standby" // waiting: another tunnel owns the traffic
	StatePaused   = "paused"
	StateOffline  = "offline"
	StateError    = "error"
)

type Options struct {
	NoTun      bool          // run everything except the system capture
	MaxRuntime time.Duration // stop by itself after this long (safe trials)
	// TestPort replaces the TUN with a mixed proxy inbound on this loopback
	// port, running the very same rules. It needs no root and touches no
	// routes: the way to exercise the whole pipeline on a real network.
	TestPort int
	// LogFiles are the files `maint clear-logs` empties (the daemon log, its
	// previous generation, the launchd crash log).
	LogFiles []string
	// Supervised: a service manager starts the daemon again after a non-zero
	// exit (launchd's KeepAlive, the SCM's recovery actions). Only then can
	// `maint restart` work.
	Supervised bool
	// ConfigErr is why the settings file was not used, when it was not: the
	// daemon then runs on the defaults, and status says so.
	ConfigErr string
	// OnState hears every change of state ("active", "error", …). It must
	// not block: the service uses it to bring back a hidden icon while
	// AutoDPI is in trouble.
	OnState func(state string)
}

type candidate struct {
	host   string
	ip     netip.Addr
	engine string
}

type Daemon struct {
	cfg  config.Config
	p    paths.Set
	self string // path of the autodpi binary, for the guard
	log  *slog.Logger
	opt  Options

	st  *store.Store
	mon *netid.Monitor
	doh *netx.DoH
	// healthDoH is the health check's own client: on a slow line a site's
	// lookup that gave up reset the shared connections (DoH.Reset) under
	// the check still waiting on one, and the check failed for it.
	healthDoH *netx.DoH
	dial      *netx.Dialer
	obs       *observer.Observer
	val       *verdict.Validator
	bins      embedded.Bins
	dns       *sysdns.Manager // nil unless the TUN captures the system
	dnsOld    *sysdns.Manager // dns_takeover off: only gives back what an earlier run took

	engGen  atomic.Uint64 // counts changes of an engine's port (checkPorts)
	engMu   sync.RWMutex
	engines []singbox.Engine // replaced as a whole, never changed in place (eng, checkPorts)
	wg      *singbox.WireGuardProfile
	obsPort int

	started   time.Time
	stop      context.CancelFunc // ends Run; set by Run before the control socket opens
	runCtx    context.Context    // Run's context, for work a control request starts
	restart   atomic.Bool        // Run returns ErrRestart instead of nil (maint restart)
	quit      atomic.Bool        // maint shutdown: stay down
	kick      chan struct{}
	pauseKick chan struct{} // pause or resume: ciadpiLoop looks again at once
	cands     chan candidate
	retestGap time.Duration // pause between re-test probes

	// engage-loop only (no lock needed)
	lastHealth   time.Time
	lastProbe    time.Time // last active (probing) health check that passed
	seenFlows    int64     // successful observer flows counted at the last check
	seenArrived  int64     // flows that had arrived by then (see arrived)
	badChecks    int       // failed health checks in a row
	slow         int       // how slow the line has been (checkWait): up a step per failed check
	slowPasses   int       // passed checks since slow last changed: ten in a row take a step back
	badSince     time.Time // when the current run of failed checks began
	dnsRetry     time.Time
	sbStarted    time.Time     // when the current capture was started
	verified     bool          // a probe through the capture passed since then
	activeAt     time.Time     // when it was first verified
	failOpens    int           // capture releases in a row, for the re-engage backoff
	retryAt      time.Time     // no new capture before this
	retryWait    time.Duration // ... which was scheduled this long ahead (waitLeft)
	sbEngGen     uint64        // the engine ports (engGen) the running capture was built with
	sbV6         bool          // the running capture includes IPv6
	sbGateway    string        // the gateway the running capture sends local names to
	v6Diff       int           // passes in a row that read the opposite IPv6 state
	retryErr     string        // why the last start failed, shown while waiting to retry
	toolSeen     bool          // a conflicting DPI tool ran on an earlier pass
	toolName     string        // its name, for status (under mu)
	wasOffline   bool          // the last pass saw no default route
	offlineSince time.Time     // since when a running capture has had none
	lastPass     time.Time     // when the last pass began (wall and monotonic: their difference is sleep)
	wentOffline  time.Time     // when the default route was last seen to go
	standbyAt    time.Time     // no new plumbing check before this while one keeps failing
	standbyFails int           // failed plumbing checks in a row while waiting to engage
	standbyWhy   string        // what the last of them said

	netChanged atomic.Bool // the network changed: forget the re-engage backoff (set by the monitor, read by the engage loop)

	listMu sync.Mutex // serialises rule-set rewrites (three callers)

	sys system
	upd *updater // nil until Run
	v6  v6State  // whether IPv6 really works on the current network (ipv6.go)

	mu          sync.Mutex
	state       string
	detail      string
	shown       string      // a state shown for a while as a test ("show-state"); "" for none
	shownUntil  time.Time   // when that test ends
	shownEnd    *time.Timer // ends it
	shownGen    uint64      // counts the tests: a timer ends only its own
	sbPID       int
	sbStop      func()
	dnsIf       string // interface whose service's resolver we hold
	flowSeen    map[string]time.Time
	journal     []JournalEntry
	judged      map[string]*judgment        // network|site -> last look and Suspect strikes
	caches      map[string]*hoststate.Cache // network -> open names (see open.go)
	badAt       time.Time                   // when a health check last failed; zero once one passes
	badLine     bool                        // that check failed outside the capture too (see lineDown)
	ciadpiOut   bool                        // ciadpi is not running: its sites are not listed for it (see engineWatch)
	unopened    map[string]*Unopened        // sites no path could open lately, for the page (see rememberUnopened)
	findings    []audit.Finding             // the system audit's latest result
	everActive  bool                        // the capture was verified at least once since start
	backingOff  bool                        // the last pass only waited out a failed capture
	backoffHard bool                        // ... and what failed was sing-box itself (retryErr), not the network's checks
	sbExits     int                         // times the current capture's sing-box has exited by itself
	sbLastLine  string                      // what it printed last, or why it could not be started
	sbFatal     string                      // the line in which it said why it stops (FATAL, panic), when there was one
	spoofErr    string                      // why tls_spoof could not send its decoy, the last time it said so
	spoofErrAt  time.Time                   // ... and when
	sbAlive     bool                        // the supervisor's current sing-box process has not exited
	sbUpSince   time.Time                   // ... and when it was started
	endCheck    context.CancelFunc          // ends the health check under way, nil without one
	selfBroken  bool                        // the last plumbing check failed at the daemon's own observer
	auditSig    string                      // what the log last said about it

	auditKick chan struct{}

	openCur atomic.Pointer[netCache] // the current network's open names, for the observer's hot path
}

// system is the daemon's view of the machine and the network. New fills in
// the real thing; tests replace parts of it.
type system struct {
	network        func() netid.Info
	route          func() (iface, gateway string, err error)
	hasIPv6        func(iface string) bool
	foreignTunnel  func() (iface string, found bool)
	conflict       func() (name string, found bool) // another DPI tool rewriting the same packets
	tunUp          func() bool                      // our utun exists
	flows          func() int64                     // flows the capture carried successfully so far
	arrived        func() int64                     // flows that asked for a server so far, carried or not; nil: not known
	healthy        func(ctx context.Context) error  // what the capture depends on
	captureHealthy func(ctx context.Context) error  // probes through the capture
	keep           func(ctx context.Context, s supervise.Spec, onUp func(pid int))
	check          func(ctx context.Context, key, host string, ips []netip.Addr, all bool) verdict.Verdict
	audit          func(ctx context.Context, watched []string, compare bool) []audit.Finding // nil: no audit
}

func New(cfg config.Config, p paths.Set, self string, log *slog.Logger) *Daemon {
	routeCache, foreignCache := newRouteCache(), newForeignCache()
	d := &Daemon{cfg: cfg, p: p, self: self, log: log, state: StateStarting, retestGap: 2 * time.Second, auditKick: make(chan struct{}, 1), pauseKick: make(chan struct{}, 1)}
	d.sys = system{
		audit: func(ctx context.Context, watched []string, compare bool) []audit.Finding {
			facts := audit.Collect(ctx)
			fs := audit.Evaluate(facts, watched)
			if compare {
				fs = append(fs, audit.Probe(ctx, audit.ProbeNames(facts, watched), audit.SystemLookup, d.doh.LookupIPv4)...)
			}
			return fs
		},
		network: func() netid.Info {
			if d.mon == nil { // before Run creates it
				return netid.Info{}
			}
			return d.mon.Current()
		},
		route:         routeCache.get,
		hasIPv6:       d.ipv6Works,
		foreignTunnel: foreignCache.get,
		conflict:      sysx.ConflictingTool,
		tunUp:         func() bool { return netx.InterfaceWithIP(singbox.TunIP) != "" },
		flows: func() int64 {
			if d.obs == nil {
				return 0
			}
			s := d.obs.Stats()
			return s.Direct + s.Fallback
		},
		arrived: func() int64 {
			if d.obs == nil {
				return 0
			}
			s := d.obs.Stats()
			return s.Conns - s.Passthrough
		},
		healthy:        d.healthy,
		captureHealthy: d.captureHealthy,
		keep: func(ctx context.Context, s supervise.Spec, onUp func(int)) {
			supervise.Keep(ctx, s, func(p *supervise.Proc) { onUp(p.PID()) })
		},
		check: d.check,
	}
	return d
}

func freePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

func (d *Daemon) planEngines() error {
	kinds := map[string]singbox.Kind{
		"ciadpi": singbox.Socks, "tlsrec": singbox.TLSRecord, "tlsfrag": singbox.TLSSegment, "tlsspoof": singbox.TLSSpoof, "warp": singbox.WireGuard,
	}
	for _, name := range d.cfg.Engines {
		if name == "tlsspoof" && !sysx.IsRoot() {
			d.log.Info("engine tlsspoof skipped: injecting the decoy needs root")
			continue
		}
		if name == "warp" {
			// A profile that cannot be used takes this one engine out, not
			// the service: the others open what they open, and a daemon that
			// refused to start here would be started again every ten seconds
			// with nothing on screen but "not running".
			wg, err := readWarp(d.cfg.WarpProfile)
			if err != nil {
				d.log.Error("engine warp skipped: its profile cannot be used", "file", d.cfg.WarpProfile, "err", err)
				continue
			}
			d.wg = wg
		}
		port, err := freePort()
		if err != nil {
			return err
		}
		d.engines = append(d.engines, singbox.Engine{Name: name, Kind: kinds[name], Port: port})
	}
	if len(d.engines) == 0 {
		return errors.New("no usable engine in the configured ladder")
	}
	return nil
}

func readWarp(file string) (*singbox.WireGuardProfile, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return singbox.ParseWgcf(f)
}

// eng is the engine ladder as it is now.
func (d *Daemon) eng() []singbox.Engine {
	d.engMu.RLock()
	defer d.engMu.RUnlock()
	return d.engines
}

// portFree reports whether a loopback listener can be opened on port.
func portFree(port int) bool {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	ln.Close()
	return true
}

// checkPorts gives every engine for which mine holds a new port when its own
// has been taken. The ports are picked once at start and are free whenever
// their owner is not running (sing-box while there is no capture, ciadpi
// while paused); a program that took one meanwhile would otherwise keep the
// engine from starting, with "address already in use", for as long as the
// daemon lives. Called only while the owner is down.
func (d *Daemon) checkPorts(mine func(singbox.Engine) bool) {
	d.engMu.Lock()
	defer d.engMu.Unlock()
	var next []singbox.Engine
	for i, e := range d.engines {
		if !mine(e) || portFree(e.Port) {
			continue
		}
		port, err := freePort()
		if err != nil {
			continue
		}
		if next == nil {
			next = append([]singbox.Engine(nil), d.engines...)
		}
		d.log.Warn("engine port was taken by another program, using a new one", "engine", e.Name, "was", e.Port, "now", port)
		next[i].Port = port
	}
	if next != nil {
		d.engines = next
		d.engGen.Add(1)
	}
}

func (d *Daemon) engineNames() []string {
	engines := d.eng()
	names := make([]string, len(engines))
	for i, e := range engines {
		names[i] = e.Name
	}
	return names
}

func (d *Daemon) observerEngines() []observer.Engine {
	engines := d.eng()
	out := make([]observer.Engine, len(engines))
	for i, e := range engines {
		out[i] = observer.Engine{Name: e.Name, Addr: e.Addr()}
	}
	return out
}

// resolve looks host up. A DNS server that filters (AdGuard, a family filter)
// answers 0.0.0.0 for what it blocks: that is no address to try, and trying it
// would reach this computer.
func (d *Daemon) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	ips, err := d.doh.LookupIPv4(ctx, host)
	if err != nil {
		return nil, err
	}
	ips = slices.DeleteFunc(ips, netx.Unroutable)
	if len(ips) == 0 {
		return nil, fmt.Errorf("the DNS server gives no usable address for %s", host)
	}
	return ips, nil
}

// Run blocks until ctx ends (or MaxRuntime elapses), then restores the network.
func (d *Daemon) Run(ctx context.Context, opt Options) error {
	d.opt, d.started = opt, time.Now()
	d.kick, d.cands = make(chan struct{}, 1), make(chan candidate, 64)

	if c, err := net.DialTimeout("unix", d.p.Sock, time.Second); err == nil {
		c.Close()
		return fmt.Errorf(i18n.T("başka bir autodpi daemon'u zaten çalışıyor (%s)", "another autodpi daemon is already running (%s)"), d.p.Sock)
	}
	for _, dir := range []string{d.p.Support, d.p.Run} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	// An update in flight is settled first: a version that keeps failing gives
	// way to the previous one before it can fail again.
	d.upd = newUpdater(d)
	if d.upd.resume() && opt.Supervised {
		return ErrRestart
	}
	if d.p.System && sysx.IsRoot() {
		// Windows: the service runs as SYSTEM and executes what is in here.
		if err := sysx.SecureDir(d.p.Support); err != nil {
			return fmt.Errorf("lock down install directory %s: %w", d.p.Support, err)
		}
		// Windows: signed-in users read config.json (the tray app's settings
		// page and language), only administrators change it. A save sets this
		// too; a file an administrator wrote another way, or one from before,
		// has the directory's administrators-only access.
		if err := sysx.ShareConfig(d.p.Config); err != nil && !errors.Is(err, os.ErrNotExist) {
			d.log.Warn("config.json stays unreadable for signed-in users", "err", err)
		}
		// Windows: the programs every signed-in user runs. An update made by
		// a version before this one left them with the directory's
		// administrators-only access; the version it installed puts that
		// right when it starts.
		for _, f := range []string{d.p.Installed, filepath.Join(d.p.Support, "autodpi-tray.exe")} {
			if runtime.GOOS != "windows" {
				break
			}
			if err := sysx.SecureExe(f); err != nil && !errors.Is(err, os.ErrNotExist) {
				d.log.Warn("the program stays closed to signed-in users", "file", f, "err", err)
			}
		}
	}
	if !opt.NoTun && opt.TestPort == 0 {
		// A previous run that could not give the resolver back left the
		// original here: one that died, or one stopped at shutdown, when
		// macOS no longer lets the network settings be changed. Whatever the
		// setting says now: with dns_takeover since turned off nothing else
		// would ever restore it.
		dns := &sysdns.Manager{File: d.p.DNSSaved, Log: d.log}
		if err := dns.Release(); err != nil {
			d.log.Warn("restore system resolver", "err", err)
		}
		if d.cfg.DNSTakeover {
			d.dns = dns
		} else {
			d.dnsOld = dns // only ever to give back what an earlier run took
		}
	}
	var err error
	if embedded.Embedded() {
		// Before extracting: Windows keeps a running executable locked.
		killStale(embedded.Paths(d.p.Bin), d.log)
	}
	d.bins, err = embedded.Prepare(d.p.Bin)
	if errors.Is(err, embedded.ErrCiadpi) {
		// One engine of three. Its sites go the unlisted way (ciadpiLoop, which
		// also tries again to put it in place); ending here left people whose
		// antivirus takes it with no service at all after the next start.
		d.log.Error("going on without ciadpi", "err", err)
	} else if err != nil {
		return err
	}
	if d.st, err = store.Open(d.p.State); err != nil {
		return err
	}
	if n, err := d.st.PruneEmpty(); err != nil {
		d.log.Warn("prune empty networks", "err", err)
	} else if n > 0 {
		d.log.Info("dropped empty provisional networks", "count", n)
	}
	if m := d.st.Migration(); m.From > 0 {
		d.log.Info("state file migrated", "from_version", m.From, "backup", m.Backup, "seeds_kept_as_auto", m.SeedsKept)
		if m.DroppedClean > 0 {
			d.log.Info("clean list is memory-only now", "names", m.DroppedClean, "note", "each name opens again after three direct connections")
		}
	}
	if err := d.planEngines(); err != nil {
		return err
	}

	d.dial = &netx.Dialer{Timeout: 12 * time.Second}
	d.doh = netx.NewDoHServers(d.dial, d.cfg.DoHServers)
	d.healthDoH = netx.NewDoHServers(d.dial, d.cfg.DoHServers)
	d.mon = &netid.Monitor{DoH: d.doh, Log: d.log, OnChange: d.onNetChange}
	d.val = &verdict.Validator{
		Direct:  &probe.Prober{Dial: d.dial.DialContext, Timeout: 5 * time.Second},
		Engines: d.observerEngines,
		Resolve: d.resolve,
	}
	d.applyList() // rule-set files must exist before sing-box ever starts

	ln, err := (&net.ListenConfig{KeepAlive: 30 * time.Second}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	d.obsPort = ln.Addr().(*net.TCPAddr).Port
	d.obs = observer.New(observer.Options{
		Engines:   d.observerEngines,
		Dial:      d.dial.DialContext,
		Resolve:   d.resolve,
		Events:    d.onEvent,
		Unopened:  d.onUnopened,
		Mode:      d.mode,
		Hedge:     time.Duration(d.cfg.HedgeMS) * time.Millisecond,
		FirstByte: time.Duration(d.cfg.FirstByteMS) * time.Millisecond,
		Log:       d.log,

		EscalateOnSilence: d.cfg.EscalateOnSilence,
	})

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	d.stop, d.runCtx = cancel, ctx
	if opt.MaxRuntime > 0 {
		var c context.CancelFunc
		ctx, c = context.WithTimeout(ctx, opt.MaxRuntime)
		defer c()
	}

	// Route-table notifications replace most polling (see sysmemo.go): the
	// monitor and the capture loop run on the event and keep their timers as a
	// safety net only.
	if routes := netx.WatchRoutes(ctx); routes != nil {
		d.mon.Idle = monitorIdle
		go d.routeEvents(ctx, routes)
	}

	var wg sync.WaitGroup
	spawn := func(f func()) {
		wg.Add(1)
		go func() { defer wg.Done(); f() }()
	}
	for _, e := range d.engines {
		if e.Name == "ciadpi" {
			spawn(func() { d.ciadpiLoop(ctx) })
		}
	}
	spawn(func() { _ = d.obs.Serve(ln) })
	spawn(func() { d.mon.Run(ctx) })
	spawn(func() { d.candidateLoop(ctx) })
	spawn(func() { d.storeLoop(ctx) })
	spawn(func() { d.retestLoop(ctx) })
	spawn(func() { d.upd.confirmLoop(ctx) })
	spawn(func() { d.upd.loop(ctx) })
	if d.opt.TestPort == 0 {
		spawn(func() { d.auditLoop(ctx) })
	}
	var ctlErr error // read after wg.Wait
	spawn(func() {
		if err := ipc.Serve(ctx, d.p.Sock, d.reply); err != nil {
			d.log.Error("control socket", "err", err)
			ctlErr = fmt.Errorf("control socket: %w", err)
			cancel()
		}
	})
	if opt.NoTun && opt.TestPort == 0 {
		d.setState(StateStandby, "capture disabled (--no-tun)")
	} else {
		spawn(func() { d.engageLoop(ctx) })
	}
	d.log.Info("daemon up", "version", Version, "build", version.Build(), "engines", d.engineNames(), "observer", d.obsPort)

	<-ctx.Done()
	d.log.Info("shutting down")
	// A shutdown that does not finish (a lock held for good, a helper that
	// cannot be reaped) would leave a process the service manager counts as
	// running: no restart, no update, no rollback, and the capture maybe
	// still up. Past the limit the process ends itself; its helpers go with
	// it (guard, job object), and the next start gives the resolver back.
	watchdog := time.AfterFunc(shutdownMax, func() {
		d.log.Error("shutdown did not finish, exiting", "after", shutdownMax)
		// Only a shutdown the user asked for stays down. Anything else that
		// ended Run (a restart, an update, the control socket failing) is
		// started again by the service manager, which needs a failure code.
		if d.quit.Load() && !d.restart.Load() {
			exit(0)
		}
		exit(1)
	})
	defer watchdog.Stop()
	d.stopSingBox() // first: give the network back before anything else goes away
	d.obs.Close()
	wg.Wait()
	d.releaseDNS() // again: the engage loop may have retaken it while stopping
	if ctlErr == nil {
		// An orderly stop, a restart from the settings page included, is not
		// the new version failing. (After an install or a rollback there is
		// nothing to forgive.)
		d.upd.forgiveStart()
	}
	if ctlErr == nil && d.restart.Load() {
		return ErrRestart
	}
	return ctlErr
}

// shutdownMax is how long an orderly shutdown may take; exit ends the process
// after that. Variables so that tests can watch instead of dying.
var (
	shutdownMax = 18 * time.Second // below launchd's ExitTimeOut (20 s, internal/launchd) and the Windows stop wait
	exit        = os.Exit
)

// ErrRestart is what Run returns after `maint restart`: the process must exit
// non-zero so launchd (KeepAlive SuccessfulExit=false) or the SCM (recovery
// actions) starts it again, while `maint shutdown` returns nil and stays down.
var ErrRestart = errors.New("restart requested")

// ciadpiLoop keeps ciadpi running while the service is not paused: a pause
// gives all traffic back, so the proxy goes too.
//
// It sleeps until something happens: pause and resume wake it (pauseKick),
// with a slow tick as a safety net, instead of a fast tick looking at the
// pause all the time.
func (d *Daemon) ciadpiLoop(ctx context.Context) {
	isCiadpi := func(e singbox.Engine) bool { return e.Name == "ciadpi" }
	for {
		for d.st.Paused() {
			select {
			case <-d.pauseKick:
			case <-time.After(5 * time.Second):
			case <-ctx.Done():
				return
			}
		}
		// Started here, one process at a time, instead of by supervise.Keep:
		// before every start its port is looked at again. Kept running under
		// one fixed port, a ciadpi that had crashed and lost its port to
		// another program failed with "address already in use" for good.
		backoff := time.Second
		var watch engineWatch
		for !d.st.Paused() && ctx.Err() == nil {
			d.restoreHelpers(d.bins.Ciadpi)
			d.checkPorts(isCiadpi) // it is not running: its port may have gone to someone else
			port := 0
			for _, e := range d.eng() {
				if isCiadpi(e) {
					port = e.Port
				}
			}
			spec := d.ciadpiSpec(port)
			started := time.Now()
			p, err := supervise.Start(spec)
			if err != nil {
				spec.Log.Error(supervise.MsgStartFailed, "proc", spec.Name, "err", err)
			} else {
				running := true
				back := time.NewTimer(engineBackAfter) // up this long: its sites come back
				for running && !d.st.Paused() && ctx.Err() == nil {
					select {
					case <-p.Done():
						running = false
						spec.Log.Warn(supervise.MsgExited, "proc", spec.Name, "err", p.Err(), "after", time.Since(started).Round(time.Millisecond))
					case <-back.C:
						if watch.running(time.Now(), started) {
							d.setCiadpiOut(false)
						}
					case <-d.pauseKick:
					case <-ctx.Done():
					}
				}
				back.Stop()
				if running {
					p.Stop(5 * time.Second)
					break // paused or stopping
				}
				// What failed while it was going down says nothing about the
				// servers (see engineGone).
				d.engineGone()
			}
			if time.Since(started) > 30*time.Second {
				backoff = time.Second
			}
			if watch.notRunning(time.Now()) {
				d.setCiadpiOut(true)
			}
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
			}
			if ctx.Err() == nil && watch.notRunning(time.Now()) {
				d.setCiadpiOut(true)
			}
			if backoff < 30*time.Second {
				backoff *= 2
			}
		}
		if ctx.Err() != nil {
			return
		}
	}
}

// engineWatch decides when ciadpi's sites are taken off it. The list sends a
// site straight to the engine that opened it, and for ciadpi that is a local
// port: with the program gone (an antivirus took the file, it crashes at
// every start) every site listed for it was refused outright, for as long as
// that lasted, while status said "active". Off the list, the same sites go
// the way unlisted ones do: the observer tries the real path and then the
// engines that are there.
//
// Not at once: a crash is over in a second (the restart), and rewriting the
// list for it would only move the sites back and forth. And not back at
// once either: one that falls over at every start runs for a moment each
// time.
type engineWatch struct {
	downSince time.Time // when it was first found not running; zero while it runs well
}

const (
	engineOutAfter  = 10 * time.Second // not running, or never for long, this long: its sites leave it
	engineBackAfter = 30 * time.Second // running this long without a break: they return
)

// notRunning is called whenever the engine is found not running; it reports
// whether its sites must be taken off it by now.
func (w *engineWatch) notRunning(now time.Time) bool {
	if w.downSince.IsZero() {
		w.downSince = now
	}
	return now.Sub(w.downSince) >= engineOutAfter
}

// running is called while the engine runs; it reports whether it has done so
// long enough for its sites to return.
func (w *engineWatch) running(now, started time.Time) bool {
	if now.Sub(started) < engineBackAfter {
		return false
	}
	w.downSince = time.Time{}
	return true
}

// setCiadpiOut takes ciadpi's sites off it, or gives them back, and rewrites
// the list when that changed.
func (d *Daemon) setCiadpiOut(out bool) {
	d.mu.Lock()
	changed := d.ciadpiOut != out
	d.ciadpiOut = out
	d.mu.Unlock()
	if !changed {
		return
	}
	if out {
		d.log.Warn("ciadpi is not running: its sites go the unlisted way until it is back")
	} else {
		d.log.Info("ciadpi is back: its sites are listed for it again")
	}
	d.applyList()
}

// engineLine is what status adds while ciadpi's sites are off it. Call with
// d.mu held.
func (d *Daemon) engineLine(T func(tr, en string) string) string {
	if d.state != StateActive || !d.ciadpiOut {
		return ""
	}
	return T("ciadpi çalışmıyor: ona bağlı siteler öteki motorlarla deneniyor",
		"ciadpi is not running: its sites are tried through the other engines")
}

// engineGone is called when an engine's process ended by itself. Flows it
// carried at that moment failed with a close or a reset right after
// connecting, which is also what a server turning them away looks like, and
// the destination would be set aside for ten minutes although the engine
// that opens it is back in a second.
func (d *Daemon) engineGone() {
	if d.obs != nil {
		d.obs.ForgetDead()
	}
}

// monitorIdle is the network monitor's safety-net period while route
// notifications drive it.
const monitorIdle = 30 * time.Second

// routeEvents turns bursts of routing-table changes into one monitor poll and
// one capture-loop pass.
func (d *Daemon) routeEvents(ctx context.Context, routes <-chan struct{}) {
	for {
		select {
		case <-routes:
		case <-ctx.Done():
			return
		}
		select { // let the burst settle: a network switch is dozens of messages
		case <-time.After(400 * time.Millisecond):
		case <-ctx.Done():
			return
		}
		d.mon.Poke()
		d.kickReconcile()
	}
}

func (d *Daemon) ciadpiSpec(port int) supervise.Spec {
	var user *supervise.Credential
	if sysx.IsRoot() {
		user = supervise.Nobody // the bypass engine never needs root (macOS; ignored on Windows)
	}
	args := []string{"-i", "127.0.0.1", "-p", strconv.Itoa(port), "-c", strconv.Itoa(d.cfg.MaxConn)}
	args = append(args, d.cfg.CiadpiFields()...)
	return supervise.Spec{Name: "ciadpi", Path: d.bins.Ciadpi, Args: args, User: user, Self: d.self, Log: d.helperLog(), HardKill: true}
}

// verbose reports whether the daemon runs with -v.
func (d *Daemon) verbose() bool { return d.log.Enabled(context.Background(), slog.LevelDebug) }

// helperLog is where a helper's own output goes. ciadpi prints a line for every
// reset it sees and sing-box an ERROR for every connection that fails while the
// link is down (a minute after each wake from sleep: hundreds of lines), which
// was 80% of the log in normal use. Without -v only warnings pass: the
// supervisor's start/exit messages, not the helpers' per-connection chatter.
func (d *Daemon) helperLog() *slog.Logger {
	if d.verbose() {
		return d.log
	}
	return slog.New(minLevel{d.log.Handler(), slog.LevelWarn})
}

// minLevel drops records below a level.
type minLevel struct {
	slog.Handler
	min slog.Level
}

func (h minLevel) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= h.min && h.Handler.Enabled(ctx, l)
}
func (h minLevel) WithAttrs(a []slog.Attr) slog.Handler {
	return minLevel{h.Handler.WithAttrs(a), h.min}
}
func (h minLevel) WithGroup(n string) slog.Handler { return minLevel{h.Handler.WithGroup(n), h.min} }

// applyList writes the current network's list into the rule-set files that
// sing-box watches.
func (d *Daemon) applyList() {
	d.listMu.Lock()
	defer d.listMu.Unlock()
	key := d.sys.network().Key
	names := d.engineNames()
	by := d.st.ByEngine(key, names, names[0])
	d.mu.Lock()
	if d.ciadpiOut {
		delete(by, "ciadpi") // see engineWatch
	}
	d.mu.Unlock()
	for _, e := range d.eng() {
		if err := singbox.WriteRuleSet(d.p.Run, e.Name, by[e.Name]); err != nil {
			d.log.Error("write rule-set", "engine", e.Name, "err", err)
		}
	}
}

func (d *Daemon) storeLoop(ctx context.Context) {
	for {
		select {
		case <-d.st.Changed():
			select { // debounce bursts
			case <-time.After(300 * time.Millisecond):
			case <-ctx.Done():
				return
			}
			d.applyList()
		case <-ctx.Done():
			return
		}
	}
}

// checkContext is the context a health check runs under: pause ends it.
// Checks take longest (up to 40 s) while the line does not answer, which is
// when people press Pause, and the network was given back only once the check
// was over.
func (d *Daemon) checkContext(ctx context.Context) (context.Context, context.CancelFunc) {
	cctx, cancel := context.WithCancel(ctx)
	d.mu.Lock()
	d.endCheck = cancel
	d.mu.Unlock()
	if d.st != nil && d.st.Paused() { // paused before the line above: nobody else ends it
		cancel()
	}
	return cctx, func() {
		d.mu.Lock()
		d.endCheck = nil
		d.mu.Unlock()
		cancel()
	}
}

// kickPause wakes ciadpiLoop after a pause or resume, and ends a health check
// that a pause finds under way.
func (d *Daemon) kickPause() {
	d.mu.Lock()
	if d.endCheck != nil && d.st.Paused() {
		d.endCheck()
	}
	d.mu.Unlock()
	select {
	case d.pauseKick <- struct{}{}:
	default:
	}
}

func (d *Daemon) kickReconcile() {
	select {
	case d.kick <- struct{}{}:
	default:
	}
}

func (d *Daemon) onNetChange(old, cur netid.Info) {
	d.note("network", cur.Key, cur.Label)
	running := d.running()
	if running {
		if _, err := d.st.Touch(cur.Key, cur.Label); err != nil {
			d.log.Error("touch network", "err", err)
		}
	}
	// Only the same attachment, now identified, inherits the provisional
	// list; not a known network the Mac moved to before the lookup finished.
	if old.Provisional && !cur.Provisional && cur.GatewayKey == old.Key {
		if err := d.st.Rekey(old.Key, cur.Key); err != nil {
			d.log.Error("rekey network", "err", err)
		}
		d.dropCache(old.Key) // what the provisional network saw is not carried over
	}
	d.useNetwork(cur.Key)
	if d.obs != nil {
		d.obs.ForgetDead() // what no path could open there says nothing about here
	}
	if running {
		d.applyList()
	}
	// A failure history belongs to the network it happened on, except that the
	// same attachment finally being identified is not another network.
	if !(old.Provisional && !cur.Provisional && cur.GatewayKey == old.Key) {
		d.netChanged.Store(true)
	}
	d.kickReconcile()
	d.kickAudit()
}

func (d *Daemon) running() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.sbStop != nil
}

func (d *Daemon) engageLoop(ctx context.Context) {
	// Before the network monitor's first look the network reads as offline:
	// the first pass waits for it, so a start is not journalled as "offline,
	// no default route" a moment before the network shows up.
	if d.mon != nil {
		select {
		case <-d.mon.Ready():
		case <-time.After(10 * time.Second): // the look is bounded by its commands' timeouts
		case <-ctx.Done():
			return
		}
	}
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for ctx.Err() == nil {
		d.reconcile(ctx)
		select {
		case <-t.C:
		case <-d.kick:
		case <-ctx.Done():
			return
		}
	}
}

func (d *Daemon) reconcile(ctx context.Context) {
	backingOff := false
	defer func() {
		d.mu.Lock()
		d.backingOff, d.backoffHard = backingOff, backingOff && d.retryErr != ""
		d.mu.Unlock()
	}()
	if d.netChanged.Swap(false) {
		d.failOpens, d.retryAt, d.retryErr = 0, time.Time{}, ""
		d.standbyAt, d.standbyFails = time.Time{}, 0
	}
	// The wall clock ran on while the monotonic one stood still: the machine
	// slept. (A clock set forward reads the same and costs one early check.)
	now := time.Now()
	if !d.lastPass.IsZero() {
		if slept := now.Round(0).Sub(d.lastPass.Round(0)) - now.Sub(d.lastPass); slept > wakeGap {
			d.log.Info("woke from sleep", "asleep", slept.Round(time.Second))
			d.afterOutage(true)
		}
	}
	d.lastPass = now
	online := d.sys.network().Online
	switch {
	case online && d.wasOffline:
		// While the link was down every path failed at once, engines
		// included, and that read as servers refusing. Nothing from then
		// counts now that it is back.
		gone := failOpenAfter // not seen going: counts as long
		if !d.wentOffline.IsZero() {
			gone = time.Since(d.wentOffline)
			d.log.Info("default route is back", "gone_for", gone.Round(time.Second))
		}
		d.afterOutage(gone >= failOpenAfter)
	case !online && !d.wasOffline:
		d.wentOffline = now
		d.log.Info("default route is gone")
	}
	d.wasOffline = !online
	if !d.running() {
		d.settleDNS()
	}
	tool := d.conflict()
	if tool == "" && d.toolSeen {
		// Failures while it ran were most likely its doing: start afresh.
		d.failOpens, d.retryAt, d.retryErr = 0, time.Time{}, ""
	}
	d.toolSeen = tool != ""
	d.mu.Lock()
	d.toolName = tool
	d.mu.Unlock()
	switch {
	case d.st.Paused():
		if d.running() {
			d.stopSingBox()
		} // else settleDNS above has the resolver, at its own pace
		// Pausing and resuming is how a user says "try again now": the wait
		// after earlier failures does not outlive it.
		d.failOpens, d.retryAt, d.retryErr = 0, time.Time{}, ""
		d.standbyAt, d.standbyFails = time.Time{}, 0
		d.setState(StatePaused, "")
	case d.running():
		if tool != "" {
			d.stopSingBox()
			d.setState(StateStandby, tool+" is running and rewrites the same packets; capture released")
			return
		}
		// The default route is gone and stays gone: on a network that only
		// has IPv6 left, say. The capture holds DNS at an address that cannot
		// be reached and the checks below do not run while offline, so it
		// would sit there "active" for good. A blip is waited out.
		if online {
			d.offlineSince = time.Time{}
		} else if d.offlineSince.IsZero() {
			d.offlineSince = time.Now()
		} else if time.Since(d.offlineSince) > offlineRelease {
			d.stopSingBox()
			d.offlineSince = time.Time{}
			d.setState(StateOffline, "no default route; capture released")
			return
		}
		// A blip is waited out with the capture kept, but not shown as
		// "active": with the cable out the window said so for a whole
		// minute (seen on Windows).
		if !online {
			d.setState(StateOffline, "no default route; the capture waits for it to come back")
			return
		}
		// An engine moved to another port since the capture was built (its
		// old one was taken while it was down): sing-box still sends that
		// engine's sites to the old port, which is now someone else's.
		if d.engGen.Load() != d.sbEngGen {
			d.note("capture", "sing-box", "an engine's port changed, restarting capture")
			d.stopSingBox()
			return
		}
		if why := d.singBoxBroken(); why != "" {
			d.releaseWait("sing-box does not start: "+why, StateError, brokenRetryMax)
			return
		}
		if !d.captureUp() {
			if d.verified {
				// A capture that worked and lost its sing-box (a crash after
				// hours of work): the network goes back at once, as for any
				// failure, but this is not a program that cannot start. It
				// used to read "did not bring the capture up in 30s", as an
				// error, although it had been up all day.
				// The first time in a row it is started again after a few
				// seconds; one that keeps stopping waits longer each time.
				var most time.Duration
				if d.failOpens == 0 {
					most = 5 * time.Second
				}
				d.releaseWait("sing-box stopped by itself", StateStandby, most)
				return
			}
			if time.Since(d.sbStarted) > 30*time.Second {
				d.release("sing-box did not bring the capture up in 30s", StateError)
				return
			}
			d.setState(StateStarting, "sing-box is not up yet; traffic is untouched meanwhile")
			return
		}
		if d.opt.TestPort == 0 {
			if ifc, found := d.sys.foreignTunnel(); found {
				d.stopSingBox()
				d.setState(StateStandby, "another tunnel owns the traffic ("+ifc+"); capture released")
				return
			}
			// The TUN must offer IPv6 exactly when the network does (see
			// singbox tunIP6). A failed route lookup says nothing, and one
			// differing reading may be a blip: rebuild only when two passes in
			// a row agree that it changed.
			// Local names go to the gateway the capture was built with; on
			// another network that is someone else's router.
			if gw := d.sys.network().Gateway; gw != "" && d.sbGateway != "" && gw != d.sbGateway {
				d.note("capture", "sing-box", "gateway changed ("+gw+"), restarting capture")
				d.stopSingBox()
				return
			}
			if v6, ok := d.networkIPv6(); ok {
				if v6 == d.sbV6 {
					d.v6Diff = 0
				} else if d.v6Diff++; d.v6Diff >= 2 {
					d.note("capture", "sing-box", fmt.Sprintf("network IPv6 changed (%v), restarting capture", v6))
					d.stopSingBox()
					return
				}
			}
		}
		d.watch(ctx)
		if !d.running() {
			return // the watch released the capture
		}
		if !d.verified {
			d.setState(StateStarting, "verifying the capture before taking over DNS")
			return
		}
		d.holdDNS()
		d.setState(StateActive, "")
	case !d.sys.network().Online:
		d.badChecks, d.badSince = 0, time.Time{} // a failure run does not span an outage
		d.setState(StateOffline, "no default route")
	case tool != "":
		// Ahead of the backoff wait: the tool, not the network, is the reason.
		d.setState(StateStandby, tool+" is running and rewrites the same packets; engages once it is closed")
	case waitLeft(&d.retryAt, d.retryWait) > 0:
		backingOff = true
		left := wallUntil(d.retryAt).Round(time.Second)
		if d.retryErr != "" {
			d.setState(StateError, fmt.Sprintf("%s; next attempt in %s", d.retryErr, left))
			return
		}
		d.setState(StateStandby, fmt.Sprintf("capture released earlier; next attempt in %s", left))
	default:
		if ifc, found := d.sys.foreignTunnel(); found && d.opt.TestPort == 0 {
			d.setState(StateStandby, "another tunnel owns the traffic ("+ifc+"); engages once it is gone")
			return
		}
		// A check that keeps failing (a login page, a network that blocks
		// the resolvers) is not run again on every pass: each one is a DoH
		// query per resolver and TLS handshakes.
		if d.standbyFails > 0 && waitLeft(&d.standbyAt, standbyMost) > 0 {
			d.setState(StateStandby, "not engaging, health check failed: "+d.standbyWhy)
			return
		}
		// Never take over DNS and TCP/443 unless the plumbing we depend on works.
		cctx, done := d.checkContext(ctx)
		defer done()
		err := d.sys.healthy(cctx)
		if cctx.Err() != nil {
			return // shutting down or paused: a check cut short says nothing about the network
		}
		d.recordHealth(err)
		d.mu.Lock()
		// The resolvers answered and the observer's own loopback test did
		// not: that is this program, not the network.
		d.selfBroken = err != nil && strings.HasPrefix(err.Error(), observerSelfTest)
		d.mu.Unlock()
		if err != nil {
			d.standbyFails++
			d.standbyWhy = err.Error()
			d.standbyAt = time.Now().Round(0).Add(min(standbyFirst<<min(d.standbyFails-1, 4), standbyMost))
			d.setState(StateStandby, "not engaging, health check failed: "+err.Error())
			return
		}
		d.standbyAt, d.standbyFails = time.Time{}, 0
		if err := d.startSingBox(ctx); err != nil {
			// Same backoff as a release: a start that cannot work (disk, config,
			// binaries) must not re-run the health probe every pass.
			d.retryErr = briefReason(err.Error()) // the wait that follows it must stay in view
			wait := d.backoff()
			d.setState(StateError, fmt.Sprintf("%s; retry in %s", err, wait))
			return
		}
		d.retryErr = ""
		d.lastHealth, d.badChecks, d.badSince = time.Time{}, 0, time.Time{} // verify through the capture at once
		d.sbStarted, d.verified = time.Now(), false
		d.setState(StateStarting, "capture starting")
	}
}

// How long the wall clock must have run ahead of the monotonic one between
// two passes to count as sleep, and the wait between plumbing checks while
// they keep failing in standby (15s, then every 30s). Variables so that tests
// need not wait.
var (
	wakeGap      = 20 * time.Second
	standbyFirst = 15 * time.Second
	standbyMost  = 30 * time.Second
)

// afterOutage is what the network coming back (a default route again, or the
// machine waking) means for everything that was open or measured before:
// the resolver connections are dead without knowing it, what failed then
// proves nothing now, and the capture is checked at once, with a real probe,
// instead of on the strength of flows that may be from before. (The capture
// is not rebuilt for it: sing-box resets its own connections when the route
// returns, and nothing measured so far shows it coming back stale.)
//
// long says the outage was a real one (the machine slept, or the route was
// gone for as long as the fail-open brake takes). Only then does a run of
// failed checks start afresh. On a link that drops for a few seconds again
// and again (weak Wi-Fi, a phone hotspot) every return used to clear the
// run, so a capture that passed nothing was never given back: three failed
// checks over a minute and a half never came together.
func (d *Daemon) afterOutage(long bool) {
	d.doh.Reset()
	if d.healthDoH != nil {
		d.healthDoH.Reset()
	}
	netx.InvalidatePhysical()
	if d.obs != nil {
		d.obs.ForgetDead()
	}
	d.v6.expire()
	d.lastHealth, d.lastProbe = time.Time{}, time.Time{}
	if long {
		d.badChecks, d.badSince = 0, time.Time{}
	}
	d.offlineSince = time.Time{}
	d.standbyAt, d.standbyFails = time.Time{}, 0
}

// conflict reports another DPI-bypass program working on the same packets
// (sysx.ConflictingTool). Like another tunnel it is not a failure: the daemon
// waits in standby, without backoff, and engages once it is gone.
func (d *Daemon) conflict() string {
	if d.sys.conflict == nil {
		return ""
	}
	name, _ := d.sys.conflict()
	return name
}

// captureUp reports whether sing-box runs and, in TUN mode, its utun exists.
func (d *Daemon) captureUp() bool {
	d.mu.Lock()
	pid, alive := d.sbPID, d.sbAlive
	d.mu.Unlock()
	// alive: the pid is cleared only when the supervisor gives up, so between
	// a crash and the restart it still names the dead process. Without the
	// TUN to look at (the test inbound) that read as "up".
	if pid == 0 || !alive {
		return false
	}
	return d.opt.TestPort != 0 || d.sys.tunUp()
}

// release gives the network back after a failure and schedules the next
// attempt with exponential backoff, so a broken path does not flap.
//
// A release because sing-box itself failed stays an error while it waits: the
// program is broken, and "standby" would read as if it were merely waiting for
// something. A release because the network's checks failed is standby.
func (d *Daemon) release(why, state string) { d.releaseWait(why, state, 0) }

// releaseWait is release with the wait capped at most (0: no cap).
func (d *Daemon) releaseWait(why, state string, most time.Duration) {
	d.stopSingBox()
	d.retryErr = ""
	if state == StateError {
		d.retryErr = why
	}
	wait := d.backoff()
	if most > 0 && wait > most {
		wait = most
		d.retryAt, d.retryWait = time.Now().Round(0).Add(wait), wait
	}
	d.setState(state, fmt.Sprintf("%s; capture released, retry in %s", why, wait))
}

// backoff schedules the next capture attempt, exponentially later for every
// failure in a row (30s .. 16m), and returns the wait.
func (d *Daemon) backoff() time.Duration {
	d.failOpens++
	wait := 30 * time.Second << min(d.failOpens-1, 5)
	// By the wall clock: a wait that began before the lid closed is over
	// when it opens again, not sixteen waking minutes later.
	d.retryAt, d.retryWait = time.Now().Round(0).Add(wait), wait
	return wait
}

// captureHealthy probes through the capture itself with sockets that are not
// pinned to the physical interface: a TLS handshake (TUN, sing-box stack and
// outbound) and, in TUN mode, a DNS query to the resolver the system will be
// pointed at (hijack-dns into DoH).
func (d *Daemon) captureHealthy(ctx context.Context) error {
	wait := d.checkWait()
	cctx, cancel := context.WithTimeout(ctx, 3*wait+3*time.Second)
	defer cancel()
	dial := (&net.Dialer{}).DialContext
	if d.opt.TestPort != 0 {
		dial = probe.ViaSocks(fmt.Sprintf("127.0.0.1:%d", d.opt.TestPort))
	}
	p := &probe.Prober{Dial: dial, Timeout: wait}
	if r := anyTLS(cctx, p, probeTargetsFor(d.cfg.DoHServers)); r.Outcome != probe.OK {
		return fmt.Errorf("TLS through the capture: %v", r)
	}
	if d.opt.TestPort != 0 {
		return nil
	}
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp", sysdns.Capture+":53")
	}}
	if _, err := r.LookupIPAddr(cctx, "example.com"); err != nil {
		return fmt.Errorf("DNS through the capture: %w", err)
	}
	return nil
}

// probeTarget is one endpoint the TLS health probes try, with the name its
// certificate is checked against.
type probeTarget struct{ addr, name string }

// dohNames are the certificate names of well-known DoH addresses; any other
// address is checked against its IP (the usual DoH certificate lists it).
var dohNames = map[string]string{
	"1.1.1.1": "one.one.one.one", "1.0.0.1": "one.one.one.one",
	"2606:4700:4700::1111": "one.one.one.one", "2606:4700:4700::1001": "one.one.one.one",
	"8.8.8.8": "dns.google", "8.8.4.4": "dns.google",
	"2001:4860:4860::8888": "dns.google", "2001:4860:4860::8844": "dns.google",
	"9.9.9.9": "dns.quad9.net", "149.112.112.112": "dns.quad9.net",
}

// probeTargetsFor turns the configured DoH servers into probe targets, so the
// health checks follow the resolvers the user chose (and do not fail on a
// network that blocks Cloudflare while other resolvers work).
func probeTargetsFor(servers []string) []probeTarget {
	var out []probeTarget
	for _, s := range servers {
		ip, err := netip.ParseAddr(strings.TrimSpace(s))
		if err != nil {
			continue
		}
		name := dohNames[ip.String()]
		if name == "" {
			name = ip.String()
		}
		out = append(out, probeTarget{net.JoinHostPort(ip.String(), "443"), name})
	}
	if len(out) == 0 {
		out = []probeTarget{{"1.1.1.1:443", "one.one.one.one"}, {"1.0.0.1:443", "one.one.one.one"}}
	}
	return out
}

// anyTLS succeeds when a TLS handshake to any of targets does. When all fail
// it returns the first failure.
func anyTLS(ctx context.Context, p *probe.Prober, targets []probeTarget) probe.Result {
	var first probe.Result
	for i, t := range targets {
		r := p.TLS(ctx, t.addr, t.name)
		if r.Outcome == probe.OK {
			return r
		}
		if i == 0 {
			first = r
		}
		if ctx.Err() != nil {
			break
		}
	}
	return first
}

// healthy exercises what the capture depends on: DoH (all DNS goes there once
// we hijack it) and the observer's real-path relay. It fails only when every
// resolver fails; DoH tries them in turn.
func (d *Daemon) healthy(ctx context.Context) error {
	wait := d.checkWait()
	cctx, cancel := context.WithTimeout(ctx, 4*wait+2*time.Second)
	defer cancel()
	h := d.healthDoH
	if h == nil { // before run sets it up (tests)
		h = d.doh
	}
	if _, err := h.LookupIPv4Within(cctx, "example.com", wait); err != nil {
		return lineDown{fmt.Errorf("DoH (all resolvers): %w", err)}
	}
	p := &probe.Prober{Dial: probe.ViaSocks(fmt.Sprintf("127.0.0.1:%d", d.obsPort)), Timeout: wait}
	if r := anyTLS(cctx, p, probeTargetsFor(d.cfg.DoHServers)); r.Outcome != probe.OK {
		return fmt.Errorf(observerSelfTest+": %v", r)
	}
	return nil
}

// checkWait is how long one request of a health check may take. A line that
// is only slow (a phone's hotspot under a download: handshakes of 4-7 s, seen
// on Vodafone) failed the 4 s requests check after check, and the capture was
// handed back for minutes while traffic still flowed. Each failed check in a
// row gives the next one more time; a line that is really down fails them
// all and the brake comes as before.
func (d *Daemon) checkWait() time.Duration {
	n := max(d.slow, d.standbyFails)
	return min(time.Duration(1+n)*4*time.Second, 12*time.Second)
}

// lineDown is a failed check whose requests left by the physical interface,
// around the capture, and got no answer from any resolver: it is the
// connection that does not answer, not the capture. Status says so, or
// "active" with nothing opening reads as AutoDPI having broken the internet.
type lineDown struct{ error }

func (e lineDown) Unwrap() error { return e.error }

// observerSelfTest starts the plumbing check's error when what failed is the
// observer's relay on loopback, after the resolvers had answered.
const observerSelfTest = "observer self-test"

// Fail-open needs the failure to persist: this many failed checks in a row
// spread over at least failOpenAfter. Three timeouts in 30s (a resolver
// stalling briefly) dropped users' connections twice; a real outage lasts.
const (
	failOpenChecks = 3
	failOpenAfter  = 90 * time.Second
	// lostFlows is how many flows must have arrived without being carried,
	// since the last check, before carried ones stop standing in for a probe.
	lostFlows = 3
)

// watch is the fail-open brake: when every check keeps failing (all resolvers
// and the capture path, for at least failOpenAfter) the network is handed back
// (with backoff) until things work again. Its first pass after a start is what
// verifies the capture.
func (d *Daemon) watch(ctx context.Context) {
	// A capture that has not been verified yet is looked at again soon: its
	// first check often runs before sing-box listens, and waiting a whole
	// health period for the second left the state on "starting" for half a
	// minute after every start and resume (measured: 35 s against 2 s).
	// Only the first few: one that keeps failing goes back to the ordinary
	// period, or it would be probed back to back (a DoH query and three TLS
	// handshakes each time) until the fail-open brake ends it.
	every := healthEvery
	if !d.verified && d.badChecks < verifyFast {
		every = verifyEvery
	}
	if time.Since(d.lastHealth) < every {
		return
	}
	d.lastHealth = time.Now()
	if !d.sys.network().Online {
		return // nothing to check; whether a failure run outlives this is afterOutage's call
	}
	// Flows the capture carried to a server since the last check prove the
	// path works (TUN, sing-box, observer). Probing would add a DoH query and
	// three TLS handshakes every healthEvery, mobile data included, so while
	// real traffic keeps flowing the active probe runs only every probeEvery.
	if d.verified && d.sys.flows != nil {
		n := d.sys.flows()
		busy := n > d.seenFlows
		// Carried flows say the path works only while most flows are carried.
		// A connection that stops answering does so in the middle of a
		// period: the flows from before it still counted as traffic, the
		// check was skipped, and half a minute more went by before anything
		// looked (measured: flows failing from 15:17:06, first failed check
		// at 15:18:18). Flows that arrived and were not carried, more of
		// them than were, take the shortcut away. (Some of them may only be
		// under way; then this is one check more than needed.)
		if d.sys.arrived != nil {
			a := d.sys.arrived()
			if lost := (a - d.seenArrived) - (n - d.seenFlows); lost >= lostFlows && lost > n-d.seenFlows {
				busy = false
			}
			d.seenArrived = a
		}
		d.seenFlows = n
		// Not while checks are failing: then only a check that passes says
		// the path works again.
		if busy && d.badChecks == 0 && time.Since(d.lastProbe) < probeEvery {
			d.recordHealth(nil)
			d.badChecks, d.badSince = 0, time.Time{}
			if time.Since(d.activeAt) > 10*time.Minute {
				d.failOpens = 0
			}
			return
		}
	}
	wait := d.checkWait() // what this check gave each request, for the log
	cctx, done := d.checkContext(ctx)
	defer done()
	err := d.sys.healthy(cctx)
	if err == nil {
		err = d.sys.captureHealthy(cctx)
	}
	if cctx.Err() != nil {
		return // shutting down or paused: a check cut short says nothing about the network
	}
	d.recordHealth(err)
	// The check's own connections went through the observer and were counted
	// as flows. Left in the count, a failed check looked like traffic to the
	// next pass, which then skipped its check and cleared the failures: the
	// fail-open brake took seven minutes instead of a minute and a half.
	if d.sys.flows != nil {
		d.seenFlows = d.sys.flows()
	}
	if d.sys.arrived != nil {
		d.seenArrived = d.sys.arrived()
	}
	if err != nil {
		if d.badChecks == 0 {
			d.badSince = time.Now()
		}
		d.badChecks++
		d.slow, d.slowPasses = min(d.slow+1, 2), 0
		d.log.Warn("health check failed", "n", d.badChecks, "for", time.Since(d.badSince).Round(time.Second), "wait", wait, "err", err)
		if d.badChecks >= failOpenChecks && time.Since(d.badSince) >= failOpenAfter {
			d.badChecks, d.badSince = 0, time.Time{}
			d.release(fmt.Sprintf("fail-open: checks failing for %s: %v", failOpenAfter, err), StateStandby)
		}
		return
	}
	if d.badChecks > 0 {
		d.log.Info("health checks pass again", "after_failed", d.badChecks, "wait", wait)
	}
	// Back down slowly: dropped to 4 s after one pass, a slow line failed
	// every other check (the status said "not answering" half the time).
	// Ten passes are five minutes of a line that keeps up.
	if d.slow > 0 {
		if d.slowPasses++; d.slowPasses >= 10 {
			d.slow, d.slowPasses = d.slow-1, 0
		}
	}
	d.badChecks, d.badSince = 0, time.Time{}
	d.lastProbe = time.Now()
	if d.sys.flows != nil {
		d.seenFlows = d.sys.flows()
	}
	if d.sys.arrived != nil {
		d.seenArrived = d.sys.arrived()
	}
	if !d.verified {
		d.verified, d.activeAt = true, time.Now()
	} else if time.Since(d.activeAt) > 10*time.Minute {
		d.failOpens = 0 // stable again: forget earlier failures
	}
}

// recordHealth remembers the outcome of the latest health check for the
// validation path, which runs on another goroutine.
func (d *Daemon) recordHealth(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err != nil {
		d.badAt, d.badLine = time.Now(), errors.As(err, new(lineDown))
		// What failed to open just before was this, not the sites.
		for h, u := range d.unopened {
			if time.Since(u.Time) < unopenedDoubt {
				delete(d.unopened, h)
			}
		}
	} else {
		d.badAt, d.badLine = time.Time{}, false
	}
}

// healthLine is what status adds while the capture is up and its checks are
// failing: which side does not answer. Only then: every other state says in
// its own detail why nothing is carried. Call with d.mu held.
func (d *Daemon) healthLine(T func(tr, en string) string) string {
	if d.state != StateActive || d.badAt.IsZero() || time.Since(d.badAt) >= healthStale {
		return ""
	}
	if d.badLine {
		return T("internet bağlantısı yanıt vermiyor (tünelin dışından da denendi)",
			"the internet connection is not answering (tried outside the tunnel too)")
	}
	return T("bağlantılar tünelden geçmiyor; sürerse yakalama bırakılır",
		"connections are not getting through the tunnel; the capture is released if this goes on")
}

// unstable reports whether the health checks are failing right now. Checks
// run every healthEvery while the capture is up, so a failure older than
// healthStale is no longer current (nothing has re-checked since).
func (d *Daemon) unstable() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return !d.badAt.IsZero() && time.Since(d.badAt) < healthStale
}

// networkIPv6 reports whether the default route's interface has global IPv6;
// ok is false when the route could not be read, which says nothing either way.
func (d *Daemon) networkIPv6() (v6, ok bool) {
	iface, _, err := d.sys.route()
	if err != nil {
		return false, false
	}
	return d.sys.hasIPv6(iface), true
}

func (d *Daemon) networkHasIPv6() bool {
	v6, ok := d.networkIPv6()
	return ok && v6
}

func (d *Daemon) startSingBox(ctx context.Context) error {
	d.restoreHelpers(d.bins.SingBox)
	// sing-box is down: the ports it listens on for the engines are free,
	// unless someone else has taken one meanwhile.
	d.checkPorts(func(e singbox.Engine) bool { return e.Kind != singbox.Socks })
	// Read before the ports are: a port that changes after this (ciadpi's,
	// which its own loop looks after) leaves the count ahead of this one,
	// and the next pass builds the capture again with the right port.
	d.sbEngGen = d.engGen.Load()
	d.sbV6, d.v6Diff = d.opt.TestPort == 0 && d.networkHasIPv6(), 0
	d.sbGateway = d.sys.network().Gateway
	net := d.sys.network()
	if _, err := d.st.Touch(net.Key, net.Label); err != nil {
		return err
	}
	d.applyList()
	cfg, err := singbox.Build(singbox.Options{
		Engines: d.eng(), ObserverPort: d.obsPort, RuleDir: d.p.Run,
		Tun: d.opt.TestPort == 0, TestPort: d.opt.TestPort,
		BlockQUIC: d.cfg.BlockQUIC, IPv4Only: d.cfg.IPv4Only, WireGuard: d.wg, SpoofSNI: d.cfg.SpoofSNI,
		IPv6: d.sbV6, DoH: d.cfg.DoHServers,
		LocalDNS: d.sbGateway, LocalSuffixes: append(domain.LocalSuffixes(), d.cfg.LocalDomains...),
		DirectDomains: d.cfg.DirectDomains,
		// error, not fatal: tls_spoof says only there why its decoy was not
		// sent (no WinDivert driver, say). helperTap drops the rest.
		LogLevel: map[bool]string{true: "warn", false: "error"}[d.verbose()], // see helperLog
		// Windows: sing-box's WFP filters stop the multi-homed DNS leak that
		// networksetup handles on macOS (see sysdns_windows.go).
		StrictRoute: runtime.GOOS == "windows",
	})
	if err != nil {
		return err
	}
	cfgPath := filepath.Join(d.p.Run, "config.json")
	if err := os.WriteFile(cfgPath, cfg, 0o600); err != nil {
		return err
	}
	sctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	d.mu.Lock()
	d.sbExits, d.sbLastLine, d.sbFatal, d.sbAlive = 0, "", "", false
	d.mu.Unlock()
	spec := supervise.Spec{
		Name: "sing-box", Path: d.bins.SingBox, Self: d.self, Log: slog.New(helperTap{d.log.Handler(), d}),
		Args: []string{"--disable-color", "run", "-c", cfgPath},
		Env:  helperGoEnv(),
	}
	go func() {
		defer close(done)
		d.sys.keep(sctx, spec, d.setPID)
		d.setPID(0)
	}()
	d.mu.Lock()
	d.sbStop = func() { cancel(); <-done }
	d.mu.Unlock()
	mode := "TUN on, IPv4 only"
	if d.sbV6 {
		mode = "TUN on, IPv4 and IPv6"
	}
	if d.opt.TestPort != 0 {
		mode = fmt.Sprintf("test inbound 127.0.0.1:%d (no TUN)", d.opt.TestPort)
	}
	d.note("capture", "sing-box", mode+" · network "+net.Label)
	return nil
}

// restoreHelpers extracts the helper programs again when file is gone (a
// cleaner, an antivirus quarantine, a hand in the install directory): they
// are written once at start, and without this the helper "cannot be started"
// until the daemon itself is.
func (d *Daemon) restoreHelpers(file string) {
	if file == "" || !embedded.Embedded() {
		return
	}
	if _, err := os.Stat(file); err == nil || !errors.Is(err, os.ErrNotExist) {
		return
	}
	if _, err := embedded.Prepare(d.p.Bin); err != nil {
		d.log.Error("helper program is missing and could not be written again", "file", file, "err", err)
		return
	}
	d.log.Warn("helper program was missing and has been written again", "file", file)
}

// helperTap passes sing-box's log records on and tells the daemon about its
// exits and its last words, which is all there is to say why it does not run.
type helperTap struct {
	slog.Handler
	d *Daemon
}

func (h helperTap) Enabled(context.Context, slog.Level) bool { return true }

func (h helperTap) Handle(ctx context.Context, r slog.Record) error {
	switch r.Message {
	case supervise.MsgExited, supervise.MsgStartFailed:
		why := ""
		r.Attrs(func(a slog.Attr) bool {
			if a.Key == "err" {
				why = a.Value.String()
			}
			return true
		})
		h.d.sbExited(why)
	default:
		if strings.Contains(r.Message, "tls_spoof") {
			h.d.spoofFailed(r.Message)
		}
		// Without -v sing-box prints errors only for tls_spoof's sake: one
		// for every connection that fails is not worth a line (helperLog).
		if helperError.MatchString(r.Message) && !h.d.verbose() {
			return nil
		}
		h.d.sbPrinted(r.Message)
	}
	if !h.Handler.Enabled(ctx, r.Level) {
		return nil
	}
	return h.Handler.Handle(ctx, r)
}

func (h helperTap) WithAttrs(a []slog.Attr) slog.Handler {
	return helperTap{h.Handler.WithAttrs(a), h.d}
}
func (h helperTap) WithGroup(n string) slog.Handler { return helperTap{h.Handler.WithGroup(n), h.d} }

var (
	helperNoise = regexp.MustCompile(`\x1b\[[0-9;]*m|^\s*(FATAL|ERROR|PANIC|WARN)\[\d+\]\s*`)
	helperFatal = regexp.MustCompile(`^\s*(?:\x1b\[[0-9;]*m)*(FATAL\b|panic:|fatal error:)`)
	// "+0300 2026-12-02 18:41:31 ERROR [id 1ms] connection: ..."
	helperError = regexp.MustCompile(`^\s*(?:[+-]\d{4} \S+ \S+ )?(?:\x1b\[[0-9;]*m)*ERROR\b`)
)

// How a sing-box that cannot start is told from one that stumbled once at a
// bad moment (the adapter or the firewall not ready right after boot or wake):
// it has exited brokenExits times, and brokenAfter has passed since the
// capture was started. The supervisor restarts it after 1, 2, 4 s, so that is
// three or four tries. The wait before the next round does not grow beyond
// brokenRetryMax. Variables so that tests need not wait.
var (
	brokenExits    = 3
	brokenAfter    = 10 * time.Second
	brokenRetryMax = 5 * time.Minute
	quickExit      = 5 * time.Second // a process that lasted this long did not "exit at once"
)

// sbPrinted remembers the last line sing-box printed, without colors and its
// own level and clock prefix, and separately the line that says why it died:
// after a crash the last line is the tail of a stack trace.
func (d *Daemon) sbPrinted(line string) {
	fatal := helperFatal.MatchString(line)
	for range 2 { // the prefix sits behind a color code
		line = helperNoise.ReplaceAllString(line, "")
	}
	if line = strings.TrimSpace(line); line == "" {
		return
	}
	if r := []rune(line); len(r) > 160 {
		line = string(r[:159]) + "…"
	}
	d.mu.Lock()
	d.sbLastLine = line
	if fatal {
		d.sbFatal = line
	}
	d.mu.Unlock()
}

// spoofFailed keeps why the tlsspoof engine could not send its decoy, for the
// measurement of a site (see the test request), and logs it when it is new.
func (d *Daemon) spoofFailed(line string) {
	for range 2 {
		line = helperNoise.ReplaceAllString(line, "")
	}
	if i := strings.Index(line, "tls_spoof"); i >= 0 {
		line = line[i:] // without sing-box's connection id
	}
	if r := []rune(line); len(r) > 160 {
		line = string(r[:159]) + "…"
	}
	d.mu.Lock()
	known := d.spoofErr == line
	d.spoofErr, d.spoofErrAt = line, time.Now()
	d.mu.Unlock()
	if !known {
		d.log.Warn("engine tlsspoof could not send its decoy", "err", line)
	}
}

// spoofReason is spoofFailed's last reason when it came after since.
func (d *Daemon) spoofReason(since time.Time) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.spoofErrAt.Before(since) {
		return ""
	}
	return d.spoofErr
}

// sbExited counts an exit nobody asked for. why is the exit error, kept only
// when sing-box said nothing itself.
func (d *Daemon) sbExited(why string) {
	d.mu.Lock()
	if d.sbAlive && time.Since(d.sbUpSince) >= quickExit {
		d.sbExits = 0 // it ran for a while: not one that exits at once, start counting afresh
	}
	d.sbAlive = false
	d.sbExits++
	if d.sbLastLine == "" && why != "" && why != "<nil>" {
		d.sbLastLine = why
	}
	d.mu.Unlock()
	d.engineGone() // it hosts the TLS engines
}

// singBoxBroken returns why sing-box does not run when it keeps exiting
// without the capture ever having worked (see brokenExits): that is this
// build, its configuration or this machine. "" otherwise. Engage loop only.
func (d *Daemon) singBoxBroken() string {
	if d.verified {
		return "" // it worked: what follows is the watch's business
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.sbAlive {
		// Never while a try is running: the earlier ones failed while
		// something was not ready yet (the adapter or the firewall service
		// right after boot or wake), and killing this one for their exits
		// would turn a start that healed itself into an error. One that also
		// exits at once is dead again by the next pass or the one after.
		if time.Since(d.sbUpSince) >= quickExit {
			d.sbExits = 0
		}
		return ""
	}
	if d.sbExits < brokenExits || time.Since(d.sbStarted) < brokenAfter {
		return ""
	}
	switch {
	case d.sbFatal != "":
		return briefReason(d.sbFatal)
	case d.sbLastLine != "":
		return briefReason(d.sbLastLine)
	}
	return "it exits at once"
}

// briefReason keeps the end of a long error, which is where the cause is:
// "decode config at C:\ProgramData\...\config.json: inbounds[0]: unknown
// inbound type: tun" names the file first and the reason last, and the tray
// tooltip and the two-line detail in the apps cut the end off.
func briefReason(s string) string {
	const most = 90
	for len([]rune(s)) > most {
		i := strings.Index(s, ": ")
		if i < 0 || i+2 >= len(s) {
			break
		}
		s = s[i+2:]
	}
	if r := []rune(s); len(r) > most {
		s = "…" + string(r[len(r)-most+1:])
	}
	return s
}

// holdDNS points the system resolver into the TUN (see sysdns) once sing-box
// is up, and follows the default route to another interface.
func (d *Daemon) holdDNS() {
	if d.dns == nil || time.Now().Before(d.dnsRetry) {
		return
	}
	iface, _, err := d.sys.route()
	d.mu.Lock()
	same := iface == d.dnsIf
	d.mu.Unlock()
	if err != nil || same {
		return
	}
	if err := d.dns.Take(iface); err != nil {
		d.dnsRetry = time.Now().Add(30 * time.Second)
		d.log.Warn("capture system resolver", "iface", iface, "err", err)
		return
	}
	d.mu.Lock()
	d.dnsIf = iface
	d.mu.Unlock()
	d.note("dns", iface, "system resolver -> "+sysdns.Capture+", answered by DoH")
}

func (d *Daemon) releaseDNS() {
	if d.dns == nil {
		return
	}
	if err := d.dns.Release(); err != nil {
		d.log.Error("restore system resolver", "err", err)
	}
	d.mu.Lock()
	d.dnsIf = ""
	d.mu.Unlock()
}

// settleDNS gives the resolver back when it is still held although no capture
// runs: the restore failed when the capture was released (networksetup does at
// times, and always at shutdown). Tried again every dnsRetry until it works.
// Engage loop only.
func (d *Daemon) settleDNS() {
	dns := d.dns
	if dns == nil {
		dns = d.dnsOld // dns_takeover is off now, but an earlier run's hold may be left
	}
	if dns == nil || time.Now().Before(d.dnsRetry) || !dns.Holding() {
		return
	}
	if err := dns.Release(); err != nil {
		d.log.Error("restore system resolver", "err", err)
	}
	d.mu.Lock()
	d.dnsIf = ""
	d.mu.Unlock()
	if dns.Holding() {
		d.dnsRetry = time.Now().Add(30 * time.Second)
	}
}

// offlineRelease is how long the default route may be gone before a running
// capture is given up. A variable so that tests need not wait.
var offlineRelease = time.Minute

func (d *Daemon) stopSingBox() {
	d.releaseDNS() // first: queries to 1.1.1.1 must not outlive the hijack
	d.mu.Lock()
	stop := d.sbStop
	d.sbStop = nil
	d.mu.Unlock()
	if stop != nil {
		stop()
		d.note("capture", "sing-box", "TUN off")
		// Stopping sing-box closed the flows its engines carried, and that close
		// reads like a server's rejection. Nothing from before this counts.
		if d.obs != nil {
			d.obs.ForgetDead()
		}
	}
}

func (d *Daemon) setPID(pid int) {
	d.mu.Lock()
	d.sbPID = pid
	if pid != 0 {
		d.sbLastLine, d.sbFatal = "", "" // a new process: its last words are its own
		d.sbAlive, d.sbUpSince = true, time.Now()
	} else {
		d.sbAlive = false
	}
	d.mu.Unlock()
}

func (d *Daemon) setState(s, detail string) {
	d.mu.Lock()
	changed := d.state != s || detailKind(d.detail) != detailKind(detail)
	moved := d.state != s && d.shown == "" // during "Try the states" the shown one counts until it ends
	activated := s == StateActive && d.state != StateActive
	d.state, d.detail = s, detail
	if s == StateActive {
		d.everActive = true
	}
	d.mu.Unlock()
	if changed {
		d.note("state", s, detail)
	}
	if activated {
		d.kickAudit()
	}
	if moved && d.opt.OnState != nil {
		d.opt.OnState(s)
	}
}

// detailKind is the reason a state's detail gives, without what differs from
// one pass to the next: the error after the first colon (behind a login page
// the same failure comes with another port or wording every time), the wait
// that counts down, and any number.
func detailKind(detail string) string {
	for _, sep := range []string{": ", "; next attempt in ", "; retry in "} {
		if i := strings.Index(detail, sep); i >= 0 {
			detail = detail[:i]
		}
	}
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return -1
		}
		return r
	}, detail)
}

// onEvent is the observer's hook: only a flow an engine delivered is worth a
// closer look. It is journalled as repaired only when the direct attempt was
// blocked (a reset or an injected reply): an engine that merely won the hedge
// against a slow direct attempt repaired nothing, but its name is judged all
// the same, which probes before anything is listed. A flow no path could open
// (a server that rejects the request, say) is not journalled or shown
// anywhere: nothing can be done about it, and it buried the real entries. The
// observer reports one only when it was an open name, so that trackOpen can
// close it.
func (d *Daemon) onEvent(ev observer.Event) {
	if ev.Outcome == observer.Fallback && ev.Blocked {
		d.noteFlow("repaired", ev, "via "+ev.Engine+", "+summarize(ev.Results))
	}
	d.trackOpen(ev)
	if ev.Outcome != observer.Fallback || ev.SNI == "" {
		return
	}
	ap, err := netip.ParseAddrPort(ev.Dest)
	if err != nil {
		return
	}
	select {
	case d.cands <- candidate{host: ev.SNI, ip: ap.Addr(), engine: ev.Engine}:
	default:
	}
}

// noteFlow puts a repaired connection in the journal (what a user asks about
// when a page shows ERR_CONNECTION_RESET), at most once a minute per host so
// a page full of retries does not flood it. Flows no path could open stay
// out of it.
func (d *Daemon) noteFlow(kind string, ev observer.Event, detail string) {
	host := ev.SNI
	if host == "" {
		host = ev.Dest
	}
	if d.firstThisMinute(kind + "|" + host) {
		d.note(kind, host, detail)
	}
}

// onUnopened logs a flow no path could open, at most once a minute per host. It
// stays out of the journal: a site that is simply down is no news, but a report
// has to be able to show why a site does not open.
func (d *Daemon) onUnopened(ev observer.Event) {
	host := ev.SNI
	if host == "" {
		host = ev.Dest
	}
	// With no route nothing opens; that says nothing about the site (a
	// cable pulled for half a minute listed claude.ai as unopenable).
	if !d.sys.network().Online || !d.firstThisMinute("unopened|"+host) {
		return
	}
	detail := ev.Dest + ", " + summarize(ev.Results)
	if ev.Remembered {
		detail += ", engines skipped (no path opened it lately)"
	}
	d.logOnly("unopened", host, detail)
	d.rememberUnopened(host, detail)
}

// Unopened is a site that no path could open, as the page shows it.
type Unopened struct {
	Host   string    `json:"host"`
	Time   time.Time `json:"time"` // the last time
	Detail string    `json:"detail"`
	Count  int       `json:"count"` // times since the service started, at most one a minute
}

const (
	unopenedMax = 40
	// unopenedDoubt is how far back a failed health check takes the entries
	// away again: when the connection itself stops answering nothing opens,
	// and the check that says so comes a minute or two after the first flows
	// failed.
	unopenedDoubt = 3 * time.Minute
)

// rememberUnopened keeps the sites that did not open where the page can show
// them. They stay out of the journal (a site that is down is no news, and
// there they buried the entries that are), and they used to be only in the
// log, which the apps do not show: a user whose site did not open could not
// tell whether AutoDPI had tried at all. In memory only, like the
// journal; not while the health checks fail, when it is not the site.
func (d *Daemon) rememberUnopened(host, detail string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.badAt.IsZero() && time.Since(d.badAt) < healthStale {
		return
	}
	if d.unopened == nil {
		d.unopened = map[string]*Unopened{}
	}
	u := d.unopened[host]
	if u == nil {
		if len(d.unopened) >= unopenedMax {
			oldest := ""
			for h, x := range d.unopened {
				if oldest == "" || x.Time.Before(d.unopened[oldest].Time) {
					oldest = h
				}
			}
			delete(d.unopened, oldest)
		}
		u = &Unopened{Host: host}
		d.unopened[host] = u
	}
	u.Time, u.Detail = time.Now(), detail
	u.Count++
}

// unopenedList is what the page gets: newest first.
func (d *Daemon) unopenedList() []Unopened {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]Unopened, 0, len(d.unopened))
	for _, u := range d.unopened {
		out = append(out, *u)
	}
	slices.SortFunc(out, func(a, b Unopened) int {
		if c := b.Time.Compare(a.Time); c != 0 {
			return c
		}
		return strings.Compare(a.Host, b.Host)
	})
	return out
}

// firstThisMinute reports whether key was not seen in the last minute, and
// marks it seen if so.
func (d *Daemon) firstThisMinute(key string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.flowSeen == nil {
		d.flowSeen = map[string]time.Time{}
	}
	recent := time.Since(d.flowSeen[key]) < time.Minute
	if !recent {
		d.flowSeen[key] = time.Now()
		if len(d.flowSeen) > 2000 {
			// Only entries from the last minute still dedupe anything; drop the rest,
			// and everything only if a minute really saw that many flows.
			for k, t := range d.flowSeen {
				if time.Since(t) >= time.Minute {
					delete(d.flowSeen, k)
				}
			}
			if len(d.flowSeen) > 2000 {
				d.flowSeen = map[string]time.Time{key: time.Now()}
			}
		}
	}
	return !recent
}

// summarize shortens per-attempt results ("read tcp a->b: connection reset by
// peer (63ms)") to "direct reset 63ms, tlsrec ok 101ms".
func summarize(results map[string]string) string {
	names := make([]string, 0, len(results))
	for n := range results {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool { // direct first, then the ladder order is unknown here: by name
		return names[i] == "direct" || (names[j] != "direct" && names[i] < names[j])
	})
	parts := make([]string, 0, len(names))
	for _, n := range names {
		r := results[n]
		kind := "error"
		switch {
		case strings.HasPrefix(r, "ok"):
			kind = "ok"
		case strings.Contains(r, "reset"), strings.Contains(r, "forcibly closed"), strings.Contains(r, "aborted"):
			kind = "reset"
		case strings.Contains(r, "timeout") || strings.Contains(r, "deadline"):
			kind = "timeout"
		case strings.Contains(r, "unreachable"), strings.Contains(r, "network is down"), strings.Contains(r, "no route to host"):
			kind = "unreachable" // this machine has no way there: not a server refusing
		case strings.Contains(r, "refused"):
			kind = "refused"
		case strings.Contains(r, "EOF"):
			kind = "closed"
		case strings.Contains(r, "non-TLS"):
			kind = "injected"
		}
		took := ""
		if i := strings.LastIndex(r, "("); i >= 0 && strings.HasSuffix(r, ")") {
			took = " " + r[i+1:len(r)-1]
		} else if kind == "ok" {
			took = strings.TrimPrefix(r, "ok")
		}
		parts = append(parts, n+" "+kind+took)
	}
	return strings.Join(parts, ", ")
}

func (d *Daemon) candidateLoop(ctx context.Context) {
	for {
		select {
		case c := <-d.cands:
			d.judge(ctx, c)
		case <-ctx.Done():
			return
		}
	}
}

const (
	// judgeEvery is how long the same site is left alone after it was judged.
	judgeEvery = 5 * time.Minute
	// strikeTTL is how long one Suspect verdict waits for its second.
	strikeTTL = time.Hour
	// healthEvery is the time between health checks while the capture is up:
	// each one is a DoH query plus three TLS handshakes, two of them through
	// sing-box.
	healthEvery = 30 * time.Second
	// verifyEvery is the time between checks of a capture that has not passed
	// one yet.
	verifyEvery = 5 * time.Second
	verifyFast  = 3 // ... for this many failed checks in a row
	// probeEvery is how often the active probe still runs while real traffic
	// through the capture shows it works (see watch).
	probeEvery = 5 * time.Minute
	// healthStale is how long a failed health check keeps validation off: a
	// little over one check period, since nothing re-checks sooner.
	healthStale = 90 * time.Second
	// maxJudged bounds the per-site memory.
	maxJudged = 2048
)

// judgment is what is remembered of one site (registrable domain) on one
// network between looks.
type judgment struct {
	at      time.Time // last look
	strikes int       // Suspect verdicts in a row
}

// judgeSlot arms the per-site wait and says whether site may be judged now.
func (d *Daemon) judgeSlot(id string, now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if j := d.judged[id]; j != nil && now.Sub(j.at) < judgeEvery {
		return false
	}
	if d.judged == nil {
		d.judged = map[string]*judgment{}
	}
	if len(d.judged) >= maxJudged && d.judged[id] == nil {
		pruneJudged(d.judged, now)
	}
	j := d.judged[id]
	if j == nil {
		j = &judgment{}
		d.judged[id] = j
	}
	if now.Sub(j.at) > strikeTTL {
		j.strikes = 0
	}
	j.at = now
	return true
}

// pruneJudged makes room in a full judged map without losing a pending second
// look: first the entries whose strikes have expired anyway, then those with
// no strike, and only if every site still waits on a strike, the oldest half.
func pruneJudged(m map[string]*judgment, now time.Time) {
	for k, j := range m {
		if now.Sub(j.at) > strikeTTL {
			delete(m, k)
		}
	}
	if len(m) < maxJudged {
		return
	}
	for k, j := range m {
		if j.strikes == 0 && now.Sub(j.at) >= judgeEvery {
			delete(m, k)
		}
	}
	if len(m) < maxJudged {
		return
	}
	ats := make([]time.Time, 0, len(m))
	for _, j := range m {
		ats = append(ats, j.at)
	}
	slices.SortFunc(ats, func(a, b time.Time) int { return a.Compare(b) })
	cut := ats[len(ats)/2]
	for k, j := range m {
		if j.at.Before(cut) {
			delete(m, k)
		}
	}
}

// strike records one more verdict for site and returns how many Suspect
// verdicts in a row it now has; any other verdict clears them.
func (d *Daemon) strike(id string, suspect bool) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	j := d.judged[id]
	if j == nil {
		return 0
	}
	if !suspect {
		j.strikes = 0
		return 0
	}
	j.strikes++
	return j.strikes
}

// judge is the one gate through which a connection that an engine had to repair
// can get its name onto the list: the network must be up and stable, the site
// not judged in the last judgeEvery, and the verdict comes from verdict.Check.
func (d *Daemon) judge(ctx context.Context, c candidate) {
	net := d.sys.network()
	if net.Key == "" || !net.Online {
		return
	}
	if _, listed := d.st.Match(net.Key, c.host); listed {
		return
	}
	site, ok := domain.Registrable(c.host)
	if !ok {
		return
	}
	// On an unstable network every failure looks like a block. Checked before
	// the wait is armed, so the host is judged once the network is back.
	if d.unstable() {
		d.logOnly("skipped", c.host, "health checks failing, not validating")
		return
	}
	id := net.Key + "|" + site
	if !d.judgeSlot(id, time.Now()) {
		return
	}
	v := d.sys.check(ctx, net.Key, c.host, []netip.Addr{c.ip}, false)
	if ctx.Err() != nil {
		return
	}
	d.logOnly("verdict", c.host, v.String())
	d.apply(net.Key, c.host, id, v, nil)
}

// apply is where a verdict changes the list. For a host that is not listed
// (judge) it decides whether to list it; for a listed entry being re-tested
// (retest != nil) whether it stays, moves to another engine or goes.
//
//	not listed  Blocked                 -> listed
//	            Suspect (first)         -> wait for a second look, 5 minutes on
//	            Suspect (second)        -> listed
//	            anything else           -> nothing (and the Suspect count resets)
//	listed      Clean                   -> removed on the second in a row
//	            Blocked, Suspect        -> kept; moves to an engine that works
//	            anything else           -> kept, the Clean count resets
func (d *Daemon) apply(key, host, id string, v verdict.Verdict, retest *store.Entry) {
	if retest != nil {
		d.applyRetest(key, *retest, v)
		return
	}
	switch v.Kind {
	case verdict.Blocked:
		d.strike(id, false)
		d.list(key, host, v.Engine)
	case verdict.Suspect:
		if n := d.strike(id, true); n >= 2 {
			d.logOnly("verdict", host, "blocked via "+v.Engine+" (silent twice, confirmed)")
			d.list(key, host, v.Engine)
		} else {
			d.logOnly("suspect", host, "direct attempts only timed out; listed if it happens again in "+judgeEvery.String()+" or more")
		}
	default:
		d.strike(id, false)
	}
}

// list adds a validated block to the network's list.
func (d *Daemon) list(key, host, engine string) {
	e := store.Entry{Domain: host, Host: host, Engine: engine, Source: store.SourceAuto}
	added, err := d.st.Add(key, e)
	if err != nil {
		// The network is unknown to the store: either the provisional key was
		// folded into the stable one meanwhile, or the capture has not touched
		// it yet. Either way the entry belongs to the network we are on.
		if cur := d.sys.network(); cur.Key != "" {
			if _, terr := d.st.Touch(cur.Key, cur.Label); terr == nil {
				added, err = d.st.Add(cur.Key, e)
			}
		}
	}
	switch {
	case err != nil:
		d.log.Error("list add", "host", host, "err", err)
	case added:
		d.note("listed", host, "engine "+engine)
	}
}

// check validates host on network key (the current one when it starts); a
// network change meanwhile turns the verdict into Unknown.
func (d *Daemon) check(ctx context.Context, key, host string, ips []netip.Addr, all bool) verdict.Verdict {
	v := *d.val
	v.Same = func() bool { return d.sys.network().Key == key }
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	return v.Check(cctx, host, ips, all)
}

func (d *Daemon) retestLoop(ctx context.Context) {
	timer := time.NewTimer(90 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			d.retestAll(ctx)
			timer.Reset(time.Duration(d.cfg.RetestHours) * time.Hour)
		case <-ctx.Done():
			return
		}
	}
}

func (d *Daemon) retestAll(ctx context.Context) {
	if !d.running() {
		return
	}
	key := d.sys.network().Key
	for _, e := range d.st.List(key) {
		if e.Source == store.SourceManual {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(d.retestGap):
		}
		if d.sys.network().Key != key {
			return // another network now: its probes say nothing about this list
		}
		if !d.running() {
			return // paused or released meanwhile: the engines may be down
		}
		d.retest(ctx, key, e)
	}
}

func (d *Daemon) retest(ctx context.Context, key string, e store.Entry) {
	// Probe the host that was seen blocked: a DPI that matches only that name
	// would let the bare domain through and the entry would flap.
	host := e.Host
	if host == "" {
		host = e.Domain
	}
	// Stop at the first engine that opens it: when the entry's own engine is the
	// first that works nothing changes, otherwise the entry moves to that one.
	// Trying every engine each round cost two extra handshakes per entry.
	v := d.sys.check(ctx, key, host, nil, false)
	if ctx.Err() != nil {
		return
	}
	d.apply(key, host, "", v, &e)
}

// applyRetest acts on a re-test verdict. The entry is read again under the
// store's lock, so a manual entry added or pinned while the probes ran is never
// touched, and a clean count never outlives a round that was not clean.
func (d *Daemon) applyRetest(key string, probed store.Entry, v verdict.Verdict) {
	now := time.Now()
	var note func()
	_, _, err := d.st.Edit(key, probed.Domain, func(cur *store.Entry) bool {
		if cur.Source == store.SourceManual {
			return false
		}
		switch v.Kind {
		case verdict.Clean:
			if cur.OK+1 >= 2 {
				note = func() { d.note("removed", probed.Domain, "real path works again") }
				return true
			}
			cur.OK, cur.Checked = cur.OK+1, now
		case verdict.Blocked, verdict.Suspect: // already listed: timeout-only still keeps the entry alive
			engine := cur.Engine
			if engine == "" {
				engine = d.eng()[0].Name
			}
			// Its engine stopped working: move to the one Check picked. One that
			// still opens the TLS 1.3 handshake moves only to an engine that opened
			// TLS 1.2 as well (verdict.Check): when every engine looked TLS 1.3
			// only this round (a TLS 1.2 probe timing out once), Check's pick is
			// no better, and moving would only swap engines back and forth.
			was := v.Engines[engine]
			switched := !strings.HasPrefix(was, "ok") && v.Engine != engine &&
				(!strings.HasPrefix(was, "tls1.3 only") || strings.HasPrefix(v.Engines[v.Engine], "ok"))
			cur.OK, cur.Checked = 0, now
			if cur.Engine == "" || switched {
				cur.Engine = v.Engine
			}
			switch {
			case switched && strings.HasPrefix(was, "tls1.3 only"):
				note = func() { d.note("engine", probed.Domain, engine+" opens it only with TLS 1.3, now "+v.Engine) }
			case switched:
				note = func() { d.note("engine", probed.Domain, engine+" no longer opens it, now "+v.Engine) }
			default:
				note = func() { d.logOnly("confirmed", probed.Domain, "engine "+engine) }
			}
		default:
			cur.OK, cur.Checked = 0, now
		}
		return false
	})
	if err != nil {
		d.log.Error("retest update", "domain", probed.Domain, "err", err)
	}
	if note != nil {
		note()
	}
}

var errNoNetwork = errors.New("no network identified yet")

// killStale ends helpers a previous daemon left behind (an orphaned sing-box
// would hold the TUN and our ports). Only this install's binaries are
// matched, and no other daemon is alive: the control socket was checked.
func killStale(b embedded.Bins, log *slog.Logger) {
	for _, path := range sysx.KillByPath(b.SingBox, b.Ciadpi) {
		log.Warn("killed leftover helper processes", "bin", path)
	}
}
