package netx

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// DefaultDoHServers are the resolvers used when none are configured. They are
// two addresses of the same service on purpose: either one answers for the
// other, so a stall at one address (seen live: 1.1.1.1 timing out briefly)
// does not take DNS down.
var DefaultDoHServers = []string{"1.1.1.1", "1.0.0.1"}

// DoH is a tiny DNS-over-HTTPS client. It speaks the wire format of RFC 8484,
// as sing-box does: Cloudflare's JSON dialect, which it used to speak, is
// refused by Quad9, Google and AdGuard, and with one of those as the only
// server the health check failed for good and the capture never engaged. It
// dials through the physical interface, so it keeps working while our TUN is up
// and never loops back into sing-box.
//
// Every request fails over per query: the servers are tried in order, each for
// at most Attempt, and the one that last answered goes first, so a stalled
// resolver costs one timeout and is then skipped until it recovers.
type DoH struct {
	Client  *http.Client
	Bases   []string      // https://1.1.1.1, https://1.0.0.1
	Attempt time.Duration // per-server limit, default 4s
	// Trace are the hosts PublicIP asks when none of Bases told it: the
	// trace page is Cloudflare's own, and resolvers of another service
	// (doh_servers) do not have it. Without an address the network could not
	// be told from another one behind the same kind of router, and what was
	// learned on it stayed with the router instead of the provider.
	Trace []string

	mu    sync.Mutex
	last  int                   // index into Bases of the server that answered last
	conns map[*dohConn]struct{} // every connection the transport has open
}

// dohConn is a connection of the DoH transport that Reset can close.
type dohConn struct {
	net.Conn
	d    *DoH
	once sync.Once
}

func (c *dohConn) Close() error {
	c.once.Do(func() {
		c.d.mu.Lock()
		delete(c.d.conns, c)
		c.d.mu.Unlock()
	})
	return c.Conn.Close()
}

// NewDoH returns a client over the default servers.
func NewDoH(d *Dialer) *DoH { return NewDoHServers(d, DefaultDoHServers) }

// NewDoHServers returns a client over the given resolver hosts or IPs
// (blanks and duplicates dropped; none given means the defaults).
func NewDoHServers(d *Dialer, servers []string) *DoH {
	doh := &DoH{conns: map[*dohConn]struct{}{}}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			c, err := d.DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			tc := &dohConn{Conn: c, d: doh}
			doh.mu.Lock()
			doh.conns[tc] = struct{}{}
			doh.mu.Unlock()
			return tc, nil
		},
		ForceAttemptHTTP2: true,
		// Each request is held to its caller's limit (each's wait); these
		// only catch what has none. At 5 s they cut off the health check's
		// longer waits on a slow line (a phone's hotspot answering in 6 s):
		// every request failed at 5 s, whatever it was given.
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		MaxIdleConns:          4,
		// Longer than the daemon's 30s health period, so a check reuses the
		// HTTP/2 connection instead of a new TLS handshake each time.
		IdleConnTimeout: 90 * time.Second,
		// A connection whose far end went away without a word (the link
		// dropped, the machine slept, a NAT forgot it) looks alive until
		// something is written to it, and HTTP/2 then waits on it instead of
		// opening a new one: every query failed for as long as the daemon
		// kept asking (measured: over 30 s). A ping after a while without a
		// frame, and 3 s for its reply, ends such a connection; and a lookup
		// that failed on every server closes the connections at once (each,
		// Reset). Not a short interval: the health check keeps the
		// connection in use, so a 5 s ping went out every few seconds for as
		// long as the service ran, and a phone sharing its line never got to
		// put its radio to sleep.
		HTTP2: &http.HTTP2Config{SendPingTimeout: 45 * time.Second, PingTimeout: 3 * time.Second},
	}
	var bases []string
	for _, s := range CleanServers(servers) {
		bases = append(bases, "https://"+HostForURL(s))
	}
	doh.Client = &http.Client{Transport: tr}
	doh.Bases = bases
	for _, s := range DefaultDoHServers {
		doh.Trace = append(doh.Trace, "https://"+HostForURL(s))
	}
	return doh
}

// Reset closes the connections, so the next query opens a new one. For the
// moment the network comes back, and for a lookup that failed on every
// server: what was open is dead, and nothing has said so yet.
//
// Closing only the idle ones is not enough. HTTP/2 counts a connection as in
// use until the query that just timed out has let go of it, which is a
// moment after that query returned, and with lookups coming one after another
// it is never idle at all: the dead connection was kept and every lookup
// failed until the ping gave up on it (measured: 8 lookups in a row, 32 s).
func (d *DoH) Reset() {
	if d == nil || d.Client == nil {
		return
	}
	d.mu.Lock()
	open := make([]*dohConn, 0, len(d.conns))
	for c := range d.conns {
		open = append(open, c)
	}
	d.mu.Unlock()
	for _, c := range open {
		_ = c.Close()
	}
	d.Client.CloseIdleConnections()
}

// HostForURL brackets an IPv6 literal for use as the host of a URL.
func HostForURL(s string) string {
	if a, err := netip.ParseAddr(s); err == nil && a.Is6() {
		return "[" + s + "]"
	}
	return s
}

// CleanServers trims, drops blanks and duplicates and falls back to
// DefaultDoHServers when nothing is left.
func CleanServers(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	if len(out) == 0 {
		return append([]string(nil), DefaultDoHServers...)
	}
	return out
}

// definitive marks an answer from a resolver that is final (NXDOMAIN, no
// records): asking another server would only repeat it, so it ends failover.
type definitive struct{ error }

func (e definitive) Unwrap() error { return e.error }

// answered marks a failure that came as a reply (an HTTP status, a DNS error
// code): the server is there and the connection to it works.
type answered struct{ error }

func (e answered) Unwrap() error { return e.error }

func (d *DoH) attempt() time.Duration {
	if d.Attempt > 0 {
		return d.Attempt
	}
	return 4 * time.Second
}

// each runs fn against the servers until one gives a final result, giving
// each server at most wait (0 means attempt). It returns every server's error
// when all fail.
func (d *DoH) each(ctx context.Context, wait time.Duration, fn func(ctx context.Context, base string) error) error {
	if wait <= 0 {
		wait = d.attempt()
	}
	n := len(d.Bases)
	if n == 0 {
		return errors.New("doh: no servers configured")
	}
	d.mu.Lock()
	first := d.last % n
	d.mu.Unlock()
	var errs []error
	silent := true // no server said anything at all
	for i := 0; i < n; i++ {
		idx := (first + i) % n
		actx, cancel := context.WithTimeout(ctx, wait)
		err := fn(actx, d.Bases[idx])
		cancel()
		if errors.As(err, new(answered)) {
			silent = false
		}
		var def definitive
		if err == nil || errors.As(err, &def) {
			d.mu.Lock()
			d.last = idx
			d.mu.Unlock()
			if def.error != nil {
				return def.error
			}
			return nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", strings.TrimPrefix(d.Bases[idx], "https://"), err))
		if ctx.Err() != nil { // the caller gave up; trying more is pointless
			break
		}
	}
	// Every server failed: if that was a connection gone dead without a
	// word, the next lookup must not be handed the same one. Not when it was
	// the caller that gave up: that says nothing about the connections, and
	// other lookups may be using them. And not when a server replied, with
	// whatever it was: its connection is alive.
	if ctx.Err() == nil && silent {
		d.Reset()
	}
	return errors.Join(errs...)
}

func (d *DoH) query(ctx context.Context, name string, typ dnsmessage.Type, wait time.Duration) ([]dnsmessage.Resource, error) {
	q, err := question(name, typ)
	if err != nil {
		return nil, err
	}
	var ans []dnsmessage.Resource
	err = d.each(ctx, wait, func(ctx context.Context, base string) error {
		var err error
		ans, err = d.queryOne(ctx, base, name, q)
		return err
	})
	return ans, err
}

// question is the query for name in the form the URL carries it. The ID is 0
// (RFC 8484, 4.1), so that the same question is the same URL.
func question(name string, typ dnsmessage.Type) (string, error) {
	n, err := dnsmessage.NewName(strings.TrimSuffix(name, ".") + ".")
	if err != nil {
		return "", fmt.Errorf("doh: %q: %w", name, err)
	}
	m := dnsmessage.Message{
		Header:    dnsmessage.Header{RecursionDesired: true},
		Questions: []dnsmessage.Question{{Name: n, Type: typ, Class: dnsmessage.ClassINET}},
	}
	b, err := m.Pack()
	if err != nil {
		return "", fmt.Errorf("doh: %q: %w", name, err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (d *DoH) queryOne(ctx context.Context, base, name, q string) ([]dnsmessage.Resource, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/dns-query?dns="+q, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/dns-message")
	resp, err := d.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, answered{fmt.Errorf("doh: HTTP %d", resp.StatusCode)}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10)) // a DNS message is no longer than that
	if err != nil {
		return nil, err
	}
	code, ans, err := answers(b)
	if err != nil {
		return nil, fmt.Errorf("doh: the reply is not a DNS answer: %w", err)
	}
	switch code {
	case dnsmessage.RCodeSuccess:
	case dnsmessage.RCodeNameError: // NXDOMAIN: the name does not exist, whoever is asked
		return nil, definitive{fmt.Errorf("doh: rcode %d for %s", code, name)}
	default: // SERVFAIL, REFUSED...: another resolver may do better
		return nil, answered{fmt.Errorf("doh: rcode %d for %s", code, name)}
	}
	return ans, nil
}

// answers reads what a lookup needs from a DNS message: the result code and
// the address and text records. Not the rest: one record that the parser does
// not take (a zone's mailbox name with a dot in it, which is allowed) would
// turn a plain "no such name" into a broken reply.
func answers(b []byte) (dnsmessage.RCode, []dnsmessage.Resource, error) {
	var p dnsmessage.Parser
	h, err := p.Start(b)
	if err != nil {
		return 0, nil, err
	}
	if !h.Response {
		return 0, nil, errors.New("not a response")
	}
	if err := p.SkipAllQuestions(); err != nil {
		return 0, nil, err
	}
	var out []dnsmessage.Resource
	for {
		rh, err := p.AnswerHeader()
		if errors.Is(err, dnsmessage.ErrSectionDone) {
			return h.RCode, out, nil
		}
		if err != nil {
			return 0, nil, err
		}
		if rh.Type != dnsmessage.TypeA && rh.Type != dnsmessage.TypeTXT {
			if err := p.SkipAnswer(); err != nil {
				return 0, nil, err
			}
			continue
		}
		r, err := p.Answer()
		if err != nil {
			return 0, nil, err
		}
		out = append(out, r)
	}
}

// LookupIPv4 returns the A records for name.
func (d *DoH) LookupIPv4(ctx context.Context, name string) ([]netip.Addr, error) {
	return d.LookupIPv4Within(ctx, name, 0)
}

// LookupIPv4Within is LookupIPv4 giving each server up to wait, for a caller
// that has seen the line answer slowly.
func (d *DoH) LookupIPv4Within(ctx context.Context, name string, wait time.Duration) ([]netip.Addr, error) {
	ans, err := d.query(ctx, name, dnsmessage.TypeA, wait)
	if err != nil {
		return nil, err
	}
	var out []netip.Addr
	for _, a := range ans {
		if r, ok := a.Body.(*dnsmessage.AResource); ok {
			out = append(out, netip.AddrFrom4(r.A))
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("doh: no A records for %s", name)
	}
	return out, nil
}

// LookupTXT returns the TXT records for name, the strings of each joined.
func (d *DoH) LookupTXT(ctx context.Context, name string) ([]string, error) {
	ans, err := d.query(ctx, name, dnsmessage.TypeTXT, 0)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, a := range ans {
		if r, ok := a.Body.(*dnsmessage.TXTResource); ok {
			out = append(out, strings.Join(r.TXT, ""))
		}
	}
	return out, nil
}

// PublicIP asks Cloudflare's trace endpoint which address the world sees.
func (d *DoH) PublicIP(ctx context.Context) (netip.Addr, error) {
	var ip netip.Addr
	err := d.each(ctx, 0, func(ctx context.Context, base string) error {
		var err error
		ip, err = d.publicIPOne(ctx, base)
		return err
	})
	if err == nil || ctx.Err() != nil {
		return ip, err
	}
	// None of the configured resolvers told: ask the hosts that have the
	// page (see Trace), those not asked already.
	for _, base := range d.Trace {
		if slices.Contains(d.Bases, base) {
			continue
		}
		actx, cancel := context.WithTimeout(ctx, d.attempt())
		got, terr := d.publicIPOne(actx, base)
		cancel()
		if terr == nil {
			return got, nil
		}
		err = errors.Join(err, fmt.Errorf("%s: %w", strings.TrimPrefix(base, "https://"), terr))
		if ctx.Err() != nil {
			break
		}
	}
	return ip, err
}

func (d *DoH) publicIPOne(ctx context.Context, base string) (netip.Addr, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/cdn-cgi/trace", nil)
	if err != nil {
		return netip.Addr{}, err
	}
	resp, err := d.Client.Do(req)
	if err != nil {
		return netip.Addr{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return netip.Addr{}, answered{fmt.Errorf("trace: HTTP %d", resp.StatusCode)}
	}
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "ip="); ok {
			return netip.ParseAddr(strings.TrimSpace(v))
		}
	}
	return netip.Addr{}, answered{errors.New("trace: no ip field")}
}
