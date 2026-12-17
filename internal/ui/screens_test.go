package ui

import (
	"fmt"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

func TestSoftwareUpdateScreens(t *testing.T) {
	dir := os.Getenv(testStitchPreview)
	if dir == emptyString {
		t.Skip(msgOptionalNativeScreenshots)
	}
	defer mygo.App.SetVersion(mygo.App.Version())
	mygo.App.SetVersion(sample122)
	for _, lang := range []string{languageChinese, languageEnglish} {
		tt, v := shellWithTheme(t, lang == languageEnglish)
		tt.SetReduceMotion(true)
		if lang == languageEnglish {
			tt.Resize(testDIP820, testDIP600)
		}
		v.language.Set(lang)
		v.openSettings(keyAbout)
		v.updates.offer.Set(&mygo.Update{Version: sample123})
		capture := func(name string) {
			tt.Frame()
			tt.Frame()
			savePreview(t, filepath.Join(dir, sampleUpdate+name+hyphen+lang+extPng), tt.Image())
		}
		capture(keyAvailable)
		v.updates.installing.Set(true)
		v.updates.percent.Set(testDIP64)
		capture(sampleProgress)
		v.updates.installing.Set(false)
		v.updates.ready.Set(true)
		capture(keyReady)
	}
}

func TestTrayScreens(t *testing.T) {
	dir := os.Getenv(testStitchPreview)
	if dir == emptyString {
		t.Skip(msgOptionalNativeScreenshots)
	}
	for _, lang := range []string{languageChinese, languageEnglish} {
		_, v := shellWithTheme(t, lang == languageEnglish)
		v.language.Set(lang)
		populateSamples(v)
		tasks := append([]downloader.Task(nil), v.tasks.Peek()...)
		tasks[firstIndex].Path = fileGitHubDownloaderWindowsAmd64SetupExe
		tasks[secondIndex].Path = fileFilee260Zip
		v.tasks.Set(append(tasks, downloader.Task{ID: sampleExtra, Path: filePulseSetupExe, State: downloader.StateDownloading, Resource: downloader.Resource{Size: -unitStep}}))
		panel := ui.NewTester(v.trayPanel, trayPreviewWidth, testDIP300)
		panel.SetScale(testRatio1p5)
		panel.SetReduceMotion(true)
		for _, key := range []string{keyActive, keyTaskIdle} {
			if key == keyTaskIdle {
				v.tasks.Set(nil)
			}
			panel.Frame()
			panel.Frame()
			footer, ok := panel.Find(v.tr(keyTrayMenu)())
			if !ok {
				t.Fatal(panel.Texts())
			}
			panel.Resize(trayPreviewWidth, footer.Y+footer.H+testDIP13)
			panel.Frame()
			savePreview(t, filepath.Join(dir, sampleTray+key+hyphen+lang+extPng), panel.Image())
		}
		for _, ms := range []int{testDIP300, testDIP480} {
			v.observations.Set([]network.Observation{{
				At: v.clock.Peek(), Route: sourceSystemDNS, Status: http.StatusOK,
				Duration: time.Duration(ms) * time.Millisecond,
			}})
			panel.Frame()
			savePreview(t, filepath.Join(dir, fmt.Sprintf(fileTrayDSPng, ms, lang)), panel.Image())
		}
		panel.Close()
	}
}

// Set STITCH_PREVIEW to an output directory to compare native renders with docs/design.
// Fixture data stays in tests and never enters the application store.
func TestStitchScreens(t *testing.T) {
	dir := os.Getenv(testStitchPreview)
	if dir == emptyString {
		t.Skip(msgOptionalNativeScreenshots)
	}
	for _, spec := range []struct {
		name, lang  string
		w, h, scale float32
		dark        bool
	}{
		{testLight, languageChinese, testDIP1180, testDIP840, sampleCount1, false}, {testDarkStitchScreens, languageChinese, testDIP1280, testDIP800, sampleCount1, true}, {testCompact, languageEnglish, testDIP820, testDIP600, sampleCount1, false},
		{testMedium, languageEnglish, testDIP1100, testDIP760, testRatio1p25, true}, {testLarge, languageChinese, testDIP1440, testDIP900, testRatio1p5, false}, {testRetina, languageEnglish, testDIP820, testDIP600, sampleCount2, true},
	} {
		t.Run(spec.name, func(t *testing.T) {
			tt, v := shellWithTheme(t, spec.dark)
			tt.SetReduceMotion(true)
			tt.Resize(spec.w, spec.h)
			tt.SetScale(spec.scale)
			v.language.Set(spec.lang)
			capture := func(name string) {
				tt.Frame()
				tt.Frame()
				savePreview(t, filepath.Join(dir, name+hyphen+spec.name+extPng), tt.Image())
			}
			v.page.Set(pageOverview)
			capture(testStart)
			populateSamples(v)
			for _, key := range []string{pageOverview, pageRelease, pageDownloads, pageLibrary, pageDiagnostics, pageSettings} {
				v.page.Set(key)
				if key == pageDiagnostics {
					v.checks.Set(withCheck(v.checks.Peek(), sampleArchiveCheck(v.clock.Peek())))
				}
				if key == pageSettings {
					for _, tab := range []string{keyAppearance, keyNetwork, pageIPs, pageChannels, keyDownloadPrefs, keyData, keyAbout} {
						v.settingsTab.Set(tab)
						capture(tab)
						if tab == keyAbout {
							v.alert(errorText(spec.lang, &network.StatusError{Status: http.StatusNotFound}, true))
							capture(testToast)
						}
					}
				} else {
					capture(key)
				}
				if key == pageLibrary {
					v.ctx = t.Context()
					click(t, tt, v.tr(keyAddApp)())
					tt.Advance(time.Second)
					capture(keyAddApp)
					click(t, tt, v.tr(keyCancel)())
					v.inspecting.Set(appInspection{id: sampleID1})
					capture(testDetails)
					click(t, tt, v.tr(keyRemoveApp)())
					capture(keyConfirmRemove)
					click(t, tt, v.tr(keyCancel)())
					click(t, tt, v.tr(keyManageIcon)())
					tt.Advance(time.Second)
					capture(keyManageIcon)
					tt.KeyPress(sampleCount0, ui.KeyEscape)
					v.inspecting.Set(appInspection{})
					tt.Frame()
					click(t, tt, v.tr(keySeeVersions)())
					capture(keySeeVersions)
					click(t, tt, v.tr(keyReleaseAssets)())
					capture(keyReleaseAssets)
					v.inspecting.Set(appInspection{})
				}
				if key == pageDiagnostics {
					if b, ok := tt.Find(v.tr(keyExpand)()); !ok || b.Y+b.H > spec.h-testDIP16 {
						tt.Scroll(ui.Point{X: spec.w / testDIP2, Y: spec.h / testDIP2}, testDIP0, testDIP420)
						tt.Frame()
					}
					click(t, tt, v.tr(keyExpand)())
					tt.Scroll(ui.Point{X: spec.w / testDIP2, Y: spec.h / testDIP2}, testDIP0, testDIP450)
					capture(testExpanded)
				}
			}
		})
	}
}

func sampleArchiveCheck(at time.Time) network.Check {
	return network.Check{Host: network.ArchiveHost, Route: sourceSystemDNS, Status: http.StatusFound, Duration: testMilliseconds85 * time.Millisecond, At: at}
}

func populateSamples(v *desktopShell) {
	now := time.Date(timeField2026, timeField12, timeField12, timeField17, timeField40, timeField0, timeField0, time.Local)
	v.clock.Set(now)
	var checks []network.Check
	var obs []network.Observation
	entries := map[string][]string{}
	for i, h := range network.DiagnosticHosts() {
		ip := fmt.Sprintf(test19202, i+indexStep)
		entries[h] = []string{ip}
		c := network.Check{At: now, DNS: testMilliseconds2 * time.Millisecond, TCP: time.Duration(sampleCount9+i*sampleCount3) * time.Millisecond, TLS: testMilliseconds14 * time.Millisecond, TTFB: testMilliseconds7 * time.Millisecond, TLSVersion: testTLS13, Issuer: testExampleCA, Host: h, IP: ip, Route: sourceOfficialMapping, Status: http.StatusOK, Duration: time.Duration(testDIP32+i*sampleCount3) * time.Millisecond}
		if i != wantCount1 {
			c.Baseline = &network.Check{Host: h, IP: ip, Status: http.StatusOK, Duration: testMilliseconds132 * time.Millisecond}
		}
		checks = append(checks, c)
	}
	for i, ms := range []int{sampleCount28, testDIP36, testDIP37, testDIP36, testDIP34, testDIP37, testDIP42, testDIP43, testDIP42, testDIP37, testDIP34, testDIP31, testDIP36, testDIP37, testDIP41, testDIP43} {
		obs = append(obs, network.Observation{At: now.Add(time.Duration(i-sampleCount15) * testMinutes2 * time.Minute), Route: sourceOfficialMapping, Status: http.StatusOK, Duration: time.Duration(ms) * time.Millisecond})
	}
	v.hosts.Set(network.HostsSnapshot{ConfirmedAt: now.Add(-time.Minute), Entries: entries})
	v.observations.Set(obs)
	v.checks.Set(checks)
	cards := sampleCards(cardCount6)
	cards[secondIndex].Latest.Owner, cards[secondIndex].Latest.Repo = sampleOwner1, testLocalSend
	cards[secondIndex].Checked = now
	cards[secondIndex].Latest.Assets = []github.Asset{
		{ID: sampleID1, Name: testWinX64Zip, Size: sampleBytes18200000}, {ID: sampleID2, Name: testLinuxX64Zip, Size: sampleBytes17000000},
	}
	v.cards.Set(cards)
	v.recent.Set([]string{testJqlangJq, testCliCli, testNeovimNeovim})
	r := github.Release{Owner: testJqlang, Repo: testJq, Tag: testV181, PublishedAt: now, Provider: sourceOfficialAPI, Body: wantReleaseNotesPopulateSamples}
	var tasks []downloader.Task
	for i, state := range []string{downloader.StateDownloading, downloader.StateVerifying, downloader.StatePaused, downloader.StateFailed, downloader.StateCompleted, downloader.StateQueued} {
		name := testJq2 + []string{testWindowsX64Exe, testDarwinArm64Zip, testLinuxAmd64, testWinArm64Exe, testChecksumsTxt, testLinuxArm64}[i]
		r.Assets = append(r.Assets, github.Asset{Name: name, Size: sampleBytes18200000, ID: int64(i + indexStep)})
		tasks = append(tasks, downloader.Task{ID: fmt.Sprint(i), Path: name, Resource: downloader.Resource{Size: sampleBytes18200000}, State: state, Transferred: testDIP12345000, VerifiedBytes: sampleBytes6800000, BytesPerSecond: testDIP8350000})
	}
	v.volume.Set(diskSnapshot{path: testCDownloads, Volume: downloader.Volume{Available: testDIP123 << gibShift, Total: testDIP512 << gibShift}})
	v.tasks.Set(tasks)
	for i := testDIP59; i >= firstIndex; i-- {
		tasks = append([]downloader.Task(nil), tasks...)
		tasks[firstIndex].BytesPerSecond = testDIP6200000 + int64(testDIP60-i)*testDIP36000
		v.tasks.Set(tasks)
		v.clock.Set(now.Add(-time.Second * time.Duration(i)))
	}
	v.release.Set(r)
}

func savePreview(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(f, img)
	if closeErr := f.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
}

var windowSizes = [][pairLength]int{{testDIP820, testDIP600}, {testDIP1000, testDIP680}, {testDIP1280, testDIP800}, {testDIP1440, testDIP900}, {testDIP1920, testDIP1080}, {testDIP2560, testDIP1440}}

// Use long lists so that the bottom of the viewport is actually exercised.
func populateLayout(v *desktopShell) {
	populateSamples(v)
	v.cards.Set(sampleCards(cardCount40))
	tasks, release := v.tasks.Peek(), v.release.Peek()
	for i := len(tasks); i < wantCount36; i++ {
		// Extra rows must not multiply the speed already sampled for the graph.
		task := tasks[i%sampleCount6]
		if task.State == downloader.StateDownloading {
			task.State, task.BytesPerSecond, task.Transferred = downloader.StateQueued, sampleCount0, sampleCount0
		}
		task.ID = fmt.Sprint(i)
		task.Path = fmt.Sprintf(testArchiveZip, i)
		tasks = append(tasks, task)
		asset := release.Assets[i%sampleCount6]
		asset.ID, asset.Name = int64(i+indexStep), task.Path
		release.Assets = append(release.Assets, asset)
	}
	v.tasks.Set(tasks)
	v.release.Set(release)
}

// STITCH_MATRIX enables full size renders. Scale changes the native device
// pixel ratio, independently of the logical client area.
func TestResponsiveScreens(t *testing.T) {
	dir := os.Getenv(testStitchMatrix)
	if dir == emptyString {
		t.Skip(msgOptionalDPIMatrix)
	}
	for _, theme := range []string{testLight, testDarkStitchScreens} {
		t.Run(theme, func(t *testing.T) {
			tt, v := shellWithTheme(t, theme == testDarkStitchScreens)
			tt.SetReduceMotion(true)
			tt.SetTitleBar(ui.TitleBar{Height: testDIP36, Right: testDIP144})
			populateLayout(v)
			for _, dpi := range []int{testDIP100, testDIP125, testDIP150} {
				tt.SetScale(float32(dpi) / testDIP100)
				for _, size := range windowSizes {
					w, h := size[firstIndex], size[secondIndex]
					tt.Resize(float32(w), float32(h))
					for _, key := range []string{pageOverview, pageRelease, pageDownloads, pageLibrary, pageDiagnostics, keyAppearance, pageIPs, pageChannels} {
						switch key {
						case keyAppearance, pageIPs, pageChannels:
							v.openSettings(key)
						default:
							v.page.Set(key)
						}
						tt.Frame()
						tt.Frame()
						img := tt.Image()
						name := fmt.Sprintf(testXPng, w, h, dpi, theme, key)
						if img.Bounds().Dx() != w*dpi/testDIP100 || img.Bounds().Dy() != h*dpi/testDIP100 {
							t.Fatalf(msgResponsiveScreens, name, img.Bounds())
						}
						savePreview(t, filepath.Join(dir, name), img)
					}
				}
			}
		})
	}
}

const (
	cardCount40                              = 40
	fileFilee260Zip                          = "Filee-2.6.0.zip"
	fileGitHubDownloaderWindowsAmd64SetupExe = "GitHub-Downloader-windows-amd64-setup.exe"
	filePulseSetupExe                        = "PulseSetup.exe"
	fileTrayDSPng                            = "tray-%d-%s.png"
	sample122                                = "1.2.2"
	sampleExtra                              = "extra"
	sampleOwner1                             = "owner1"
	sampleProgress                           = "progress"
	sampleTray                               = "tray-"
	sampleUpdate                             = "update-"
)
