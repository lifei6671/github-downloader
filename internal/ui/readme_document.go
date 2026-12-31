package ui

import (
	"fmt"
	"html"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/lifei6671/github-downloader/internal/readme"
)

const (
	introImagePrefix     = "readme-picture-"
	introTablePrefix     = "readme-table-"
	introImageFormat     = "\n\n![](%s%d)\n\n"
	introParagraph       = "\n\n"
	introEntity          = "&#%d;"
	introAHref           = "href"
	introSchemeSeparator = "://"
	introASrc            = "src"
	introAAlt            = "alt"

	introLineBreak = "<br>"

	introKey = "kbd"

	introTagOpen  = "<%s>"
	introTagClose = "</%s>"
	introPara     = "p"
	introDiv      = "div"
	introCode     = "code"
	introPre      = "pre"

	introSpace       = " "
	introMarker      = "#"
	introLinkOpen    = "["
	introLinkEnd     = "](<%s>)"
	introNoLink      = "<>\\\r\n"
	introSpaceRune   = ' '
	introIndent      = " \t"
	introAllMatches  = -1
	introRootFile    = "README.md"
	introAlign       = "align"
	introCenter      = "center"
	introCenterDest  = "readme-center"
	introCenterMark  = "[](" + introCenterDest + ")"
	introBadgeDest   = "readme-badge"
	introBadgeFormat = "![%s](" + introBadgeDest + ")"
	introBadgeHost   = "https://img.shields.io/"
	introWidth       = "width"
	introPercent     = "%"

	introMedia      = "media"
	introSrcset     = "srcset"
	introDarkMedia  = "(prefers-color-scheme:dark)"
	introLightMedia = "(prefers-color-scheme:light)"
	introDarkOnly   = "#gh-dark-mode-only"
	introLightOnly  = "#gh-light-mode-only"
)

var introWhitespace = regexp.MustCompile("[ \t\r\n]+")

var introLiteral = regexp.MustCompile(`(?i)https?://[^\s]+|www\.[^\s]+|&(?:#(?:[0-9]+|x[0-9a-f]+)|[a-z][a-z0-9]+);|(?:^|\s)(?:[$>]\s+|(?:sudo|npm|pnpm|yarn|pip|brew|winget|git|docker|go|curl|wget|cargo|apt|choco|scoop)\s+(?:install|run|clone|build|get|add|pull|update|upgrade|fetch|checkout|test|push|init|start|remove)\b).*|[^\s]+@[^\s]+|(?:[a-zA-Z]:\\|\./)[^\s]+`)

type introPicture struct {
	file, alt, link string
	light, dark     string
	width           int
	percent         bool
}

func (pic introPicture) forTheme(dark bool) introPicture {
	if dark {
		pic.file = pic.dark
	} else {
		pic.file = pic.light
	}
	return pic
}

type introPiece struct {
	value     string
	translate bool
}
type introDocument struct {
	pieces      []introPiece
	tables      []introTable
	original    *introRendering
	pictures    []introPicture
	text        []string
	links       []readme.Link
	plain       strings.Builder
	book        readme.Book
	anchor      string
	skip        string
	centered    bool
	startCenter bool
	sources     *introPicture
	introHTMLState
	sections     []introSection
	sectionStack []introSectionFrame
	definitions  map[string]string
	notes        map[string]int
	cellDepth    int
	navigation   introIndex
}

func (d *introDocument) raw(s string) {
	if s != emptyString {
		d.pieces = append(d.pieces, introPiece{value: s})
	}
}

// Only Unicode letters and digits enter Markdown directly. All punctuation
// supplied by a translator stays literal even in links and table cells.
func literalMarkdown(text string) string {
	var out strings.Builder
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || r == introSpaceRune {
			out.WriteRune(r)
		} else {
			fmt.Fprintf(&out, introEntity, r)
		}
	}
	return out.String()
}

func (d *introDocument) natural(text string) {
	if text == emptyString {
		return
	}
	words := strings.TrimSpace(text)
	pos := strings.Index(text, words)
	d.raw(text[:pos])
	if d.anchor != emptyString && words != emptyString {
		d.links = append(d.links, readme.Link{Href: d.anchor, Label: words})
	}
	d.plain.WriteString(words)
	d.plain.WriteString(introSpace)
	han, other := emptyCount, emptyCount
	for _, c := range words {
		if unicode.Is(unicode.Han, c) {
			han++
		} else if unicode.IsLetter(c) {
			other++
		}
	}
	if other > emptyCount && (han == emptyCount || other > han && strings.Contains(words, introSpace) || strings.IndexFunc(words, func(r rune) bool { return unicode.In(r, unicode.Hiragana, unicode.Katakana) }) >= firstIndex) {
		for _, piece := range readme.SplitText(words) {
			d.pieces = append(d.pieces, introPiece{value: piece, translate: true})
			d.text = append(d.text, piece)
		}
	} else {
		d.raw(literalMarkdown(words))
	}
	d.raw(text[pos+len(words):])
}

func (d *introDocument) words(value string) {
	pos := firstIndex
	for _, m := range introLiteral.FindAllStringIndex(value, introAllMatches) {
		d.natural(value[pos:m[firstIndex]])
		d.raw(literalMarkdown(value[m[firstIndex]:m[singleItem]]))
		pos = m[singleItem]
	}
	d.natural(value[pos:])
}

func (d *introDocument) startText() {
	if d.startCenter {
		if d.right {
			d.raw(introRightMark)
		} else {
			d.raw(introCenterMark)
		}
		d.startCenter = false
	}
}

func (d *introDocument) picture(src, alt, link, width string) {
	file := d.book.ResolvePicture(src)
	pic := introPicture{file: file, alt: alt, link: link}
	if width != emptyString {
		n, err := strconv.Atoi(strings.TrimSuffix(width, introPercent))
		if err == nil && n > emptyCount {
			pic.width = n
			pic.percent = strings.HasSuffix(width, introPercent)
		}
	}
	if readme.Picture(file) {
		if !strings.HasSuffix(src, introDarkOnly) {
			pic.light = file
		}
		if !strings.HasSuffix(src, introLightOnly) {
			pic.dark = file
		}
	}
	if d.sources != nil {
		if d.sources.dark != emptyString {
			pic.dark = d.sources.dark
		}
		if d.sources.light != emptyString {
			pic.light = d.sources.light
		}
	}
	if pic.dark == emptyString && pic.light == emptyString {
		if alt == emptyString {
			alt = introResourceLabel(src)
			if alt == emptyString {
				alt = introResourceLabel(link)
			}
		}
		d.startText()
		label := literalMarkdown(alt)
		badge := strings.HasPrefix(src, introBadgeHost)
		if badge {
			label = fmt.Sprintf(introBadgeFormat, label)
		}
		if link == emptyString {
			link = src
		}
		d.raw(introLinked(label, link))
		if !badge && src != emptyString && link != src {
			d.raw(introSpace + introLinked(literalMarkdown(introResourceLabel(src)), src))
		}
		return
	}
	d.raw(fmt.Sprintf(introImageFormat, introImagePrefix, len(d.pictures)))
	d.pictures = append(d.pictures, pic)
	d.startCenter = d.centered || d.right
}

func introResourceLabel(src string) string {
	if u, err := url.Parse(src); err == nil {
		if name := path.Base(u.Path); name != pathSlash && name != introDot {
			return name
		}
		if u.Hostname() != emptyString {
			return u.Hostname()
		}
	}
	return src
}

// Keep URL punctuation outside Markdown's balanced-parenthesis syntax.
func introLinkSuffix(href string) string {
	return fmt.Sprintf(introLinkEnd, strings.ReplaceAll(href, introAmpersand, introEscapedAmp))
}

func introLinked(label, href string) string {
	if href == emptyString || strings.ContainsAny(href, introNoLink) {
		return label
	}
	return introLinkOpen + label + introLinkSuffix(href)
}

func (d *introDocument) htmlText(text string) {
	if strings.TrimSpace(text) != emptyString {
		d.startText()
	}
	if d.anchor == emptyString || strings.ContainsAny(d.anchor, introNoLink) || strings.TrimSpace(text) == emptyString {
		d.words(text)
		return
	}
	words := strings.TrimSpace(text)
	pos := strings.Index(text, words)
	d.raw(text[:pos] + introLinkOpen)
	d.words(words)
	d.raw(introLinkSuffix(d.anchor))
	d.raw(text[pos+len(words):])
}

func introLabel(items []parser.Inline) string {
	var b strings.Builder
	for _, v := range items {
		switch v.Kind {
		case parser.Text, parser.Code, parser.Math, parser.Reference, parser.Mention:
			b.WriteString(v.Text)
		}
	}
	return b.String()
}

func inspectIntro(src string) ([]readme.Link, string) {
	doc := &introDocument{book: readme.Book{Text: src, Path: introRootFile}}
	doc.markdown(src, false)
	return doc.links, doc.plain.String()
}

func parseIntro(b readme.Book) *introDocument {
	d := &introDocument{book: b}
	text := b.Text
	if asciiDocument(b.Path) {
		text = asciiMarkdown(text)
	} else if !readme.Markdown(b.Path) {
		for _, row := range strings.Split(b.Text, lineBreak) {
			// Leading indentation must not turn escaped prose into a code
			// block, where the Markdown parser would leave entities visible.
			if row != emptyString && strings.ContainsRune(introIndent, rune(row[firstIndex])) {
				d.raw(fmt.Sprintf(introEntity, row[firstIndex]))
				row = row[singleItem:]
			}
			d.plainLine(row)
			d.raw(introParagraph)
		}
		d.original = d.render(nil)
		return d
	}
	d.markdown(text, false)
	if d.skip == introPre {
		d.html(fmt.Sprintf(introTagClose, introPre), false)
	}
	for len(d.sectionStack) > emptyCount {
		d.endSection()
	}
	d.buildIndex()
	return d
}

// Unknown document formats remain literal. Make explicit HTTPS URLs
// actionable without interpreting the rest as Markdown or HTML.
func (d *introDocument) plainLine(row string) {
	if !strings.Contains(row, httpsScheme+introSchemeSeparator) {
		d.words(row)
		return
	}
	doc := parser.Parse(row)
	cursor := firstIndex
	for i := singleItem; i < doc.Len(); i++ {
		for _, item := range doc.Inlines(i) {
			if item.Kind != parser.Link || !item.Auto || !strings.HasPrefix(item.Dest, httpsScheme+introSchemeSeparator) || item.Start < cursor {
				continue
			}
			d.words(row[cursor:item.Start])
			d.raw(introLinked(literalMarkdown(row[item.Start:item.End]), item.Dest))
			cursor = item.End
		}
	}
	d.words(row[cursor:])
}

func (d *introDocument) markdown(text string, inCell bool) {
	src := text
	if inCell {
		text = d.withReferences(text, true)
	}
	doc := introParse(text)
	if !inCell {
		d.collectDefinitions(doc)
	}
	cursor := firstIndex
	for i := singleItem; i < doc.Len(); i++ {
		block := doc.Block(i)
		if block.Start >= len(src) {
			break
		}
		if !inCell && block.Kind == parser.Table && block.Start >= cursor && richPipeTable(doc, i) {
			d.raw(src[cursor:block.Start])
			d.pipeGrid(doc, i)
			cursor = block.End
			if end := strings.Index(src[cursor:], lineBreak); end >= firstIndex {
				cursor += end
			} else {
				cursor = len(src)
			}
			i = block.Next - singleItem
			continue
		}
		if block.Kind == parser.HTMLBlock {
			if block.Start < cursor {
				continue
			}
			d.raw(src[cursor:block.Start])
			raw := doc.Lines(i)
			if !inCell && d.skip == emptyString {
				if end, ok := d.htmlGrid(doc, i, raw); ok {
					i = end
					cursor = doc.Block(end).End
					continue
				}
			}
			if !strings.EqualFold(strings.TrimSpace(raw), introLineBreak) {
				d.htmlBlocks(raw)
			}
			d.raw(introParagraph)
			cursor = min(block.End, len(src))
			continue
		}
		// Put the alignment marker before Markdown delimiters such as **.
		if inCell && (d.centered || d.right) && block.Kind == parser.Paragraph && block.Start >= cursor {
			d.raw(src[cursor:block.Start])
			cursor = block.Start
			if d.right {
				d.raw(introRightMark)
			} else {
				d.raw(introCenterMark)
			}
			d.startCenter = false
		}
		cursor = d.inlines(doc, i, cursor, inCell || len(d.sectionStack) > emptyCount)
	}
	d.raw(src[cursor:])
}

func (d *introDocument) inlines(doc *parser.Document, i, cursor int, inCell bool) int {
	src := doc.Source()
	items := doc.Inlines(i)
	for j := firstIndex; j < len(items); j++ {
		in := items[j]
		if in.Start < cursor || in.End > len(src) || in.End < in.Start {
			continue
		}
		// Markdown-looking examples inside inline HTML code are literal.
		// Consume them before looking for image or link tokens.
		if d.skip != emptyString {
			closeTag := fmt.Sprintf(introTagClose, d.skip)
			if in.Kind == parser.HTML && strings.EqualFold(in.Text, closeTag) {
				if d.skip == introCode || d.skip == introKey {
					d.raw(introLinked(literalMarkdown(html.UnescapeString(src[cursor:in.Start])), d.anchor))
				} else if d.skip == introPre {
					d.pre.WriteString(html.UnescapeString(src[cursor:in.Start]))
				}
				d.html(in.Text, true)
				cursor = in.End
			}
			continue
		}
		switch in.Kind {
		case parser.Link:
			label := introLabel(items[j+singleItem : in.Next])
			d.links = append(d.links, readme.Link{Href: in.Dest, Label: label})
			if !in.Auto && d.linkedPictures(items[j+singleItem:in.Next], j+singleItem, in.Dest, src[cursor:in.Start]) {
				cursor = in.End
				j = in.Next - singleItem
				continue
			}
			if in.Auto || label == in.Dest {
				j = in.Next - singleItem
				continue
			}
		case parser.Image:
			d.raw(src[cursor:in.Start])
			d.picture(in.Dest, introLabel(items[j+singleItem:in.Next]), d.anchor, emptyString)
			cursor = in.End
			j = in.Next - singleItem
		case parser.FootnoteRef:
			if inCell || d.centered || d.right {
				d.raw(src[cursor:in.Start])
				d.noteLink(in.Text)
				cursor = in.End
			}
		case parser.HTML:
			d.raw(src[cursor:in.Start])
			d.html(in.Text, true)
			cursor = in.End
		case parser.Text:
			d.raw(src[cursor:in.Start])
			value := in.Text
			if strings.Contains(value, emojiDelimiter) && src[in.Start:in.End] == value {
				value = emojiToken.ReplaceAllStringFunc(value, introEmoji)
			}
			d.htmlText(value)
			cursor = in.End
		}
	}
	return cursor
}

// A block image cannot remain inside the source link's brackets. Keep
// each adjacent caption linked as well as the image's separate action.
func (d *introDocument) linkedPictures(children []parser.Inline, base int, href, before string) bool {
	start := firstIndex
	for i := firstIndex; i < len(children); i++ {
		in := children[i]
		htmlImage := in.Kind == parser.HTML && strings.HasPrefix(strings.ToLower(in.Text), introImgStart)
		if in.Kind != parser.Image && !htmlImage {
			continue
		}
		if start == firstIndex {
			d.raw(before)
		}
		d.raw(introLinkedText(children[start:i], href))
		start = in.Next - base
		if htmlImage {
			old := d.anchor
			d.anchor = href
			d.html(in.Text, true)
			d.anchor = old
		} else {
			d.picture(in.Dest, introLabel(children[i+singleItem:start]), href, emptyString)
		}
		i = start - singleItem
	}
	if start == firstIndex {
		return false
	}
	d.raw(introLinkedText(children[start:], href))
	return true
}

func introLinkedText(items []parser.Inline, href string) string {
	text := introLabel(items)
	if text == emptyString {
		return emptyString
	}
	return introLinked(literalMarkdown(text), href)
}

func renderIntroPieces(pieces []introPiece, results readme.Translation) string {
	var out strings.Builder
	for _, p := range pieces {
		value := p.value
		if p.translate {
			if translated := results[value]; translated != emptyString {
				value = translated
			}
			value = literalMarkdown(value)
		}
		out.WriteString(value)
	}
	return out.String()
}

func introBlockIndex(doc *parser.Document, i int, prefix string, count int) (int, bool) {
	for _, v := range doc.Inlines(i) {
		if v.Kind == parser.Image && strings.HasPrefix(v.Dest, prefix) {
			n, e := strconv.Atoi(strings.TrimPrefix(v.Dest, prefix))
			return n, e == nil && n >= firstIndex && n < count
		}
	}
	return firstIndex, false
}
