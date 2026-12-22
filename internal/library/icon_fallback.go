package library

import (
	"encoding/json"
	"path"
	"slices"
	"strings"
)

const (
	tauriConfig    = "src-tauri/tauri.conf.json"
	electronConfig = "package.json"
)

// Try fixed repository paths in order. Never walk the repository tree.
func (rec *iconRecord) startFallback(language string) {
	rec.Probed = language != emptyString
	var paths []string
	switch language {
	case emptyString:
	case textRust:
		paths = []string{pathSrcTauriIconsIconPng, tauriConfig}
	case textJavaScript, textTypeScript:
		paths = []string{pathBuildIconIco, electronConfig, pathTouchIcon, pathWebAppIcon, pathWebFavicon}
	default:
		paths = []string{pathAssetsIconPng}
	}
	rec.Fallback = slices.DeleteFunc(paths, func(p string) bool { return p == rec.Path })
	rec.advance()
}

func (rec *iconRecord) advance() {
	rec.Image = iconValidators{}
	rec.Path = emptyString
	rec.PendingImage = len(rec.Fallback) != emptyCount
	if rec.PendingImage {
		rec.Path, rec.Fallback = rec.Fallback[firstIndex], rec.Fallback[secondIndex:]
	}
}

func (rec *iconRecord) configuredIcon(data []byte) string {
	if len(data) > maxReadmeBytes {
		return emptyString
	}
	var candidates []string
	var previous string
	if rec.Path == tauriConfig {
		type bundle struct{ Icon []string }
		var conf struct {
			Bundle bundle
			Tauri  struct{ Bundle bundle }
		}
		if json.Unmarshal(data, &conf) != nil {
			return emptyString
		}
		candidates = append(conf.Bundle.Icon, conf.Tauri.Bundle.Icon...)
		previous = pathSrcTauriIconsIconPng
	} else {
		var conf struct {
			Build struct {
				Icon string
				Win  struct{ Icon string }
			}
		}
		if json.Unmarshal(data, &conf) != nil {
			return emptyString
		}
		candidates = []string{conf.Build.Win.Icon, conf.Build.Icon}
		previous = pathBuildIconIco
	}
	var first string
	for _, name := range candidates {
		if strings.HasPrefix(name, slash) || strings.ContainsAny(name, unsafeHostChars) {
			continue
		}
		p := iconPath(rec.Repo, rec.Ref, name)
		if p == emptyString {
			continue
		}
		p = path.Join(path.Dir(rec.Path), p)
		if p == previous {
			continue
		}
		if first == emptyString {
			first = p
		}
		if rec.Path == electronConfig || strings.Contains(path.Base(p), iconSizeText) {
			return p
		}
	}
	return first
}
