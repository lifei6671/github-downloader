//go:build catalogwindow

package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	catAmbiguous = "catalog_ambiguous"
	catNoMatch   = "catalog_no_match"
	nativeDelay  = 400 * time.Millisecond
	nativeSystem = "system"
	nativeItem   = "item"
	nativeList   = "list"
	nativeFile   = "catalog-%s-%s-%s.png"
	nativeMode   = 0600
	nativeError  = 1
)

func TestMain(m *testing.M) {
	mygo.App.OnWindowAllClosed(func() {})
	code := nativeError
	mygo.App.WhenReady(func() { go func() { code = m.Run(); mygo.App.Quit() }() })
	if err := mygo.App.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(nativeError)
	}
	os.Exit(code)
}

func TestNativeCatalogWindow(t *testing.T) {
	raw, e := os.ReadFile(catalogSample)
	if e != nil {
		t.Fatal(e)
	}
	var c catalog.Catalog
	if e = json.Unmarshal(raw, &c); e != nil {
		t.Fatal(e)
	}
	for _, lang := range []string{languageChinese, languageEnglish} {
		dark := lang == languageEnglish
		for _, screen := range []string{nativeList, nativeSystem, nativeItem, catEmpty, catLimited, catUpgrade, catIdentity, catRetained, catLoading, catAmbiguous, catNoMatch} {
			opts := mainWindowOptions(lang, false, false)
			opts.StateKey = emptyString
			if dark {
				opts.Width, opts.Height = testDIP820, testDIP600
			}
			opts.Content = ui.View(func() {
				v := renderFixture(dark)
				if screen == nativeSystem {
					mygo.Theme.SetSource(mygo.ThemeSystem)
					ui.Current().SetThemes(v.light, v.dark)
				}
				ui.Current().Post(func() {
					v.language.Set(lang)
					v.page.Set(pageMarket)
					d := v.market
					view := &app.CatalogView{Source: c.Source, Binding: store.CatalogSource{ID: singleItem, Enabled: true, Revision: catalogRevision, Name: github.ProjectCatalog}}
					if screen != catEmpty {
						for n := range catalogCopies {
							p := c.Packages[firstIndex]
							p.ID = fmt.Sprintf(catalogRow, p.ID, n)
							display := c.Display[firstIndex]
							display.Profiles = append([]catalog.Result(nil), display.Profiles...)
							if screen == catAmbiguous {
								display.Profiles[firstIndex].Status = catalog.Ambiguous
							}
							if screen == catNoMatch {
								display.Profiles[firstIndex].Status = catalog.NoMatch
								display.Profiles[firstIndex].Count = emptyCount
								display.Profiles[firstIndex].Assets = nil
							}
							view.Items = append(view.Items, app.CatalogItem{Package: p, Display: display})
						}
					}

					d.view.Set(view)
					switch screen {
					case nativeItem, catAmbiguous, catNoMatch:
						d.item.Set(&view.Items[firstIndex])
					case catLoading:
						d.busy.Set(true)
					case catUpgrade, catIdentity, catRetained, catLimited:
						d.problem.Set(screen)
					}
				})
			})
			w := mygo.NewWindow(opts)
			time.Sleep(nativeDelay)
			data, err := w.CapturePage()
			w.Destroy()
			if err != nil {
				t.Fatal(screen, err)
			}
			im, err := png.Decode(bytes.NewReader(data))
			if err != nil || im.Bounds().Empty() {
				t.Fatal(screen, err)
			}
			name := fmt.Sprintf(nativeFile, runtime.GOOS, lang, screen)
			if root := os.Getenv(testStitchPreview); root != emptyString {
				if err = os.WriteFile(filepath.Join(root, name), data, nativeMode); err != nil {
					t.Fatal(err)
				}
			}
			t.Log(name, im.Bounds())
		}
	}
}

func TestNativeMarketClasses(t *testing.T) {
	for _, all := range []bool{false, true} {
		lang, name := languageChinese, classCapture
		if all {
			lang, name = languageEnglish, classFull
		}
		view := classPreview(t, all)
		opts := mainWindowOptions(lang, false, false)
		opts.StateKey = emptyString
		opts.Content = ui.View(func() {
			v := renderFixture(all)
			ui.Current().Post(func() {
				v.language.Set(lang)
				v.page.Set(pageMarket)
				v.market.update(view)
			})
		})
		w := mygo.NewWindow(opts)
		time.Sleep(nativeDelay)
		data, err := w.CapturePage()
		w.Destroy()
		if err != nil {
			t.Fatal(err)
		}
		im, err := png.Decode(bytes.NewReader(data))
		if err != nil || im.Bounds().Empty() {
			t.Fatal(err)
		}
		if root := os.Getenv(testStitchPreview); root != emptyString {
			path := filepath.Join(root, fmt.Sprintf(nativeFile, runtime.GOOS, lang, name))
			if err = os.WriteFile(path, data, nativeMode); err != nil {
				t.Fatal(err)
			}
		}
	}
}
