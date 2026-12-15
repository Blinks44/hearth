package ui

import (
	"context"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) deploymentPause(ref ops.KubeResource, paused bool) {
	if a.BuildPlan == nil || ref.UID == "" || ref.Kubectl == "" {
		if paused {
			ui.Column().Style(style.Padding(0, 16, 6, 16)).Children(func() {
				warningRow(locales.KubePausedNote())
			})
		}
		return
	}
	title, note, color := locales.KubeRolloutActive(), locales.KubePauseHint(), style.Palette.TextMuted
	button := locales.KubeRolloutPauseButton()
	if paused {
		title, note, color = locales.KubeRolloutPaused(), locales.KubePausedNote(), pal.WarningText
		button = locales.KubeRolloutResumeButton()
	}
	f := a.cluster.resources[ref]
	detailSection(locales.KubeResourceRollout())
	ui.Row().Key("deployment-rollout").Style(style.Gap(10), style.Align(style.Center), style.Margin(0, 16, 6, 16), style.Padding(10, 12), style.Radius(10), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(title).Style(style.FontSize(13), style.FontWeight(500))
			ui.Text(note).Style(style.FontSize(12), style.TextColor(color))
		})
		label := button + "…"
		toggleAction("deployment-pause", func() bool { return !paused }, func(_ bool) {
			a.planDeploymentPause(a.resourceForm(ref), !paused)
		}).Label(label).Tooltip(label).
			Disabled((f != nil && f.busy) || a.op.running())
	})
}

func (a *App) planDeploymentPause(f *kubeResourceForm, pause bool) {
	if f.busy || a.op.running() {
		return
	}
	f.busy = true
	a.NotifyKube()
	ref := f.ref
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.PlanKubePause(context.Background(), run.Exec{}, env, ref, pause)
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
