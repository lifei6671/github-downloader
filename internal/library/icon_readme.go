package library

import (
	"net/url"
	"path"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

const rawHost = "raw.githubusercontent.com"

var (
	iconRepo      = regexp.MustCompile(patternIconRepo)
	iconSkip      = regexp.MustCompile(patternIconSkip)
	iconWord      = regexp.MustCompile(patternIconWord)
	iconReference = regexp.MustCompile(patternIconReference)
	iconMarkdown  = regexp.MustCompile(patternIconMarkdown)
	iconInline    = regexp.MustCompile(patternIconInline)
	iconComments  = regexp.MustCompile(patternIconComments)
	iconCode      = regexp.MustCompile(patternIconCode)
)

// Only root README.md is requested. All relative links therefore resolve at
// the repository root, never by resolving a user URL against an HTTP origin.
func iconPath(repo, ref, src string) string {
	u, err := url.Parse(strings.TrimSpace(src))
	if err != nil || u.RawQuery != emptyString || u.ForceQuery || u.Fragment != emptyString || u.User != nil || u.Opaque != emptyString {
		return emptyString
	}
	name := u.Path
	if u.Scheme != emptyString || u.Host != emptyString {
		if u.Scheme != httpsScheme || u.Host != rawHost {
			return emptyString
		}
		var ok bool
		name, ok = strings.CutPrefix(name, slash+repo+slash+ref+slash)
		if !ok {
			return emptyString
		}
	}
	name = strings.TrimPrefix(name, slash)
	if !validIconPath(name) || strings.ContainsAny(name, queryOrFragment) {
		return emptyString
	}
	switch strings.ToLower(path.Ext(name)) {
	case extJpg, extJpeg, extPng, extSvg, extIco:
		return path.Clean(name)
	}
	return emptyString
}

func validIconPath(s string) bool {
	if s == emptyString || strings.ContainsAny(s, invalidRepoChars) {
		return false
	}
	for _, p := range strings.Split(s, slash) {
		if p == emptyString || p == parentDir {
			return false
		}
	}
	return true
}

func readmeHeader(text string) string {
	var fence string
	var out []byte
	text = iconCode.ReplaceAllString(iconComments.ReplaceAllString(text, emptyString), emptyString)
	for line := range strings.SplitSeq(text, lineBreak) {
		trim := strings.TrimSpace(line)
		if fence != emptyString {
			if strings.HasPrefix(trim, fence) && strings.Trim(trim, fence[:fenceMarkerLength]) == emptyString {
				fence = emptyString
			}
			continue
		}
		if strings.HasPrefix(trim, backtickFence) || strings.HasPrefix(trim, tildeFence) {
			fence = trim[:len(trim)-len(strings.TrimLeft(trim, trim[:fenceMarkerLength]))]
			continue
		}
		if strings.HasPrefix(trim, secondLevelHeading) || strings.HasPrefix(strings.ToLower(trim), headingPrefix) {
			break
		}
		if strings.HasPrefix(line, fourSpaces) || strings.HasPrefix(line, tabSeparator) {
			continue
		}
		out = append(out, iconInline.ReplaceAllString(line, emptyString)...)
		out = append(out, newlineRune)
	}
	return string(out)
}

// A tied score is ambiguous. Never make multiple image requests to break it.
func discoverIcon(repo, ref string, data []byte) string {
	header := readmeHeader(string(data))
	name := path.Base(repo)
	best, chosen := noScore, emptyString
	consider := func(src, alt string) {
		p := iconPath(repo, ref, src)
		if p == emptyString || iconSkip.MatchString(p+space+alt) {
			return
		}
		score := noScore
		base := path.Base(p)
		if iconWord.MatchString(base) {
			score += logoBonus
		}
		alt = strings.TrimSpace(alt)
		if strings.EqualFold(strings.TrimSuffix(base, path.Ext(base)), name) || strings.EqualFold(alt, name) {
			score += iconBonus
		}
		if strings.EqualFold(alt, name+textLogo) || strings.EqualFold(alt, name+textIcon) {
			score += nearTopBonus
		}
		if score > best {
			chosen, best = p, score
		} else if score == best && p != chosen {
			chosen = emptyString
		}
	}
	refs := map[string]string{}
	for _, m := range iconReference.FindAllStringSubmatch(header, allMatches) {
		refs[strings.ToLower(m[secondIndex])] = m[sourceGroup]
	}
	for _, m := range iconMarkdown.FindAllStringSubmatch(header, allMatches) {
		src := m[sourceGroup]
		if src == emptyString {
			label := m[labelGroup]
			if label == emptyString {
				label = m[secondIndex]
			}
			src = refs[strings.ToLower(label)]
		}
		consider(src, m[secondIndex])
	}
	z := html.NewTokenizer(strings.NewReader(header))
	inPicture := false
	for {
		switch z.Next() {
		case html.ErrorToken:
			return chosen
		case html.EndTagToken:
			if tag, _ := z.TagName(); string(tag) == pictureTag {
				inPicture = false
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			if t.Data == pictureTag {
				inPicture = true
			}
			if t.Data != imageTag && !(inPicture && t.Data == sourceTag) {
				continue
			}
			var src, alt string
			for _, attr := range t.Attr {
				switch attr.Key {
				case altAttribute:
					alt = attr.Val
				case srcAttribute:
					src = attr.Val
				case srcsetAttribute:
					if parts := strings.Fields(strings.SplitN(attr.Val, comma, srcsetSplitLimit)[firstIndex]); len(parts) > emptyCount && src == emptyString {
						src = parts[firstIndex]
					}
				}
			}
			consider(src, alt)
		}
	}
}

const (
	allMatches        = -1
	fenceMarkerLength = 1
	iconBonus         = 2
	labelGroup        = 3
	logoBonus         = 3
	nearTopBonus      = 2
	newlineRune       = '\n'
	noScore           = 0
	sourceGroup       = 2
	srcsetSplitLimit  = 2
)
