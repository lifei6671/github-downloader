package network

import (
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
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

// LocalChoice keeps the original expiry. A system answer without a DNS
// lease can be verified for this session, but never restored from disk.
type LocalChoice struct {
	IP, Source, Level string
	Sources           []string
	Checked, Until    time.Time
	Samples           []time.Duration
	sessionOnly       bool
}

func (c LocalChoice) Median() time.Duration {
	times := slices.Clone(c.Samples)
	if len(times) == emptyCount {
		return noLatency
	}
	slices.Sort(times)
	return (times[len(times)/medianDivisor] + times[(len(times)-lastIndexOffset)/medianDivisor]) / medianDivisor
}

type LocalResult struct {
	Host, State    string
	Reason         LocalReason
	Status         int
	Choice         LocalChoice
	TUN, DoHFailed bool
	Verified       []LocalChoice
	Lookups        []DoHLookup
	Checks         []LocalCheck
}

// LocalCheck counts outcomes without keeping rejected or untested addresses.
type LocalCheck struct {
	Family        AddressFamily
	Reason        LocalReason
	Status, Count int
}

// DoHLookup reports one DNS query without retaining unverified IPs.
type DoHLookup struct {
	Provider        string
	Family          AddressFamily
	Reason          LocalReason
	Duration        time.Duration
	Status, Answers int
}

type localSelection struct {
	mu            sync.Mutex
	gen           uint64
	active        context.CancelFunc
	choices       map[string]LocalChoice
	alternates    map[string][]LocalChoice
	failures      map[string]ipFailure
	marketSlow    map[string]time.Time
	dirty         bool
	refreshAt     time.Time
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
	if len(out) == emptyCount && !now.Before(s.local.verifiedUntil) {
		return nil
	}
	return out
}

func (s *Service) invalidateLocal() {
	s.dns.clear(emptyString)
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
	l.fingerprint = emptyString
	l.alternates = nil
	l.failures = nil
	l.marketSlow = nil
	l.refreshAt = time.Time{}
	l.dirty = true
	l.verifiedUntil = time.Time{}
	l.trials = nil
	l.since = time.Now()
}

func (s *Service) ClearLocal(ctx context.Context, host string) error {
	s.dns.clear(host)
	l := &s.local
	l.mu.Lock()
	if host == emptyString {
		l.reset()
		l.refreshAt = time.Now().Add(probeLifetimeMinutes * time.Minute)
	} else {
		l.gen++
		if l.active != nil {
			l.active()
			l.active = nil
		}
		delete(l.choices, host)
		delete(l.alternates, host)
		delete(l.trials, host)
		for id := range l.failures {
			if strings.HasPrefix(id, host+slash) {
				delete(l.failures, id)
			}
		}
	}
	err := s.saveLocal(ctx, l.choices, l.alternates)
	l.mu.Unlock()
	s.RefreshRoutes()
	return err
}

func (s *Service) networkIdentity() (string, bool) {
	if s.boundKey != emptyString {
		return s.boundKey, true
	}
	return localNetwork()
}

func localNetwork() (string, bool) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return emptyString, false
	}
	var ipv6 bool
	var keys []string
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == noFlags || iface.Flags&net.FlagLoopback != noFlags {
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
	if len(keys) == emptyCount {
		return emptyString, false
	}
	slices.Sort(keys)
	digest := sha256.Sum256([]byte(strings.Join(keys, comma)))
	return hex.EncodeToString(digest[:]), ipv6
}

// CheckLocalNetwork also invalidates system answers with IP selection off.
// Compare wall time too, since monotonic clocks may pause on sleep.
func (s *Service) CheckLocalNetwork(ctx context.Context) error {
	l := &s.local
	l.mu.Lock()
	gen := l.gen
	l.mu.Unlock()
	key, _ := s.networkIdentity()
	l.mu.Lock()
	if l.gen != gen {
		l.mu.Unlock()
		return nil
	}
	now := time.Now().Round(stripMonotonic)
	networkChanged := l.fingerprint != emptyString && (key != l.fingerprint || now.Sub(l.last) > fingerprintSeconds*time.Second || now.Before(l.last))
	changed := networkChanged
	if changed {
		l.reset()
		s.dns.clear(emptyString)
	} else {
		for h, p := range l.choices {
			if !now.Before(p.Until) {
				l.promote(h, now)
				l.refreshAt = time.Time{}
				changed = true
			}
		}
	}
	l.fingerprint, l.last = key, now
	var err error
	if (changed || l.dirty) && s.Hosts != nil && s.Hosts.store != nil {
		err = s.saveLocal(ctx, l.choices, l.alternates)
	}
	l.mu.Unlock()
	if networkChanged {
		s.mu.Lock()
		s.exitVersion++
		s.resetRelayHealthLocked()
		s.mu.Unlock()
		s.relayTransport.CloseIdleConnections()
	}
	if changed {
		s.RefreshRoutes()
	}
	return err
}

// ErrSelectionCooldown bounds both manual and background selection.
var ErrSelectionCooldown = errors.New(errMsgSelectionCooldown)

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
	key, ipv6 := s.networkIdentity()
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
	l.nextStart = now.Add(selectionCooldownSeconds * time.Second)
	if key == emptyString {
		l.mu.Unlock()
		return errors.New(errMsgNoActiveNetwork)
	}
	if l.fingerprint != emptyString && l.fingerprint != key {
		l.reset()
		s.dns.clear(emptyString)
	}
	l.refreshAt = now.Add(probeLifetimeMinutes * time.Minute)
	round, cancel := context.WithTimeout(ctx, selectionTimeoutSeconds*time.Second)
	defer cancel()
	l.fingerprint = key
	l.last = time.Now().Round(stripMonotonic)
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
		client := s.dohClient(p)
		defer client.CloseIdleConnections()
		doh = append(doh, &dohResolver{p, client})
	}
	hosts := CandidateHosts()
	jobs := make(chan string, len(hosts))
	for _, host := range hosts {
		jobs <- host
	}
	close(jobs)
	// Resolve the next hosts while HTTPS probes are in flight. Waiting for
	// slow resolvers must not keep both probe workers idle between hosts.
	type resolvedHost struct {
		host    string
		answers []dohResult
	}
	resolved := make(chan resolvedHost, len(hosts))
	var lookups sync.WaitGroup
	for range selectionRounds {
		lookups.Go(func() {
			for host := range jobs {
				if round.Err() != nil {
					return
				}
				resolved <- resolvedHost{host, s.queryFamilies(round, host, doh, ipv6)}
			}
		})
	}
	go func() { lookups.Wait(); close(resolved) }()
	results := make(chan trial, len(hosts))
	var wg sync.WaitGroup
	for range selectionRounds {
		wg.Go(func() {
			for job := range resolved {
				if round.Err() != nil {
					continue
				}
				results <- s.selectHost(round, job.host, snapshot, observations, since, old[job.host], job.answers, ipv6)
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
	if current, _ := s.networkIdentity(); current != key {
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
	alternates := make(map[string][]LocalChoice)
	for _, h := range hosts {
		r := pending[h]
		now := time.Now()
		blocked := func(c LocalChoice) bool {
			return !now.Before(c.Until) || now.Before(l.failures[h+slash+c.IP].until)
		}
		if blocked(r.previous) {
			r.previous = LocalChoice{}
		}
		if blocked(r.Choice) {
			r.Choice = LocalChoice{}
			for _, candidate := range r.Verified {
				if !blocked(candidate) {
					r.Choice = candidate
					break
				}
			}
		}
		p, win := pickChoice(l.choices[h], r, l.trials[h], now)
		backups := r.Verified
		if (r.State == emptyString || r.State == codeLocalPending) && !r.failed {
			backups = l.alternates[h]
		}
		for _, candidate := range backups {
			if blocked(candidate) {
				continue
			}
			if candidate.Until.After(verifiedUntil) {
				verifiedUntil = candidate.Until
			}
			if candidate.IP != p.IP && len(alternates[h]) < maxProbeAttempts-singleItem {
				alternates[h] = append(alternates[h], candidate)
			}
		}
		if p.IP != emptyString {
			next[h] = p
		}
		if win != emptyString {
			wins[h] = win
			// A short-lived challenger needs its second comparison before
			// the normal half-hour round. The existing start limit still applies.
			if r.Choice.sessionOnly && l.nextStart.Before(l.refreshAt) {
				l.refreshAt = l.nextStart
			}
		}
	}
	err := s.saveLocal(ctx, next, alternates)
	if (err != nil || round.Err() != nil || len(next) == emptyCount) && !l.refreshAt.IsZero() {
		l.refreshAt = time.Now().Add(localRetryDelay)
	}
	if err == nil {
		l.last = time.Now().Round(stripMonotonic)
		l.choices = next
		l.alternates = alternates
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
	if best.Median()*switchDenominator > old.Median()*switchNumerator {
		return old, emptyString
	}
	if lastWin == best.IP {
		return best, emptyString
	}
	return old, best.IP
}

func (c localCandidate) is6() bool { return strings.Contains(c.ip, colon) }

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
	if len(all) < maxCandidates {
		return append(all, c)
	}
	// Reserve one slot for the other family even when the first source filled the list.
	if !slices.ContainsFunc(all, func(v localCandidate) bool { return v.is6() == c.is6() }) {
		all[len(all)-lastIndexOffset] = c
	}
	return all
}

func (s *Service) selectHost(ctx context.Context, host string, snap HostsSnapshot, obs []Observation, since time.Time, old LocalChoice, results []dohResult, ipv6 bool) trial {
	r := trial{LocalResult: LocalResult{Host: host}}
	var all []localCandidate
	sources := make(map[string][]string)
	var pending [addressFamilyCount]int
	familyIndex := func(c localCandidate) int {
		if c.is6() {
			return ipv6Index
		}
		return ipv4Index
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
	if !old.sessionOnly && now.Before(old.Until) && (ipv6 || !strings.Contains(old.IP, colon)) {
		// A cached address is not evidence of a fresh reply from its provider.
		all = mergeCandidates(all, localCandidate{ip: old.IP, source: old.Source})
	}
	if end := snap.ConfirmedAt.Add(mappingFreshHours * time.Hour); end.After(now) {
		for _, ip := range snap.Entries[host] {
			add(localCandidate{ip, textHelloGitHub, end})
		}
	}
	lookup, cancel := context.WithTimeout(ctx, resolverTimeout)
	var addrs []netip.Addr
	var lookupErr error
	var sessionUntil time.Time
	if s.dns.maintained() {
		addrs, sessionUntil = s.dns.snapshot(host)
		if len(addrs) == emptyCount {
			addrs, lookupErr = s.queryDNS(host, nil).wait(lookup)
			_, sessionUntil = s.dns.snapshot(host)
		}
	} else {
		family := lookupNetworkIP
		if !ipv6 {
			family = ipv4Network
		}
		addrs, lookupErr = s.lookup(lookup, family, host)
		sessionUntil = time.Now().Add(unknownTTLWindow)
	}
	cancel()
	if lookupErr != nil {
		addrs = nil
	}
	ttl := s.dns.expiry(host)
	for _, ip := range addrs {
		ip = ip.Unmap()
		if benchmarkRange.Contains(ip) {
			r.TUN = true
			continue
		}
		end, known := ttl[ip]
		if known && !end.After(time.Now()) {
			continue
		}
		add(localCandidate{ip.String(), sourceSystemDNS, end})
	}
	// Merge opted-in providers in stable order so a fast server
	// with many records cannot fill every candidate slot.
	maxAnswers := emptyCount
	for _, result := range results {
		r.DoHFailed = r.DoHFailed || result.lookup.Reason != emptyString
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
	// Fresh sources set the shortest new TTL. Without one, the cached
	// address keeps only the remaining lifetime of its original lease.
	if !old.sessionOnly && len(all) > emptyCount && all[firstIndex].ip == old.IP && all[firstIndex].until.IsZero() {
		all[firstIndex].until = old.Until
	}
	r.State = codeLocalNone
	if lookupErr != nil && len(all) == emptyCount {
		r.State = codeLocalFailed
		r.Reason = reasonDNSFailed
	}
	// Prefer recent real successes over probes and de-prioritize failed routes.
	type history struct {
		last     time.Time
		samples  []time.Duration
		failures int
	}
	recent := map[string]history{}
	for _, o := range obs {
		if o.Host != host || o.Diagnostic || o.At.Before(since) || now.Sub(o.At) > observationMinutes*time.Minute || o.IP == emptyString {
			continue
		}
		h := recent[o.IP]
		if o.Error != emptyString {
			h.failures++
			h.samples = nil
		} else if o.Status >= http.StatusOK && o.Status < http.StatusMultipleChoices && o.Duration > noLatency {
			h.failures = emptyCount
			latency := o.FirstByte
			if latency <= noLatency {
				latency = o.Duration
			}
			h.last = o.At
			h.samples = append(h.samples, latency)
		}
		recent[o.IP] = h
	}
	slices.SortStableFunc(all, func(a, b localCandidate) int {
		x, y := recent[a.ip], recent[b.ip]
		if len(x.samples) > emptyCount && len(y.samples) == emptyCount {
			return sortBefore
		}
		if len(y.samples) > emptyCount && len(x.samples) == emptyCount {
			return sortAfter
		}
		// Prefer a durable source when spending the limited probe budget.
		if a.until.IsZero() != b.until.IsZero() {
			if a.until.IsZero() {
				return sortAfter
			}
			return sortBefore
		}
		return x.failures - y.failures
	})
	// Within the three-probe budget, try both families before a second
	// address of the same family. Recent business successes still win.
	if ipv6 && len(all) > singleItem {
		for i := secondIndex; i < len(all); i++ {
			if all[i].is6() != all[firstIndex].is6() {
				other := all[i]
				copy(all[displacedCandidateIndex:i+indexStep], all[secondIndex:i])
				all[secondIndex] = other
				break
			}
		}
	}
	for _, c := range all {
		pending[familyIndex(c)]++
	}
	record := func(f int, reason LocalReason, status, count int) {
		family := [addressFamilyCount]AddressFamily{FamilyIPv4, FamilyIPv6}[f]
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
	var tried [addressFamilyCount]bool
	attempts := emptyCount
	for _, a := range all {
		if attempts >= maxProbeAttempts || ctx.Err() != nil {
			break
		}
		if s.localCooling(host, a.ip) {
			record(familyIndex(a), reasonCooldown, noHTTPStatus, singleItem)
			continue
		}
		if !a.until.IsZero() && !time.Now().Before(a.until) {
			continue
		}
		h := recent[a.ip]
		business := len(h.samples) > emptyCount
		f := familyIndex(a)
		if !business && tried[f] && (bestBusiness || host == apiHost && r.State == codeLocalPending) {
			continue
		}
		tried[f] = true
		attempts++
		p := LocalChoice{IP: a.ip, Source: a.source, Until: a.until, Level: textHttps, Checked: time.Now()}
		if a.until.IsZero() && a.source == sourceSystemDNS {
			p.Until, p.sessionOnly = sessionUntil, true
		}
		if cap := p.Checked.Add(probeLifetimeMinutes * time.Minute); p.Until.After(cap) {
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
					r.State, r.Status, r.Reason = codeLocalLimited, code, reasonRate
					record(f, r.Reason, code, singleItem)
					break
				}
				if errors.Is(err, ErrBudget) {
					r.State = codeLocalLimited
					r.Reason = reasonCooldown
					break
				}
				if a.ip == old.IP {
					r.failed = true
				}
				record(f, localFailure(err), noHTTPStatus, singleItem)
				if r.Choice.IP == emptyString && r.State != codeLocalPending {
					r.State = codeLocalFailed
					r.Reason = localFailure(err)
				}
				continue
			}
			p.Checked = time.Now()
			if host == apiHost {
				record(f, codeLocalPending, noHTTPStatus, singleItem)
				if r.Choice.IP == emptyString {
					r.Reason = emptyString
					r.State = codeLocalPending
				}
				continue
			}
			if code == http.StatusNotFound && (host == objectsHost || host == releaseAssetsHost) {
				p.Level = codeLocalCdn
			} else if code < http.StatusOK || code >= http.StatusBadRequest {
				r.State = codeLocalFailed
				r.Reason, r.Status = localHTTPReason(code), code
				record(f, r.Reason, code, singleItem)
				if code == http.StatusTooManyRequests || code == http.StatusForbidden || code == http.StatusServiceUnavailable {
					r.State = codeLocalLimited
				} else if a.ip == old.IP {
					r.failed = true
				}
				break
			}
			if latency <= noLatency {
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
		if len(p.Samples) > probeSamples {
			p.Samples = p.Samples[len(p.Samples)-probeSamples:]
		}
		p.Sources = sources[p.IP]
		if len(p.Sources) == emptyCount && p.IP == old.IP {
			p.Sources = old.Sources
		}
		if a.ip == old.IP {
			r.previous = p
		}
		if p.Until.IsZero() {
			record(f, codeLocalUncached, noHTTPStatus, singleItem)
			if r.Choice.IP == emptyString {
				r.Reason = emptyString
				r.State = codeLocalUncached
			}
			continue
		}
		r.Verified = append(r.Verified, p)
		record(f, codeLocalVerified, noHTTPStatus, singleItem)
		if r.Choice.Until.IsZero() || business && !bestBusiness || business == bestBusiness && p.Median() < r.Choice.Median() {
			r.Choice = p
			r.Reason = emptyString
			r.State = codeLocalVerified
			bestBusiness = business
		}
	}
	for f, count := range pending {
		if count > emptyCount {
			record(f, reasonUntested, noHTTPStatus, count)
		}
	}
	slices.SortStableFunc(r.Verified, func(a, b LocalChoice) int {
		return cmp.Compare(a.Median(), b.Median())
	})
	return r
}

func localHTTPReason(code int) LocalReason {
	switch code {
	case http.StatusForbidden:
		return reasonForbidden
	case http.StatusTooManyRequests:
		return reasonRate
	case http.StatusServiceUnavailable:
		return reasonUnavailable
	default:
		return reasonHTTP
	}
}

func localFailure(err error) LocalReason {
	var timeout net.Error
	var cert *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	switch {
	case errors.As(err, &timeout) && timeout.Timeout():
		return reasonTimeout
	case errors.As(err, &cert), errors.As(err, &record):
		return reasonTLS
	default:
		return reasonConnect
	}
}

var errLocalRateLimit = errors.New(errMsgRateLimited)

// Probe exactly one public IP with the official service's Host, SNI and
// certificate policy. Never follow redirects or replay an attachment URL.
func (s *Service) sampleLocal(ctx context.Context, host, ip string) (time.Duration, int, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeoutSeconds*time.Second)
	defer cancel()
	probe := &endpointProbe{pin: ip}
	start := time.Now()
	if host == apiHost {
		release, err := s.budget.acquire(ctx, host)
		if err != nil {
			return noLatency, noHTTPStatus, err
		}
		defer release()
		if err := s.budget.take(ctx, host, time.Now()); err != nil {
			return noLatency, noHTTPStatus, err
		}
		conn, err := s.connectProbe(ctx, transportTCP, host+httpsPortSuffix, true, probe)
		if err == nil {
			err = conn.Close()
		}
		return time.Since(start), noHTTPStatus, err
	}
	t := s.transport.Clone()
	t.DialTLSContext = func(_ context.Context, network, address string) (net.Conn, error) {
		return s.connectProbe(ctx, network, address, true, probe)
	}
	defer t.CloseIdleConnections()
	ctx = httptrace.WithClientTrace(ctx, probe.trace())
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, httpsPrefix+host+slash, nil)
	if err != nil {
		return noLatency, noHTTPStatus, err
	}
	req.Header.Set(headerUserAgent, userAgent)
	res, err := (budgetTransport{s.budget, t}).RoundTrip(req)
	if err != nil {
		return noLatency, noHTTPStatus, err
	}
	if err := res.Body.Close(); err != nil {
		return noLatency, res.StatusCode, err
	}
	if res.StatusCode == http.StatusForbidden && (res.Header.Get(headerRetryAfter) != emptyString || res.Header.Get(headerXRateLimitRemaining) == zeroText) {
		return noLatency, res.StatusCode, errLocalRateLimit
	}
	probe.mu.Lock()
	defer probe.mu.Unlock()
	if probe.measurement.TTFB <= noLatency {
		// Fast local responses can arrive in the clock tick that wrote the
		// request. Never rank that zero as an instantaneous response.
		return time.Since(start), res.StatusCode, nil
	}
	return probe.measurement.TTFB, res.StatusCode, nil
}

type AddressFamily string

const (
	FamilyIPv4 AddressFamily = "IPv4"
	FamilyIPv6 AddressFamily = "IPv6"
)

type LocalReason string

const (
	reasonConnect     LocalReason = "local_connect"
	reasonCooldown    LocalReason = "local_cooldown"
	reasonDNSFailed   LocalReason = "local_dns_failed"
	reasonForbidden   LocalReason = "local_forbidden"
	reasonHTTP        LocalReason = "local_http"
	reasonRate        LocalReason = "local_rate"
	reasonTLS         LocalReason = "local_tls"
	reasonTimeout     LocalReason = "local_timeout"
	reasonUnavailable LocalReason = "local_unavailable"
	reasonUntested    LocalReason = "local_untested"
)

const (
	addressFamilyCount      = 2
	colon                   = ":"
	displacedCandidateIndex = 2
	errMsgRateLimited       = "probe rate limited"
	errMsgSelectionCooldown = "IP selection started less than 30 seconds ago"
	fingerprintSeconds      = 12
	ipv4Index               = 0
	ipv4Network             = "ip4"
	ipv6Index               = 1
	maxProbeAttempts        = 3
	medianDivisor           = 2
	noFlags                 = 0

	observationMinutes       = 5
	probeLifetimeMinutes     = 30
	probeSamples             = 3
	probeTimeoutSeconds      = 3
	resolverSeconds          = 2
	selectionCooldownSeconds = 30
	selectionRounds          = 2
	selectionTimeoutSeconds  = 20
	sortAfter                = 1
	sortBefore               = -1
	stripMonotonic           = 0
	switchDenominator        = 5
	switchNumerator          = 4
)
