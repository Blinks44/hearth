package ui

import (
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// kubeConfigDialog creates a new kubeconfig file from a starter template or
// pasted YAML, proposing a confirmed plan with 0600 permissions and masked
// secrets.
type kubeConfigDialog struct {
	open     bool
	path     string
	mode     int // 0 = starter template, 1 = paste YAML
	template string
	pasted   string

	// Cached parse result for the active text to avoid reparsing YAML on
	// unrelated frames.
	cachedText    string
	cachedSet     bool
	cachedSummary ops.KubeConfigSummary
	cachedErr     error
}

func (d *kubeConfigDialog) parse(text string) (ops.KubeConfigSummary, error) {
	if d.cachedSet && d.cachedText == text {
		return d.cachedSummary, d.cachedErr
	}
	d.cachedText = text
	d.cachedSet = true
	d.cachedSummary, d.cachedErr = ops.ParseKubeConfigYAML(text)
	return d.cachedSummary, d.cachedErr
}

// openKubeConfigCreate opens the create-kubeconfig dialog targeting path.
func (a *App) openKubeConfigCreate(path string) {
	a.kubeConfig = kubeConfigDialog{
		open:     true,
		path:     path,
		mode:     0,
		template: ops.KubeConfigTemplate(),
	}
	a.NotifyKube()
}

// kubeConfigCreateDialog renders the modal for creating a new kubeconfig file.
func (a *App) kubeConfigCreateDialog() {
	d := &a.kubeConfig
	resetClosed := func() {
		if !d.open && (d.pasted != "" || d.cachedText != "" || d.cachedSet) {
			d.pasted = ""
			d.cachedText = ""
			d.cachedSet = false
			d.cachedSummary = ops.KubeConfigSummary{}
			d.cachedErr = nil
		}
	}
	openSig := boundSignal(
		func() bool { a.readKube(); return d.open },
		func(v bool) {
			d.open = v
			resetClosed()
			a.NotifyKube()
		},
	)
	modeSig := boundSignal(
		func() int { a.readKube(); return d.mode },
		func(v int) { d.mode = v; a.NotifyKube() },
	)
	templateSig := boundSignal(
		func() string { a.readKube(); return d.template },
		func(v string) { d.template = v; a.NotifyKube() },
	)
	pastedSig := boundSignal(
		func() string { a.readKube(); return d.pasted },
		func(v string) { d.pasted = v; a.NotifyKube() },
	)
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, 600)
		activeText := func() string {
			a.readKube()
			if d.mode == 1 {
				return d.pasted
			}
			return d.template
		}
		canSubmit := func() bool {
			text := activeText()
			_, parseErr := d.parse(text)
			return a.BuildPlan != nil && d.path != "" && parseErr == nil
		}
		closeDialog := func() {
			d.open = false
			resetClosed()
			a.NotifyKube()
		}
		next := func() {
			if !canSubmit() {
				return
			}
			path, text := d.path, activeText()
			closeDialog()
			a.BuildPlan(func(_ sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
				return ops.KubeConfigCreatePlan(path, tilde(path, a.Home), text)
			}, a.proposeThen(a.refreshKubeConfigAfter))
		}
		ui.Column().Children(func() {
			dialogHeader(locales.KubeConfigDialogTitle(), locales.KubeConfigDialogLead(), "kube-config-x", closeDialog)
			ui.Column().Style(s.Gap(10), s.Padding(16, dialogPadX)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Padding(6, 10), s.Radius(7), s.Align(s.Center), s.BorderWidth(1), s.BorderColor(pal.ControlBorder)).Children(func() {
					ui.Icon(Icon("file-text")).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
					clipped(tilde(d.path, a.Home)).Style(s.Font(FontMono), s.FontSize(12))
				})
				segments("kube-config-mode", modeSig, []segment{
					{locales.KubeConfigModeTemplate(), ""},
					{locales.KubeConfigModePaste(), ""},
				})
				ui.Show(func() bool { a.readKube(); return d.mode == 1 }, func() {
					ui.TextArea(pastedSig).Placeholder(locales.KubeConfigPastePlaceholder()).Key("kube-config-paste").Style(s.Height(220), s.Font(FontMono)).Label(locales.KubeConfigDialogTitle())
				}, func() {
					ui.TextArea(templateSig).Key("kube-config-template").Style(s.Height(220), s.Font(FontMono)).Label(locales.KubeConfigDialogTitle())
				})
				ui.Dynamic(func() {
					text := activeText()
					summary, parseErr := d.parse(text)
					switch {
					case parseErr != nil && d.mode == 1 && strings.TrimSpace(text) == "":
						ui.Text(locales.KubeConfigInvalidEmpty()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					case parseErr != nil:
						ui.Text(parseErr.Error()).Style(s.FontSize(12), s.TextColor(pal.WarningText))
					case len(summary.Contexts) > 0:
						names := strings.Join(summary.Contexts, ", ")
						ui.Text(locales.KubeConfigParsedSummary(len(summary.Contexts), names)).Style(s.FontSize(12), s.TextColor(pal.SuccessText))
					case d.mode == 0:
						ui.Text(locales.KubeConfigTemplateHint()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					default:
						ui.Text(locales.KubeConfigParsedNoContexts()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					}
				})
			})
			dialogFooter(func() {
				ui.Button(locales.Cancel()).Style(s.Height(controlHeight)).OnClick(closeDialog)
				ui.PrimaryButton(locales.Next()).Key("kube-config-next").Style(s.Height(controlHeight)).Disabled(func() bool { return !canSubmit() }).OnClick(next)
			})
		})
	})
}

type kubeCloudHint struct {
	tool, cmd string
}

func kubeCloudHints(cli inventory.CliState) []kubeCloudHint {
	candidates := []kubeCloudHint{
		{tool: "aws", cmd: "aws eks update-kubeconfig --name <cluster>"},
		{tool: "gcloud", cmd: "gcloud container clusters get-credentials <cluster>"},
		{tool: "az", cmd: "az aks get-credentials -g <group> -n <cluster>"},
	}
	var out []kubeCloudHint
	for _, h := range candidates {
		if _, ok := cliCopy(cli, h.tool); ok {
			out = append(out, h)
		}
	}
	return out
}

// kubeEmptyState renders an actionable empty card when kubeconfig has no
// contexts, distinguishing missing files, invalid YAML, and empty valid files.
func (a *App) kubeEmptyState(cli inventory.CliState) {
	c := ui.Current()
	var firstMissing, firstInvalid, firstExisting string
	for _, f := range cli.KubeFiles {
		switch {
		case f.Missing:
			if firstMissing == "" {
				firstMissing = f.Path
			}
		case f.Invalid:
			if firstInvalid == "" {
				firstInvalid = f.Path
			}
		default:
			if firstExisting == "" {
				firstExisting = f.Path
			}
		}
	}
	if firstMissing == "" && firstInvalid == "" && firstExisting == "" && a.Home != "" {
		firstMissing = filepath.Join(a.Home, ".kube", "config")
	}

	allMissing := firstExisting == "" && firstInvalid == "" && firstMissing != ""
	iconName := "file-text"
	iconBg, iconFg := pal.Subtle, s.Palette.TextMuted
	var title, lead string
	switch {
	case allMissing:
		if len(cli.KubeFiles) > 1 {
			title = locales.KubeEmptyMissingManyTitle()
		} else {
			title = locales.KubeEmptyMissingTitle(tilde(firstMissing, a.Home))
		}
		lead = locales.KubeEmptyMissingLead()
	case firstInvalid != "":
		iconName = "triangle-alert"
		iconBg, iconFg = pal.WarningSoft, pal.WarningText
		title = locales.KubeEmptyInvalidTitle()
		lead = locales.KubeEmptyInvalidLead(tilde(firstInvalid, a.Home))
	default:
		title = locales.KubeNoContexts()
		if firstExisting != "" {
			lead = locales.KubeEmptyNoContextsLead(tilde(firstExisting, a.Home))
		} else {
			lead = locales.KubeEmptyMissingLead()
		}
	}

	ui.Column().Children(func() {
		ui.Column().Style(s.Gap(12), s.Padding(20)).Children(func() {
			ui.Row().Style(s.Gap(12), s.Align(s.Start)).Children(func() {
				ui.Box().Style(s.Width(36), s.Height(36), s.NoShrink(true), s.Radius(9), s.Background(iconBg), s.BorderWidth(1), s.BorderColor(pal.Line), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Icon(Icon(iconName)).Style(s.Width(17), s.Height(17), s.TextColor(iconFg))
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.Text(title).Style(s.FontSize(14), s.FontWeight(600))
					ui.Text(lead).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
				})
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.When(narrow, s.Wrap(true))).Children(func() {
				switch {
				case allMissing && a.BuildPlan != nil:
					target := firstMissing
					ui.PrimaryButton(locales.KubeCreateFileButton(tilde(target, a.Home))).Key("kube-empty-create").
						Style(s.Height(controlHeight)).OnClick(func() { a.openKubeConfigCreate(target) })
				case firstInvalid != "" && a.canOpenFile():
					target := firstInvalid
					ui.PrimaryButton(locales.OpenInEditor()).Key("kube-empty-open").
						Style(s.Height(controlHeight)).OnClick(func() { a.openFile(target) })
				case firstExisting != "" && a.canOpenFile():
					target := firstExisting
					ui.PrimaryButton(locales.OpenInEditor()).Key("kube-empty-open").
						Style(s.Height(controlHeight)).OnClick(func() { a.openFile(target) })
				}
				ui.Button(locales.KindCreateButton()).Key("kube-empty-kind").Style(s.Height(controlHeight)).OnClick(a.openKindDialog)
			})
		})
		if hints := kubeCloudHints(cli); len(hints) > 0 {
			ui.Column().Style(s.Gap(6), s.Padding(12, 20, 14, 20), s.Background(s.Palette.Background), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(locales.KubeEmptyCloudHint()).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
				for _, h := range hints {
					cmd := h.cmd
					ui.Row().Key("kube-cloud-hint:"+h.tool).Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						clipped(cmd).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0))
						iconButton("copy", locales.KubeShellCopy()).OnClick(func() {
							c.WriteClipboard(cmd)
							c.Toast(locales.KubeNameCopied(cmd))
						})
					})
				}
			})
		}
	})
}
