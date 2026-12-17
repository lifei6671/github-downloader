package ui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestWindowsInterfaceFont(t *testing.T) {
	light, dark := themes()
	for _, theme := range []*ui.Theme{light, dark} {
		if !strings.HasPrefix(theme.Font, sampleRaiseSans) || !strings.Contains(theme.Font, sampleMicrosoftYaHeiUI) {
			t.Fatalf(msgUnexpectedFontFallbackOrderQ, theme.Font)
		}
	}
	for _, family := range ui.FontFamilies() {
		if family.Name == raiseSansFamily && family.Registered {
			return
		}
	}
	t.Fatal(msgRaiseSansWasNotRegisteredByThe)
}

const (
	msgRaiseSansWasNotRegisteredByThe = "Raise Sans was not registered by the application"
	msgUnexpectedFontFallbackOrderQ   = "unexpected font fallback order: %q"
	sampleMicrosoftYaHeiUI            = "Microsoft YaHei UI"
	sampleRaiseSans                   = "Raise Sans,"
)
