package ui

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

func TestAccountAndStarScreens(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		theme := "light"
		if dark {
			theme = "dark"
			tt.Resize(820, 600)
			v.language.Set(languageEnglish)
		}
		v.openSettings(accountTab)
		capture := func(name string) {
			tt.Frame()
			tt.Frame()
			if dir := os.Getenv(testStitchPreview); dir != "" {
				savePreview(t, filepath.Join(dir, name+"-"+theme+".png"), tt.Image())
			}
		}
		v.account.state.Set(auth.Snapshot{Status: auth.Connected, ID: 1, Login: "octocat", Active: true, Persistent: true})
		v.account.quota.Set(network.Quota{Limit: 5000, Remaining: 4628, Reset: time.Date(2026, 12, 15, 17, 30, 0, 0, time.Local)})
		tt.Frame()
		if !tt.HasExactText("O") {
			t.Fatal("missing avatar fallback")
		}
		data, err := os.ReadFile(filepath.Join("..", "..", "resources", "icon.png"))
		if err != nil {
			t.Fatal(err)
		}
		pic, err := ui.DecodeBitmapScaled(data, 96)
		if err != nil {
			t.Fatal(err)
		}
		v.account.avatar.Set(pic)
		capture("account")
		if tt.HasExactText("O") {
			t.Fatal("avatar did not replace initials")
		}
		click(t, tt, v.tr("stars_import")())
		d := v.account.source.Peek()
		if d == nil || !d.mine.Peek() || v.account.dialog.Peek() != nil || !tt.HasText(v.tr("stars_preview")()) {
			t.Fatal("connected import did not default to self")
		}
		capture("account-source")
		click(t, tt, v.tr("stars_preview")())
		if v.account.dialog.Peek() != d || !d.personal || d.source != "octocat" {
			t.Fatal("account settings did not open the personal preview")
		}
		d.page.Set(100)
		rows := make([]library.StarRow, 10000)
		langs := []string{"Go", "TypeScript", "", "Rust", "Python", "C++", "Java", "JavaScript", "Python", "Ruby", "Go", "Swift"}
		for i := range rows {
			rows[i] = library.StarRow{ID: int64(i + 1), Name: fmt.Sprintf("example/project-%05d", i+1), Description: "A sample public repository", Language: langs[i%len(langs)]}
		}
		rows[0].Name, rows[0].Description = "example/atlas", "Offline maps and route planning"
		rows[1].Name, rows[1].Existing = "example/studio", true
		rows[2].Name, rows[2].Archived = "example/archive", true
		rows[3].Name, rows[3].Fork = "example/reader", true
		rows[4].Name, rows[4].Conflict = "example/notes", true
		for i, n := range []int64{12840, 953, 0, 124890, 7240, 85, 721, 4200, 17, 602} {
			rows[i].Stars = &n
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		d.appendRows(rows)
		tt.Frame()
		tt.Frame()
		runtime.ReadMemStats(&after)
		t.Logf("10000 rows first layout %v, allocated %d KiB", time.Since(start), (after.TotalAlloc-before.TotalAlloc)/1024)
		if d.selected.PeekLen() != 9997 || !tt.HasText(rows[0].Name) {
			t.Fatal("bad default selection or virtual list")
		}
		capture("import")
		for _, busy := range []*ui.Signal[bool]{d.loading, d.saving} {
			stopped := false
			d.cancel = func() { stopped = true }
			busy.Set(true)
			tt.Frame()
			if tt.HasText(v.tr("stars_back")()) {
				t.Fatal("back is unavailable during import and should be hidden")
			}
			if busy == d.loading {
				capture("loading")
			}
			click(t, tt, v.tr("stars_stop")())
			if !stopped {
				t.Fatal("stop button did not cancel the active task")
			}
			d.cancel = nil
			busy.Set(false)
			tt.Frame()
			if !tt.HasText(v.tr("stars_back")()) || tt.HasText(v.tr("stars_stop")()) {
				t.Fatal("back should replace stop when idle")
			}
		}
		click(t, tt, v.tr(keyAll)())
		capture("filters")
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		click(t, tt, v.tr("stars_languages")())
		click(t, tt, "Go")
		click(t, tt, "Python")
		capture("languages")
		if d.languages.PeekLen() != 2 || d.selected.PeekLen() != 9997 {
			t.Fatal("filter should combine languages without replacing selection")
		}
		click(t, tt, v.tr("stars_languages_reset")())
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		click(t, tt, v.tr(keySortOrder)())
		click(t, tt, v.tr(starsDescending)())
		tt.Frame()
		first, firstOK := tt.Find(rows[3].Name)
		second, secondOK := tt.Find(rows[0].Name)
		if !firstOK || !secondOK || first.Y >= second.Y || !tt.HasText(starCount(rows[3].Stars)) {
			t.Fatal("expected highest Star count at top of preview", first, second)
		}
		for _, scale := range []float32{1, 1.25, 1.5, 2} {
			tt.SetScale(scale)
			for _, size := range windowSizes {
				w, h := float32(size[0]), float32(size[1])
				tt.Resize(w, h)
				tt.Frame()
				tt.Frame()
				for _, label := range []string{v.tr("stars_search")(), v.tr("stars_back")(), fmt.Sprintf(v.tr("stars_submit")(), 9997)} {
					rect, ok := tt.Find(label)
					if !ok || rect.X < 0 || rect.Y < 0 || rect.X+rect.W > w || rect.Y+rect.H > h {
						t.Fatalf("%s %v at %v, control %q outside viewport %v", theme, size, scale, label, rect)
					}
				}
			}
		}
		tt.Resize(820, 600)
		tt.SetScale(1.5)
		tt.Frame()
		click(t, tt, v.tr("stars_clear")())
		d.query.Set("atlas")
		tt.Frame()
		click(t, tt, v.tr("stars_pick_matches")())
		if d.selected.PeekLen() != 1 || !d.selected.PeekHas(1) {
			t.Fatal("selection includes unfiltered rows")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if v.account.dialog.Peek() != nil || !tt.Focused(v.tr("stars_import")()) {
			t.Fatal("lost focus after Escape")
		}
		v.starImportToast(store.ImportResult{Added: 5, Skipped: 2, Conflicts: 1}, 0)
		tt.Frame()
		tt.Advance(250 * time.Millisecond)
		capture("result")
		title := fmt.Sprintf(v.tr("stars_result")(), 5) + fmt.Sprintf(v.tr("stars_skipped")(), 2) + fmt.Sprintf(v.tr("stars_conflicts")(), 1)
		if !tt.HasText(title) || !tt.HasText(v.tr("stars_view")()) {
			t.Fatal("missing import summary or category action")
		}
		v.account.state.Set(auth.Snapshot{Status: auth.Authorizing, CanReopen: true})
		tt.Frame()
		if !tt.HasText(v.tr("account_reopen")()) || !tt.HasText(v.tr(keyCancel)()) {
			t.Fatal("no recovery during authorization")
		}
		v.account.state.Set(auth.Snapshot{Status: auth.StorageError, PendingLogin: "octocat"})
		tt.Frame()
		if !tt.HasText(v.tr("account_once")()) {
			t.Fatal("no explicit session choice")
		}
		v.account.state.Set(auth.Snapshot{Status: auth.Disconnected})
		tt.Frame()
		if !tt.HasText(v.tr("account_connect")()) || tt.HasText(v.tr("account_disconnect")()) {
			t.Fatal("disconnected account controls")
		}
	}
}

func TestStarRowAndLanguageSelection(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	tt.Resize(820, 600)
	v.openStars(ui.Element{})
	d := v.account.source.Peek()
	d.appendRows([]library.StarRow{
		{ID: 1, Name: "sample/go", Description: "Go library", Language: "Go", Stars: new(int64(123))},
		{ID: 2, Name: "sample/java", Language: "Java", Existing: true},
		{ID: 3, Name: "sample/conflict", Language: "Go", Conflict: true},
		{ID: 4, Name: "sample/docs"},
		{ID: 5, Name: "sample/js", Description: "Java", Language: "JavaScript"},
	})
	d.showPreview()
	d.selectRows(nil)
	tt.Frame()
	tt.Frame()
	row, ok := tt.Find("sample/go")
	if !ok || row.W < 500 {
		t.Fatal("checkbox does not span the row", row)
	}
	for i, x := range []float32{row.X + 60, row.X + 16, row.Center().X, row.X + row.W - 40} {
		tt.ClickAt(ui.Point{X: x, Y: row.Center().Y})
		tt.Frame()
		if d.selected.PeekHas(1) != (i%2 == 0) {
			t.Fatal("row did not toggle exactly once", i)
		}
	}
	for _, label := range []string{"sample/java", "sample/conflict"} {
		box, ok := tt.Find(label)
		if !ok {
			t.Fatal("missing disabled row")
		}
		tt.ClickAt(box.Center())
		tt.Frame()
	}
	if d.selected.PeekLen() != 0 {
		t.Fatal("disabled rows toggled")
	}
	if err := tt.Focus("sample/go"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !d.selected.PeekHas(1) {
		t.Fatal("keyboard selection failed")
	}
	click(t, tt, v.tr("stars_languages")())
	click(t, tt, "Java")
	click(t, tt, "Go")
	d.appendRows([]library.StarRow{{ID: 6, Name: "sample/new", Language: "Java"}})
	tt.Frame()
	if len(d.filtered()) != 4 || d.selected.PeekLen() != 1 {
		t.Fatal("language filter must use exact primary languages across pages")
	}
	click(t, tt, v.tr("stars_pick_matches")())
	if d.selected.PeekLen() != 2 || !d.selected.PeekHas(1) || !d.selected.PeekHas(6) {
		t.Fatal("wrong language selection", d.selected.PeekKeys())
	}
	click(t, tt, v.tr("stars_languages")())
	click(t, tt, v.tr("stars_languages_reset")())
	click(t, tt, v.tr("stars_no_language")())
	click(t, tt, v.tr("stars_pick_matches")())
	if d.selected.PeekLen() != 1 || !d.selected.PeekHas(4) {
		t.Fatal("unknown language selection")
	}
}

func TestStarSortAcrossPages(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	v.openStars(ui.Element{})
	d := v.account.source.Peek()
	d.appendRows([]library.StarRow{
		{ID: 1, Name: "example/unknown"},
		{ID: 2, Name: "example/zero", Stars: new(int64(0))},
		{ID: 3, Name: "example/first", Stars: new(int64(80)), Fork: true},
	})
	d.showPreview()
	d.selectRows(d.rows.Peek()[1:2])
	d.order.Set(starsDescending)
	tt.Frame()
	d.appendRows([]library.StarRow{
		{ID: 4, Name: "example/tied", Stars: new(int64(80)), Fork: true},
		{ID: 5, Name: "example/popular", Stars: new(int64(200)), Fork: true},
	})
	check := func(want ...int64) {
		t.Helper()
		tt.Frame()
		got := d.filtered()
		if len(got) != len(want) {
			t.Fatal("unexpected result length", len(got))
		}
		for i, id := range want {
			if got[i].ID != id {
				t.Fatalf("row %d got %d, want %d", i, got[i].ID, id)
			}
		}
		if d.selected.PeekLen() != 1 || !d.selected.PeekHas(2) {
			t.Fatal("sort changed selection")
		}
	}
	check(5, 3, 4, 2, 1)
	d.order.Set(starsAscending)
	check(2, 3, 4, 5, 1)
	d.filter.Set("stars_fork")
	check(3, 4, 5)
	d.query.Set("popular")
	check(5)
	d.filter.Set(keyAll)
	d.query.Set("")
	d.order.Set(starsRecent)
	check(1, 2, 3, 4, 5)
}

type starFixture struct{ calls int }

func (f *starFixture) Do(r *http.Request) (*http.Response, error) {
	f.calls++
	if r.URL.Path != "/users/sample/starred" || r.Header.Get("Authorization") != "" {
		return nil, fmt.Errorf("unexpected request")
	}
	h := http.Header{}
	if f.calls == 1 {
		h.Set("Link", `<https://api.github.com/users/sample/starred?per_page=100&page=2&sort=created&direction=desc>; rel="next"`)
	}
	if f.calls == 2 {
		return nil, io.ErrUnexpectedEOF
	}
	data := fmt.Sprintf(`[{"starred_at":"2026-12-10T00:00:00Z","repo":{"private":false,"id":%d,"full_name":"sample/tool%d","description":"中文"}}]`, f.calls, f.calls)
	return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader(data))}, nil
}

func TestStarInlineSource(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := categoryFixture(t, dark)
		tt.SetReduceMotion(dark)
		theme := "light"
		tt.Resize(1200, 800)
		if dark {
			theme = "dark"
			v.language.Set(languageEnglish)
			tt.Resize(820, 600)
		}
		capture := func(name string) {
			tt.Frame()
			tt.Advance(300 * time.Millisecond)
			if dir := os.Getenv(testStitchPreview); dir != "" {
				savePreview(t, filepath.Join(dir, name+"-"+theme+".png"), tt.Image())
			}
		}
		v.account.state.Set(auth.Snapshot{Status: auth.Disconnected})
		tt.Frame()
		tt.Advance(time.Second)
		card, _ := tt.Find(testMotrix)
		label := v.tr("stars_import")()
		field := v.tr("stars_username")()
		click(t, tt, label)
		capture("source")
		if v.account.dialog.Peek() != nil || !tt.Focused(field) || tt.HasText(v.tr(keyAddApp)()) || !tt.HasText(v.tr("account_connect")()) {
			t.Fatal("expected inline username and connect action", theme)
		}
		if grid, ok := tt.Find(testMotrix); !ok || grid != card {
			t.Fatal("inline source moved the grid", card, grid)
		}
		tt.Type("bad/name")
		tt.Key(0, ui.KeyEnter)
		capture("invalid")
		if !tt.HasText(v.tr("stars_invalid")()) || v.account.dialog.Peek() != nil {
			t.Fatal("invalid input should stay in the header")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		if v.account.source.Peek() != nil || !tt.Focused(label) {
			t.Fatal("escape did not restore focus", theme, v.account.source.Peek() != nil, tt.Focused(label))
		}
		click(t, tt, label)
		if v.account.source.Peek().user.Peek() != "bad/name" {
			t.Fatal("lost draft after Escape")
		}
		click(t, tt, v.tr(keyCancel)())
		tt.Advance(300 * time.Millisecond)
		v.account.state.Set(auth.Snapshot{Active: true, Status: auth.Connected, Login: "octocat"})
		click(t, tt, label)
		capture("mine")
		d := v.account.source.Peek()
		if d == nil || !d.mine.Peek() || d.user.Peek() != "" || !tt.HasText(v.tr("stars_mine")()) {
			t.Fatal("signed-in source or cancellation did not reset")
		}
		click(t, tt, v.tr("stars_mine")())
		tt.Frame()
		if !tt.Focused(field) || d.mine.Peek() {
			t.Fatal("expected public username after clearing my stars")
		}
		tt.Type("sample")
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		if v.account.dialog.Peek() != d || v.account.source.Peek() != nil || d.source != "sample" || d.personal {
			t.Fatal("Enter should open a public preview")
		}
		click(t, tt, v.tr("stars_back")())
		tt.Advance(300 * time.Millisecond)
		if v.account.source.Peek() != d || v.account.dialog.Peek() != nil || !tt.Focused(field) {
			t.Fatal("back should restore the inline field and focus")
		}
		tt.ClickAt(ui.Point{X: 20, Y: 145})
		tt.Frame()
		if v.account.source.Peek() != nil {
			t.Fatal("outside click should collapse the source")
		}
	}
}

func TestStarDialogImport(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	tt.Resize(820, 600)
	v.page.Set(pageLibrary)
	tt.Frame()
	click(t, tt, v.tr("stars_import")())
	d := v.account.source.Peek()
	if d == nil || d.mine.Peek() {
		t.Fatal("expected anonymous source")
	}
	db, err := store.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	f := &starFixture{}
	c := &github.Client{HTTP: f}
	v.app = &app.App{GitHub: c, Library: library.New(db, c, nil)}
	v.ctx = t.Context()
	v.background = func(fn func()) { fn() }
	v.post = func(fn func()) { fn() }
	if err := tt.Focus(v.tr("stars_username")()); err != nil {
		t.Fatal(err)
	}
	tt.Compose("zhong", 5)
	tt.KeyPress(0, ui.KeyEnter)
	tt.KeyRelease(0, ui.KeyEnter)
	tt.Frame()
	if v.account.source.Peek() != d || v.account.dialog.Peek() != nil || f.calls != 0 || d.message.Peek() != "" {
		t.Fatal("IME submitted the form")
	}
	tt.Type("中")
	d.user.Set("sample")
	tt.Frame()
	click(t, tt, v.tr("stars_preview")())
	if !d.more.Peek() || d.selected.PeekLen() != 1 || d.message.Peek() != "stars_failed" {
		t.Fatal("lost partial page", f.calls, d.message.Peek())
	}
	click(t, tt, v.tr("stars_resume")())
	if d.more.Peek() || d.selected.PeekLen() != 2 {
		t.Fatal("resume failed")
	}
	click(t, tt, "sample/tool1")
	d.query.Set("中文")
	click(t, tt, v.tr("stars_back")())
	click(t, tt, v.tr("stars_preview")())
	if f.calls != 3 || d.selected.PeekLen() != 1 || d.query.Peek() != "中文" {
		t.Fatal("lost filter or selection", f.calls, d.selected.PeekLen())
	}
	submit := fmt.Sprintf(v.tr("stars_submit")(), 1)
	d.category.Set(999)
	click(t, tt, submit)
	if v.account.dialog.Peek() != d || d.category.Peek() != 0 || d.selected.PeekLen() != 1 || !tt.HasText(v.tr("stars_category_lost")()) {
		t.Fatal("failed import should keep the preview and selection for retry")
	}
	before := v.categories.active.Peek()
	click(t, tt, submit)
	tt.Frame()
	if v.account.dialog.Peek() != nil || !tt.HasText(fmt.Sprintf(v.tr("stars_result")(), 1)) || v.categories.active.Peek() != before {
		t.Fatal("expected an import toast without changing the current category")
	}
	entries, err := db.Library(t.Context())
	if err != nil || len(entries) != 1 || entries[0].RepositoryID != 3 {
		t.Fatal("incorrect import", err)
	}
	if !tt.Focused(v.tr("stars_import")()) {
		t.Fatal("import button focus not restored")
	}
	click(t, tt, v.tr("stars_view")())
	if v.categories.active.Peek() != 0 {
		t.Fatal("toast action did not open the import category")
	}
}
