package ui

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

const (
	introExtensions     = parser.Default | parser.ExtDollarMath | parser.ExtFrontmatter
	introImgStart       = "<img"
	introEndBracket     = "]"
	introFoldPrefix     = "readme-fold-"
	introFootnote       = "readme-note-"
	introNoteFormat     = "[&#91;%d&#93;](#%s%d)"
	introNoteStub       = "[^%s]: ."
	introRootSection    = -1
	keyIntroOutline     = "intro_outline"
	keyIntroCopySection = "intro_copy_section"
	keyIntroFold        = "intro_fold"
)

var (
	introAnchorPattern = regexp.MustCompile(`<a name="([^"]+)"></a>`)
	introDefinition    = regexp.MustCompile(`(?m)^ {0,3}\[([^\]^\n]+)\]:[ \t]*(?:\r?\n[ \t]*)?[^\n]+`)
	introReference     = regexp.MustCompile(`\[([^\]\n]+)\]`)
	introLineAnchor    = regexp.MustCompile(`^L[0-9]+(?:-L[0-9]+)?$`)
)

const introNoteMarker = "^"

func introParse(text string) *parser.Document {
	doc := parser.New(introExtensions)
	doc.Set(text)
	return doc
}

// Reference definitions are consumed by the parser and live in the gaps
// between blocks. Never mine a code example for definitions.
func (d *introDocument) collectDefinitions(doc *parser.Document) {
	d.notes = make(map[string]int)
	d.definitions = make(map[string]string)
	collect := func(gap string) {
		for _, m := range introDefinition.FindAllStringSubmatch(gap, introAllMatches) {
			key := parser.NormalizeLabel(m[singleItem])
			if _, ok := d.definitions[key]; !ok {
				d.definitions[key] = m[firstIndex]
			}
		}
	}
	offset := firstIndex
	for i := range doc.Children(firstIndex) {
		b := doc.Block(i)
		collect(doc.Source()[offset:b.Start])
		offset = b.End
		if b.Kind == parser.FootnoteDefinition {
			label := parser.NormalizeLabel(b.Label())
			if _, ok := d.notes[label]; !ok {
				d.notes[label] = len(d.notes) + singleItem
			}
		}
	}
	collect(doc.Source()[offset:])
}

// Give each independent view just the definitions it uses. Footnote stubs
// are for parsing a cell only. Its links lead back to the real note.
func (d *introDocument) withReferences(text string, parsing bool) string {
	if len(d.definitions) == emptyCount && (!parsing || len(d.notes) == emptyCount) {
		return text
	}
	var extra strings.Builder
	seen := make(map[string]bool)
	for _, m := range introReference.FindAllStringSubmatch(text, introAllMatches) {
		key := parser.NormalizeLabel(m[singleItem])
		if seen[key] {
			continue
		}
		seen[key] = true
		if def, ok := d.definitions[key]; ok {
			extra.WriteString(introParagraph + def)
		} else if parsing && strings.HasPrefix(key, introNoteMarker) && d.notes[strings.TrimPrefix(key, introNoteMarker)] > emptyCount {
			extra.WriteString(introParagraph + fmt.Sprintf(introNoteStub, m[singleItem][singleItem:]))
		}
	}
	return text + extra.String()
}
func (d *introDocument) noteLink(label string) {
	n := d.notes[parser.NormalizeLabel(label)]
	if n > emptyCount {
		d.raw(fmt.Sprintf(introNoteFormat, n, introFootnote, n))
	} else {
		d.raw(literalMarkdown(label))
	}
}

type introSection struct {
	parent      int
	open        bool
	title, body []introPiece
}
type introSectionFrame struct {
	outer        []introPiece
	index, start int
}
type introSectionText struct{ title, body string }

func introSummary(text string) string {
	doc := introParse(text)
	var labels []string
	for i := singleItem; i < doc.Len(); i++ {
		if label := strings.TrimSpace(introLabel(doc.Inlines(i))); label != emptyString {
			labels = append(labels, label)
		}
	}
	return strings.Join(labels, introSpace)
}

func (d *introDocument) beginSection(open bool) {
	parent := introRootSection
	if n := len(d.sectionStack); n > emptyCount {
		parent = d.sectionStack[n-singleItem].index
	}
	index := len(d.sections)
	d.raw(fmt.Sprintf(introImageFormat, introFoldPrefix, index))
	d.sections = append(d.sections, introSection{parent: parent, open: open})
	d.sectionStack = append(d.sectionStack, introSectionFrame{outer: d.pieces, index: index})
	d.pieces = nil
}
func (d *introDocument) endSection() {
	n := len(d.sectionStack)
	if n == emptyCount {
		return
	}
	frame := d.sectionStack[n-singleItem]
	d.sectionStack = d.sectionStack[:n-singleItem]
	d.sections[frame.index].body = d.pieces
	d.pieces = frame.outer
}

type introTarget struct {
	section int
	heading int
	table   int // one-based so zero means outside a table
}
type introIndex struct {
	headings []markdown.Heading
	targets  map[string]introTarget
}

// Use the original heading order even while translated text changes its
// slugs. A destination in a closed section also identifies its ancestors.
func (d *introDocument) buildIndex() {
	d.original = d.render(nil)
	nav := &d.navigation
	nav.targets = make(map[string]introTarget)
	seen := map[string]int{}
	var visit func(string, int)
	visit = func(text string, section int) {
		md := introParse(text)
		ordinal := emptyCount
		for i := singleItem; i < md.Len(); i++ {
			b := md.Block(i)
			if b.Kind == parser.Heading {
				ordinal++
				title := introLabel(md.Inlines(i))
				slug := markdown.Slug(title)
				name := slug
				for {
					if _, exists := seen[name]; !exists {
						break
					}
					seen[slug]++
					name = slug + hyphen + strconv.Itoa(seen[slug])
				}
				seen[name] = emptyCount
				nav.headings = append(nav.headings, markdown.Heading{Level: b.Level, Text: title, Anchor: name})
				if _, exists := nav.targets[name]; !exists {
					nav.targets[name] = introTarget{section: section, heading: ordinal}
				}
			}
			if b.Kind == parser.CodeBlock || b.Kind == parser.Frontmatter {
				continue
			}
			if b.Kind == parser.FootnoteDefinition {
				name := introFootnote + strconv.Itoa(d.notes[parser.NormalizeLabel(b.Label())])
				nav.targets[name] = introTarget{section: section}
			}
			if b.Kind == parser.HTMLBlock || b.Kind == parser.Paragraph || b.Kind == parser.Heading {
				for _, m := range introAnchorPattern.FindAllStringSubmatch(text[b.Start:b.End], introAllMatches) {
					nav.targets[html.UnescapeString(m[singleItem])] = introTarget{section: section}
				}
			}
			if n, ok := introBlockIndex(md, i, introTablePrefix, len(d.tables)); ok {
				for _, cell := range d.original.tables[n] {
					for _, m := range introAnchorPattern.FindAllStringSubmatch(cell, introAllMatches) {
						nav.targets[html.UnescapeString(m[singleItem])] = introTarget{section: section, table: n + singleItem}
					}
				}
			}
			if n, ok := introBlockIndex(md, i, introFoldPrefix, len(d.sections)); ok && n > section && d.sections[n].parent == section {
				visit(d.original.sections[n].body, n)
			}
		}
	}
	visit(d.original.text, introRootSection)
}

type introNavigator struct {
	doc     *introDocument
	views   map[int]*markdown.ViewElement
	open    []*ui.Signal[bool]
	pending string
}

func (n *introNavigator) follow(href string) {
	name := strings.TrimPrefix(href, introMarker)
	if decoded, err := url.PathUnescape(name); err == nil {
		name = decoded
	}
	section := introRootSection
	if target, ok := n.doc.navigation.targets[name]; ok {
		section = target.section
	}
	n.pending = emptyString
	for at := section; at != introRootSection; at = n.doc.sections[at].parent {
		n.open[at].Set(true)
	}
	if view := n.views[section]; view != nil {
		view.ScrollToAnchor(name)
	} else {
		n.pending = name
	}
}

func (n *introNavigator) anchor(md *parser.Document, name string) int {
	target, ok := n.doc.navigation.targets[name]
	if !ok {
		return introRootSection
	}
	if target.table > emptyCount {
		for i := singleItem; i < md.Len(); i++ {
			if k, found := introBlockIndex(md, i, introTablePrefix, len(n.doc.tables)); found && k+singleItem == target.table {
				return i
			}
		}
	}
	if target.heading > emptyCount {
		for i := singleItem; i < md.Len(); i++ {
			if md.Block(i).Kind == parser.Heading {
				target.heading--
				if target.heading == emptyCount {
					return i
				}
			}
		}
	}
	if strings.HasPrefix(name, introFootnote) {
		for i := singleItem; i < md.Len(); i++ {
			b := md.Block(i)
			if b.Kind == parser.FootnoteDefinition && introFootnote+strconv.Itoa(n.doc.notes[parser.NormalizeLabel(b.Label())]) == name {
				return i
			}
		}
	}
	return introRootSection
}

func (n *introNavigator) mount(section int, text func() string, opt *markdown.Options) *markdown.ViewElement {
	view := markdown.View(text, opt)
	n.views[section] = view
	ui.OnCleanup(func() {
		if n.views[section] == view {
			delete(n.views, section)
		}
	})
	if n.pending != emptyString && n.doc.navigation.targets[n.pending].section == section {
		view.ScrollToAnchor(n.pending)
		n.pending = emptyString
	}
	return view
}

func (p *introPage) outline(d *introDocument) {
	if len(d.navigation.headings) == emptyCount {
		return
	}
	v := p.v
	open := ui.NewSignal(false)
	trigger := iconButton(iconNodeTree, v.tr(keyIntroOutline), func() { open.Set(!open.Peek()) })
	ui.Popover(trigger, open, func(panel ui.Element) {
		panel.Style(menuPanel, detailPopup, s.Width(dip320))
		menuScroll(panel).Style(s.MaxHeight(dip320), s.Overflow(s.Scroll))
		for _, h := range d.navigation.headings {
			ui.Row().Style(rowStyle, s.Shrink(dip0)).Children(func() {
				ui.Button(h.Text).Style(quietButtonStyle, flexible, s.Justify(s.Start), s.Padding(dip4, float32(h.Level)*dip6), s.SingleLine(true)).TooltipTruncated().OnClick(func() {
					open.Set(false)
					if p.navigate != nil {
						p.navigate(introMarker + h.Anchor)
					}
				})
				iconButton(iconClipboard, v.tr(keyIntroCopySection), func() {
					target := url.URL{Path: d.book.Path, Fragment: h.Anchor}
					v.window.WriteClipboard(githubBaseURL + d.book.Repo + introGitBlob + d.book.Ref + pathSlash + target.String())
					open.Set(false)
				})
			})
		}
	})
}
