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

const accountLoginPreview = "account-login"

func TestLibraryAuthToastOffersSettingsWhenActionRequired(t *testing.T) {
	for _, status := range []auth.Status{auth.ReauthRequired, auth.StorageError} {
		tt, v := categoryFixture(t, false)
		v.account.state.Set(auth.Snapshot{Status: status})
		tt.Frame()
		tt.Advance(testMilliseconds300 * time.Millisecond)
		if !tt.HasText(v.tr(keyAccountPrefix+string(status))()) || tt.HasText(v.tr(keyLibraryAuthRetry)()) {
			t.Fatal(status, tt.Texts())
		}
		click(t, tt, v.tr(keyQuotaSettings)())
		if v.page.Peek() != pageSettings || v.settingsTab.Peek() != accountTab {
			t.Fatal(status, v.page.Peek(), v.settingsTab.Peek())
		}
	}
}

func TestAccountOperationFailureKeepsConnection(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.openSettings(accountTab)
	v.account.state.Set(auth.Snapshot{Status: auth.Connected, Active: true, ID: sampleID1, Login: sampleOctocat})
	tt.Frame()
	status := v.tr(keyAccountPrefix + string(auth.Connected))()
	before, ok := tt.Find(status)
	if !ok {
		t.Fatal(tt.Texts())
	}
	v.accountFeedback(auth.ErrDenied)
	tt.Frame()
	tt.Advance(testMilliseconds300 * time.Millisecond)
	if after, found := tt.Find(status); !found || after != before || !tt.HasText(v.tr(keyAccountDenied)()) {
		t.Fatal(before, after, tt.Texts())
	}
	click(t, tt, v.tr(keyDismiss)())
	tt.Advance(testMilliseconds300 * time.Millisecond)
	if tt.HasText(v.tr(keyAccountDenied)()) || !tt.HasText(status) {
		t.Fatal(tt.Texts())
	}
}

func TestAccountAndStarScreens(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		theme := testLight
		if dark {
			theme = testDarkStitchScreens
			tt.Resize(testDIP820, testDIP600)
			v.language.Set(languageEnglish)
		}
		v.openSettings(accountTab)
		capture := func(name string) {
			tt.Frame()
			tt.Frame()
			if dir := os.Getenv(testStitchPreview); dir != emptyString {
				savePreview(t, filepath.Join(dir, name+hyphen+theme+extPng), tt.Image())
			}
		}
		v.account.state.Set(auth.Snapshot{Status: auth.Disconnected})
		capture(accountLoginPreview)
		v.account.state.Set(auth.Snapshot{Status: auth.Connected, ID: sampleID1, Login: sampleOctocat, Active: true, Persistent: true})
		v.account.quota.Set(network.Quota{Limit: testDIP5000, Remaining: testDIP4628, Reset: time.Date(timeField2026, timeField12, timeField15, timeField17, timeField30, timeField0, timeField0, time.Local)})
		tt.Frame()
		if !tt.HasExactText(sampleO) {
			t.Fatal(msgMissingAvatarFallback)
		}
		data, err := os.ReadFile(filepath.Join(parentDir, parentDir, sampleResources, fileIconPng))
		if err != nil {
			t.Fatal(err)
		}
		pic, err := ui.DecodeBitmapScaled(data, testDIP96)
		if err != nil {
			t.Fatal(err)
		}
		v.account.avatar.Set(pic)
		capture(sampleAccount)
		if tt.HasExactText(sampleO) {
			t.Fatal(msgAvatarDidNotReplaceInitials)
		}
		if tt.HasText(v.tr(keyStarsImport)()) {
			t.Fatal(tt.Texts())
		}
		v.page.Set(pageLibrary)
		tt.Frame()
		click(t, tt, v.tr(keyStarsImport)())
		d := v.account.source.Peek()
		if d == nil || !d.mine.Peek() || v.account.dialog.Peek() != nil || !tt.HasText(v.tr(keyStarsPreview)()) {
			t.Fatal(msgConnectedImportDidNotDefaultToSelf)
		}
		click(t, tt, v.tr(keyStarsPreview)())
		if v.account.dialog.Peek() != d || !d.personal || d.source != sampleOctocat {
			t.Fatal(tt.Texts())
		}
		d.page.Set(testDIP100)
		rows := make([]library.StarRow, testDIP10000)
		langs := []string{testGo, sampleTypeScript, emptyString, sampleRust, samplePython, sampleC, sampleJava, sampleJavaScript, samplePython, sampleRuby, testGo, sampleSwift}
		for i := range rows {
			rows[i] = library.StarRow{ID: int64(i + indexStep), Name: fmt.Sprintf(formatExampleProject05D, i+indexStep), Description: sampleASamplePublicRepository, Language: langs[i%len(langs)]}
		}
		rows[firstIndex].Name, rows[firstIndex].Description = sampleExampleAtlas, sampleOfflineMapsAndRoutePlanning
		rows[secondIndex].Name, rows[secondIndex].Existing = sampleExampleStudio, true
		rows[thirdIndex].Name, rows[thirdIndex].Archived = sampleExampleArchive, true
		rows[fourthIndex].Name, rows[fourthIndex].Fork = sampleExampleReader, true
		rows[fifthIndex].Name, rows[fifthIndex].Conflict = sampleExampleNotes, true
		for i, n := range []int64{testDIP12840, testDIP953, sampleCount0, testDIP124890, testDIP7240, testDIP85, testDIP721, testDIP4200, sampleCount17, testDIP602} {
			rows[i].Stars = &n
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		d.appendRows(rows)
		tt.Frame()
		tt.Frame()
		runtime.ReadMemStats(&after)
		t.Logf(msg10000RowsFirstLayoutVAllocatedD, time.Since(start), (after.TotalAlloc-before.TotalAlloc)/testDIP1024)
		if d.selected.PeekLen() != wantCount9997 || !tt.HasText(rows[firstIndex].Name) {
			t.Fatal(msgBadDefaultSelectionOrVirtualList)
		}
		capture(sampleImport)
		for _, busy := range []*ui.Signal[bool]{d.loading, d.saving} {
			stopped := false
			d.cancel = func() { stopped = true }
			busy.Set(true)
			tt.Frame()
			if tt.HasText(v.tr(keyStarsBack)()) {
				t.Fatal(msgBackIsUnavailableDuringImportAndShould)
			}
			if busy == d.loading {
				capture(sampleLoading)
			}
			click(t, tt, v.tr(keyStarsStop)())
			if !stopped {
				t.Fatal(msgStopButtonDidNotCancelTheActive)
			}
			d.cancel = nil
			busy.Set(false)
			tt.Frame()
			if !tt.HasText(v.tr(keyStarsBack)()) || tt.HasText(v.tr(keyStarsStop)()) {
				t.Fatal(msgBackShouldReplaceStopWhenIdle)
			}
		}
		click(t, tt, v.tr(keyAll)())
		capture(sampleFilters)
		tt.Key(noModifiers, ui.KeyEscape)
		tt.Frame()
		click(t, tt, v.tr(keyStarsLanguages)())
		click(t, tt, testGo)
		click(t, tt, samplePython)
		capture(sampleLanguages)
		if d.languages.PeekLen() != wantCount2 || d.selected.PeekLen() != wantCount9997 {
			t.Fatal(msgFilterShouldCombineLanguagesWithoutReplacingSele)
		}
		click(t, tt, v.tr(keyStarsLanguagesReset)())
		tt.Key(noModifiers, ui.KeyEscape)
		tt.Frame()
		click(t, tt, v.tr(keySortOrder)())
		click(t, tt, v.tr(starsDescending)())
		tt.Frame()
		first, firstOK := tt.Find(rows[fourthIndex].Name)
		second, secondOK := tt.Find(rows[firstIndex].Name)
		if !firstOK || !secondOK || first.Y >= second.Y || !tt.HasText(starCount(rows[fourthIndex].Stars)) {
			t.Fatal(msgExpectedHighestStarCountAtTopOf, first, second)
		}
		for _, scale := range []float32{sampleCount1, testRatio1p25, testRatio1p5, sampleCount2} {
			tt.SetScale(scale)
			for _, size := range windowSizes {
				w, h := float32(size[firstIndex]), float32(size[secondIndex])
				tt.Resize(w, h)
				tt.Frame()
				tt.Frame()
				for _, label := range []string{v.tr(keyStarsSearch)(), v.tr(keyStarsBack)(), fmt.Sprintf(v.tr(keyStarsSubmit)(), testDIP9997)} {
					rect, ok := tt.Find(label)
					if !ok || rect.X < testDIP0 || rect.Y < testDIP0 || rect.X+rect.W > w || rect.Y+rect.H > h {
						t.Fatalf(msgSVAtVControlQOutside, theme, size, scale, label, rect)
					}
				}
			}
		}
		tt.Resize(testDIP820, testDIP600)
		tt.SetScale(testRatio1p5)
		tt.Frame()
		click(t, tt, v.tr(keyStarsClear)())
		d.query.Set(sampleAtlas)
		tt.Frame()
		click(t, tt, v.tr(keyStarsPickMatches)())
		if d.selected.PeekLen() != wantCount1 || !d.selected.PeekHas(sampleCount1) {
			t.Fatal(msgSelectionIncludesUnfilteredRows)
		}
		tt.Key(noModifiers, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if v.account.dialog.Peek() != nil || !tt.Focused(v.tr(keyStarsImport)()) {
			t.Fatal(msgLostFocusAfterEscape)
		}
		v.starImportToast(store.ImportResult{Added: sampleCount5, Skipped: sampleCount2, Conflicts: sampleCount1}, sampleCount0)
		tt.Frame()
		tt.Advance(testMilliseconds250 * time.Millisecond)
		capture(keyResult)
		title := fmt.Sprintf(v.tr(keyStarsResult)(), sampleCount5) + fmt.Sprintf(v.tr(keyStarsSkipped)(), sampleCount2) + fmt.Sprintf(v.tr(keyStarsConflicts)(), sampleCount1)
		if !tt.HasText(title) || !tt.HasText(v.tr(keyStarsView)()) {
			t.Fatal(msgMissingImportSummaryOrCategoryAction)
		}
		v.openSettings(accountTab)
		v.account.state.Set(auth.Snapshot{Status: auth.Authorizing, CanReopen: true})
		tt.Frame()
		if !tt.HasText(v.tr(keyAccountReopen)()) || !tt.HasText(v.tr(keyCancel)()) {
			t.Fatal(msgNoRecoveryDuringAuthorization)
		}
		v.account.state.Set(auth.Snapshot{Status: auth.StorageError, PendingLogin: sampleOctocat})
		tt.Frame()
		if !tt.HasText(v.tr(keyAccountStorageUnavailable)()) || !tt.HasText(v.tr(keyAccountOnce)()) {
			t.Fatal(msgNoExplicitSessionChoice)
		}
		v.account.state.Set(auth.Snapshot{Status: auth.Disconnected})
		tt.Frame()
		if !tt.HasText(v.tr(keyAccountConnect)()) || tt.HasText(v.tr(keyStarsImport)()) || tt.HasText(v.tr(keyAccountDisconnect)()) {
			t.Fatal(msgDisconnectedAccountControls)
		}
	}
}

func TestStarRowAndLanguageSelection(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP820, testDIP600)
	v.openStars(ui.Element{})
	d := v.account.source.Peek()
	d.appendRows([]library.StarRow{
		{ID: sampleID1, Name: sampleSampleGo, Description: sampleGoLibrary, Language: testGo, Stars: new(int64(testDIP123))},
		{ID: sampleID2, Name: sampleSampleJava, Language: sampleJava, Existing: true},
		{ID: sampleID3, Name: sampleSampleConflict, Language: testGo, Conflict: true},
		{ID: sampleID4, Name: sampleSampleDocs},
		{ID: sampleID5, Name: sampleSampleJs, Description: sampleJava, Language: sampleJavaScript},
	})
	d.showPreview()
	d.selectRows(nil)
	tt.Frame()
	tt.Frame()
	row, ok := tt.Find(sampleSampleGo)
	if !ok || row.W < testDIP500 {
		t.Fatal(msgCheckboxDoesNotSpanTheRow, row)
	}
	for i, x := range []float32{row.X + testDIP60, row.X + testDIP16, row.Center().X, row.X + row.W - testDIP40} {
		tt.ClickAt(ui.Point{X: x, Y: row.Center().Y})
		tt.Frame()
		if d.selected.PeekHas(sampleCount1) != (i%sampleCount2 == wantCount0) {
			t.Fatal(msgRowDidNotToggleExactlyOnce, i)
		}
	}
	for _, label := range []string{sampleSampleJava, sampleSampleConflict} {
		box, ok := tt.Find(label)
		if !ok {
			t.Fatal(msgMissingDisabledRow)
		}
		tt.ClickAt(box.Center())
		tt.Frame()
	}
	if d.selected.PeekLen() != wantCount0 {
		t.Fatal(msgDisabledRowsToggled)
	}
	if err := tt.Focus(sampleSampleGo); err != nil {
		t.Fatal(err)
	}
	tt.Key(noModifiers, ui.KeySpace)
	tt.Frame()
	if !d.selected.PeekHas(sampleCount1) {
		t.Fatal(msgKeyboardSelectionFailed)
	}
	click(t, tt, v.tr(keyStarsLanguages)())
	click(t, tt, sampleJava)
	click(t, tt, testGo)
	d.appendRows([]library.StarRow{{ID: sampleID6, Name: sampleSampleNew, Language: sampleJava}})
	tt.Frame()
	if len(d.filtered()) != wantCount4 || d.selected.PeekLen() != singleItem {
		t.Fatal(msgLanguageFilterMustUseExactPrimaryLanguages)
	}
	click(t, tt, v.tr(keyStarsPickMatches)())
	if d.selected.PeekLen() != wantCount2 || !d.selected.PeekHas(sampleCount1) || !d.selected.PeekHas(sampleCount6) {
		t.Fatal(msgWrongLanguageSelection, d.selected.PeekKeys())
	}
	click(t, tt, v.tr(keyStarsLanguages)())
	click(t, tt, v.tr(keyStarsLanguagesReset)())
	click(t, tt, v.tr(keyStarsNoLanguage)())
	click(t, tt, v.tr(keyStarsPickMatches)())
	if d.selected.PeekLen() != wantCount1 || !d.selected.PeekHas(sampleCount4) {
		t.Fatal(msgUnknownLanguageSelection)
	}
}

func TestStarSortAcrossPages(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	v.openStars(ui.Element{})
	d := v.account.source.Peek()
	d.appendRows([]library.StarRow{
		{ID: sampleID1, Name: sampleExampleUnknown},
		{ID: sampleID2, Name: sampleExampleZero, Stars: new(int64(sampleCount0))},
		{ID: sampleID3, Name: sampleExampleFirst, Stars: new(int64(testDIP80)), Fork: true},
	})
	d.showPreview()
	d.selectRows(d.rows.Peek()[secondIndex:sampleCount2])
	d.order.Set(starsDescending)
	tt.Frame()
	d.appendRows([]library.StarRow{
		{ID: sampleID4, Name: sampleExampleTied, Stars: new(int64(testDIP80)), Fork: true},
		{ID: sampleID5, Name: sampleExamplePopular, Stars: new(int64(testDIP200)), Fork: true},
	})
	check := func(want ...int64) {
		t.Helper()
		tt.Frame()
		got := d.filtered()
		if len(got) != len(want) {
			t.Fatal(msgUnexpectedResultLength, len(got))
		}
		for i, id := range want {
			if got[i].ID != id {
				t.Fatalf(msgRowDGotDWantD, i, got[i].ID, id)
			}
		}
		if d.selected.PeekLen() != wantCount1 || !d.selected.PeekHas(sampleCount2) {
			t.Fatal(msgSortChangedSelection)
		}
	}
	check(sampleCount5, sampleCount3, sampleCount4, sampleCount2, sampleCount1)
	d.order.Set(starsAscending)
	check(sampleCount2, sampleCount3, sampleCount4, sampleCount5, sampleCount1)
	d.filter.Set(keyStarsFork)
	check(sampleCount3, sampleCount4, sampleCount5)
	d.query.Set(samplePopular)
	check(sampleCount5)
	d.filter.Set(keyAll)
	d.query.Set(emptyString)
	d.order.Set(starsRecent)
	check(sampleCount1, sampleCount2, sampleCount3, sampleCount4, sampleCount5)
}

type starFixture struct{ calls int }

func (f *starFixture) Do(r *http.Request) (*http.Response, error) {
	f.calls++
	if r.URL.Path != pathUsersSampleStarred || r.Header.Get(sampleAuthorization) != emptyString {
		return nil, fmt.Errorf(msgUnexpectedRequestAccount)
	}
	h := http.Header{}
	if f.calls == wantCount1 {
		h.Set(sampleLink, htmlDoHttpsApiGithub)
	}
	if f.calls == wantCount2 {
		return nil, io.ErrUnexpectedEOF
	}
	data := fmt.Sprintf(jsonDoStarredAt2026, f.calls, f.calls)
	return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(data))}, nil
}

func TestStarInlineSource(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := categoryFixture(t, dark)
		tt.SetReduceMotion(dark)
		theme := testLight
		tt.Resize(testDIP1200, testDIP800)
		if dark {
			theme = testDarkStitchScreens
			v.language.Set(languageEnglish)
			tt.Resize(testDIP820, testDIP600)
		}
		capture := func(name string) {
			tt.Frame()
			tt.Advance(testMilliseconds300 * time.Millisecond)
			if dir := os.Getenv(testStitchPreview); dir != emptyString {
				savePreview(t, filepath.Join(dir, name+hyphen+theme+extPng), tt.Image())
			}
		}
		v.account.state.Set(auth.Snapshot{Status: auth.Disconnected})
		tt.Frame()
		tt.Advance(time.Second)
		card, _ := tt.Find(testMotrix)
		label := v.tr(keyStarsImport)()
		field := v.tr(keyStarsUsername)()
		click(t, tt, label)
		capture(sampleSource)
		if v.account.dialog.Peek() != nil || !tt.Focused(field) || tt.HasText(v.tr(keyAddApp)()) || !tt.HasText(v.tr(keyAccountConnect)()) {
			t.Fatal(msgExpectedInlineUsernameAndConnectAction, theme)
		}
		if grid, ok := tt.Find(testMotrix); !ok || grid != card {
			t.Fatal(msgInlineSourceMovedTheGrid, card, grid)
		}
		tt.Type(sampleBadName)
		tt.Key(noModifiers, ui.KeyEnter)
		capture(sampleInvalid)
		if !tt.HasText(v.tr(keyStarsInvalid)()) || !tt.HasText(v.tr(keyDismiss)()) || v.account.dialog.Peek() != nil {
			t.Fatal(msgInvalidInputShouldStayInTheHeader)
		}
		tt.Key(noModifiers, ui.KeyEscape)
		tt.Frame()
		tt.Advance(testMilliseconds300 * time.Millisecond)
		if v.account.source.Peek() != nil || !tt.Focused(label) || tt.HasText(v.tr(keyStarsInvalid)()) {
			t.Fatal(msgEscapeDidNotRestoreFocus, theme, v.account.source.Peek() != nil, tt.Focused(label))
		}
		click(t, tt, label)
		if v.account.source.Peek().user.Peek() != sampleBadName {
			t.Fatal(msgLostDraftAfterEscape)
		}
		click(t, tt, v.tr(keyCancel)())
		tt.Advance(testMilliseconds300 * time.Millisecond)
		v.account.state.Set(auth.Snapshot{Active: true, Status: auth.Connected, Login: sampleOctocat})
		click(t, tt, label)
		capture(sampleMine)
		d := v.account.source.Peek()
		if d == nil || !d.mine.Peek() || d.user.Peek() != emptyString || !tt.HasText(v.tr(keyStarsMine)()) {
			t.Fatal(msgSignedInSourceOrCancellationDidNot)
		}
		click(t, tt, v.tr(keyStarsMine)())
		tt.Frame()
		if !tt.Focused(field) || d.mine.Peek() {
			t.Fatal(msgExpectedPublicUsernameAfterClearingMyStars)
		}
		tt.Type(sampleSample)
		tt.Key(noModifiers, ui.KeyEnter)
		tt.Frame()
		tt.Advance(testMilliseconds300 * time.Millisecond)
		if v.account.dialog.Peek() != d || v.account.source.Peek() != nil || d.source != sampleSample || d.personal {
			t.Fatal(msgEnterShouldOpenAPublicPreview)
		}
		click(t, tt, v.tr(keyStarsBack)())
		tt.Advance(testMilliseconds300 * time.Millisecond)
		if v.account.source.Peek() != d || v.account.dialog.Peek() != nil || !tt.Focused(field) {
			t.Fatal(msgBackShouldRestoreTheInlineFieldAnd)
		}
		tt.ClickAt(ui.Point{X: testDIP20, Y: testDIP145})
		tt.Frame()
		if v.account.source.Peek() != nil {
			t.Fatal(msgOutsideClickShouldCollapseTheSource)
		}
	}
}

func TestStarDialogImport(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP820, testDIP600)
	v.page.Set(pageLibrary)
	tt.Frame()
	click(t, tt, v.tr(keyStarsImport)())
	d := v.account.source.Peek()
	if d == nil || d.mine.Peek() {
		t.Fatal(msgExpectedAnonymousSource)
	}
	db, err := store.Open(filepath.Join(t.TempDir(), sampleAppDb))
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
	if err := tt.Focus(v.tr(keyStarsUsername)()); err != nil {
		t.Fatal(err)
	}
	tt.Compose(sampleZhong, sampleCount5)
	tt.KeyPress(sampleCount0, ui.KeyEnter)
	tt.KeyRelease(sampleCount0, ui.KeyEnter)
	tt.Frame()
	if v.account.source.Peek() != d || v.account.dialog.Peek() != nil || f.calls != wantCount0 || d.message.Peek() != emptyString {
		t.Fatal(msgIMESubmittedTheForm)
	}
	tt.Type(text中)
	d.user.Set(sampleSample)
	tt.Frame()
	click(t, tt, v.tr(keyStarsPreview)())
	if !d.more.Peek() || d.selected.PeekLen() != wantCount1 || d.message.Peek() != keyStarsFailed || !tt.HasText(v.tr(keyStarsFailed)()) {
		t.Fatal(msgLostPartialPage, f.calls, d.message.Peek())
	}
	tt.Advance(testMilliseconds300 * time.Millisecond)
	menuPreview(t, tt, keyStarsFailed)
	notice, visible := tt.Find(v.tr(keyStarsFailed)())
	header, found := tt.Find(v.tr(keyStarsImport)())
	if !visible || !found || notice.Y+notice.H > header.Y {
		t.Fatal(notice, header, tt.Texts())
	}
	click(t, tt, v.tr(keyStarsResume)())
	if d.more.Peek() || d.selected.PeekLen() != wantCount2 || tt.HasText(v.tr(keyStarsFailed)()) {
		t.Fatal(msgResumeFailed)
	}
	click(t, tt, sampleSampleTool1)
	d.query.Set(text中文)
	click(t, tt, v.tr(keyStarsBack)())
	click(t, tt, v.tr(keyStarsPreview)())
	if f.calls != wantCount3 || d.selected.PeekLen() != wantCount1 || d.query.Peek() != text中文 {
		t.Fatal(msgLostFilterOrSelection, f.calls, d.selected.PeekLen())
	}
	submit := fmt.Sprintf(v.tr(keyStarsSubmit)(), sampleCount1)
	d.category.Set(testDIP999)
	click(t, tt, submit)
	if v.account.dialog.Peek() != d || d.category.Peek() != wantCount0 || d.selected.PeekLen() != wantCount1 || !tt.HasText(v.tr(keyStarsCategoryLost)()) {
		t.Fatal(msgFailedImportShouldKeepThePreviewAnd)
	}
	before := v.categories.active.Peek()
	click(t, tt, submit)
	tt.Frame()
	if v.account.dialog.Peek() != nil || !tt.HasText(fmt.Sprintf(v.tr(keyStarsResult)(), sampleCount1)) || v.categories.active.Peek() != before {
		t.Fatal(msgExpectedAnImportToastWithoutChangingThe)
	}
	entries, err := db.Library(t.Context())
	if err != nil || len(entries) != singleItem || entries[firstIndex].RepositoryID != sampleID3 {
		t.Fatal(msgIncorrectImport, err)
	}
	if !tt.Focused(v.tr(keyStarsImport)()) {
		t.Fatal(msgImportButtonFocusNotRestored)
	}
	click(t, tt, v.tr(keyStarsView)())
	if v.categories.active.Peek() != wantCount0 {
		t.Fatal(msgToastActionDidNotOpenTheImport)
	}
}

const (
	fileIconPng                                         = "icon.png"
	formatExampleProject05D                             = "example/project-%05d"
	htmlDoHttpsApiGithub                                = `<https://api.github.com/users/sample/starred?per_page=100&page=2&sort=created&direction=desc>; rel="next"`
	jsonDoStarredAt2026                                 = `[{"starred_at":"2026-12-10T00:00:00Z","repo":{"private":false,"id":%d,"full_name":"sample/tool%d","description":"中文"}}]`
	msg10000RowsFirstLayoutVAllocatedD                  = "10000 rows first layout %v, allocated %d KiB"
	msgAvatarDidNotReplaceInitials                      = "avatar did not replace initials"
	msgBackIsUnavailableDuringImportAndShould           = "back is unavailable during import and should be hidden"
	msgBackShouldReplaceStopWhenIdle                    = "back should replace stop when idle"
	msgBackShouldRestoreTheInlineFieldAnd               = "back should restore the inline field and focus"
	msgBadDefaultSelectionOrVirtualList                 = "bad default selection or virtual list"
	msgCheckboxDoesNotSpanTheRow                        = "checkbox does not span the row"
	msgConnectedImportDidNotDefaultToSelf               = "connected import did not default to self"
	msgDisabledRowsToggled                              = "disabled rows toggled"
	msgDisconnectedAccountControls                      = "disconnected account controls"
	msgEnterShouldOpenAPublicPreview                    = "Enter should open a public preview"
	msgEscapeDidNotRestoreFocus                         = "escape did not restore focus"
	msgExpectedAnImportToastWithoutChangingThe          = "expected an import toast without changing the current category"
	msgExpectedAnonymousSource                          = "expected anonymous source"
	msgExpectedHighestStarCountAtTopOf                  = "expected highest Star count at top of preview"
	msgExpectedInlineUsernameAndConnectAction           = "expected inline username and connect action"
	msgExpectedPublicUsernameAfterClearingMyStars       = "expected public username after clearing my stars"
	msgFailedImportShouldKeepThePreviewAnd              = "failed import should keep the preview and selection for retry"
	msgFilterShouldCombineLanguagesWithoutReplacingSele = "filter should combine languages without replacing selection"
	msgIMESubmittedTheForm                              = "IME submitted the form"
	msgImportButtonFocusNotRestored                     = "import button focus not restored"
	msgIncorrectImport                                  = "incorrect import"
	msgInlineSourceMovedTheGrid                         = "inline source moved the grid"
	msgInvalidInputShouldStayInTheHeader                = "invalid input should stay in the header"
	msgKeyboardSelectionFailed                          = "keyboard selection failed"
	msgLanguageFilterMustUseExactPrimaryLanguages       = "language filter must use exact primary languages across pages"
	msgLostDraftAfterEscape                             = "lost draft after Escape"
	msgLostFilterOrSelection                            = "lost filter or selection"
	msgLostFocusAfterEscape                             = "lost focus after Escape"
	msgLostPartialPage                                  = "lost partial page"
	msgMissingAvatarFallback                            = "missing avatar fallback"
	msgMissingDisabledRow                               = "missing disabled row"
	msgMissingImportSummaryOrCategoryAction             = "missing import summary or category action"
	msgNoExplicitSessionChoice                          = "no explicit session choice"
	msgNoRecoveryDuringAuthorization                    = "no recovery during authorization"
	msgOutsideClickShouldCollapseTheSource              = "outside click should collapse the source"
	msgResumeFailed                                     = "resume failed"
	msgRowDGotDWantD                                    = "row %d got %d, want %d"
	msgRowDidNotToggleExactlyOnce                       = "row did not toggle exactly once"
	msgSVAtVControlQOutside                             = "%s %v at %v, control %q outside viewport %v"
	msgSelectionIncludesUnfilteredRows                  = "selection includes unfiltered rows"
	msgSignedInSourceOrCancellationDidNot               = "signed-in source or cancellation did not reset"
	msgSortChangedSelection                             = "sort changed selection"
	msgStopButtonDidNotCancelTheActive                  = "stop button did not cancel the active task"
	msgToastActionDidNotOpenTheImport                   = "toast action did not open the import category"
	msgUnexpectedRequestAccount                         = "unexpected request"
	msgUnexpectedResultLength                           = "unexpected result length"
	msgUnknownLanguageSelection                         = "unknown language selection"
	msgWrongLanguageSelection                           = "wrong language selection"
	pathUsersSampleStarred                              = "/users/sample/starred"
	sampleASamplePublicRepository                       = "A sample public repository"
	sampleAccount                                       = "account"
	sampleAtlas                                         = "atlas"
	sampleAuthorization                                 = "Authorization"
	sampleBadName                                       = "bad/name"
	sampleC                                             = "C++"
	sampleExampleArchive                                = "example/archive"
	sampleExampleAtlas                                  = "example/atlas"
	sampleExampleFirst                                  = "example/first"
	sampleExampleNotes                                  = "example/notes"
	sampleExamplePopular                                = "example/popular"
	sampleExampleReader                                 = "example/reader"
	sampleExampleStudio                                 = "example/studio"
	sampleExampleTied                                   = "example/tied"
	sampleExampleUnknown                                = "example/unknown"
	sampleExampleZero                                   = "example/zero"
	sampleFilters                                       = "filters"
	sampleGoLibrary                                     = "Go library"
	sampleImport                                        = "import"
	sampleJava                                          = "Java"
	sampleJavaScript                                    = "JavaScript"
	sampleLanguages                                     = "languages"
	sampleLink                                          = "Link"
	sampleLoading                                       = "loading"
	sampleMine                                          = "mine"
	sampleO                                             = "O"
	sampleOctocat                                       = "octocat"
	sampleOfflineMapsAndRoutePlanning                   = "Offline maps and route planning"
	samplePopular                                       = "popular"
	samplePython                                        = "Python"
	sampleResources                                     = "resources"
	sampleRuby                                          = "Ruby"
	sampleSample                                        = "sample"
	sampleSampleConflict                                = "sample/conflict"
	sampleSampleDocs                                    = "sample/docs"
	sampleSampleGo                                      = "sample/go"
	sampleSampleJava                                    = "sample/java"
	sampleSampleJs                                      = "sample/js"
	sampleSampleNew                                     = "sample/new"
	sampleSampleTool1                                   = "sample/tool1"
	sampleSource                                        = "source"
	sampleSwift                                         = "Swift"
	sampleTypeScript                                    = "TypeScript"
	text中文                                              = "中文"
	timeField0                                          = 0
	timeField12                                         = 12
	timeField15                                         = 15
	timeField17                                         = 17
	timeField30                                         = 30
	timeField2026                                       = 2026
)
