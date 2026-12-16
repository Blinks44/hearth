package ui

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

type forwardPort struct {
	number, preferredLocal int
	label                  string
}

type forwardForm struct {
	target      ops.Forward
	open        bool
	local       string
	remote      string
	portLabel   string
	check       int
	checkedPort int
	suggestion  int
	checkErr    error
	rev         *ui.Signal[uint64]
}

func (d *forwardForm) read() uint64 {
	if d.rev == nil {
		d.rev = ui.NewSignal[uint64](0)
	}
	return d.rev.Get()
}

func (d *forwardForm) notify() {
	if d.rev == nil {
		d.rev = ui.NewSignal[uint64](0)
	}
	bumpSignal(d.rev)
}

type portForward struct {
	target    ops.Forward
	stop      func()
	pod       kube.ForwardPod
	stopping  bool
	ended     bool
	err       error
	startedAt time.Time
	logs      []string
}

// AppendForwardLog appends a line to the active port-forward on localPort,
// capping the rolling buffer so long-lived tunnels stay bounded in memory.
func (a *App) AppendForwardLog(localPort int, line string) {
	const maxLines = 500
	for _, f := range a.forwards {
		if f.target.Local == localPort && !f.ended {
			f.logs = append(f.logs, line)
			if len(f.logs) > maxLines {
				f.logs = f.logs[len(f.logs)-maxLines:]
			}
			return
		}
	}
}

func (s *kubeClusterState) readForward() uint64 {
	if s.forwardRev == nil {
		s.forwardRev = ui.NewSignal[uint64](0)
	}
	return s.forwardRev.Get()
}

func (s *kubeClusterState) notifyForward() {
	if s.forwardRev == nil {
		s.forwardRev = ui.NewSignal[uint64](0)
	}
	bumpSignal(s.forwardRev)
}

func (a *App) syncForwardForm() {
	if d := a.cluster.forward; d != nil && (!d.open || a.router.Path() != kubeClusterPage || a.cluster.logs != nil ||
		(d.target.Kind == "service") != (a.cluster.kind == kindServices) || d.target.Kind == "pod" && (a.cluster.kind != kindPods || a.cluster.pod != d.target.UID)) {
		a.cluster.forward = nil
		a.cluster.notifyForward()
	}
}

func parseForwardPort(value string) int {
	port, err := strconv.ParseUint(strings.TrimSpace(value), 10, 16)
	if err != nil {
		return 0
	}
	return int(port)
}

func (a *App) probeForwardPort(d *forwardForm) {
	d.check++
	check, port := d.check, parseForwardPort(d.local)
	d.checkedPort, d.suggestion, d.checkErr = 0, 0, nil
	if port == 0 {
		return
	}
	a.CheckForwardPort(port, func(suggestion int, err error) {
		if a.cluster.forward == d && check == d.check {
			d.checkedPort, d.suggestion, d.checkErr = port, suggestion, err
			d.notify()
		}
	})
}

func (a *App) forwardBusy(port int) bool {
	return slices.ContainsFunc(a.forwards, func(f *portForward) bool { return f.target.Local == port && !f.ended })
}

func (a *App) startForward(d *forwardForm, remote int) {
	local := parseForwardPort(d.local)
	if !d.open || remote == 0 || local == 0 || d.checkedPort != local || d.checkErr != nil || a.forwardBusy(local) {
		return
	}
	target := d.target
	target.Local, target.Remote = local, remote
	d.open = false
	a.NotifyKube()
	a.launchForward(target)
}

func (a *App) launchForward(target ops.Forward) {
	if a.RunForward == nil || a.forwardBusy(target.Local) {
		return
	}
	a.forwards = slices.DeleteFunc(slices.Clone(a.forwards), func(f *portForward) bool { return f.target == target && f.ended })
	f := &portForward{target: target, startedAt: time.Now()}
	a.forwards = append(a.forwards, f)
	a.NotifyKube()
	f.stop = a.RunForward(target, func(pod kube.ForwardPod) {
		f.pod = pod
		a.NotifyKube()
	}, func(err error) {
		f.ended, f.err, f.stop = true, err, nil
		if f.stopping {
			a.dismissForward(f)
			return
		}
		a.NotifyKube()
	})
}

func (a *App) reconnectForward(f *portForward) {
	if f == nil || !f.ended || a.RunForward == nil || a.forwardBusy(f.target.Local) {
		return
	}
	a.launchForward(f.target)
}

func (a *App) dismissForward(f *portForward) {
	a.forwards = slices.DeleteFunc(slices.Clone(a.forwards), func(other *portForward) bool { return other == f })
	a.NotifyKube()
}

const podActionHeight = 28

func kubeActionButton(icon, label string, height float32) ui.Element {
	return ui.Button("").Style(s.Height(height)).Label(label).Children(func() {
		ui.Icon(Icon(icon)).Style(s.Width(14), s.Height(14))
		ui.Text(label).Style(s.FontSize(12.5), s.SingleLine(true))
	})
}

func kubeIconAction(icon, label string) ui.Element {
	return kubeIconActionTip(icon, label, label)
}

func kubeIconActionTip(icon, label, tip string) ui.Element {
	b := ui.ButtonBase().Group().Style(
		s.Width(controlHeight),
		s.Height(controlHeight),
		s.NoShrink(true),
		s.Radius(8),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.BorderWidth(1),
		s.BorderColor(pal.ControlBorder),
		s.Background(s.Palette.Surface),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		colorFade,
	).Label(label).Tooltip(tip)
	return b.Children(func() {
		ui.Icon(Icon(icon)).Style(
			s.Width(14), s.Height(14),
			s.TextColor(s.Palette.TextMuted),
			s.GroupHover(s.TextColor(s.Palette.Text)),
		)
	})
}

func kubeDangerIconAction(icon, label string) ui.Element {
	b := ui.ButtonBase().Style(
		s.Width(controlHeight),
		s.Height(controlHeight),
		s.NoShrink(true),
		s.Radius(8),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.BorderWidth(1),
		s.BorderColor(pal.ControlBorder),
		s.Background(s.Palette.Surface),
		s.Hover(s.Background(pal.DangerSoft), s.BorderColor(s.Palette.Danger.Alpha(0.35))),
		colorFade,
	).Label(label).Tooltip(label)
	return b.Children(func() {
		ui.Icon(Icon(icon)).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Danger))
	})
}

func (a *App) forwardButton(uid, kind, namespace, name string, ports []forwardPort, detail bool) {
	if _, ok := cliCopy(a.cliState(), "kubectl"); !ok || a.CheckForwardPort == nil || a.RunForward == nil {
		return
	}
	var b ui.Element
	if detail {
		b = kubeIconAction("cable", locales.KubeForwardOpen())
	} else {
		b = iconButton("cable", locales.KubeForwardOpen())
	}
	var openedForm *forwardForm
	b.OnClick(func() {
		a.openForward(uid, kind, namespace, name, ports)
		openedForm = a.cluster.forward
	})
	openSig := boundSignal(
		func() bool {
			a.cluster.readForward()
			d := a.cluster.forward
			return d != nil && d == openedForm && d.target.UID == uid && d.open
		},
		func(v bool) {
			if d := a.cluster.forward; d != nil && d == openedForm && d.target.UID == uid {
				d.open = v
				a.cluster.notifyForward()
			}
		},
	)
	ui.PopoverBase(b, openSig, func(panel ui.Element) {
		d := a.cluster.forward
		if d == nil || d.target.UID != uid {
			return
		}
		panel.Key("forward-popup-"+uid).Style(
			s.Width(360),
			s.Padding(14),
			s.Gap(10),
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
		a.forwardPopover(d, ports)
	}, ui.Placement{Side: ui.SideBottom, Align: s.End})
}

// openForward opens the forward popover of the pod or Service, by its
// button.
func (a *App) openForward(uid, kind, namespace, name string, ports []forwardPort) {
	in, ok := cliCopy(a.cliState(), "kubectl")
	if !ok {
		return
	}
	d := &forwardForm{
		target: ops.Forward{Kubectl: in.Path, Context: a.router.Query("context"), Namespace: namespace, Kind: kind, Name: name, UID: uid},
		open:   true,
	}
	if len(ports) > 0 {
		d.portLabel, d.local = ports[0].label, strconv.Itoa(ports[0].preferredLocal)
	}
	a.cluster.forward = d
	a.probeForwardPort(d)
	a.cluster.notifyForward()
}

func (a *App) forwardPopover(d *forwardForm, ports []forwardPort) {
	remoteSig := boundSignal(
		func() string { d.read(); return d.remote },
		func(v string) { d.remote = v; d.notify() },
	)
	localSig := boundSignal(
		func() string { d.read(); return d.local },
		func(v string) {
			d.local = v
			a.probeForwardPort(d)
			d.notify()
		},
	)
	portLabelSig := boundSignal(
		func() string { d.read(); return d.portLabel },
		func(v string) {
			prev := d.portLabel
			var prevLocal string
			for _, p := range ports {
				if p.label == prev {
					prevLocal = strconv.Itoa(p.preferredLocal)
					break
				}
			}
			d.portLabel = v
			for _, p := range ports {
				if p.label == v {
					if v != prev && (d.local == "" || d.local == prevLocal) {
						d.local = strconv.Itoa(p.preferredLocal)
						a.probeForwardPort(d)
					}
					break
				}
			}
			d.notify()
		},
	)
	currentRemote := func() int {
		d.read()
		if len(ports) == 0 {
			return parseForwardPort(d.remote)
		}
		for _, p := range ports {
			if p.label == d.portLabel {
				return p.number
			}
		}
		return parseForwardPort(d.remote)
	}
	isConflict := func() bool {
		d.read()
		a.readKube()
		local := parseForwardPort(d.local)
		blocked := local != 0 && a.forwardBusy(local)
		return blocked || local != 0 && d.checkedPort == local && errors.Is(d.checkErr, ops.ErrForwardPortBusy)
	}

	ui.Text(locales.KubeForwardTitle(d.target.Name)).Style(s.FontSize(14), s.FontWeight(600))
	label := locales.KubeForwardPodPort()
	if d.target.Kind == "service" {
		label = locales.KubeForwardServicePort()
	}
	forwardField(label, func() {
		if len(ports) == 0 {
			ui.TextInput(remoteSig).Key("forward-remote").Label(label).Style(s.Width(112), s.Height(podActionHeight), s.Font(FontMono), s.FontSize(12))
			return
		}
		labels := make([]string, 0, len(ports))
		for _, p := range ports {
			labels = append(labels, p.label)
		}
		styledSelect(portLabelSig, labels).Label(label).Style(s.Width(145), s.Height(podActionHeight), s.FontSize(12))
	})
	forwardField(locales.KubeForwardLocalPort(), func() {
		ui.TextInput(localSig).Key("forward-local").Label(locales.KubeForwardLocalPort()).
			Style(
				s.Width(88),
				s.Height(podActionHeight),
				s.Font(FontMono),
				s.FontSize(12),
				s.When(isConflict, s.BorderColor(s.Palette.Warning)),
			)
	})
	ui.Dynamic(func() {
		d.read()
		a.readKube()
		remote := currentRemote()
		local := parseForwardPort(d.local)
		conflict := isConflict()
		switch {
		case conflict:
			ui.Column().Style(s.Gap(4), s.Padding(8, 10), s.Radius(8), s.Background(pal.WarningSoft)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Icon(Icon("triangle-alert")).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(s.Palette.Warning))
					ui.Text(locales.KubeForwardBusy(strconv.Itoa(local))).Style(s.FontSize(12), s.TextColor(pal.WarningText), s.Grow(1))
				})
				if d.suggestion != 0 {
					ui.Button(locales.KubeForwardSuggestion(strconv.Itoa(d.suggestion))).Key("forward-suggest").
						Style(s.AlignSelf(s.End), s.Height(podActionHeight)).OnClick(func() {
						d.local = strconv.Itoa(d.suggestion)
						a.probeForwardPort(d)
						d.notify()
					})
				}
			})
		case local == 0 || (len(ports) == 0 && remote == 0):
			ui.Text(locales.KubeForwardRange()).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		case d.checkedPort != local:
			ui.Text(locales.KubeForwardChecking()).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		case d.checkErr != nil:
			warningRow(d.checkErr.Error())
		}
		if local != 0 {
			forwardField(locales.KubeForwardAddress(), func() {
				ui.Text((ops.Forward{Local: local}).Address()).Style(s.Font(FontMono), s.FontSize(12), s.TextColor(pal.AccentInk)).Selectable()
			})
		}
	})
	forwardField(locales.KubeForwardDestination(), func() {
		destination := d.target.Namespace + "/" + d.target.Name
		if d.target.Kind == "service" {
			destination = locales.KubeForwardSelectedPod()
		}
		ui.Text(destination).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0))
	})
	ui.Text(locales.KubeForwardLifetime()).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint))
	ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
		ui.Button(locales.Cancel()).Key("forward-cancel").Style(s.Height(podActionHeight)).OnClick(func() {
			d.open = false
			a.cluster.notifyForward()
		})
		ui.PrimaryButton(locales.KubeForwardStart()).Key("forward-start").Style(s.Height(podActionHeight)).
			Disabled(func() bool {
				d.read()
				a.readKube()
				remote := currentRemote()
				local := parseForwardPort(d.local)
				blocked := local != 0 && a.forwardBusy(local)
				return remote == 0 || local == 0 || d.checkedPort != local || d.checkErr != nil || blocked
			}).
			OnClick(func() { a.startForward(d, currentRemote()) })
	})
}

func forwardField(label string, field func()) {
	ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.Width(108), s.NoShrink(true), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		field()
	})
}

// forwardList shows sessions in the current context, or across contexts
// on the Ports page.
// forwardList is the port forwards of the context, those of every context
// for "" (as the Ports and Kubernetes pages list them), each with the
// cluster it leads to there.
func (a *App) forwardList(context string) {
	onPorts := context == ""
	ui.Dynamic(func() {
		a.readKube()
		shown := slices.ContainsFunc(a.forwards, func(f *portForward) bool { return onPorts || f.target.Context == context })
		if !shown {
			return
		}
		ui.Column().Key("kube-forwards").Style(s.Gap(8), s.Padding(10, 14), s.Radius(12), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Divider)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Icon(Icon("cable")).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
				ui.Text(locales.KubeForwardList()).Style(s.FontSize(13), s.FontWeight(600), s.Grow(1))
				ui.Show(func() bool { return a.router.Path() != portsPage }, func() {
					ui.Button(locales.PortsTitle() + " ›").Key("forward-to-ports").OnClick(func() { a.router.Push(portsPage) })
				})
			})
			for _, f := range a.forwards {
				if onPorts || f.target.Context == context {
					a.forwardRow(f, onPorts)
				}
			}
		})
	})
}

func (a *App) forwardRow(f *portForward, onPorts bool) {
	c := ui.Current()
	label, bg, fg := locales.KubeForwardStarting(), pal.InfoSoft, pal.InfoText
	switch {
	case f.ended && f.pod.Name != "":
		label, bg, fg = locales.KubeForwardDisconnected(), pal.WarningSoft, pal.WarningText
	case f.ended:
		label, bg, fg = locales.KubeForwardFailed(), pal.DangerSoft, pal.DangerText
	case f.stopping:
		label = locales.KubeForwardStopping()
	case f.pod.Name != "":
		label, bg, fg = locales.KubeForwardActive(), pal.SuccessSoft, pal.SuccessText
	}
	target := f.target
	key := strings.Join([]string{target.Context, target.Namespace, target.Kind, target.UID, target.Kubectl, target.Address(), strconv.Itoa(target.Remote)}, "/")
	ui.Column().Key(key).Style(s.Gap(5), s.BorderColor(pal.Line), s.Padding(6, 0, 0, 0), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text(target.Address()).Style(s.Font(FontMono), s.FontSize(12)).Selectable()
			destination := target.Namespace + "/" + target.Kind + "/" + target.Name + ":" + strconv.Itoa(target.Remote)
			if target.Kind == "service" && f.pod.Name != "" {
				destination += " → pod/" + f.pod.Name + ":" + strconv.Itoa(f.pod.Port)
			}
			ui.Text("→ "+destination).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(130))
			if onPorts {
				ui.Button(target.Context + " ›").Key("forward-context").OnClick(func() {
					a.openCluster(target.Context)
					if target.Kind == "service" {
						a.cluster.kind = kindServices
					} else {
						a.cluster.kind = kindPods
					}
					a.NotifyKube()
				})
			}
			aiTag(label, bg, fg)
			if f.ended {
				if a.RunForward != nil && !a.forwardBusy(target.Local) {
					iconButton("refresh-cw", locales.KubeForwardReconnect()).OnClick(func() { a.reconnectForward(f) })
				}
				iconButton("x", locales.KubeForwardDismiss()).OnClick(func() { a.dismissForward(f) })
			} else {
				if f.pod.Name != "" && !f.stopping {
					if !inventory.IsNonHTTPPort(strconv.Itoa(target.Local)) && !inventory.IsNonHTTPPort(strconv.Itoa(target.Remote)) {
						iconButton("external-link", locales.PortsOpenBrowser()).OnClick(func() { c.OpenURL("http://" + target.Address()) })
					}
					iconButton("copy", locales.KubeForwardCopy()).OnClick(func() { c.WriteClipboard(target.Address()) })
				}
				ui.Button(locales.KubeForwardStop()).Key("forward-stop").Disabled(f.stopping).OnClick(func() {
					f.stopping = true
					a.NotifyKube()
					f.stop()
				})
			}
		})
		if f.ended && f.err != nil {
			msg := strings.TrimSpace(f.err.Error())
			if errors.Is(f.err, ops.ErrForwardPortBusy) {
				msg = locales.KubeForwardBusy(strconv.Itoa(target.Local))
			} else if errors.Is(f.err, ops.ErrForwardPodEnded) {
				msg = locales.KubeForwardPodEnded()
			} else if errors.Is(f.err, ops.ErrForwardTimeout) {
				msg = locales.KubeForwardTimeout()
			}
			ui.Text(msg).Style(s.FontSize(11.5), s.TextColor(pal.WarningText)).Selectable()
		}
	})
}
