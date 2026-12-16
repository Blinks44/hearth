package ui

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type kubeApplyDialog struct {
	open, busy       bool
	root, title, cli string
	detected         []string
	source           ops.KubeManifestSource
	err              string
}

func (a *App) openProjectApply(p projects.Project, cli, target, namespace string) {
	d := &kubeApplyDialog{
		open: true, root: p.Dir, title: filepath.Base(p.Dir), cli: cli,
		source: ops.KubeManifestSource{Context: target, Namespace: namespace},
	}
	if p.Dir == "" {
		d.title = target
	}
	for _, entry := range p.Kube {
		switch entry {
		case "Chart.yaml", "helmfile.yaml", "charts/", "helm/", "Tiltfile", "skaffold.yaml":
			continue
		case "kustomization.yaml", "kustomization.yml", "Kustomization":
			d.detected = append(d.detected, p.Dir)
		default:
			d.detected = append(d.detected, filepath.Join(p.Dir, entry))
		}
	}
	if len(d.detected) > 0 {
		d.source.Path = d.detected[0]
	}
	a.kubeApply = d
	a.NotifyKube()
}

func (a *App) kubeApplyView() {
	openSig := boundSignal(func() bool {
		a.readKube()
		return a.kubeApply != nil && a.kubeApply.open
	}, func(v bool) {
		if a.kubeApply != nil {
			a.kubeApply.open = v
			a.NotifyKube()
		}
	})
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		d := a.kubeApply
		if d == nil {
			return
		}
		styleDialogPanel(backdrop, panel, 640)
		pathSig := boundSignal(func() string {
			a.readKube()
			return d.source.Path
		}, func(v string) {
			d.source.Path = v
			a.NotifyKube()
		})
		isBusy := func() bool {
			a.readKube()
			return d.busy
		}
		closeDialog := func() {
			d.open = false
			a.NotifyKube()
		}
		ui.Column().Children(func() {
			dialogHeader(locales.KubeApplyTitle(d.title), locales.KubeLinkName(d.source.Context, d.source.Namespace), "kube-apply-x", closeDialog)
			ui.Column().Style(s.Gap(10), s.Padding(16, dialogPadX)).Children(func() {
				sourcesFn := func() []string {
					a.readKube()
					sources := slices.Clone(d.detected)
					if d.source.Path != "" && !slices.Contains(sources, d.source.Path) {
						sources = append(sources, d.source.Path)
					}
					return sources
				}
				ui.Show(func() bool { return len(sourcesFn()) > 0 }, func() {
					styledSelect(pathSig, sourcesFn).Label(locales.KubeApplySource()).Style(s.Height(controlHeight)).Disabled(isBusy)
				})
				ui.Show(func() bool { return a.PickManifest != nil }, func() {
					ui.Row().Style(s.Gap(8)).Children(func() {
						ui.Button(locales.KubeApplyChooseFile()).Key("kube-apply-file").Style(s.Height(controlHeight)).Disabled(isBusy).OnClick(func() { a.pickManifest(d, false) })
						ui.Button(locales.KubeApplyChooseFolder()).Key("kube-apply-folder").Style(s.Height(controlHeight)).Disabled(isBusy).OnClick(func() { a.pickManifest(d, true) })
					})
				})
				ui.Dynamic(func() {
					a.readKube()
					if d.busy {
						ui.Text(locales.KubeApplyChecking()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					} else if d.err != "" {
						ui.Text(d.err).Style(s.FontSize(12), s.TextColor(pal.DangerText))
					}
				})
			})
			dialogFooter(func() {
				ui.Button(locales.Cancel()).Style(s.Height(controlHeight)).OnClick(closeDialog)
				ui.PrimaryButton(locales.KubeResourceCheck()).Key("kube-apply-review").Style(s.Height(controlHeight)).
					Disabled(func() bool {
						a.readKube()
						return d.busy || d.source.Path == ""
					}).
					OnClick(func() { a.reviewManifests(d) })
			})
		})
	})
}

func (a *App) pickManifest(d *kubeApplyDialog, folder bool) {
	a.PickManifest(d.root, folder, func(path string, err error) {
		if a.kubeApply != d || !d.open {
			return
		}
		if err != nil {
			d.err = err.Error()
		} else if path != "" {
			d.source.Path, d.err = path, ""
		}
		a.NotifyKube()
	})
}

func (a *App) reviewManifests(d *kubeApplyDialog) {
	source, cli, title := d.source, d.cli, d.title
	d.busy = true
	a.NotifyKube()
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		return ops.PlanKubeManifests(ctx, run.Exec{}, env, cli, title, source)
	}, func(p ops.Plan, err error) {
		d.busy = false
		if a.kubeApply != d || !d.open {
			a.NotifyKube()
			return
		}
		if err != nil {
			d.err = err.Error()
			a.NotifyKube()
			return
		}
		d.open = false
		if a.op.running() {
			a.op.open = true
			a.NotifyKube()
			a.NotifyOps()
			return
		}
		a.Propose(p)
		a.op.after = func() {
			a.cluster.refresh++
			a.NotifyKube()
		}
		a.op.chooseManifest = func() {
			a.op.open = false
			d.err, d.open = "", true
			a.NotifyOps()
			a.NotifyKube()
		}
		a.NotifyKube()
		a.NotifyOps()
	})
}

func (a *App) manifestPreview(op *operation, p *ops.KubeManifestPreview) {
	flag := "-f"
	if p.Kustomize {
		flag = "-k"
	}
	path := tilde(p.Path, a.Home)
	ui.Row().Style(s.Gap(8), s.Padding(0, 20, 12, 20), s.Align(s.Center)).Children(func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(8), s.Padding(6, 8), s.Align(s.Center), s.Radius(6), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
			ui.Icon(Icon("folder-tree")).Style(s.Width(14), s.Height(14))
			clipped(flag+" "+path).Style(s.FontSize(12), s.Grow(1), s.MinWidth(0)).Tooltip(p.Path)
		})
		if op.chooseManifest != nil {
			ui.Button(locales.KubeApplyOther()).Key("kube-apply-other").OnClick(op.chooseManifest)
		}
	})
	dialogSection(strings.ToUpper(locales.KubeApplySummary(len(p.Changed), len(p.Created), len(p.Unchanged))))
	for _, change := range p.Changed {
		if len(change.Lines) > 0 {
			operationDiffCard(change.Resource, change.Lines)
		} else {
			listRow(change.Resource, true, locales.KubeApplySecretDiff(), func() {})
		}
	}
	if len(p.Created) > 0 {
		dialogSection(strings.ToUpper(locales.KubeApplyCreates()))
		for _, label := range p.Created {
			ui.Text(label).Style(s.Font(FontMono), s.FontSize(12), s.Padding(2, 20))
		}
	}
	ui.Column().Style(s.Gap(4), s.Padding(12, 20, 14, 20)).Children(func() {
		ui.Text(locales.KubeApplyNoPrune()).Style(s.FontSize(12))
		ui.Text(locales.KubeApplyVerification()).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint))
	})
}
