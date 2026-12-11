package main

import (
	"context"
	"log"

	"github.com/egoist/mygo"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/ui"
	"github.com/lifei6671/github-downloader/locales"
)

func main() {
	a, err := app.Open(context.Background(), "", false)
	if err != nil {
		mygo.App.WhenReady(func() { mygo.Dialog.Error(locales.T("zh-Hans", "error"), err.Error()); mygo.App.Quit() })
		if runErr := mygo.App.Run(); runErr != nil {
			log.Print(runErr)
		}
		return
	}
	err = ui.Run(a)
	closeErr := a.Close()
	if err != nil {
		log.Print(err)
	}
	if closeErr != nil {
		log.Print(closeErr)
	}
}
