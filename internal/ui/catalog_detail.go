package ui

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
)

type catalogHistory struct {
	rows []github.Release
	page int
	more bool
}

const catalogSeparator = ", "

func (d *catalogUI) status(result catalog.Result) string {
	switch result.Status {
	case catalog.Ambiguous:
		return d.v.tr(catAmbiguous)()
	case catalog.NoMatch:
		return d.v.tr(catNoMatch)()
	case catalog.NoRule:
		return d.v.tr(catNoRule)()
	}
	return fmt.Sprintf(d.v.tr(catCount)(), result.Count)
}
func differs(display catalog.Display, plan app.CatalogPlan) bool {
	if display.Release == nil || display.Release.Tag != plan.Tag || display.Release.ID != fmt.Sprint(plan.ReleaseID) {
		return true
	}
	if plan.Choice.Profile == emptyString {
		return false
	}
	for _, r := range display.Profiles {
		if r.ID != plan.Choice.Profile {
			continue
		}
		if r.Group != plan.Result.Group || r.Count != plan.Result.Count || r.Status != plan.Result.Status {
			return true
		}
		for _, sample := range r.Assets {
			if !slices.ContainsFunc(plan.Files, func(f app.CatalogFile) bool {
				return len(f.Rules) != emptyCount && fmt.Sprint(f.Asset.ID) == sample.ID && f.Asset.Name == sample.Name && f.Asset.Size == sample.Size
			}) {
				return true
			}
		}
		return false
	}
	return true
}

func (v *desktopShell) catalogLabel(data string, locked bool) string {
	var o app.CatalogOrigin
	if data == emptyString || json.Unmarshal([]byte(data), &o) != nil {
		return emptyString
	}
	label := fmt.Sprintf(v.tr(catSource)(), o.Source, o.Revision)
	if locked {
		label += tripleSpace + v.tr(catLocked)()
	}
	return label
}
