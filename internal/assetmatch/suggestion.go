package assetmatch

import (
	"slices"
	"strings"
	"unicode"
)

// SuggestRule only proposes literal, independent tokens from the uploaded name.
func SuggestRule(name, tag string) Rule {
	r, _ := suggestionParts(name, tag)
	return r
}

// Keep the literal prefix before a delimited release version. Taking the
// common bytes of two filenames instead could include part of the version.
func suggestionParts(name, tag string) (Rule, string) {
	r := Rule{Extension: Extension(name), Enabled: true, Policy: All}
	base := noExtension(strings.ToLower(name))
	var prefix string
	version := strings.TrimPrefix(strings.ToLower(tag), versionPrefix)
	if version != emptyString {
		for _, v := range []string{versionPrefix + version, version} {
			if i := strings.Index(base, v); i >= firstIndex && (i == firstIndex || strings.ContainsRune(filenameSeparators, rune(base[i-indexStep]))) && (i+len(v) == len(base) || strings.ContainsRune(filenameSeparators, rune(base[i+len(v)]))) {
				prefix = strings.TrimSpace(base[:i])
				if strings.IndexFunc(prefix, unicode.IsLetter) < firstIndex || strings.ContainsAny(prefix, keywordDelimiters) {
					prefix = emptyString
				}
				base = base[:i] + space + base[i+len(v):]
				break
			}
		}
	}
	for _, word := range strings.FieldsFunc(base, func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsDigit(c) }) {
		switch word {
		case archArm, archArm64, tokenAarch64, tokenX64, tokenX86, archAmd64, tokenV7A, tokenV8A, systemWindows, tokenWin, systemLinux, systemDarwin, tokenMacos, systemAndroid, archUniversal, archRiscv64:
			if !slices.Contains(r.Include, word) {
				r.Include = append(r.Include, word)
			}
		}
	}
	return r, prefix
}

const (
	tokenV7A = "v7a"
	tokenV8A = "v8a"
)
