package library

import (
	"bytes"
	"encoding/binary"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"unsafe"

	"github.com/lifei6671/github-downloader/internal/store"
	"golang.org/x/sys/windows"
)

func TestDownloadedExeIconBeforeNetwork(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, testExe)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	name, convertErr := windows.UTF16PtrFromString(file)
	if convertErr != nil {
		t.Fatal(convertErr)
	}
	h, _, err := kernel.NewProc(testBeginUpdateResourceW).Call(uintptr(unsafe.Pointer(name)), 1)
	if h == 0 {
		t.Fatal(err)
	}
	group := []byte{0, 0, 1, 0, 1, 0, 64, 64, 0, 0, 1, 0, 32, 0, 0, 0, 0, 0, 1, 0}
	frame := iconFixture(t, 64, 64)
	binary.LittleEndian.PutUint32(group[14:], uint32(len(frame)))
	for typ, data := range map[windows.ResourceID][]byte{windows.RT_GROUP_ICON: group, windows.RT_ICON: frame} {
		if ok, _, err := kernel.NewProc(testUpdateResourceW).Call(h, uintptr(typ), 1, 0, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data))); ok == 0 {
			t.Fatal(err)
		}
	}
	if ok, _, err := kernel.NewProc(testEndUpdateResourceW).Call(h, 0); ok == 0 {
		t.Fatal(err)
	}

	i := iconsForTest(t, func(*http.Request) (*http.Response, error) { t.Fatal(msgUnexpectedNetworkRequest); return nil, nil })
	var card Card
	card.ID, card.Repo = 1, testOwnerApp
	card.History = []store.History{{Path: file, TaskID: testDownload1}}
	ctx := t.Context()
	got, err := i.RefreshVisible(ctx, card, nil)
	if err != nil || !bytes.Equal(got, frame) {
		t.Fatal(msgMissingEmbeddedImage, len(got), err)
	}
	manual, err := i.SetLocal(ctx, 1, card.Repo, iconFixture(t, 48, 48))
	if err != nil {
		t.Fatal(err)
	}
	card.Metadata.DefaultBranch = testMain
	if data, err := i.RefreshVisible(ctx, card, nil); err != nil || !bytes.Equal(manual, data) {
		t.Fatal(msgManualIconLost, err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if data, err := i.SetLocal(ctx, 1, card.Repo, nil); err != nil || !bytes.Equal(got, data) {
		t.Fatal(msgCachedIconLost, err)
	}
	if data, err := i.RefreshVisible(ctx, card, nil); err != nil || !bytes.Equal(got, data) {
		t.Fatal(msgReReadMissingFile, err)
	}
}

func TestMSIProductIcon(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dir := t.TempDir()
	file := filepath.Join(dir, testTestMsi)
	icon := filepath.Join(dir, testLogoIcoMSIProductIcon)
	frame := iconFixture(t, 64, 64)
	if err := os.WriteFile(icon, icoFixture(frame, 64), 0600); err != nil {
		t.Fatal(err)
	}
	name, convertErr := windows.UTF16PtrFromString(file)
	if convertErr != nil {
		t.Fatal(convertErr)
	}
	closeHandle := func(handle uintptr) {
		t.Helper()
		if rc, _, err := closeMSI.Call(handle); rc != 0 {
			t.Error(rc, err)
		}
	}
	var db uint32
	if rc, _, callErr := openDatabase.Call(uintptr(unsafe.Pointer(name)), 3, uintptr(unsafe.Pointer(&db))); rc != 0 {
		t.Fatal(msgCreate, rc, callErr)
	}
	func() {
		defer closeHandle(uintptr(db))
		exec := func(sql string, record uintptr) {
			t.Helper()
			query, convertErr := windows.UTF16PtrFromString(sql)
			if convertErr != nil {
				t.Fatal(convertErr)
			}
			var view uint32
			if rc, _, callErr := openView.Call(uintptr(db), uintptr(unsafe.Pointer(query)), uintptr(unsafe.Pointer(&view))); rc != 0 {
				t.Fatal(msgOpen, sql, rc, callErr)
			}
			defer closeHandle(uintptr(view))
			if rc, _, callErr := executeView.Call(uintptr(view), record); rc != 0 {
				t.Fatal(msgExecute, sql, rc, callErr)
			}
		}
		exec(testSQLMSIProductIconCreateProperty, 0)
		exec(testSQLMSIProductIconCreateIcon, 0)
		exec(testSQLMSIProductIconInsertProperty, 0)
		record, _, createErr := msi.NewProc(testMsiCreateRecord).Call(1)
		if record == 0 {
			t.Fatal(createErr)
		}
		defer closeHandle(record)
		p, convertErr := windows.UTF16PtrFromString(icon)
		if convertErr != nil {
			t.Fatal(convertErr)
		}
		if rc, _, callErr := msi.NewProc(testMsiRecordSetStreamW).Call(record, 1, uintptr(unsafe.Pointer(p))); rc != 0 {
			t.Fatal(msgStream, rc, callErr)
		}
		exec(testSQLMSIProductIconInsertIcon, record)
		if rc, _, callErr := msi.NewProc(testMsiDatabaseCommit).Call(uintptr(db)); rc != 0 {
			t.Fatal(msgCommit, rc, callErr)
		}
	}()
	if got := packageIcon(file); !bytes.Equal(got, frame) {
		t.Fatal(msgMSIProductIconMissing, len(got))
	}
}
