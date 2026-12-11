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
	"strings"
	"sync"
	"time"

	"github.com/lifei6671/github-downloader/internal/store"
)

const HostsURL = "https://raw.hellogithub.com/hosts.json"

var officialHosts = map[string]bool{
	"github.com": true, "api.github.com": true,
	"release-assets.githubusercontent.com": true, "objects.githubusercontent.com": true,
}

var specialRanges = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001:db8::/32"),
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
	mu        sync.RWMutex
	snapshot  HostsSnapshot
	store     *store.Store
	client    *http.Client
	overrides map[string]CandidateOverride
}

// CandidateOverride is an explicit local candidate, separate from the upstream snapshot.
type CandidateOverride struct {
	IPs       []string
	ExpiresAt time.Time
}

func NewHosts(ctx context.Context, db *store.Store) (*Hosts, error) {
	h := &Hosts{store: db, client: &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil, TLSHandshakeTimeout: 3 * time.Second}, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 || req.URL.Scheme != "https" || req.URL.Host != "raw.hellogithub.com" {
			return errors.New("mapping redirect refused")
		}
		return nil
	}}}
	if err := db.Get(ctx, "hosts", &h.snapshot); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err := db.Get(ctx, "candidate_overrides", &h.overrides); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if h.overrides == nil {
		h.overrides = map[string]CandidateOverride{}
	}
	return h, nil
}

// Override explicitly installs public candidates for one hour; TLS still verifies the host.
func (h *Hosts) Override(ctx context.Context, host string, ips []string) error {
	if (!officialHosts[host] && !relayHost(host)) || len(ips) == 0 || len(ips) > 8 {
		return errors.New("invalid candidate host or count")
	}
	for _, value := range ips {
		ip, err := netip.ParseAddr(value)
		if err != nil || !publicIP(ip) {
			return errors.New("candidate must be a public IP")
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	next := make(map[string]CandidateOverride, len(h.overrides)+1)
	for key, value := range h.overrides {
		next[key] = value
	}
	next[host] = CandidateOverride{IPs: append([]string(nil), ips...), ExpiresAt: time.Now().Add(time.Hour)}
	if err := h.store.Put(ctx, "candidate_overrides", next); err != nil {
		return err
	}
	h.overrides = next
	return nil
}

func (h *Hosts) candidates(host string) []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	var result []string
	if entry := h.overrides[host]; time.Now().Before(entry.ExpiresAt) {
		result = append(result, entry.IPs...)
	}
	if !h.snapshot.ConfirmedAt.IsZero() && time.Since(h.snapshot.ConfirmedAt) <= 2*time.Hour {
		result = append(result, h.snapshot.Entries[host]...)
	}
	return result
}

// ParseHosts validates the upstream array and keeps only supported business hosts.
func ParseHosts(data []byte) (map[string][]string, error) {
	if len(data) > 256<<10 {
		return nil, errors.New("mapping response exceeds 256 KiB")
	}
	var rows [][]string
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("mapping JSON: %w", err)
	}
	if len(rows) > 2048 {
		return nil, errors.New("too many mapping records")
	}
	result := map[string][]string{}
	for _, row := range rows {
		if len(row) != 2 {
			return nil, errors.New("mapping record must contain IP and host")
		}
		host := strings.ToLower(strings.TrimSuffix(row[1], "."))
		if !officialHosts[host] {
			continue
		}
		ip, err := netip.ParseAddr(row[0])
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
		if !duplicate && len(result[host]) < 8 {
			result[host] = append(result[host], value)
		}
	}
	if len(result) == 0 {
		return nil, errors.New("mapping contains no valid business hosts")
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

func (h *Hosts) Refresh(ctx context.Context) error {
	previous := h.Snapshot()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, HostsURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("If-None-Match", previous.ETag)
	req.Header.Set("If-Modified-Since", previous.LastModified)
	res, err := h.client.Do(req)
	if err != nil {
		return fmt.Errorf("refresh mapping: %w", err)
	}
	defer res.Body.Close()
	next := previous
	if res.StatusCode == http.StatusNotModified {
		if len(previous.Entries) == 0 {
			return errors.New("mapping returned 304 without a cached snapshot")
		}
	} else {
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("mapping HTTP %d", res.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, (256<<10)+1))
		if err != nil {
			return err
		}
		entries, err := ParseHosts(data)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		next = HostsSnapshot{Entries: entries, ETag: res.Header.Get("ETag"), LastModified: res.Header.Get("Last-Modified"), FetchedAt: time.Now(), SHA256: hex.EncodeToString(sum[:])}
	}
	next.ConfirmedAt = time.Now()
	if err := h.store.Put(ctx, "hosts", next); err != nil {
		return err
	}
	h.mu.Lock()
	h.snapshot = next
	h.mu.Unlock()
	return nil
}
