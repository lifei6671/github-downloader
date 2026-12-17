package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type emojiExample string

const (
	emojiTitle         emojiExample = "## :memo: Release Notes"
	emojiRenderedTitle emojiExample = "## 📝 Release Notes"
	emojiList          emojiExample = "* :bug: **:rocket:** :+1::-1: :heart: :not_an_emoji:"
	emojiRenderedList  emojiExample = "* 🐛 **🚀** 👍👎 ❤️ :not_an_emoji:"
	emojiLinks         emojiExample = "[:memo:](https://example.org/:bug:) <https://example.org/:memo:> https://example.org/:bug:/path"
	emojiRenderedLinks emojiExample = "[📝](https://example.org/:bug:) <https://example.org/:memo:> https://example.org/:bug:/path"
	emojiLiteral       emojiExample = "`:memo:` and <code>:memo:</code> and \\:memo:\n\n~~~go\n:memo:\n~~~\n\n    :memo:\n\n<!-- :memo: -->"
	emojiTable         emojiExample = "| Status |\n| --- |\n| :white_check_mark: |"
	emojiRenderedTable emojiExample = "| Status |\n| --- |\n| ✅ |"
	emojiRef           emojiExample = "[:memo:][docs]\n\n[docs]: https://example.org/:memo:"
	emojiRenderedRef   emojiExample = "[📝][docs]\n\n[docs]: https://example.org/:memo:"
	emojiTitleText                  = "📝 Release Notes"
	emojiSampleRepo                 = "SagerNet/sing-box"
	emojiSampleVersion              = "v1.15.0-beta.1"
	emojiSampleBody                 = "\n\n* Add IKEv2 client and server support\n* Improve MASQUE client interoperability\n* Fixes and improvements"
	emojiScreen                     = "release-emoji.png"
	emojiCardCount                  = 2
)

func TestMarkdownEmoji(t *testing.T) {
	for _, tc := range []struct{ source, want emojiExample }{
		{emojiTitle, emojiRenderedTitle},
		{emojiList, emojiRenderedList},
		{emojiLinks, emojiRenderedLinks},
		{emojiLiteral, emojiLiteral},
		{emojiTable, emojiRenderedTable},
		{emojiRef, emojiRenderedRef},
	} {
		if got := renderEmoji(string(tc.source)); got != string(tc.want) {
			t.Fatal(tc.source, got, tc.want)
		}
	}
}

func TestReleaseEmojiView(t *testing.T) {
	tt, v := categoryFixture(t, false)
	tt.SetReduceMotion(true)
	cards := sampleCards(emojiCardCount)
	c := &cards[emojiFirst]
	c.Repo = emojiSampleRepo
	c.Latest.Tag = emojiSampleVersion
	c.Latest.Prerelease = true
	c.Latest.Body = string(emojiTitle) + emojiSampleBody
	c.Latest.LegacyOrder = true
	c.Checked = time.Now()
	v.cards.Set(cards)
	v.inspecting.Set(appInspection{id: c.ID, tab: keyReleaseNotes})
	tt.Frame()
	tt.Advance(time.Second)
	if dir := os.Getenv(testStitchPreview); dir != emptyString {
		savePreview(t, filepath.Join(dir, emojiScreen), tt.Image())
	}
	if !tt.HasText(emojiTitleText) || !tt.HasText(v.tr(keyLastPreview)()+doubleSpace+c.Latest.Tag) ||
		tt.HasText(fmt.Sprintf(appLatestTagFormat, c.Latest.Tag, v.tr(keyLatestTag)())) {
		t.Fatal(tt.Texts())
	}
}
