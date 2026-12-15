package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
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
		user: ui.NewSignal(a.draft), query: ui.NewSignal(""), filter: ui.NewSignal(keyAll), message: ui.NewSignal(""),
		order: ui.NewSignal(starsRecent), languages: ui.NewSet[string](),
		category: ui.NewSignal(max(0, v.categories.active.Peek())), edit: ui.NewSignal[*categoryEdit](nil),
		selected: ui.NewSet[int64](), rows: ui.NewSignalFunc([]library.StarRow(nil), nil), page: ui.NewSignal(0), autoSelect: true,
	}
	a.draft = ""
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
	d.v.alert(d.v.tr("stars_changed")())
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
			d.message.Set("stars_invalid")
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
	d.query.Set("")
	d.filter.Set(keyAll)
	d.languages.Clear()
	d.page.Set(0)
	d.showPreview()
	d.fetch()
}

func (d *starDialog) appendRows(rows []library.StarRow) {
	if len(rows) == 0 {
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

func (d *starDialog) fetch() {
	v := d.v
	if d.loading.Peek() || d.saving.Peek() || v.app == nil {
		return
	}
	d.loading.Set(true)
	d.message.Set("")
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
					d.message.Set(starProblem(problem))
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
			if err == nil || len(rows) > 0 {
				page++
			}
			if more && err == nil && time.Since(last) >= 250*time.Millisecond {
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
		return ""
	case errors.Is(err, context.Canceled):
		return "stars_stopped"
	case errors.Is(err, github.ErrStarLimit):
		return "stars_max"
	case errors.Is(err, network.ErrBudget):
		return "stars_limit"
	case errors.Is(err, auth.ErrReconnect), errors.Is(err, auth.ErrChanged):
		return "stars_changed"
	case errors.Is(err, github.ErrStarPage), errors.Is(err, github.ErrStarResponse):
		return "stars_bad_page"
	case errors.As(err, &status) && status.Status == 404:
		return "stars_not_found"
	case errors.As(err, &status) && status.Status == 403:
		return "permission_denied"
	default:
		return "stars_failed"
	}
}

func (d *starDialog) filtered() []library.StarRow {
	q := strings.ToLower(strings.TrimSpace(d.query.Get()))
	filter, rows := d.filter.Get(), d.rows.Get()
	order := d.order.Get()
	byLanguage := d.languages.Len() > 0
	if q == "" && filter == keyAll && order == starsRecent && !byLanguage {
		return rows
	}
	out := make([]library.StarRow, 0, len(rows))
	for _, r := range rows {
		if byLanguage && !d.languages.PeekHas(r.Language) {
			continue
		}
		if filter == "stars_archived" && !r.Archived || filter == "stars_fork" && !r.Fork || filter == "stars_new" && (r.Existing || r.Conflict) {
			continue
		}
		if q == "" || strings.Contains(strings.ToLower(r.Name+" "+r.Description+" "+r.Language), q) {
			out = append(out, r)
		}
	}
	// The source stays in GitHub's newest-first order, including ties.
	// Keep missing counts below a real zero in either direction.
	if order != starsRecent {
		slices.SortStableFunc(out, func(a, b library.StarRow) int {
			switch {
			case a.Stars == nil && b.Stars == nil:
				return 0
			case a.Stars == nil:
				return 1
			case b.Stars == nil:
				return -1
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
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		if !r.Existing && !r.Conflict {
			ids = append(ids, r.ID)
		}
	}
	d.selected.Replace(ids...)
}

func (d *starDialog) submit() {
	v := d.v
	if d.saving.Peek() || d.loading.Peek() || d.preview == nil || d.selected.PeekLen() == 0 || d.edit.Peek() != nil {
		return
	}
	ids := make([]int64, 0, d.selected.PeekLen())
	for _, r := range d.rows.Peek() {
		if d.selected.PeekHas(r.ID) {
			ids = append(ids, r.ID)
		}
	}
	ctx, cancel := context.WithCancel(v.ctx)
	d.cancel = cancel
	d.saving.Set(true)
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
				d.category.Set(0)
				d.message.Set("stars_category_lost")
			case result.Canceled > 0 && result.Failed == 0, errors.Is(err, context.Canceled):
				d.message.Set("stars_stopped")
			default:
				d.message.Set("stars_write_failed")
			}
		})
	})
}

func (v *desktopShell) starImportToast(r store.ImportResult, category int64) {
	title := fmt.Sprintf(v.tr("stars_result")(), r.Added)
	if r.Skipped > 0 {
		title += fmt.Sprintf(v.tr("stars_skipped")(), r.Skipped)
	}
	if r.Conflicts > 0 {
		title += fmt.Sprintf(v.tr("stars_conflicts")(), r.Conflicts)
	}
	toast := ui.Toast{ID: "stars_result", Title: title, Timeout: 4 * time.Second}
	if r.Added > 0 {
		toast.Type = statusSuccess
		toast.Action = v.tr("stars_view")()
		toast.OnAction = func() {
			v.categories.choose(category)
			v.categories.search.Set("")
			v.page.Set(pageLibrary)
		}
	}
	v.window.AddToast(toast)
}
