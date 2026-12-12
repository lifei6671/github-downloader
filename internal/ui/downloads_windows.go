package ui

import "golang.org/x/sys/windows"

// The known folder follows Explorer's Location setting, including redirected drives.
func systemDownloads() (string, error) {
	return windows.KnownFolderPath(windows.FOLDERID_Downloads, windows.KF_FLAG_DONT_VERIFY)
}
