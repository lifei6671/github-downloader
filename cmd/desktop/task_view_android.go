package main

import (
	"context"
	"fmt"
	"io"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/network"
)

// docs/design/android/downloads/task-detail-light.html
const (
	taskBusyOpacity   = .55
	taskNeutralLight  = "#F0F2F6"
	taskTransferTitle = "android_transfer_details"
	taskFileTitle     = "android_transfer_file"
	taskAppTitle      = "android_transfer_app"
	taskCopyFailed    = "android_transfer_copy_failed"
	taskCopyHash      = "task_copy_hash"
	taskCopyIcon      = "clipboard"
	taskOfficial      = "official"
	taskRecovery      = "task_recovery"
	taskRelay         = "task_relay"
	taskRemoved       = "relay_removed"
)

var taskNeutral = s.LightDark(s.Hex(taskNeutralLight), s.Hex(ruleDark))

func taskButton[V ui.StringValue, I ui.SVGValue](title V, icon I, bg, fg s.Color) ui.Element {
	return ui.Row().Style(flex, s.Gap(apkGapXS), s.PaddingX(apkGapSM), s.PaddingY(apkGapSM), s.MinHeight(searchFieldHeight), s.Radius(gap), s.Background(bg), pillPress, s.Disabled(s.Opacity(taskBusyOpacity)), s.HitSlopY((touch-searchFieldHeight)/twoLines), s.Align(s.Center), s.Justify(s.Center)).Role(ui.RoleButton).Label(title).Children(func() {
		ui.Icon(icon).ContentTransition(resultChange).Style(s.Width(titleSize), s.Height(titleSize), s.TextColor(fg))
		ui.Text(title).ContentTransition(resultChange).Style(s.Shrink(one), scaledFont(bodySize), s.LineHeight(apkLabelLine), s.FontWeight(s.Medium), s.TextColor(fg))
	})
}

func (p *phone) taskProblem(r transferRow, compact bool) string {
	t := r.task
	if key := mobileTLSLabel(network.TLSFailure(t.Error)); key != emptyString {
		return p.tr(key)
	}
	switch {
	case t.Error == network.ErrBudget.Error():
		return p.tr(labelRate)
	case t.IntegrityFailure():
		return p.tr(labelBadDigest)
	case t.Error == downloader.ReasonCertificate:
		return p.tr(taskCertificate)
	case t.Error == network.ErrNoRange.Error():
		return p.tr(labelNoRange)
	case t.Error == downloader.ReasonPrivateCopy:
		return p.tr(labelDamaged)
	case t.Error == downloader.ReasonSpace || t.Error == downloader.ErrDiskSpace.Error():
		return p.tr(labelSpace)
	case t.Media.Intent || t.Media.Review:
		return p.tr(labelCheckAgain)
	case t.State == downloader.StateUnknown:
		return p.tr(labelUnknown)
	case r.stage() == transferSaveFailed:
		return p.tr(labelSave)
	case t.Error == downloader.ReasonNetwork || t.Error == downloader.ReasonDNS || t.Error == io.ErrUnexpectedEOF.Error() || t.Error == context.DeadlineExceeded.Error():
		if compact {
			return p.tr(labelTaskRetryHint)
		}
		return p.tr(labelNetError)
	}
	if compact {
		return p.tr(labelTaskCheckHint)
	}
	return p.tr(taskRecovery)
}

func (p *phone) taskHeader(row *ui.Signal[transferRow]) {
	t := row.Get().task
	pr := ui.NewMemo(func() project { return p.taskProject(t) })
	ui.Row().Style(line, s.Gap(apkGapSM)).Children(func() {
		app := ui.Row().Style(line, flex)
		if t.Resource.Owner != emptyString && t.Resource.Repo != emptyString {
			app.Role(ui.RoleButton).Label(p.tr(taskAppTitle)).Style(rowPress).OnClick(func() { p.details(pr.Get()) })
		}
		app.Children(func() {
			ui.Image(func() ui.ImageSource { return pr.Get().image() }).Style(s.Width(logoSize), s.Height(logoSize), s.Radius(gap))
			ui.Column().Style(flex, s.Gap(apkGapXS)).Children(func() {
				ui.Text(func() string { return pr.Get().name }).Style(appName).TruncateMiddle()
				if t.Resource.Tag != emptyString {
					ui.Text(t.Resource.Tag).Style(apkMetadata, s.SingleLine(true)).TruncateMiddle()
				}
			})
			if t.Resource.Owner != emptyString && t.Resource.Repo != emptyString {
				iconGlyph(chevron, pad, secondary)
			}
		})
		// The manager mockup owns the failure badge. The detail page
		// retains its controls and displays the failure in the action toast.
		ui.Show(func() bool { return !downloadsFailed.matches(row.Get().stage()) }, func() { p.taskBadge(row) })
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(apkGapSM)).Children(func() {
		ui.Text(func() string { return fileName(row.Get().task) }).Style(transferText, s.SingleLine(false))
		taskProgress(row, apkGapSM)
		p.taskStats(row)
	})
}

func (p *phone) taskSource(source string) string {
	if source == taskOfficial {
		return p.tr(taskOfficial)
	}
	if network.IsCustomRelay(source) {
		for _, choice := range p.app.Preferences().Relays {
			if choice.ID == source {
				return fmt.Sprintf(p.tr(taskRelay), choice.Name)
			}
		}
		return fmt.Sprintf(p.tr(taskRelay), p.tr(taskRemoved))
	}
	if network.IsBuiltinRelay(source) {
		return p.tr(labelBuiltins)
	}
	return p.tr(labelUndetermined)
}

func (p *phone) taskInformation(row *ui.Signal[transferRow]) {
	ui.DynamicOn(func() bool { return row.Get().done() }, func(done bool) {
		if done {
			p.taskIntegrity(row)
		}
		ui.Column().Style(glassCard, s.Padding(pad), s.Gap(gap)).Children(func() {
			title := taskTransferTitle
			if done {
				title = taskFileTitle
			}
			ui.Row().Style(line).Children(func() {
				iconGlyph(folderIcon, titleSize, blue)
				ui.Text(p.tr(title)).Style(detailSectionTitle, flex)
			})
			divider()
			ui.Row().Style(line).Children(func() {
				ui.Text(p.tr(labelTaskChannel)).Style(transferText)
				ui.Text(func() string { return p.taskSource(row.Get().task.Source) }).Style(transferText, flex, s.TextAlign(s.End), s.TextColor(ink))
			})
			ui.Row().Style(line).Children(func() {
				ui.Text(p.tr(labelTaskFolder)).Style(transferText)
				ui.Text(p.tr(labelTaskPath)).Style(transferText, flex, s.TextAlign(s.End), s.TextColor(ink))
			})
			ui.Column().Style(s.Width(s.Fill), s.Gap(apkGapXS)).Children(func() {
				ui.Text(p.tr(labelTaskRelease)).Style(transferText)
				ui.Text(func() string { return row.Get().task.Resource.URL }).Style(apkMetadata, s.SingleLine(false))
			})
		})
		if !done {
			p.taskIntegrity(row)
		}
	})
}

func taskIntegrityLabel(t downloader.Task) string {
	switch {
	case t.IntegrityFailure():
		return labelBadDigest
	case t.Verified():
		return labelDone
	case t.CatalogVerified():
		return labelTaskCatalogVerified
	case t.State == downloader.StateCompleted || t.Resource.SHA256 == emptyString && t.ExpectedSHA256 == emptyString:
		return labelTaskUnverified
	default:
		return labelTaskVerifyLater
	}
}

func (p *phone) taskIntegrity(row *ui.Signal[transferRow]) {
	ui.Column().Style(glassCard, s.Padding(pad), s.Gap(gap)).Children(func() {
		ui.Row().Style(line).Children(func() {
			iconGlyph(shieldIcon, titleSize, blue)
			ui.Text(p.tr(labelIntegrity)).Style(detailSectionTitle, flex)
		})
		ui.DynamicOn(func() string { return taskIntegrityLabel(row.Get().task) }, func(key string) {
			fg := secondary
			switch key {
			case labelDone, labelTaskCatalogVerified:
				fg = successInk
			case labelBadDigest:
				fg = transferRed
			case labelTaskUnverified:
				fg = transferAmber
			}
			ui.Text(p.tr(key)).Style(transferText, s.TextColor(fg), s.FontWeight(s.Semibold))
		})
		// A catalog digest is not an official release digest.
		ui.Show(func() bool { return row.Get().task.Resource.SHA256 != emptyString }, func() {
			divider()
			ui.Text(p.tr(labelDigest)).Style(transferText)
			ui.Text(func() string { return row.Get().task.Resource.SHA256 }).Style(apkMetadata, s.SingleLine(false))
		})
		ui.Show(func() bool { return row.Get().done() && row.Get().task.FinalSHA256 != emptyString }, func() {
			divider()
			feedback := p.actionFeedback(taskCopyHash)
			feedback.confirm = true
			ui.Row().Style(line).Children(func() {
				ui.Text(p.tr(labelTaskHash)).Style(transferText, flex)
				iconButton(p.tr(taskCopyHash), toolSize, func() {
					p.clearActionError(taskCopyHash)
					feedback.run(func(done func(string)) {
						feedback.view.WriteClipboardThen(row.Get().task.FinalSHA256, func(err error) {
							if err != nil {
								done(p.tr(taskCopyFailed))
								return
							}
							done(emptyString)
						})
					})
				}).Disabled(feedback.busy).Children(func() {
					ui.DynamicOn(feedback.transient, func(phase iconPhase) {
						feedbackGlyph(titleSize, phase, func() { iconGlyph(taskCopyIcon, titleSize, blue) })
					})
				})
			})
			ui.Text(func() string { return row.Get().task.FinalSHA256 }).Style(apkMetadata, s.SingleLine(false))
		})
	})
}
