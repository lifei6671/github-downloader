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

const (
	pathSiteFavicon   = "site/public/favicon.svg"
	pathTauriSized    = "src-tauri/icons/128x128.png"
	pathBuildPNG      = "build/icon.png"
	pathBuildSized    = "build/icons/256x256.png"
	pathResourcePNG   = "resources/icon.png"
	pathResourceSized = "resources/icons/256x256.png"
	pathFlutterICO    = "windows/runner/resources/app_icon.ico"
	pathFlutterPNG    = "assets/images/icon.png"
	pathWailsPNG      = "build/appicon.png"
	pathFynePNG       = "Icon.png"
	pathFastlanePNG   = "fastlane/metadata/android/en-US/images/icon.png"
	languageDart      = "Dart"
	languageGo        = "Go"
	languageKotlin    = "Kotlin"
	languageVue       = "Vue"
)

// Publisher-only probes. Prefer reviewed paths and packaged desktop artwork
// over README branding. Keep the list finite and never enumerate upstream trees.
func desktopIconPaths(hint, language string) []string {
	paths := []string{hint}
	switch language {
	case emptyString:
		return paths
	case textRust:
		return append(paths, pathTauriSized, pathSrcTauriIconsIconPng, tauriConfig, pathAssetsIconPng)
	case textJavaScript, textTypeScript, languageVue:
		return append(paths, pathBuildIconIco, electronConfig, pathBuildPNG, pathBuildSized, pathResourcePNG, pathResourceSized, pathTauriSized, pathSrcTauriIconsIconPng)
	case languageDart:
		return append(paths, pathFlutterICO, pathFlutterPNG, pathAssetsIconPng)
	case languageGo:
		return append(paths, pathWailsPNG, pathFynePNG, pathBuildSized, pathAssetsIconPng)
	case languageKotlin:
		return append(paths, pathFastlanePNG, pathResourcePNG)
	default:
		return append(paths, pathResourcePNG, pathAssetsIconPng)
	}
}
