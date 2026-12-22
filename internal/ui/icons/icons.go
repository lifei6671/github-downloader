// Package icons contains Remix Icon 4.8.0 assets (see LICENSE).
package icons

import (
	"embed"
	"github.com/egoist/mygo/ui"
)

//go:embed *.svg
var files embed.FS

func Must(name string) *ui.SVG {
	return load(name + lineIconSuffix)
}
func Filled(name string) *ui.SVG {
	return load(name + fillIconSuffix)
}
func load(file string) *ui.SVG {
	data, err := files.ReadFile(file)
	if err != nil {
		panic(err)
	}
	icon, err := ui.ParseSVG(data)
	if err != nil {
		panic(err)
	}
	return icon
}
