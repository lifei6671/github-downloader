package ui

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	keyProjectShortcut      = "project_shortcut"
	keyProjectFocus         = "project_focus"
	keyProjectHeading       = "project_heading"
	keyProjectOpenHint      = "project_open_hint"
	keyProjectLocal         = "project_local"
	keyProjectLocalError    = "project_local_error"
	keyProjectOnline        = "project_online"
	keyProjectSingle        = "project_single"
	keyProjectLocalOnly     = "project_local_only"
	keyProjectMore          = "project_more"
	keyProjectLoading       = "project_loading"
	keyProjectExpand        = "project_expand"
	keyProjectPartial       = "project_partial"
	keyProjectLimit         = "project_limit"
	keyProjectEmpty         = "project_empty"
	keyProjectPrompt        = "project_prompt"
	keyProjectSplit         = "project_split"
	keyProjectSuggest       = "project_suggest"
	keyProjectLiteral       = "project_literal"
	keyProjectInvalid       = "project_invalid"
	keyProjectLong          = "project_long"
	keyProjectNoRelease     = "project_no_release"
	keyProjectEmptyPage     = "project_empty_page"
	keyProjectChoose        = "project_choose"
	keyProjectChoosePreview = "project_choose_preview"
	keyProjectBadPage       = "project_bad_page"
	keyProjectChanged       = "project_changed"
	keyProjectRecordFailed  = "project_record_failed"
	keyProjectWorking       = "project_working"
)

// GitHub's total covers all result pages. Local previews only know the
// number of visible matches; they can overlap with later online pages.
func (p *projectSearch) resultCount() string {
	n := len(p.displayedItems())
	if p.filter.scope() == scopeAll && len(p.pages) > emptyCount && p.pages[firstIndex].Total > emptyCount {
		n = p.pages[firstIndex].Total
	}
	if p.hasExactResult() || n == singleItem {
		return p.v.tr(keyProjectSingle)()
	}
	if n == emptyCount && len(p.pages) == emptyCount {
		return emptyString
	}
	return fmt.Sprintf(p.v.tr(keyProjectOnline)(), n)
}

func (p *projectSearch) status() string {
	v := p.v
	in := app.ClassifySearch(v.input.Get())
	if in.Kind == app.SearchExact {
		return v.tr(keyProjectOpenHint)()
	}
	if in.Kind == app.SearchInvalid {
		switch in.Issue {
		case app.SearchMalformed:
			return v.tr(keyInvalidRepo)()
		case app.SearchTooLong:
			return v.tr(keyProjectLong)()
		default:
			return v.tr(keyProjectInvalid)()
		}
	}
	m := p.matches.Get()
	var parts []string
	if len(p.pages) > emptyCount {
		if len(m.Items) != emptyCount && len(p.pages[firstIndex].Items) == emptyCount && !p.pages[firstIndex].Partial && len(p.pages) == firstMenuPage {
			parts = append(parts, v.tr(keyProjectLocalOnly)())
		}
		last := p.pages[len(p.pages)-lastIndexOffset]
		if last.Partial {
			parts = append(parts, v.tr(keyProjectPartial)())
		} else if last.More && len(p.pages) >= github.SearchMaxPage && (p.filter.scope() != scopeAssets || p.filter.available <= p.filter.limit) {
			parts = append(parts, v.tr(keyProjectLimit)())
		}
	} else if len(m.Items) > emptyCount {
		parts = append(parts, v.tr(keyProjectLocal)())
	}
	if p.localFailed.Get() {
		parts = append(parts, v.tr(keyProjectLocalError)())
	}
	if msg := p.notice.Get().message; msg != emptyString {
		parts = append(parts, msg)
	}
	if len(parts) == emptyCount && len(m.Items) != emptyCount && m.Suggestion == emptyString {
		return v.tr(keyProjectOpenHint)()
	}
	return strings.Join(parts, fourSpaces)
}

func (p *projectSearch) suggestionButton(style s.Attr) {
	ui.Button(func() string {
		suggestion := p.matches.Get().Suggestion
		if suggestion == p.input.Original {
			return p.v.tr(keyProjectLiteral)()
		}
		return fmt.Sprintf(p.v.tr(keyProjectSuggest)(), suggestion)
	}).Style(style, s.MaxWidth(dip300), s.SingleLine(true)).TooltipTruncated().OnClick(func() {
		suggestion := p.matches.Peek().Suggestion
		literal := suggestion == p.input.Original
		p.cancelPage()
		if !literal {
			p.edit(suggestion)
			p.v.input.Set(suggestion)
		}
		p.submit(literal)
	})
}

func (p *projectSearch) results() {
	v := p.v
	empty := func() bool { return len(p.displayedItems()) == emptyCount }
	noMatches := func() bool {
		return empty() && len(p.pages) > emptyCount && !p.pages[firstIndex].Partial &&
			!p.localBusy.Get() && !p.localFailed.Get() && p.notice.Get().message == emptyString &&
			app.ClassifySearch(v.input.Get()).Kind == app.SearchKeyword
	}
	panel := func() bool {
		if p.exactInput() {
			return !p.hasExactResult()
		}
		if p.filter.empty.Get() {
			return false
		}
		return empty() && (p.notice.Get().title != emptyString || noMatches() ||
			(len(p.pages) == emptyCount && !p.localFailed.Get() && p.matches.Get().Suggestion == emptyString &&
				app.ClassifySearch(v.input.Get()).Kind != app.SearchInvalid))
	}
	ui.Column().Style(projectPanel, pageFill, s.Overflow(s.Clip)).Children(func() {
		ui.Show(func() bool { return p.loading.Get() != emptyCount || p.filter.busy.Get() }, func() {
			ui.Shortcut(noModifiers, ui.KeyEscape, p.cancelWait)
		})
		ui.Row().Hidden(func() bool { return p.showResultsMotion() || panel() }).Style(rowStyle, projectDivider, s.Height(dip46), s.Shrink(dip0), s.Background(projectHeaderFill), s.Padding(dip0, projectInset)).Children(func() {
			ui.Text(v.tr(keyProjectHeading)).Style(labelStyle, s.FontSize(fontSize14), s.FontWeight(s.Semibold), s.Shrink(dip0))
			ui.Show(func() bool { return p.resultCount() != emptyString }, func() {
				ui.Text(p.resultCount).Style(captionStyle, s.Font(monospaceFont), s.TextColor(accentText), s.Background(projectBadgeFill), s.Padding(dip3, dip9), s.Radius(dip12), s.SingleLine(true), s.Shrink(dip0))
			})
			ui.Text(p.status).Style(captionStyle, flexible, s.TextAlign(s.End), s.SingleLine(true)).TooltipTruncated()
			ui.Show(func() bool { return !panel() && !p.waitingLong() && p.matches.Get().Suggestion != emptyString }, func() {
				p.suggestionButton(s.Of(quietButtonStyle, s.TextColor(accentText)))
			})
			ui.Show(func() bool {
				return p.retry.Get() == firstMenuPage && p.loading.Get() == emptyCount && p.choosing.Get() == unsetID
			}, func() {
				ui.Button(v.tr(keyAssetRetry)).Style(controlStyle).OnClick(func() { p.fetch(firstMenuPage) })
			})
		})
		ui.Show(p.showResultsMotion, p.searchOrbit)
		ui.Show(p.hasExactResult, p.exactRow)
		ui.Show(func() bool { return p.filter.empty.Get() && empty() && !p.showResultsMotion() }, func() {
			ui.Column().Style(pageFill, ui.LiveOpacity(p.arrival), s.Justify(s.Center), s.Align(s.Center), s.Gap(dip10)).Children(func() {
				ui.Text(v.tr(keyFilterEmpty)).Hidden(p.filter.busy.Get).Style(bodyStyle, s.TextColor(s.Palette.TextMuted))
				ui.Show(func() bool { return p.hasMoreProjects() }, p.pageFooter)
			})
		})
		ui.Show(func() bool { return panel() && !p.showResultsMotion() }, func() {
			ui.Show(func() bool { return p.notice.Get().title != emptyString }, p.failurePanel, func() {
				ui.Show(noMatches, p.noMatchesPanel, p.startPanel)
			})
		})
		ui.Column().Hidden(func() bool { return p.showResultsMotion() || empty() }).
			Disabled(func() bool { return len(p.matches.Get().Items) == emptyCount }).DimDisabled(false).
			Style(pageFill, ui.LiveOpacity(p.arrival)).Children(func() {
			p.list = v.projectList(p.displayedItems, p.choosing.Get, p.choose)
		})
		ui.Show(func() bool {
			return empty() && !p.showResultsMotion() && !panel() && !p.localBusy.Get() &&
				len(p.pages) == emptyCount && app.ClassifySearch(v.input.Get()).Kind == app.SearchKeyword
		}, func() {
			ui.Column().Style(pageFill, ui.LiveOpacity(p.arrival), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
				ui.Text(v.tr(keyProjectPrompt)).Style(bodyStyle, s.TextColor(s.Palette.TextMuted))
			})
		})
		ui.Show(func() bool {
			return p.loading.Get() > firstMenuPage && p.waitingLong() || p.filter.appending() && p.filter.phase.Get() == searchSlow
		}, p.slowSearchStrip)
		ui.Show(func() bool { return !p.showResultsMotion() && p.matches.Get().MoreLocal }, func() {
			ui.Button(v.tr(keyProjectExpand)).Style(controlStyle, s.AlignSelf(s.Center), s.Margin(dip8)).OnClick(func() { p.expanded = true; p.merge() })
		})
	})
	ui.DialogFor(p.picker, p.pickVersion)
	ui.DialogFor(p.detail, p.inspector)
	ui.Dialog(p.exactOpen, func(panel ui.Element) { p.inspector(nil, panel) })
}

// Keep the footer mounted while its request is running, even on a partial
// page retry. A failed first search has no list and retries in the header.
func (p *projectSearch) nextPage() int {
	p.matches.Get()
	if page := p.retry.Get(); page > firstMenuPage {
		return page
	}
	return nextSearchPage(p.pages)
}

func nextSearchPage(pages []github.SearchPage) int {
	n := len(pages)
	if n == emptyCount || n >= github.SearchMaxPage {
		return emptyCount
	}
	if last := pages[n-lastIndexOffset]; last.More && !last.Partial {
		return n + menuPageStep
	}
	return emptyCount
}

func (p *projectSearch) hasMoreProjects() bool {
	next := p.nextPage()
	if p.filter.scope() != scopeAssets {
		return next != emptyCount
	}
	if p.filter.busy.Get() {
		return p.filter.appending()
	}
	if p.filter.available > p.filter.limit || p.retry.Get() > firstMenuPage {
		return true
	}
	return next != emptyCount && !p.filter.unknown.Get() && p.filter.interrupted.Get() == nil && len(p.matches.Get().Items) >= p.filter.limit
}

func (p *projectSearch) moreProjects() {
	if p.filter.busy.Peek() || p.loading.Peek() != emptyCount {
		return
	}
	if projectScope(p.filter.tab.Peek()) == scopeAssets && p.retry.Peek() == emptyCount {
		p.filter.limit += github.SearchPageSize
		p.refreshFilter()
		return
	}
	if next := p.nextPage(); next != emptyCount {
		p.fetch(next)
	}
}

func (p *projectSearch) pageFooter() {
	v := p.v
	loading := func() bool { return p.loading.Get() > firstMenuPage || p.filter.appending() }
	label := func() string {
		if loading() {
			return v.tr(keyProjectLoading)()
		}
		if p.retry.Get() > firstMenuPage {
			return v.tr(keyAssetRetry)()
		}
		return v.tr(keyProjectMore)()
	}
	ui.Row().Style(rowStyle, s.Justify(s.Center), s.Padding(dip4, dip0)).Children(func() {
		ui.Button(emptyString).Label(label).Busy(loading).Disabled(func() bool {
			return p.choosing.Get() != unsetID || p.loading.Get() != emptyCount || p.filter.busy.Get()
		}).DimDisabled(false).Style(titleButtonStyle, s.Width(dip116), s.Height(dip36), s.Padding(dip0),
			s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(dip4),
			s.Cursor(s.CursorPointer), s.TextColor(accentText.Alpha(ratio0p88))).OnClick(p.moreProjects).Children(func() {
			ui.Show(func() bool { return loading() && !v.window.Preferences().ReduceMotion }, projectLoadingWave, func() {
				ui.Text(label).Style(s.FontSize(fontSize13), s.FontWeight(s.Medium), s.SingleLine(true))
				ui.Show(func() bool { return !loading() && p.retry.Get() <= firstMenuPage }, func() {
					ui.Icon(icons.Must(iconArrowDownS)).Style(s.Width(dip16), s.Height(dip16))
				})
			})
		})
	})
}

const (
	projectWaveDots   = 5
	projectWavePeriod = 900 * time.Millisecond
	projectWaveLag    = 120 * time.Millisecond
)

func projectLoadingWave() {
	elapsed := ui.NewSignal(time.Duration(noDelay))
	ui.OnFrame(func(f ui.Frame) bool {
		elapsed.Set((elapsed.Peek() + f.Delta) % projectWavePeriod)
		return true
	})
	ui.Row().AccessHidden(true).Style(s.Align(s.Center), s.Gap(dip4)).Children(func() {
		for i := range projectWaveDots {
			ui.Box().Style(s.Width(dip5), s.Height(dip5), s.Radius(dip3), s.Background(accentText), ui.LivePose(func() s.Transform {
				t := elapsed.Get() - time.Duration(i)*projectWaveLag
				phase := fullCircleFactor * math.Pi * float64(t) / float64(projectWavePeriod)
				return s.Transform{Y: -dip4 * float32(math.Sin(phase))}
			}))
		}
	})
}

func (p *projectSearch) pickVersion(pick *projectPicker, panel ui.Element) {
	v := p.v
	choice := pick.choice
	list := ui.NewSignalFunc(pick.list, nil)
	busy := ui.NewSignal(false)
	closePicker := func() { p.picker.Set(nil) }
	ctx, cancel := context.WithCancel(v.ctx)
	ui.OnCleanup(cancel)
	panel.Style(v.readingDialog(detailMotion), s.Width(dip440))
	line(func() {
		ui.Text(func() string {
			key := keyProjectChoosePreview
			if len(list.Get().Items) == emptyCount {
				key = keyProjectChoose
			}
			for _, r := range list.Get().Items {
				if !assetmatch.IsPreview(r) {
					key = keyProjectChoose
					break
				}
			}
			return v.tr(key)()
		}).Style(dialogTitleStyle, flexible)
		iconButton(iconClose, v.tr(keyDismiss), closePicker)
	})
	ui.Text(choice.Owner+pathSlash+choice.Repo).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
	ui.DynamicOn(func() int { return list.Get().Number }, func(_ int) {
		rows := list.Peek().Items
		if len(rows) == emptyCount {
			ui.Text(v.tr(keyProjectEmptyPage)).Style(captionStyle)
			return
		}
		scrollView().Style(insetScrollStyle, s.Height(float32(min(len(rows), visibleReleaseRows)*dip36))).Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				for _, r := range rows {
					ui.Button(emptyString).Label(r.Tag).Style(quietButtonStyle, s.Width(s.Fill), s.Height(dip36), s.Shrink(dip0)).Disabled(busy.Get).OnClick(func() {
						if p.picker.Peek() == pick {
							p.lookup(choice, app.Project{}, r.Tag, false)
						}
					}).Children(func() {
						ui.Text(r.Tag).Style(versionStyle, flexible, s.SingleLine(true)).TooltipTruncated()
						if assetmatch.IsPreview(r) {
							ui.Text(v.tr(keyReleasePreview)).Style(captionStyle)
						}
					})
				}
			})
		})
	})
	load := func(step int) {
		current := list.Peek()
		busy.Set(true)
		v.work(func() {
			next, err := choice.Menu(ctx, current.Number+step, current.Size)
			v.post(func() {
				if ctx.Err() != nil || p.picker.Peek() != pick {
					return
				}
				busy.Set(false)
				if err != nil {
					closePicker()
					p.choiceFailed(err)
					return
				}
				if !choice.Valid() {
					closePicker()
					return
				}
				if next.ConfirmedEmpty {
					closePicker()
					p.noRelease()
					return
				}
				list.Set(next)
			})
		})
	}
	ui.Show(func() bool { return list.Get().Number > firstMenuPage || list.Get().More }, func() {
		line(func() {
			v.ioButton(v.tr(keyReleasePrevious), func() { load(-menuPageStep) }).Style(controlStyle).Disabled(func() bool { return busy.Get() || list.Get().Number == firstMenuPage })
			space()
			ui.Text(func() string { return fmt.Sprint(list.Get().Number) }).Style(captionStyle)
			space()
			v.ioButton(v.tr(keyReleaseNext), func() { load(menuPageStep) }).Style(controlStyle).Disabled(func() bool { return busy.Get() || !list.Get().More || list.Get().Number >= github.MaxPickerPage })
		})
	})
}
