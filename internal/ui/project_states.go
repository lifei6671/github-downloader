package ui

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	keyProjectGuide          = "project_guide"
	keyProjectExamples       = "project_examples"
	keyProjectEmptyHint      = "project_empty_hint"
	keyProjectEditQuery      = "project_edit_query"
	keyProjectFailed         = "project_failed"
	keyProjectUnreachable    = "project_unreachable"
	keyProjectConnectionHint = "project_connection_hint"
	keyProjectDetails        = "project_error_details"
	keyProjectSearchRetry    = "project_search_retry"
	keyProjectDiagnostics    = "project_diagnostics"
	projectErrorFormat       = "%s  %s"
	projectAPIEndpoint       = apiHost + ":443"
	projectExampleOBS        = "obsproject/obs-studio"
	projectExampleNeovim     = "neovim/neovim"
	projectExampleScrcpy     = "Genymobile/scrcpy"
	projectExamplePowerToys  = "microsoft/PowerToys"
)

type searchErrorCode string

const (
	searchTimeout     searchErrorCode = "ERR_CONNECTION_TIMED_OUT"
	searchDNS         searchErrorCode = "ERR_NAME_NOT_RESOLVED"
	searchConnect     searchErrorCode = "ERR_CONNECTION_FAILED"
	searchInterrupted searchErrorCode = "ERR_CONNECTION_CLOSED"
)

type projectNotice struct {
	title, message string
	code           searchErrorCode
}

// Show only recognized causes and the public endpoint. Transport errors can
// contain the query URL, account details or a user's proxy address.
func (p *projectSearch) searchFailure(err error) projectNotice {
	n := projectNotice{title: keyProjectFailed, message: p.failure(err, true)}
	var status *network.StatusError
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var transport net.Error
	switch {
	case quotaLimited(err), errors.As(err, &status):
		return n
	case network.IsProxyFailure(err), errors.As(err, &cert), errors.Is(err, network.ErrSyntheticDNS):
		n.title = keyProjectUnreachable
		return n
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &transport) && transport.Timeout():
		n.code = searchTimeout
	case errors.As(err, &dns):
		n.code = searchDNS
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		n.code = searchInterrupted
	case errors.As(err, &transport), errors.Is(err, network.ErrOAuthTransport):
		n.code = searchConnect
	default:
		return n
	}
	n.title = keyProjectUnreachable
	return n
}

func projectStateIcon(symbol string, ink, fill s.Color) {
	ui.Box().AccessHidden(true).Style(s.Width(dip56), s.Height(dip56), s.Radius(dip16), hairline,
		s.BorderColor(ink.Alpha(ratio0p25)), s.Background(fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Icon(icons.Must(symbol)).Style(s.Width(dip24), s.Height(dip24), s.TextColor(ink))
	})
}

func projectStateText(title, description func() string) {
	ui.Text(title).Style(s.FontSize(fontSize16Project), s.FontWeight(s.Regular), s.TextAlign(s.Center), s.Margin(dip16, dip0, dip8))
	ui.Text(description).Style(captionStyle, s.Width(s.Fill), s.MaxWidth(dip456), s.TextAlign(s.Center))
}

func (p *projectSearch) startPanel() {
	v := p.v
	ui.Column().Style(pageFill, s.Justify(s.Center), s.Align(s.Center), s.Padding(dip0, dip16)).Children(func() {
		projectStateIcon(iconSearch, accentText, projectBadgeFill)
		projectStateText(func() string {
			if app.ClassifySearch(v.input.Get()).Kind == app.SearchKeyword {
				return v.tr(keyProjectPrompt)()
			}
			return v.tr(keyQueryEmpty)()
		}, v.tr(keyProjectGuide))
		ui.Row().Style(rowStyle, s.Wrap(true), s.Justify(s.Center), s.Margin(dip22, dip0, dip0)).Children(func() {
			ui.Text(v.tr(keyProjectExamples)).Style(captionStyle)
			for _, repo := range [...]string{projectExampleOBS, projectExampleNeovim, projectExampleScrcpy, projectExamplePowerToys} {
				v.ioButton(func() string { return repo }, func() { v.queryRelease(repo) }).
					Style(quietButtonStyle, hairline, s.Background(insetColor), s.Font(monospaceFont), s.FontSize(fontSize12),
						s.Height(dip28), s.Radius(dip14), s.Padding(dip0, dip12), s.Shrink(dip0),
						s.Hover(s.Background(projectBadgeFill), s.TextColor(accentText))).
					Disabled(func() bool { return v.querying.Get() || p.loading.Get() != emptyCount })
			}
		})
	})
}

func projectStateActions(render func(s.Attr)) {
	ui.Row().Style(s.Align(s.Center), s.Gap(dip12), s.Margin(dip20, dip0, dip0)).Children(func() {
		render(s.Of(s.Height(dip36), s.Radius(dip7), s.Padding(dip0, dip15)))
	})
}

func (p *projectSearch) focusAndSelectAll() {
	p.field.Focus()
	p.field.SetTextSelection(firstIndex, utf8.RuneCountInString(p.v.input.Peek()))
}

func (p *projectSearch) noMatchesPanel() {
	v := p.v
	ui.Column().Style(pageFill, ui.LiveOpacity(p.arrival), s.Justify(s.Center), s.Align(s.Center), s.Padding(dip0, dip16)).Children(func() {
		projectStateIcon(iconSearch, accentText, projectBadgeFill)
		projectStateText(v.tr(keyProjectEmpty), func() string {
			if p.matches.Get().Suggestion == emptyString && !p.input.Literal && !strings.Contains(p.input.Term, singleSpace) {
				return v.tr(keyProjectSplit)()
			}
			return v.tr(keyProjectEmptyHint)()
		})
		projectStateActions(func(button s.Attr) {
			ui.Button(v.tr(keyProjectEditQuery)).Style(primaryStyle, button).OnClick(p.focusAndSelectAll)
			ui.Show(func() bool { return p.matches.Get().Suggestion != emptyString }, func() {
				p.suggestionButton(s.Of(controlStyle, button))
			})
		})
	})
}

func (p *projectSearch) failurePanel() {
	v := p.v
	ui.Column().Style(pageFill, s.Justify(s.Center), s.Align(s.Center), s.Padding(dip0, dip16)).Children(func() {
		projectStateIcon(iconErrorWarning, s.Palette.Danger, pair(symbolLightHex, symbolDarkHex))
		projectStateText(func() string { return v.tr(p.notice.Get().title)() }, func() string {
			n := p.notice.Get()
			if n.code == searchTimeout || n.code == searchConnect {
				return v.tr(keyProjectConnectionHint)()
			}
			return n.message
		})
		ui.Show(func() bool { return p.notice.Get().code != emptyString }, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(dip6), s.Background(insetColor), hairline, s.Radius(dip6),
				s.Padding(dip7, dip12), s.Margin(dip14, dip0, dip0)).Children(func() {
				ui.Text(v.tr(keyProjectDetails)).Style(captionStyle)
				ui.Text(func() string { return fmt.Sprintf(projectErrorFormat, p.notice.Get().code, projectAPIEndpoint) }).
					Style(captionStyle, s.Font(monospaceFont))
			})
		})
		projectStateActions(func(button s.Attr) {
			v.ioAction(keyRefresh, v.tr(keyProjectSearchRetry), func() { p.fetch(firstMenuPage) }).
				Style(primaryStyle, releaseAction, button).Disabled(func() bool { return p.loading.Get() != emptyCount })
			ui.Show(func() bool { return p.notice.Get().title == keyProjectUnreachable }, func() {
				ui.Button(v.tr(keyProjectDiagnostics)).Style(controlStyle, button).OnClick(func() { v.page.Set(pageDiagnostics) })
			})
		})
	})
}
