package ui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/lifei6671/github-downloader/internal/readme"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	introDot             = "."
	introAmpersand       = "&"
	introEscapedAmp      = "&amp;"
	introID              = "id"
	introName            = "name"
	introOpen            = "open"
	introStart           = "start"
	introAnchorTag       = `<a name="%s"></a>`
	introFence           = "~~~"
	introFenceChar       = "~"
	introListBullet      = "- "
	introListOrdinal     = "%d. "
	introQuote           = "> "
	introRule            = "\n\n---\n\n"
	introRubyStart       = "("
	introRubyEnd         = ")"
	introWordBreak       = "\u200b"
	introSourceSeparator = ","
	introAlignRight      = "right"
	introRightDest       = "readme-right"
	introRightMark       = "[](" + introRightDest + ")"
	introCellSeparator   = " | "
)

type introHTMLState struct {
	lists []int
	quote int
	pre   strings.Builder
	right bool
}

type introInlineStyle struct{ bold, italic, strike, underline, small, code bool }

func (f *introInlineStyle) apply(tag string) {
	z := html.NewTokenizer(strings.NewReader(tag))
	on := z.Next() == html.StartTagToken
	switch z.Token().DataAtom {
	case atom.Strong, atom.B:
		f.bold = on
	case atom.Em, atom.I:
		f.italic = on
	case atom.S, atom.Del, atom.Strike:
		f.strike = on
	case atom.Ins, atom.U:
		f.underline = on
	case atom.Code, atom.Kbd, atom.Samp:
		f.code = on
	case atom.Small, atom.Sub, atom.Sup:
		f.small = on
	}
}

func introEmoji(value string) string {
	if !strings.Contains(value, emojiDelimiter) {
		return value
	}
	if symbol := emojiAliases()[strings.Trim(value, emojiDelimiter)]; symbol != emptyString {
		return symbol
	}
	return value
}

func introAttr(t html.Token, key string) string {
	for _, a := range t.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return emptyString
}

// Split sibling tables only at actual tags. Text, comments and examples in
// preformatted blocks never start a grid.
func (d *introDocument) htmlBlocks(raw string) {
	if d.cellDepth != emptyCount || d.skip != emptyString || !strings.Contains(strings.ToLower(raw), introTableTag) {
		d.html(raw, false)
		return
	}
	z := html.NewTokenizer(strings.NewReader(raw))
	var pos, from, start, depth int
	for {
		typ := z.Next()
		if typ == html.ErrorToken {
			break
		}
		before := pos
		pos += len(z.Raw())
		if typ != html.StartTagToken && typ != html.EndTagToken {
			continue
		}
		tok := z.Token()
		if tok.DataAtom != atom.Table {
			continue
		}
		if typ == html.StartTagToken {
			if depth == emptyCount {
				start = before
			}
			depth++
		} else if depth > emptyCount {
			depth--
			if depth == emptyCount {
				d.html(raw[from:start], false)
				if d.skip != emptyString || !d.htmlTable(raw[start:pos]) {
					d.html(raw[start:pos], false)
				}
				from = pos
			}
		}
	}
	d.html(raw[from:], false)
}

func (d *introDocument) html(raw string, inline bool) {
	z := html.NewTokenizer(strings.NewReader(raw))
	for {
		typ := z.Next()
		if typ == html.ErrorToken {
			return
		}
		tok := z.Token()
		if d.skip != emptyString {
			if typ == html.EndTagToken && tok.Data == d.skip {
				switch d.skip {
				case introPre:
					body := d.pre.String()
					size := len(introFence)
					for row := range strings.SplitSeq(body, lineBreak) {
						line := strings.TrimLeft(row, introIndent)
						size = max(size, len(line)-len(strings.TrimLeft(line, introFenceChar))+singleItem)
					}
					fence := strings.Repeat(introFenceChar, size)
					d.raw(introParagraph + fence + lineBreak + strings.TrimSuffix(body, lineBreak) + lineBreak + fence + introParagraph)
					d.pre.Reset()
				case introCode, introKey:
					d.raw(fmt.Sprintf(introTagClose, d.skip))
				}
				d.skip = emptyString
			} else if typ == html.TextToken {
				switch d.skip {
				case introPre:
					d.pre.WriteString(tok.Data)
				case introCode, introKey:
					d.raw(introLinked(literalMarkdown(tok.Data), d.anchor))
				}
			}
			continue
		}
		switch typ {
		case html.TextToken:
			text := introWhitespace.ReplaceAllString(tok.Data, introSpace)
			if d.startCenter {
				text = strings.TrimLeft(text, introSpace)
			}
			d.htmlText(emojiToken.ReplaceAllStringFunc(text, introEmoji))
		case html.StartTagToken, html.SelfClosingTagToken, html.EndTagToken:
			d.htmlTag(tok, inline)
		}
	}
}

func (d *introDocument) htmlTag(t html.Token, inline bool) {
	closing := t.Type == html.EndTagToken
	get := func(key string) string { return introAttr(t, key) }
	if !closing {
		name := get(introID)
		if name == emptyString && t.DataAtom == atom.A {
			name = get(introName)
		}
		if name != emptyString && !strings.ContainsAny(name, introNoLink) {
			d.raw(fmt.Sprintf(introAnchorTag, html.EscapeString(name)))
		}
	}
	switch t.DataAtom {
	case atom.B, atom.Strong, atom.Sub, atom.Sup, atom.Kbd, atom.Code, atom.I, atom.Em, atom.U, atom.Ins, atom.Del, atom.S, atom.Strike, atom.Mark, atom.Small, atom.Samp, atom.Var, atom.Tt:
		tag := t.Data
		if t.DataAtom == atom.Var {
			tag = atom.Em.String()
		}
		if t.DataAtom == atom.Tt {
			tag = introCode
		}
		if closing {
			d.raw(fmt.Sprintf(introTagClose, tag))
			return
		}
		d.startText()
		d.raw(fmt.Sprintf(introTagOpen, tag))
		if (t.Data == introCode || t.Data == introKey) && t.Type == html.StartTagToken {
			d.skip = t.Data
		}
	case atom.Pre, atom.Script, atom.Style:
		if t.Type == html.StartTagToken {
			d.skip = t.Data
		}
	case atom.Rt:
		if closing {
			d.raw(introRubyEnd)
		} else {
			d.raw(introRubyStart)
		}
	case atom.Wbr:
		d.raw(introWordBreak)
	case atom.Br:
		if !inline || d.centered || d.right {
			d.raw(introParagraph)
			d.startCenter = d.centered || d.right
		} else {
			d.raw(introLineBreak)
		}
	case atom.Hr:
		d.raw(introRule)
	case atom.P, atom.Div, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		d.raw(introParagraph)
		d.centered, d.right, d.startCenter = false, false, false
		if closing {
			return
		}
		if t.Data != introPara && t.Data != introDiv {
			level, _ := strconv.Atoi(t.Data[singleItem:])
			d.raw(strings.Repeat(introMarker, level) + introSpace)
		}
		d.centered = strings.EqualFold(get(introAlign), introCenter)
		d.right = strings.EqualFold(get(introAlign), introAlignRight)
		d.startCenter = d.centered || d.right
		if d.quote > emptyCount {
			d.raw(strings.Repeat(introQuote, d.quote))
		}
	case atom.A:
		d.anchor = get(introAHref)
	case atom.Picture:
		if closing {
			d.sources = nil
		} else {
			d.sources = &introPicture{}
		}
	case atom.Source:
		if closing {
			return
		}
		if d.sources == nil {
			d.media(get(introASrc))
			return
		}
		d.pictureSource(get(introSrcset), get(introMedia))
	case atom.Img:
		if closing {
			return
		}
		if d.anchor != emptyString {
			d.links = append(d.links, readme.Link{Href: d.anchor, Label: get(introAAlt)})
		}
		d.picture(get(introASrc), get(introAAlt), d.anchor, get(introWidth))
	case atom.Video, atom.Audio:
		if !closing {
			d.media(get(introASrc))
		}
	case atom.Details:
		if d.cellDepth != emptyCount {
			d.raw(introParagraph)
			return
		}
		if closing {
			d.endSection()
		} else {
			open := false
			for _, a := range t.Attr {
				if a.Key == introOpen {
					open = true
				}
			}
			d.beginSection(open)
		}
	case atom.Summary:
		if len(d.sectionStack) > emptyCount && d.cellDepth == emptyCount {
			f := &d.sectionStack[len(d.sectionStack)-singleItem]
			if closing {
				d.sections[f.index].title = d.pieces[f.start:]
				d.pieces = d.pieces[:f.start:f.start]
			} else {
				f.start = len(d.pieces)
			}
		}
		d.raw(introParagraph)
	case atom.Ul, atom.Ol:
		if closing {
			if len(d.lists) > emptyCount {
				d.lists = d.lists[:len(d.lists)-singleItem]
			}
			if len(d.lists) == emptyCount {
				d.raw(introParagraph)
			}
		} else {
			if len(d.lists) == emptyCount {
				d.raw(introParagraph)
			}
			var n int
			if t.DataAtom == atom.Ol {
				n, _ = strconv.Atoi(get(introStart))
				n = max(singleItem, n)
			}
			d.lists = append(d.lists, n)
		}
	case atom.Li:
		if closing {
			return
		}
		depth := len(d.lists) - singleItem
		d.raw(lineBreak + strings.Repeat(asciiListIndent, max(firstIndex, depth)))
		if depth >= firstIndex && d.lists[depth] > emptyCount {
			d.raw(fmt.Sprintf(introListOrdinal, d.lists[depth]))
			d.lists[depth]++
		} else {
			d.raw(introListBullet)
		}
	case atom.Blockquote:
		d.raw(introParagraph)
		if closing {
			d.quote = max(emptyCount, d.quote-singleItem)
		} else {
			d.quote++
			d.raw(strings.Repeat(introQuote, d.quote))
		}
	case atom.Dl, atom.Dt, atom.Dd, atom.Figcaption, atom.Figure, atom.Caption, atom.Tr, atom.Table:
		d.raw(introParagraph)
	case atom.Td, atom.Th:
		if closing {
			d.raw(introCellSeparator)
		}
	}
}

func (d *introDocument) media(src string) {
	if src == emptyString {
		return
	}
	label := introResourceLabel(src)
	d.links = append(d.links, readme.Link{Href: src, Label: label})
	d.raw(introParagraph + introLinked(literalMarkdown(label), src) + introParagraph)
}

func (d *introDocument) pictureSource(srcset, media string) {
	for candidate := range strings.SplitSeq(srcset, introSourceSeparator) {
		fields := strings.Fields(candidate)
		if len(fields) == emptyCount {
			continue
		}
		file := d.book.ResolvePicture(fields[firstIndex])
		if !readme.Picture(file) {
			continue
		}
		switch strings.ReplaceAll(strings.ToLower(media), introSpace, emptyString) {
		case introDarkMedia:
			if d.sources.dark == emptyString {
				d.sources.dark = file
			}
		case introLightMedia:
			if d.sources.light == emptyString {
				d.sources.light = file
			}
		case emptyString:
			if d.sources.dark == emptyString {
				d.sources.dark = file
			}
			if d.sources.light == emptyString {
				d.sources.light = file
			}
		}
		return
	}
}
