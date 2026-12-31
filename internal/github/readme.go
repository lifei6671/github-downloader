package github

import (
	"context"
	"net/http"
	"strings"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

type readmeSelectionKey struct{}

// ReadmeContext shares the current public-parent check with the initial
// README read and translation. Manual refreshes use their own context.
func (s *SearchSelection) ReadmeContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, readmeSelectionKey{}, s)
}

// ReadmeParent always verifies visibility before reading new public content.
func (c *Client) ReadmeParent(ctx context.Context, repo string, id int64) (Repository, error) {
	owner, name, _ := strings.Cut(repo, slash)
	if !validRepo(owner, name) || id < unsetID {
		return Repository{}, ErrSubscriptionIdentity
	}
	if s, ok := ctx.Value(readmeSelectionKey{}).(*SearchSelection); ok && s.shared == c &&
		id > unsetID && id == s.ID && strings.EqualFold(repo, s.Owner+slash+s.Repo) {
		s.parentMu.Lock()
		defer s.parentMu.Unlock()
		if err := s.CheckIdentity(ctx); err != nil {
			return Repository{}, err
		}
		p := s.parent
		if p.ID == id && p.DefaultBranch != emptyString && c.previewFresh(ctx, owner, name, p.FetchedAt, releaseCheckTTL) {
			return p, nil
		}
		// A cached release can open the dialog without a live parent. Pass
		// the first README verification back to a waiting version lookup.
		parent, err := s.verify(network.ReadmeAttempt(ctx))
		if err != nil {
			return Repository{}, err
		}
		if err := s.ready(ctx); err != nil {
			return Repository{}, err
		}
		s.parent = parent
		s.check.Store(NewReleaseCheck())
		if parent.DefaultBranch == emptyString {
			return Repository{}, ErrSubscriptionPage
		}
		return parent, nil
	}
	sel := c.searchSelection(owner, name, id)
	if err := sel.ready(ctx); err != nil {
		return Repository{}, err
	}
	parent, err := sel.verify(network.ReadmeAttempt(ctx))
	if err != nil {
		return Repository{}, err
	}
	if parent.DefaultBranch == emptyString {
		return Repository{}, ErrSubscriptionPage
	}
	return parent, sel.ready(ctx)
}

// ReadmeContent uses the current account only for the scoped REST endpoint.
// Account.Get returns a buffered response. Raw is always anonymous.
func (c *Client) ReadmeContent(req *http.Request, src network.ReadmeSource, generation uint64) (*http.Response, error) {
	a := c.account()
	if a.Generation != generation {
		return nil, auth.ErrChanged
	}
	if src == network.ReadmeRaw || !a.Active {
		return c.HTTP.Do(req)
	}
	ctx, stop := c.Account.Bind(req.Context(), generation)
	defer stop()
	return c.Account.Get(ctx, generation, req.URL.String())
}
