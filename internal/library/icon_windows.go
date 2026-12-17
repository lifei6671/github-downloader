package library

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"github.com/lifei6671/github-downloader/internal/store"
	"golang.org/x/sys/windows"
)

const msiIconQuery = "SELECT `Icon`.`Data` FROM `Icon`, `Property` WHERE `Property`.`Property` = 'ARPPRODUCTICON' AND `Icon`.`Name` = `Property`.`Value`"

func iconFile(history []store.History) (string, string) {
	for _, h := range history {
		switch strings.ToLower(filepath.Ext(h.Path)) {
		case extExe, extMsi:
		default:
			continue
		}
		if !filepath.IsAbs(h.Path) || len(filepath.VolumeName(h.Path)) != drivePrefixLength {
			continue
		}
		info, err := os.Lstat(h.Path)
		if err == nil && info.Mode().IsRegular() && (h.Size == emptyBytes || h.Size == info.Size()) {
			return h.Path, fmt.Sprintf(iconCacheKeyFormat, h.TaskID, h.FinalSHA256, info.Size(), info.ModTime().UnixNano())
		}
	}
	return emptyString, emptyString
}

var (
	kernel       = windows.NewLazySystemDLL(kernelDLL)
	findResource = kernel.NewProc(procFindResourceW)
	enumNames    = kernel.NewProc(procEnumResourceNamesW)
	// Names can be strings or integer IDs and are only valid in the callback.
	firstGroup = windows.NewCallback(func(module, typ, name uintptr, found *windows.Handle) uintptr {
		h, _, callErr := findResource.Call(module, name, typ)
		if h == nullHandle {
			slog.Debug(textFindIconResource, fieldError, callErr)
			return nullHandle
		}
		*found = windows.Handle(h)
		return nullHandle
	})
)

func packageIcon(file string) []byte {
	if strings.EqualFold(filepath.Ext(file), extMsi) {
		return installerIcon(file)
	}
	// Map as data only. Never run the downloaded executable or its imports.
	mod, err := windows.LoadLibraryEx(file, nullHandle, windows.LOAD_LIBRARY_AS_DATAFILE_EXCLUSIVE)
	if err != nil {
		return nil
	}
	defer func() {
		if err := windows.FreeLibrary(mod); err != nil {
			slog.Warn(textReleaseIconModule, fieldError, err)
		}
	}()
	var group windows.Handle
	ok, _, enumErr := enumNames.Call(uintptr(mod), uintptr(windows.RT_GROUP_ICON), firstGroup, uintptr(unsafe.Pointer(&group)))
	if ok == winFailure && group == noResourceGroup {
		slog.Debug(textEnumerateIconResources, fieldError, enumErr)
	}
	if group == noResourceGroup {
		return nil
	}
	data, err := windows.LoadResourceData(mod, group)
	if err != nil {
		return nil
	}
	return iconFrames(data, func(id uint16) []byte {
		h, err := windows.FindResource(mod, windows.ResourceID(id), windows.RT_ICON)
		if err != nil {
			return nil
		}
		frame, err := windows.LoadResourceData(mod, h)
		if err != nil {
			return nil
		}
		return frame
	})
}

var (
	msi          = windows.NewLazySystemDLL(installerDLL)
	openDatabase = msi.NewProc(procMsiOpenDatabaseW)
	openView     = msi.NewProc(procMsiDatabaseOpenViewW)
	executeView  = msi.NewProc(procMsiViewExecute)
	fetchRecord  = msi.NewProc(procMsiViewFetch)
	readStream   = msi.NewProc(procMsiRecordReadStream)
	closeMSI     = msi.NewProc(procMsiCloseHandle)
)

// Installer APIs return a status code directly. LastError alone cannot indicate failure.
func installerFailed(status uintptr, _ uintptr, lastErr error) bool {
	if status == winSuccess {
		return false
	}
	slog.Debug(textWindowsInstallerIconQueryFailed, fieldStatus, status, fieldLastError, lastErr)
	return true
}

func closeInstaller(handle uint32) {
	if installerFailed(closeMSI.Call(uintptr(handle))) {
		slog.Warn(textReleaseInstallerHandleFailed)
	}
}

// Query the product's Add/Remove Programs icon without opening an install
// session. Windows Installer handles must be closed on the creating thread.
func installerIcon(file string) []byte {
	name, err := windows.UTF16PtrFromString(file)
	if err != nil || openDatabase.Find() != nil {
		return nil
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var db, view, row uint32
	if installerFailed(openDatabase.Call(uintptr(unsafe.Pointer(name)), nullHandle, uintptr(unsafe.Pointer(&db)))) {
		return nil
	}
	defer closeInstaller(db)
	query, err := windows.UTF16PtrFromString(msiIconQuery)
	if err != nil {
		return nil
	}
	if installerFailed(openView.Call(uintptr(db), uintptr(unsafe.Pointer(query)), uintptr(unsafe.Pointer(&view)))) {
		return nil
	}
	defer closeInstaller(view)
	if installerFailed(executeView.Call(uintptr(view), nullHandle)) {
		return nil
	}
	if installerFailed(fetchRecord.Call(uintptr(view), uintptr(unsafe.Pointer(&row)))) {
		return nil
	}
	defer closeInstaller(row)
	var size uint32
	if installerFailed(readStream.Call(uintptr(row), iconColumn, nullHandle, uintptr(unsafe.Pointer(&size)))) || size == emptyBytes || size > maxIconBytes {
		return nil
	}
	data := make([]byte, size)
	if installerFailed(readStream.Call(uintptr(row), iconColumn, uintptr(unsafe.Pointer(&data[firstIndex])), uintptr(unsafe.Pointer(&size)))) || int(size) != len(data) {
		return nil
	}
	return iconFrames(data, nil)
}

const (
	drivePrefixLength = 2
	emptyBytes        = 0
	iconColumn        = 1
	noResourceGroup   = 0
	nullHandle        = 0
	winFailure        = 0
	winSuccess        = 0
)
