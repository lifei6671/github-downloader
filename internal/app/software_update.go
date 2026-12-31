package app

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	updateRoot        = "/lifei6671/github-downloader/releases/"
	renamedUpdateRoot = "/lifei6671/gittrove/releases/"
	updateCacheKey    = "desktop_update_feed"
	updatePeriod      = 24 * time.Hour
	manifestLimit     = 1 << 20
)

type updateCache struct {
	Checked  time.Time
	Path     string
	Manifest []byte
}

type checkKey struct{}
type feedCheck struct {
	cache   updateCache
	failure error
}

// CheckSoftware runs MyGo's platform-specific check. Replaying the manifest
// lets MyGo re-evaluate the installed version and any rollback on each launch.
func (a *App) CheckSoftware(ctx context.Context, automatic bool, check func(context.Context) error) (time.Duration, error) {
	var c feedCheck
	now := time.Now()
	var previous updateCache
	if err := a.Store.Get(ctx, updateCacheKey, &previous); err != nil && !errors.Is(err, sql.ErrNoRows) {
		a.RecordEvent(updateCacheKey, err)
	}
	if automatic {
		ctx = network.Background(ctx)
		if age := now.Sub(previous.Checked); age >= minCacheAge && age < updatePeriod {
			if len(previous.Manifest) == emptyCount {
				return updatePeriod - age, nil
			}
			c.cache = previous
			return updatePeriod - age, check(context.WithValue(ctx, checkKey{}, &c))
		}
	}
	err := check(context.WithValue(ctx, checkKey{}, &c))
	if ctx.Err() != nil {
		return updatePeriod, ctx.Err()
	}
	if err != nil {
		if c.failure != nil {
			err = c.failure
		}
		c.cache = previous
	}
	c.cache.Checked = now
	if saveErr := a.Store.Put(ctx, updateCacheKey, c.cache); saveErr != nil {
		a.RecordEvent(updateCacheKey, saveErr)
	}
	return updatePeriod, err
}

// UpdateClient leaves signature verification, target selection and install
// to MyGo. Even a redirect or a manifest-supplied URL cannot call the API.
func (a *App) UpdateClient() *http.Client {
	return &http.Client{Transport: updateTransport{a.Network.Do}, CheckRedirect: func(_ *http.Request, via []*http.Request) error {
		if len(via) >= maxUpdateRedirects {
			return errors.New(errMsgUpdateRedirects)
		}
		return nil
	}}
}

type updateTransport struct {
	do func(*http.Request) (*http.Response, error)
}

// The installed feed can redirect to the renamed repository, and its
// manifest can point directly at archives and deltas under the new name.
func isUpdatePath(p string) bool {
	if path.Clean(p) != p {
		return false
	}
	for _, root := range [...]string{updateRoot, renamedUpdateRoot} {
		if strings.HasPrefix(p, root+latestDownloadPath) || strings.HasPrefix(p, root+downloadPath) {
			return true
		}
	}
	return false
}

func (t updateTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	u := req.URL
	if err := network.ValidateURL(u); err != nil {
		return nil, err
	}
	github := u.Hostname() == githubHost && isUpdatePath(u.Path)
	cdn := req.Response != nil && (u.Hostname() == releaseAssetsHost || u.Hostname() == objectsHost)
	if !github && !cdn {
		return nil, errors.New(errMsgUpdateURL)
	}

	c, _ := req.Context().Value(checkKey{}).(*feedCheck)
	if c != nil && req.Response == nil {
		if c.cache.Path == u.Path && len(c.cache.Manifest) > emptyCount {
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(c.cache.Manifest)), Request: req}, nil
		}
		c.cache.Path = u.Path
	}
	// Let the outer client check every hop before NetworkService can follow it.
	res, err := t.do(req.WithContext(network.FirstHop(req.Context())))
	if c == nil {
		return res, err
	}
	c.failure = err
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		c.failure = network.CheckStatus(res)
		return res, nil
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, manifestLimit+overflowByte))
	res.Body.Close()
	if err != nil {
		return nil, err
	}
	if len(data) > manifestLimit {
		return nil, errors.New(errMsgManifestTooLarge)
	}
	c.cache.Manifest = data
	res.Body = io.NopCloser(bytes.NewReader(data))
	return res, nil
}

const (
	downloadPath           = "download/"
	errMsgManifestTooLarge = "software update manifest exceeds limit"
	errMsgUpdateRedirects  = "too many software update redirects"
	errMsgUpdateURL        = "unsupported software update URL"
	latestDownloadPath     = "latest/download/"
	maxUpdateRedirects     = 5
	minCacheAge            = 0
	objectsHost            = "objects.githubusercontent.com"
	overflowByte           = 1
	releaseAssetsHost      = "release-assets.githubusercontent.com"
)
