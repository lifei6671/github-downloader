package main

import (
	"context"
	"errors"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/readme"
	shared "github.com/lifei6671/github-downloader/internal/ui"
)

const (
	readerBudget   = "android_reader_budget"
	readerCooldown = "android_reader_cooldown"
	readerImage    = "android_reader_image"
	readerCopyCode = "release_copy_code"
	readerMissing  = "android_reader_missing"
	readerLarge    = "android_reader_large"
	readerStale    = "android_reader_stale"
)

type detailReader struct {
	phone  *phone
	viewer *shared.MobileReader
}

func (p *phone) newDetailReader(ctx context.Context, target readme.Target) *detailReader {
	viewer := shared.NewMobileReader(ctx, p.app.Introductions, target, shared.ReaderOptions{
		Text: p.tr, Open: p.openExternal, Preview: p.readerPreview, Code: p.readerCode, Failure: p.readerFailure, ImageFailure: func(err error) { p.actionError(p.failureMessage(err, readerImage)) },
	})
	return &detailReader{p, viewer}
}

func (d *detailReader) intro() {
	d.viewer.Introduction(func(tools shared.ReaderTools) {
		if tools.Refresh == nil {
			d.toolbar(tools, nil)
			return
		}
		d.toolbar(tools, func() {
			iconButton(d.phone.tr(labelRefresh), toolSize, tools.Refresh).Style(glassCard, s.Width(toolSize), s.Radius(pill)).Disabled(tools.Loading).Children(func() {
				if tools.Loading {
					loadingIndicator(iconSide)
				} else {
					iconGlyph(detailRefreshIcon, settingIconSize, blue)
				}
			})
		})
	})
}

func (d *detailReader) notes(r github.Release, refresh func(), busy *ui.Signal[bool]) {
	d.viewer.ReleaseNotes(r, d.phone.app.GitHub.AccountGeneration, func(tools shared.ReaderTools) {
		tools.Original = d.phone.tr(readerSource)
		d.toolbar(tools, refresh)
		if strings.TrimSpace(r.Body) != emptyString {
			ui.Row().Style(line, sectionEntrance(first)).Children(func() {
				ui.Text(r.Tag).Style(detailSectionTitle, flex, s.SingleLine(true)).TruncateMiddle()
				if !r.PublishedAt.IsZero() {
					ui.Text(r.PublishedAt.UTC().Format(time.DateOnly)).Style(muted)
				}
			})
		}
	})
	if strings.TrimSpace(r.Body) == emptyString {
		ui.Show(func() bool { return !busy.Get() }, func() { ui.Text(d.phone.tr(labelDetailEmpty)).Style(detailBody) })
	}
}

const (
	readerRetranslate = "android_reader_retranslate"
	readerProvider    = "android_reader_provider"
	readerSource      = "android_reader_source"
	readerTranslated  = "android_reader_translated"
	readerDocument    = "android_reader_document"
	readerTranslating = "android_reader_translating"
	readerLanguage    = "intro_language"
	readerDropdown    = "arrow-down-s"
	readerPopupWidth  = 212
)

func (d *detailReader) toolbar(tools shared.ReaderTools, refresh func()) {
	p := d.phone
	ui.Row().Style(glassCard, line, s.Wrap(true), s.Gap(smallGap), s.PaddingX(apkGapSM), s.PaddingY(apkGapXS), s.MinHeight(touch), sectionEntrance(first)).Children(func() {
		switch {
		case tools.Translating:
			loadingIndicator(settingIconSize)
			progress := tools.Progress
			if progress == emptyString {
				progress = p.tr(readerTranslating)
			}
			ui.Text(progress).Style(settingHint, flex, s.TextColor(blue))
			if tools.Toggle.Click != nil {
				compact(tools.Toggle.Label, false, tools.Toggle.Click)
			}
			compact(tools.Action.Label, false, tools.Action.Click)
		case tools.HasTranslation:
			ui.Row().Style(s.Background(panel), s.Radius(apkGapSM), s.Padding(segmentInset)).Children(func() {
				for _, key := range []string{readerSource, readerTranslated} {
					active := (key == readerTranslated) == tools.ShowingTranslation
					bg, fg := s.Transparent, settingInk
					if active {
						bg, fg = blueSoft, blue
					}
					ui.Row().Role(ui.RoleButton).Label(p.tr(key)).AccessSelected(func() bool { return active }).Style(pillPress, s.Background(bg), s.Radius(smallGap), s.PaddingX(apkGapSM), s.MinWidth(touch), s.Justify(s.Center), s.MinHeight(toolSize), s.HitSlopY(smallGap), s.Align(s.Center)).OnClick(func() {
						if !active {
							tools.Action.Click()
						}
					}).Children(func() {
						ui.Text(p.tr(key)).Style(settingHint, s.TextColor(fg), s.FontWeight(s.Semibold))
					})
				}
			})
			ui.Box().Style(flex)
			d.choices(p.tr(readerRetranslate), tools.Engines, false, true)
			if tools.Resume.Click != nil {
				compact(tools.Resume.Label, false, tools.Resume.Click)
			}
		default:
			if len(tools.Languages) > first {
				d.choices(p.tr(readerLanguage), tools.Languages, tools.Loading, true)
				if len(tools.Engines) == first && !tools.Loading {
					ui.Text(p.tr(readerDocument)).Style(muted)
				}
			} else if tools.Original != emptyString {
				ui.Text(tools.Original).Style(settingHint, s.SingleLine(true), s.Shrink(one))
			}
			ui.Box().Style(flex)
			if tools.Action.Click != nil {
				ui.Row().Style(s.Background(blueSoft), s.Radius(apkGapSM), s.Align(s.Center)).Children(func() {
					ui.Row().Role(ui.RoleButton).Label(tools.Action.Label).Style(pillPress, s.MinHeight(toolSize), s.HitSlopY(smallGap), s.Align(s.Center), s.Gap(apkGapXS), s.PaddingX(apkGapSM)).OnClick(tools.Action.Click).Children(func() {
						iconGlyph(languageIcon, pad, blue)
						ui.Text(tools.Action.Label).Style(settingHint, s.TextColor(blue), s.FontWeight(s.Semibold))
					})
					d.choices(p.tr(readerProvider), tools.Engines, false, false)
				})
			}
		}
		if refresh != nil && !tools.Translating {
			refresh()
		}
	})
	if tools.Notice != emptyString {
		ui.Text(tools.Notice).Style(muted)
	}
}

func (d *detailReader) choices(title string, options []shared.ReaderChoice, disabled, showValue bool) {
	open := ui.NewSignal(false)
	var current string
	for _, item := range options {
		if item.Selected {
			current = item.Label
		}
	}
	anchor := ui.Row().Role(ui.RoleButton).Label(title+space+current).Disabled(disabled).Style(pillPress, s.Align(s.Center), s.Justify(s.Center), s.Gap(apkGapXS), s.MinWidth(touch), s.MinHeight(toolSize), s.HitSlopY(smallGap), s.PaddingX(apkGapXS), s.MaxWidth(readerPopupWidth)).OnClick(func() { open.Set(!open.Peek()) })
	anchor.Children(func() {
		if showValue {
			ui.Text(current).Style(settingHint, s.SingleLine(true), s.Shrink(one), s.FontWeight(s.Semibold))
		}
		iconGlyph(readerDropdown, pad, blue)
	})
	ui.PopoverBase(anchor, open, func(panelBox ui.Element) {
		panelBox.Style(s.Width(readerPopupWidth), s.Padding(apkGapSM), s.Gap(apkGapXS), s.Radius(pad), s.Background(panel), s.BorderWidth(hairline), s.BorderColor(rule), toastMotion, s.Shadow(s.BoxShadow{Y: smallGap, Blur: pad, Color: s.Hex(canvasDark).Alpha(navShadow)})).Children(func() {
			ui.Text(title).Style(muted, s.PaddingX(apkGapSM))
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(emptyHeight)).Children(func() {
				for _, item := range options {
					bg, fg := s.Transparent, ink
					if item.Selected {
						bg, fg = blueSoft, blue
					}
					ui.Row().Role(ui.RoleButton).Label(item.Label).AccessSelected(func() bool { return item.Selected }).Style(line, panelPress, s.MinHeight(touch), s.Radius(apkGapSM), s.PaddingX(apkGapSM), s.Background(bg)).OnClick(func() {
						open.Set(false)
						if !item.Selected {
							item.Click()
						}
					}).Children(func() {
						ui.Text(item.Label).Style(settingHint, flex, s.TextColor(fg), s.SingleLine(true)).TruncateMiddle()
						if item.Selected {
							iconGlyph(sortCheck, pad, blue)
						}
					})
				}
			})
		})
	})
}

func (p *phone) readerCode(block *markdown.CodeBlockView) {
	ui.Column().Style(glassCard, s.Padding(gap), s.Gap(apkGapXS)).Children(func() {
		ui.Row().Style(line).Children(func() {
			ui.Text(block.Language).Style(muted, flex, s.SingleLine(true))
			feedback := p.actionFeedback(readerCopyCode)
			feedback.confirm = true
			iconButton(p.tr(readerCopyCode), toolSize, func() {
				feedback.run(func(done func(string)) {
					feedback.view.WriteClipboardThen(block.Code(), func(err error) {
						if err != nil {
							done(p.tr(taskCopyFailed))
							return
						}
						done(emptyString)
					})
				})
			}).Disabled(func() bool { return feedback.busy() || block.Open() }).Children(func() {
				ui.DynamicOn(feedback.transient, func(phase iconPhase) {
					feedbackGlyph(titleSize, phase, func() { iconGlyph(taskCopyIcon, titleSize, blue) })
				})
			})
		})
		block.Body()
	})
}

func (p *phone) readerPreview(open *ui.Signal[bool], content func()) {
	ui.DialogBase(open, func(back, box ui.Element) {
		back.Style(s.Background(s.Hex(canvasDark)))
		box.Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Background(s.Hex(canvasDark)))
		content()
		iconButton(p.tr(labelClose), touch, func() { open.Set(false) }).Style(s.Position(s.Absolute), s.Top(pad), s.Right(pad), s.Background(panel)).Children(func() { iconGlyph(closeIcon, iconSide, ink) })
	})
}

func (p *phone) readerFailure(err error, fallback string) {
	switch {
	case errors.Is(err, network.ErrBudget):
		if until := network.RetryAt(err); until.After(time.Now()) {
			p.actionError(p.retryNotice(readerBudget, until))
			return
		}
	case errors.Is(err, readme.ErrLimited):
		fallback = readerCooldown
	case errors.Is(err, readme.ErrMissing):
		fallback = readerMissing
	case errors.Is(err, readme.ErrStale):
		fallback = readerStale
	case errors.Is(err, readme.ErrLarge), errors.Is(err, network.ErrSubscriptionPageSize):
		fallback = readerLarge
	}
	p.actionError(p.failureMessage(err, fallback))
}
