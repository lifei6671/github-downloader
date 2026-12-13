package assetmatch

import (
	"net/url"
	"path"
	"regexp"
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
	hints := noteHints(r.Body, names, rows)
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
	}
	aliases := installerAliases(rows, tag)
	inferMacPair(rows, tag, hints)
	for alias, primary := range aliases {
		rows[alias].Arch, rows[alias].Inferred = rows[primary].Arch, rows[primary].Inferred
	}
	var windowsInstallers []int
	for i := range rows {
		m := &rows[i]
		if !m.Program() || m.AliasOf != "" || m.Preview && !wantsPreview {
			continue
		}
		if m.System == systemWindows && (m.Kind == Installer || m.Kind == Offline) {
			windowsInstallers = append(windowsInstallers, i)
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
	// A single unmarked Windows setup is useful, but not an architecture match.
	if best < 0 && os == systemWindows && len(windowsInstallers) == 1 {
		i := windowsInstallers[0]
		m := &rows[i]
		h := hints[i]
		m.Candidate = m.Arch == "" && !m.CLI && strings.EqualFold(path.Ext(m.Name), extExe) && h.cpu == "" && (h.os == "" || h.os == systemWindows)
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
		if m.Recommended || m.Candidate {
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

// Group only identical installer payloads with compatible labels. The UI
// keeps a separate download action for each original asset.
func installerAliases(rows []Match, tag string) map[int]int {
	type key struct {
		digest, ext, system, arch, locale string
		size                              int64
		kind                              Kind
		preview                           bool
	}
	groups := map[key][]int{}
	for i, m := range rows {
		if m.Kind != Installer && m.Kind != Offline {
			continue
		}
		digest := m.SHA256()
		if digest == "" {
			continue
		}
		k := key{digest, strings.ToLower(path.Ext(m.Name)), m.System, m.Arch, m.Locale, m.Size, m.Kind, m.Preview}
		groups[k] = append(groups[k], i)
	}
	aliases := map[int]int{}
	for _, ids := range groups {
		if len(ids) < 2 {
			continue
		}
		primary := ids[0]
		for _, i := range ids[1:] {
			if tag != "" && hasTag(rows[i].Name, tag) && !hasTag(rows[primary].Name, tag) {
				primary = i
			}
		}
		for _, i := range ids {
			if i != primary {
				aliases[i] = primary
				rows[i].AliasOf = rows[primary].Name
			}
		}
	}
	return aliases
}

// Only a matching, versioned pair with distinct payloads supports this
// inference. An unmarked DMG alone may be Intel or universal.
func inferMacPair(rows []Match, tag string, hints map[int]platform) {
	if tag == "" {
		return
	}
	var pair []int
	for i, m := range rows {
		// Offline and portable builds also count, but debug images do not.
		if m.System != systemDarwin || !m.Program() || !strings.EqualFold(path.Ext(m.Name), extDmg) {
			continue
		}
		// An alias shares the payload, so its notes can contradict the pair.
		h := hints[i]
		if h.os != "" && h.os != systemDarwin || h.cpu != "" && h.cpu != m.Arch {
			return
		}
		if m.AliasOf != "" {
			continue
		}
		if !hasTag(m.Name, tag) {
			return
		}
		pair = append(pair, i)
	}
	if len(pair) != 2 {
		return
	}
	a, b := pair[0], pair[1]
	if rows[a].Arch != "" {
		a, b = b, a
	}
	plain, intel := &rows[a], rows[b]
	if plain.Arch != "" || intel.Arch != archAmd64 || plain.SHA256() == "" || intel.SHA256() == "" || plain.SHA256() == intel.SHA256() {
		return
	}
	words := tokens(intel.Name)
	if i := slices.Index(words, "intel"); i > 0 && slices.Equal(slices.Delete(words, i, i+1), tokens(plain.Name)) {
		plain.Arch, plain.Inferred = archArm64, true
	}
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
	// Check the complete tag at each boundary. A hyphen can also be part
	// of a release version, as in v1.2.3-beta.1.
	const separators = "-_ "
	stem := noExtension(strings.ToLower(name))
	for stem != "" {
		rest, ok := strings.CutPrefix(strings.TrimPrefix(stem, versionPrefix), tag)
		if ok && (rest == "" || strings.ContainsRune(separators, rune(rest[0]))) {
			return true
		}
		i := strings.IndexAny(stem, separators)
		if i < 0 {
			break
		}
		stem = stem[i+1:]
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

// Only the destination is captured. A closing parenthesis inside a quoted
// title must not expose the rest of the title as visible release notes.
const (
	noteDestination = `<?((?:[^\s()<>]|\([^()]*\))+)>?`
	noteTitle       = `(?:"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|\((?:[^()\\]|\\.)*\))`
	noteBareURL     = `https?://(?:[^\s<>()\]|]|\([^()]*\))+`
)

var noteLink = regexp.MustCompile(`(?i)\]\(\s*` + noteDestination + `(?:\s+` + noteTitle + `)?\s*\)|` + noteBareURL)

func noteAttachment(line string, names map[string]int) (int, string) {
	match := -1
	ambiguous := false
	identify := func(name string) bool {
		i, ok := names[name]
		if ok {
			if match >= 0 && match != i {
				ambiguous = true
			}
			match = i
		}
		return ok
	}
	var text strings.Builder
	start := 0
	for _, link := range noteLink.FindAllStringSubmatchIndex(line, -1) {
		text.WriteString(line[start:link[0]])
		text.WriteByte(' ')
		target := line[link[0]:link[1]]
		if link[2] >= 0 {
			target = line[link[2]:link[3]]
		}
		if u, err := url.Parse(target); err == nil && !strings.HasSuffix(u.Path, "/") {
			identify(path.Base(u.Path))
		}
		start = link[1]
	}
	if start > 0 {
		text.WriteString(line[start:])
		line = text.String()
	}
	words := strings.FieldsFunc(line, func(c rune) bool { return strings.ContainsRune(tokenDelimiters, c) })
	for j, word := range words {
		if identify(word) {
			words[j] = ""
		}
	}
	if ambiguous || match < 0 {
		return -1, ""
	}
	return match, strings.Join(words, " ")
}

// Accept only a line explicitly naming one attachment (e.g. a Markdown
// table row or link). Never use link destinations as download addresses.
func noteHints(body string, names map[string]int, rows []Match) map[int]platform {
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
		match, label := noteAttachment(line, names)
		if match < 0 {
			continue
		}
		p := hints[match]
		p.add(detectAsset(tokens(label), rows[match].System))
		hints[match] = p
	}
	return hints
}
