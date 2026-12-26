package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
	"github.com/lifei6671/github-downloader/locales"
)

func (v *desktopShell) toastTop() float32 {
	if v.account.dialog.Get() != nil || v.inspecting.Get().id != unsetID ||
		v.market != nil && (v.market.item.Get() != nil || v.market.quick.Get() != nil) {
		return dip6
	}
	top := titleExtent(v.viewport.Get(), v.window.TitleBar().Get().Height)
	if v.page.Get() == pageLibrary && (v.categories.adding.Get() || v.account.choosing(pageLibrary)) {
		return top + v.layout.Get().top + libraryFormHeight + dip8
	}
	return top + dip4
}

func (v *desktopShell) toastViewport() {
	mainWindow := ui.Current() == v.window
	top := ui.NewSignal[float32](dip12)
	visible := emptyCount
	ui.ToastViewportBase(func(box ui.Element) {
		if mainWindow {
			v.toastBox = box
		}
		// MyGo removes an exiting toast from layout before its last paint.
		// Keep the column centered independently of the remaining children.
		box.PassThrough(true).Style(s.Attach(s.AnchorTop, s.AnchorTop), s.Top(top.Get),
			s.Width(dip440), s.MaxWidth(s.Fill), s.Gap(dip10), s.Align(s.Center))
	}, func(t ui.ToastParts) {
		// Anchor the stack once. Opening or dismissing a dialog must not
		// move an existing notice or its close button under the pointer.
		if mainWindow {
			if visible == emptyCount {
				top.Set(ui.Untrack(v.toastTop))
			}
			visible++
			ui.OnCleanup(func() { visible-- })
		}
		t.Root.Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(dip10), s.Padding(dip9, dip10, dip9, dip12), s.MaxWidth(dip440), s.Radius(dip16),
			s.Background(pair(hexFFFFFFFA, hex242B3AFC)), hairline,
			s.Shadow(s.BoxShadow{Y: dip6, Blur: dip22, Spread: -dip4, Color: pair(hex17295336, hex00000066)}),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionMillis180 * time.Millisecond, Ease: ui.EaseOut}, ExitDuration: motionMillis140 * time.Millisecond}),
			s.Enter(s.Opacity(dip0)), s.Exit(s.Opacity(dip0)))
		fill, ink := navSelectionColor, accentText
		symbol := iconInformation
		switch t.Type {
		case fieldError:
			fill, ink, symbol = pair(symbolLightHex, symbolDarkHex), s.Palette.Danger, iconErrorWarning
		case statusSuccess:
			fill, ink, symbol = pair(hexD8F5E5, hex123C31), s.Palette.Success, iconCheckboxCircle
		}
		ui.Box().Style(s.Width(dip24), s.Height(dip24), s.Radius(dip12), s.Shrink(dip0), s.Align(s.Center), s.Justify(s.Center), s.Background(fill)).Children(func() {
			ui.Icon(icons.Must(symbol)).Style(s.Width(dip16), s.Height(dip16), s.TextColor(ink))
		})
		ui.Text(t.Title).Style(s.TextColor(s.Palette.Text), labelStyle, s.Shrink(flexUnit), s.MinWidth(dip0), s.MaxLines(dip4)).TooltipTruncated()
		if t.Action != emptyString {
			t.ActionButton().Style(quietButtonStyle, labelStyle, s.TextColor(accentText), s.Padding(dip4, dip8), s.Shrink(dip0)).Children(func() { ui.Text(t.Action) })
		}
		closeKey := keyDismiss
		if t.Action != emptyString {
			closeKey = keyCloseNotice
		}
		t.CloseButton().Label(v.tr(closeKey)).Style(quietButtonStyle, s.Width(dip28), s.Height(dip28), s.Radius(dip14), s.Padding(dip7), s.Shrink(dip0)).Children(func() {
			ui.Icon(icons.Must(iconClose)).Style(s.Width(dip14), s.Height(dip14), s.TextColor(s.Palette.TextMuted))
		})
	})
}
func (v *desktopShell) notice(key string) {
	v.window.AddToast(ui.Toast{ID: key, Title: v.tr(key)(), Type: statusSuccess, Timeout: noticeToastTimeout})
}
func (v *desktopShell) alert(text string) {
	v.toastError(operationErrorEvent, text)
}

func (v *desktopShell) toastError(id, text string) {
	target := v.window
	if v.trayWindow != nil {
		target = v.trayWindow
	}
	target.AddToast(ui.Toast{ID: id, Title: text, Type: fieldError, Timeout: errorToastTimeout})
}

func quotaLimited(err error) bool {
	var status *network.StatusError
	return errors.Is(err, network.ErrBudget) || errors.As(err, &status) && status.Status == http.StatusTooManyRequests
}

func errorText(lang string, err error, update bool) string {
	tr := func(k string) string { return locales.T(lang, k) }
	var status *network.StatusError
	var transport *url.Error
	var path *os.PathError
	var dns *net.DNSError
	if reason := network.TLSReason(err); reason != emptyString {
		return tr(string(reason))
	}
	switch {
	case errors.Is(err, network.ErrRelayRange):
		return tr(keyRelayUnsupported)
	case errors.Is(err, network.ErrProxyAddress):
		return tr(keyProxyAddress)
	case errors.Is(err, network.ErrProxyCredentials):
		return tr(keyProxyCredentials)
	case errors.Is(err, network.ErrProxyInsecure):
		return tr(keyProxyInsecure)
	case errors.Is(err, network.ErrProxyConnect):
		return tr(keyProxyConnect)
	case errors.Is(err, network.ErrProxyAuth):
		return tr(keyProxyAuth)
	case errors.Is(err, network.ErrProxyTunnel):
		return tr(keyProxyTunnel)
	case errors.Is(err, network.ErrProxyTargetTLS):
		return tr(keyProxyTLS)
	case errors.Is(err, network.ErrProxyResponse):
		return tr(keyProxyResponse)
	case errors.Is(err, network.ErrProxyActive):
		return tr(keyProxyActiveHint)
	case errors.Is(err, downloader.ErrCancelCleanup):
		return tr(keyCancelCleanupFailed)
	case errors.Is(err, network.ErrSyntheticDNS):
		return tr(keySyntheticDns)
	case errors.Is(err, library.ErrInvalidIcon):
		return tr(keyIconError)
	case quotaLimited(err):
		return tr(keyQuotaExhausted)
	case errors.Is(err, downloader.ErrDiskSpace):
		return tr(keyNoSpace)
	case errors.Is(err, downloader.ErrAssetChanged):
		return tr(keyPendingAssetChanged)
	case errors.Is(err, network.ErrNoRange):
		return tr(keyNoRange)
	case errors.Is(err, github.ErrReleaseWithdrawn):
		return tr(catNoRelease)
	case errors.As(err, &status):
		if status.Status == http.StatusNotFound {
			if update {
				return tr(keyNoPublicRelease)
			}
			return tr(keyResourceMissing)
		}
		key := keyRequestRejected
		switch {
		case status.Status == http.StatusUnauthorized || status.Status == http.StatusForbidden:
			key = keyPermissionDenied
		case status.Status == http.StatusGone:
			key = keyResourceChanged
		case status.Status >= http.StatusInternalServerError:
			key = keyServiceUnavailable
		}
		return fmt.Sprintf(httpErrorFormat, tr(key), status.Status)
	case errors.As(err, &dns):
		return tr(keyCheckDns)
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return tr(keyTransferInterrupted)
	case errors.Is(err, context.DeadlineExceeded):
		return tr(keyTimeout)
	case errors.As(err, &transport):
		return tr(keyNetworkFailed)
	case errors.As(err, &path):
		return tr(keyFileFailed)
	default:
		switch key := catalogProblem(err); key {
		case catStale, catRepo:
			return tr(key)
		}
		return tr(keyErrorUnknown)
	}
}

func checkMessage(lang string, p library.Progress) string {
	tr := func(key string) string { return locales.T(lang, key) }
	issue := p.Issue
	reason := tr(issue.Reason)
	var status *network.StatusError
	var op *net.OpError
	var transport *url.Error
	switch {
	case issue.Reason == keyCheckLimited && issue.RetryAt.IsZero():
		reason = tr(keyQuotaExhausted)
	case issue.Reason != keyRefreshFailed:
	case issue.Cause == nil:
		reason = tr(keyLibraryBackoff)
	case network.TLSReason(issue.Cause) != emptyString, network.IsProxyFailure(issue.Cause), errors.As(issue.Cause, &status):
		reason = errorText(lang, issue.Cause, false)
	case errors.Is(issue.Cause, context.DeadlineExceeded):
		reason = tr(keyTimeout)
	case errors.Is(issue.Cause, network.ErrSyntheticDNS):
		reason = errorText(lang, issue.Cause, false)
	case errors.As(issue.Cause, &op), errors.As(issue.Cause, &transport), errors.Is(issue.Cause, io.EOF), errors.Is(issue.Cause, io.ErrUnexpectedEOF):
		reason = tr(keyNetworkFailed)
	default:
		reason = tr(prefixLibraryFailed + issue.Kind)
	}
	msg := fmt.Sprintf(tr(keyLibraryIssue), p.Failed+p.Waiting, issue.Repo, reason)
	if !issue.RetryAt.IsZero() && issue.Reason != keyIdentityChanged {
		msg += fmt.Sprintf(tr(keyLibraryRetry), issue.RetryAt.Local().Format(clockSecondsLayout))
	}
	return msg
}

const (
	toastSeconds6       = 6
	noticeToastTimeout  = 2 * time.Second
	errorToastTimeout   = 3 * time.Second
	accountToastTimeout = 8 * time.Second
)
