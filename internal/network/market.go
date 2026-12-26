package network

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"
)

const (
	marketRawBase     = httpsPrefix + iconHost + slash + ProjectCatalog + slash
	marketIndex       = "icons-index.json"
	marketCatalog     = "catalog.json"
	marketPartPrefix  = "icons-"
	marketPartSuffix  = ".part"
	marketAttempt     = 6 * time.Second
	marketRelayBudget = 15 * time.Second
	marketCooldown    = time.Minute
	marketRawTimeout  = 8 * time.Second
	marketInvalid     = "invalid marketplace file"
)

var ErrMarketFile = errors.New(marketInvalid)
var errMarketDigest = errors.New(routeDigest)

// MarketRoutes is scoped to one sequential catalog or artwork read. Skip
// failed sites for later parts, without demoting them for Release downloads.
type MarketRoutes struct {
	service    *Service
	order      []string
	relayFirst bool
}

func (s *Service) MarketRoutes() *MarketRoutes {
	if !s.hasEnabledRelay() {
		return nil
	}
	return &MarketRoutes{service: s, order: s.RelayOrder(), relayFirst: s.AssetOrder()[firstIndex] == ThirdParty}
}

// Index is the trust anchor. It never goes through a relay.
func (m *MarketRoutes) Index(ctx context.Context, commit string) ([]byte, error) {
	return m.read(ctx, commit, marketIndex, CatalogMetadataLimit, emptyString, RelaySource{})
}

func (m *MarketRoutes) Catalog(ctx context.Context, commit, digest string) ([]byte, error) {
	return m.verified(ctx, commit, marketCatalog, CatalogLimit, digest)
}

func (m *MarketRoutes) IconPart(ctx context.Context, commit string, part int, digest string) ([]byte, error) {
	if part < firstIndex {
		return nil, ErrMarketFile
	}
	return m.verified(ctx, commit, marketPartPrefix+strconv.Itoa(part)+marketPartSuffix, CatalogMetadataLimit, digest)
}

// MarketFallback excludes explicit denials, policy limits and proxy failures.
func MarketFallback(err error) bool {
	if err == nil || IsProxyFailure(err) || errors.Is(err, ErrBudget) || errors.Is(err, context.Canceled) {
		return false
	}
	var status *StatusError
	if errors.As(err, &status) {
		return status.Retryable() && status.RetryAfter == emptyString
	}
	return true
}

func (m *MarketRoutes) verified(ctx context.Context, commit, file string, limit int64, digest string) ([]byte, error) {
	if sum, err := hex.DecodeString(digest); err != nil || len(sum) != sha256.Size || !ValidCatalogCommit(commit) {
		return nil, ErrMarketFile
	}
	var officialErr error
	if !m.relayFirst {
		data, err := m.read(ctx, commit, file, limit, digest, RelaySource{})
		if !MarketFallback(err) {
			return data, err
		}
		officialErr = err
		RouteFallback(ctx, err)
	}
	relayCtx, cancel := context.WithTimeout(ctx, marketRelayBudget)
	defer cancel()
	sources := m.service.availableRelays(m.order, emptyString)
	if m.relayFirst && len(sources) == emptyCount {
		RouteFallback(ctx, errNoAvailableRelay)
	}
	for _, source := range sources {
		if relayCtx.Err() != nil {
			break
		}
		data, err := m.read(relayCtx, commit, file, limit, digest, source)
		if err == nil {
			// Keep subsequent parts on the working group after an official failure.
			m.relayFirst = true
			return data, nil
		}
		if IsProxyFailure(err) {
			return nil, err
		}
		RouteFallback(ctx, err)
		m.order = slices.DeleteFunc(m.order, func(id string) bool { return id == source.ID })
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if officialErr != nil {
		return nil, officialErr
	}
	return m.read(ctx, commit, file, limit, digest, RelaySource{})
}

func (m *MarketRoutes) read(ctx context.Context, commit, file string, limit int64, digest string, source RelaySource) (data []byte, err error) {
	if !ValidCatalogCommit(commit) {
		return nil, ErrMarketFile
	}
	timeout := marketRawTimeout
	if source.ID != emptyString {
		timeout = marketAttempt
	}
	ctx, cancel := context.WithTimeout(FirstHop(ctx), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, marketRawBase+commit+slash+file, nil)
	if err != nil {
		return nil, err
	}
	s := m.service
	var res *http.Response
	if source.ID == emptyString {
		res, err = s.do(req, nil)
	} else {
		s.mu.Lock()
		state := s.relays[source.ID]
		allowed := state != nil && state.status.RelaySource == source && !time.Now().Before(state.marketUntil) && s.relayAllowedLocked(state, false)
		s.mu.Unlock()
		if !allowed {
			return nil, errNoAvailableRelay
		}
		var version uint64
		res, version, err = s.requestRelay(req, source, state, false, emptyString)
		// A relay may support Release assets but not Raw. Don't keep retrying
		// it for artwork or manual refreshes, or affect attachment downloads.
		defer func() {
			if err == nil || IsProxyFailure(err) || errors.Is(err, context.Canceled) ||
				errors.Is(err, errRelayBusy) || errors.Is(err, errNoAvailableRelay) || errors.Is(err, ErrBudget) {
				return
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if version == s.exitVersion && s.relays[source.ID] == state {
				state.marketUntil = time.Now().Add(marketCooldown)
			}
		}()
	}
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if err = CheckStatus(res); err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK || res.ContentLength > limit {
		return nil, ErrMarketFile
	}
	data, err = io.ReadAll(io.LimitReader(res.Body, limit+singleItem))
	if err != nil {
		return nil, err
	}
	if len(data) == emptyCount || int64(len(data)) > limit {
		return nil, ErrMarketFile
	}
	if digest != emptyString {
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != digest {
			return nil, errors.Join(ErrMarketFile, errMarketDigest)
		}
	}
	return data, nil
}
