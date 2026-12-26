package ui

import (
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/lifei6671/github-downloader/internal/readme"
	"golang.org/x/net/html"
)

const (
	introImagePrefix = "readme-picture-"
	introTablePrefix = "readme-table-"
	introImageFormat = "\n\n![](%s%d)\n\n"
	introParagraph   = "\n\n"
	introEntity      = "&#%d;"
	introAHref       = "href"
	introASrc        = "src"
	introAAlt        = "alt"
	introA           = "a"
	introImg         = "img"
	introBreak       = "br"
	introLineBreak   = "<br>"
	introSub         = "sub"
	introSup         = "sup"
	introKey         = "kbd"
	introBold        = "b"
	introStrong      = "strong"
	introTagOpen     = "<%s>"
	introTagClose    = "</%s>"
	introPara        = "p"
	introDiv         = "div"
	introCode        = "code"
	introPre         = "pre"
	introScript      = "script"
	introStyle       = "style"
	introSpace       = " "
	introMarker      = "#"
	introLinkOpen    = "["
	introLinkEnd     = "](%s)"
	introNoLink      = "()<> \t\r\n"
	introSpaceRune   = ' '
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
	introH1          = "h1"
	introH2          = "h2"
	introH3          = "h3"
	introH4          = "h4"
	introH5          = "h5"
	introH6          = "h6"
	introPictureTag  = "picture"
	introSource      = "source"
	introMedia       = "media"
	introSrcset      = "srcset"
	introDarkMedia   = "(prefers-color-scheme:dark)"
	introLightMedia  = "(prefers-color-scheme:light)"
	introDarkOnly    = "#gh-dark-mode-only"
	introLightOnly   = "#gh-light-mode-only"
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
		d.raw(introCenterMark)
		d.startCenter = false
	}
}

func (d *introDocument) picture(src, alt, link, width string) {
	file := d.book.Resolve(src)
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
			return
		}
		d.startText()
		label := literalMarkdown(alt)
		if strings.HasPrefix(src, introBadgeHost) {
			label = fmt.Sprintf(introBadgeFormat, label)
			if link != emptyString && !strings.ContainsAny(link, introNoLink) {
				label = introLinkOpen + label + fmt.Sprintf(introLinkEnd, link)
			}
		}
		d.raw(label)
		return
	}
	d.raw(fmt.Sprintf(introImageFormat, introImagePrefix, len(d.pictures)))
	d.pictures = append(d.pictures, pic)
	d.startCenter = d.centered
}

func (d *introDocument) htmlText(text string) {
	if strings.TrimSpace(text) != emptyString {
		d.startText()
	}
	if d.anchor == emptyString || strings.ContainsAny(d.anchor, introNoLink) || strings.TrimSpace(text) == emptyString {
		d.words(text)
		return
	}
	d.raw(introLinkOpen)
	d.words(strings.TrimSpace(text))
	d.raw(fmt.Sprintf(introLinkEnd, d.anchor))
}

func (d *introDocument) html(raw string) {
	z := html.NewTokenizer(strings.NewReader(raw))
	for {
		t := z.Next()
		if t == html.ErrorToken {
			if z.Err() != io.EOF {
				d.raw(introParagraph)
			}
			break
		}
		tok := z.Token()
		if d.skip != emptyString {
			if t == html.EndTagToken && tok.Data == d.skip {
				if d.skip == introKey {
					d.raw(fmt.Sprintf(introTagClose, introKey))
				}
				d.skip = emptyString
			} else if t == html.TextToken && (d.skip == introCode || d.skip == introPre || d.skip == introKey) {
				d.raw(literalMarkdown(tok.Data))
			}
			continue
		}
		switch t {
		case html.TextToken:
			text := introWhitespace.ReplaceAllString(tok.Data, introSpace)
			if d.startCenter {
				text = strings.TrimLeft(text, introSpace)
			}
			d.htmlText(text)
		case html.EndTagToken:
			switch tok.Data {
			case introSub, introSup, introKey, introBold, introStrong:
				d.raw(fmt.Sprintf(introTagClose, tok.Data))
			case introA:
				d.anchor = emptyString
			case introPictureTag:
				d.sources = nil
			case introDiv, introPara, introH1, introH2, introH3, introH4, introH5, introH6:
				d.centered, d.startCenter = false, false
				d.raw(introParagraph)
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			attrs := map[string]string{}
			for _, a := range tok.Attr {
				attrs[a.Key] = a.Val
			}
			switch tok.Data {
			case introSub, introSup, introKey, introBold, introStrong:
				d.startText()
				d.raw(fmt.Sprintf(introTagOpen, tok.Data))
				if tok.Data == introKey && t == html.StartTagToken {
					d.skip = introKey
				}
			case introCode, introPre, introScript, introStyle:
				d.skip = tok.Data
			case introBreak:
				// A paragraph break would split the header from a pipe table.
				if d.centered {
					d.raw(introParagraph)
					d.startCenter = true
				} else {
					d.raw(introLineBreak)
				}
			case introPara, introDiv, introH1, introH2, introH3, introH4, introH5, introH6:
				d.raw(introParagraph)
				if tok.Data != introPara && tok.Data != introDiv {
					level, _ := strconv.Atoi(tok.Data[singleItem:])
					d.raw(strings.Repeat(introMarker, level) + introSpace)
				}
				d.centered = strings.EqualFold(attrs[introAlign], introCenter)
				d.startCenter = d.centered
			case introPictureTag:
				d.sources = &introPicture{}
			case introSource:
				if d.sources != nil {
					file := d.book.Resolve(attrs[introSrcset])
					if readme.Picture(file) {
						switch strings.ReplaceAll(strings.ToLower(attrs[introMedia]), introSpace, emptyString) {
						case introDarkMedia:
							d.sources.dark = file
						case introLightMedia:
							d.sources.light = file
						}
					}
				}
			case introA:
				d.anchor = attrs[introAHref]
			case introImg:
				if d.anchor != emptyString {
					d.links = append(d.links, readme.Link{Href: d.anchor, Label: attrs[introAAlt]})
				}
				d.picture(attrs[introASrc], attrs[introAAlt], d.anchor, attrs[introWidth])
			}
		}
	}
}

func introLabel(items []parser.Inline) string {
	var b strings.Builder
	for _, v := range items {
		if v.Kind == parser.Text || v.Kind == parser.Code {
			b.WriteString(v.Text)
		}
	}
	return b.String()
}

func inspectIntro(src string) ([]readme.Link, string) {
	doc := parseIntro(readme.Book{Text: src, Path: introRootFile})
	return doc.links, doc.plain.String()
}

func parseIntro(b readme.Book) *introDocument {
	d := &introDocument{book: b}
	if !readme.Markdown(b.Path) {
		for _, row := range strings.Split(b.Text, lineBreak) {
			d.words(row)
			d.raw(introParagraph)
		}
		return d
	}
	doc := parser.Parse(b.Text)
	src := doc.Source()
	cursor := firstIndex
	for i := singleItem; i < doc.Len(); i++ {
		block := doc.Block(i)
		if block.Kind == parser.HTMLBlock {
			if block.Start < cursor {
				continue
			}
			d.raw(src[cursor:block.Start])
			raw := doc.Lines(i)
			if !strings.EqualFold(strings.TrimSpace(raw), introLineBreak) && !d.htmlTable(raw) {
				d.html(raw)
			}
			d.raw(introParagraph)
			cursor = block.End
			continue
		}
		items := doc.Inlines(i)
		for j := firstIndex; j < len(items); j++ {
			in := items[j]
			if in.Start < cursor || in.End > len(src) || in.End < in.Start {
				continue
			}
			switch in.Kind {
			case parser.Link:
				label := introLabel(items[j+singleItem : in.Next])
				d.links = append(d.links, readme.Link{Href: in.Dest, Label: label})
				if in.Auto || label == in.Dest {
					j = in.Next - singleItem
					continue
				}
				if j+singleItem < in.Next && items[j+singleItem].Kind == parser.Image && items[j+singleItem].Next == in.Next {
					d.raw(src[cursor:in.Start])
					d.picture(items[j+singleItem].Dest, label, in.Dest, emptyString)
					cursor = in.End
					j = in.Next - singleItem
				}
			case parser.Image:
				d.raw(src[cursor:in.Start])
				d.picture(in.Dest, introLabel(items[j+singleItem:in.Next]), d.anchor, emptyString)
				cursor = in.End
				j = in.Next - singleItem
			case parser.HTML:
				d.raw(src[cursor:in.Start])
				d.html(in.Text)
				cursor = in.End
			case parser.Text:
				d.raw(src[cursor:in.Start])
				if d.skip == emptyString {
					d.htmlText(in.Text)
				} else {
					d.raw(literalMarkdown(in.Text))
				}
				cursor = in.End
			}
		}
	}
	d.raw(src[cursor:])
	return d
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
