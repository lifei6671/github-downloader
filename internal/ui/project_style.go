package ui

import (
	s "github.com/egoist/mygo/style"
	"github.com/lifei6671/github-downloader/internal/app"
)

const (
	fontSize16Project         = 16
	projectHeaderLight        = "#FAFAFF"
	projectHeaderDark         = "#1E1F2A"
	projectBlueLight          = "#E6EDFE"
	projectBlueDark           = "#1B2A54"
	projectAmberLight         = "#FEECC8"
	projectAmberDark          = "#3F2700"
	projectMintLight          = "#D6F1E3"
	projectMintDark           = "#113B29"
	projectMintInk            = "#193B2D"
	projectMintBright         = "#83E3B4"
	projectPurpleLight        = "#EBE9FE"
	projectPurpleDark         = "#2A1C57"
	projectPurpleInk          = "#5746AF"
	projectPurpleBright       = "#BAA7FF"
	projectGold               = "#FFB224"
	projectRustDot            = "#E4A27F"
	projectPinkDot            = "#E93D82"
	projectTypeScriptDot      = "#3184D8"
	projectPythonDot          = "#3B82A1"
	projectGoDot              = "#00A2C7"
	projectLanguageRust       = "Rust"
	projectLanguageCpp        = "C++"
	projectLanguageTypeScript = "TypeScript"
	projectLanguagePython     = "Python"
	projectLanguageGo         = "Go"
)

var (
	projectHeaderFill = pair(projectHeaderLight, projectHeaderDark)
	projectBadgeFill  = pair(projectBlueLight, projectBlueDark)
	projectPanel      = s.Of(s.Width(s.Fill), hairline, s.Radius(dip16), s.Background(s.Palette.Surface),
		s.Shadow(s.BoxShadow{Y: dip2, Blur: dip5, Color: pair(hex13204412, hex00000040)}))
	projectDivider = s.Of(s.BorderWidth(float32(dip0), dip0, hairlineWidth, dip0), s.BorderColor(separatorColor))
	projectTones   = [...]projectTone{
		{projectBadgeFill, accentText},
		{pair(projectAmberLight, projectAmberDark), pair(hexA75A00, hexFFCA76)},
		{inverse, onInverse},
		{pair(projectMintLight, projectMintDark), pair(projectMintInk, projectMintBright)},
		{pair(projectPurpleLight, projectPurpleDark), pair(projectPurpleInk, projectPurpleBright)},
		{insetColor, s.Palette.TextMuted},
	}
	projectLanguageColors = map[string]s.Color{
		projectLanguageRust:       s.Hex(projectRustDot),
		projectLanguageCpp:        s.Hex(projectPinkDot),
		projectLanguageTypeScript: s.Hex(projectTypeScriptDot),
		projectLanguagePython:     s.Hex(projectPythonDot),
		projectLanguageGo:         s.Hex(projectGoDot),
	}
)

type projectTone struct{ fill, ink s.Color }

// Use the repository key so sorting, scrolling and pagination keep the tint.
func projectMonogram(row app.Project) projectTone {
	return projectTones[uint64(projectKey(row))%uint64(len(projectTones))]
}
