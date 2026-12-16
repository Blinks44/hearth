package ui

import (
	"cmp"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/locales"
)

type issueSeverity uint8

const (
	issueWarning issueSeverity = iota
	issueDanger
)

// rowIssue describes a table row's warning or failure details shown via a
// compact icon indicator beside the status cell, keeping all rows the same
// height. Hover shows a rich tooltip card; clicking opens an interactive
// popover with selectable text and an optional action button.
type rowIssue struct {
	key         string
	label       string
	severity    issueSeverity
	title       string
	body        string
	actionLabel string
	onAction    func()
}

// workloadStatusIssue renders a status pill with an optional compact issue
// indicator right next to it, keeping single-line row height.
func (a *App) workloadStatusIssue(label string, bg, fg s.Color, issue *rowIssue) {
	ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
		tipIfTruncated(aiTag(label, bg, fg).Style(s.Shrink(1), s.MinWidth(0), s.MaxWidth(s.Percent(100))), label)
		a.rowIssueBadge(issue)
	})
}

var (
	colorIssueWarnHoverBg   = s.LightDark(lightPalette.WarningSoft.Mix(lightThemeColors.warning, 0.14), darkPalette.WarningSoft.Mix(darkThemeColors.warning, 0.14))
	colorIssueDangerHoverBg = s.LightDark(lightPalette.DangerSoft.Mix(lightThemeColors.danger, 0.14), darkPalette.DangerSoft.Mix(darkThemeColors.danger, 0.14))
	colorIssueCardShadow    = s.LightDark(s.RGBA(0x2A, 0x1E, 0x10, 0.14), s.RGBA(0, 0, 0, 0.48))

	rowIssueCardStyle = s.Of(
		s.Direction(s.Vertical),
		s.MinWidth(220), s.MaxWidth(332),
		s.Padding(10, 12), s.Gap(6), s.Radius(10),
		s.Background(s.Palette.Background),
		s.BorderWidth(1), s.BorderColor(pal.Divider),
		s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: colorIssueCardShadow}),
	)

	rowIssuePopoverInnerStyle = s.Of(
		s.MinWidth(220), s.MaxWidth(332),
		s.Padding(4, 6), s.Gap(6),
	)
)

// compactStatus renders a compact 20×20 status dot or alert badge for narrow
// split-view lists so names keep the horizontal space a text pill would take.
// Hovering shows the full status text; problems with details reuse rowIssueBadge.
func (a *App) compactStatus(label string, _, fg s.Color, issue *rowIssue) {
	if issue != nil && (issue.title != "" || issue.body != "") {
		ui.Row().Style(s.Align(s.Center), s.Justify(s.Center), s.Width(20), s.Height(20)).Children(func() {
			a.rowIssueBadge(issue)
		})
		return
	}
	box := ui.Box().Style(s.Width(20), s.Height(20), s.Align(s.Center), s.Justify(s.Center)).Tooltip(label)
	switch fg {
	case pal.DangerText, lightPalette.DangerText, darkPalette.DangerText:
		box.Style(s.Radius(6), s.Background(pal.DangerSoft), s.BorderWidth(1), s.BorderColor(s.Palette.Danger.Alpha(0.28))).Children(func() {
			ui.Icon(Icon("circle-alert")).Style(s.Width(12), s.Height(12), s.TextColor(pal.DangerText))
		})
	case pal.WarningText, lightPalette.WarningText, darkPalette.WarningText:
		box.Style(s.Radius(6), s.Background(pal.WarningSoft), s.BorderWidth(1), s.BorderColor(s.Palette.Warning.Alpha(0.28))).Children(func() {
			ui.Icon(Icon("triangle-alert")).Style(s.Width(12), s.Height(12), s.TextColor(pal.WarningText))
		})
	case pal.SuccessText, lightPalette.SuccessText, darkPalette.SuccessText:
		box.Children(func() {
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(s.Palette.Success))
		})
	default:
		box.Children(func() {
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(pal.TextFaint.Alpha(0.45)))
		})
	}
}

// rowIssueBadge renders a compact 20×20 icon trigger that reveals issue details
// in a styled tooltip card on hover and an interactive popover on click.
func (a *App) rowIssueBadge(issue *rowIssue) {
	if issue == nil || (issue.title == "" && issue.body == "") {
		return
	}
	icon, soft, hoverBg, fg, accent := "triangle-alert", pal.WarningSoft, colorIssueWarnHoverBg, pal.WarningText, s.Palette.Warning
	if issue.severity == issueDanger {
		icon, soft, hoverBg, fg, accent = "circle-alert", pal.DangerSoft, colorIssueDangerHoverBg, pal.DangerText, s.Palette.Danger
	}
	open := ui.NewSignal(false)
	activeStyle := s.Of(s.Background(hoverBg), s.BorderColor(accent.Alpha(0.55)))
	label := cmp.Or(issue.label, issue.title, locales.Details())
	tipText := cmp.Or(issue.body, issue.title, label)
	b := ui.ButtonBase().Key("row-issue-"+issue.key).
		Style(
			s.Width(20), s.Height(20), s.Radius(6),
			s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.Background(soft), s.BorderWidth(1), s.BorderColor(accent.Alpha(0.28)),
			s.Hover(activeStyle),
			s.When(open, activeStyle),
			colorFade,
		).
		Label(label).
		OnClick(func() {
			open.Set(!open.Get())
		}).
		Children(func() {
			ui.Icon(Icon(icon)).Style(s.Width(12), s.Height(12), s.TextColor(fg))
		})

	styledPopover(b, open, func() {
		ui.Column().Style(rowIssuePopoverInnerStyle).Children(func() {
			rowIssueCardBody(issue, icon, soft, fg, true, func() {
				open.Set(false)
			})
		})
	})

	ui.TooltipBase(b, tipText, func(tip ui.Element) {
		tip.Style(rowIssueCardStyle)
		rowIssueCardBody(issue, icon, soft, fg, false, nil)
	})
}

func rowIssueCardBody(issue *rowIssue, icon string, soft, fg s.Color, interactive bool, onClose func()) {
	if issue.title != "" {
		ui.Row().Style(s.Gap(7), s.Align(s.Start)).Children(func() {
			ui.Box().Style(s.Width(18), s.Height(18), s.Radius(5), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Background(soft)).Children(func() {
				ui.Icon(Icon(icon)).Style(s.Width(11), s.Height(11), s.TextColor(fg))
			})
			title := ui.Text(issue.title).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(fg), s.Grow(1), s.MinWidth(0))
			if interactive {
				title.Selectable()
			}
		})
	}
	if issue.body != "" {
		body := ui.Text(issue.body).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
		if interactive {
			body.Selectable()
		}
	}
	if interactive && issue.actionLabel != "" && issue.onAction != nil {
		ui.Row().Style(s.Padding(2, 0, 0, 0), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Button(issue.actionLabel).Key("issue-action").Style(s.Height(24), s.NoShrink(true)).OnClick(func() {
				if onClose != nil {
					onClose()
				}
				issue.onAction()
			})
		})
	}
}
