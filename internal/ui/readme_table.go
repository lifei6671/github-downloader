package ui

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/lifei6671/github-downloader/internal/readme"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	introTableTag      = "<table"
	introTableEnd      = "</table>"
	introColumnPadding = dip6
	introMaxColspan    = 1000 // HTML limit for a single cell
)

type introTable struct {
	columns int
	spans   [][]int // one width per physical cell, grouped by row
	cells   [][]introPiece
	styles  []introCellStyle
}

type introRendering struct {
	text     string
	tables   [][]string
	partial  bool
	sections []introSectionText
}

// A blank line ends a Markdown HTML block, even inside a table. Only join
// through a matching HTML block at the same level, never a fenced example.
func (d *introDocument) htmlGrid(doc *parser.Document, i int, raw string) (int, bool) {
	start := strings.ToLower(strings.TrimSpace(raw))
	if !strings.HasPrefix(start, introTableTag) {
		return i, false
	}
	if strings.Contains(start, introTableEnd) {
		return i, d.htmlTable(raw)
	}
	first := doc.Block(i)
	for j := first.Next; j < doc.Len(); j = doc.Block(j).Next {
		block := doc.Block(j)
		if block.Parent != first.Parent {
			break
		}
		if block.Kind != parser.HTMLBlock {
			continue
		}
		part := strings.ToLower(doc.Lines(j))
		if strings.Contains(part, introTableTag) {
			break
		}
		if strings.Contains(part, introTableEnd) {
			return j, d.htmlTable(doc.Source()[first.Start:block.End])
		}
	}
	return i, false
}

// A standalone HTML grid can contain images and paragraphs in a single
// cell. Keep those cells separate from the surrounding Markdown stream.
func (d *introDocument) htmlTable(raw string) bool {
	raw = strings.TrimSpace(raw)
	if len(raw) < len(introTableTag) || !strings.EqualFold(raw[:len(introTableTag)], introTableTag) || !strings.HasSuffix(strings.ToLower(raw), introTableEnd) {
		return false
	}
	nodes, err := html.ParseFragment(strings.NewReader(raw), &html.Node{Type: html.ElementNode, DataAtom: atom.Body, Data: atom.Body.String()})
	if err != nil || len(nodes) != singleItem || nodes[firstIndex].DataAtom != atom.Table {
		return false
	}
	var cells []*html.Node
	var caption *html.Node
	var table introTable
	// Reserve a spanning cell's columns in following rows. Render its
	// content once, without inventing repeated links or image requests.
	type occupiedCell struct{ width, until int }
	occupied := map[int]occupiedCell{}
	for node := range nodes[firstIndex].Descendants() {
		switch node.DataAtom {
		case atom.Table:
			return false
		case atom.Caption:
			caption = node
		case atom.Tr:
			var spans []int
			var width int
			row := len(table.spans)
			reserve := func() {
				for reserved := occupied[width]; reserved.until > row; reserved = occupied[width] {
					spans = append(spans, reserved.width)
					cells = append(cells, nil)
					width += reserved.width
				}
			}
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				if child.DataAtom != atom.Td && child.DataAtom != atom.Th {
					continue
				}
				reserve()
				span, rows := singleItem, singleItem
				for _, attr := range child.Attr {
					if attr.Key == atom.Colspan.String() {
						if n, err := strconv.Atoi(strings.TrimSpace(attr.Val)); err == nil && n > singleItem {
							span = min(n, introMaxColspan)
						}
					} else if attr.Key == atom.Rowspan.String() {
						if n, err := strconv.Atoi(strings.TrimSpace(attr.Val)); err == nil && n > singleItem {
							rows = n
						}
					}
				}
				if rows > singleItem {
					occupied[width] = occupiedCell{span, row + rows}
				}
				cells = append(cells, child)
				spans = append(spans, span)
				width += span
			}
			reserve()
			if width == emptyCount || table.columns != emptyCount && table.columns != width {
				return false
			}
			table.columns = width
			table.spans = append(table.spans, spans)
		}
	}
	if table.columns == emptyCount {
		return false
	}
	// Use the regular token filter, language discovery and gallery. Only
	// the output pieces are local to a cell.
	if caption != nil {
		var htmlCaption strings.Builder
		html.Render(&htmlCaption, caption)
		d.html(htmlCaption.String(), false)
	}
	outer := d.pieces
	outerCenter, outerStart, outerRight := d.centered, d.startCenter, d.right
	d.cellDepth++
	for _, cell := range cells {
		if cell == nil {
			table.cells = append(table.cells, nil)
			table.styles = append(table.styles, introCellStyle{})
			continue
		}
		var body strings.Builder
		for child := cell.FirstChild; child != nil; child = child.NextSibling {
			html.Render(&body, child)
		}
		d.pieces = nil
		d.centered, d.startCenter, d.right = false, false, false
		style := introCellStyle{header: cell.DataAtom == atom.Th}
		for _, attr := range cell.Attr {
			switch attr.Key {
			case introAlign:
				d.centered = strings.EqualFold(attr.Val, introCenter)
				d.right = strings.EqualFold(attr.Val, introAlignRight)
				d.startCenter = d.centered || d.right
			case introVertical:
				style.vertical = strings.ToLower(attr.Val)
			case introWidth:
				if strings.HasSuffix(attr.Val, introPercent) {
					style.width, _ = strconv.Atoi(strings.TrimSuffix(attr.Val, introPercent))
				}
			}
		}
		table.styles = append(table.styles, style)
		content := body.String()
		if strings.Contains(content, introParagraph) || strings.Contains(content, introLinkOpen) {
			d.markdown(strings.TrimSpace(content), true)
		} else {
			d.html(strings.TrimSpace(content), true)
		}
		table.cells = append(table.cells, d.pieces)
		d.centered, d.startCenter, d.right = false, false, false
	}
	d.cellDepth--
	d.centered, d.startCenter, d.right = outerCenter, outerStart, outerRight
	d.pieces = outer
	d.raw(fmt.Sprintf(introImageFormat, introTablePrefix, len(d.tables)))
	d.tables = append(d.tables, table)
	return true
}

func (d *introDocument) render(results readme.Translation) *introRendering {
	out := &introRendering{text: renderIntroPieces(d.pieces, results)}
	for _, table := range d.tables {
		cells := make([]string, len(table.cells))
		for i, cell := range table.cells {
			cells[i] = d.withReferences(renderIntroPieces(cell, results), false)
		}
		out.tables = append(out.tables, cells)
	}
	for _, section := range d.sections {
		out.sections = append(out.sections, introSectionText{title: renderIntroPieces(section.title, results), body: d.withReferences(renderIntroPieces(section.body, results), false)})
	}
	return out
}

func (table introTable) view(content func() []string, options *markdown.Options) {
	ui.Column().Role(ui.RoleTable).Style(s.Width(s.Fill)).Children(func() {
		first := firstIndex
		for _, row := range table.spans {
			var total int
			for col := range row {
				total += table.styles[first+col].width
			}
			ui.Row().Role(ui.RoleRow).Style(s.Width(s.Fill), s.Align(s.Stretch)).Children(func() {
				for col, span := range row {
					i := first + col
					style := table.styles[i]
					if total == percentScale && style.width > emptyCount {
						span = style.width
					}
					align := s.Start
					switch style.vertical {
					case introMiddle:
						align = s.Center
					case introBottom:
						align = s.End
					}
					ui.Column().Role(ui.RoleCell).Style(flexible, s.Justify(align), s.When(func() bool { return style.header }, s.Background(insetColor), s.FontWeight(s.Semibold)), s.Grow(float32(span)), s.MinWidth(dip0), s.Overflow(s.Clip), hairline, s.Padding(dip8)).Children(func() {
						markdown.View(func() string { return content()[i] }, options).Style(s.Width(s.Fill), bodyStyle)
					})
				}
			})
			first += len(row)
		}
	})
}

// MyGo sizes each column by its longest cell. Give each table its own
// width budget so wrapping adapts to the reading column, including on resize.
func introPipeTable(doc *parser.Document, i int, options func() *markdown.Options) {
	block := doc.Block(i)
	columns := len(block.Align)
	source := doc.Source()[block.Start:block.End]
	box := ui.Column().Style(s.Width(s.Fill))
	size := box.Size()
	box.Children(func() {
		ui.DynamicOn(func() float32 { return size.Get().Width }, func(width float32) {
			if width <= dip0 {
				return
			}
			opt := options()
			constraints := &markdown.Theme{FontSize: bodyFontSize}
			constraints.TableCellPadding[firstIndex] = introColumnPadding / bodyFontSize
			constraints.TableMaxColumn = max(float32(dip1), (width/float32(columns)-dip2*introColumnPadding-dip2)/bodyFontSize)
			opt.Theme = constraints
			markdown.View(source, opt).Style(s.Width(s.Fill), bodyStyle)
		})
	})
}

const (
	introVertical = "valign"
	introMiddle   = "middle"
	introBottom   = "bottom"
)

type introCellStyle struct {
	header   bool
	vertical string
	width    int
}

// Leave ordinary pipe tables to MyGo. Blocks inside a cell need their own
// stream so a picture's paragraph boundaries cannot terminate the row.
func richPipeTable(doc *parser.Document, i int) bool {
	for j := i + singleItem; j < doc.Block(i).Next; j++ {
		for _, in := range doc.Inlines(j) {
			switch in.Kind {
			case parser.Image, parser.FootnoteRef:
				return true
			case parser.HTML:
				if strings.HasPrefix(strings.ToLower(in.Text), introImgStart) {
					return true
				}
			case parser.Link:
				if strings.HasSuffix(doc.Source()[in.Start:in.End], introEndBracket) {
					return true
				}
			}
		}
	}
	return false
}

func (d *introDocument) pipeGrid(doc *parser.Document, i int) {
	outer := d.pieces
	table := introTable{columns: len(doc.Block(i).Align)}
	d.cellDepth++
	for row := range doc.Children(i) {
		var spans []int
		for col := range doc.Children(row) {
			b := doc.Block(col)
			d.pieces = nil
			if len(spans) < table.columns {
				switch doc.Block(i).Align[len(spans)] {
				case parser.AlignCenter:
					d.raw(introCenterMark)
				case parser.AlignRight:
					d.raw(introRightMark)
				}
			}
			end := d.inlines(doc, col, b.Start, true)
			if end < b.End {
				d.raw(doc.Source()[end:b.End])
			}
			table.cells = append(table.cells, d.pieces)
			table.styles = append(table.styles, introCellStyle{header: doc.Block(row).Header})
			spans = append(spans, singleItem)
		}
		table.spans = append(table.spans, spans)
	}
	d.cellDepth--
	d.pieces = outer
	d.raw(fmt.Sprintf(introImageFormat, introTablePrefix, len(d.tables)))
	d.tables = append(d.tables, table)
}
