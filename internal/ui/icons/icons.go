// Package icons contains Remix Icon 4.8.0 assets (see LICENSE).
package icons

import (
	"embed"
	"github.com/egoist/mygo/ui"
)

//go:embed *.svg
var files embed.FS

func Must(name string) *ui.SVG {
	data, err := files.ReadFile(name + lineIconSuffix)
	if err != nil {
		panic(err)
	}
	icon, err := ui.ParseSVG(data)
	if err != nil {
		panic(err)
	}
	return icon
}
