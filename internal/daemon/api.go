package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/Shuushi0/AutoDPI/internal/audit"
	"github.com/Shuushi0/AutoDPI/internal/domain"
	"github.com/Shuushi0/AutoDPI/internal/embedded"
	"github.com/Shuushi0/AutoDPI/internal/i18n"
	"github.com/Shuushi0/AutoDPI/internal/ipc"
	"github.com/Shuushi0/AutoDPI/internal/netid"
	"github.com/Shuushi0/AutoDPI/internal/observer"
	"github.com/Shuushi0/AutoDPI/internal/store"
	"github.com/Shuushi0/AutoDPI/internal/version"
)

type JournalEntry struct {
	Time    time.Time `json:"time"`
	Kind    string    `json:"kind"`
	Subject string    `json:"subject"`
	Detail  string    `json:"detail,omitempty"`
}

const journalMax = 300

// The journal (what `autodpi log` and the apps show) holds only repaired
// connections, changes of the blocked list and the service's own events
// (state, network, capture, DNS, pause and resume, maintenance). Everything
// else is logOnly; connections that simply work are not recorded anywhere.

// logOnly writes to the daemon log but not to the journal.
func (d *Daemon) logOnly(kind, subject, detail string) {
	d.log.Info(kind, "subject", subject, "detail", detail)
}

func (d *Daemon) note(kind, subject, detail string) {
	d.mu.Lock()
	d.journal = append(d.journal, JournalEntry{Time: time.Now(), Kind: kind, Subject: subject, Detail: detail})
	if len(d.journal) > journalMax {
		d.journal = d.journal[len(d.journal)-journalMax:]
	}
	d.mu.Unlock()
	d.log.Info(kind, "subject", subject, "detail", detail)
}

type Status struct {
	Version    string          `json:"version"`
	Build      string          `json:"build,omitempty"` // the commit this build was made from (version.Build)
	PID        int             `json:"pid"`
	State      string          `json:"state"`
	Detail     string          `json:"detail,omitempty"`
	Uptime     string          `json:"uptime"`
	SingBoxPID int             `json:"singbox_pid,omitempty"`
	Network    netid.Info      `json:"network"`
	Entries    int             `json:"entries"`
	Open       int             `json:"open"` // names currently open (direct-only) on this network; memory only
	Engines    []string        `json:"engines"`
	Observer   observer.Stats  `json:"observer"`
	Embedded   bool            `json:"embedded"`
	Update     *UpdateStatus   `json:"update,omitempty"`
	Findings   []audit.Finding `json:"findings,omitempty"` // the system audit's latest result
	// TrialLeft is the seconds a trial run (daemon --for) has left before it
	// stops by itself; the setup window counts it down.
	TrialLeft int `json:"trial_left,omitempty"`
	// Conflict names another DPI-bypass program that is running (GoodbyeDPI,
	// zapret): the apps show it in red with a button that stops it.
	Conflict string `json:"conflict,omitempty"`
}

type NetworkList struct {
	Key     string        `json:"key"`
	Label   string        `json:"label"`
	Current bool          `json:"current"`
	Entries []store.Entry `json:"entries"`
}

type ListResult struct {
	Networks []NetworkList `json:"networks"`
}

type TestResult struct {
	Host    string            `json:"host"`
	Verdict string            `json:"verdict"`
	Engine  string            `json:"engine,omitempty"`
	Direct  []string          `json:"direct"`
	Control string            `json:"control,omitempty"`
	Engines map[string]string `json:"engines,omitempty"`
	Order   []string          `json:"order,omitempty"` // the engines of Engines in ladder order
}

func (d *Daemon) status() Status { return d.statusIn(i18n.T) }

// statusIn is status with its texts in the asker's language (see worded): T
// is the request's, so the page and the apps read Turkish from a service
// whose own language, a root process's, is English.
func (d *Daemon) statusIn(T func(tr, en string) string) Status {
	d.mu.Lock()
	state, detail, pid, findings, health, engine, tool := d.state, d.detail, d.sbPID, d.findings, d.healthLine(T), d.engineLine(T), d.toolName
	if s, why := d.shownNow(T); s != "" {
		state, detail = s, why // "Try the states" on the settings page
	}
	d.mu.Unlock()
	detail = worded(detail, T("tr", "en") == "tr")
	net := d.sys.network()
	if net.Provisional {
		// A router seen before: its network is known already (store
		// aliases) while the AS lookup runs again; say which.
		if to := d.st.Resolve(net.Key); to != net.Key {
			for _, n := range d.st.Networks() {
				if n.Key == to && n.Label != "" {
					net.Label, net.Provisional = n.Label, false
				}
			}
		}
		if net.Provisional && net.Iface != "" && net.Gateway != "" {
			net.Label = fmt.Sprintf(T("%s, ağ geçidi %s", "%s via %s"), net.Iface, net.Gateway)
		}
	}
	var upd *UpdateStatus
	if d.upd != nil {
		u := d.upd.status()
		u.Error = worded(u.Error, T("tr", "en") == "tr")
		if u.Last != nil && u.Last.Error != "" {
			last := *u.Last // the record itself stays as it was written
			last.Error = worded(last.Error, T("tr", "en") == "tr")
			u.Last = &last
		}
		upd = &u
	}
	return Status{
		Version: Version, Build: version.Build(), PID: os.Getpid(), State: state, Detail: statusDetail(detail, []string{health, engine, d.configLine(T)}, findings),
		Uptime:     max(wallSince(d.started), 0).Round(time.Second).String(), // asleep counts: it is how long ago the service started
		SingBoxPID: pid, Network: net, Entries: len(d.st.List(net.Key)), Open: d.openCount(),
		Engines: d.engineNames(), Observer: d.obs.Stats(), Embedded: embedded.Embedded(),
		Update: upd, Findings: findings, TrialLeft: d.trialLeft(), Conflict: tool,
	}
}

// trialLeft is what is left of a limited run, in whole seconds (at least 1
// while it runs); 0 for a service that runs until it is stopped.
func (d *Daemon) trialLeft() int {
	if d.opt.MaxRuntime <= 0 {
		return 0
	}
	left := d.opt.MaxRuntime - max(wallSince(d.started), 0)
	return max(int((left+time.Second-1)/time.Second), 1)
}

// reply answers a control-socket request: handle, with its sentinel errors in
// the client's language.
func (d *Daemon) reply(ctx context.Context, r ipc.Request) (any, error) {
	out, err := d.handle(ctx, r)
	if errors.Is(err, errNoNetwork) {
		err = errors.New(r.T("ağ henüz belirlenmedi", "no network identified yet"))
	}
	return out, err
}

func (d *Daemon) handle(ctx context.Context, r ipc.Request) (any, error) {
	switch r.Cmd {
	case "status":
		return d.statusIn(r.T), nil

	case "list":
		cur := d.st.Resolve(d.sys.network().Key) // a known router's gateway key stands for its AS network
		var out ListResult
		for _, n := range d.st.Networks() {
			if !r.All && n.Key != cur {
				continue
			}
			out.Networks = append(out.Networks, NetworkList{Key: n.Key, Label: n.Label, Current: n.Key == cur, Entries: d.st.List(n.Key)})
		}
		sort.SliceStable(out.Networks, func(i, j int) bool { return out.Networks[i].Current && !out.Networks[j].Current })
		return out, nil

	case "open-reset":
		return d.openReset()

	case "networks":
		return d.st.Networks(), nil

	case "add":
		host, ok := domain.Normalize(r.Domain)
		if !ok {
			return nil, fmt.Errorf(r.T("geçersiz alan adı %q", "invalid domain %q"), r.Domain)
		}
		if r.Engine != "" && !d.hasEngine(r.Engine) {
			return nil, fmt.Errorf(r.T("bilinmeyen motor %q (servisin motorları: %v)", "unknown engine %q (have %v)"), r.Engine, d.engineNames())
		}
		net := d.sys.network()
		if net.Key == "" {
			return nil, errNoNetwork
		}
		if _, err := d.st.Touch(net.Key, net.Label); err != nil {
			return nil, err
		}
		added, err := d.st.Add(net.Key, store.Entry{Domain: host, Engine: r.Engine, Source: store.SourceManual})
		if err != nil {
			return nil, err
		}
		if added {
			d.note("listed", host, "manual")
		}
		return map[string]any{"added": added, "domain": host, "network": net.Key}, nil

	case "remove":
		net := d.sys.network()
		removed, err := d.st.Remove(net.Key, r.Domain)
		if err != nil {
			return nil, err
		}
		if !removed {
			return nil, fmt.Errorf(r.T("%q bu ağın listesinde bir kayıt değil (bir sonek kaydı tam adıyla çıkarılır)", "%q is not an entry of this network (suffix entries must be removed by their exact name)"), r.Domain)
		}
		d.note("removed", r.Domain, "manual")
		return map[string]any{"removed": true}, nil

	case "test":
		host, ok := domain.Normalize(r.Host)
		if !ok {
			return nil, fmt.Errorf(r.T("geçersiz host %q", "invalid host %q"), r.Host)
		}
		started := time.Now()
		v := d.sys.check(ctx, d.sys.network().Key, host, nil, r.All)
		res := TestResult{Host: host, Verdict: v.Kind.String(), Engine: v.Engine, Engines: v.Engines}
		if out, ok := res.Engines["tlsspoof"]; ok && !strings.HasPrefix(out, "ok") {
			if why := d.spoofReason(started); why != "" {
				res.Engines["tlsspoof"] = out + r.T(" (sahte paket gönderilemedi: ", " (the decoy was not sent: ") + why + ")"
			}
		}
		for _, p := range v.Direct {
			res.Direct = append(res.Direct, p.String())
		}
		if v.Control.Took > 0 {
			res.Control = v.Control.String()
		}
		for _, name := range d.engineNames() {
			if _, ok := v.Engines[name]; ok {
				res.Order = append(res.Order, name)
			}
		}
		return res, nil

	case "pause", "resume":
		if err := d.st.SetPaused(r.Cmd == "pause"); err != nil {
			return nil, err
		}
		d.note(r.Cmd, "", "")
		d.kickReconcile()
		d.kickPause()
		return map[string]any{"paused": r.Cmd == "pause"}, nil

	case "maint":
		return d.maint(r)

	case "update":
		if d.upd == nil {
			return nil, errors.New(r.T("servis henüz başlıyor", "the service is still starting"))
		}
		return d.upd.request(ctx, r)

	case "unopened":
		l := d.unopenedList()
		for i := range l {
			l[i].Detail = worded(l[i].Detail, r.T("tr", "en") == "tr")
		}
		return l, nil

	case "log":
		n := r.N
		if n <= 0 {
			n = 50
		}
		n = min(n, journalMax) // asking for more than is kept gets all of it
		d.mu.Lock()
		defer d.mu.Unlock()
		j := d.journal
		if len(j) > n {
			j = j[len(j)-n:]
		}
		// A copy, in the asker's language (see worded): the journal itself
		// keeps the text as it was written.
		out := append([]JournalEntry(nil), j...)
		for i := range out {
			out[i].Detail = worded(out[i].Detail, r.T("tr", "en") == "tr")
		}
		return out, nil
	}
	return nil, fmt.Errorf(r.T("bilinmeyen komut %q", "unknown command %q"), r.Cmd)
}

func (d *Daemon) hasEngine(name string) bool {
	for _, e := range d.eng() {
		if e.Name == name {
			return true
		}
	}
	return false
}
