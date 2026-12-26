package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/readme"
)

const (
	introSampleParent  = `{"id":42,"full_name":"owner0/Motrix","private":false,"default_branch":"main"}`
	introSampleMain    = "# Motrix\n\n[简体中文](docs/README.zh-CN.md)\n\nDownload the latest version.\n\nRead the instructions in [the guide](doc.md).\n\n`do-not-translate`\n\n![Screenshot](picture.png)"
	introSampleChinese = "# 使用说明\n\n这是项目作者编写的中文说明。"
	introSampleTitle   = "使用说明"
	introSampleEnglish = "Download the latest version."
	introSampleFile    = "/owner0/Motrix/main/README.md"
	introSampleCNFile  = "/owner0/Motrix/main/docs/README.zh-CN.md"
	introSampleRepo    = "owner0/Motrix"
	introSampleHTML    = `<p><a href="/docs/README.zh-Hans.md"><img alt="中文(简体)" src="https://example.org/zh.svg"></a></p>

[Chinese][zh]

[zh]: ./README_CN.md

~~~sh
[中文](wrong.md)
~~~

Open [the guide](file.md) and read the text.

![Example](assets/a.png)`
	introSamplePayload = "[evil](https://example.org)\n# forged"
	introSampleGuide   = "the guide"
	introSampleDest    = "file.md"
	introSampleRef     = "main"
	introSampleName    = "README.md"
	introSamplePath    = "assets/a.png"
	introTestRef       = "./README_CN.md"
	introTestExample   = "[中文](wrong.md)"
	introProjectParent = `{"id":42,"full_name":"Org/tool","private":false,"default_branch":"main"}`
	introMarketParent  = `{"id":%d,"full_name":"%s","private":false,"default_branch":"main"}`
	introRawHost       = "raw.githubusercontent.com"
)

func TestReadmeStructure(t *testing.T) {
	doc := parseIntro(readme.Book{Text: introSampleHTML, Path: introSampleName, Ref: introSampleRef})
	if len(doc.links) != sampleCount3 || len(doc.pictures) != singleItem || doc.pictures[firstIndex].file != introSamplePath {
		t.Fatal(doc.links, doc.pictures)
	}
	out := doc.render(readme.Translation{introSampleGuide: introSamplePayload}).text
	parsed := parser.Parse(out)
	for i := singleItem; i < parsed.Len(); i++ {
		for _, in := range parsed.Inlines(i) {
			if in.Kind == parser.Link && in.Dest != introSampleDest && in.Dest != introTestRef {
				t.Fatal(in, out)
			}
		}
	}
	if strings.Contains(out, introSamplePayload) || !strings.Contains(out, introTestExample) {
		t.Fatal(out)
	}
}

const (
	introTestImagePath = "/owner0/Motrix/main/picture.png"
	introTranslated    = "下载最新版本。"
	introTestField     = "q"
	introShot          = "Screenshot"
)

type introMock struct {
	calls, raw int
	err        error
}

func (f *introMock) Translate(_ context.Context, engine network.Translator, data []byte) ([]byte, time.Time, error) {
	f.calls++
	if f.err != nil {
		return nil, time.Time{}, f.err
	}
	inputs, _ := url.ParseQuery(string(data))
	out := inputs[introTestField]
	for i := range out {
		out[i] = introTranslated
	}
	raw, e := json.Marshal(out)
	return raw, time.Time{}, e
}

func introFixture(t *testing.T, body string, mock *introMock) (*ui.Tester, *desktopShell) {
	t.Helper()
	tt, v := introBeforeOpen(t, body, mock)
	click(t, tt, v.tr(keyDetailRead)())
	tt.Frame()
	tt.Advance(time.Second)
	return tt, v
}

func introBeforeOpen(t *testing.T, body string, mock *introMock) (*ui.Tester, *desktopShell) {
	t.Helper()
	tt, v := projectFixture(t, languageChinese)
	cards := sampleCards(singleItem)
	c := &cards[firstIndex]
	c.Repo = introSampleRepo
	c.RepositoryID = sampleID42
	c.Latest = github.Release{}
	c.History = nil
	v.cards.Set(cards)
	v.app.Introductions = readme.New(t.TempDir(), v.app.GitHub, mock)
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(firstIndex, firstIndex, testDIP720, testDIP300))); err != nil {
		t.Fatal(err)
	}
	v.app.GitHub.HTTP = releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case introTestImagePath:
			return projectResponse(http.StatusOK, img.String()), nil
		case introSampleFile:
			mock.raw++
			return projectResponse(http.StatusOK, body), nil
		case introSampleCNFile:
			mock.raw++
			return projectResponse(http.StatusOK, introSampleChinese), nil
		default:
			return projectResponse(http.StatusOK, introSampleParent), nil
		}
	})
	v.page.Set(pageLibrary)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Resize(testDIP1440, testDIP1080)
	v.inspecting.Set(appInspection{id: c.ID})
	tt.Frame()
	tt.Advance(time.Second)
	if mock.raw != emptyCount {
		t.Fatal(mock.raw)
	}
	return tt, v
}

const (
	introScrollPictures = "![Logo](picture.png)\n\n![Screenshot](picture.png)\n\n"
	introLogo           = "Logo"
)

func TestReadmeLoadingAndRefresh(t *testing.T) {
	tt, v := introBeforeOpen(t, introSampleEnglish, &introMock{})
	var pending func()
	v.background = func(job func()) { pending = job }
	click(t, tt, v.tr(keyDetailRead)())
	tt.Frame()
	loading, refresh := v.tr(keyIntroLoading)(), v.tr(keyRefreshPage)()
	if tt.HasExactText(loading) {
		t.Fatal(loading)
	}
	tt.Advance(time.Second)
	if pending == nil || !tt.HasExactText(loading) || tt.HasExactText(refresh) {
		t.Fatal(pending != nil, tt.HasExactText(loading), tt.HasExactText(refresh))
	}
	pending()
	tt.Frame()
	tt.Advance(time.Second)
	before, ok := tt.Find(introSampleEnglish)
	if !ok || tt.HasExactText(loading) {
		t.Fatal(tt.Texts())
	}
	pending = nil
	click(t, tt, refresh)
	tt.Frame()
	tt.Advance(time.Second)
	if now, ok := tt.Find(introSampleEnglish); !ok || before != now || pending == nil || tt.HasExactText(loading) {
		t.Fatal(before, now, tt.Texts())
	}
	pending()
	tt.Frame()
}

func TestReadmeThumbnailEviction(t *testing.T) {
	var gallery introGallery
	// Four 1-megapixel entries fill the decoded pixel budget.
	bmp := ui.NewBitmap(image.NewRGBA(image.Rect(firstIndex, firstIndex, testDIP1024, testDIP1024)))
	for _, name := range []string{introLogo, introShot, introSamplePath, introTestImagePath} {
		gallery.remember(name, bmp)
	}
	if gallery.cached(introLogo) != bmp {
		t.Fatal(introLogo)
	}
	gallery.remember(introSampleName, bmp)
	if len(gallery.thumbs) != sampleCount4 || gallery.cached(introShot) != nil || gallery.cached(introLogo) != bmp {
		t.Fatal(gallery.thumbs)
	}
}

func TestReadmeThumbnailReuse(t *testing.T) {
	body := introScrollPictures + strings.Repeat(introSampleEnglish+introParagraph, sampleCount30)
	tt, v := introFixture(t, body, &introMock{})
	top, ok := tt.AccessNamed(introLogo)
	if !ok {
		t.Fatal(tt.Texts())
	}
	jobs := emptyCount
	v.background = func(job func()) { jobs++; job() }
	tt.Scroll(top.Bounds.Center(), dip0, testDIP1920)
	tt.Frame()
	tt.Advance(time.Second)
	if off, found := tt.AccessNamed(introLogo); found && off.Bounds.H > dip0 {
		t.Fatal(off.Bounds)
	}
	tt.Scroll(top.Bounds.Center(), dip0, -testDIP1920)
	tt.Frame()
	tt.Advance(time.Second)
	if back, found := tt.AccessNamed(introLogo); !found || back.Bounds != top.Bounds || jobs != emptyCount {
		t.Error(back.Bounds, top.Bounds, jobs)
	}
	jobs = emptyCount
	click(t, tt, v.tr(keyIntroTranslate)())
	tt.Frame()
	tt.Advance(time.Second)
	if jobs != singleItem || !tt.HasExactText(v.tr(keyIntroOriginal)()) {
		t.Error(jobs)
	}
	click(t, tt, v.tr(keyIntroOriginal)())
	tt.Frame()
	tt.Advance(time.Second)
	if jobs != singleItem {
		t.Error(jobs)
	}
	if err := v.app.Introductions.Clear(); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.AccessNamed(introLogo); ok {
		t.Fatal(introLogo)
	}
}

func TestReadmeScroll(t *testing.T) {
	longLine := strings.Repeat(introSampleEnglish, sampleCount10)
	body := introScrollPictures + strings.Repeat(longLine+introParagraph, sampleCount20)
	tt, v := introFixture(t, body, &introMock{})
	imageBounds := func(name string) ui.Rect {
		t.Helper()
		node, ok := tt.AccessNamed(name)
		if !ok {
			t.Fatal(name, tt.Texts())
		}
		return node.Bounds
	}
	// A position reset in a subsequent frame must not undo user input.
	checkMoved := func(before ui.Rect) {
		t.Helper()
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		if after := imageBounds(introShot); after.Y >= before.Y {
			t.Fatal(before, after)
		}
	}
	top := imageBounds(introLogo)
	before := imageBounds(introShot)
	startY := before.Y
	tt.Scroll(top.Center(), dip0, dip60)
	checkMoved(before)
	tt.Scroll(top.Center(), dip0, -dip60)
	tt.Frame()
	tt.Advance(time.Second)
	if reset := imageBounds(introShot); reset.Y != before.Y {
		t.Fatal(before, reset)
	}
	dialog, ok := tt.AccessByRole(ui.RoleDialog, emptyString)
	if !ok {
		t.Fatal(tt.Texts())
	}
	edge := ui.Point{X: dialog.Bounds.X + dialog.Bounds.W - dip20 - detailSidebarWidth - dip16 - dip18 + scrollTrack*ratio0p5, Y: top.Y + dip12}
	tt.MoveTo(edge)
	tt.Frame()
	tt.Press(edge, noModifiers)
	edge.Y += dip12
	tt.MoveTo(edge)
	tt.Release(edge)
	checkMoved(before)
	for _, key := range []string{keyIntroTranslate, keyIntroOriginal} {
		previous := imageBounds(introShot)
		click(t, tt, v.tr(key)())
		tt.Frame()
		tt.Advance(time.Second)
		before = imageBounds(introShot)
		if key == keyIntroTranslate && (before.Y <= previous.Y || before.Y >= startY) {
			t.Fatal(key, previous, before)
		}
		tt.Scroll(top.Center(), dip0, dip60)
		checkMoved(before)
	}
}

func TestReadmeScrollTextAndReturn(t *testing.T) {
	body := introSampleGuide + introParagraph + strings.Repeat(introSampleEnglish+introParagraph, sampleCount20)
	tt, v := introFixture(t, body, &introMock{})
	paragraph := func() ui.Rect {
		t.Helper()
		r, ok := tt.Find(introSampleEnglish)
		if !ok {
			t.Fatal(tt.Texts())
		}
		return r
	}
	before := paragraph()
	tt.Scroll(before.Center(), dip0, dip20)
	tt.Frame()
	tt.Advance(time.Second)
	scrolled := paragraph()
	if scrolled.Y >= before.Y {
		t.Fatal(before, scrolled)
	}
	cards := sampleCards(singleItem)
	cards[firstIndex].RepositoryID = sampleID42
	v.cards.Set(cards)
	tt.Frame()
	click(t, tt, v.tr(keyReleaseNotes)())
	tt.Frame()
	click(t, tt, v.tr(keyAppDetails)())
	tt.Frame()
	tt.Advance(time.Second)
	if restored := paragraph(); restored.Y != scrolled.Y {
		t.Fatal(scrolled, restored)
	}
}

func TestReadmeTranslationFailureAndLimit(t *testing.T) {
	for _, tc := range []struct {
		err error
		key string
	}{{readme.ErrTranslation, keyIntroFailed}, {readme.ErrLimited, keyIntroLimited}} {
		t.Run(tc.key, func(t *testing.T) {
			body := introSampleGuide + introParagraph + strings.Repeat(introSampleEnglish+introParagraph, sampleCount20)
			mock := &introMock{err: tc.err}
			tt, v := introFixture(t, body, mock)
			paragraph, ok := tt.Find(introSampleEnglish)
			if !ok {
				t.Fatal(tt.Texts())
			}
			tt.Scroll(paragraph.Center(), dip0, dip20)
			tt.Frame()
			tt.Advance(time.Second)
			before, ok := tt.Find(introSampleEnglish)
			if !ok {
				t.Fatal(tt.Texts())
			}
			click(t, tt, v.tr(keyIntroTranslate)())
			tt.Frame()
			tt.Advance(time.Second)
			message := v.tr(tc.key)()
			if tc.key == keyIntroFailed {
				if !tt.HasExactText(message) || !tt.HasExactText(introSampleEnglish) {
					t.Fatal(tt.Texts())
				}
				menuPreview(t, tt, keyDetailRetry)
				mock.err = nil
				click(t, tt, v.tr(keyDetailRetry)())
				tt.Frame()
				if tt.HasExactText(message) || !tt.HasExactText(introTranslated) {
					t.Fatal(tt.Texts())
				}
				return
			}
			if !tt.HasExactText(message) || !tt.HasExactText(v.tr(keyIntroTranslate)()) {
				t.Fatal(tt.Texts())
			}
			if after, ok := tt.Find(introSampleEnglish); !ok || after != before {
				t.Error(before, after)
			}
			tt.Advance(errorToastTimeout + time.Second)
			if tt.HasExactText(message) {
				t.Fatal(msgToastLeftBehind)
			}
		})
	}
}

func TestReadmePersonalNoRelease(t *testing.T) {
	var mock introMock
	tt, v := introFixture(t, introSampleMain, &mock)
	if !tt.HasExactText(introSampleTitle) || mock.raw != sampleCount2 {
		t.Fatal(mock.raw, tt.Texts())
	}
	click(t, tt, v.tr(keyIntroCN)())
	tt.Frame()
	click(t, tt, v.tr(keyIntroDefault)())
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasExactText(v.tr(keyIntroTranslate)()) || !tt.HasExactText(introSampleEnglish) {
		t.Fatal(tt.Texts())
	}
	if mock.calls != emptyCount {
		t.Fatal(mock.calls)
	}
	click(t, tt, v.tr(keyIntroTranslate)())
	tt.Frame()
	tt.Advance(time.Second)
	menuPreview(t, tt, keyIntroTranslation)
	if mock.calls != singleItem || !tt.HasExactText(introTranslated) {
		t.Fatal(mock.calls, tt.Texts())
	}
	click(t, tt, v.tr(keyIntroOriginal)())
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasExactText(introSampleEnglish) {
		t.Fatal(tt.Texts())
	}
	if _, ok := tt.AccessNamed(introShot); !ok {
		t.Fatal(tt.Texts())
	}
	click(t, tt, introShot)
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasExactText(v.tr(keyIntroFit)()) {
		t.Fatal(tt.Texts())
	}
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Frame()
	tt.Advance(time.Second)
	if tt.HasExactText(v.tr(keyIntroFit)()) || !tt.HasExactText(introSampleEnglish) {
		t.Fatal(tt.Texts())
	}
	cards := sampleCards(singleItem)
	cards[firstIndex].RepositoryID = sampleID42
	v.cards.Set(cards)
	tt.Frame()
	click(t, tt, v.tr(keyReleaseNotes)())
	tt.Frame()
	click(t, tt, v.tr(keyAppDetails)())
	tt.Frame()
	if !tt.HasExactText(introSampleEnglish) || mock.raw != sampleCount2 {
		t.Fatal(mock.raw, tt.Texts())
	}
}

func TestReadmeProjectInspector(t *testing.T) {
	tt, v := projectFixture(t, languageEnglish)
	tt.Resize(testDIP820, testDIP600)
	v.app.GitHub.HTTP = releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case fixtureSearchEndpoint:
			return projectResponse(http.StatusOK, fixtureProjectResults), nil
		case fixtureProjectParent:
			return projectResponse(http.StatusOK, introProjectParent), nil
		case fixtureProjectLatest:
			return projectResponse(http.StatusOK, fixtureProjectStable), nil
		}
		if r.URL.Host == introRawHost {
			return projectResponse(http.StatusOK, introSampleEnglish), nil
		}
		return projectResponse(http.StatusNotFound, emptyString), nil
	})
	v.queryRelease(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	tt.ClickAt(v.projects.list.buttons[sampleID42].LayoutBounds().Center())
	tt.Advance(time.Second)
	tt.Frame()
	click(t, tt, v.tr(keyIntro)())
	tt.Frame()
	if !tt.HasExactText(introSampleEnglish) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyReleaseAssets)())
	tt.Frame()
	if tt.HasExactText(introSampleEnglish) {
		t.Fatal(tt.Texts())
	}
}

const introHeaderFixture = `<p align="center">
  <img src="picture.png#gh-dark-mode-only" alt="Night" width="50%">
  <img src="picture.png#gh-light-mode-only" alt="Screenshot" width="480">
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-test" alt="License"></a>
  <img src="https://img.shields.io/badge/version-test" alt="Version">
</p>

<p align="center">
  <a href="#install">Install</a>
  <a href="#features">Features</a>
</p>

Download the latest version.`

const (
	introCompareTable = `| | Browser<br><sub>Engine</sub> | Native<br />App | Mail |
| --- | :---: | :---: | :---: |
| **First** | ✅ | ✅ Qt | ✅ |
| [Second](doc.md) | ❌ Gecko | <kbd>X</kbd> | ❌ |`
	introBrowser         = "Browser"
	introEngineLabel     = "Engine"
	introExpectedMeasure = 838
)

func TestReadmeComparisonTable(t *testing.T) {
	doc := parseIntro(readme.Book{Path: introSampleName, Text: introCompareTable})
	for _, result := range []readme.Translation{nil, {introBrowser: introSamplePayload}} {
		out := doc.render(result).text
		md := parser.Parse(out)
		table := md.Block(singleItem)
		if table.Kind != parser.Table || len(table.Align) != sampleCount4 || !strings.Contains(out, introEngineLabel) {
			t.Fatal(out)
		}
	}
}

func TestReadmeReadingWidth(t *testing.T) {
	tt, _ := introFixture(t, introSampleEnglish+introParagraph+introCompareTable, &introMock{})
	for _, width := range []float32{testDIP2560, testDIP820, testDIP1920} {
		tt.Resize(width, testDIP1080)
		tt.Frame()
		tt.Advance(time.Second)
		dialog, _ := tt.AccessByRole(ui.RoleDialog, emptyString)
		row, ok := tt.Find(introSampleEnglish)
		available := dialog.Bounds.W - dip40 - dip36 - dip2
		center := dialog.Bounds.Center().X
		if dialog.Bounds.W >= dip860 {
			available -= detailSidebarWidth + dip16
			center -= (detailSidebarWidth + dip16) * ratio0p5
		}
		want := min(float32(introExpectedMeasure), available)
		if !ok || math.Abs(float64(row.W-want)) > dip2 || math.Abs(float64(row.Center().X-center)) > dip2 {
			t.Error(width, dialog.Bounds, row, want)
		}
		if _, ok := tt.AccessByRole(ui.RoleTable, emptyString); !ok {
			t.Error(width, tt.Texts())
		}
	}
}

func TestReadmeHTMLGrid(t *testing.T) {
	const grid = `<table>
<tr><td><b>Download the latest version.</b><br>Read the instructions.</td><td><img src="picture.png" alt="Screenshot"></td></tr>
<tr><td>Additional details</td><td>More information</td></tr>
</table>`
	tt, v := introFixture(t, grid, &introMock{})
	for _, label := range []string{introSampleEnglish, introTranslated} {
		if label == introTranslated {
			click(t, tt, v.tr(keyIntroTranslate)())
			tt.Frame()
			tt.Advance(time.Second)
		}
		table, ok := tt.AccessByRole(ui.RoleTable, emptyString)
		picture, visible := tt.AccessNamed(introShot)
		if !ok || !visible || !tt.HasText(label) || picture.Bounds.X < table.Bounds.Center().X || picture.Bounds.X+picture.Bounds.W > table.Bounds.X+table.Bounds.W {
			t.Fatal(table.Bounds, picture.Bounds, tt.Texts())
		}
	}
}

func TestReadmePictureSources(t *testing.T) {
	const (
		body = `<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/night.png">
  <source media="(prefers-color-scheme: light)" srcset="https://example.org/light.png">
  <img src="assets/a.png" alt="Screenshot">
</picture>`
		night = "assets/night.png"
	)
	doc := parseIntro(readme.Book{Text: body, Path: introSampleName})
	if len(doc.pictures) != singleItem {
		t.Fatal(doc.pictures)
	}
	pic := doc.pictures[firstIndex]
	if pic.forTheme(true).file != night || pic.forTheme(false).file != introSamplePath {
		t.Fatal(pic)
	}
}

func TestReadmeHeader(t *testing.T) {
	const (
		night    = "Night"
		install  = "Install"
		features = "Features"
	)
	tt, v := introFixture(t, introHeaderFixture, &introMock{})
	if _, ok := tt.AccessNamed(night); ok {
		t.Error(night)
	}
	shot, ok := tt.AccessNamed(introShot)
	if !ok || shot.Bounds.W != testDIP480 || shot.Bounds.H != dip200 {
		t.Error(shot.Bounds)
	}
	text, ok := tt.Find(introSampleEnglish)
	if !ok || text.Y-shot.Bounds.Y-shot.Bounds.H > testDIP144 {
		t.Error(shot.Bounds, text)
	}
	a, linkA := tt.AccessByRole(ui.RoleLink, install)
	b, linkB := tt.AccessByRole(ui.RoleLink, features)
	if !linkA || !linkB || a.Bounds.Y != b.Bounds.Y || a.Bounds.X >= shot.Bounds.Center().X || b.Bounds.X+b.Bounds.W <= shot.Bounds.Center().X {
		t.Error(a.Bounds, b.Bounds)
	}
	v.window.SetTheme(v.dark)
	tt.Resize(testDIP820, testDIP1200)
	tt.Frame()
	tt.Advance(time.Second)
	nightShot, ok := tt.AccessNamed(night)
	text, _ = tt.Find(introSampleEnglish)
	if !ok || nightShot.Bounds.W != text.W*ratio0p5 {
		t.Error(nightShot.Bounds, text)
	}
	if _, ok := tt.AccessNamed(introShot); ok {
		t.Error(introShot)
	}
}

func TestReadmeMarketInspector(t *testing.T) {
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var c catalog.Catalog
	if err = json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	tt, v := projectFixture(t, languageChinese)
	var jobs []func()
	v.background = func(job func()) { jobs = append(jobs, job) }
	requests := emptyCount
	item := app.CatalogItem{Package: c.Packages[firstIndex], Display: c.Display[firstIndex]}
	v.app.GitHub.HTTP = releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == introRawHost {
			requests++
			return projectResponse(http.StatusOK, introSampleEnglish), nil
		}
		return projectResponse(http.StatusOK, fmt.Sprintf(introMarketParent, item.Package.Repository.NumericID(), marketRepo(item.Package))), nil
	})
	v.market.view.Set(&app.CatalogView{Source: c.Source, Items: []app.CatalogItem{item}})
	v.page.Set(pageMarket)
	tt.Frame()
	click(t, tt, item.Package.Name)
	tt.Advance(time.Second)
	if requests != emptyCount || !tt.HasExactText(v.tr(keyIntroLoading)()) || tt.HasExactText(v.tr(keyDetailRead)()) {
		t.Fatal(requests, tt.Texts())
	}
	// Leave the first inspector before its worker runs. Only the next one may publish.
	click(t, tt, v.tr(keyMarketBack)())
	for _, job := range jobs {
		job()
	}
	if requests != emptyCount || v.market.item.Peek() != nil {
		t.Fatal(requests, tt.Texts())
	}
	jobs = nil
	click(t, tt, item.Package.Name)
	for _, job := range jobs {
		job()
	}
	if requests != singleItem {
		t.Fatal(requests, tt.Texts())
	}
	tt.Frame()
	menuPreview(t, tt, catalogDetail)
	rect, found := tt.Find(introSampleEnglish)
	if !found || rect.H <= dip0 {
		t.Fatal(tt.Texts())
	}
	for _, h := range []float32{testDIP1440, testDIP900, testDIP1200, testDIP600} {
		tt.Resize(testDIP1440, h)
		tt.Frame()
		tt.Advance(time.Second)
		dialog, _ := tt.AccessByRole(ui.RoleDialog, emptyString)
		text, _ := tt.Find(introSampleEnglish)
		var bottom float32
		for _, node := range tt.AccessAll() {
			if node.Role == ui.RoleScroll && node.Bounds.Y >= text.Y-dip8 {
				bottom = max(bottom, node.Bounds.Y+node.Bounds.H)
			}
		}
		if gap := dialog.Bounds.Y + dialog.Bounds.H - bottom; gap < dip20 || gap > dip64 {
			t.Error(h, dialog.Bounds, text, bottom, gap)
		}
	}
	jobs = nil
	click(t, tt, v.tr(keyReleaseAssets)())
	tt.Frame()
	if tt.HasExactText(introSampleEnglish) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyAppDetails)())
	for _, job := range jobs {
		job()
	}
	tt.Frame()
	if requests != singleItem || !tt.HasExactText(introSampleEnglish) {
		t.Fatal(requests, tt.Texts())
	}
}

func TestSharedDetailResponsive(t *testing.T) {
	tt, v := introBeforeOpen(t, introSampleGuide+introParagraph+strings.Repeat(introSampleEnglish+introParagraph, sampleCount20), &introMock{})
	cards := sampleCards(singleItem)
	c := &cards[firstIndex]
	c.RepositoryID = sampleID42
	c.Checked = c.Latest.PublishedAt
	c.Latest.Cached = true
	c.Latest.Provider = sourceOfficialAPI
	c.Latest.FetchedAt = c.Checked
	c.Latest.Owner, c.Latest.Repo, _ = strings.Cut(c.Repo, pathSlash)
	c.Latest.Assets = []github.Asset{{ID: sampleID1, Name: testWinX64Zip, Size: sampleBytes1234}}
	v.cards.Set(cards)
	tt.Frame()
	click(t, tt, v.tr(keyDetailRead)())
	tt.Frame()
	menuPreview(t, tt, keyDetailRead)
	for _, w := range []float32{testDIP1440, testDIP820, testDIP1440} {
		tt.Resize(w, testDIP900)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		menuPreview(t, tt, fmt.Sprintf(detailShot, w))
		about, ok := tt.Find(v.tr(keyIntro)())
		version, found := tt.Find(v.tr(keyDetailVersion)())
		if !ok || !found || !tt.HasExactText(v.tr(subTab)()) || !tt.HasExactText(introSampleEnglish) {
			t.Fatal(tt.Texts())
		}
		if w == testDIP1440 {
			status, shown := tt.Find(v.releaseSource(c.Latest))
			tabs, visible := tt.Find(v.tr(subTab)())
			if !shown || !visible || status.X < tabs.X+tabs.W || status.Center().Y < tabs.Y || status.Center().Y > tabs.Y+tabs.H {
				t.Error(status, tabs)
			}
		}
		if w == testDIP1440 && about.X >= version.X || w == testDIP820 && about.Y <= version.Y {
			t.Error(w, about, version)
		}
	}
	v.window.SetTheme(v.dark)
	tt.Frame()
	tt.Advance(time.Second)
	menuPreview(t, tt, keyDetailVersion)
	click(t, tt, fmt.Sprintf(v.tr(keyDetailFiles)(), singleItem))
	if !tt.Checked(v.tr(keyReleaseAssets)()) || !tt.HasExactText(testWinX64Zip) {
		t.Fatal(tt.Texts())
	}
}

const detailShot = "detail-%.0f"

// Reopening an inspector must not revalidate the repository or request missing images.
func TestDetailOfflineIntroduction(t *testing.T) {
	tt, v := introFixture(t, introScrollPictures+introSampleEnglish, &introMock{})
	v.inspecting.Set(appInspection{})
	tt.Frame()
	requests := emptyCount
	v.app.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) {
		requests++
		return nil, network.ErrBudget
	})
	v.inspecting.Set(appInspection{id: v.cards.Peek()[firstIndex].ID})
	tt.Frame()
	tt.Advance(time.Second)
	if requests != emptyCount || !tt.HasExactText(introSampleEnglish) || tt.HasExactText(v.tr(keyDetailRead)()) {
		t.Fatal(requests, tt.Texts())
	}
}
