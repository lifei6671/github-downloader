package ui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/network"
)

func TestSoftwareUpdateBadgesAndDialog(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		tt, v := shellFixture(t)
		tt.Resize(820, 600)
		tt.SetTitleBar(ui.TitleBar{Height: 36, Right: 144})
		tt.SetReduceMotion(true)
		v.language.Set(lang)
		tt.Frame()
		label := v.tr(keyUpdateBadge)()
		if _, shown := tt.Find(label); shown {
			t.Fatal("unexpected update badge")
		}
		v.updates.offer.Set(&mygo.Update{Version: "1.2.3"})
		tt.Frame()
		badge, ok := tt.Find(label)
		left, _ := tt.Find(v.tr(pageOverview)())
		right, _ := tt.Find(v.tr(pageSettings)())
		edge := right.X + right.W
		center := (left.X + edge) / 2
		if !ok || badge.X <= right.Center().X || badge.X+badge.W > edge || edge > 820-144 || center < 409 || center > 411 {
			t.Fatal(lang, badge, left, right)
		}
		tt.ClickAt(badge.Center())
		tt.Frame()
		if v.page.Peek() != pageSettings {
			t.Fatal("badge blocked settings click")
		}
		badges := 0
		for _, s := range tt.Texts() {
			if s == label {
				badges++
			}
		}
		if badges != 2 {
			t.Fatal(lang, badges, tt.Texts())
		}
		about, _ := tt.Find(v.tr(keyAbout)())
		tt.ClickAt(ui.Point{X: about.X + about.W - 20, Y: about.Center().Y})
		tt.Frame()
		if v.settingsTab.Peek() != keyAbout {
			t.Fatal("badge blocked about click")
		}
		version, ok := tt.Find(fmt.Sprintf(v.tr(keyUpdateVersion)(), "v1.2.3"))
		notes, hasNotes := tt.Find(v.tr(keyViewUpdate)())
		download, hasDownload := tt.Find(v.tr(keyInstallUpdate)())
		if !ok || !hasNotes || !hasDownload || version.X+version.W > notes.X || notes.X+notes.W > download.X || download.X+download.W > 820 {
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
			t.Fatal("badge did not clear")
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
		return &mygo.Update{Version: "v1.2.3"}, nil
	}
	v.openSettings(keyAbout)
	tt.Frame()
	click(t, tt, v.tr(keyCheckSelf)())
	if pending == nil || !tt.HasText(v.tr(keyCheckingSelf)()) {
		t.Fatal("missing check progress", tt.Texts())
	}
	pending()
	tt.Frame()
	if v.updates.open.Peek() || v.updates.installing.Peek() || tt.HasText(v.tr(keyCheckSelf)()) ||
		!tt.HasText(fmt.Sprintf(v.tr(keyUpdateVersion)(), "v1.2.3")) || !tt.HasText(v.tr(keyViewUpdate)()) || !tt.HasText(v.tr(keyInstallUpdate)()) {
		t.Fatal("manual check should offer a choice without starting an update", tt.Texts())
	}
}

func TestSoftwareUpdateRequiresExplicitInstall(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(1180, 840)
	a, err := app.Open(t.Context(), t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	v.ctx, v.app = t.Context(), a
	v.post = func(f func()) { f() }
	v.background = v.post
	offer := &mygo.Update{Version: "1.2.3", Notes: "Release highlights"}
	count, installs := 0, 0
	v.updates.check = func(context.Context) (*mygo.Update, error) { count++; return offer, nil }
	v.updates.install = func(up *mygo.Update, _ context.Context, progress func(int64, int64)) error {
		if up != offer {
			t.Fatal("wrong update")
		}
		installs++
		progress(3, 4)
		if installs == 1 {
			return errors.New("invalid signature")
		}
		// A failed patch falls back to an archive within the same install.
		progress(4, 4)
		progress(1, 100)
		if got := v.updates.percent.Peek(); got != 1 || v.updates.ready.Peek() {
			t.Fatal("stale delta progress", got)
		}
		return nil
	}
	v.startSoftwareUpdates()
	tt.Advance(9 * time.Second)
	if count != 1 || !v.updates.available() || installs != 0 || v.page.Peek() != pageRelease {
		t.Fatal(count, installs)
	}
	v.openSettings(keyAbout)
	tt.Frame()
	tt.Advance(time.Second)
	if tt.HasText(offer.Notes) || !tt.HasText(v.tr(keyInstallUpdate)()) || !tt.HasText(v.tr(keyUpdateHint)()) {
		t.Fatal("expected inline update actions with notes still closed")
	}
	click(t, tt, v.tr(keyViewUpdate)())
	tt.Advance(time.Second)
	if !tt.HasText(offer.Notes) || !tt.HasText("v1.2.3") || installs != 0 || count != 1 {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyUpdateLater)())
	tt.Advance(time.Second)
	if tt.HasText(offer.Notes) || installs != 0 {
		t.Fatal("dismissed update started or remained visible")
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
	if !v.updates.installing.Peek() || complete == nil || !tt.HasText(fmt.Sprintf(v.tr(keyInstallingUpdate)(), 0)) {
		t.Fatal("closing the dialog interrupted the download")
	}
	click(t, tt, v.tr(keyViewUpdate)())
	tt.Advance(time.Second)
	complete()
	tt.Frame()
	if !tt.HasText(v.tr(keyRestartUpdate)()) || installs != 2 {
		t.Fatal(installs, tt.Texts())
	}
	tt.KeyPress(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if !tt.HasText(v.tr(keyUpdateReady)()) || !tt.HasText(v.tr(keyRestartUpdate)()) {
		t.Fatal("missing inline restart action", tt.Texts())
	}
	click(t, tt, v.tr(keyViewUpdate)())
	tt.Advance(time.Second)
	if !tt.HasText(v.tr(keyRestartUpdate)()) || installs != 2 || count != 1 {
		t.Fatal("reopening lost the ready update")
	}
	if _, err := a.Downloads.Enqueue(t.Context(), downloader.Resource{URL: urlGithubComORReleasesDownloadV1AppZip}, filepath.Join(t.TempDir(), "app.zip")); err != nil {
		t.Fatal(err)
	}
	click(t, tt, v.tr(keyRestartUpdate)())
	if !tt.HasText(v.tr(keyRestartAfterTasks)()) || !a.Downloads.HasWork() {
		t.Fatal("restart must not interrupt pending tasks")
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
	tt.Advance(4 * time.Second)
	click(t, tt, wantCheckSelf)
	tt.Advance(3 * time.Second)
	if !tt.HasText(message) || strings.Count(strings.Join(tt.Texts(), lineBreak), message) != 1 {
		t.Fatal(msgSameErrorShouldRestartASingleToast, tt.Texts())
	}
	tt.Advance(4 * time.Second)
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
		loginLabel, trayLabel = "登录时打开", "关闭窗口后在菜单栏保持运行"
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
