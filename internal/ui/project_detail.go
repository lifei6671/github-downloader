package ui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/github"
)

// Search uses the same inspector as the library without binding a library
// entry or giving the dialog any subscription or collection actions.
func (p *projectSearch) inspector(choice *app.SearchSelection, panel ui.Element) {
	v := p.v
	target := p.target
	release := p.release.Get
	dismiss := func() { p.detail.Set(nil) }
	v.appDialog(panel, func() ui.Element { return p.list.buttons[target] }, dismiss)
	name := choice.Repo
	var description string
	var image *ui.Bitmap
	for _, row := range p.matches.Peek().Items {
		if row.ID != choice.ID {
			continue
		}
		if row.Name != emptyString {
			name = row.Name
		}
		description = row.Description
		if art := v.artUsers[row.EntryID]; row.Owned && art != nil {
			image = art.image.Peek()
		}
		break
	}
	busy := func() bool { return p.choosing.Get() != unsetID }
	ui.Row().Style(rowStyle, s.Gap(dip4), s.MinHeight(dip50), s.Shrink(dip0)).Children(func() {
		inspectorArt(name, func() *ui.Bitmap { return image })
		v.inspectorHeading(name, choice.Owner+pathSlash+choice.Repo, false, release, func() string {
			return v.releaseKind(release())
		})
		trigger := v.inspectorVersion(release, busy, func() bool { return p.tag == emptyString })
		v.releaseMenu(trigger, release, choice, busy, func(item github.Release) {
			p.lookup(choice, app.Project{}, item.Tag, false)
		}, p.choiceFailed, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: dip5})
		v.inspectorLink(release)
		iconButton(keyRefresh, v.tr(keyRefreshPage), func() {
			p.lookup(choice, app.Project{}, p.tag, true)
		}).Disabled(busy)
		iconButton(iconClose, v.tr(keyDismiss), dismiss)
	})
	if description != emptyString {
		ui.Text(renderEmoji(description)).Style(captionStyle, s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
	}
	tab := ui.NewSignal(keyReleaseAssets)
	body := ui.NewMemo(func() string { return release().Body }).Get
	line(func() {
		ui.DynamicOn(func() bool { return strings.TrimSpace(body()) != emptyString }, func(notes bool) {
			if notes {
				v.inspectorTabs([]string{keyReleaseNotes, keyReleaseAssets}, tab)
			} else {
				tab.Set(keyReleaseAssets)
				ui.Text(v.tr(keyReleaseAssets)).Style(headingStyle)
			}
		})
		space()
		ui.Text(func() string { return v.releaseSource(release()) }).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
	})
	v.inspectorPanels(tab, release, body, assetSuggestion{available: func() bool { return false }})
}
