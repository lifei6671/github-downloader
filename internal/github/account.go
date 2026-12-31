package github

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

// Account is deliberately narrower than the desktop service. Neither
// credentials nor a general authenticated HTTP client cross this boundary.
type Account interface {
	Snapshot() auth.Snapshot
	Get(context.Context, uint64, string) (*http.Response, error)
	Bind(context.Context, uint64) (context.Context, context.CancelFunc)
}

func (c *Client) account() auth.Snapshot {
	if c.Account == nil {
		return auth.Snapshot{}
	}
	return c.Account.Snapshot()
}

// Authenticated reports whether release checks can use the account REST path.
func (c *Client) Authenticated() bool { return c.account().Active }

// AccountGeneration scopes deferred checks to the session that requested them.
func (c *Client) AccountGeneration() uint64 { return c.account().Generation }

// A proactive refresh can fail before the first API request. Only public,
// interactive reads can use the anonymous budget in that case.
func canReadPublicRelease(ctx context.Context, err error) bool {
	return errors.Is(err, auth.ErrRefreshNotSent) && ctx.Err() == nil && !network.IsBackground(ctx)
}

func (c *Client) BackgroundAPIRetryAt() (time.Time, bool) {
	budget, ok := c.HTTP.(interface{ BackgroundAPIRetryAt(int64) time.Time })
	if !ok {
		return time.Time{}, false
	}
	var id int64
	if a := c.account(); a.Active {
		id = a.ID
	}
	return budget.BackgroundAPIRetryAt(id), true
}

func (c *Client) BackgroundGraphRetryAt() (time.Time, bool) {
	budget, ok := c.HTTP.(interface{ BackgroundGraphRetryAt(int64) time.Time })
	if !ok {
		return time.Time{}, false
	}
	a := c.account()
	if !a.Active {
		return time.Time{}, true
	}
	return budget.BackgroundGraphRetryAt(a.ID), true
}

func (c *Client) rest(req *http.Request, a auth.Snapshot) (*http.Response, error) {
	if !a.Active {
		return c.HTTP.Do(req)
	}
	return c.Account.Get(req.Context(), a.Generation, req.URL.String())
}

// Release representations have no visibility field. Confirm the parent
// before accepting them for the public cache, never forwarding validators
// between authenticated and anonymous requests.
func (c *Client) releaseREST(req *http.Request, a auth.Snapshot, q Query) (*http.Response, error) {
	owner, repo := q.Owner, q.Repo
	if a.Active {
		if check := currentCheck(req.Context()); check != nil {
			p := c.previewFor(owner, repo, previewUnknownID, a)
			c.mu.Lock()
			confirmed, id := p.identityCheck == check, p.repositoryID
			c.mu.Unlock()
			if confirmed {
				if q.repositoryID != unsetID && id != q.repositoryID {
					return nil, ErrSubscriptionIdentity
				}
				return c.rest(req, a)
			}
		}
		revision := c.repositoryRevision(owner, repo).rejection
		parent, err := c.Account.Get(req.Context(), a.Generation, repositoryAPIBase+owner+slash+repo)
		if err != nil {
			return nil, err
		}
		defer parent.Body.Close()
		var v publicRepository
		if err = decodeAPI(parent, &v); err != nil {
			return nil, err
		}
		if !v.public() || v.ID <= unsetID || !strings.EqualFold(v.FullName, owner+slash+repo) {
			c.discardPreview(owner, repo)
			return nil, errors.New(errMsgInvalidRepositoryMetadata)
		}
		// Reject a recycled path before a response can enter the bound cache.
		if q.repositoryID != unsetID && v.ID != q.repositoryID {
			c.discardPreview(owner, repo)
			return nil, ErrSubscriptionIdentity
		}
		if err := c.confirmRepositoryIdentity(req.Context(), owner, repo, v.ID, revision); err != nil {
			return nil, err
		}
		c.verifiedParent(req.Context(), c.previewFor(owner, repo, v.ID, a))
	}
	return c.rest(req, a)
}

type publicRepository struct {
	Repository
	Private    *bool           `json:"private"`
	Visibility json.RawMessage `json:"visibility"`
}

func (r publicRepository) public() bool {
	return r.Private != nil && !*r.Private && (r.Visibility == nil || string(r.Visibility) == publicVisibilityJSON)
}

func metadataFailure(a auth.Snapshot, err error) error {
	if !a.Active || errors.Is(err, network.ErrOAuthTransport) || errors.Is(err, network.ErrBackgroundBudget) {
		return &metadataTransportError{err}
	}
	return err
}

const (
	publicVisibilityJSON = `"public"`
)
