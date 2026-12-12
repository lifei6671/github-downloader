//go:build !windows

package ui

import "github.com/egoist/mygo"

func systemDownloads() (string, error) {
	return mygo.App.Path(mygo.PathDownloads)
}
