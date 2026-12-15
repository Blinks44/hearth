package ui

import (
	"cmp"
	"context"
	"slices"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

var (
	// colorBulkGlassTint gives the floating bulk action bar a warm dark
	// translucent Liquid Glass surface so crisp white labels keep WCAG
	// contrast while table rows subtly refract behind the pill.
	colorBulkGlassTint = s.LightDark(
		s.RGBA(0x1D, 0x1B, 0x18, 0.86),
		s.RGBA(0x28, 0x25, 0x22, 0.86),
	)
	colorBulkFg       = s.RGB(250, 249, 247)
	colorBulkDivider  = colorBulkFg.Alpha(0.2)
	colorBulkDangerFg = s.RGB(255, 151, 140)
	colorBulkDangerBg = s.Palette.Danger.Alpha(0.18)

	bulkBarPositionStyle = s.Of(
		s.Position(s.Absolute),
		s.Left(0),
		s.Right(0),
		s.Bottom(8),
		s.Justify(s.Center),
	)

	bulkBarPillStyle = s.Of(
		s.MinHeight(40),
		s.Padding(4, 8, 4, 14),
		s.Gap(6),
		s.Align(s.Center),
		s.Radius(12),
		s.Shadow(s.BoxShadow{X: 0, Y: 5, Blur: 18, Spread: 0, Color: s.RGBA(0, 0, 0, 0.18)}),
		bulkBarEnter,
	)

	bulkActionBtnStyle = s.Of(
		s.Height(controlHeight),
		s.Padding(0, 8),
		s.Radius(8),
		s.Gap(6),
		s.Align(s.Center),
		colorFade,
	)
)

type resourceSelection struct {
	kind     int
	selected map[string]bool
	busy     bool
	revision int
	sig      *ui.Signal[int]
	onChange func()
}

func (sel *resourceSelection) signal() *ui.Signal[int] {
	if sel.sig == nil {
		sel.sig = ui.NewSignal(sel.revision)
	}
	return sel.sig
}

func (sel *resourceSelection) bump() {
	sel.revision++
	if sel.sig != nil {
		sel.sig.Set(sel.revision)
	}
	if sel.onChange != nil {
		sel.onChange()
	}
}

func (sel *resourceSelection) clear() {
	if len(sel.selected) == 0 && !sel.busy {
		return
	}
	sel.selected, sel.busy = nil, false
	sel.bump()
}

func (sel *resourceSelection) retain(cl kube.Cluster) {
	if len(sel.selected) == 0 {
		return
	}
	visible := make(map[string]bool, len(sel.selected))
	switch sel.kind {
	case kindPods:
		for _, p := range cl.Pods {
			if sel.selected[p.UID] {
				visible[p.UID] = true
			}
		}
	case kindDeployments:
		for _, d := range cl.Deployments {
			if sel.selected[d.UID] {
				visible[d.UID] = true
			}
		}
	case kindJobs:
		if cl.Batch != nil {
			for _, j := range cl.Batch.Jobs {
				if sel.selected[j.UID] {
					visible[j.UID] = true
				}
			}
		}
	case kindCronJobs:
		if cl.Batch != nil {
			for _, cj := range cl.Batch.CronJobs {
				if sel.selected[cj.UID] {
					visible[cj.UID] = true
				}
			}
		}
	case kindServices:
		for _, svc := range cl.Services {
			if sel.selected[svc.UID] {
				visible[svc.UID] = true
			}
		}
	case kindSecrets:
		for _, sec := range cl.Secrets {
			if !sec.Helm && sel.selected[sec.UID] {
				visible[sec.UID] = true
			}
		}
	}
	if len(visible) != len(sel.selected) {
		sel.selected, sel.busy = visible, false
		sel.bump()
	}
}

func (sel *resourceSelection) checkState(ids []string) ui.CheckState {
	count := 0
	for _, id := range ids {
		if sel.selected[id] {
			count++
		}
	}
	switch {
	case count == 0:
		return ui.CheckOff
	case count == len(ids):
		return ui.CheckOn
	default:
		return ui.CheckMixed
	}
}

func (sel *resourceSelection) checkbox(key, label string, ids []string) ui.Element {
	rev := sel.signal()
	state := ui.NewSignal(sel.checkState(ids))
	ui.Watch(func() ui.CheckState {
		rev.Get()
		return sel.checkState(ids)
	}, func(st, _ ui.CheckState) {
		if state.Peek() != st {
			state.Set(st)
		}
	})
	return ui.CheckboxState(state, "").Key(key).Label(label).Disabled(len(ids) == 0).OnChange(func() {
		if sel.selected == nil {
			sel.selected = make(map[string]bool)
		}
		want := state.Peek() == ui.CheckOn
		for _, id := range ids {
			if want {
				sel.selected[id] = true
			} else {
				delete(sel.selected, id)
			}
		}
		sel.busy = false
		sel.bump()
	})
}

type kubeBulkTarget struct {
	ref     ops.KubeResource
	restart bool
}

func (a *App) kubeBulkBar(targets []kubeBulkTarget) {
	if len(targets) == 0 || a.BuildPlan == nil || targets[0].ref.Kubectl == "" {
		return
	}
	ns := make(map[string]bool)
	refs := make([]ops.KubeResource, 0, len(targets))
	restartable := true
	for _, target := range targets {
		ns[target.ref.Namespace] = true
		refs = append(refs, target.ref)
		restartable = restartable && target.restart
	}
	slices.SortFunc(refs, func(x, y ops.KubeResource) int {
		if n := cmp.Compare(x.Namespace, y.Namespace); n != 0 {
			return n
		}
		return cmp.Compare(x.Name, y.Name)
	})
	restart := locales.KubeBulkRestart()
	if refs[0].Kind == "Pod" {
		restart = locales.KubeBulkRecreate()
	}
	sel := &a.cluster.bulk
	blocked := sel.busy || a.op.running()
	caption := locales.KubeBulkSelected(len(refs), len(ns))
	canRestartKind := refs[0].Kind == "Pod" || refs[0].Kind == "Deployment"
	clearFn := func() {
		sel.clear()
		a.NotifyKube()
	}
	a.floatingBulkBar("bulk-bar", caption, clearFn, func(fg, dangerFg, dangerBg s.Color) {
		if canRestartKind {
			bulkAction("refresh-cw", restart+"…", fg, s.Transparent, blocked || !restartable, func() {
				a.planKubeBulk(refs, true)
			}).Key("bulk-restart")
		}
		bulkAction("trash-2", locales.KubeBulkDelete()+"…", dangerFg,
			dangerBg, blocked, func() { a.planKubeBulk(refs, false) }).Key("bulk-delete")
	})
}

// floatingBulkBar renders the centered floating Liquid Glass action bar shared
// by Kubernetes, Docker, and Packages tables, with Escape shortcut and smooth
// enter/exit motion.
func (a *App) floatingBulkBar(key, caption string, clearFn func(), actions func(fg, dangerFg, dangerBg s.Color)) {
	ui.Row().Key(key + "-position").PassThrough(true).Style(bulkBarPositionStyle).Children(func() {
		ui.Row().Key(key).
			Style(bulkBarPillStyle).
			Material(glass.Glass{Tint: colorBulkGlassTint}).
			Children(func() {
				ui.Text(caption).Style(s.FontSize(12.5), s.TextColor(colorBulkFg), s.SingleLine(true))
				ui.Box().Style(s.Width(1), s.Height(18), s.Background(colorBulkDivider), s.Margin(0, 3))
				actions(colorBulkFg, colorBulkDangerFg, colorBulkDangerBg)
				bulkAction("", locales.KubeBulkClear(), colorBulkFg, s.Transparent, false, clearFn).Key("bulk-clear")
			})
	})
	ui.Shortcut(0, ui.KeyEscape, func() {
		if !a.anyTerminalFocused() && clearFn != nil {
			clearFn()
		}
	})
}

func bulkAction(icon, label string, fg, bg s.Color, disabled bool, click func()) ui.Element {
	button := ui.ButtonBase().
		Label(label).
		Disabled(disabled).
		OnClick(click).
		Style(
			bulkActionBtnStyle,
			s.Background(bg),
			s.TextColor(fg),
			s.Hover(s.Background(fg.Alpha(0.16))),
			s.Disabled(s.Background(bg), s.TextColor(fg.Alpha(0.5))),
		)
	button.Children(func() {
		if icon == "" {
			ui.Text("Esc").Style(s.FontSize(11), s.TextColor(fg.Alpha(0.6)))
			return
		}
		ui.Icon(Icon(icon)).Style(s.Width(14), s.Height(14))
		ui.Text(label).Style(s.FontSize(baseControlFontSize), s.SingleLine(true))
	})
	if icon == "" {
		button.Tooltip(label)
	}
	return button
}

func (a *App) planKubeBulk(refs []ops.KubeResource, restart bool) {
	sel := &a.cluster.bulk
	sel.busy = true
	a.NotifyKube()
	revision := sel.revision
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.PlanKubeBulk(context.Background(), run.Exec{}, env, refs, restart)
	}, func(p ops.Plan, err error) {
		if sel.revision != revision || a.router.Path() != kubeClusterPage || a.router.Query("context") != refs[0].Context {
			return
		}
		sel.busy = false
		a.NotifyKube()
		a.proposeOrSay(p, err)
	})
}
