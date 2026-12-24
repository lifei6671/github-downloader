// Package assetmatch ranks release files locally. It never changes asset
// identity, URLs or digests and never opens an attachment.
package assetmatch

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/lifei6671/github-downloader/internal/github"
)

type Kind string

const (
	Binary    Kind = "binary"
	Installer Kind = "installer"
	Offline   Kind = "offline"
	Portable  Kind = "portable"
	Archive   Kind = "archive"
	Delta     Kind = "delta"
	Component Kind = "component"
	Container Kind = "container"
	Debug     Kind = "debug"
	Source    Kind = "source"
	Checksum  Kind = "checksum"
	Signature Kind = "signature"
	Script    Kind = "script"
	Metadata  Kind = "metadata"
	Other     Kind = "other_file"
)

type Match struct {
	github.Asset
	System, Arch, Locale       string
	Preview                    bool
	Kind                       Kind
	CLI, Inferred, Recommended bool
	MacUniversal               bool
	Candidate                  bool
	AliasOf                    string
	LinuxFormat                string
	// Companion is a separately downloadable file, never a verified digest.
	Companion string
}

func (m Match) Program() bool {
	switch m.Kind {
	case Binary, Installer, Offline, Portable, Archive:
		return true
	}
	return false
}

// DisplayTarget preserves the exact target even for systems grouped as "other"
// by desktop ranking. These extra spellings do not change subscription rules.
func DisplayTarget(a github.Asset, tag, repo string) (os, arch string, auxiliary bool) {
	m := classify(a, strings.ToLower(repo))
	switch m.Kind {
	case Checksum, Signature, Metadata, Source, Script, Delta:
		return emptyString, emptyString, true
	case Debug:
		return emptyString, emptyString, true
	}
	f := ParseFeatures(a.Name, tag)
	if f.Format == formatZsync || f.Format == formatDigest || f.Format == formatDdeb ||
		slices.Contains(f.Keywords, tokenDsyms) || slices.Contains(f.Keywords, tokenPdbs) {
		return emptyString, emptyString, true
	}
	os, arch = f.OS, f.Arch
	if f.Format == formatAPK {
		os = m.System
	}
	if slices.Contains(f.Keywords, tokenAndroidEABI) {
		os = systemAndroid
	}
	if os == emptyString && m.System != systemOther {
		os = m.System
	}
	if arch == emptyString && m.Arch != systemOther {
		arch = m.Arch
	}
	for _, word := range f.Keywords {
		if os == emptyString {
			switch word {
			case systemNetbsd, systemSolaris, systemAIX, systemPlan9, systemIllumos, systemEmscripten:
				os = word
			case tokenSunos:
				os = systemSolaris
			}
		}
		if arch == emptyString {
			switch word {
			case tokenArmv5, tokenArmv6, archLoong64, archMips, archMipsle, archMips64, archMips64le,
				archMipsel, archMips64el, archMipsr6, archMipsr6el, archMips64r6, archMips64r6el,
				archPowerPC, archPPC64, archPPC64el, archWasm:
				arch = word
			case tokenRISCV64GC:
				arch = archRiscv64
			case tokenUniversal2:
				arch = archUniversal
			}
		}
	}
	if arch == emptyString && os == systemDarwin && partIndex(strings.ToLower(a.Name), tokenMacOSApple) >= firstIndex {
		arch = archArm64
	}
	return os, arch, false
}

type platform struct{ os, cpu string }

// Contradictory evidence is sticky. A later token must not silently win.
func merge(a, b string) string {
	if a == emptyString {
		return b
	}
	if b == emptyString || a == b {
		return a
	}
	return systemOther
}
func (p *platform) add(q platform) {
	p.os = merge(p.os, q.os)
	p.cpu = merge(p.cpu, q.cpu)
}

// Normalize compound CPU names before splitting filenames at punctuation.
var normalize = strings.NewReplacer(
	tokenX86Underscore64, archAmd64, tokenX86Dash64, archAmd64, tokenX8632, tokenX86,
	tokenAarch64, archArm64, tokenArm64V8a, archArm64, tokenArmDash64, archArm64,
	tokenArmeabiV7a, tokenArmv7, tokenArmeabiV7aAlt, tokenArmv7,
	tokenMacOsX, tokenMacos, tokenAppleSilicon, archArm64,
)

func tokens(s string) []string {
	return strings.FieldsFunc(normalize.Replace(strings.ToLower(s)), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func detect(words []string) platform {
	var p platform
	for _, word := range words {
		var q platform
		switch word {
		case systemWindows, tokenWin, tokenWin32, tokenWinnt, tokenMingw, tokenMingw32, tokenMsvc:
			q.os = systemWindows
		case tokenWin64, tokenMingw64, tokenWinx64:
			q = platform{systemWindows, archAmd64}
		case tokenWinarm64:
			q = platform{systemWindows, archArm64}
		case systemDarwin, tokenMac, tokenMacos, tokenMacosx, tokenOsx:
			q.os = systemDarwin
		case systemLinux, tokenUbuntu, tokenDebian, tokenFedora, tokenAppimage:
			q.os = systemLinux
		case systemAndroid, systemIos:
			q.os = word
		case systemFreebsd, systemOpenbsd, systemNetbsd, tokenSunos, systemSolaris, tokenOpenwrt, archWasm:
			q.os = systemOther
		case archAmd64, tokenX64, tokenX8664:
			q.cpu = archAmd64
		case archArm64, tokenArm64e, tokenArm64v8:
			q.cpu = archArm64
		case arch386, tokenI386, tokenI486, tokenI586, tokenI686, tokenX86, tokenIA32:
			q.cpu = arch386
		case tokenArmv7, tokenArmv7l, tokenArmhf, tokenArm32v7:
			q.cpu = tokenArmv7
		case archUniversal, tokenUniversal2:
			q.cpu = archUniversal
		case archArm, tokenArmv6, archRiscv64, tokenNoarch:
			q.cpu = systemOther
		}
		p.add(q)
	}
	return p
}

func detectAsset(words []string, system string) platform {
	p := detect(words)
	if slices.Contains(words, tokenAndroidEABI) {
		p.os = systemAndroid
	}
	if (system == systemDarwin || p.os == systemDarwin) && slices.Contains(words, tokenIntel) {
		p.cpu = merge(p.cpu, archAmd64)
	}
	// A .dmg or .pkg extension can be the only macOS marker.
	if p.cpu == archUniversal && merge(p.os, system) != systemDarwin {
		p.cpu = systemOther
	}
	return p
}

var sidecars = []string{extSha256, extSha512, extSha256sum, extSha512sum, extSha1, extMd5, extSig, extAsc, extMinisig, extSign, extSha256Txt, extSha512Txt}

func companionOf(name string) string {
	lower := strings.ToLower(name)
	for _, ext := range sidecars {
		if strings.HasSuffix(lower, ext) {
			return name[:len(name)-len(ext)]
		}
	}
	return emptyString
}

var aptIndex = regexp.MustCompile(aptMetadataPattern)

// The outermost suffix wins: foo-setup.exe.sha256 is a checksum,
// even when the rest of its name describes a native installer.
func fileType(name string) (Kind, string) {
	switch {
	case aptIndex.MatchString(name), strings.HasPrefix(name, rpmPrefix) && strings.HasSuffix(name, xmlGzipSuffix),
		strings.HasPrefix(name, archPrefix) && strings.HasSuffix(name, databaseSuffix):
		return Metadata, systemLinux
	case strings.HasSuffix(name, xmlGzipSuffix):
		return Metadata, emptyString
	case strings.HasSuffix(name, zstdPackageSuffix), strings.HasSuffix(name, xzPackageSuffix):
		return Installer, systemLinux
	}
	switch path.Ext(name) {
	case extAsc, extSig, extSign, extMinisig, extSigstore, gpgSuffix:
		return Signature, emptyString
	case extSha256, extSha512, extSha256sum, extSha512sum, extSha1, extMd5:
		return Checksum, emptyString
	case extPs1, extSh, extBat, extCmd, extBash, extZsh, extFish, extPy:
		return Script, emptyString
	case extJson, extXml, extYml, extYaml, extBlockmap, extToml, extIni:
		return Metadata, emptyString
	case extPdb, extDebug, extDsym:
		return Debug, emptyString
	case extExe:
		return Binary, systemWindows
	case extMsi, extMsix, extMsixbundle, extAppx:
		return Installer, systemWindows
	case extDmg, extPkg:
		return Installer, systemDarwin
	case extDeb, extRpm, extAppimage:
		return Installer, systemLinux
	case extApk, formatDot + formatAPKs, formatDot + formatXAPK:
		return Installer, systemAndroid
	case extAab:
		return Archive, systemAndroid
	case extIpa:
		return Installer, systemIos
	case extZip, ext7z, extRar, extTar, extTgz, extGz, extXz, extBz2, extZst, extTxz:
		return Archive, emptyString
	case extPatch, extDiff, extDelta:
		return Delta, emptyString
	case extDll, extSo, extDylib:
		return Component, emptyString
	case emptyString:
		return Binary, emptyString
	}
	// A version embedded in an extensionless binary can contain dots.
	if versionedBinarySuffix(path.Ext(name)) {
		return Binary, emptyString
	}
	return Other, emptyString
}

func versionedBinarySuffix(ext string) bool {
	return len(ext) > singleItem && ext[secondIndex] >= firstDigit && ext[secondIndex] <= lastDigit && strings.ContainsAny(ext, wordSeparators)
}

// Match channel markers as separate qualifiers, including rc1 and beta2.
// A product name such as "betamax" must not opt a stable release into previews.
var previewMarker = regexp.MustCompile(previewMarkerPattern)

func preview(words []string) bool {
	for _, word := range words {
		if previewMarker.MatchString(word) {
			return true
		}
	}
	return false
}

func IsPreview(r github.Release) bool {
	return r.Prerelease || preview(tokens(r.Tag))
}

// Recognize language qualifiers, not arbitrary two-letter product tokens.
// Keep regional identifiers visible even when the UI only matches the language.
func packageLocale(words []string) string {
	for i, w := range words {
		switch w {
		case tokenZh, languageEnglish, tokenJa, tokenKo, tokenFr, tokenDe, tokenEs, tokenPt, tokenRu, tokenIt, tokenNl, tokenPl, tokenTr, tokenUk, tokenAr, tokenVi, tokenTh, tokenId, tokenSv, tokenFi, tokenCs, tokenHu:
			if i+indexStep < len(words) {
				suffix := words[i+indexStep]
				switch suffix {
				case tokenHans, tokenHant:
					if w == tokenZh {
						return tokenZhH + suffix[secondIndex:]
					}
				default:
					if len(suffix) == languageCodeLength && suffix[firstIndex] >= firstLowercase && suffix[firstIndex] <= lastLowercase && suffix[secondIndex] >= firstLowercase && suffix[secondIndex] <= lastLowercase {
						return w + hyphen + strings.ToUpper(suffix)
					}
				}
			}
			return w
		}
	}
	return emptyString
}

func classify(a github.Asset, repo string) Match {
	name := strings.ToLower(a.Name)
	kind, os := fileType(name)
	// A repository such as docker, kernel or winshun is a product name.
	// Only interpret separate qualifier tokens after its exact prefix.
	stem := name
	if repo != emptyString && strings.HasPrefix(name, repo) && len(name) > len(repo) && strings.ContainsRune(filenameSeparators, rune(name[len(repo)])) {
		stem = name[len(repo):]
	}
	words := tokens(stem)
	p := detectAsset(words, os)
	// Alpine and OpenWrt also distribute .apk packages. An explicit
	// distribution target takes precedence over the Android default.
	if path.Ext(name) == extApk {
		switch {
		case slices.Contains(words, tokenOpenwrt):
			os = systemOther
		case slices.Contains(words, tokenAlpine), p.os == systemLinux:
			os = systemLinux
		}
	}
	m := Match{Asset: a, Kind: kind, System: merge(p.os, os), Arch: p.cpu, Preview: preview(words), Locale: packageLocale(words)}
	// A debug APK or IPA is still an application, not a symbol archive.
	if os == systemAndroid || os == systemIos {
		return m
	}
	if kind == Installer && m.System == systemLinux {
		switch path.Ext(name) {
		case extDeb:
			m.LinuxFormat = formatDeb
		case extRpm:
			m.LinuxFormat = formatRPM
		case extAppimage:
			m.LinuxFormat = tokenAppimage
		case extZst, extXz:
			m.LinuxFormat = tokenArchLinux
		}
	}
	if name == tokenPkgbuild || name == tokenDockerfile || name == tokenMakefile {
		m.Kind = Script
		return m
	}
	if kind == Checksum || kind == Signature || kind == Script || kind == Metadata || kind == Debug {
		return m
	}
	var setup, offline, portable bool
	for _, word := range words {
		switch word {
		case tokenSha256, tokenSha512, tokenSha256sum, tokenSha256sums, tokenSha512sums, tokenChecksum, tokenChecksums, tokenShasums, tokenMd5sums, tokenHashes:
			m.Kind = Checksum
			return m
		case tokenSignature, tokenSignatures:
			m.Kind = Signature
			return m
		case tokenSource, tokenSources, tokenSrc:
			m.Kind = Source
			return m
		case tokenDebug, tokenSymbols, tokenPdb, tokenDsym, tokenDebuginfo:
			m.Kind = Debug
			return m
		case tokenDelta, tokenPatch, tokenDiff, tokenIncremental, tokenHotfix:
			m.Kind = Delta
			return m
		case tokenDocker, tokenOci, tokenContainer:
			m.Kind = Container
			return m
		case tokenKernel, tokenComponents, tokenComponent, tokenPlugin, tokenPlugins, tokenOcr, tokenGeo, tokenGeodata, tokenAddon, tokenAddons, tokenModels, tokenWeights, tokenExtension, tokenExtensions, tokenSdk, tokenRuntime, tokenDriver:
			m.Kind = Component
			return m
		case tokenCli, tokenTerminal, tokenConsole, tokenHeadless:
			m.CLI = true
		case tokenSetup, tokenInstaller, tokenInstall:
			setup = true
		case tokenOffline, tokenFull:
			offline = true
		case tokenPortable, tokenStandalone:
			portable = true
		}
	}
	if m.Program() {
		switch {
		case portable:
			m.Kind = Portable
		case offline && (setup || kind == Installer || kind == Binary):
			m.Kind = Offline
		case setup:
			m.Kind = Installer
		}
	}
	return m
}

const (
	aptMetadataPattern = `^apt-(inrelease|release|packages(-[a-z0-9_]+)?)(\.(gz|xz|bz2|zst))?$`
	archPrefix         = "arch-"
	databaseSuffix     = ".db"

	firstLowercase     = 'a'
	formatDeb          = "deb"
	formatRPM          = "rpm"
	gpgSuffix          = ".gpg"
	languageCodeLength = 2

	lastLowercase  = 'z'
	rpmPrefix      = "rpm-"
	tokenArchLinux = "archlinux"
	tokenAlpine    = "alpine"

	xmlGzipSuffix     = ".xml.gz"
	xzPackageSuffix   = ".pkg.tar.xz"
	zstdPackageSuffix = ".pkg.tar.zst"
)
