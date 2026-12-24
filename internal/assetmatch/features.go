// Adapted from aquaproj/aqua pkg/asset (os.go, arch.go, generate.go).
// Copyright (c) 2021 Shunsuke Suzuki. MIT, see resources/licenses/aqua-LICENSE.
package assetmatch

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Conditions are conjunctive. Pattern is a literal filename with an optional
// {version} slot. Neither Pattern nor Template is executed as Go code.
type Conditions struct {
	OS      string `json:"os,omitempty"`
	Arch    string `json:"arch,omitempty"`
	Build   string `json:"build,omitempty"`
	Pattern string `json:"pattern,omitempty"`
}

type Features struct {
	Conditions
	Format, Version, Template string
	Keywords                  []string
}

type alias struct{ spelling, value string }

// Long spellings precede their components. Unlike device ranking we cannot
// assume amd64 for an unknown CPU, or treat a bare arm as arm64.
var platforms = []alias{
	{tokenAppleDarwin, systemDarwin}, {tokenUnknownLinuxGNU, systemLinux}, {tokenUnknownLinuxMusl, systemLinux},
	{tokenUnknownLinux, systemLinux}, {tokenLinuxGNU, systemLinux}, {tokenPCWindowsMSVC, systemWindows},
	{tokenPCWindowsGNU, systemWindows}, {tokenPCWindows, systemWindows}, {systemDarwin, systemDarwin},
	{systemAndroid, systemAndroid}, {systemLinux, systemLinux}, {systemWindows, systemWindows}, {tokenApple, systemDarwin},
	{tokenMacosx, systemDarwin}, {tokenOsx, systemDarwin}, {tokenMacos, systemDarwin}, {tokenMac, systemDarwin},
	{tokenWin64, systemWindows}, {tokenWin32, systemWindows}, {tokenWin, systemWindows}, {systemFreebsd, systemFreebsd},
	{systemOpenbsd, systemOpenbsd}, {systemIos, systemIos}, {tokenLinux64, systemLinux}, {tokenLinux32, systemLinux},
}
var architectures = []alias{
	{tokenArm64V8a, archArm64}, {tokenArm64v8, archArm64}, {tokenArmDash64, archArm64}, {tokenArmeabiV7a, tokenArmv7},
	{tokenArmeabiV7aAlt, tokenArmv7}, {tokenArm32v7, tokenArmv7}, {archAmd64, archAmd64}, {archArm64, archArm64}, {tokenX86Underscore64, archAmd64},
	{tokenX86Dash64, archAmd64}, {tokenX64, archAmd64}, {tokenAarch64, archArm64}, {tokenArmv7, tokenArmv7},
	{tokenArmv7l, tokenArmv7}, {tokenArmhf, tokenArmv7}, {archArm, archArm}, {tokenArmel, tokenArmel},
	{tokenI386, arch386}, {tokenI686, arch386}, {arch386, arch386}, {tokenX86, arch386}, {tokenIA32, arch386},
	{archUniversal, archUniversal}, {archRiscv64, archRiscv64}, {tokenPPC64LE, tokenPPC64LE},
	{tokenS390X, tokenS390X}, {token64bit, archAmd64}, {token64DashBit, archAmd64}, {token32bit, arch386}, {token32DashBit, arch386},
}
var builds = []alias{
	{tokenDebug, tokenDebug}, {tokenSymbols, tokenSymbols}, {tokenRelease, tokenRelease}, {tokenPortable, tokenPortable},
	{tokenSetup, tokenInstaller}, {tokenInstaller, tokenInstaller}, {tokenMusl, tokenMusl}, {tokenGNU, tokenGNU}, {tokenMsvc, tokenMsvc},
	{tokenStatic, tokenStatic}, {tokenNightly, tokenNightly}, {tokenBeta, tokenBeta}, {tokenFoss, tokenFoss},
}

func canonical(value string, aliases []alias) string {
	for _, a := range aliases {
		if a.spelling == value {
			return a.value
		}
	}
	return emptyString
}

func (c *Conditions) normalize() bool {
	c.Pattern = strings.ToLower(strings.TrimSpace(c.Pattern))
	if utf8.RuneCountInString(c.Pattern) > MaxWordLength {
		return false
	}
	return true
}

func separator(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }
func partIndex(s, part string) int {
	for start := firstIndex; part != emptyString && start < len(s); {
		n := strings.Index(s[start:], part)
		if n < firstIndex {
			break
		}
		i := start + n
		left, _ := utf8.DecodeLastRuneInString(s[:i])
		right, _ := utf8.DecodeRuneInString(s[i+len(part):])
		if separator(left) && separator(right) {
			return i
		}
		start = i + indexStep
	}
	return missingIndex
}

func substitute(s, part, slot string) string {
	if i := partIndex(s, part); i >= firstIndex {
		return s[:i] + slot + s[i+len(part):]
	}
	return s
}

func identify(s string, aliases []alias, required string) alias {
	for _, a := range aliases {
		if (required == emptyString || required == a.value) && partIndex(s, a.spelling) >= firstIndex {
			return a
		}
	}
	return alias{value: required}
}

var dottedVersion = regexp.MustCompile(versionPattern)

func ParseFeatures(name, tag string) Features {
	name, tag = strings.ToLower(name), strings.ToLower(strings.TrimSpace(tag))
	f := Features{Format: Extension(name)}
	// A dotted version at the end of an extensionless binary isn't a format.
	if f.Format != emptyString && strings.Trim(f.Format, digits) == emptyString {
		f.Format = emptyString
	}
	stem := name
	if f.Format != emptyString {
		stem = strings.TrimSuffix(name, formatDot+f.Format)
	}
	versionSlot := taggedVersionSlot
	if partIndex(stem, tag) >= firstIndex {
		f.Version = tag
	} else if bare := strings.TrimPrefix(tag, versionPrefix); partIndex(stem, bare) >= firstIndex {
		f.Version = bare
		versionSlot = bareVersionSlot
	} else {
		for _, v := range dottedVersion.FindAllString(stem, allMatches) {
			if partIndex(stem, v) >= firstIndex {
				f.Version = v
				break
			}
		}
	}
	f.Pattern = substitute(name, f.Version, versionMarker)
	template := substitute(stem, f.Version, versionSlot)
	switch f.Format {
	case formatExe, formatMSI, formatMSIX, formatAppx:
		f.OS = systemWindows
	case formatDMG, formatPkg:
		f.OS = systemDarwin
	case formatAPK, formatAAB, formatAPKs, formatXAPK:
		f.OS = systemAndroid
	case formatDeb, formatRPM, tokenAppimage, formatFlatpak, formatSnap:
		f.OS = systemLinux
	case formatIPA:
		f.OS = systemIos
	}
	if strings.Contains(stem, innerExeSuffix) || strings.HasSuffix(stem, extExe) {
		f.OS = systemWindows
	}
	os := identify(template, platforms, f.OS)
	arch := identify(template, architectures, emptyString)
	build := identify(template, builds, emptyString)
	f.OS, f.Arch, f.Build = os.value, arch.value, build.value
	if f.Arch == emptyString {
		switch os.spelling {
		case tokenWin64, tokenLinux64:
			f.Arch = archAmd64
		case tokenWin32, tokenLinux32:
			f.Arch = arch386
		}
	}
	template = substitute(template, os.spelling, osPlaceholder)
	template = substitute(template, arch.spelling, archPlaceholder)
	f.Template = template
	if f.Format != emptyString {
		f.Template += formatPlaceholder
	}
	words := substitute(stem, f.Version, emptyString)
	for _, a := range []alias{os, arch, build} {
		words = substitute(words, a.spelling, space)
	}
	for _, w := range strings.FieldsFunc(words, separator) {
		if strings.Trim(w, digits) != emptyString && !slices.Contains(f.Keywords, w) {
			f.Keywords = append(f.Keywords, w)
		}
		if len(f.Keywords) == MaxWords {
			break
		}
	}
	return f
}

const (
	allMatches        = -1
	archPlaceholder   = "{{.Arch}}"
	digits            = "0123456789"
	formatAAB         = "aab"
	formatAPK         = "apk"
	formatAPKs        = "apks"
	formatAppx        = "appx"
	formatDMG         = "dmg"
	formatExe         = "exe"
	formatFlatpak     = "flatpak"
	formatIPA         = "ipa"
	formatMSI         = "msi"
	formatMSIX        = "msix"
	formatPkg         = "pkg"
	formatPlaceholder = ".{{.Format}}"
	formatSnap        = "snap"
	formatXAPK        = "xapk"
	formatZsync       = "zsync"
	formatDigest      = "digest"
	formatDdeb        = "ddeb"
	innerExeSuffix    = ".exe."
	osPlaceholder     = "{{.OS}}"

	token32DashBit        = "32-bit"
	token32bit            = "32bit"
	token64DashBit        = "64-bit"
	token64bit            = "64bit"
	tokenApple            = "apple"
	tokenAppleDarwin      = "apple-darwin"
	tokenArm32v7          = "arm32v7"
	tokenArm64v8          = "arm64v8"
	tokenArmDash64        = "arm-64"
	tokenArmeabiV7a       = "armeabi-v7a"
	tokenArmeabiV7aAlt    = "armeabi_v7a"
	tokenArmel            = "armel"
	tokenArmv7l           = "armv7l"
	tokenBeta             = "beta"
	tokenFoss             = "foss"
	tokenGNU              = "gnu"
	tokenIA32             = "ia32"
	tokenLinux32          = "linux32"
	tokenLinux64          = "linux64"
	tokenLinuxGNU         = "linux-gnu"
	tokenMusl             = "musl"
	tokenNightly          = "nightly"
	tokenPCWindows        = "pc-windows"
	tokenPCWindowsGNU     = "pc-windows-gnu"
	tokenPCWindowsMSVC    = "pc-windows-msvc"
	tokenPPC64LE          = "ppc64le"
	tokenRelease          = "release"
	tokenS390X            = "s390x"
	tokenStatic           = "static"
	tokenUnknownLinux     = "unknown-linux"
	tokenUnknownLinuxGNU  = "unknown-linux-gnu"
	tokenUnknownLinuxMusl = "unknown-linux-musl"
	versionPattern        = `v?[0-9]+(?:\.[0-9]+)+`
)
