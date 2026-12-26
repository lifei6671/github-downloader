package main

import (
	"context"
	"embed"
	"log"

	"github.com/egoist/mygo"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/ui"
	"github.com/lifei6671/github-downloader/locales"
)

// The license keeps the pattern valid in development builds without a ZIP.
//
//go:embed registry-snapshot.*
var desktopMarket embed.FS

func main() {
	// Hand off a second launch before opening the shared download database.
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	a, err := app.Open(context.Background(), emptyString, false)
	if err != nil {
		mygo.App.WhenReady(func() {
			mygo.Dialog.Error(locales.T(languageChinese, fieldError), locales.T(languageChinese, keyStartupFailed))
			mygo.App.Quit()
		})
		if runErr := mygo.App.Run(); runErr != nil {
			log.Printf(startupErrorFormat, runErr)
		}
		return
	}
	a.SetMarketSeed(desktopMarket)
	a.EnableAccount(context.Background())
	err = ui.Run(a)
	closeErr := a.Close()
	if err != nil {
		log.Printf(desktopErrorFormat, err)
	}
	if closeErr != nil {
		log.Printf(shutdownErrorFormat, closeErr)
	}
}

const (
	desktopErrorFormat  = "desktop: %T"
	shutdownErrorFormat = "shutdown: %T"
	startupErrorFormat  = "startup: %T"
)
