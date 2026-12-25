package ui

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	classCount          = 19
	classDictionaryFile = "../app/market_dictionary.json"
	classOfficialID     = "96893f84-8b64-4537-aec9-70cef06f4ec2"
	classOfficialRepo   = 1500376503
	classOfficialOwner  = 3665700
	classUnknown        = "../../foo"
)

func classFixture() *app.CatalogView {
	return &app.CatalogView{Source: catalog.Source{ID: classOfficialID}, Binding: store.CatalogSource{UUID: classOfficialID, RepoID: classOfficialRepo, OwnerID: classOfficialOwner}}
}

func TestMarketSymbols(t *testing.T) {
	b, e := os.ReadFile(classDictionaryFile)
	if e != nil {
		t.Fatal(e)
	}
	var fixture struct{ Categories map[string]app.MarketClass }
	if err := json.Unmarshal(b, &fixture); err != nil {
		t.Fatal(err)
	}
	v := &desktopShell{language: ui.NewSignal(languageEnglish)}
	view := classFixture()
	seen := map[string]bool{}
	for id, x := range fixture.Categories {
		c := catalog.Category{ID: id, Name: x.Zh}
		mark := v.marketSymbol(view, c)
		_, found := marketInks[marketHue(x.Color)]
		if !found || mark.icon != x.Icon || seen[mark.icon] || mark.name() != x.En || icons.Must(mark.icon) == nil {
			t.Fatal(id, mark.name())
		}
		seen[mark.icon] = true
		v.language.Set(languageChinese)
		if mark.name() != x.Zh {
			t.Fatal(id)
		}
		v.language.Set(languageEnglish)
		if v.marketSymbol(nil, c).icon != iconBox3 {
			t.Fatal(c)
		}
	}
	if len(seen) != classCount {
		t.Fatal(seen)
	}
	for _, lang := range []string{languageChinese, languageEnglish} {
		list := app.DefaultCategories(lang)
		if len(list) != classCount {
			t.Fatal(list)
		}
		v.language.Set(lang)
		symbols := make(map[string]marketSymbol, classCount)
		for id, x := range fixture.Categories {
			mark := v.marketSymbol(view, catalog.Category{ID: id, Name: x.Zh})
			symbols[mark.name()] = mark
		}
		previous := -singleItem
		for _, c := range list {
			mark, found := symbols[c.Name]
			pos := bytes.Index(b, []byte(c.Name))
			if pos <= previous || !found || categorySymbol(c.Icon) != mark.icon || categoryInk(c.Color) != mark.ink {
				t.Fatal(c, previous, pos)
			}
			previous = pos
		}
	}
	for id, icon := range map[string]string{legacyMedia: iconPlay, legacyMobile: iconAndroid, classUnknown: iconBox3, emptyString: iconBox3} {
		mark := v.marketSymbol(view, catalog.Category{ID: id, Name: id})
		if mark.icon != icon || mark.name() == emptyString || icons.Must(mark.icon) == nil {
			t.Fatal(id)
		}
	}
}

const (
	classCatalogFile   = "../../docs/d6/catalog-v9.json"
	classMigrationFile = "../../docs/d6/migration.json"
	classUsed          = 15
	classApps          = 34
	classCapture       = "market-preview"
	classFull          = "market-all"
	classMenu          = "market-menu"
)

func classPreview(t *testing.T, all bool) *app.CatalogView {
	t.Helper()
	raw, err := os.ReadFile(classCatalogFile)
	if err != nil {
		t.Fatal(err)
	}
	c, err := catalog.Read(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	var changes map[string]catalog.Package
	b, err := os.ReadFile(classMigrationFile)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(b, &changes); err != nil {
		t.Fatal(err)
	}
	b, err = os.ReadFile(classDictionaryFile)
	if err != nil {
		t.Fatal(err)
	}
	var dict struct{ Categories map[string]app.MarketClass }
	if err = json.Unmarshal(b, &dict); err != nil {
		t.Fatal(err)
	}
	c.Categories = nil
	for id, x := range dict.Categories {
		c.Categories = append(c.Categories, catalog.Category{ID: id, Name: x.Zh})
	}
	order := string(b)
	slices.SortFunc(c.Categories, func(x, y catalog.Category) int { return strings.Index(order, x.Name) - strings.Index(order, y.Name) })
	display := map[string]catalog.Display{}
	for _, x := range c.Display {
		display[x.ID] = x
	}
	for n, p := range c.Packages {
		x := changes[p.Repository.ID]
		c.Packages[n].Category, c.Packages[n].Tags = x.Category, x.Tags
	}
	b, err = json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = catalog.Read(bytes.NewReader(b)); err != nil {
		t.Fatal(err)
	}
	view := classFixture()
	view.Source = c.Source
	for n, p := range c.Packages {
		if all && n < len(c.Categories) {
			p.Category = c.Categories[n].ID
		}
		view.Items = append(view.Items, app.CatalogItem{Package: p, Display: display[p.ID]})
	}
	return view
}

func TestMarketCategoryCounts(t *testing.T) {
	for _, all := range []bool{false, true} {
		view := classPreview(t, all)
		want := classUsed
		if all {
			want = classCount
		}
		classes := marketClasses(view)
		if len(classes) != want {
			t.Fatal(classes)
		}
		var items []*app.CatalogItem
		for n := range view.Items {
			items = append(items, &view.Items[n])
		}
		counts := marketCounts(items)
		sum := emptyCount
		for _, c := range classes {
			sum += counts[c.ID]
		}
		if sum != classApps || sum != counts[emptyString] {
			t.Fatal(counts)
		}
		view.Items[firstIndex].Package.Category = emptyString
		counts = marketCounts(items[:singleItem])
		if counts[uncategorizedFilter] != singleItem || counts[emptyString] != singleItem {
			t.Fatal(counts)
		}
	}
}

func TestMarketClassLayout(t *testing.T) {
	for _, all := range []bool{false, true} {
		tt, v := shellWithTheme(t, all)
		tt.SetReduceMotion(true)
		scale := float32(testRatio1p25)
		name := classCapture
		if all {
			v.language.Set(languageEnglish)
			scale = testRatio1p5
			name = classFull
		}
		tt.SetScale(scale)
		tt.Resize(testDIP1000+dip32, testDIP720)
		d := v.market
		view := classPreview(t, all)
		d.update(view)
		v.page.Set(pageMarket)
		capture := func(key string) {
			tt.Frame()
			tt.Frame()
			if root := os.Getenv(testStitchPreview); root != emptyString {
				savePreview(t, filepath.Join(root, key+hyphen+v.language.Peek()+extPng), tt.Image())
			}
		}
		capture(name)
		if v.categories.narrow() {
			t.Fatal(tt.Texts())
		}
		first := view.Source.Categories[firstIndex]
		label := v.marketSymbol(view, first).name()
		if !tt.HasExactText(label) {
			t.Fatal(tt.Texts())
		}
		if err := tt.Focus(label); err != nil {
			t.Fatal(err)
		}
		tt.Key(noModifiers, ui.KeyEnter)
		tt.Frame()
		if d.category.Peek() != first.ID {
			t.Fatal(d.category.Peek())
		}
		d.query.Set(classUnknown)
		tt.Frame()
		if !tt.HasExactText(label) || !tt.HasExactText(v.tr(catNone)()) {
			t.Fatal(tt.Texts())
		}
		tt.Resize(testDIP999+dip32, testDIP720)
		tt.Frame()
		tt.Frame()
		if !v.categories.narrow() || d.category.Peek() != first.ID || d.query.Peek() != classUnknown {
			t.Fatal(tt.Texts())
		}
		d.query.Set(emptyString)
		tt.Frame()
		click(t, tt, label)
		capture(classMenu)
		if !tt.HasExactText(v.tr(keyAll)()) {
			t.Fatal(tt.Texts())
		}
		tt.Key(noModifiers, ui.KeyDown)
		tt.Key(noModifiers, ui.KeyEscape)
		tt.Frame()
		if d.category.Peek() != first.ID {
			t.Fatal(d.category.Peek())
		}
	}
}

const (
	querySync      = "文件同步"
	queryPodcast   = "播客"
	queryCLI       = "CLI"
	queryCapture   = "Screen Capture"
	syncName       = "Syncthing"
	syncAlt        = "rclone"
	podcastName    = "AntennaPod"
	downloaderName = "yt-dlp"
	captureName    = "ShareX"
)

func TestMarketOfflineAliases(t *testing.T) {
	view := classPreview(t, false)
	for i := range view.Items {
		view.Items[i].Package.Description = emptyString
	}
	index := view.MarketSearch()
	for q, want := range map[string][]string{querySync: {syncName, syncAlt}, queryPodcast: {podcastName}, queryCLI: {downloaderName}, queryCapture: {captureName}} {
		var hits []string
		for _, i := range view.Items {
			if i.MatchesMarket(q, index) {
				hits = append(hits, i.Package.Name)
			}
		}
		for _, name := range want {
			if !slices.Contains(hits, name) {
				t.Fatal(q, hits)
			}
		}
	}
	view.Binding.Local = true
	if view.MarketSearch() != nil {
		t.Fatal(view.Binding)
	}
}

func TestMarketSnapshotSwitch(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	d := v.market
	view := classPreview(t, false)
	d.update(view)
	v.page.Set(pageMarket)
	tt.Frame()
	id := view.Items[firstIndex].Package.Category
	d.query.Set(queryCLI)
	d.category.Set(id)
	d.item.Set(&view.Items[firstIndex])
	d.startQuick(&view.Items[firstIndex], nil, nil)
	if d.quick.Peek() == nil {
		t.Fatal(catStale)
	}
	next := *view
	next.Binding.Commit = classUnknown
	d.update(&next)
	if d.item.Peek() != nil || d.quick.Peek() != nil || d.category.Peek() != id || d.query.Peek() != queryCLI {
		t.Fatal(id)
	}
	empty := next
	empty.Items = nil
	d.update(&empty)
	if d.category.Peek() != emptyString {
		t.Fatal(d.category.Peek())
	}
}
