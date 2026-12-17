package ui

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui/markdown/parser"
)

//go:embed github_emoji.json
var emojiData []byte

const (
	emojiPattern   = `:[a-z0-9_+-]+:`
	emojiDelimiter = ":"
	emojiEscape    = '\\'
	emojiCodeOpen  = "<code>"
	emojiCodeClose = "</code>"
	emojiFirst     = 0
	emojiNext      = 1
	emojiAll       = -1
)

var emojiToken = regexp.MustCompile(emojiPattern)
var emojiAliases = sync.OnceValue(func() map[string]string {
	var aliases map[string]string
	if err := json.Unmarshal(emojiData, &aliases); err != nil {
		panic(err)
	}
	return aliases
})

// Expand only source spans the same Markdown parser used by the view marked
// as visible text. Keep the stored release, code, and link targets intact.
func renderEmoji(src string) string {
	if !emojiToken.MatchString(src) {
		return src
	}
	doc := parser.Parse(src)
	aliases := emojiAliases()
	var result strings.Builder
	var copied int
	for block := emojiFirst; block < doc.Len(); block++ {
		nodes := doc.Inlines(block)
		inCode := false
		for i := emojiFirst; i < len(nodes); i++ {
			node := nodes[i]
			if node.Auto || node.Kind == parser.Image {
				i = node.Next - emojiNext
				continue
			}
			if node.Kind == parser.HTML {
				if strings.EqualFold(node.Text, emojiCodeOpen) {
					inCode = true
				}
				if strings.EqualFold(node.Text, emojiCodeClose) {
					inCode = false
				}
			}
			if inCode || node.Kind != parser.Text {
				continue
			}
			for _, span := range emojiToken.FindAllStringIndex(src[node.Start:node.End], emojiAll) {
				start, end := node.Start+span[emojiFirst], node.Start+span[emojiNext]
				if start < copied || start > emojiFirst && src[start-emojiNext] == emojiEscape {
					continue
				}
				symbol, ok := aliases[src[start+len(emojiDelimiter):end-len(emojiDelimiter)]]
				if !ok {
					continue
				}
				result.WriteString(src[copied:start])
				result.WriteString(symbol)
				copied = end
			}
		}
	}
	if copied == emojiFirst {
		return src
	}
	result.WriteString(src[copied:])
	return result.String()
}
