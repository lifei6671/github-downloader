package ui

import (
	_ "embed"
	"log"

	"github.com/egoist/mygo/ui"
)

//go:embed fonts/RaiseSans.ttf
var raiseSans []byte

// Register once before any window measures text, including the tray preview.
func init() {
	if err := ui.RegisterFont(raiseSans, raiseSansFamily); err != nil {
		log.Printf("register Raise Sans, using system fonts: %v", err)
	}
}
