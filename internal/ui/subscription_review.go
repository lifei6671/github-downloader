package ui

import (
	"context"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
)

func (v *desktopShell) subscriptionReview(ctx context.Context, e *subEditor) {
	ui.DynamicOn(e.status.Get, func(r *app.SubscriptionResult) {
		if r == nil {
			return
		}
		pending := r.Unconfirmed()
		reason := r.Reason
		if reason == app.SubscriptionConfirmed && len(pending) != emptyCount {
			reason = r.Pending[pending[firstIndex]].Reason
		}
		status := ui.NewMemo(func() string {
			e.saved.Get()
			var parts []string
			if reason != app.SubscriptionNoReason {
				parts = append(parts, v.tr(string(reason))())
			}
			if r.Scanned+r.Remaining > emptyCount {
				parts = append(parts, fmt.Sprintf(v.tr(keySubProgress)(), r.Scanned, r.Remaining))
			}
			if !r.Checked.IsZero() {
				parts = append(parts, v.tr(keySubChecked)()+singleSpace+r.Checked.Local().Format(monthTimeLayout))
			}
			if !r.LastEnqueue.IsZero() {
				parts = append(parts, v.tr(keySubEnqueued)()+singleSpace+r.LastEnqueue.Local().Format(monthTimeLayout))
			}
			return strings.Join(parts, spacedSlash)
		})
		ui.Text(status.Get).Hidden(func() bool { return status.Get() == emptyString }).Style(captionStyle)
		if len(pending) == emptyCount {
			return
		}
		selected := make([]*ui.Signal[bool], len(pending))
		for i, index := range pending {
			item := r.Pending[index]
			selected[i] = ui.NewSignal(false)
			ui.Row().Style(rowStyle).Children(func() {
				ui.Checkbox(selected[i], emptyString).Label(item.Asset.Name).Disabled(e.busy.Get)
				ui.Text(item.Resource.Tag+spacedSlash+item.Asset.Name).Style(bodyStyle, flexible, s.SingleLine(true)).TooltipTruncated()
				ui.Text(v.tr(string(item.Reason))).Style(captionStyle)
				ui.Text(size(item.Asset.Size)).Style(captionStyle)
			})
			ui.Text(item.Directory).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
		}
		ui.Button(v.tr(keySubApprove)).Style(controlStyle).Disabled(func() bool {
			if !e.enabled.Get() || e.busy.Get() {
				return true
			}
			for _, flag := range selected {
				if flag.Get() {
					return false
				}
			}
			return true
		}).OnClick(func() {
			var ids []int
			for i, flag := range selected {
				if flag.Peek() {
					ids = append(ids, pending[i])
				}
			}
			e.busy.Set(true)
			cfg := e.config
			v.work(func() {
				err := v.app.ApproveSubscription(ctx, cfg, *r, ids)
				var updated app.SubscriptionResult
				if err == nil {
					updated, err = v.app.SubscriptionStatus(ctx, cfg.RepositoryID)
				}
				v.post(func() {
					if ctx.Err() != nil {
						return
					}
					e.busy.Set(false)
					if err != nil {
						v.subscriptionError(keySubError)
						return
					}
					v.window.CloseToast(keySubError)
					if e.status.Peek() == r {
						e.status.Set(&updated)
					}
				})
			})
		})
	})
}
