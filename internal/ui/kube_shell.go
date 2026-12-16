package ui

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/locales"
)

type shellForm struct {
	uid, container  string
	open, launching bool
	err             error
}

func (a *App) shellButton(pod kube.Pod, preferred string) {
	if _, ok := cliCopy(a.cliState(), "kubectl"); !ok || a.OpenKubeShell == nil || len(pod.Containers) == 0 {
		return
	}
	button := kubeIconActionTip("terminal", locales.KubeShellAction(), locales.KubeTermExternalTip())
	button.OnClick(func() {
		chosen := pod.Containers[0].Name
		if preferred != "" && slices.ContainsFunc(pod.Containers, func(ct kube.Container) bool { return ct.Name == preferred }) {
			chosen = preferred
		}
		a.cluster.shell = &shellForm{uid: pod.UID, container: chosen, open: true}
		a.NotifyKube()
	})
	openSig := boundSignal(
		func() bool {
			a.readKube()
			form := a.cluster.shell
			return form != nil && form.uid == pod.UID && form.open
		},
		func(v bool) {
			if form := a.cluster.shell; form != nil && form.uid == pod.UID {
				form.open = v
				a.NotifyKube()
			}
		},
	)
	ui.PopoverBase(button, openSig, func(panel ui.Element) {
		form := a.cluster.shell
		if form == nil || form.uid != pod.UID {
			return
		}
		panel.Key("pod-shell-popup").Style(
			s.Width(460),
			s.Padding(12, 18),
			s.Gap(8),
			s.Radius(12),
			s.Background(colorMenuBg),
			s.BorderWidth(1),
			s.BorderColor(colorMenuBorder),
			s.Shadow(
				s.BoxShadow{Y: 12, Blur: 32, Spread: -4, Color: colorMenuShadowFar},
				s.BoxShadow{Y: 2, Blur: 8, Color: colorMenuShadowNear},
			),
			menuMotion,
		)
		a.shellPopover(pod, form)
	}, ui.Placement{Side: ui.SideBottom, Align: s.End})
}

func (a *App) shellPopover(pod kube.Pod, form *shellForm) {
	c := ui.Current()
	containerSig := boundSignal(
		func() string { a.readKube(); return form.container },
		func(v string) { form.container = v; a.NotifyKube() },
	)
	names := make([]string, 0, len(pod.Containers))
	for _, ct := range pod.Containers {
		names = append(names, ct.Name)
	}
	currentContainer := func() kube.Container {
		a.readKube()
		index := slices.Index(names, form.container)
		if index < 0 {
			index = 0
			form.container = names[0]
		}
		return pod.Containers[index]
	}
	ui.Column().Style(s.Gap(4)).Children(func() {
		ui.Text(locales.KubeShellTitle()).Style(s.FontSize(16), s.FontWeight(600))
		ui.Text(locales.KubeShellDescription()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		label := locales.KubeShellContainer()
		styledSelect(containerSig, names).Label(label).
			Style(s.Height(28), s.Width(150), s.FontSize(12)).Disabled(func() bool { a.readKube(); return form.launching })
		clipped(func() string { return currentContainer().Image }).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
	ui.Dynamic(func() {
		a.readKube()
		a.readSnap()
		container := currentContainer()
		in, ok := cliCopy(a.cliState(), "kubectl")
		target := kube.Shell{Kubectl: in.Path, Context: a.router.Query("context"), Namespace: pod.Namespace, Pod: pod.Name, Container: container.Name}
		command := run.TerminalCommand(target.Args())
		detailSection(locales.KubeShellCommand())
		ui.Column().Style(s.Padding(8, 12), s.Radius(8), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Divider)).Children(func() {
			ui.Text(command).Style(s.Font(FontMono), s.FontSize(11.5)).Selectable()
		})
		detailSection(locales.KubeShellNotes())
		if container.State == "waiting" && container.Reason == "CrashLoopBackOff" {
			ui.Text(locales.KubeShellRestarting(container.Name, container.Restarts)).Style(s.FontSize(12), s.TextColor(pal.WarningText))
		}
		ui.Text(locales.KubeShellMissingSh()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		if form.err != nil {
			warningRow(locales.KubeShellLaunchFailed(form.err.Error()))
		}
		ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Wrap(true)).Children(func() {
			ui.Button(locales.KubeShellCopy()).Key("shell-copy").Style(s.Height(podActionHeight)).Disabled(!ok).
				OnClick(func() { c.WriteClipboard(command) })
			launch := locales.KubeShellLaunch()
			if slices.Contains(a.Terminals, a.Terminal) {
				launch = locales.KubeShellLaunchIn(a.Terminal)
			}
			ui.PrimaryButton(launch).Key("shell-launch").Style(s.Height(podActionHeight)).Disabled(!ok || form.launching).
				OnClick(func() {
					form.launching, form.err = true, nil
					a.NotifyKube()
					a.OpenKubeShell(target, func(err error) {
						form.launching, form.err = false, err
						if err == nil {
							form.open = false
						}
						a.NotifyKube()
					})
				})
		})
	})
}
