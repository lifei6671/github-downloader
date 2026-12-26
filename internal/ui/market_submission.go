package ui

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	submitUntilClosed = -time.Nanosecond
	keySubmitChecking = "market_submit_checking"
	keyMarketSubmit   = "market_submit"
	keySubmitLogin    = "market_submit_login"
	keySubmitDisabled = "market_submit_disabled"
	keySubmitListed   = "market_submit_listed"
	keySubmitPending  = "market_submit_pending"
	keySubmitIdentity = "market_submit_identity"
	keySubmitFailed   = "market_submit_failed"
)

func (v *desktopShell) showMarketSubmission(repoID int64) bool {
	if v.page.Get() != pageLibrary || !v.prefs.Get().Recommendations {
		return false
	}
	// Use the whole snapshot, including apps without artwork or public counters.
	if repoID <= unsetID || v.market == nil {
		return true
	}
	if _, listed := v.market.confirmedListings.Get()[repoID]; listed {
		return false
	}
	if view := v.market.view.Get(); view != nil {
		for i := range view.Items {
			if view.Items[i].Package.Repository.NumericID() == repoID {
				return false
			}
		}
	}
	return true
}

func (a *categoryUI) submitToMarket(c library.Card) {
	v := a.v
	if a.submitting.Peek() || !v.showMarketSubmission(c.RepositoryID) {
		return
	}
	user := v.account.state.Peek()
	if !user.Active {
		v.submissionError(c.RepositoryID, auth.ErrReconnect)
		return
	}
	if c.Problem == keyIdentityChanged || c.RepositoryID <= unsetID {
		v.submissionError(c.RepositoryID, github.ErrSubscriptionIdentity)
		return
	}
	a.submitting.Set(true)
	ctx, cancel := context.WithCancel(v.ctx)
	v.window.AddToast(ui.Toast{ID: keySubmitChecking, Title: v.tr(keySubmitChecking)(), Timeout: submitUntilClosed, OnClose: cancel})
	v.work(func() {
		err := v.app.OpenMarketSubmission(ctx, c.ID, c.RepositoryID, user.Generation, mygo.Shell.OpenExternal)
		cancel()
		v.post(func() {
			v.window.CloseToast(keySubmitChecking)
			a.submitting.Set(false)
			if err != nil && !errors.Is(err, context.Canceled) {
				v.submissionError(c.RepositoryID, err)
			}
		})
	})
}

func (v *desktopShell) submissionError(repoID int64, err error) {
	key := keySubmitFailed
	var status *network.StatusError
	var listed *app.MarketListing
	switch {
	case errors.Is(err, auth.ErrReconnect), errors.Is(err, auth.ErrChanged), errors.As(err, &status) && status.Status == http.StatusUnauthorized:
		v.window.AddToast(ui.Toast{ID: keyMarketSubmit, Type: fieldError, Title: v.tr(keySubmitLogin)(), Timeout: accountToastTimeout, Action: v.tr(keyQuotaSettings)(), OnAction: func() { v.openSettings(accountTab) }})
		return
	case errors.Is(err, app.ErrMarketDisabled):
		key = keySubmitDisabled
	case errors.As(err, &listed):
		if view := v.market.view.Peek(); view == nil || view.Binding.Revision <= listed.Revision {
			next := maps.Clone(v.market.confirmedListings.Peek())
			next[repoID] = max(next[repoID], listed.Revision)
			v.market.confirmedListings.Set(next)
		}
		key = keySubmitListed
	case errors.Is(err, github.ErrMarketPending):
		key = keySubmitPending
	case errors.Is(err, github.ErrSubscriptionIdentity):
		key = keySubmitIdentity
	case errors.Is(err, app.ErrMarketBrowser):
		key = keyAccountBrowser
	case errors.Is(err, app.ErrCatalogWait):
		key = keyMarketCooldown
	case quotaLimited(err), !network.RetryAt(err).IsZero():
		key = keyQuotaExhausted
	}
	v.toastError(keyMarketSubmit, v.tr(key)())
}
