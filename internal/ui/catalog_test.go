package ui

import (
	"encoding/json"
	"fmt"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
	"os"
	"path/filepath"
	"testing"
)

const (
	catalogSample   = "../catalog/testdata/catalog.json"
	catalogCopies   = 300
	catalogRow      = "%s-%d"
	catalogRevision = 1
	catalogSmall    = "catalog-small"
	catalogFull     = "catalog-full"
	catalogDetail   = "catalog-detail"
	catalogChoice   = "catalog-choice"
	catalogFileName = "example.zip"
)

func TestCatalogViews(t *testing.T) {
	raw, e := os.ReadFile(catalogSample)
	if e != nil {
		t.Fatal(e)
	}
	var c catalog.Catalog
	if e = json.Unmarshal(raw, &c); e != nil {
		t.Fatal(e)
	}
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		if dark {
			v.language.Set(languageEnglish)
			tt.Resize(testDIP820, testDIP600)
			tt.SetScale(testRatio1p5)
		}
		v.page.Set(pageLibrary)
		d := v.catalog
		capture := func(name string) {
			tt.Frame()
			tt.Frame()
			if root := os.Getenv(testStitchPreview); root != emptyString {
				savePreview(t, filepath.Join(root, name+hyphen+v.language.Peek()+extPng), tt.Image())
			}
		}
		capture(catalogSmall)
		click(t, tt, v.tr(catTitle)())
		if !tt.HasText(v.tr(catProject)()) {
			t.Fatal(catProject)
		}
		view := &app.CatalogView{Source: c.Source, Binding: store.CatalogSource{ID: singleItem, Enabled: true, Revision: catalogRevision, Name: github.ProjectCatalog}}
		d.view.Set(view)
		tt.Frame()
		if !tt.HasText(v.tr(catEmpty)()) {
			t.Fatal(catEmpty)
		}
		next := *view
		for n := range catalogCopies {
			p := c.Packages[firstIndex]
			p.ID = fmt.Sprintf(catalogRow, p.ID, n)
			p.Name = fmt.Sprintf(catalogRow, p.Name, n)
			next.Items = append(next.Items, app.CatalogItem{Package: p, Display: c.Display[firstIndex]})
		}
		d.view.Set(&next)
		capture(catalogFull)
		first := next.Items[firstIndex]
		d.query.Set(first.Package.Name)
		tt.Frame()
		click(t, tt, first.Package.Name)
		capture(catalogDetail)
		if !tt.HasText(v.tr(catLive)()) {
			t.Fatal(catLive)
		}
		click(t, tt, v.tr(catBack)())
		if d.query.Peek() != first.Package.Name || d.item.Peek() != nil {
			t.Fatal(catSearch)
		}
		d.item.Set(&first)
		d.update(&next)
		if d.item.Peek() != &first {
			t.Fatal(catStale)
		}
		modified := first
		modified.Package.Name = catalogChoice
		fresh := *view
		fresh.Items = []app.CatalogItem{modified}
		d.update(&fresh)
		tt.Frame()
		if d.item.Peek().Package.Name != catalogChoice {
			t.Fatal(catalogChoice)
		}
		d.category.Set(catalogSmall)
		d.update(view)
		tt.Frame()
		if d.item.Peek() != nil || d.category.Peek() != emptyString || d.problem.Peek() != catStale {
			t.Fatal(catStale)
		}
		d.update(&next)
		d.query.Set(catalogSmall)
		tt.Frame()
		if !tt.HasText(v.tr(catNone)()) {
			t.Fatal(catNone)
		}
		d.view.Set(nil)
		tt.Frame()
		if !tt.HasText(v.tr(catProject)()) {
			t.Fatal(catProject)
		}
	}
}
