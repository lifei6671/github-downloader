package ui

import (
	"path"
	"regexp"
	"strings"
)

const (
	introAsciiLong     = ".asciidoc"
	introAsciiShort    = ".adoc"
	introAsciiLegacy   = ".asc"
	asciiComment       = "//"
	asciiCommentBlock  = "////"
	asciiListing       = "----"
	asciiLiteral       = "...."
	asciiMinFence      = 3
	asciiSource        = "[source"
	asciiListingStyle  = "[listing"
	asciiLiteralStyle  = "[literal"
	asciiHeader        = "="
	asciiUnderlines    = "=-~^+"
	asciiMinUnderline  = 2
	asciiMaxHeading    = 6
	asciiBullet        = "*"
	asciiListIndent    = "  "
	asciiMaxDepth      = 5
	asciiImage         = "image:"
	asciiImageBlock    = "image::"
	asciiLink          = "link:"
	asciiMail          = "mailto:"
	asciiQuote         = "\""
	asciiClose         = "]"
	asciiImageMark     = "!"
	asciiDestination   = "](<"
	asciiEnd           = ">)"
	asciiCR            = "\r"
	asciiCode          = "`"
	asciiInlinePattern = "`[^`\\n]*`|" + `(?:image::?|link:|mailto:|https?://)[^\s\[\]<>]+\[[^\[\]]*\]`
)

var asciiInline = regexp.MustCompile(asciiInlinePattern)

func asciiDocument(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case introAsciiLong, introAsciiShort, introAsciiLegacy:
		return true
	}
	return false
}

// Only normalize presentation syntax. Never expand includes, attributes or
// macros that read files. All destinations still pass through the README
// renderer's existing link and image policies.
func asciiMarkup(token string) string {
	if strings.HasPrefix(token, asciiCode) {
		return token
	}
	dest, caption, _ := strings.Cut(strings.TrimSuffix(token, asciiClose), introLinkOpen)
	caption = strings.Join(strings.Fields(caption), introSpace)
	prefix := emptyString
	switch {
	case strings.HasPrefix(dest, asciiImage):
		dest = strings.TrimPrefix(strings.TrimPrefix(dest, asciiImageBlock), asciiImage)
		caption, _, _ = strings.Cut(caption, comma)
		prefix = asciiImageMark
	case strings.HasPrefix(dest, asciiMail):
		if caption == emptyString {
			return strings.TrimPrefix(dest, asciiMail)
		}
		return caption + introSpace + strings.TrimPrefix(dest, asciiMail)
	default:
		dest = strings.TrimPrefix(dest, asciiLink)
	}
	caption = strings.Trim(caption, asciiQuote)
	if caption == emptyString && prefix == emptyString {
		caption = dest
	}
	return prefix + introLinkOpen + caption + asciiDestination + dest + asciiEnd
}

// Keep the indentation of nested lists and their wrapped continuations.
// Normalize underlined sections before Markdown can treat ~~~ as a fence.
func asciiMarkdown(src string) string {
	var out, prose strings.Builder
	flush := func() {
		out.WriteString(asciiInline.ReplaceAllStringFunc(prose.String(), asciiMarkup))
		prose.Reset()
	}
	// A four-space indent would continue the preceding list. Use a fence
	// longer than any embedded example so code stays out of link processing.
	fenceSize := asciiMinFence
	writeCode := func() {
		fence := strings.Repeat(asciiCode, fenceSize)
		out.WriteString(fence + lineBreak)
		out.WriteString(prose.String())
		out.WriteString(fence + introParagraph)
		prose.Reset()
		fenceSize = asciiMinFence
	}
	var block string
	for line := range strings.SplitSeq(src, lineBreak) {
		line = strings.TrimSuffix(line, asciiCR)
		if block != emptyString {
			if line == block {
				if block != asciiCommentBlock {
					writeCode()
				}
				block = emptyString
			} else if block != asciiCommentBlock {
				trim := strings.TrimLeft(line, introIndent)
				fenceSize = max(fenceSize, len(trim)-len(strings.TrimLeft(trim, asciiCode))+singleItem)
				prose.WriteString(line + lineBreak)
			}
			continue
		}
		// A block title directly before a delimiter is not an underlined heading.
		if line == asciiListing || line == asciiLiteral {
			title, rest, _ := strings.Cut(prose.String(), lineBreak)
			if label, ok := strings.CutPrefix(title, dot); ok && rest == emptyString && label != emptyString &&
				!strings.HasPrefix(label, dot) && !strings.HasPrefix(label, introSpace) {
				out.WriteString(asciiInline.ReplaceAllStringFunc(label, asciiMarkup) + introParagraph)
				prose.Reset()
			}
		}
		if len(line) >= asciiMinUnderline && prose.Len() != emptyCount {
			level := strings.IndexByte(asciiUnderlines, line[firstIndex]) + singleItem
			if level > emptyCount && strings.Trim(line, line[:singleItem]) == emptyString {
				_, rest, _ := strings.Cut(prose.String(), lineBreak)
				if rest == emptyString {
					out.WriteString(strings.Repeat(introMarker, level) + introSpace)
					flush()
					continue
				}
			}
		}
		switch {
		case line == asciiCommentBlock, (line == asciiListing || line == asciiLiteral) && prose.Len() == emptyCount:
			flush()
			block = line
			continue
		case asciiCodeStyle(line):
			flush()
			out.WriteString(lineBreak)
			continue
		case strings.HasPrefix(line, asciiComment):
			continue
		case strings.TrimSpace(line) == emptyString:
			flush()
			out.WriteString(lineBreak)
			continue
		}
		if marker, rest, ok := strings.Cut(line, introSpace); ok && marker != emptyString {
			switch {
			case len(marker) <= asciiMaxHeading && strings.Trim(marker, asciiHeader) == emptyString:
				line = strings.Repeat(introMarker, len(marker)) + introSpace + rest
			case len(marker) <= asciiMaxDepth && strings.Trim(marker, asciiBullet) == emptyString:
				line = strings.Repeat(asciiListIndent, len(marker)-singleItem) + asciiBullet + introSpace + rest
			}
		}
		prose.WriteString(line)
		prose.WriteString(lineBreak)
	}
	if block == asciiListing || block == asciiLiteral {
		writeCode()
	} else {
		flush()
	}
	return out.String()
}

func asciiCodeStyle(line string) bool {
	style, ok := strings.CutSuffix(line, asciiClose)
	if !ok {
		return false
	}
	name, _, _ := strings.Cut(style, comma)
	return name == asciiSource || name == asciiListingStyle || name == asciiLiteralStyle
}
