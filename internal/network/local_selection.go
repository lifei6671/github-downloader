package network

import (
	"cmp"
	"context"
	"crypto/tls"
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
)

const localKey = "network.local_preference.v1"

// LocalChoice is a session-scoped, expiring route. No addresses are restored
// across restarts: a matching interface name is not a network identity.
type LocalChoice struct {
	IP, Source, Level string
	Sources           []string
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
	Host, State, Reason string
	Status              int
	Choice              LocalChoice
	TUN, DoHFailed      bool
	Verified            []LocalChoice
	Lookups             []DoHLookup
	Checks              []LocalCheck
}

// LocalCheck counts outcomes without keeping rejected or untested addresses.
type LocalCheck struct {
	Family, Reason string
	Status, Count  int
}

// DoHLookup reports one DNS query without retaining unverified IPs.
type DoHLookup struct {
	Provider, Family, Reason string
	Duration                 time.Duration
	Status, Answers          int
}

type localSelection struct {
	mu            sync.Mutex
	gen           uint64
	active        context.CancelFunc
	choices       map[string]LocalChoice
	verifiedUntil time.Time
	trials        map[string]string
	fingerprint   string
	last          time.Time
	nextStart     time.Time
	since         time.Time
}

func (s *Service) localIP(host string) string {
	s.local.mu.Lock()
	defer s.local.mu.Unlock()
	if pick := s.local.choices[host]; time.Now().Before(pick.Until) {
		return pick.IP
	}
	return emptyString
}

// LocalChoices returns live preferred routes. An empty snapshot can still
// have verified alternatives. A nil snapshot revokes the entire selection.
func (s *Service) LocalChoices() map[string]LocalChoice {
	s.local.mu.Lock()
	defer s.local.mu.Unlock()
	now := time.Now()
	out := maps.Clone(s.local.choices)
	for h, p := range out {
		if !now.Before(p.Until) {
			delete(out, h)
			continue
		}
		p.Samples = slices.Clone(p.Samples)
		p.Sources = slices.Clone(p.Sources)
		out[h] = p
	}
	if len(out) == 0 && !now.Before(s.local.verifiedUntil) {
		return nil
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
	l.verifiedUntil = time.Time{}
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

func localNetwork() (string, bool) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return emptyString, false
	}
	var ipv6 bool
	var keys []string
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, err := iface.Addrs()
		if err != nil {
			return emptyString, false
		}
		for _, a := range addresses {
			if addr, ok := a.(*net.IPNet); ok {
				ip, _ := netip.AddrFromSlice(addr.IP)
				if ip.Unmap().Is6() && publicIP(ip) {
					ipv6 = true
				}
			}
			keys = append(keys, iface.Name+equalsSign+a.String())
		}
	}
	slices.Sort(keys)
	return strings.Join(keys, comma), ipv6
}

// CheckLocalNetwork runs on the desktop's worker tick while a selection
// is active. Compare wall time too, since monotonic clocks may pause on sleep.
func (s *Service) CheckLocalNetwork(ctx context.Context) error {
	l := &s.local
	l.mu.Lock()
	if l.active == nil && len(l.choices) == 0 && !time.Now().Before(l.verifiedUntil) {
		l.mu.Unlock()
		return nil
	}
	gen := l.gen
	l.mu.Unlock()
	key, _ := localNetwork()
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

// ErrSelectionCooldown applies only to manual IP selection within this session.
var ErrSelectionCooldown = errors.New("IP selection started less than 30 seconds ago")

// NextSelectionStart returns the earliest start time for the next round.
func (s *Service) NextSelectionStart() time.Time {
	s.local.mu.Lock()
	defer s.local.mu.Unlock()
	return s.local.nextStart
}

// SelectLocal never changes an in-flight connection. A cancellation discards
// the whole batch, whereas the round deadline commits completed hosts only.
func (s *Service) SelectLocal(ctx context.Context, selected DoHSelection, progress func(LocalResult)) error {
	if s.Hosts == nil || s.Hosts.store == nil || !s.MappingEnabled() {
		return errors.New(errMsgIPSelectionDisabled)
	}
	key, ipv6 := localNetwork()
	if key == emptyString {
		return errors.New(errMsgNoActiveNetwork)
	}
	l := &s.local
	l.mu.Lock()
	if l.active != nil {
		l.mu.Unlock()
		return errors.New(errMsgSelectionAlreadyRunning)
	}
	if err := ctx.Err(); err != nil {
		l.mu.Unlock()
		return err
	}
	now := time.Now()
	if now.Before(l.nextStart) {
		l.mu.Unlock()
		return ErrSelectionCooldown
	}
	l.nextStart = now.Add(30 * time.Second)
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
	var doh []*dohResolver
	for i, name := range DoHProviders() {
		if !selected[i] {
			continue
		}
		p := providers[name]
		client := p.newClient()
		defer client.CloseIdleConnections()
		doh = append(doh, &dohResolver{p, client})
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
				results <- s.selectHost(round, host, snapshot, observations, since, old[host], doh, ipv6)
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
	if current, _ := localNetwork(); current != key {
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
	// Keep monitoring network changes while the UI can offer a verified
	// alternative, even if the preferred route has a shorter TTL.
	var verifiedUntil time.Time
	for _, h := range hosts {
		for _, candidate := range pending[h].Verified {
			if candidate.Until.After(verifiedUntil) {
				verifiedUntil = candidate.Until
			}
		}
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
		l.verifiedUntil = verifiedUntil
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

func (c localCandidate) is6() bool { return strings.Contains(c.ip, ":") }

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
	// Reserve one slot for the other family even when the first source filled the list.
	if !slices.ContainsFunc(all, func(v localCandidate) bool { return v.is6() == c.is6() }) {
		all[len(all)-1] = c
	}
	return all
}

func (s *Service) selectHost(ctx context.Context, host string, snap HostsSnapshot, obs []Observation, since time.Time, old LocalChoice, doh []*dohResolver, ipv6 bool) trial {
	r := trial{LocalResult: LocalResult{Host: host}}
	var all []localCandidate
	sources := make(map[string][]string)
	var pending [2]int
	familyIndex := func(c localCandidate) int {
		if c.is6() {
			return 1
		}
		return 0
	}
	now := time.Now()
	add := func(c localCandidate) {
		if !ipv6 && c.is6() || !c.until.IsZero() && !time.Now().Before(c.until) {
			return
		}
		all = mergeCandidates(all, c)
		if !slices.Contains(sources[c.ip], c.source) {
			sources[c.ip] = append(sources[c.ip], c.source)
		}
	}
	if now.Before(old.Until) && (ipv6 || !strings.Contains(old.IP, ":")) {
		// A cached address is not evidence of a fresh reply from its provider.
		all = mergeCandidates(all, localCandidate{old.IP, old.Source, old.Until})
	}
	if end := snap.ConfirmedAt.Add(2 * time.Hour); end.After(now) {
		for _, ip := range snap.Entries[host] {
			add(localCandidate{ip, textHelloGitHub, end})
		}
	}
	lookup, cancel := context.WithTimeout(ctx, 2*time.Second)
	family := lookupNetworkIP
	if !ipv6 {
		family = "ip4"
	}
	addrs, lookupErr := s.lookup(lookup, family, host)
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
		add(localCandidate{ip.String(), sourceSystemDNS, ttl[ip]})
	}
	// Query only opted-in providers. Merge in stable order so a fast server
	// with many records cannot fill every candidate slot.
	results := s.queryFamilies(ctx, host, doh, ipv6)
	maxAnswers := 0
	for _, result := range results {
		r.DoHFailed = r.DoHFailed || result.lookup.Reason != ""
		r.Lookups = append(r.Lookups, result.lookup)
		maxAnswers = max(maxAnswers, len(result.answers))
	}
	for i := range maxAnswers {
		for _, result := range results {
			if i < len(result.answers) {
				add(result.answers[i])
			}
		}
	}
	if ctx.Err() != nil {
		return r
	}
	r.State = codeLocalNone
	if lookupErr != nil && len(all) == 0 {
		r.State = codeLocalFailed
		r.Reason = "local_dns_failed"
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
		// A system answer without a TTL cannot become a saved choice.
		if a.until.IsZero() != b.until.IsZero() {
			if a.until.IsZero() {
				return 1
			}
			return -1
		}
		return x.failures - y.failures
	})
	// Within the three-probe budget, try both families before a second
	// address of the same family. Recent business successes still win.
	if ipv6 && len(all) > 1 {
		for i := 1; i < len(all); i++ {
			if all[i].is6() != all[0].is6() {
				other := all[i]
				copy(all[2:i+1], all[1:i])
				all[1] = other
				break
			}
		}
	}
	for _, c := range all {
		pending[familyIndex(c)]++
	}
	record := func(f int, reason string, status, count int) {
		family := [2]string{"IPv4", "IPv6"}[f]
		pending[f] -= count
		for i, c := range r.Checks {
			if c.Family == family && c.Reason == reason && c.Status == status {
				r.Checks[i].Count += count
				return
			}
		}
		r.Checks = append(r.Checks, LocalCheck{family, reason, status, count})
	}
	var bestBusiness bool
	var tried [2]bool
	attempts := 0
	for _, a := range all {
		if attempts >= 3 || ctx.Err() != nil {
			break
		}
		if !a.until.IsZero() && !time.Now().Before(a.until) {
			continue
		}
		h := recent[a.ip]
		business := len(h.samples) > 0
		f := familyIndex(a)
		if !business && tried[f] && (bestBusiness || host == apiHost && r.State == codeLocalPending) {
			continue
		}
		tried[f] = true
		attempts++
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
				if code == http.StatusForbidden && errors.Is(err, errLocalRateLimit) {
					r.State, r.Status, r.Reason = codeLocalLimited, code, "local_rate"
					record(f, r.Reason, code, 1)
					break
				}
				if errors.Is(err, ErrBudget) {
					r.State = codeLocalLimited
					r.Reason = "local_cooldown"
					break
				}
				if a.ip == old.IP {
					r.failed = true
				}
				record(f, localFailure(err), 0, 1)
				if r.Choice.IP == emptyString && r.State != codeLocalPending {
					r.State = codeLocalFailed
					r.Reason = localFailure(err)
				}
				continue
			}
			p.Checked = time.Now()
			if host == apiHost {
				record(f, codeLocalPending, 0, 1)
				if r.Choice.IP == "" {
					r.Reason = emptyString
					r.State = codeLocalPending
				}
				continue
			}
			if code == 404 && (host == objectsHost || host == releaseAssetsHost) {
				p.Level = codeLocalCdn
			} else if code < 200 || code >= 400 {
				r.State = codeLocalFailed
				r.Reason, r.Status = localHTTPReason(code), code
				record(f, r.Reason, code, 1)
				if code == 429 || code == 403 || code == 503 {
					r.State = codeLocalLimited
				} else if a.ip == old.IP {
					r.failed = true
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
		p.Sources = sources[p.IP]
		if len(p.Sources) == 0 && p.IP == old.IP {
			p.Sources = old.Sources
		}
		if a.ip == old.IP {
			r.previous = p
		}
		if p.Until.IsZero() {
			record(f, codeLocalUncached, 0, 1)
			if r.Choice.IP == emptyString {
				r.Reason = emptyString
				r.State = codeLocalUncached
			}
			continue
		}
		r.Verified = append(r.Verified, p)
		record(f, codeLocalVerified, 0, 1)
		if r.Choice.Until.IsZero() || business && !bestBusiness || business == bestBusiness && p.Median() < r.Choice.Median() {
			r.Choice = p
			r.Reason = emptyString
			r.State = codeLocalVerified
			bestBusiness = business
		}
	}
	for f, count := range pending {
		if count > 0 {
			record(f, "local_untested", 0, count)
		}
	}
	slices.SortStableFunc(r.Verified, func(a, b LocalChoice) int {
		return cmp.Compare(a.Median(), b.Median())
	})
	return r
}

func localHTTPReason(code int) string {
	switch code {
	case 403:
		return "local_forbidden"
	case 429:
		return "local_rate"
	case 503:
		return "local_unavailable"
	default:
		return "local_http"
	}
}

func localFailure(err error) string {
	var timeout net.Error
	var cert *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	switch {
	case errors.As(err, &timeout) && timeout.Timeout():
		return "local_timeout"
	case errors.As(err, &cert), errors.As(err, &record):
		return "local_tls"
	default:
		return "local_connect"
	}
}

var errLocalRateLimit = errors.New("probe rate limited")

// Probe exactly one public IP with the official service's Host, SNI and
// certificate policy. Never follow redirects or replay an attachment URL.
func (s *Service) sampleLocal(ctx context.Context, host, ip string) (time.Duration, int, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	probe := &endpointProbe{pin: ip}
	start := time.Now()
	if host == apiHost {
		release, err := s.budget.acquire(ctx, host)
		if err != nil {
			return 0, 0, err
		}
		defer release()
		if err := s.budget.take(ctx, host, time.Now()); err != nil {
			return 0, 0, err
		}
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
	if res.StatusCode == http.StatusForbidden && (res.Header.Get(headerRetryAfter) != "" || res.Header.Get(headerXRateLimitRemaining) == zeroText) {
		return 0, res.StatusCode, errLocalRateLimit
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
