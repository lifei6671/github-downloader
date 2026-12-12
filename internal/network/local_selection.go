package network

import (
	"context"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

const localKey = "network.local_preference.v1"

// LocalChoice is a session-scoped, expiring route. No addresses are restored
// across restarts: a matching interface name is not a network identity.
type LocalChoice struct {
	IP, Source, Level string
	Checked, Until    time.Time
	Samples           []time.Duration
}

func (c LocalChoice) Median() time.Duration {
	times := slices.Clone(c.Samples)
	if len(times) == 0 {
		return 0
	}
	slices.Sort(times)
	return (times[len(times)/2] + times[(len(times)-1)/2]) / 2
}

type LocalResult struct {
	Host, State    string
	Choice         LocalChoice
	TUN, DoHFailed bool
}

type localSelection struct {
	mu          sync.Mutex
	gen         uint64
	active      context.CancelFunc
	choices     map[string]LocalChoice
	trials      map[string]string
	fingerprint string
	last        time.Time
	since       time.Time
}

func (s *Service) localIP(host string) string {
	s.local.mu.Lock()
	defer s.local.mu.Unlock()
	if pick := s.local.choices[host]; time.Now().Before(pick.Until) {
		return pick.IP
	}
	return emptyString
}

func (s *Service) LocalChoices() map[string]LocalChoice {
	s.local.mu.Lock()
	defer s.local.mu.Unlock()
	out := maps.Clone(s.local.choices)
	for h, p := range out {
		if !time.Now().Before(p.Until) {
			delete(out, h)
			continue
		}
		p.Samples = slices.Clone(p.Samples)
		out[h] = p
	}
	return out
}

func (s *Service) invalidateLocal() {
	s.local.mu.Lock()
	defer s.local.mu.Unlock()
	s.local.reset()
}

func (l *localSelection) reset() {
	l.gen++
	if l.active != nil {
		l.active()
		l.active = nil
	}
	l.choices = nil
	l.trials = nil
	l.since = time.Now()
}

func (s *Service) ClearLocal(ctx context.Context, host string) error {
	l := &s.local
	l.mu.Lock()
	if host == emptyString {
		l.reset()
	} else {
		l.gen++
		if l.active != nil {
			l.active()
			l.active = nil
		}
		delete(l.choices, host)
		delete(l.trials, host)
	}
	err := s.Hosts.store.Put(ctx, localKey, l.choices)
	l.mu.Unlock()
	s.RefreshRoutes()
	return err
}

func localNetwork() string {
	interfaces, err := net.Interfaces()
	if err != nil {
		return emptyString
	}
	var keys []string
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, err := iface.Addrs()
		if err != nil {
			return emptyString
		}
		for _, a := range addresses {
			keys = append(keys, iface.Name+equalsSign+a.String())
		}
	}
	slices.Sort(keys)
	return strings.Join(keys, comma)
}

// CheckLocalNetwork runs on the desktop's worker tick while a selection
// is active. Compare wall time too, since monotonic clocks may pause on sleep.
func (s *Service) CheckLocalNetwork(ctx context.Context) error {
	l := &s.local
	l.mu.Lock()
	if l.active == nil && len(l.choices) == 0 {
		l.mu.Unlock()
		return nil
	}
	gen := l.gen
	l.mu.Unlock()
	key := localNetwork()
	l.mu.Lock()
	if l.gen != gen {
		l.mu.Unlock()
		return nil
	}
	now := time.Now().Round(0)
	changed := key == emptyString || key != l.fingerprint || now.Sub(l.last) > 12*time.Second || now.Before(l.last)
	l.last = now
	if changed {
		l.reset()
	} else {
		for h, p := range l.choices {
			if !now.Before(p.Until) {
				delete(l.choices, h)
				delete(l.trials, h)
				changed = true
			}
		}
	}
	var err error
	if changed {
		err = s.Hosts.store.Put(ctx, localKey, l.choices)
	}
	l.mu.Unlock()
	if changed {
		s.RefreshRoutes()
	}
	return err
}

// SelectLocal never changes an in-flight connection. A cancellation discards
// the whole batch, whereas the round deadline commits completed hosts only.
func (s *Service) SelectLocal(ctx context.Context, useAli bool, progress func(LocalResult)) error {
	if s.Hosts == nil || s.Hosts.store == nil || !s.MappingEnabled() {
		return errors.New(errMsgIPSelectionDisabled)
	}
	key := localNetwork()
	if key == emptyString {
		return errors.New(errMsgNoActiveNetwork)
	}
	l := &s.local
	l.mu.Lock()
	if l.active != nil {
		l.mu.Unlock()
		return errors.New(errMsgSelectionAlreadyRunning)
	}
	if l.fingerprint != emptyString && l.fingerprint != key {
		l.reset()
	}
	round, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	l.fingerprint = key
	l.last = time.Now().Round(0)
	l.gen++
	gen := l.gen
	l.active = cancel
	old := maps.Clone(l.choices)
	since := l.since
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		if gen == l.gen {
			l.active = nil
		}
		l.mu.Unlock()
	}()
	if !s.MappingEnabled() {
		return context.Canceled
	}
	observations := s.Observations()
	snapshot := s.Hosts.Snapshot()
	var doh *http.Client
	if useAli {
		doh = aliResolver()
		defer doh.CloseIdleConnections()
	}
	hosts := CandidateHosts()
	jobs := make(chan string, len(hosts))
	for _, host := range hosts {
		jobs <- host
	}
	close(jobs)
	results := make(chan trial, len(hosts))
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			for host := range jobs {
				if round.Err() != nil {
					return
				}
				results <- s.selectHost(round, host, snapshot, observations, since, old[host], doh)
			}
		})
	}
	go func() { wg.Wait(); close(results) }()
	pending := map[string]trial{}
	for r := range results {
		if r.State != emptyString {
			pending[r.Host] = r
			if progress != nil {
				progress(r.LocalResult)
			}
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if localNetwork() != key {
		l.mu.Lock()
		if l.gen == gen {
			l.reset()
		}
		l.mu.Unlock()
		s.RefreshRoutes()
		return context.Canceled
	}
	if !s.MappingEnabled() {
		return context.Canceled
	}
	l.mu.Lock()
	if gen != l.gen {
		l.mu.Unlock()
		return context.Canceled
	}
	next := map[string]LocalChoice{}
	wins := map[string]string{}
	for _, h := range hosts {
		p, win := pickChoice(l.choices[h], pending[h], l.trials[h], time.Now())
		if p.IP != emptyString {
			next[h] = p
		}
		if win != emptyString {
			wins[h] = win
		}
	}
	err := s.Hosts.store.Put(ctx, localKey, next)
	if err == nil {
		l.last = time.Now().Round(0)
		l.choices = next
		l.trials = wins
	}
	l.mu.Unlock()
	if err != nil {
		return err
	}
	s.RefreshRoutes()
	return round.Err()
}

type trial struct {
	LocalResult
	previous LocalChoice
	failed   bool
}

func pickChoice(old LocalChoice, r trial, lastWin string, now time.Time) (LocalChoice, string) {
	if r.Choice.IP == emptyString && !r.failed && r.State == emptyString && now.Before(old.Until) {
		return old, lastWin
	}
	if r.previous.IP != emptyString {
		old = r.previous
	}
	if !now.Before(old.Until) || r.failed {
		old = LocalChoice{}
	}
	best := r.Choice
	if !now.Before(best.Until) {
		return old, emptyString
	}
	if old.IP == emptyString || old.IP == best.IP {
		return best, emptyString
	}
	if best.Median()*5 > old.Median()*4 {
		return old, emptyString
	}
	if lastWin == best.IP {
		return best, emptyString
	}
	return old, best.IP
}

func mergeCandidates(all []localCandidate, c localCandidate) []localCandidate {
	addr, err := netip.ParseAddr(c.ip)
	if err != nil || addr.Zone() != emptyString || !publicIP(addr) {
		return all
	}
	c.ip = addr.Unmap().String()
	for i, v := range all {
		if v.ip != c.ip {
			continue
		}
		if !c.until.IsZero() && (v.until.IsZero() || c.until.Before(v.until)) {
			all[i] = c
		}
		return all
	}
	if len(all) < 8 {
		return append(all, c)
	}
	return all
}

func (s *Service) selectHost(ctx context.Context, host string, snap HostsSnapshot, obs []Observation, since time.Time, old LocalChoice, doh *http.Client) trial {
	r := trial{LocalResult: LocalResult{Host: host}}
	var all []localCandidate
	now := time.Now()
	if now.Before(old.Until) {
		all = mergeCandidates(all, localCandidate{old.IP, old.Source, old.Until})
	}
	if end := snap.ConfirmedAt.Add(2 * time.Hour); end.After(now) {
		for _, ip := range snap.Entries[host] {
			all = mergeCandidates(all, localCandidate{ip, textHelloGitHub, end})
		}
	}
	lookup, cancel := context.WithTimeout(ctx, 2*time.Second)
	addrs, lookupErr := s.lookup(lookup, lookupNetworkIP, host)
	cancel()
	if lookupErr != nil {
		addrs = nil
	}
	ttl := systemExpiry(host)
	for _, ip := range addrs {
		ip = ip.Unmap()
		if benchmarkRange.Contains(ip) {
			r.TUN = true
			continue
		}
		all = mergeCandidates(all, localCandidate{ip.String(), sourceSystemDNS, ttl[ip]})
	}
	if doh != nil {
		for _, typ := range []dnsmessage.Type{dnsmessage.TypeA, dnsmessage.TypeAAAA} {
			answers, err := s.lookupAli(ctx, doh, host, typ)
			if err != nil {
				r.DoHFailed = true
				break
			}
			for _, a := range answers {
				all = mergeCandidates(all, a)
			}
		}
	}
	if ctx.Err() != nil {
		return r
	}
	r.State = codeLocalNone
	if lookupErr != nil && len(all) == 0 {
		r.State = codeLocalFailed
	}
	// Prefer recent real successes over probes and de-prioritize failed routes.
	type history struct {
		last     time.Time
		samples  []time.Duration
		failures int
	}
	recent := map[string]history{}
	for _, o := range obs {
		if o.Host != host || o.Diagnostic || o.At.Before(since) || now.Sub(o.At) > 5*time.Minute || o.IP == emptyString {
			continue
		}
		h := recent[o.IP]
		if o.Error != emptyString {
			h.failures++
			h.samples = nil
		} else if o.Status >= 200 && o.Status < 300 && o.Duration > 0 {
			h.failures = 0
			latency := o.FirstByte
			if latency <= 0 {
				latency = o.Duration
			}
			h.last = o.At
			h.samples = append(h.samples, latency)
		}
		recent[o.IP] = h
	}
	slices.SortStableFunc(all, func(a, b localCandidate) int {
		x, y := recent[a.ip], recent[b.ip]
		if len(x.samples) > 0 && len(y.samples) == 0 {
			return -1
		}
		if len(y.samples) > 0 && len(x.samples) == 0 {
			return 1
		}
		return x.failures - y.failures
	})
	var bestBusiness bool
	for i, a := range all {
		if i >= 3 || ctx.Err() != nil {
			break
		}
		if !a.until.IsZero() && !time.Now().Before(a.until) {
			continue
		}
		h := recent[a.ip]
		business := len(h.samples) > 0
		if bestBusiness && !business {
			break
		}
		p := LocalChoice{IP: a.ip, Source: a.source, Until: a.until, Level: textHttps, Checked: time.Now()}
		if cap := p.Checked.Add(30 * time.Minute); p.Until.After(cap) {
			p.Until = cap
		}
		if business {
			p.Level = codeLocalBusiness
			p.Checked = h.last
			p.Samples = slices.Clone(h.samples)
		} else {
			latency, code, err := s.sampleLocal(ctx, host, a.ip)
			if ctx.Err() != nil {
				if r.Choice.IP == emptyString {
					r.State = emptyString
				}
				break
			}
			if err != nil {
				if errors.Is(err, ErrBudget) {
					r.State = codeLocalLimited
					break
				}
				if a.ip == old.IP {
					r.failed = true
				}
				if r.Choice.IP == emptyString {
					r.State = codeLocalFailed
				}
				continue
			}
			p.Checked = time.Now()
			if host == apiHost {
				r.State = codeLocalPending
				break
			}
			if code == 404 && (host == objectsHost || host == releaseAssetsHost) {
				p.Level = codeLocalCdn
			} else if code < 200 || code >= 400 {
				r.State = codeLocalFailed
				if code == 429 || code == 403 || code == 503 {
					r.State = codeLocalLimited
				}
				break
			}
			if latency <= 0 {
				continue
			}
			if a.ip == old.IP {
				p.Samples = slices.Clone(old.Samples)
			}
			p.Samples = append(p.Samples, latency)
		}
		if !p.Until.IsZero() && !time.Now().Before(p.Until) {
			continue
		}
		if len(p.Samples) > 3 {
			p.Samples = p.Samples[len(p.Samples)-3:]
		}
		if a.ip == old.IP {
			r.previous = p
		}
		if p.Until.IsZero() {
			if r.Choice.IP == emptyString {
				r.State = codeLocalUncached
				r.Choice = p
			}
			continue
		}
		if r.Choice.Until.IsZero() || p.Median() < r.Choice.Median() {
			r.Choice = p
			r.State = codeLocalVerified
			bestBusiness = business
		}
	}
	return r
}

// Probe exactly one public IP with the official service's Host, SNI and
// certificate policy. Never follow redirects or replay an attachment URL.
func (s *Service) sampleLocal(ctx context.Context, host, ip string) (time.Duration, int, error) {
	ctx, cancel := context.WithTimeout(Background(ctx), 3*time.Second)
	defer cancel()
	probe := &endpointProbe{pin: ip}
	start := time.Now()
	if host == apiHost {
		release, err := s.budget.acquire(ctx, host)
		if err != nil {
			return 0, 0, err
		}
		defer release()
		conn, err := s.connectProbe(ctx, transportTCP, host+httpsPortSuffix, true, probe)
		if err == nil {
			err = conn.Close()
		}
		return time.Since(start), 0, err
	}
	t := s.transport.Clone()
	t.DialTLSContext = func(_ context.Context, network, address string) (net.Conn, error) {
		return s.connectProbe(ctx, network, address, true, probe)
	}
	defer t.CloseIdleConnections()
	ctx = httptrace.WithClientTrace(ctx, probe.trace())
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, httpsPrefix+host+slash, nil)
	if err != nil {
		return 0, 0, err
	}
	req.Header.Set(headerUserAgent, userAgent)
	res, err := (budgetTransport{&s.budget, t}).RoundTrip(req)
	if err != nil {
		return 0, 0, err
	}
	if err := res.Body.Close(); err != nil {
		return 0, res.StatusCode, err
	}
	probe.mu.Lock()
	defer probe.mu.Unlock()
	if probe.measurement.TTFB <= 0 {
		// Fast local responses can arrive in the clock tick that wrote the
		// request. Never rank that zero as an instantaneous response.
		return time.Since(start), res.StatusCode, nil
	}
	return probe.measurement.TTFB, res.StatusCode, nil
}
