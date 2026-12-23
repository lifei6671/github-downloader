package ui

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
)

const subTab = "sub_tab"

type ruleFields struct {
	original                 assetmatch.Rule
	id                       string
	os, arch, build, pattern *ui.Signal[string]
	enabled, open, any       *ui.Signal[bool]
	conditionsOpen           *ui.Signal[bool]
	name                     *ui.Signal[string]
	ext, include, exclude    *ui.Signal[string]
	policy                   *ui.Signal[assetmatch.MatchPolicy]
}

func editRule(r assetmatch.Rule) *ruleFields {
	if r.ID == emptyString {
		r.ID = rand.Text()
	}
	if r.Policy == emptyString {
		r.Policy = assetmatch.All
	}
	return &ruleFields{id: r.ID, original: r,
		conditionsOpen: ui.NewSignal(r.Conditions != (assetmatch.Conditions{})),
		os:             ui.NewSignal(strings.Join(r.Values(assetmatch.OperatingSystem), ruleValueSeparator)), arch: ui.NewSignal(strings.Join(r.Values(assetmatch.Architecture), ruleValueSeparator)), build: ui.NewSignal(strings.Join(r.Values(assetmatch.BuildType), ruleValueSeparator)), pattern: ui.NewSignal(r.Pattern),
		enabled: ui.NewSignal(r.Enabled), open: ui.NewSignal(true), name: ui.NewSignal(r.Name), any: ui.NewSignal(r.AnyKeyword), ext: ui.NewSignal(strings.Join(append([]string{r.Extension}, r.OtherExtensions...), ruleValueSeparator)), include: ui.NewSignal(strings.Join(r.Include, ruleValueSeparator)), exclude: ui.NewSignal(strings.Join(r.Exclude, ruleValueSeparator)), policy: ui.NewSignal(r.Policy)}
}

func (f *ruleFields) value() assetmatch.Rule {
	ext, extra := emptyString, []string(nil)
	if exts := assetmatch.Keywords(f.ext.Get()); len(exts) > emptyCount {
		ext = exts[firstIndex]
		if len(exts) > singleItem {
			extra = exts[secondIndex:]
		}
	}
	rule := assetmatch.Rule{ID: f.id, Conditions: assetmatch.Conditions{Pattern: f.pattern.Get()},
		AnyKeyword: f.any.Get(), OtherExtensions: extra, Name: f.name.Get(), Enabled: f.enabled.Get(), Extension: ext, Include: assetmatch.Keywords(f.include.Get()), Exclude: assetmatch.Keywords(f.exclude.Get()), Policy: f.policy.Get()}
	rule.SetValues(assetmatch.OperatingSystem, assetmatch.Keywords(f.os.Get()))
	rule.SetValues(assetmatch.Architecture, assetmatch.Keywords(f.arch.Get()))
	rule.SetValues(assetmatch.BuildType, assetmatch.Keywords(f.build.Get()))
	if f.original.Expected != nil && !f.original.SameCriteria(rule) {
		// Inputs retain the user's spelling after save (e.g. .APK or x64).
		// Compare the same canonical criteria that SaveSubscription stores.
		normalized, err := assetmatch.NormalizeRules([]assetmatch.Rule{rule})
		if err != nil || !f.original.SameCriteria(normalized[firstIndex]) {
			return rule
		}
	}
	rule.Expected = f.original.Expected
	return rule
}

type subEditor struct {
	verified                           *ui.Signal[*github.Release]
	history                            *ui.Signal[*app.HistoryBatch]
	showHistory, generate, matchedOnly *ui.Signal[bool]
	saved                              *ui.Signal[int64]
	backfill                           *ui.Signal[bool]
	anchor                             *ui.Signal[int64]
	enabled, rematch                   *ui.Signal[bool]
	status                             *ui.Signal[*app.SubscriptionResult]
	config                             app.Subscription
	fields                             *ui.Signal[[]*ruleFields]
	channel                            *ui.Signal[app.SubscriptionChannel]
	mode                               *ui.Signal[app.SubscriptionMode]
	start                              *ui.Signal[app.SubscriptionStart]
	layout                             *ui.Signal[app.SubscriptionLayout]
	dir, count, mib                    *ui.Signal[string]
	busy, advanced                     *ui.Signal[bool]
	message                            *ui.Signal[string]
}

func newSubEditor(cfg app.Subscription, advanced *ui.Signal[bool]) *subEditor {
	var fields []*ruleFields
	for _, r := range cfg.Rules() {
		f := editRule(r)
		f.open.Set(len(cfg.Rules()) == singleItem)
		fields = append(fields, f)
	}
	return &subEditor{
		verified: ui.NewSignal[*github.Release](nil),
		history:  ui.NewSignal[*app.HistoryBatch](nil), showHistory: ui.NewSignal(false), generate: ui.NewSignal(false), matchedOnly: ui.NewSignal(false), saved: ui.NewSignal(cfg.Revision),
		backfill: ui.NewSignal(cfg.Backfill), anchor: ui.NewSignal(cfg.InitialReleaseID),
		config: cfg, fields: ui.NewSignalFunc(fields, nil), channel: ui.NewSignal(cfg.Channel), mode: ui.NewSignal(cfg.Mode),
		start: ui.NewSignal(cfg.Start), layout: ui.NewSignal(cfg.Layout), dir: ui.NewSignal(cfg.Directory),
		count: ui.NewSignal(strconv.Itoa(cfg.MaxFiles)), mib: ui.NewSignal(strconv.FormatInt(cfg.MaxBytes>>mibShift, decimalBase)),
		busy: ui.NewSignal(false), advanced: advanced, message: ui.NewSignal(emptyString),
		enabled: ui.NewSignal(cfg.Enabled), rematch: ui.NewSignal(false), status: ui.NewSignal[*app.SubscriptionResult](nil),
	}
}

func (e *subEditor) rules() []assetmatch.Rule {
	result := []assetmatch.Rule{}
	for _, f := range e.fields.Get() {
		result = append(result, f.value())
	}
	return result
}

func (e *subEditor) addSelection(release github.Release, rules []assetmatch.Rule) bool {
	bound, err := assetmatch.Capture(release, rules)
	if err != nil {
		e.message.Set(keyInvalidSelection)
		return false
	}
	return e.add(bound...)
}

const keyInvalidSelection = "sub_invalid"

func (e *subEditor) add(rules ...assetmatch.Rule) bool {
	if len(e.fields.Peek())+len(rules) > assetmatch.MaxRules {
		e.message.Set(keyInvalidSelection)
		return false
	}
	e.message.Set(emptyString)
	fields := slices.Clone(e.fields.Peek())
	for _, r := range rules {
		r.ID = emptyString
		fields = append(fields, editRule(r))
	}
	e.fields.Set(fields)
	return true
}

func (v *desktopShell) subscriptionTab(entry, repo int64, tab *ui.Signal[string], release func() github.Release, suggest *ui.Signal[*github.Asset], advanced *ui.Signal[bool]) {
	ctx, cancel := context.WithCancel(v.ctx)
	ui.OnCleanup(cancel)
	editor := ui.NewSignal[*subEditor](nil)
	loading := ui.NewSignal(false)
	load := func() {
		if loading.Peek() || editor.Peek() != nil {
			return
		}
		loading.Set(true)
		v.work(func() {
			cfg, err := v.app.Subscription(ctx, entry, repo)
			var status app.SubscriptionResult
			var batch app.HistoryBatch
			if err == nil {
				batch, err = v.app.History(ctx, repo)
			}
			if err == nil && cfg.Enabled {
				status, err = v.app.SubscriptionStatus(ctx, repo)
			}
			v.post(func() {
				if ctx.Err() != nil {
					return
				}
				loading.Set(false)
				if err != nil {
					v.report(err)
					return
				}
				e := newSubEditor(cfg, advanced)
				if batch.ID != emptyString {
					e.history.Set(&batch)
				}
				e.status.Set(&status)
				editor.Set(e)
			})
		})
	}
	// Register on first visit, not when merely opening an application.
	ui.Watch(v.subscriptionNotice.Get, func(r, _ *app.SubscriptionResult) {
		if r != nil && r.EntryID == entry && editor.Peek() != nil {
			editor.Peek().status.Set(r)
		}
	})
	ui.Watch(tab.Get, func(key, _ string) {
		if key == subTab {
			load()
		}
	})
	type suggestion struct {
		editor *subEditor
		asset  *github.Asset
	}
	ui.Watch(func() suggestion { return suggestion{editor.Get(), suggest.Get()} }, func(s, _ suggestion) {
		if s.editor != nil && s.asset != nil {
			suggest.Set(nil)
			v.prepareRules(ctx, s.editor, release, s.asset)
		}
	})
	ui.Show(func() bool { return tab.Get() == subTab }, func() {
		ui.DynamicOn(editor.Get, func(e *subEditor) {
			if e == nil {
				ui.Show(loading.Get, func() { ui.Text(v.tr(keySubLoad)).Style(captionStyle) }, func() { ui.Button(v.tr(keySubTry)).Style(controlStyle).OnClick(load) })
				return
			}
			v.subscriptionForm(ctx, e, release, func() {
				restored := newSubEditor(e.config, advanced)
				restored.status.Set(e.status.Peek())
				restored.history.Set(e.history.Peek())
				editor.Set(restored)
			})
		})
	})
}

func (v *desktopShell) subscriptionForm(ctx context.Context, e *subEditor, source func() github.Release, reset func()) {
	verified := func() bool {
		current, full := source(), e.verified.Get()
		return full != nil && current.Tag == full.Tag && (current.ID == full.ID || current.ID == unsetID)
	}
	release := func() github.Release {
		if verified() {
			return *e.verified.Get()
		}
		return source()
	}
	rematchID := func() int64 {
		e.saved.Get()
		cfg := e.config
		cfg.Channel, cfg.Mode, cfg.Start = e.channel.Get(), e.mode.Get(), e.start.Get()
		cfg.InitialReleaseID = e.anchor.Get()
		if cfg.Mode == app.ModeAll && e.config.Mode == app.ModeLatest && !cfg.Activated.IsZero() {
			if !e.backfill.Get() && cfg.Start != app.StartHistory {
				return unsetID
			}
			cfg.ArchiveFrom = time.Time{}
		}
		r := release()
		for _, card := range v.cards.Get() {
			if card.ID == cfg.EntryID && card.RepositoryID == cfg.RepositoryID &&
				cfg.CanRematch(r, card.Latest, v.prefs.Get().Library.IncludePrereleases, e.status.Get()) {
				return r.ID
			}
		}
		return unsetID
	}
	settingsChanged := ui.NewMemo(func() bool {
		e.saved.Get()
		c := e.config
		if c.Channel != e.channel.Get() || c.Mode != e.mode.Get() ||
			c.Start != e.start.Get() || c.Layout != e.layout.Get() || c.Directory != strings.TrimSpace(e.dir.Get()) ||
			e.count.Get() != strconv.Itoa(c.MaxFiles) || e.mib.Get() != strconv.FormatInt(c.MaxBytes>>mibShift, decimalBase) ||
			c.Backfill != e.backfill.Get() || e.rematch.Get() || e.start.Get() == app.StartHistory && c.InitialReleaseID != e.anchor.Get() {
			return true
		}
		if len(e.fields.Get()) == emptyCount {
			return len(c.Rules()) != emptyCount
		}
		rules, err := assetmatch.NormalizeRules(e.rules())
		return err != nil || !reflect.DeepEqual(c.Rules(), rules)
	})
	save := func() {
		if e.busy.Peek() {
			return
		}
		cfg := e.config
		cfg.Enabled = e.enabled.Peek()
		// Revoking an existing authorization needs only the local revision
		// check. Never recapture expectations from a different preview here.
		disableOnly := e.config.Enabled && !cfg.Enabled && !settingsChanged.Get()
		cfg.Channel, cfg.Mode, cfg.Start, cfg.Layout, cfg.Directory = e.channel.Peek(), e.mode.Peek(), e.start.Peek(), e.layout.Peek(), strings.TrimSpace(e.dir.Peek())
		count, err1 := strconv.Atoi(e.count.Peek())
		if err1 != nil || count < minFiles {
			e.message.Set(keyInvalidSelection)
			return
		}
		cfg.MaxFiles = count
		if e.mib.Peek() != strconv.FormatInt(cfg.MaxBytes>>mibShift, decimalBase) {
			mib, err := strconv.ParseInt(e.mib.Peek(), decimalBase, subscriptionMiBBits)
			if err != nil || mib < minMiB {
				e.message.Set(keyInvalidSelection)
				return
			}
			cfg.MaxBytes = mib << mibShift
		}
		rules := e.rules()
		snapshot := release()
		origin := source()
		if !disableOnly && origin.RepositoryID != unsetID && origin.RepositoryID != cfg.RepositoryID {
			e.message.Set(keyIdentityChanged)
			return
		}
		capture := verified() || snapshot.Provider == sourceOfficialAPI
		var rematch []int64
		if id := rematchID(); e.rematch.Peek() && id != unsetID {
			rematch = []int64{id}
		}
		cfg.Backfill = e.backfill.Peek()
		if cfg.Start == app.StartHistory {
			cfg.InitialReleaseID = e.anchor.Peek()
		}
		e.busy.Set(true)
		v.work(func() {
			var err error
			if disableOnly {
				rules = cfg.Rules()
			} else {
				err = v.app.VerifySubscriptionRepository(ctx, cfg)
			}
			if err == nil && capture && !disableOnly {
				rules, err = assetmatch.Capture(snapshot, rules)
			}
			var updated app.Subscription
			if err == nil {
				updated, err = v.app.SaveSubscription(ctx, cfg, rules, rematch)
			}
			if err == nil && v.app.Library != nil {
				v.app.Library.Notify()
			}
			v.post(func() {
				if ctx.Err() != nil {
					return
				}
				e.busy.Set(false)
				if err != nil {
					if quotaLimited(err) {
						e.message.Set(keyCheckLimited)
						return
					}
					if errors.Is(err, github.ErrSubscriptionIdentity) {
						e.message.Set(keyIdentityChanged)
						return
					}
					e.message.Set(keyInvalidSelection)
					return
				}
				e.config = updated
				savedRules := updated.Rules()
				for i, f := range e.fields.Peek() {
					if i < len(savedRules) && f.id == savedRules[i].ID {
						f.original = savedRules[i]
					}
				}
				e.saved.Set(updated.Revision)
				if !updated.Enabled {
					e.status.Set(&app.SubscriptionResult{})
				}
				e.rematch.Set(false)
				e.message.Set(keySubSaved)
			})
		})
	}

	dirty := ui.NewMemo(func() bool {
		e.saved.Get()
		return e.config.Enabled != e.enabled.Get() || settingsChanged.Get()
	})
	ui.Watch(e.mode.Get, func(mode, _ app.SubscriptionMode) {
		if mode == app.ModeLatest && e.start.Peek() == app.StartHistory {
			e.start.Set(app.StartFuture)
		}
	})
	ui.Watch(rematchID, func(_, _ int64) { e.rematch.Set(false) })
	preview := ui.NewMemoFunc(func() *assetmatch.Preview {
		p, err := assetmatch.MatchSubscription(release(), e.rules(), verified())
		if err != nil || p.Overflow {
			return nil
		}
		return &p
	}, nil)
	active := func() int {
		n := firstIndex
		for _, f := range e.fields.Get() {
			if f.enabled.Get() {
				n++
			}
		}
		return n
	}
	ui.Row().Style(rowStyle, s.Shrink(dip0), s.Padding(dip8, dip14), s.Radius(dip10), s.Background(insetColor)).Children(func() {
		preferenceSwitch(e.enabled).Label(v.tr(keySubEnabled)).Disabled(e.busy.Get).OnChange(func() { e.message.Set(emptyString) })
		ui.Text(func() string {
			if e.enabled.Get() {
				return v.tr(keySubOn)()
			}
			return v.tr(keySubDraftMode)()
		}).Style(labelStyle)
		status := ui.NewMemo(func() string {
			e.saved.Get()
			if !e.enabled.Get() {
				return keySubOff
			}
			if !e.config.Enabled {
				return keySubDirty
			}
			// Both the inspector and the asset shortcut can remain open
			// while tracking changes. Do not rebuild the editor or its draft.
			cards := v.cards.Get()
			for i := range cards {
				if cards[i].ID == e.config.EntryID && cards[i].RepositoryID == e.config.RepositoryID {
					if !cards[i].Tracking {
						return keyTrackingPaused
					}
					break
				}
			}
			prefs := v.prefs.Get()
			if prefs.PauseSubscriptions {
				return keySubPause
			}
			if !prefs.Library.Auto {
				return keySubPausedAuto
			}
			return keySubRunning
		})
		ui.Text(func() string { return v.tr(status.Get())() }).Style(s.Dynamic(func() s.Attr {
			if status.Get() == keySubRunning {
				return subSuccess
			}
			return badgeStyle(s.Palette.TextMuted, panelColor)
		}))
		ui.Text(func() string { return fmt.Sprintf(v.tr(keySubActiveCount)(), active(), len(e.fields.Get())) }).Style(flexible, captionStyle, s.SingleLine(true)).TooltipTruncated()
		ui.Button(v.tr(keySubBatch)).Style(controlStyle).Disabled(e.busy.Get).OnClick(func() { e.message.Set(emptyString); e.showHistory.Set(true) })
	})
	ui.Row().Style(pageFill, s.Gap(dip0)).Children(func() {
		scrollView().Style(flexible, s.Grow(dip7), s.Height(s.Fill), s.Padding(dip12, dip20, dip8, dip6)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(dip16)).Children(func() {
				v.ruleList(ctx, e, source)
				v.subscriptionOptions(ctx, e, release, func() bool { return rematchID() != unsetID })
				v.subscriptionReview(ctx, e)
			})
		})
		ui.Column().Style(flexible, s.Grow(dip5), s.Height(s.Fill), s.Background(insetColor), s.Radius(dip12), s.Padding(dip15), s.Gap(dip9)).Children(func() { v.subPreview(e, release, preview.Get) })
	})
	ui.Row().Style(rowStyle, s.Shrink(dip0), s.Padding(dip9, dip12), s.Background(insetColor), s.Radius(dip10)).Children(func() {
		ui.Text(func() string {
			if k := e.message.Get(); k != emptyString && k != keySubSaved {
				return v.tr(k)()
			}
			if dirty.Get() {
				return v.tr(keySubDirty)()
			}
			if e.message.Get() == keySubSaved {
				return v.tr(keySubSaved)()
			}
			if e.enabled.Get() {
				return v.tr(keySubEffective)()
			}
			return v.tr(keySubOff)()
		}).Style(captionStyle, s.SingleLine(true), s.When(func() bool { return !dirty.Get() && e.enabled.Get() }, s.TextColor(s.Palette.Success)), s.When(dirty.Get, s.TextColor(s.Palette.Warning)))
		ui.Text(func() string {
			if p := preview.Get(); p != nil && release().Tag != emptyString {
				return fmt.Sprintf(v.tr(keySubFooter)(), active(), p.Count, size(p.Bytes))
			}
			return emptyString
		}).Style(flexible, captionStyle, s.SingleLine(true)).TooltipTruncated()
		ui.Button(v.tr(keyCancel)).Style(controlStyle).Disabled(func() bool { return e.busy.Get() || !dirty.Get() }).OnClick(reset)
		ui.Button(func() string {
			e.saved.Get()
			if e.enabled.Get() || !e.config.Activated.IsZero() {
				return v.tr(keySubApply)()
			}
			return v.tr(keySubSave)()
		}).Style(primaryStyle).Disabled(func() bool { return e.busy.Get() || !dirty.Get() }).OnClick(save)
	})
	ui.Dialog(e.showHistory, func(panel ui.Element) {
		panel.Style(v.readingDialog(detailMotion), s.Dynamic(func() s.Attr {
			w := min(float32(dip660), v.viewport.Get().Width-dip64)
			h := float32(dip228)
			if b := e.history.Get(); b != nil {
				h = dip324 + float32(min(visibleBatchReleases, len(b.Releases)))*dip46
			}
			return s.Of(s.MaxWidth(w), s.Width(w), s.Height(min(h, readingHeight(v.viewport.Get()))))
		}))
		line(func() {
			ui.Text(v.tr(keySubBatch)).Style(dialogTitleStyle, flexible)
			iconButton(iconClose, v.tr(keyDismiss), func() { e.showHistory.Set(false) })
		})
		v.historyForm(ctx, e, release)
	})
	ui.Dialog(e.generate, func(panel ui.Element) { v.ruleGenerator(ctx, panel, e, ui.Untrack(release)) })
}

func (v *desktopShell) subscriptionFromAssetSize(advanced func() bool) s.Attr {
	return s.Dynamic(func() s.Attr {
		size := v.viewport.Get()
		height := float32(dip778)
		if advanced() {
			height = dip916
		}
		w, h := min(float32(dip1220), size.Width-dip36), min(height, size.Height-dip40)
		return s.Of(s.Width(w), s.MaxWidth(w), s.Height(h), s.MaxHeight(h), s.Gap(dip10), s.Padding(dip19, dip22, dip14, dip22))
	})
}

func subscriptionReady(c *library.Card) bool {
	return c != nil && c.RepositoryID > unsetID && c.Problem != keyIdentityChanged
}

// A nil card permits adding a new repository only when the match is unambiguous.
func subscriptionCardForRelease(r github.Release, cards []library.Card) (*library.Card, bool) {
	path := r.Owner + pathSlash + r.Repo
	var match *library.Card
	found := false
	for i := range cards {
		c := &cards[i]
		if !strings.EqualFold(c.Repo, path) || r.RepositoryID != unsetID && c.RepositoryID != r.RepositoryID {
			continue
		}
		found = true
		if !subscriptionReady(c) {
			continue
		}
		if match != nil && match.RepositoryID != c.RepositoryID {
			return nil, false
		}
		match = c
	}
	return match, !found || match != nil
}

func (v *desktopShell) subscriptionFromAsset() assetSuggestion {
	existing := func() (*library.Card, bool) {
		return subscriptionCardForRelease(v.release.Get(), v.cards.Get())
	}
	open := ui.NewSignal(false)
	selected := ui.NewSignal[*library.Card](nil)
	asset := ui.NewSignal[*github.Asset](nil)
	ui.Dialog(open, func(panel ui.Element) {
		r := v.release.Peek()
		ctx, cancel := context.WithCancel(v.ctx)
		ui.OnCleanup(cancel)
		advanced := ui.NewSignal(false)
		panel.Style(v.readingDialog(detailMotion), v.subscriptionFromAssetSize(advanced.Get))
		line(func() {
			ui.Text(r.Owner+pathSlash+r.Repo).Style(flexible, dialogTitleStyle, s.SingleLine(true)).TooltipTruncated()
			iconButton(iconClose, v.tr(keyDismiss), func() { open.Set(false) })
		})
		busy := ui.NewSignal(false)
		ui.DynamicOn(selected.Get, func(c *library.Card) {
			if c != nil {
				v.subscriptionTab(c.ID, c.RepositoryID, ui.NewSignal(subTab), func() github.Release { return r }, asset, advanced)
				return
			}
			ui.Text(v.tr(keySubConfirmAdd)).Style(bodyStyle)
			ui.Button(v.tr(keyAddApp)).Style(primaryStyle).Disabled(busy.Get).OnClick(func() {
				busy.Set(true)
				v.work(func() {
					id, err := v.app.Library.AddVerified(ctx, github.Query{Owner: r.Owner, Repo: r.Repo}, uncategorizedID, r.RepositoryID)
					var added *library.Card
					if err == nil {
						var cards []library.Card
						cards, err = v.app.Library.Cards(ctx, v.app.Preferences().Library)
						added, _ = subscriptionCardForRelease(r, cards)
						if err == nil && (added == nil || added.ID != id) {
							err = github.ErrSubscriptionIdentity
						}
					}
					v.post(func() {
						if ctx.Err() != nil {
							return
						}
						busy.Set(false)
						if err != nil {
							v.report(err)
							return
						}
						selected.Set(added)
					})
				})
			})
		})
	})
	return assetSuggestion{
		available: func() bool {
			_, ok := existing()
			return ok
		},
		open: func(a github.Asset) {
			if c, ok := existing(); ok && v.app != nil && v.app.Library != nil {
				selected.Set(c)
				asset.Set(&a)
				open.Set(true)
			}
		},
	}
}

const (
	minFiles             = 1
	minMiB               = 1
	subscriptionMiBBits  = 44
	visibleBatchReleases = 6
)
