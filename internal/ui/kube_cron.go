package ui

import (
	"context"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

const cronActionsWidth = 32 + 24 + 28 + 2*4

func (a *App) cronJobActions(job kube.CronJob, width float32) {
	ref := a.resourceRef("CronJob", job.Namespace, job.Name, job.UID)
	ui.Row().Style(style.Width(width), style.NoShrink(true), style.Gap(4), style.Align(style.Center), style.Justify(style.End)).Children(func() {
		if a.BuildPlan != nil && ref.UID != "" && ref.Kubectl != "" {
			f := a.cluster.resources[ref]
			busy := (f != nil && f.busy) || a.op.running()
			label := locales.KubeCronPauseAction()
			if job.Suspended {
				label = locales.KubeCronResumeAction()
			}
			toggleAction("cron-enabled", func() bool { return !job.Suspended }, func(_ bool) {
				a.planCronAction(ref, func(ctx context.Context, r run.Runner, env sysenv.Env, ref ops.KubeResource) (ops.Plan, error) {
					return ops.PlanKubeCronSuspend(ctx, r, env, ref, !job.Suspended)
				})
			}).Style(style.Width(32), style.Height(18), style.NoShrink(true)).
				Label(locales.KubeCronEnabled(job.Name)).Tooltip(label).Disabled(busy)
			iconButton("play", locales.KubeCronRunAction()).Disabled(busy).
				OnClick(func() { a.planCronAction(ref, ops.PlanKubeCronRun) })
		}
		a.batchResourceMenu(ref)
	})
}

func (a *App) planCronAction(ref ops.KubeResource, plan func(context.Context, run.Runner, sysenv.Env, ops.KubeResource) (ops.Plan, error)) {
	f := a.resourceForm(ref)
	if f.busy || a.op.running() {
		return
	}
	f.busy = true
	a.NotifyKube()
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return plan(context.Background(), run.Exec{}, env, ref)
	}, func(p ops.Plan, err error) {
		f.busy = false
		a.NotifyKube()
		s := &a.cluster
		if !a.resourceFormCurrent(f) || s.kind != kindCronJobs {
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
