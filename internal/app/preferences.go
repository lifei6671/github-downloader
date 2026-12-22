package app

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
)

type Workspace struct {
	Page, Order string
	Category    int64
}

type Preferences struct {
	PauseSubscriptions         bool
	Recommendations            bool
	RestoreWorkspace           bool
	Workspace                  Workspace
	Theme, Language, Directory string
	Mapping, CloseToTray       bool
	DoHProviders               network.DoHSelection
	RefreshMinutes, MaxActive  int
	MaxBytesPerSecond          int64
	Library                    library.Schedule
	Relays                     [network.RelayCount]network.RelayChoice
	AssetOrder                 network.AssetOrder
}

func Defaults() Preferences {
	return Preferences{Recommendations: true, Theme: themeSystem, Language: languageChinese, Mapping: true, RefreshMinutes: DefaultRefreshMinutes, MaxActive: DefaultMaxActive, Library: library.Schedule{Auto: true, CheckHours: DefaultCheckHours, MetadataDays: DefaultMetadataDays}, Relays: network.DefaultRelays(), AssetOrder: network.DefaultAssetOrder()}
}
func (p Preferences) valid() bool {
	if !p.AssetOrder.Valid() {
		return false
	}
	remaining := map[string]bool{}
	for _, src := range network.RelaySources() {
		remaining[src.ID] = true
	}
	for _, v := range p.Relays {
		if !remaining[v.ID] {
			return false
		}
		delete(remaining, v.ID)
	}
	return slices.Contains([]string{themeSystem, themeLight, themeDark}, p.Theme) &&
		(p.Language == languageChinese || p.Language == languageEnglish) &&
		(p.Directory == emptyString || filepath.IsAbs(p.Directory)) &&
		slices.Contains([]int{ManualRefresh, DefaultRefreshMinutes, HourlyRefreshMinutes, SlowRefreshMinutes}, p.RefreshMinutes) &&
		slices.Contains([]int{UnlimitedActive, MinActive, DefaultMaxActive}, p.MaxActive) &&
		(p.MaxBytesPerSecond == UnlimitedBandwidth || p.MaxBytesPerSecond >= MinBandwidth) &&
		slices.Contains([]int{FastCheckHours, DefaultCheckHours, SlowCheckHours}, p.Library.CheckHours) &&
		slices.Contains([]int{FastMetadataDays, DefaultMetadataDays, SlowMetadataDays}, p.Library.MetadataDays)
}

type preferences struct {
	mu           sync.RWMutex
	value        storedPreferences
	baseline     bool
	marketChecks map[context.Context]context.CancelCauseFunc
}

// Keep the channel boundary in the same write as the preference. UI drafts
// only own Preferences and cannot roll this timestamp back on a later save.
type storedPreferences struct {
	Preferences
	PreviewEnabledAt time.Time `json:",omitzero"`
}

func (a *App) Preferences() Preferences {
	return a.subscriptionPreferences().Preferences
}

func (a *App) subscriptionPreferences() storedPreferences {
	a.prefs.mu.RLock()
	defer a.prefs.mu.RUnlock()
	return a.prefs.value
}

func (a *App) load(ctx context.Context) error {
	saved := struct {
		storedPreferences
		UseAliDoH    *bool
		DoHProvider  string
		DoHProviders *network.DoHSelection
	}{storedPreferences: storedPreferences{Preferences: Defaults()}}
	if err := a.Store.Get(ctx, preferencesKey, &saved); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	p := saved.Preferences
	// Old builds saved a master switch even when individual choices were inactive.
	if saved.UseAliDoH == nil || *saved.UseAliDoH {
		switch {
		case saved.DoHProviders != nil:
			p.DoHProviders = *saved.DoHProviders
		case saved.DoHProvider != emptyString:
			for i, name := range network.DoHProviders() {
				p.DoHProviders[i] = name == saved.DoHProvider
			}
		case saved.UseAliDoH != nil:
			p.DoHProviders[firstIndex] = true
		}
	}
	if !p.valid() {
		return errors.New(errMsgInvalidSavedPreferences)
	}
	saved.Preferences = p
	a.apply(saved.storedPreferences)
	return nil
}

func (a *App) Save(ctx context.Context, p Preferences) error {
	if !p.RestoreWorkspace {
		p.Workspace = Workspace{}
	}
	if !p.valid() {
		return errors.New(errMsgInvalidPreferences)
	}
	a.prefs.mu.Lock()
	stopMarket := a.prefs.value.Recommendations && !p.Recommendations
	saved := storedPreferences{Preferences: p, PreviewEnabledAt: a.prefs.value.PreviewEnabledAt}
	if p.Library.IncludePrereleases && !a.prefs.value.Library.IncludePrereleases {
		saved.PreviewEnabledAt = time.Now().UTC()
	}
	err := a.Store.Put(ctx, preferencesKey, saved)
	if err == nil {
		a.apply(saved)
		if stopMarket {
			for _, cancel := range a.prefs.marketChecks {
				cancel(ErrMarketDisabled)
			}
		}
	}
	a.prefs.mu.Unlock()
	if err != nil {
		return err
	}
	if stopMarket {
		a.stopMarketRefresh()
	}
	return nil
}

func (a *App) apply(p storedPreferences) {
	old := a.prefs.value
	if a.Network.MappingEnabled() != (p.Mapping && !a.prefs.baseline) {
		a.Network.SetMappingEnabled(p.Mapping && !a.prefs.baseline)
	}
	a.Network.SetRelayChoices(p.Relays)
	if !a.prefs.baseline {
		a.Network.SetAssetOrder(p.AssetOrder)
	}
	a.Downloads.SetBytesPerSecond(p.MaxBytesPerSecond)
	a.Downloads.SetMaxActive(p.MaxActive)
	channelChanged := old.Library.IncludePrereleases != p.Library.IncludePrereleases
	if old.Library.Auto && (!p.Library.Auto || channelChanged) {
		a.Library.Interrupt()
	}
	a.prefs.value = p
	if channelChanged {
		a.Library.Notify()
	}
}

func (a *App) MappingDue() bool {
	p := a.Preferences()
	return p.Mapping && !a.prefs.baseline && p.RefreshMinutes > ManualRefresh && time.Since(a.Hosts.Snapshot().ConfirmedAt) > time.Duration(p.RefreshMinutes)*time.Minute
}

// RunMaintenance is scoped to the desktop lifetime. Manual actions use their
// own contexts. A stalled repository must not delay the next mapping update.
func (a *App) RunMaintenance(ctx context.Context, report func(error), runner SubscriptionRunner) {
	var wg sync.WaitGroup
	defer wg.Wait()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	var retry time.Time
	for {
		if a.MappingDue() && time.Now().After(retry) {
			if err := a.Hosts.Refresh(ctx); err != nil {
				retry = time.Now().Add(refreshRetryMinutes * time.Minute)
			}
		}
		if ctx.Err() != nil {
			return
		}
		wg.Go(func() {
			if err := a.refreshMarket(ctx); err != nil && !errors.Is(err, context.Canceled) {
				report(err)
			}
		})
		wg.Go(func() {
			if err := a.Library.CheckWithSubscriptions(ctx, a.Preferences().Library, false, allEntries, nil, func(ctx context.Context) error {
				now := time.Now().UTC()
				if err := a.RunHistoryJobs(ctx, runner, now); err != nil {
					return err
				}
				return a.CheckSubscriptions(ctx, allEntries, false, runner, now)
			}); err != nil && !errors.Is(err, context.Canceled) {
				report(err)
			}
		})
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-a.wake:
		}
	}
}
func (a *App) Wake() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

const (
	DefaultCheckHours     = 12
	DefaultMaxActive      = 3
	DefaultMetadataDays   = 7
	DefaultRefreshMinutes = 30
	FastCheckHours        = 6
	FastMetadataDays      = 3
	HourlyRefreshMinutes  = 60
	ManualRefresh         = 0
	MinActive             = 2
	MinBandwidth          = 1024
	SlowCheckHours        = 24
	SlowMetadataDays      = 14
	SlowRefreshMinutes    = 360
	UnlimitedActive       = 0
	UnlimitedBandwidth    = 0
	allEntries            = 0
	refreshRetryMinutes   = 5
)
