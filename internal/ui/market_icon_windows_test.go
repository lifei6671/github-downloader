package ui

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	marketWindowsRoot  = "SystemRoot"
	marketWindowsShell = "explorer.exe"
	marketIconBranch   = "main"
	marketSVGFixture   = `<svg width="32" height="32" viewBox="0 0 32 32"><rect width="32" height="32"/></svg>`
)

func TestMarketArtAllowsDownloadedIcon(t *testing.T) {
	file := filepath.Join(os.Getenv(marketWindowsRoot), marketWindowsShell)
	thumb, err := library.Thumbnail(brandPNG)
	if err != nil {
		t.Fatal(err)
	}
	for _, icon := range []catalog.ProjectIcon{
		{Data: base64.StdEncoding.EncodeToString(thumb)},
		{Data: base64.StdEncoding.EncodeToString([]byte(marketSVGFixture)), SVG: true},
	} {
		tt, v, db, run := categoryDBFixture(t)
		transport := &marketIconFixture{}
		icons := library.NewIcons(db, transport, t.TempDir())
		v.app.Library.Icons = icons
		cards := sampleCards(singleItem)
		card := &cards[firstIndex]
		card.RepositoryID = sampleID123
		card.Metadata.DefaultBranch = marketIconBranch
		card.History = []store.History{{Path: file, TaskID: oneText}}
		v.market.view.Set(&app.CatalogView{Icons: map[int64]catalog.ProjectIcon{card.RepositoryID: icon}})
		v.cards.Set(cards)
		tt.Frame()
		run()
		data, err := icons.Load(t.Context(), card.ID, card.Repo)
		if err != nil || len(data) == emptyCount || len(transport.paths) != emptyCount {
			t.Fatal(icon.SVG, err, len(data), transport.paths)
		}
	}
}
