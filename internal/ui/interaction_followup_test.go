package ui

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

func TestKeyboardMoveAndEmpty(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	if err := tt.Focus(v.tr(keyOrganizeApps)()); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Advance(time.Second)
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	run()
	list, err := db.Library(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.CategoryID != 0 {
			t.Fatal("move missing", c.ID, c.CategoryID)
		}
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("No_Matching_App")
	tt.Frame()
	click(t, tt, v.tr(keyResetSearch)())
	tt.Frame()
	if len(v.categories.filtered()) != 6 {
		t.Fatal("reset failed")
	}
	click(t, tt, v.tr(keyAddApp)())
	tt.Type("a👩‍💻")
	tt.Key(0, ui.KeyBackspace)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "a" {
		t.Fatal("incomplete grapheme deletion", tt.Clipboard())
	}
	click(t, tt, v.tr(keyCancel)())
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyAddApp)())
	tt.Type("b")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "b" {
		t.Fatal("stale draft", tt.Clipboard())
	}
}

func TestTaskDetailCopySafeFields(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.page.Set(pageDownloads)
	task := downloader.Task{ID: "a", State: downloader.StateFailed, Path: testDownloadsToolZip, Error: "HTTP 503", Resource: downloader.Resource{Tag: "v1.2.3", Owner: testO, Repo: testR}}
	v.tasks.Set([]downloader.Task{task})
	tt.Frame()
	tt.Frame()
	click(t, tt, v.tr(keyTaskDetails)())
	for key, want := range map[string]string{keyCopyVersion: task.Resource.Tag, keyCopyReason: v.taskError(task.Error), keyTaskCopyPath: task.Path} {
		click(t, tt, v.tr(key)())
		if tt.Clipboard() != want {
			t.Fatal(key, tt.Clipboard())
		}
	}
}

func TestGridDeletionKeyboardTarget(t *testing.T) {
	tt, v := categoryFixture(t, false)
	list := v.categories.filtered()
	v.inspecting.Set(appInspection{id: list[1].ID})
	tt.Advance(time.Second)
	next := list[2].ID
	cards := append([]library.Card(nil), list[:1]...)
	cards = append(cards, list[2:]...)
	v.cards.Set(cards)
	tt.Frame()
	v.inspecting.Set(appInspection{})
	tt.Advance(time.Second)
	if !v.categories.grid.Focused() {
		t.Fatal("no grid focus")
	}
	tt.Key(0, ui.KeyEnter)
	if v.inspecting.Peek().id != next {
		t.Fatal("wrong new target", v.inspecting.Peek().id, next)
	}
}

func TestGridHitAndEscapeDuringDrag(t *testing.T) {
	tt, v := categoryFixture(t, false)
	a := &v.categories
	click(t, tt, v.tr(keyOrganizeApps)())
	label := fmt.Sprintf(v.tr(keySelectApp)(), testMotrix)
	rect, ok := tt.Find(label)
	if !ok {
		t.Fatal(label)
	}
	for _, p := range []ui.Point{{X: rect.X + 4, Y: rect.Center().Y}, rect.Center(), {X: rect.X + rect.W - 4, Y: rect.Center().Y}} {
		was := a.selected.PeekHas(1)
		tt.ClickAt(p)
		tt.Frame()
		if a.selected.PeekHas(1) == was || v.inspecting.Peek().id != 0 {
			t.Fatal("overlap", rect, p)
		}
	}
	list := make([]store.Category, 80)
	for i := range list {
		list[i] = store.Category{ID: int64(i + 1), Name: fmt.Sprintf("Folder%02d", i)}
	}
	a.list.Set(list)
	tt.Frame()
	tt.Frame()
	from := categoryPoint(t, tt, testMotrix)
	// Category names also appear on the cards. Measure the rail itself.
	target := a.categoryAnchors[1].Shown()
	if target.Empty() {
		t.Fatal("first category not visible before drag")
	}
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: target.Center().X, Y: 806})
	for range 45 {
		tt.Advance(16 * time.Millisecond)
	}
	if !a.dragging.Peek() || !a.categoryAnchors[1].Shown().Empty() {
		t.Fatal("edge scroll missing")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	labelAtTop := func() string {
		for _, c := range list {
			if !a.categoryAnchors[c.ID].Shown().Empty() {
				return c.Name
			}
		}
		return ""
	}
	first := labelAtTop()
	tt.Advance(time.Second)
	if a.dragging.Peek() || first == "" || first != labelAtTop() || a.busy.Peek() {
		t.Fatal("drag did not stop", first, labelAtTop())
	}
}

func TestMoveIntoNewCategoryRechecksSelection(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	click(t, tt, v.tr(keyOrganizeApps)())
	pressCard(t, tt, testMotrix)
	pressCard(t, tt, testLocalSend)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyNewCategory)())
	tt.Type("Projects")
	v.categories.search.Set(testMotrix)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	run()
	run()
	entries, err := db.Library(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.ID == 1 && e.CategoryID <= 2 || e.ID == 2 && e.CategoryID != 2 {
			t.Fatalf("unexpected category %d for %d", e.CategoryID, e.ID)
		}
	}
}

func TestNavigationDuringQueue(t *testing.T) {
	tt, v := shellFixture(t)
	origin := v.navigation
	page := v.page.Peek()
	v.page.Set(pageSettings)
	tt.Frame()
	v.page.Set(page)
	tt.Frame()
	if v.navigation == origin {
		t.Fatal("stale navigation")
	}
}

func TestTrayJitterAndResetBounds(t *testing.T) {
	icon := mygo.Rectangle{X: 20, Y: 10, Width: 20, Height: 20}
	p := trayPreview{panel: &mygo.Window{}}
	now := time.Now()
	outside := mygo.Point{}
	inside := mygo.Point{X: 21, Y: 11}
	if !p.previewVisible(now, outside, icon) || !p.previewVisible(now.Add(80*time.Millisecond), inside, icon) || !p.previewVisible(now.Add(time.Second), outside, icon) || p.previewVisible(now.Add(2*time.Second), outside, icon) {
		t.Fatal("preview flickers or sticks")
	}
	area := mygo.Rectangle{X: -1024, Y: 20, Width: 1024, Height: 720}
	opts := mainWindowOptions(languageChinese, false, false)
	if got := resetBounds(area, opts); got != area {
		t.Fatal(got)
	}
	area = mygo.Rectangle{X: 1920, Y: 0, Width: 1920, Height: 1040}
	if got := resetBounds(area, opts); got.X != 2290 || got.Y != 100 || got.Width != 1180 || got.Height != 840 {
		t.Fatal(got)
	}
}

func TestLargeReleaseVirtualSearch(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: 8, Provider: sourceOfficialAPI}
	for i := 1; i <= 1000; i++ {
		name := fmt.Sprintf("sample-%04d-windows-x64.zip", i)
		r.Assets = append(r.Assets, github.Asset{ID: int64(i), Name: name, Size: 20, URL: "https://github.com/o/r/releases/download/v2/" + name})
	}
	var jobs []func()
	v.background = func(job func()) { jobs = append(jobs, job) }
	v.post = func(f func()) { f() }
	stale := r
	stale.Tag = "v1"
	stale.Assets = r.Assets[:100]
	v.release.Set(stale)
	tt.Frame()
	v.release.Set(r)
	tt.Frame()
	if len(jobs) != 2 || tt.HasExactText(r.Assets[0].Name) {
		t.Fatal("classification must be deferred", len(jobs))
	}
	click(t, tt, v.tr(keyReleaseLinux)())
	jobs[1]()
	tt.Frame()
	if tt.HasExactText(r.Assets[0].Name) || !tt.HasText(v.tr(keyReleaseNoMatches)()) {
		t.Fatal("manual filter overwritten while ranking")
	}
	click(t, tt, v.tr(keyReleaseWindows)())
	jobs[0]()
	tt.Frame()
	last := r.Assets[999].Name
	if tt.HasExactText(last) || !tt.HasExactText(r.Assets[0].Name) {
		t.Fatal("unexpected mounted rows", len(tt.Texts()))
	}
	click(t, tt, v.tr(keyMultiSelect)())
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("1000")
	tt.Frame()
	tt.Frame()
	tt.ClickAt(categoryPoint(t, tt, last))
	tt.Frame()
	if !tt.Checked(fmt.Sprintf(v.tr(keySelectAsset)(), last)) {
		t.Fatal("last item not selectable")
	}
}
func TestDialogScrollOwnership(t *testing.T) {
	tt, v := categoryFixture(t, false)
	cards := sampleCards(200)
	cards[0].Latest.Body = strings.Repeat("long text\n\n", 120)
	v.cards.Set(cards)
	tt.Frame()
	tt.Frame()
	before, ok := tt.Find(cards[0].Repo)
	if !ok {
		t.Fatal("missing anchor")
	}
	v.inspecting.Set(appInspection{id: cards[0].ID, tab: keyReleaseNotes})
	tt.Frame()
	tt.Advance(time.Second)
	p := ui.Point{X: 520, Y: 410}
	tt.SendScroll(p, ui.ScrollEvent{DY: 83, Precise: true})
	tt.SendScroll(p, ui.ScrollEvent{DY: 27, Precise: true, Momentum: true})
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	after, ok := tt.Find(cards[0].Repo)
	if !ok || before != after {
		t.Fatal("background scrolled", before, after)
	}
	tt.SendScroll(p, ui.ScrollEvent{DY: 83, Precise: true})
	tt.Advance(time.Second)
	if r, ok := tt.Find(cards[0].Repo); ok && r.Y >= before.Y {
		t.Fatal("trackpad event ignored")
	}
}

func TestDirectoryPickerFallback(t *testing.T) {
	base := t.TempDir()
	current := t.TempDir()
	file := filepath.Join(base, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	look := func() (string, error) { return base, nil }
	if got := pickerDirectory(current, look); got != current {
		t.Fatal(got)
	}
	if got := pickerDirectory(file, look); got != base {
		t.Fatal(got)
	}
	preferred, err := prepareDownloadDirectory(base)
	if err != nil {
		t.Fatal(err)
	}
	if got := pickerDirectory(filepath.Join(current, "missing"), look); got != preferred {
		t.Fatal(got)
	}
	if got := pickerDirectory("", func() (string, error) { return "", os.ErrNotExist }); got != "" {
		t.Fatal(got)
	}
}

func TestConcurrentControls(t *testing.T) {
	_, v := shellFixture(t)
	v.busy.Set(true)
	if !v.beginQuery() || v.beginQuery() || !v.busy.Peek() {
		t.Fatal("query incorrectly shares network lock")
	}
	var work []func()
	calls := 0
	v.background = func(f func()) { work = append(work, f) }
	v.post = func(f func()) { f() }
	v.report = func(err error) {
		if !errors.Is(err, os.ErrPermission) {
			t.Fatal(err)
		}
	}
	stop := func() error { calls++; return os.ErrPermission }
	for i := 0; i < 20; i++ {
		v.stopTask("a", stop)
	}
	if len(work) != 1 || v.claimLaunch("a") || !v.claimLaunch("b") || v.claimLaunch("b") {
		t.Fatal("duplicate command")
	}
	work[0]()
	if calls != 1 || !v.claimLaunch("a") {
		t.Fatal("cannot retry")
	}
}
func TestDiagnosticExportAndRecovery(t *testing.T) {
	tt, v := shellFixture(t)
	c := network.Check{Host: diagnosticTargets()[0], DNS: time.Millisecond, TLS: 10 * time.Millisecond, Error: "GET https://private.test/token?signature=secret: timeout", Issuer: "secret", IP: "secret"}
	text := v.diagnosticSummaryText(c)
	if !strings.Contains(text, v.tr(keyTimeout)()) || !strings.Contains(text, v.tr(keyDiagnosticTls)()) || strings.Contains(text, "secret") {
		t.Fatal(text)
	}
	tt.SetReduceMotion(true)
	tt.Resize(1280, 900)
	populateSamples(v)
	v.page.Set(pageDiagnostics)
	checks := append([]network.Check(nil), v.checks.Peek()...)
	for i := range checks {
		checks[i].Error = c.Error
	}
	v.checks.Set(checks)
	tt.Frame()
	click(t, tt, v.tr(keyDiagnosticApi)())
	if !tt.HasText(v.tr(keyTimeout)()) || tt.HasText("secret") {
		t.Fatal("unsafe diagnostic error")
	}
	c.Host = "evil.test"
	if v.diagnosticSummaryText(c) != "" {
		t.Fatal("unrecognized target")
	}
	for raw, key := range map[string]string{"HTTP 503": keyServiceUnavailable, "HTTP 403": keyPermissionDenied, "connect_timeout": keyTimeout, "unexpected EOF": keyTransferInterrupted, "temporary_cleanup_failed": keyCleanupRetry, "x509: secret": keyCheckCertificate} {
		if got := v.taskError(raw); !strings.Contains(got, v.tr(key)()) || strings.Contains(got, "secret") {
			t.Fatal(raw, got)
		}
	}
	if got := errorText(v.language.Peek(), &url.Error{URL: "secret", Err: &net.DNSError{Name: "secret"}}, false); got != v.tr(keyCheckDns)() {
		t.Fatal(got)
	}
}

func TestSelectionAcrossFiltersAndPages(t *testing.T) {
	tt, v := categoryFixture(t, false)
	a := &v.categories
	click(t, tt, v.tr(keyOrganizeApps)())
	tt.Key(ui.Cmd, ui.KeyA)
	click(t, tt, v.tr(keySearchApps)())
	tt.Type(testMotrix)
	tt.Frame()
	if a.selected.PeekLen() != 1 || len(a.dragCards(a.filtered()[0]).cards) != 1 {
		t.Fatal("hidden entry became actionable")
	}
	v.page.Set(pageDownloads)
	tt.Frame()
	v.cards.Set(v.cards.Peek()[:5])
	tt.Frame()
	v.page.Set(pageLibrary)
	tt.Frame()
	if !a.organizing.Peek() || a.selected.PeekLen() != 1 {
		t.Fatal("lost selection on return")
	}
	click(t, tt, v.tr(keySearchApps)())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if a.selected.PeekLen() != 5 {
		t.Fatal(a.selected.PeekKeys())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.selected.PeekLen() != 0 || len(a.parked) != 0 {
		t.Fatal("stale selection")
	}
}

func TestGridPageAndMoveShortcut(t *testing.T) {
	tt, v := categoryFixture(t, false)
	a := &v.categories
	v.cards.Set(sampleCards(80))
	tt.Frame()
	click(t, tt, v.tr(keyOrganizeApps)())
	tt.Key(0, ui.KeyHome)
	first := a.filtered()[0].ID
	if a.cardAnchors[first].Shown().Empty() {
		t.Fatal("Home did not reveal the first card")
	}
	tt.Key(0, ui.KeyPageDown)
	if runtime.GOOS == systemDarwin {
		// On macOS Page Down scrolls the viewport without moving the cursor.
		tt.Advance(time.Second)
		if !a.cardAnchors[first].Shown().Empty() || a.selected.PeekLen() != 0 {
			t.Fatal("Page Down did not scroll the grid independently")
		}
		tt.Key(0, ui.KeyDown)
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if a.selected.PeekLen() != 1 || a.selected.PeekHas(a.filtered()[0].ID) {
		t.Fatal(a.selected.PeekKeys())
	}
	tt.Key(ui.Shift, ui.KeyPageUp)
	tt.Frame()
	if a.selected.PeekLen() < 2 || !a.selected.PeekHas(a.filtered()[0].ID) {
		t.Fatal(a.selected.PeekKeys())
	}
	menuItems := func() int {
		count := 0
		for _, label := range tt.Texts() {
			if label == "Dev" {
				count++
			}
		}
		return count
	}
	before := menuItems()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Advance(time.Second)
	if menuItems() <= before {
		t.Fatal("move menu missing")
	}
	if tt.HasExactText("✓") {
		t.Fatal("batch move should not mark a single category")
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if !a.organizing.Peek() || menuItems() != before {
		t.Fatal("menu dismissal", a.organizing.Peek(), before, menuItems())
	}
}

func TestUserCategorySearch(t *testing.T) {
	tt, v := categoryFixture(t, false)
	a := &v.categories
	a.list.Set([]store.Category{{ID: 1, Name: "编程语言"}, {ID: 2, Name: "Tools"}})
	tt.Key(ui.Cmd, ui.KeyF)
	for _, term := range []string{"BCYY", "bianchengyuyan", "bcyy  mtrx"} {
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(term)
		tt.Frame()
		if !tt.HasExactText(testMotrix) || tt.HasExactText(testLocalSend) || !tt.HasText(v.tr(keyAppCategory)()+"  编程语言") {
			t.Fatal(term, len(a.filtered()))
		}
	}
}
func TestComposeAndDraftSelection(t *testing.T) {
	tt, v := categoryFixture(t, false)
	click(t, tt, v.tr(keyAddApp)())
	tt.Compose("ni", 2)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if tt.HasText(v.tr(keyInvalidRepo)()) {
		t.Fatal("composition submitted")
	}
	tt.Type("owner/name")
	tt.Key(ui.Shift, ui.KeyLeft)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyAddApp)())
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "e" {
		t.Fatal("selection lost", tt.Clipboard())
	}
}

func TestCategoryGraphemesAndErrorLayout(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	click(t, tt, v.tr(keyNewCategory)())
	name := strings.Repeat("👩‍💻", library.MaxCategoryNameLength)
	tt.Type(name + "a")
	before, _ := tt.Find(v.tr(keyUncategorized)())
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	after, _ := tt.Find(v.tr(keyUncategorized)())
	if !tt.HasText(v.tr(keyCategoryLong)()) || before.Y != after.Y {
		t.Fatal(before, after)
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyEnter)
	run()
	list, err := db.Categories(t.Context())
	if err != nil || list[len(list)-1].Name != name {
		t.Fatal(err, len(list))
	}
}
