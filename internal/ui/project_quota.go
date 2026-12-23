package ui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	projectQuotaEvent       = "project-quota"
	keySearchQuotaExhausted = "search_quota_exhausted"
	keySearchQuotaRetry     = "search_quota_retry"
	keyAPICooldownRetry     = "api_cooldown_retry"
)

// Only active limits are retained. Zero Reset means unknown, not exhausted.
type projectQuotaState struct {
	id                     int64
	core, search, cooldown time.Time
}

func (v *desktopShell) currentProjectQuota() projectQuotaState {
	var q projectQuotaState
	if v.app == nil || v.app.Network == nil {
		return q
	}
	if user := v.app.Account.Snapshot(); user.Active {
		q.id = user.ID
	}
	if balance := v.app.Network.Quota(q.id); balance.Remaining == emptyCount {
		q.core = balance.Reset
	}
	if balance := v.app.Network.SearchQuota(q.id); balance.Remaining == emptyCount {
		q.search = balance.Reset
	}
	q.cooldown = v.app.Network.APICooldown()
	return q
}

func (v *desktopShell) quotaText(q projectQuotaState, search bool, err error) string {
	if err != nil && (!quotaLimited(err) || errors.Is(err, network.ErrBackgroundBudget)) {
		return emptyString
	}
	until, exhausted, retry := q.core, keyQuotaExhausted, keyQuotaRetry
	if search {
		until, exhausted, retry = q.search, keySearchQuotaExhausted, keySearchQuotaRetry
	}
	if q.cooldown.After(until) {
		until, retry = q.cooldown, keyAPICooldownRetry
	}
	if at := network.RetryAt(err); at.After(until) {
		until = at
	}
	if until.IsZero() {
		if err == nil {
			return emptyString
		}
		return v.tr(exhausted)()
	}
	local := until.Local()
	stamp := local.Format(clockSecondsLayout)
	if local.Format(dateLayout) != time.Now().Format(dateLayout) {
		stamp = local.Format(dateLayout) + singleSpace + stamp
	}
	return fmt.Sprintf(v.tr(retry)(), stamp)
}

// An in-place message or the library's login action takes precedence over
// the passive notification for this same quota window.
func (v *desktopShell) acknowledgeProjectQuota(search bool) {
	v.markProjectQuota(v.currentProjectQuota(), search)
}

func (v *desktopShell) markProjectQuota(q projectQuotaState, search bool) {
	prev := &v.projectQuotas
	if prev.id != q.id {
		*prev = projectQuotaState{id: q.id}
	}
	prev.cooldown = q.cooldown
	if search {
		prev.search = q.search
	} else {
		prev.core = q.core
	}
	v.window.CloseToast(projectQuotaEvent)
}

func (v *desktopShell) projectQuotaMessage(search bool, err error) string {
	q := v.currentProjectQuota()
	message := v.quotaText(q, search, err)
	if message != emptyString {
		v.markProjectQuota(q, search)
	}
	return message
}

// A successful last request or a background task may exhaust a quota
// without returning an error to the visible page. Reuse the desktop clock.
func (v *desktopShell) watchProjectQuota() {
	ui.Watch(v.clock.Get, func(_, _ time.Time) {
		if v.querying.Peek() || v.running.Peek() {
			return
		}
		v.notifyProjectQuota(v.currentProjectQuota())
	})
}

func (v *desktopShell) notifyProjectQuota(q projectQuotaState) {
	prev := v.projectQuotas
	if prev == q {
		return
	}
	v.projectQuotas = q
	if prev.id != q.id {
		v.window.CloseToast(projectQuotaEvent)
		prev = projectQuotaState{cooldown: prev.cooldown}
	}
	var messages []string
	if !q.cooldown.IsZero() && q.cooldown != prev.cooldown {
		messages = append(messages, v.quotaText(projectQuotaState{cooldown: q.cooldown}, false, nil))
	}
	if q.core.After(q.cooldown) && q.core != prev.core {
		messages = append(messages, v.quotaText(q, false, nil))
	}
	if q.search.After(q.cooldown) && q.search != prev.search {
		messages = append(messages, v.quotaText(q, true, nil))
	}
	if len(messages) != emptyCount {
		v.window.AddToast(ui.Toast{ID: projectQuotaEvent, Type: fieldError, Title: strings.Join(messages, lineBreak), Timeout: toastSeconds6 * time.Second})
	}
}
