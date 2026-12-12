package assetmatch

import (
	"path"
	"slices"
	"strings"

	"github.com/lifei6671/github-downloader/internal/github"
)

// Rank keeps every original attachment. Only the highest scoring native
// program moves to the front. Prefer the release tag over a generic alias on ties.
func Rank(r github.Release, os, arch string) []Match {
	return RankForLanguage(r, os, arch, emptyString)
}

// RankForLanguage uses the UI preference only after matching the device.
// Stable releases can contain older beta builds alongside the final binaries.
func RankForLanguage(r github.Release, os, arch, language string) []Match {
	wantsPreview := IsPreview(r)
	repo := strings.ToLower(r.Repo)
	rows := make([]Match, len(r.Assets))
	names := make(map[string]int, len(rows))
	siblings := map[string]string{}
	variants := map[string][]int{}
	companions := map[string]string{}
	for i, a := range r.Assets {
		m := classify(a, repo)
		rows[i] = m
		names[a.Name] = i
		if m.Kind == Checksum {
			if base := companionOf(a.Name); base != emptyString {
				companions[base] = a.Name
			}
		}
		if m.Arch != emptyString {
			if key := windowsVariantKey(m); key != emptyString {
				variants[key] = append(variants[key], i)
			}
		}
		if m.Program() && m.System != emptyString {
			if key := family(m); key != emptyString {
				siblings[key] = merge(siblings[key], m.System)
			}
		}
	}
	hints := noteHints(r.Body, names)
	best, highest := -1, 0
	bestLocale := -1
	tag := strings.TrimPrefix(strings.ToLower(r.Tag), versionPrefix)
	for i := range rows {
		m := &rows[i]
		m.Companion = companions[m.Name]
		if !m.Program() && m.Kind != Delta {
			continue
		}
		hint := hints[i]
		// Never complete one missing dimension from a line that contradicts
		// the known one (for example "Linux ARM64" next to a Windows EXE).
		conflict := m.System != emptyString && hint.os != emptyString && m.System != hint.os || m.Arch != emptyString && hint.cpu != emptyString && m.Arch != hint.cpu
		if conflict {
			hint = platform{}
		}
		if m.System == emptyString {
			hint.os = merge(hint.os, siblings[family(*m)])
			m.System = hint.os
			m.Inferred = m.System != emptyString && m.System != systemOther
		}
		if m.Arch == emptyString {
			m.Arch = hint.cpu
			if m.Arch == emptyString && !conflict {
				peers := variants[windowsVariantKey(*m)]
				// A lone ARM64 sibling is evidence of an unmarked x64 default.
				// A matching digest instead indicates an alias of the ARM file.
				if len(peers) == 1 && rows[peers[0]].Arch == archArm64 {
					if digest := m.SHA256(); digest == emptyString || digest != rows[peers[0]].SHA256() {
						m.Arch = archAmd64
					}
				}
			}
			m.Inferred = m.Inferred || m.Arch != emptyString && m.Arch != systemOther
		}
		// Partial archives occasionally share a release with their complete
		// counterpart. Do not label every project named "app" as a component.
		if m.Kind == Archive && hasWhole(m.Name, names) {
			m.Kind = Component
			continue
		}
		if !m.Program() || m.Preview && !wantsPreview {
			continue
		}
		score := m.score(repo, os, arch)
		if score == 0 {
			continue
		}
		if tag != emptyString && hasTag(m.Name, tag) {
			score++
		}
		priority := localePriority(m.Locale, language)
		if wantsPreview && m.Preview {
			priority += 3
		}
		if priority > bestLocale || priority == bestLocale && score > highest {
			best, highest, bestLocale = i, score, priority
		}
	}
	// Follow the exact basename even for inferred platforms. No content is
	// fetched or used as trust evidence.
	for i, m := range rows {
		if m.Kind != Checksum && m.Kind != Signature {
			continue
		}
		if base := companionOf(m.Name); base != emptyString {
			if j, ok := names[base]; ok {
				rows[i].System, rows[i].Arch = rows[j].System, rows[j].Arch
			}
		}
	}
	for i := range rows {
		if rows[i].System == emptyString {
			rows[i].System = systemOther
		}
		if rows[i].Arch == emptyString {
			rows[i].Arch = systemOther
		}
	}
	if best >= 0 {
		rows[best].Recommended = true
	}
	// Keep all files available for manual selection, including preview builds.
	order := func(m Match) int {
		if m.Recommended {
			return 0
		}
		if m.Preview == wantsPreview {
			return 1
		}
		return 2
	}
	slices.SortStableFunc(rows, func(a, b Match) int { return order(a) - order(b) })
	return rows
}

func localePriority(locale, language string) int {
	if locale == emptyString {
		return 1
	}
	if language == languageChinese && (locale == tokenZh || locale == languageChinese || locale == tokenZhCN || locale == tokenZhSG) || language == languageEnglish && (locale == languageEnglish || strings.HasPrefix(locale, tokenEn)) {
		return 2
	}
	return 0
}

func (m Match) score(repo, os, arch string) int {
	if (os != systemWindows && os != systemLinux && os != systemDarwin) || (arch != archAmd64 && arch != archArm64) || m.System != os || m.Arch != arch {
		return 0
	}
	// A complete platform match is mandatory; bonuses cannot buy compatibility.
	const systemMatch, cpuMatch, standalone = 40, 30, 20
	score := systemMatch + cpuMatch + standalone
	if m.Inferred {
		score -= 10
	}
	switch m.Kind {
	case Installer:
		score += 15
	case Offline:
		score += 14
	case Portable:
		score += 10
	}
	if m.CLI {
		score -= 10
	}
	if repo != emptyString && strings.HasPrefix(strings.ToLower(m.Name), repo) {
		score += 10
	}
	if m.SHA256() != emptyString {
		score += 5
	}
	return score
}

func hasTag(name, tag string) bool {
	for _, part := range strings.FieldsFunc(strings.ToLower(noExtension(name)), func(r rune) bool { return r == '-' || r == '_' || r == ' ' }) {
		if strings.TrimPrefix(part, versionPrefix) == tag {
			return true
		}
	}
	return false
}

// Windows publishers sometimes ship an unqualified default alongside an
// explicitly named ARM64 build. Only compare like-for-like binaries. Preserve
// product, version, installer/portable markers and the outer extension.
func windowsVariantKey(m Match) string {
	if m.System != systemWindows || !m.Program() {
		return emptyString
	}
	switch strings.ToLower(path.Ext(m.Name)) {
	case extExe, extMsi, extMsix:
	default:
		return emptyString
	}
	words := tokens(m.Name)
	key := words[:0]
	for _, word := range words {
		p := detect([]string{word})
		if p.cpu != emptyString && p.os == emptyString {
			continue
		}
		key = append(key, word)
	}
	if len(key) < 2 {
		return emptyString
	}
	return strings.Join(key, slash)
}

func noExtension(name string) string {
	for _, ext := range []string{extTarGz, extTarXz, extTarZst, extTarBz2} {
		if strings.HasSuffix(name, ext) {
			return strings.TrimSuffix(name, ext)
		}
	}
	return strings.TrimSuffix(name, path.Ext(name))
}

func hasWhole(name string, names map[string]int) bool {
	base := noExtension(name)
	for _, suffix := range []string{tokenDashApp, tokenUnderscoreApp} {
		if prefix, ok := strings.CutSuffix(base, suffix); ok {
			_, exists := names[prefix+name[len(base):]]
			return exists
		}
	}
	return false
}

// A name, version and architecture must agree. Differing OS evidence
// prevents a portable ZIP inheriting an OS.
func family(m Match) string {
	if m.Arch != archAmd64 && m.Arch != archArm64 {
		return emptyString
	}
	var product []string
	version, named := false, false
	for _, w := range tokens(noExtension(strings.ToLower(m.Name))) {
		if m.Kind == Delta && (w == tokenDelta || w == tokenDiff || w == tokenPatch || w == tokenIncremental) {
			break
		}
		if p := detect([]string{w}); p.os != emptyString || p.cpu != emptyString {
			continue
		}
		switch w {
		case tokenInstaller, tokenSetup, tokenOffline, tokenPortable, tokenStandalone, tokenFull, tokenInstall:
			continue
		}
		n := strings.TrimPrefix(w, versionPrefix)
		if len(n) > 0 && n[0] >= '0' && n[0] <= '9' {
			version = true
		} else {
			named = true
		}
		product = append(product, w)
	}
	if !version || !named {
		return emptyString
	}
	return strings.Join(product, slash) + slash + m.Arch
}

// Accept only a line explicitly naming one attachment (e.g. a Markdown
// table row or link). Never use link destinations as download addresses.
func noteHints(body string, names map[string]int) map[int]platform {
	hints := map[int]platform{}
	var fence string
	for line := range strings.Lines(body) {
		line = strings.TrimSpace(line)
		if fence != emptyString {
			if strings.HasPrefix(line, fence) {
				fence = emptyString
			}
			continue
		}
		if strings.HasPrefix(line, backtickFence) || strings.HasPrefix(line, tildeFence) {
			fence = line[:3]
			continue
		}
		if strings.Contains(line, commentStart) {
			continue
		}
		match := -1
		for _, word := range strings.FieldsFunc(line, func(c rune) bool { return strings.ContainsRune(tokenDelimiters, c) }) {
			i, ok := names[word]
			if !ok {
				continue
			}
			if match >= 0 && match != i {
				match = -1
				break
			}
			match = i
		}
		if match < 0 {
			continue
		}
		p := hints[match]
		p.add(detect(tokens(line)))
		hints[match] = p
	}
	return hints
}
