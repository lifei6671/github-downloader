//go:build catalogdialog && !catalogwindow

package ui

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	catalogReadOnly    = 0o400
	catalogWritable    = 0o600
	catalogLockedDir   = 0o500
	catalogWritableDir = 0o700
	catalogUnicode     = "清单.json"
	fixtureRepo        = `{"id":123456,"private":false,"full_name":"example-owner/example-app"}`
	fixtureTag         = `{"id":234567,"tag_name":"v1.2.3","published_at":"2026-12-14T10:00:00Z"}`
	fixtureTagName     = "v1.2.3"
	fixtureReleases    = "[" + fixtureTag + "]"
	fixtureBinary      = "windows-x64.zip"
	fixtureFiles       = `[{"id":345678,"name":"windows-x64.zip","size":1,"state":"uploaded","browser_download_url":"https://github.com/example-owner/example-app/releases/download/v1.2.3/windows-x64.zip"}]`
	fixtureBytes       = "x"
	fixtureRoot        = "/repos/example-owner/example-app"
	fixtureHistory     = fixtureRoot + "/releases"
	fixtureLatest      = fixtureHistory + "/latest"
	fixtureSingle      = fixtureHistory + "/234567"
	fixtureAssets      = fixtureSingle + "/assets"
	fixtureSourceID    = 12
	fixtureOwnerID     = 13
)

func TestMain(m *testing.M) { os.Exit(apptest.Run(m)) }
func TestCatalogConfirmDialog(t *testing.T) {
	ctx := t.Context()
	a, err := app.Open(ctx, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var c catalog.Catalog
	if err = json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	p, r := c.Packages[firstIndex], c.Display[firstIndex]
	b := store.CatalogSource{RepoID: fixtureSourceID, OwnerID: fixtureOwnerID, Name: github.ProjectCatalog, UUID: c.ID, Revision: c.Revision, Schema: c.Schema, Match: c.Match, Snapshot: raw, Hash: catalog.Digest(raw)}
	definition, _ := json.Marshal(p)
	display, _ := json.Marshal(r)
	if err = a.Store.ReplaceCatalog(ctx, b, []store.CatalogPackage{{ID: p.ID, Definition: definition, Display: display, Hash: p.Hash(), DisplayHash: r.Hash()}}); err != nil {
		t.Fatal(err)
	}
	transport := releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		body := emptyString
		switch req.URL.Path {
		case fixtureRoot:
			body = fixtureRepo
		case fixtureLatest, fixtureSingle:
			body = fixtureTag
		case fixtureHistory:
			body = fixtureReleases
		case fixtureAssets:
			body = fixtureFiles
		default:
			if !strings.HasSuffix(req.URL.Path, fixtureBinary) {
				return nil, github.ErrSubscriptionPage
			}
			body = fixtureBytes
		}
		return &http.Response{Request: req, Header: make(http.Header), StatusCode: http.StatusOK, ContentLength: int64(len(body)), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	a.GitHub.HTTP = transport
	a.Downloads.Shutdown()
	a.Downloads, err = downloader.New(ctx, a.Store, transport)
	if err != nil {
		t.Fatal(err)
	}
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP1440, testDIP900)
	v.page.Set(pageLibrary)
	tt.Frame()
	v.app = a
	v.ctx = ctx
	v.win = new(*mygo.Window)
	v.background = func(f func()) { f() }
	v.post = v.background
	v.showDownloads = func() {}
	v.resume = func(id string) {
		if e := a.Downloads.RunQueued(ctx, id, nil); e != nil {
			t.Fatal(e)
		}
		if e := a.FinishDownload(ctx, id); e != nil {
			t.Fatal(e)
		}
	}
	hit := func(key string) { click(t, tt, v.tr(key)()); tt.Frame() }
	d := v.catalog
	d.enter()
	tt.Frame()
	firstSource := d.current
	d.query.Set(p.Name)
	tt.Frame()
	d.startAdd(unsetID)
	tt.Frame()
	apptest.AnswerOpen(nil)
	hit(catLocalFile)
	if d.preview.Peek() != nil {
		t.Fatal(catLocalFile)
	}
	apptest.AnswerOpen([]string{catalogSample})
	hit(catLocalFile)
	if d.preview.Peek() == nil {
		t.Fatal(catLocalFile, d.problem.Peek())
	}
	hit(catLocalImport)
	if d.view.Peek() == nil || !d.view.Peek().Binding.Local || d.query.Peek() != emptyString {
		t.Fatal(catLocalCopy, d.problem.Peek())
	}
	d.switchSource(firstSource)
	tt.Frame()
	if d.query.Peek() != p.Name || d.view.Peek().Binding.Local {
		t.Fatal(catSources)
	}
	d.editCatalog(&d.view.Peek().Items[firstIndex])
	tt.Frame()
	hit(catSaveDraft)
	hit(p.Name + tripleSpace + p.Repository.Owner + pathSlash + p.Repository.Name)
	hit(catTestRules)
	if d.author.Peek().samples == nil {
		t.Fatal(catTestRules, d.problem.Peek())
	}
	hit(catBack)
	apptest.AnswerSave(emptyString)
	hit(catExportFull)
	if d.author.Peek().plan != nil {
		t.Fatal(catExportFull)
	}
	// Windows denies replacement of a read-only file. Unix checks the parent directory.
	denied := filepath.Join(t.TempDir(), catalogUnicode)
	if err = os.WriteFile(denied, []byte(fixtureBytes), catalogWritable); err != nil {
		t.Fatal(err)
	}
	locked, mode, restore := filepath.Dir(denied), os.FileMode(catalogLockedDir), os.FileMode(catalogWritableDir)
	if runtime.GOOS == systemWindows {
		locked, mode, restore = denied, catalogReadOnly, catalogWritable
	}
	if err = os.Chmod(locked, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(locked, restore); err != nil {
			t.Error(err)
		}
	})
	apptest.AnswerSave(denied)
	hit(catExportFull)
	prior := d.author.Peek().plan
	if prior == nil || !prior.Overwrite() {
		t.Fatal(catOverwrite, d.problem.Peek())
	}
	hit(catOverwrite)
	original, err := os.ReadFile(denied)
	if err != nil || string(original) != fixtureBytes || d.problem.Peek() != catWriteFailed || string(d.author.Peek().draft.Record.Pending) != prior.Content() {
		t.Fatal(catWriteFailed, err, d.problem.Peek())
	}
	path := filepath.Join(t.TempDir(), catalogUnicode)
	apptest.AnswerSave(path)
	hit(catExportFull)
	if d.author.Peek().plan == nil {
		t.Fatal(catExportFull, d.problem.Peek())
	}
	hit(catConfirmExport)
	if digest, err := catalog.ExistingDigest(path); err != nil || digest != prior.Digest {
		t.Fatal(catRestoreWrite, err)
	}
	if _, err = catalog.InspectFile(path); err != nil {
		t.Fatal(err, d.problem.Peek())
	}
	hit(catBack)
	apptest.AnswerSave(path)
	hit(catExportFull)
	if d.author.Peek().plan == nil || !d.author.Peek().plan.Overwrite() {
		t.Fatal(catOverwrite, d.problem.Peek())
	}
	hit(catBack)
	apptest.AnswerSave(filepath.Dir(path))
	hit(catExportFull)
	if d.author.Peek().plan != nil || d.problem.Peek() == emptyString {
		t.Fatal(catWriteFailed)
	}
	hit(catBack)
	hit(catBack)
	click(t, tt, p.Name)
	hit(catHistory)
	click(t, tt, fixtureTagName)
	tt.Frame()
	click(t, tt, fixtureBinary)
	apptest.AnswerOpen(nil)
	hit(keyDownload)
	if len(a.Downloads.Tasks()) != emptyCount {
		t.Fatal(catHistory)
	}
	hit(keyCancel)
	hit(catLive)
	click(t, tt, fixtureBinary)
	apptest.AnswerOpen([]string{t.TempDir()})
	hit(keyDownload)
	apps, err := a.Store.Library(ctx)
	if err != nil || len(apps) != singleItem || len(apps[firstIndex].History) != singleItem || apps[firstIndex].History[firstIndex].CatalogOrigin == emptyString || apps[firstIndex].Subscribed {
		t.Fatal(err, apps, v.catalog.problem.Peek())
	}
}
