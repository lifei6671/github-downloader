package network

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

const rawRepositoryBase = httpsPrefix + iconHost + slash

// Public repository files have fixed paths. Construct a fresh anonymous request
// here so neither desktop nor registry credentials can cross to Raw.
func (s *Service) rawFile(ctx context.Context, repo, ref, file string) (*http.Response, error) {
	if !discoveryRepoRE.MatchString(repo) || strings.HasSuffix(repo, slash+discoveryParent) || strings.HasSuffix(repo, slash+discoveryDot) {
		return nil, ErrAccountEndpoint
	}
	timeout := marketRawTimeout
	if IsMarketRequest(ctx) && repo == ProjectCatalog && marketBulkFile(file) {
		// Allow lists and concurrent icon parts to keep streaming. Each blocking read still has
		// the short idle deadline and the caller bounds the entire refresh.
		timeout = marketBulkRawTimeout
	}
	ctx, cancel := context.WithTimeout(FirstHop(ctx), timeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawRepositoryBase+repo+slash+ref+slash+file, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	var res *http.Response
	if IsMarketRequest(ctx) && repo == ProjectCatalog && file != string(CatalogLegacyIcons) {
		res, err = s.doMarketRead(req, marketRawIdleTimeout, marketRawIdleTimeout, marketRawIdleTimeout)
	} else {
		res, err = s.do(req, nil)
	}
	if err != nil {
		cancel()
		return nil, err
	}
	res.Body = &cancelBody{ReadCloser: res.Body, cancel: cancel}
	return res, nil
}

// Each blocking read gets an idle budget within the whole-file deadline.
// The caller retains the overall deadline across all reads.
type marketBody struct {
	io.ReadCloser
	ctx   context.Context
	timer *time.Timer
	idle  time.Duration
}

func newMarketBody(ctx context.Context, abort context.CancelCauseFunc, timeout, idle time.Duration) *marketBody {
	return &marketBody{ctx: ctx, idle: idle, timer: time.AfterFunc(timeout, func() { abort(context.DeadlineExceeded) })}
}

func (b *marketBody) finishWait(err error) error {
	b.timer.Stop()
	if errors.Is(err, context.Canceled) && context.Cause(b.ctx) == context.DeadlineExceeded {
		return context.DeadlineExceeded
	}
	return err
}

func (b *marketBody) Read(p []byte) (int, error) {
	b.timer.Reset(b.idle)
	n, err := b.ReadCloser.Read(p)
	return n, b.finishWait(err)
}

type CatalogResource string

const (
	CatalogList        CatalogResource = marketCatalog
	CatalogListings    CatalogResource = "listings.json"
	CatalogStats       CatalogResource = "stats.json"
	CatalogRelays      CatalogResource = "relays.json"
	CatalogLegacyIcons CatalogResource = "icons.json"
)

// RawCatalog never uses a relay. Only MarketRoutes can forward digest-bound files.
func (s *Service) RawCatalog(ctx context.Context, repo, commit string, kind CatalogResource) (*http.Response, error) {
	if !ValidCatalogCommit(commit) || !(kind == CatalogList || (kind == CatalogLegacyIcons || kind == CatalogListings || kind == CatalogStats || kind == CatalogRelays) && repo == ProjectCatalog) {
		return nil, ErrAccountEndpoint
	}
	return s.rawFile(ctx, repo, commit, string(kind))
}

// ReadRawResponse consumes and closes one bounded public file response.
func ReadRawResponse(res *http.Response, limit int64) (data []byte, err error) {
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
	return data, nil
}

// RawFallback also allows a missing file to be retried on an eligible path.
func RawFallback(ctx context.Context, err error) bool {
	if ctx.Err() != nil || errors.Is(err, ErrBudget) || IsProxyFailure(err) || errors.Is(err, context.Canceled) {
		return false
	}
	var status *StatusError
	if errors.As(err, &status) && status.Status == http.StatusNotFound {
		return status.RetryAfter == emptyString || status.RetryAfter == zeroText
	}
	return MarketFallback(err)
}
