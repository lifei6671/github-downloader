package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type Workspace struct {
	Page, Order string
	Category    int64
}

// SearchScope is the last explicitly chosen project filter, independent of workspace restoration.
type SearchScope string

const (
	SearchWithAssets   SearchScope = emptyString
	SearchWithReleases SearchScope = "releases"
	SearchAllProjects  SearchScope = "all"
)

type Preferences struct {
	relayExclusions                        []string
	SearchScope                            SearchScope
	CompactLibrary, CompactMarket          bool
	AutoTranslateIntro, AutoTranslateNotes bool
	Translator                             network.Translator
	PauseSubscriptions                     bool
	Recommendations                        bool
	RestoreWorkspace                       bool
	Workspace                              Workspace
	Theme, Language, Directory             string
	Mapping, CloseToTray                   bool
	DoHProviders                           network.DoHSelection
	RefreshMinutes, MaxActive              int
	MaxBytesPerSecond                      int64
	Library                                library.Schedule
	Relays                                 []network.RelayChoice
	AssetOrder                             network.AssetOrder
}

func Defaults() Preferences {
	return Preferences{Translator: network.Microsoft, Recommendations: true, Theme: themeSystem, Language: languageChinese, Mapping: true, RefreshMinutes: DefaultRefreshMinutes, MaxActive: DefaultMaxActive, Library: library.Schedule{Auto: true, CheckHours: DefaultCheckHours, MetadataDays: DefaultMetadataDays}, Relays: network.DefaultRelays(), AssetOrder: network.DefaultAssetOrder()}
}
func (p Preferences) valid(mobile bool) bool {
	if mobile {
		if p.MaxActive < MobileSingle || p.MaxActive > DefaultMaxActive {
			return false
		}
	} else if !slices.Contains([]int{UnlimitedActive, MinActive, DefaultMaxActive}, p.MaxActive) {
		return false
	}
	if !p.AssetOrder.Valid() {
		return false
	}
	if network.ValidateRelays(p.Relays) != nil {
		return false
	}
	return slices.Contains([]string{themeSystem, themeLight, themeDark}, p.Theme) &&
		(p.Translator == network.Microsoft || p.Translator == network.Google) &&
		(p.Language == languageChinese || p.Language == languageEnglish) &&
		(p.Directory == emptyString || filepath.IsAbs(p.Directory)) &&
		slices.Contains([]int{ManualRefresh, DefaultRefreshMinutes, HourlyRefreshMinutes, SlowRefreshMinutes}, p.RefreshMinutes) &&
		(p.MaxBytesPerSecond == UnlimitedBandwidth || p.MaxBytesPerSecond >= MinBandwidth) &&
		slices.Contains([]int{FastCheckHours, DefaultCheckHours, SlowCheckHours}, p.Library.CheckHours) &&
		slices.Contains([]int{FastMetadataDays, DefaultMetadataDays, SlowMetadataDays}, p.Library.MetadataDays)
}

type preferences struct {
	mobileGeneration uint64
	mu               sync.RWMutex
	value            storedPreferences
	baseline         bool
	marketChecks     map[context.Context]context.CancelCauseFunc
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
	p := a.prefs.value
	p.Relays = slices.Clone(p.Relays)
	p.relayExclusions = slices.Clone(p.relayExclusions)
	return p
}

func (a *App) loadPreferences(ctx context.Context) error {
	saved := struct {
		storedPreferences
		Relays       json.RawMessage
		UseAliDoH    *bool
		DoHProvider  string
		DoHProviders *network.DoHSelection
	}{storedPreferences: storedPreferences{Preferences: Defaults()}}
	if a.mobile {
		saved.MaxActive = MinActive
	}
	values := store.Settings{}
	if err := a.Store.ReadSettings(ctx, []string{preferencesKey, relayGroupKey}, values); err != nil {
		return err
	}
	if err := values.Get(preferencesKey, &saved); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	p := saved.Preferences
	migrated := a.loadRelayChoices(&p, saved.Relays, values)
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
	if !p.valid(a.mobile) {
		return errors.New(errMsgInvalidSavedPreferences)
	}
	saved.Preferences = p
	if migrated {
		projection := a.projectRelaysLocked(p)
		if err := a.Store.SavePreferences(ctx, a.relayPreferenceValuesLocked(saved.storedPreferences, projection), false); err != nil {
			return err
		}
	}
	a.apply(saved.storedPreferences)
	return nil
}

const MobileWiFiKey = "android.wifi"

type MobileSettings struct {
	WiFi, Fallback bool
	Policy         store.MobilePolicy
}

func (a *App) Save(ctx context.Context, p Preferences) error { return a.savePreferences(ctx, p, nil) }
func (a *App) SaveMobile(ctx context.Context, p Preferences, options MobileSettings) error {
	return a.savePreferences(ctx, p, &options)
}

func (a *App) savePreferences(ctx context.Context, p Preferences, mobile *MobileSettings) error {
	if !p.RestoreWorkspace {
		p.Workspace = Workspace{}
	}
	if !p.valid(a.mobile) {
		return errors.New(errMsgInvalidPreferences)
	}
	a.prefs.mu.Lock()
	wasAuthorized := a.relayUpdatesEnabledLocked()
	p.Relays = slices.Clone(p.Relays)
	stopMarket := a.prefs.value.Recommendations && !p.Recommendations
	saved, reset := a.preparePreferences(p)
	values := a.relayPreferenceValuesLocked(saved, a.projectRelaysLocked(p))
	if mobile != nil {
		values[MobileWiFiKey] = mobile.WiFi
		values[store.MobilePolicyKey] = mobile.Policy
		values[fallbackSettingsKey] = mobile.Fallback
	}
	err := a.Store.SavePreferences(ctx, values, reset)
	if err == nil {
		if mobile != nil && !mobile.Fallback {
			a.Network.SetFallbackEnabled(false)
		}
		a.apply(saved)
		if mobile != nil && mobile.Fallback {
			a.Network.SetFallbackEnabled(!a.prefs.baseline)
		}
	}
	a.prefs.mu.Unlock()
	if err != nil {
		return err
	}
	if stopMarket {
		a.stopMarketRefresh()
	}
	if !wasAuthorized {
		a.scheduleRelayRepair(ctx)
	}
	return nil
}

// Called under prefs.mu for both normal saves and transactional restores.
func (a *App) preparePreferences(p Preferences) (storedPreferences, bool) {
	saved := storedPreferences{Preferences: p, PreviewEnabledAt: a.prefs.value.PreviewEnabledAt}
	reset := p.Library.IncludePrereleases != a.prefs.value.Library.IncludePrereleases
	if reset && p.Library.IncludePrereleases {
		saved.PreviewEnabledAt = time.Now().UTC()
	}
	return saved, reset
}

func (a *App) apply(p storedPreferences) {
	old := a.prefs.value
	if old.Recommendations && !p.Recommendations {
		for _, cancel := range a.prefs.marketChecks {
			cancel(ErrMarketDisabled)
		}
	}
	if old.Library != p.Library || old.Recommendations != p.Recommendations {
		a.prefs.mobileGeneration++
	}
	a.Network.SetMappingEnabled(p.Mapping && !a.prefs.baseline)
	a.applyRelaysLocked(p.Preferences)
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
	return a.Network.MappingEnabled() && p.RefreshMinutes > ManualRefresh && time.Since(a.Hosts.Snapshot().ConfirmedAt) > time.Duration(p.RefreshMinutes)*time.Minute
}

// RunMaintenance is scoped to the desktop lifetime. Manual actions use their
// own contexts. A stalled repository must not delay the next mapping update.
func (a *App) RunMaintenance(ctx context.Context, report func(error), runner SubscriptionRunner) {
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() { a.runBackups(ctx) })
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	var retry time.Time
	for {
		if a.relayRepairDue(ctx) {
			wg.Go(func() { a.repairRelays(ctx) })
		}
		if a.MappingDue() && time.Now().After(retry) {
			if err := a.Hosts.Refresh(ctx); err != nil {
				retry = time.Now().Add(refreshRetryMinutes * time.Minute)
			}
		}
		if ctx.Err() != nil {
			return
		}
		// Only an explicit refresh should surface its result in the desktop.
		// Record failures even when opening the source failed before tracing.
		wg.Go(func() {
			if err := a.refreshMarket(ctx); err != nil && !errors.Is(err, context.Canceled) {
				a.RecordEvent(eventMarketMaintenance, err)
			}
		})
		wg.Go(func() {
			if err := a.Library.CheckWithSubscriptions(ctx, a.Preferences().Library, library.CheckRequest{}, nil, func(ctx context.Context) error {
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
	MobileSingle          = 1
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
