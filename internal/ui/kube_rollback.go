package ui

import (
	"context"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) deploymentRevisions(ref ops.KubeResource, d kube.Deployment) {
	detailSection(locales.KubeRevisions(len(d.Revisions)))
	if len(d.Revisions) == 0 {
		ui.Text(locales.KubeNoRevisions()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(4, 16))
		return
	}
	tracks := []style.Track{style.Fixed(30), style.Fr(1), style.Fixed(72), style.Fixed(100)}
	ui.Column().Key("deployment-revisions").Style(style.Margin(0, 16, 6, 16), style.Radius(10), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
		for i, revision := range d.Revisions {
			row := resourceGrid(ui.Box().Key("revision-"+revision.Name), tracks).Style(style.Padding(4, 10), style.MinHeight(36))
			if i+1 < len(d.Revisions) {
				row.Style(style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line))
			}
			row.Children(func() {
				ui.Text("#"+strconv.Itoa(revision.Number)).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(pal.TextFaint), style.SingleLine(true))
				clipped(strings.Join(revision.Images, ", ")).Style(style.Font(FontMono), style.FontSize(12))
				clipped(age(revision.Created)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				ui.Row().Style(style.Justify(style.End), style.Align(style.Center)).Children(func() {
					switch {
					case revision.Number > 0 && revision.Number == d.Revision:
						aiTag(locales.KubeCurrent(), pal.SuccessSoft, pal.SuccessText)
					case a.BuildPlan != nil && ref.UID != "" && ref.Kubectl != "" && revision.UID != "" && revision.Number > 0:
						a.deploymentRollbackButton(ref, revision, d.Paused)
					default:
						ui.Text(locales.KubePodCount(revision.Pods)).Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.SingleLine(true))
					}
				})
			})
		}
	})
}

func (a *App) deploymentRollbackButton(ref ops.KubeResource, revision kube.Revision, paused bool) {
	f := a.cluster.resources[ref]
	button := ui.Button("").Key("deployment-rollback").Style(style.Height(24)).Label(locales.KubeRollbackRevision(revision.Number)).
		Disabled(paused || (f != nil && f.busy) || a.op.running()).
		OnClick(func() { a.planRollback(a.resourceForm(ref), revision) })
	button.Children(func() { ui.Text(locales.KubeRollbackOpen()).Style(style.FontSize(12), style.SingleLine(true)) })
	if paused {
		button.Tooltip(locales.KubeRollbackPaused())
	}
}

func (a *App) planRollback(f *kubeResourceForm, revision kube.Revision) {
	if f.busy || a.op.running() {
		return
	}
	f.busy = true
	a.NotifyKube()
	ref := f.ref
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.PlanKubeRollback(context.Background(), run.Exec{}, env, ref, revision.Name, revision.UID, revision.Number)
	}, func(p ops.Plan, err error) {
		f.busy = false
		a.NotifyKube()
		s := &a.cluster
		if !a.resourceFormCurrent(f) || s.kind != kindDeployments || s.deployment != ref.UID || s.tab != 0 {
			return
		}
		if err != nil {
			s.refresh++
			a.NotifyKube()
		}
		a.proposeThen(func() {
			if a.resourceFormCurrent(f) {
				s.refresh++
				a.NotifyKube()
			}
		})(p, err)
	})
}
