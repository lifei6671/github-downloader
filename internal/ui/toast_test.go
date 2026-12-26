package ui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/lifei6671/github-downloader/locales"
)

func TestMarketAndDownloadTLSMessages(t *testing.T) {
	_, v := shellFixture(t)
	for _, lang := range []string{languageChinese, languageEnglish} {
		v.language.Set(lang)
		seen := make(map[string]bool)
		for _, reason := range []network.TLSFailure{network.TLSTimeout, network.TLSInterrupted, network.TLSHostname, network.TLSValidity, network.TLSAuthority, network.TLSCertificate, network.TLSProtocol, network.TLSHandshake} {
			err := errors.Join(network.ErrProxyTargetTLS, reason)
			message := errorText(lang, err, false)
			if seen[message] || message == emptyString || message == string(reason) || v.taskError(string(reason)) != message || locales.T(lang, catalogProblem(err)) != message {
				t.Fatal(lang, reason, message)
			}
			seen[message] = true
		}
	}
}

func TestSnapshotDownloadErrorText(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		for err, key := range map[error]string{
			store.ErrCatalogStale: catStale, catalog.ErrChanged: catStale, app.ErrCatalogRevision: catStale,
			github.ErrReleaseWithdrawn: catNoRelease, github.ErrSubscriptionIdentity: catRepo,
			downloader.ErrAssetChanged: keyPendingAssetChanged, downloader.ErrDiskSpace: keyNoSpace,
		} {
			if got := errorText(lang, errors.Join(err), false); got != locales.T(lang, key) {
				t.Error(lang, err, got, key)
			}
		}
	}
}

func TestSoftwareUpdateBadgesAndDialog(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		tt, v := shellFixture(t)
		tt.Resize(testDIP820, testDIP600)
		tt.SetTitleBar(ui.TitleBar{Height: testDIP36, Right: testDIP144})
		tt.SetReduceMotion(true)
		v.language.Set(lang)
		tt.Frame()
		label := v.tr(keyUpdateBadge)()
		if _, shown := tt.Find(label); shown {
			t.Fatal(msgUnexpectedUpdateBadge)
		}
		v.updates.offer.Set(&mygo.Update{Version: sample123})
		tt.Frame()
		badge, ok := tt.Find(label)
		left, _ := tt.Find(v.tr(pageLibrary)())
		right, _ := tt.Find(v.tr(pageSettings)())
		edge := right.X + right.W
		center := (left.X + edge) / testDIP2
		if !ok || badge.X <= right.Center().X || badge.X+badge.W > edge || edge > wantCount820-testDIP144 || center < wantCount409 || center > wantCount411 {
			t.Fatal(lang, badge, left, right)
		}
		tt.ClickAt(badge.Center())
		tt.Frame()
		if v.page.Peek() != pageSettings {
			t.Fatal(msgBadgeBlockedSettingsClick)
		}
		badges := sampleCount0
		for _, s := range tt.Texts() {
			if s == label {
				badges++
			}
		}
		if badges != wantCount2 {
			t.Fatal(lang, badges, tt.Texts())
		}
		about, _ := tt.Find(v.tr(keyAbout)())
		tt.ClickAt(ui.Point{X: about.X + about.W - testDIP20, Y: about.Center().Y})
		tt.Frame()
		if v.settingsTab.Peek() != keyAbout {
			t.Fatal(msgBadgeBlockedAboutClick)
		}
		version, ok := tt.Find(fmt.Sprintf(v.tr(keyUpdateVersion)(), sampleV123))
		notes, hasNotes := tt.Find(v.tr(keyViewUpdate)())
		download, hasDownload := tt.Find(v.tr(keyInstallUpdate)())
		if !ok || !hasNotes || !hasDownload || version.X+version.W > notes.X || notes.X+notes.W > download.X || download.X+download.W > testDIP820 {
			t.Fatal(lang, version, notes, download, tt.Texts())
		}
		click(t, tt, v.tr(keyViewUpdate)())
		if !tt.HasText(v.tr(keyNoUpdateNotes)()) {
			t.Fatal(tt.Texts())
		}
		click(t, tt, v.tr(keyReleaseClose)())
		v.updates.offer.Set(nil)
		tt.Frame()
		if _, shown := tt.Find(label); shown || !tt.HasText(v.tr(keyCheckSelf)()) {
			t.Fatal(msgBadgeDidNotClear)
		}
	}
}

func TestSoftwareUpdateManualCheckShowsInlineOffer(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	a, err := app.Open(t.Context(), t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	v.ctx, v.app = t.Context(), a
	v.post = func(f func()) { f() }
	var pending func()
	v.background = func(f func()) { pending = f }
	v.updates.check = func(context.Context) (*mygo.Update, error) {
		return &mygo.Update{Version: sampleV123}, nil
	}
	v.openSettings(keyAbout)
	tt.Frame()
	click(t, tt, v.tr(keyCheckSelf)())
	if pending == nil || !tt.HasText(v.tr(keyCheckingSelf)()) {
		t.Fatal(msgMissingCheckProgress, tt.Texts())
	}
	pending()
	tt.Frame()
	if v.updates.open.Peek() || v.updates.installing.Peek() || tt.HasText(v.tr(keyCheckSelf)()) ||
		!tt.HasText(fmt.Sprintf(v.tr(keyUpdateVersion)(), sampleV123)) || !tt.HasText(v.tr(keyViewUpdate)()) || !tt.HasText(v.tr(keyInstallUpdate)()) {
		t.Fatal(msgManualCheckShouldOfferAChoiceWithout, tt.Texts())
	}
}

func TestSoftwareUpdateRequiresExplicitInstall(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(testDIP1180, testDIP840)
	a, err := app.Open(t.Context(), t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	v.ctx, v.app = t.Context(), a
	v.post = func(f func()) { f() }
	v.background = v.post
	offer := &mygo.Update{Version: sample123, Notes: sampleReleaseHighlights}
	count, installs := sampleCount0, sampleCount0
	v.updates.check = func(context.Context) (*mygo.Update, error) { count++; return offer, nil }
	v.updates.install = func(up *mygo.Update, _ context.Context, progress func(int64, int64)) error {
		if up != offer {
			t.Fatal(msgWrongUpdate)
		}
		installs++
		progress(sampleCount3, sampleCount4)
		if installs == wantCount1 {
			return errors.New(sampleInvalidSignature)
		}
		// A failed patch falls back to an archive within the same install.
		progress(sampleCount4, sampleCount4)
		progress(sampleCount1, testDIP100)
		if got := v.updates.percent.Peek(); got != wantCount1 || v.updates.ready.Peek() {
			t.Fatal(msgStaleDeltaProgress, got)
		}
		return nil
	}
	v.startSoftwareUpdates()
	tt.Advance(testSeconds9 * time.Second)
	if count != wantCount1 || !v.updates.available() || installs != wantCount0 || v.page.Peek() != pageRelease {
		t.Fatal(count, installs)
	}
	v.openSettings(keyAbout)
	tt.Frame()
	tt.Advance(time.Second)
	if tt.HasText(offer.Notes) || !tt.HasText(v.tr(keyInstallUpdate)()) || !tt.HasText(v.tr(keyUpdateHint)()) {
		t.Fatal(msgExpectedInlineUpdateActionsWithNotesStill)
	}
	click(t, tt, v.tr(keyViewUpdate)())
	tt.Advance(time.Second)
	if !tt.HasText(offer.Notes) || !tt.HasText(sampleV123) || installs != wantCount0 || count != wantCount1 {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyUpdateLater)())
	tt.Advance(time.Second)
	if tt.HasText(offer.Notes) || installs != wantCount0 {
		t.Fatal(msgDismissedUpdateStartedOrRemainedVisible)
	}
	click(t, tt, v.tr(keyInstallUpdate)())
	if v.updates.open.Peek() || v.updates.ready.Peek() || !tt.HasText(v.tr(keyInstallFailed)()) || !tt.HasText(v.tr(keyUpdateRetry)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyViewUpdate)())
	tt.Advance(time.Second)
	var complete func()
	v.background = func(fn func()) { complete = fn }
	click(t, tt, v.tr(keyAssetRetry)())
	click(t, tt, v.tr(keyUpdateBackground)())
	tt.Advance(time.Second)
	if !v.updates.installing.Peek() || complete == nil || !tt.HasText(fmt.Sprintf(v.tr(keyInstallingUpdate)(), sampleCount0)) {
		t.Fatal(msgClosingTheDialogInterruptedTheDownload)
	}
	click(t, tt, v.tr(keyViewUpdate)())
	tt.Advance(time.Second)
	complete()
	tt.Frame()
	if !tt.HasText(v.tr(keyRestartUpdate)()) || installs != wantCount2 {
		t.Fatal(installs, tt.Texts())
	}
	tt.KeyPress(sampleCount0, ui.KeyEscape)
	tt.Advance(time.Second)
	if !tt.HasText(v.tr(keyUpdateReady)()) || !tt.HasText(v.tr(keyRestartUpdate)()) {
		t.Fatal(msgMissingInlineRestartAction, tt.Texts())
	}
	click(t, tt, v.tr(keyViewUpdate)())
	tt.Advance(time.Second)
	if !tt.HasText(v.tr(keyRestartUpdate)()) || installs != wantCount2 || count != wantCount1 {
		t.Fatal(msgReopeningLostTheReadyUpdate)
	}
	if _, err := a.Downloads.Enqueue(t.Context(), downloader.Resource{URL: urlGithubComORReleasesDownloadV1AppZip}, filepath.Join(t.TempDir(), testAppZip)); err != nil {
		t.Fatal(err)
	}
	click(t, tt, v.tr(keyRestartUpdate)())
	if !tt.HasText(v.tr(keyRestartAfterTasks)()) || !a.Downloads.HasWork() {
		t.Fatal(msgRestartMustNotInterruptPendingTasks)
	}
}

func TestToastFadeKeepsPosition(t *testing.T) {
	const (
		beforeFade = "toast-visible"
		duringFade = "toast-fading"
	)
	tt, v := shellWithTheme(t, false)
	tt.Resize(testDIP820, testDIP600)
	tt.SetReduceMotion(false)
	tt.Frame()
	v.alert(v.tr(keyTimeout)())
	tt.Frame()
	tt.Advance(testMilliseconds300 * time.Millisecond)
	before := v.toastBox.LayoutBounds()
	menuPreview(t, tt, beforeFade)
	v.window.CloseToast(operationErrorEvent)
	tt.Frame()
	tt.Advance(testMilliseconds50 * time.Millisecond)
	menuPreview(t, tt, duringFade)
	if got := v.toastBox.LayoutBounds(); got.X != before.X || got.Y != before.Y {
		t.Fatal(msgToastMovedPage, before, got)
	}
}

func TestToastTimeoutAndHover(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	tt.Frame()
	v.notice(keyMarketRefreshed)
	tt.Frame()
	tt.Advance(time.Second)
	title := v.tr(keyMarketRefreshed)()
	bounds, ok := tt.Find(title)
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.MoveTo(bounds.Center())
	tt.Advance(testSeconds3 * time.Second)
	if !tt.HasExactText(title) {
		t.Fatal(tt.Texts())
	}
	// The empty margins of the centered viewport must not pause the timer.
	tt.MoveTo(ui.Point{X: v.toastBox.LayoutBounds().X + dip4, Y: bounds.Center().Y})
	tt.Advance(time.Second)
	if tt.HasExactText(title) {
		t.Fatal(msgToastLeftBehind)
	}
}

func TestToastPositionAcrossDetails(t *testing.T) {
	const preview = "toast-%s-%t.png"
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(dark)
		if dark {
			tt.Resize(testDIP820, testDIP600)
		}
		view := classPreview(t, false)
		v.market.update(view)
		v.page.Set(pageMarket)
		tt.Frame()
		read := func() ui.Rect {
			t.Helper()
			tt.Frame()
			tt.Advance(testMilliseconds300 * time.Millisecond)
			if !tt.HasText(v.tr(catNoRelease)()) {
				t.Fatal(tt.Texts())
			}
			return v.toastBox.LayoutBounds()
		}
		check := func(want ui.Rect) {
			t.Helper()
			if got := read(); got != want {
				t.Error(msgToastMovedPage, want, got)
			}
		}
		item := &view.Items[firstIndex]
		v.market.item.Set(item)
		tt.Frame()
		v.alert(v.tr(catNoRelease)())
		position := read()
		if position.Y != dip6 || position.H <= dip0 {
			t.Fatal(position)
		}
		if dir := os.Getenv(testStitchPreview); dir != emptyString {
			savePreview(t, filepath.Join(dir, fmt.Sprintf(preview, pageMarket, dark)), tt.Image())
		}
		click(t, tt, v.tr(keyMarketBack)())
		if v.market.item.Peek() != nil {
			t.Fatal(keyMarketBack)
		}
		check(position)
		v.alert(v.tr(catNoRelease)())
		check(position)
		v.market.item.Set(item)
		check(position)
		v.market.item.Set(nil)
		v.market.startQuick(item, nil, nil)
		check(position)
		v.market.quick.Set(nil)
		check(position)

		v.window.CloseToast(emptyString)
		v.cards.Set(sampleCards(cardCount6))
		v.page.Set(pageLibrary)
		tt.Frame()
		tt.Advance(testMilliseconds300 * time.Millisecond)
		v.alert(v.tr(catNoRelease)())
		position = read()
		if position.Y != titleExtent(v.viewport.Get(), v.window.TitleBar().Get().Height)+dip4 {
			t.Fatal(position)
		}
		click(t, tt, testOwner0Motrix)
		check(position)
		if v.inspecting.Peek().id == unsetID {
			t.Fatal(tt.Texts())
		}
		if dir := os.Getenv(testStitchPreview); dir != emptyString {
			savePreview(t, filepath.Join(dir, fmt.Sprintf(preview, pageLibrary, dark)), tt.Image())
		}
		tt.KeyPress(noModifiers, ui.KeyEscape)
		check(position)
		if v.inspecting.Peek().id != unsetID {
			t.Fatal(tt.Texts())
		}
	}
}

func TestUpdateNotFoundToastDoesNotMoveSettings(t *testing.T) {
	tt, v := shellFixture(t)
	a, err := app.Open(t.Context(), t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	v.updates.check = func(context.Context) (*mygo.Update, error) {
		return nil, &network.StatusError{Status: http.StatusNotFound}
	}
	v.ctx = t.Context()
	v.app = a
	v.post = func(f func()) { f() }
	v.background = func(f func()) { f() }
	v.openSettings(keyAbout)
	tt.Frame()
	before, ok := tt.Find(wantCurrentBuild)
	if !ok {
		t.Fatal(msgMissingCurrentVersion)
	}
	click(t, tt, wantCheckSelf)
	message := v.tr(keyNoPublicRelease)()
	if !tt.HasText(message) {
		t.Fatal(tt.Texts())
	}
	after, _ := tt.Find(wantCurrentBuild)
	if before != after {
		t.Fatal(msgToastMovedPage, before, after)
	}
	tt.Advance(testSeconds2 * time.Second)
	click(t, tt, wantCheckSelf)
	tt.Advance(testSeconds2 * time.Second)
	if !tt.HasText(message) || strings.Count(strings.Join(tt.Texts(), lineBreak), message) != wantCount1 {
		t.Fatal(msgSameErrorShouldRestartASingleToast, tt.Texts())
	}
	tt.Advance(time.Second)
	if tt.HasText(message) {
		t.Fatal(msgToastLeftBehind)
	}
	click(t, tt, wantCheckSelf)
	click(t, tt, wantDismiss)
	if tt.HasText(message) {
		t.Fatal(msgManualDismissalFailed)
	}
}

func TestWindowSettingsUseSharedPreferences(t *testing.T) {
	tt, v := shellFixture(t)
	click(t, tt, wantSettings)
	loginLabel, trayLabel := wantLogin, wantTray
	if runtime.GOOS == systemDarwin {
		loginLabel, trayLabel = text登录时打开, text关闭窗口后在菜单栏保持运行
	}
	if !tt.HasText(loginLabel) {
		t.Fatal(tt.Texts())
	}
	if !traySupported {
		return
	}
	if !tt.HasText(trayLabel) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, trayLabel)
	if !v.prefs.Peek().CloseToTray || !tt.HasText(v.tr(keyLoginTrayHint)()) {
		t.Fatal(msgTrayOptionOrBackgroundStartupHintMissing, tt.Texts())
	}
	click(t, tt, trayLabel)
	if v.prefs.Peek().CloseToTray || !tt.HasText(v.tr(keyLoginHint)()) {
		t.Fatal(msgTrayNotDisabledOrNormalStartupHintMissing, tt.Texts())
	}
}

const (
	msgBadgeBlockedAboutClick                    = "badge blocked about click"
	msgBadgeBlockedSettingsClick                 = "badge blocked settings click"
	msgBadgeDidNotClear                          = "badge did not clear"
	msgClosingTheDialogInterruptedTheDownload    = "closing the dialog interrupted the download"
	msgDismissedUpdateStartedOrRemainedVisible   = "dismissed update started or remained visible"
	msgExpectedInlineUpdateActionsWithNotesStill = "expected inline update actions with notes still closed"
	msgManualCheckShouldOfferAChoiceWithout      = "manual check should offer a choice without starting an update"
	msgMissingCheckProgress                      = "missing check progress"
	msgMissingInlineRestartAction                = "missing inline restart action"
	msgReopeningLostTheReadyUpdate               = "reopening lost the ready update"
	msgRestartMustNotInterruptPendingTasks       = "restart must not interrupt pending tasks"
	msgStaleDeltaProgress                        = "stale delta progress"
	msgUnexpectedUpdateBadge                     = "unexpected update badge"
	msgWrongUpdate                               = "wrong update"
	sampleInvalidSignature                       = "invalid signature"
	sampleReleaseHighlights                      = "Release highlights"
	text关闭窗口后在菜单栏保持运行                            = "关闭窗口后在菜单栏保持运行"
	text登录时打开                                    = "登录时打开"
)
