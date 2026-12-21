package network

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lifei6671/github-downloader/internal/store"
)

var ErrInvalidIP = errors.New(errMsgCandidateMustBeAPublicIP)

const HostsURL = "https://raw.hellogithub.com/hosts.json"

var officialHosts = map[string]bool{
	githubHost: true, apiHost: true,
	releaseAssetsHost: true, objectsHost: true,
}

var benchmarkRange = netip.MustParsePrefix(benchmarkNetwork)

var specialRanges = []netip.Prefix{
	netip.MustParsePrefix(sharedAddressSpace), netip.MustParsePrefix(protocolAssignments),
	netip.MustParsePrefix(documentationNet1), benchmarkRange,
	netip.MustParsePrefix(documentationNet2), netip.MustParsePrefix(documentationNet3),
	netip.MustParsePrefix(reservedIPv4), netip.MustParsePrefix(documentationIPv6),
}

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, prefix := range specialRanges {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

// HostsSnapshot is a validated, timestamped copy of the mapping data.
type HostsSnapshot struct {
	ConfirmedAt  time.Time           `json:"confirmed_at"`
	FetchedAt    time.Time           `json:"fetched_at"`
	ETag         string              `json:"etag"`
	LastModified string              `json:"last_modified"`
	SHA256       string              `json:"sha256"`
	Entries      map[string][]string `json:"entries"`
}

// Hosts loads the last valid mapping and replaces it only after validation.
type Hosts struct {
	refreshMu     sync.Mutex
	paused        bool
	cancelRefresh context.CancelFunc
	mu            sync.RWMutex
	snapshot      HostsSnapshot
	store         *store.Store
	client        *http.Client
	overrides     map[string]CandidateOverride
}

// CandidateOverride is an explicit local candidate, separate from the upstream snapshot.
type CandidateOverride struct {
	IPs       []string
	ExpiresAt time.Time
}

func NewHosts(ctx context.Context, db *store.Store) (*Hosts, error) {
	h := &Hosts{store: db, client: &http.Client{Timeout: mappingTimeoutSeconds * time.Second, Transport: &http.Transport{Proxy: nil, TLSHandshakeTimeout: mappingHandshakeSeconds * time.Second}, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= mappingRedirectLimit || req.URL.Scheme != httpsScheme || req.URL.Host != mappingHost {
			return errors.New(errMsgMappingRedirectRefused)
		}
		return nil
	}}}
	if err := db.Get(ctx, hostsKey, &h.snapshot); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err := db.Get(ctx, candidateOverridesKey, &h.overrides); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if h.overrides == nil {
		h.overrides = map[string]CandidateOverride{}
	}
	return h, nil
}

// CandidateHosts includes Raw for artwork only. ValidateURL still disallows
// Raw for ordinary requests, attachment redirects and metadata.
func CandidateHosts() []string { return append(DiagnosticHosts(), iconHost) }

// Override explicitly installs public candidates for one hour; TLS still verifies the host.
func (h *Hosts) Override(ctx context.Context, host string, ips []string) error {
	if (!officialHosts[host] && host != iconHost && !relayHost(host)) || len(ips) == emptyCount || len(ips) > maxCandidates {
		return errors.New(errMsgInvalidCandidateHostOrCount)
	}
	for _, value := range ips {
		ip, err := netip.ParseAddr(value)
		if err != nil || !publicIP(ip) {
			return ErrInvalidIP
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	next := make(map[string]CandidateOverride, len(h.overrides)+indexStep)
	for key, value := range h.overrides {
		next[key] = value
	}
	next[host] = CandidateOverride{IPs: append([]string(nil), ips...), ExpiresAt: time.Now().Add(time.Hour)}
	if err := h.store.Put(ctx, candidateOverridesKey, next); err != nil {
		return err
	}
	h.overrides = next
	return nil
}

func (h *Hosts) candidates(host string, local ...string) []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	var result []string
	if entry := h.overrides[host]; time.Now().Before(entry.ExpiresAt) {
		result = append(result, entry.IPs...)
	}
	for _, ip := range local {
		if !slices.Contains(result, ip) {
			result = append(result, ip)
		}
	}
	if h.snapshot.fresh() {
		for _, ip := range h.snapshot.Entries[host] {
			if !slices.Contains(result, ip) {
				result = append(result, ip)
			}
		}
	}
	return result
}

func (s HostsSnapshot) fresh() bool {
	return !s.ConfirmedAt.IsZero() && time.Since(s.ConfirmedAt) <= mappingFreshHours*time.Hour
}

// ParseHosts validates the upstream array and keeps only supported business hosts.
func ParseHosts(data []byte) (map[string][]string, error) {
	if len(data) > mappingLimitKiB<<kibShift {
		return nil, errors.New(errMsgMappingResponseExceeds256KiB)
	}
	var rows [][]string
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf(errMsgMappingJSON, err)
	}
	if len(rows) > maxMappingRows {
		return nil, errors.New(errMsgTooManyMappingRecords)
	}
	result := map[string][]string{}
	for _, row := range rows {
		if len(row) != mappingColumns {
			return nil, errors.New(errMsgMappingRecordMustContainIPAndHost)
		}
		host := strings.ToLower(strings.TrimSuffix(row[secondIndex], dot))
		if !officialHosts[host] && host != iconHost {
			continue
		}
		ip, err := netip.ParseAddr(row[firstIndex])
		if err != nil || !publicIP(ip) {
			continue
		}
		value := ip.Unmap().String()
		duplicate := false
		for _, old := range result[host] {
			if old == value {
				duplicate = true
			}
		}
		if !duplicate && len(result[host]) < maxCandidates {
			result[host] = append(result[host], value)
		}
	}
	if len(result) == emptyCount {
		return nil, errors.New(errMsgMappingContainsNoValidBusinessHosts)
	}
	return result, nil
}

func (h *Hosts) Snapshot() HostsSnapshot {
	h.mu.RLock()
	defer h.mu.RUnlock()
	s := h.snapshot
	s.Entries = make(map[string][]string, len(h.snapshot.Entries))
	for host, ips := range h.snapshot.Entries {
		s.Entries[host] = append([]string(nil), ips...)
	}
	return s
}

func (h *Hosts) pauseRefresh(paused bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.paused = paused
	if paused && h.cancelRefresh != nil {
		h.cancelRefresh()
	}
}

func (h *Hosts) Refresh(ctx context.Context) (returnErr error) {
	h.refreshMu.Lock()
	defer h.refreshMu.Unlock()
	h.mu.Lock()
	if h.paused {
		h.mu.Unlock()
		return ErrProxyActive
	}
	ctx, cancel := context.WithCancel(ctx)
	h.cancelRefresh = cancel
	h.mu.Unlock()
	defer cancel()
	previous := h.Snapshot()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, HostsURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set(headerIfNoneMatch, previous.ETag)
	req.Header.Set(headerIfModifiedSince, previous.LastModified)
	res, err := h.client.Do(req)
	if err != nil {
		return fmt.Errorf(errMsgRefreshMapping, err)
	}
	defer func() {
		if closeErr := res.Body.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, closeErr)
		}
	}()
	next := previous
	if res.StatusCode == http.StatusNotModified {
		if len(previous.Entries) == emptyCount {
			return errors.New(errMsgMappingReturned304WithoutACachedSnapshot)
		}
	} else {
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf(errMsgMappingHTTP, res.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, (mappingLimitKiB<<kibShift)+overflowByte))
		if err != nil {
			return err
		}
		entries, err := ParseHosts(data)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		next = HostsSnapshot{Entries: entries, ETag: res.Header.Get(headerETag), LastModified: res.Header.Get(headerLastModified), FetchedAt: time.Now(), SHA256: hex.EncodeToString(sum[:])}
	}
	next.ConfirmedAt = time.Now()
	if err := h.store.Put(ctx, hostsKey, next); err != nil {
		return err
	}
	h.mu.Lock()
	h.snapshot = next
	h.mu.Unlock()
	return nil
}

func (h *Hosts) ClearCache(ctx context.Context) error {
	h.refreshMu.Lock()
	defer h.refreshMu.Unlock()
	if err := h.store.Put(ctx, hostsKey, HostsSnapshot{}); err != nil {
		return err
	}
	h.mu.Lock()
	h.snapshot = HostsSnapshot{}
	h.mu.Unlock()
	return nil
}

func (h *Hosts) ClearOverride(ctx context.Context, host string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	next := make(map[string]CandidateOverride)
	for k, v := range h.overrides {
		if k != host {
			next[k] = v
		}
	}
	if err := h.store.Put(ctx, candidateOverridesKey, next); err != nil {
		return err
	}
	h.overrides = next
	return nil
}

func (h *Hosts) Preferred(host string) string {
	ip, _ := h.PreferredUntil(host)
	return ip
}

// PreferredUntil reads the manual address and its expiry under the same lock.
func (h *Hosts) PreferredUntil(host string) (string, time.Time) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	entry := h.overrides[host]
	if time.Now().Before(entry.ExpiresAt) && len(entry.IPs) > emptyCount {
		return entry.IPs[firstIndex], entry.ExpiresAt
	}
	return emptyString, time.Time{}
}

const (
	mappingColumns = 2

	mappingHandshakeSeconds = 3
	mappingLimitKiB         = 256
	mappingRedirectLimit    = 3
	mappingTimeoutSeconds   = 5

	maxMappingRows = 2048
)
