package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/lifei6671/github-downloader/internal/readme"
)

const (
	introCompatAnchor = "download-pro"
	introCompatFile   = "https://example.org/get(a)"
	introCompatCover  = "https://example.org/cover.svg"
	introCompatMedia  = "https://example.org/demo.mp4"
	introCompatSource = `<a name="download-pro"></a>

[![Installer](https://example.org/cover.svg)](https://example.org/get(a))

<a href="https://example.org/get(a)">Direct</a>

[![](other.svg)](release.zip)

<video src="https://example.org/demo.mp4"></video>`
	introCompatZip     = "release.zip"
	introCompatCommand = "sudo run --name 'test'\n  echo a & b"
	introCompatCode    = "<pre><code>sudo run --name 'test'\n  echo a &amp; b</code></pre>"
	introCompatList    = "<ul><li>Alpha</li><li>Beta</li></ul><dl><dt>Term</dt><dd>Value</dd></dl><blockquote>Quote</blockquote><hr>After"
	introCompatDetails = "<details><summary>More instructions</summary>\n\nHidden instructions\n\n</details>\n\nVisible instructions"
	introCompatTitle   = "More instructions"
	introCompatHidden  = "Hidden instructions"
	introCompatVisible = "Visible instructions"
	introCompatTables  = "<div><table><tr><td>Left</td><td>Right</td></tr></table><table><tr><td>Next</td></tr></table></div>"
	introCompatPipe    = "| Icon | Docs |\n|---|---|\n| ![Screenshot][image] | [Guide][target] |\n| Extra | Footer |\n\n[image]: picture.png\n[target]: docs/guide.md"
	introCompatFooter  = "Footer"
	introCompatExtra   = "Extra"
)

func compatDocument(source string) *introDocument {
	return parseIntro(readme.Book{Path: introSampleName, Text: source, Ref: introSampleRef, Target: readme.Target{Repo: introSampleRepo}})
}
func TestReadmeRetainsActions(t *testing.T) {
	out := compatDocument(introCompatSource).render(nil).text
	for _, dest := range []string{introCompatAnchor, introCompatFile, introCompatMedia, introCompatZip, introCompatCover} {
		if !strings.Contains(out, dest) {
			t.Error(dest, out)
		}
	}
	if strings.Count(out, introCompatFile) < sampleCount2 {
		t.Error(out)
	}
}

func TestReadmeCompatFragments(t *testing.T) {
	const (
		source    = "# Start\n\n[Jump](#download-pro)\n\n<details><summary>More instructions</summary>\n\n<a id=\"download-pro\"></a>\n\n## Package\n\nHidden instructions\n\n</details>\n\n## Package"
		duplicate = "package-1"
		original  = "Package"
	)
	d := compatDocument(source)
	if len(d.sections) != singleItem || d.navigation.targets[introCompatAnchor].section != firstIndex || d.navigation.targets[duplicate].section != introRootSection {
		t.Fatal(d.navigation)
	}
	for _, tr := range []readme.Translation{nil, {original: introTranslated}} {
		rendered := d.render(tr)
		nav := &introNavigator{doc: d, views: make(map[int]*markdown.ViewElement), open: []*ui.Signal[bool]{ui.NewSignal(false)}}
		tt := ui.NewTester(func() {
			opt := &markdown.Options{AnchorBlock: nav.anchor}
			nav.mount(introRootSection, func() string { return rendered.text }, opt)
			ui.Show(nav.open[firstIndex].Get, func() { nav.mount(firstIndex, func() string { return rendered.sections[firstIndex].body }, opt) })
		}, testDIP820, testDIP600)
		tt.Frame()
		nav.follow(introMarker + introCompatAnchor)
		tt.Advance(time.Second)
		view := nav.views[firstIndex]
		if view == nil || !view.ScrollToAnchor(introCompatAnchor) || !view.ScrollToAnchor(strings.ToLower(original)) || !nav.views[introRootSection].ScrollToAnchor(duplicate) || !tt.HasText(introCompatHidden) {
			t.Fatal(tt.Texts())
		}
	}
}

func TestReadmeCompatTableReferences(t *testing.T) {
	const (
		cells = `<table><caption>Packages</caption><tr><th rowspan="2">System</th><td>

[Guide][ref] See[^guide]

</td></tr><tr><td><a href="#download-pro">Portable</a></td></tr></table>

[ref]: docs/guide.md

[^guide]: Package notes`
		caption = "Packages"
		note    = "#readme-note-1"
	)
	d := compatDocument(cells)
	if len(d.tables) != singleItem || len(d.tables[firstIndex].cells) != sampleCount4 || !strings.Contains(d.original.text, caption) {
		t.Fatal(d.original)
	}
	for _, tr := range []readme.Translation{nil, {introGridGuide: introTranslated}} {
		out := d.render(tr)
		md := introParse(out.tables[firstIndex][secondIndex])
		targets := map[string]bool{}
		for i := singleItem; i < md.Len(); i++ {
			for _, in := range md.Inlines(i) {
				if in.Kind == parser.Link {
					targets[in.Dest] = true
				}
			}
		}
		nav := introNavigator{doc: d}
		if !targets[introGuideLink] || !targets[note] || nav.anchor(introParse(out.text), strings.TrimPrefix(note, introMarker)) < singleItem {
			t.Fatal(out, targets)
		}
	}
}

func TestReadmeCompatMarkup(t *testing.T) {
	const (
		source  = "---\ntitle: Config\n---\n\n:rocket: and `:rocket:`\n\n$z^2$ and $5 each\n\n<em>Italic</em> <ins>Insert</ins> <del>Removed</del> <code>code</code>\n\n~~~mermaid\nA-->B\n~~~"
		rocket  = "🚀"
		alias   = ":rocket:"
		formula = "z^2"
		config  = "title: Config"
		diagram = "A-->B"
		tags    = "<em> <ins> <del> <code>"
		formats = "README.mdown README.mkdn README.md README.markdown"
	)
	for _, file := range strings.Fields(formats) {
		d := parseIntro(readme.Book{Path: file, Text: source})
		out := d.original.text
		md := introParse(out)
		if md.Block(singleItem).Kind != parser.Frontmatter || !strings.Contains(out, config) || !strings.Contains(out, diagram) || strings.Count(out, alias) != singleItem {
			t.Fatal(file, out)
		}
		var emoji, math bool
		for i := singleItem; i < md.Len(); i++ {
			for _, in := range md.Inlines(i) {
				if in.Kind == parser.Text && strings.Contains(in.Text, rocket) {
					emoji = true
				}
				if in.Kind == parser.Math && in.Text == formula {
					math = true
				}
			}
		}
		if !emoji || !math {
			t.Fatal(out, emoji, math)
		}
		for _, tag := range strings.Fields(tags) {
			if !strings.Contains(out, tag) {
				t.Error(tag, out)
			}
		}
	}
}

func TestReadmeCompatResourcePolicy(t *testing.T) {
	const (
		local     = "README.md#Linux"
		fragment  = "#Linux"
		directory = "docs/"
		withQuery = "docs/demo%20one.md?plain=1#L3"
		unsafe    = "javascript:alert(1) file:///private https://name:secret@example.org/ //example.org/x"
	)
	d := compatDocument(introCompatSource)
	var opened, jump string
	p := introPage{host: introHost{open: func(v string) { opened = v }}, navigate: func(v string) { jump = v }}
	for _, dest := range strings.Fields(unsafe) {
		p.open(d.book, dest)
	}
	p.open(d.book, local)
	if jump != fragment || opened != emptyString || len(d.pictures) != emptyCount {
		t.Fatal(jump, opened, d.pictures)
	}
	p.open(d.book, withQuery)
	if !strings.HasSuffix(opened, withQuery) {
		t.Fatal(opened)
	}
	p.open(d.book, directory)
	if !strings.Contains(opened, introGitTree) {
		t.Fatal(opened)
	}
}
func TestReadmeHTMLCodeAndLists(t *testing.T) {
	const joined = "AlphaBeta TermValue QuoteAfter"
	d := compatDocument(introCompatCode + introParagraph + introCompatList)
	out := d.render(nil).text
	md := parser.Parse(out)
	if md.Block(singleItem).Kind != parser.CodeBlock || strings.TrimSuffix(md.Lines(singleItem), lineBreak) != introCompatCommand || strings.Contains(strings.Join(d.text, introSpace), introCompatCommand) {
		t.Fatal(out, d.text)
	}
	for _, s := range strings.Fields(joined) {
		if strings.Contains(out, s) {
			t.Error(out)
		}
	}
}
func TestReadmeTableContent(t *testing.T) {
	d := compatDocument(introCompatTables)
	if len(d.tables) != sampleCount2 {
		t.Error(d.render(nil))
	}
	tt, _ := introFixture(t, introCompatPipe, &introMock{})
	image, ok := tt.AccessNamed(introShot)
	guide, a := tt.Find(introGridGuide)
	footer, b := tt.Find(introCompatFooter)
	extra, c := tt.Find(introCompatExtra)
	if !ok || !a || !b || !c || guide.X <= image.Bounds.X || footer.Y <= guide.Y || extra.Y != footer.Y {
		t.Fatal(image.Bounds, guide, footer, extra, tt.Texts())
	}
}
func TestReadmeFold(t *testing.T) {
	tt, _ := introFixture(t, introCompatDetails, &introMock{})
	if !tt.HasText(introCompatVisible) || tt.HasText(introCompatHidden) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, introCompatTitle)
	tt.Advance(time.Second)
	if !tt.HasText(introCompatHidden) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, introCompatTitle)
	tt.Advance(time.Second)
	if tt.HasText(introCompatHidden) {
		t.Fatal(tt.Texts())
	}
}

func TestReadmeCompatMixedMedia(t *testing.T) {
	const (
		source  = "Before <code>![fake](fake.png)</code> after\n\n[![Screenshot](picture.png) Guide](docs/guide.md)\n\n<details open><summary><a href=\"docs/guide.md\">Guide</a></summary><p>Visible instructions</p></details>"
		example = "fake.png"
	)
	d := compatDocument(source)
	if len(d.pictures) != singleItem || d.pictures[firstIndex].link != introGuideLink || !strings.Contains(d.original.text, introGuideLink) || !strings.Contains(introParse(d.original.text).HTML(), example) {
		t.Fatal(d.pictures, d.original)
	}
	tt, _ := introFixture(t, source, &introMock{})
	links := emptyCount
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleLink && strings.TrimSpace(node.Name) == introGridGuide {
			links++
		}
	}
	if !tt.HasText(introCompatVisible) || links < sampleCount2 {
		t.Fatal(links, tt.Texts())
	}
}

func TestReadmeCompatSourceFallbacks(t *testing.T) {
	const (
		formats   = "README.rst README.textile README.org README.wiki README.pod"
		languages = "math mermaid geojson topojson stl"
		literal   = "source <b>literal</b> "
		link      = "https://example.org/file"
		payload   = "x = y + 1"
		markup    = "&lt;b&gt;literal&lt;/b&gt;"
	)
	for _, file := range strings.Fields(formats) {
		d := parseIntro(readme.Book{Path: file, Text: literal + link})
		html := introParse(d.original.text).HTML()
		if !strings.Contains(html, markup) || !strings.Contains(html, link) {
			t.Fatal(html)
		}
	}
	for _, lang := range strings.Fields(languages) {
		d := compatDocument(introFence + lang + lineBreak + payload + lineBreak + introFence)
		md := introParse(d.original.text)
		if md.Block(singleItem).Kind != parser.CodeBlock || md.Block(singleItem).Info() != lang || md.Lines(singleItem) != payload+lineBreak || len(d.text) != emptyCount {
			t.Fatal(lang, d.original)
		}
	}
}

func TestReadmeCompatEmbeddedImage(t *testing.T) {
	const (
		wrapped = `[<img src="picture.png" alt="Screenshot">](docs/guide.md)`
		sample  = `<pre><code>~~~sh
![fake](other.png)
~~~</code></pre>`
	)
	d := compatDocument(wrapped + introParagraph + sample)
	if len(d.pictures) != singleItem || d.pictures[firstIndex].link != introGuideLink || d.pictures[firstIndex].alt != introShot {
		t.Fatal(d.pictures)
	}
	md := introParse(d.original.text)
	if md.Block(md.Len()-singleItem).Kind != parser.CodeBlock {
		t.Fatal(d.original.text)
	}
}
