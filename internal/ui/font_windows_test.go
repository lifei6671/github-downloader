package ui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestWindowsInterfaceFont(t *testing.T) {
	light, dark := themes()
	for _, theme := range []*ui.Theme{light, dark} {
		if !strings.HasPrefix(theme.Font, "Raise Sans,") || !strings.Contains(theme.Font, "Microsoft YaHei UI") {
			t.Fatalf("unexpected font fallback order: %q", theme.Font)
		}
	}
	for _, family := range ui.FontFamilies() {
		if family.Name == "Raise Sans" && family.Registered {
			return
		}
	}
	t.Fatal("Raise Sans was not registered by the application")
}
