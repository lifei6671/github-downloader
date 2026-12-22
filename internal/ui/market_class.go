package ui

import (
	s "github.com/egoist/mygo/style"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
)

type marketHue string

// Radix Colors 3.0, solid step 11 in both themes.
const (
	marketClassPrefix           = "market_class_"
	legacyMobile                = "mobile"
	legacyMedia                 = "media"
	marketAmber       marketHue = "Amber"
	marketAmberLight            = "#AB6400"
	marketAmberDark             = "#FFCA16"
	marketBlue        marketHue = "Blue"
	marketBlueLight             = "#0D74CE"
	marketCyan        marketHue = "Cyan"
	marketCyanLight             = "#107D98"
	marketCyanDark              = "#4CCCE6"
	marketGreen       marketHue = "Green"
	marketIndigo      marketHue = "Indigo"
	marketIndigoDark            = "#9EB1FF"
	marketOrange      marketHue = "Orange"
	marketOrangeLight           = "#CC4E00"
	marketPink        marketHue = "Pink"
	marketPinkLight             = "#C2298A"
	marketSlate       marketHue = "Slate"
	marketTeal        marketHue = "Teal"
	marketTealLight             = "#008573"
	marketViolet      marketHue = "Violet"
	marketVioletLight           = "#6550B9"
	marketVioletDark            = "#BAA7FF"
)

var marketInks = map[marketHue]s.Color{
	marketAmber:  pair(marketAmberLight, marketAmberDark),
	marketBlue:   pair(marketBlueLight, marketBlue11Dark),
	marketCyan:   pair(marketCyanLight, marketCyanDark),
	marketGreen:  pair(greenLightHex, greenDarkHex),
	marketIndigo: pair(marketIndigo11, marketIndigoDark),
	marketOrange: pair(marketOrangeLight, orangeDarkHex),
	marketPink:   pair(marketPinkLight, pinkDarkHex),
	marketSlate:  pair(marketSlate11Light, marketSlate11Dark),
	marketTeal:   pair(marketTealLight, tealDarkHex),
	marketViolet: pair(marketVioletLight, marketVioletDark),
}

type marketSymbol struct {
	icon string
	ink  s.Color
	name func() string
}

func (v *desktopShell) marketSymbol(view *app.CatalogView, c catalog.Category) marketSymbol {
	mark := marketSymbol{iconBox3, s.Palette.TextMuted, func() string { return c.Name }}
	if c.ID == emptyString {
		mark.name = v.tr(keyUncategorized)
		return mark
	}
	if x, ok := view.MarketClass(c); ok {
		return marketSymbol{x.Icon, marketInks[marketHue(x.Color)], v.tr(marketClassPrefix + c.ID)}
	}
	if view.OfficialMarket() {
		switch c.ID {
		case legacyMobile:
			mark.icon = iconAndroid
		case legacyMedia:
			mark.icon = iconPlay
		}
	}
	return mark
}
