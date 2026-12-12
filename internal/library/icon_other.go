//go:build !windows

package library

import "github.com/lifei6671/github-downloader/internal/store"

func iconFile([]store.History) (string, string) { return emptyString, emptyString }
func packageIcon(string) []byte                 { return nil }
