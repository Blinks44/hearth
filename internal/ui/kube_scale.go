package ui

import (
	"cmp"
	"context"
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type scaleForm struct {
	ref  ops.KubeResource
	want int
	busy bool
}

func (a *App) scaleStillOpen(ref ops.KubeResource) bool {
	s := &a.cluster
	switch ref.Kind {
	case "Deployment":
		return s.kind == kindDeployments && s.deployment == ref.UID && s.tab == 0
	case "StatefulSet":
		return s.kind == kindStatefulSets && s.other.uid == ref.UID && s.other.tab == 0
	}
	return false
}

func (a *App) planScale(f *scaleForm, from int) {
	if f.busy || a.op.running() || f.ref.Kubectl == "" {
		return
	}
	f.busy = true
	a.NotifyKube()
	ref, to := f.ref, f.want
	runner := cmp.Or[run.Runner](a.Runner, run.Exec{})
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.PlanKubeScale(context.Background(), runner, env, ref, from, to)
	}, func(p ops.Plan, err error) {
		f.busy = false
		a.NotifyKube()
		s := &a.cluster
		if s.scale != f || a.router.Path() != kubeClusterPage || a.router.Query("context") != ref.Context || !a.scaleStillOpen(ref) {
			return
		}
		if err != nil {
			s.refresh++
			a.NotifyKube()
		}
		a.proposeThen(func() {
			if s.scale == f {
				s.scale = nil
			}
			if a.router.Path() == kubeClusterPage && a.router.Query("context") == ref.Context {
				s.refresh++
			}
			a.NotifyKube()
		})(p, err)
	})
}

func (a *App) deploymentScale(ref ops.KubeResource, d kube.Deployment) {
	a.workloadScale(ref, d.Replicas)
}

func (a *App) workloadScale(ref ops.KubeResource, replicas int) {
	if a.BuildPlan == nil || ref.UID == "" || ref.Kubectl == "" {
		return
	}
	s := &a.cluster
	previous := locales.KubeScaleBefore(replicas)
	previousWidth := ui.ShapeText(previous, style.FontSize(11), 0).Width
	detailSection(locales.KubeScaleSection())
	ui.Row().Key("deployment-scale").Style(style.Gap(10), style.Wrap(true), style.Align(style.Center), style.Margin(0, 16, 6, 16), style.Padding(10, 12), style.Radius(10), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(84), style.Gap(2)).Children(func() {
			ui.Text(locales.KubeReplicas()).Style(style.FontSize(13), style.FontWeight(500))
			ui.Text(locales.KubeScaleNow(replicas)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		})
		ui.Dynamic(func() {
			a.readKube()
			a.readOps()
			want, busy := replicas, false
			f := s.scale
			if f != nil && f.ref == ref {
				want, busy = f.want, f.busy
			}
			disabled := busy || a.op.running()
			set := func(n int) {
				s.scale = &scaleForm{ref: ref, want: n}
				a.NotifyKube()
			}
			ui.Row().Style(style.Gap(9), style.NoShrink(true), style.Align(style.Center)).Children(func() {
				stepper(strconv.Itoa(want), 36,
					"replicas-less", "replicas-more",
					locales.KubeScaleLess(), locales.KubeScaleMore(),
					disabled || want <= 0, disabled || want >= ops.KubeMaxReplicas,
					func() { set(want - 1) }, func() { set(want + 1) })
				ui.Row().Style(style.Width(previousWidth+2), style.NoShrink(true)).Children(func() {
					if want != replicas {
						ui.Text(previous).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
					}
				})
				ui.PrimaryButton(locales.KubeScaleApply()).Key("replicas-plan").Style(style.Height(podActionHeight)).
					Disabled(disabled || want == replicas).OnClick(func() { a.planScale(f, replicas) })
			})
		})
	})
}
