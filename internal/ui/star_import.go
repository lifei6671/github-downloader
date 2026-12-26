package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	starsRecent     = "stars_recent"
	starsDescending = "stars_descending"
	starsAscending  = "stars_ascending"
)

// The dialog owns one preview. Only the window thread updates selection,
// controls and rows. Workers receive a captured source or a frozen list of IDs.
type starDialog struct {
	v                            *desktopShell
	anchor                       ui.Element
	origin                       string
	mine, loading, saving, more  *ui.Signal[bool]
	user, query, filter, message *ui.Signal[string]
	order                        *ui.Signal[string]
	category                     *ui.Signal[int64]
	edit                         *ui.Signal[*categoryEdit]
	selected                     *ui.Set[int64]
	languages                    *ui.Set[string]
	rows                         *ui.Signal[[]library.StarRow]
	page                         *ui.Signal[int]
	preview                      *library.StarPreview
	personal                     bool
	generation                   uint64
	source                       string
	cancel                       context.CancelFunc
	retry                        time.Time
	autoSelect                   bool
}

func (a *accountUI) choosing(page string) bool {
	d := a.source.Get()
	return d != nil && d.origin == page
}

func (v *desktopShell) openStars(anchor ui.Element) {
	v.syncAccount()
	a := &v.account
	if a.dialog.Peek() != nil || a.source.Peek() != nil {
		return
	}
	d := &starDialog{
		v: v, anchor: anchor, origin: v.page.Peek(), mine: ui.NewSignal(a.state.Peek().Active),
		loading: ui.NewSignal(false), saving: ui.NewSignal(false), more: ui.NewSignal(false),
		user: ui.NewSignal(a.draft), query: ui.NewSignal(emptyString), filter: ui.NewSignal(keyAll), message: ui.NewSignal(emptyString),
		order: ui.NewSignal(starsRecent), languages: ui.NewSet[string](),
		category: ui.NewSignal(max(uncategorizedID, v.categories.active.Peek())), edit: ui.NewSignal[*categoryEdit](nil),
		selected: ui.NewSet[int64](), rows: ui.NewSignalFunc([]library.StarRow(nil), nil), page: ui.NewSignal(emptyCount), autoSelect: true,
	}
	a.draft = emptyString
	a.source.Set(d)
}

func (d *starDialog) restoreFocus() {
	v := d.v
	v.window.Post(func() {
		if v.page.Peek() == d.origin && v.account.dialog.Peek() == nil && v.account.source.Peek() == nil && d.anchor.Valid() {
			d.anchor.Focus()
		}
	})
}

func (d *starDialog) showPreview() {
	d.v.account.source.Set(nil)
	d.v.account.dialog.Set(d)
}

func (d *starDialog) back() {
	d.v.account.source.Set(d)
	d.v.account.dialog.Set(nil)
}

func (d *starDialog) stop() {
	if d.cancel != nil {
		d.cancel()
	}
}
func (d *starDialog) close() {
	if d.v.account.source.Peek() == d {
		d.v.account.source.Set(nil)
		d.restoreFocus()
	} else if d.v.account.dialog.Peek() == d {
		d.v.account.dialog.Set(nil)
	}
}
func (d *starDialog) invalidate() {
	d.stop()
	d.personal = false
	d.saving.Set(false)
	d.close()
	d.v.alert(d.v.tr(keyStarsChanged)())
}

func (d *starDialog) start() {
	if d.v.account.source.Peek() != d || d.loading.Peek() || d.saving.Peek() {
		return
	}
	v := d.v
	mine := d.mine.Peek()
	state := v.account.state.Peek()
	name := state.Login
	if !mine {
		var err error
		name, err = github.StarUser(d.user.Peek())
		if err != nil {
			v.toastError(keyStarsInvalid, v.tr(keyStarsInvalid)())
			return
		}
	} else if !state.Active {
		d.mine.Set(false)
		return
	}
	if d.source == name && d.personal == mine && d.preview != nil {
		d.showPreview()
		return
	}
	d.source, d.personal, d.generation = name, mine, state.Generation
	d.preview = nil
	d.autoSelect = true
	d.selected.Clear()
	d.rows.Set(nil)
	d.query.Set(emptyString)
	d.filter.Set(keyAll)
	d.languages.Clear()
	d.page.Set(emptyCount)
	d.showPreview()
	d.fetch()
}

func (d *starDialog) appendRows(rows []library.StarRow) {
	if len(rows) == emptyCount {
		return
	}
	if d.autoSelect {
		for _, r := range rows {
			if !r.Existing && !r.Conflict && !r.Archived {
				d.selected.Add(r.ID)
			}
		}
	}
	d.rows.Set(append(d.rows.Peek(), rows...))
}

func (d *starDialog) feedback(key string) {
	v := d.v
	d.message.Set(key)
	if key == emptyString {
		v.window.CloseToast(keyStarsFailed)
		return
	}
	text := v.tr(key)()
	if key == keyStarsStopped || key == keyStarsMax {
		v.window.AddToast(ui.Toast{ID: keyStarsFailed, Title: text, Timeout: errorToastTimeout})
		return
	}
	if key != keyStarsWriteFailed && key != keyStarsCategoryLost && d.retry.After(time.Now()) {
		text += fmt.Sprintf(v.tr(keyLibraryRetry)(), d.retry.Local().Format(clockSecondsLayout))
	}
	v.toastError(keyStarsFailed, text)
}

func (d *starDialog) fetch() {
	v := d.v
	if d.loading.Peek() || d.saving.Peek() || v.app == nil {
		return
	}
	d.loading.Set(true)
	d.feedback(emptyString)
	d.retry = time.Time{}
	ctx, cancel := context.WithCancel(v.ctx)
	d.cancel = cancel
	preview, user, mine, generation, page := d.preview, d.source, d.personal, d.generation, d.page.Peek()
	v.work(func() {
		defer cancel()
		var err error
		if preview == nil {
			preview, err = v.app.PreviewStars(ctx, user, mine)
		}
		more := true
		var batch []library.StarRow
		var last time.Time
		publish := func(final bool) {
			rows, n, hasNext, problem := batch, page, more, err
			batch = nil
			v.post(func() {
				if v.account.dialog.Peek() != d {
					return
				}
				if mine && (v.app.Account.Snapshot().Generation != generation || preview != nil && !preview.Valid()) {
					d.invalidate()
					return
				}
				d.preview = preview
				d.appendRows(rows)
				d.page.Set(n)
				if final {
					d.cancel = nil
					d.retry = network.RetryAt(problem)
					d.feedback(starProblem(problem))
					d.more.Set(hasNext)
					d.loading.Set(false)
				}
			})
		}
		for more && err == nil {
			if ctx.Err() != nil {
				err = ctx.Err()
				break
			}
			var rows []library.StarRow
			rows, more, err = preview.Next(ctx)
			batch = append(batch, rows...)
			if err == nil || len(rows) > emptyCount {
				page++
			}
			if more && err == nil && time.Since(last) >= delayMillis250*time.Millisecond {
				publish(false)
				last = time.Now()
			}
		}
		publish(true)
	})
}

func starProblem(err error) string {
	var status *network.StatusError
	switch {
	case err == nil:
		return emptyString
	case errors.Is(err, context.Canceled):
		return keyStarsStopped
	case errors.Is(err, github.ErrStarLimit):
		return keyStarsMax
	case errors.Is(err, network.ErrBudget):
		return keyStarsLimit
	case errors.Is(err, auth.ErrReconnect), errors.Is(err, auth.ErrChanged):
		return keyStarsChanged
	case errors.Is(err, github.ErrStarPage), errors.Is(err, github.ErrStarResponse):
		return keyStarsBadPage
	case errors.As(err, &status) && status.Status == http.StatusNotFound:
		return keyStarsNotFound
	case errors.As(err, &status) && status.Status == http.StatusForbidden:
		return keyPermissionDenied
	default:
		return keyStarsFailed
	}
}

func (d *starDialog) filtered() []library.StarRow {
	q := strings.ToLower(strings.TrimSpace(d.query.Get()))
	filter, rows := d.filter.Get(), d.rows.Get()
	order := d.order.Get()
	byLanguage := d.languages.Len() > emptyCount
	if q == emptyString && filter == keyAll && order == starsRecent && !byLanguage {
		return rows
	}
	out := make([]library.StarRow, emptyCount, len(rows))
	for _, r := range rows {
		if byLanguage && !d.languages.PeekHas(r.Language) {
			continue
		}
		if filter == keyStarsArchived && !r.Archived || filter == keyStarsFork && !r.Fork || filter == keyStarsNew && (r.Existing || r.Conflict) {
			continue
		}
		if q == emptyString || strings.Contains(strings.ToLower(r.Name+singleSpace+r.Description+singleSpace+r.Language), q) {
			out = append(out, r)
		}
	}
	// The source stays in GitHub's newest-first order, including ties.
	// Keep missing counts below a real zero in either direction.
	if order != starsRecent {
		slices.SortStableFunc(out, func(a, b library.StarRow) int {
			switch {
			case a.Stars == nil && b.Stars == nil:
				return equalOrder
			case a.Stars == nil:
				return sortAfter
			case b.Stars == nil:
				return sortBefore
			case order == starsDescending:
				return cmp.Compare(*b.Stars, *a.Stars)
			default:
				return cmp.Compare(*a.Stars, *b.Stars)
			}
		})
	}
	return out
}

func (d *starDialog) selectRows(rows []library.StarRow) {
	d.autoSelect = false
	ids := make([]int64, emptyCount, len(rows))
	for _, r := range rows {
		if !r.Existing && !r.Conflict {
			ids = append(ids, r.ID)
		}
	}
	d.selected.Replace(ids...)
}

func (d *starDialog) submit() {
	v := d.v
	if d.saving.Peek() || d.loading.Peek() || d.preview == nil || d.selected.PeekLen() == emptyCount || d.edit.Peek() != nil {
		return
	}
	ids := make([]int64, emptyCount, d.selected.PeekLen())
	for _, r := range d.rows.Peek() {
		if d.selected.PeekHas(r.ID) {
			ids = append(ids, r.ID)
		}
	}
	ctx, cancel := context.WithCancel(v.ctx)
	d.cancel = cancel
	d.saving.Set(true)
	v.window.CloseToast(keyStarsFailed)
	preview, category := d.preview, d.category.Peek()
	v.work(func() {
		defer cancel()
		result, err := v.app.ImportStars(ctx, preview, ids, category)
		v.post(func() {
			if v.account.dialog.Peek() != d {
				return
			}
			if !preview.Valid() {
				d.invalidate()
				return
			}
			d.saving.Set(false)
			d.cancel = nil
			if err == nil {
				d.close()
				v.starImportToast(result, category)
				return
			}
			// Keep just the uncommitted tail selected for a safe retry.
			for _, id := range ids[:result.Added+result.Skipped+result.Conflicts] {
				d.selected.Delete(id)
			}
			switch {
			case errors.Is(err, store.ErrImportCategory):
				d.category.Set(uncategorizedID)
				d.feedback(keyStarsCategoryLost)
			case result.Canceled > emptyCount && result.Failed == emptyCount, errors.Is(err, context.Canceled):
				d.feedback(keyStarsStopped)
			default:
				d.feedback(keyStarsWriteFailed)
			}
		})
	})
}

func (v *desktopShell) starImportToast(r store.ImportResult, category int64) {
	title := fmt.Sprintf(v.tr(keyStarsResult)(), r.Added)
	if r.Skipped > emptyCount {
		title += fmt.Sprintf(v.tr(keyStarsSkipped)(), r.Skipped)
	}
	if r.Conflicts > emptyCount {
		title += fmt.Sprintf(v.tr(keyStarsConflicts)(), r.Conflicts)
	}
	toast := ui.Toast{ID: keyStarsResult, Title: title, Timeout: starImportSeconds4 * time.Second}
	if r.Added > emptyCount {
		toast.Type = statusSuccess
		toast.Action = v.tr(keyStarsView)()
		toast.OnAction = func() {
			v.categories.choose(category)
			v.categories.clearSearch()
			v.page.Set(pageLibrary)
		}
	}
	v.window.AddToast(toast)
}

const (
	equalOrder         = 0
	sortAfter          = 1
	sortBefore         = -1
	starImportSeconds4 = 4
)
