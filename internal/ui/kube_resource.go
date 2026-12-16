package ui

import (
	"cmp"
	"context"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type kubeResourceForm struct {
	ref      ops.KubeResource
	draft    ops.KubeDraft
	editor   *editor.State
	previous string
	readAt   time.Time
	busy     bool
	open     bool
	err      error
}

func (a *App) resourceRef(kind, namespace, name, uid string) ops.KubeResource {
	in, _ := cliCopy(a.cliState(), "kubectl")
	ctxName := ui.Untrack(func() string { return a.router.Query("context") })
	return ops.KubeResource{Kubectl: in.Path, Context: ctxName, Kind: kind, Namespace: namespace, Name: name, UID: uid}
}

func (a *App) resourceForm(ref ops.KubeResource) *kubeResourceForm {
	s := &a.cluster
	if s.resources == nil {
		s.resources = make(map[ops.KubeResource]*kubeResourceForm)
	}
	form := s.resources[ref]
	if form == nil {
		form = &kubeResourceForm{ref: ref}
		s.resources[ref] = form
	}
	return form
}

func (a *App) resourceFormCurrent(f *kubeResourceForm) bool {
	return a.router.Path() == kubeClusterPage && a.router.Query("context") == f.ref.Context && a.cluster.resources[f.ref] == f
}

func (a *App) openResourceEditor(ref ops.KubeResource, tab int) {
	if ref.Kubectl == "" {
		return
	}
	f := a.resourceForm(ref)
	if tab < 0 {
		f.open = true
		a.cluster.resourceDialog = f
	} else {
		a.cluster.tab = tab
	}
	if !f.busy && (f.editor == nil || !f.editor.Buffer.Modified()) {
		a.loadResourceEditor(f)
	}
	a.NotifyKube()
}

func (a *App) loadResourceEditor(f *kubeResourceForm) {
	if f.ref.Kubectl == "" {
		return
	}
	f.busy, f.err = true, nil
	if f.editor != nil {
		f.editor.ReadOnly = true
		f.editor.Refresh()
	}
	a.NotifyKube()
	ref := f.ref
	runner := cmp.Or[run.Runner](a.Runner, run.Exec{})
	var draft ops.KubeDraft
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		var err error
		draft, err = ops.LoadKubeDraft(context.Background(), runner, env, ref, true)
		return ops.Plan{}, err
	}, func(_ ops.Plan, err error) {
		f.busy, f.err = false, err
		if f.editor != nil {
			f.editor.ReadOnly = false
			f.editor.Refresh()
		}
		if err != nil {
			a.NotifyKube()
			return
		}
		if f.editor != nil && f.editor.Buffer.Modified() {
			f.previous = f.editor.Buffer.String()
		}
		f.draft, f.readAt = draft, time.Now()
		buf := editor.NewBuffer(draft.YAML)
		buf.SetLanguage(editor.LanguageFor("resource.yaml"))
		f.editor = &editor.State{Buffer: buf, DiffBase: editor.NewBuffer(draft.YAML),
			Label: locales.KubeResourceYaml(), Font: editor.Font{Family: FontMono, Size: 12}, NoFolding: true, NoScrollPastEnd: true}
		a.NotifyKube()
	})
}

func (a *App) planResourceChange(f *kubeResourceForm, remove bool) {
	if f.busy || f.ref.Kubectl == "" {
		return
	}
	if a.op.running() {
		a.op.open = true
		a.NotifyOps()
		return
	}
	f.busy, f.err = true, nil
	ref, draft := f.ref, f.draft
	var yaml string
	if !remove {
		yaml = f.editor.Buffer.String()
		f.editor.ReadOnly = true
		f.editor.Refresh()
	}
	a.NotifyKube()
	runner := cmp.Or[run.Runner](a.Runner, run.Exec{})
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		ctx := context.Background()
		if remove {
			var err error
			draft, err = ops.LoadKubeDraft(ctx, runner, env, ref, false)
			if err != nil {
				return ops.Plan{}, err
			}
		}
		return ops.PlanKubeChange(ctx, runner, env, draft, yaml, remove)
	}, func(p ops.Plan, err error) {
		f.busy = false
		if !remove {
			f.editor.ReadOnly = false
			f.editor.Refresh()
		}
		if !a.resourceFormCurrent(f) {
			a.NotifyKube()
			return
		}
		if err != nil {
			if remove {
				a.proposeOrSay(p, err)
			} else {
				f.err = err
			}
			a.NotifyKube()
			return
		}
		wasRunning := a.op.running()
		a.Propose(p)
		if !wasRunning {
			a.op.after = func() {
				if a.resourceFormCurrent(f) {
					a.cluster.refresh++
					if !remove {
						f.editor.Buffer.MarkSaved()
						a.loadResourceEditor(f)
					}
					a.NotifyKube()
				}
			}
		}
		a.NotifyKube()
	})
}

func (a *App) resourceActions(ref ops.KubeResource, tab int) {
	if a.BuildPlan == nil || ref.UID == "" || ref.Kubectl == "" {
		return
	}
	busy := a.cluster.resources[ref] != nil && a.cluster.resources[ref].busy
	kubeIconAction("code-xml", locales.KubeResourceEdit()).
		OnClick(func() { a.openResourceEditor(ref, tab) })
	if a.LoadKubeRelated != nil && isRelatedCleanupKind(ref.Kind) {
		kubeDangerIconAction("brush-cleaning", locales.KubeCleanupRelatedMenu()).
			Disabled(busy || a.op.running()).OnClick(func() {
			a.openKubeRelatedCleanup(kube.CleanupItem{Kind: ref.Kind, Namespace: ref.Namespace, Name: ref.Name, UID: ref.UID})
		})
	}
	kubeDangerIconAction("trash-2", locales.KubeResourceDelete()).
		Disabled(busy).OnClick(func() { a.planResourceChange(a.resourceForm(ref), true) })
}

func (a *App) resourceMenu(ref ops.KubeResource) {
	logs := ref.Kind == "Job" && a.StreamLogs != nil && a.WatchCluster != nil && ref.Kubectl != ""
	manage := a.BuildPlan != nil && ref.Kubectl != ""
	if ref.UID == "" || !manage && !logs {
		return
	}
	rowMenu(iconButton("ellipsis", locales.MoreActions()), func(m *ui.Menu) {
		if logs {
			m.Item(locales.KubeLogsOpen()).Icon(menuIcon("scroll-text")).OnClick(func() {
				a.openOwnerLogs(ref)
			})
		}
		if manage {
			if logs {
				m.Separator()
			}
			m.Item(locales.KubeResourceEdit()).Icon(menuIcon("code-xml")).OnClick(func() {
				a.openResourceEditor(ref, -1)
			})
			m.Separator()
			if a.LoadKubeRelated != nil && isRelatedCleanupKind(ref.Kind) {
				dangerItem(m.Item(locales.KubeCleanupRelatedMenu()).Icon(menuIcon("brush-cleaning"))).OnClick(func() {
					a.openKubeRelatedCleanup(kube.CleanupItem{Kind: ref.Kind, Namespace: ref.Namespace, Name: ref.Name, UID: ref.UID})
				})
			}
			dangerItem(m.Item(locales.KubeResourceDelete()).Icon(menuIcon("trash-2"))).OnClick(func() {
				a.planResourceChange(a.resourceForm(ref), true)
			})
		}
	})
}

func (a *App) resourceEditor(f *kubeResourceForm) {
	if f == nil {
		return
	}
	c := ui.Current()
	ui.Column().Key(f.ref.UID).Style(style.Grow(1), style.MinHeight(0), style.Gap(8), style.Padding(0, 16, 12, 16)).Children(func() {
		ui.DynamicOn(func() *editor.State {
			a.readKube()
			return f.editor
		}, func(ed *editor.State) {
			if ed == nil {
				ui.Dynamic(func() {
					a.readKube()
					if f.err != nil {
						ui.Text(f.err.Error()).Style(style.FontSize(12), style.TextColor(pal.DangerText))
					}
					if f.busy {
						ui.Spinner().Style(style.Width(16), style.Height(16))
					} else {
						ui.Button(locales.KubeResourceReload()).Key("yaml-reload").OnClick(func() { a.loadResourceEditor(f) })
					}
				})
				return
			}
			ui.Dynamic(func() {
				a.readKube()
				ed.Version()
				changed := ed.Buffer.Modified()
				bg, fg := pal.Subtle, style.Palette.TextMuted
				title := locales.KubeResourceYaml()
				if changed {
					bg, fg = pal.ActiveRow, pal.AccentInk
					title = locales.KubeResourceDraft()
				}
				ui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center), style.Padding(8, 10), style.Radius(8), style.Background(bg)).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Text(title).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(fg))
						ui.Text(locales.KubeResourceVersion(f.draft.Version)+" · "+locales.KubeResourceReadAge(age(f.readAt))).
							Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
					})
					if f.previous != "" {
						iconButton("copy", locales.KubeResourceCopyDraft()).Style(style.Width(controlHeight), style.Height(controlHeight)).Disabled(f.busy).
							OnClick(func() { c.WriteClipboard(f.previous) })
					}
					ui.Button(locales.KubeResourceReload()).Key("yaml-reload").Style(style.Height(controlHeight)).Disabled(f.busy).
						OnClick(func() { a.loadResourceEditor(f) })
					ui.PrimaryButton(locales.KubeResourceCheck()).Key("yaml-check").Style(style.Height(controlHeight)).Disabled(f.busy || !changed).
						OnClick(func() { a.planResourceChange(f, false) })
				})
				if f.err != nil {
					ui.ScrollView().Key("yaml-error").Style(style.MaxHeight(72)).Children(func() {
						ui.Text(f.err.Error()).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.DangerText))
					})
				}
			})
			editor.View(ed).Key("resource-yaml").Style(
				style.Grow(1), style.MinHeight(0),
				style.BorderWidth(1), style.BorderColor(pal.Line),
				style.Radius(8), style.Overflow(style.Clip),
			)
		})
	})
}

func (a *App) resourceEditorDialog() {
	openSig := boundSignal(func() bool {
		a.readKube()
		f := a.cluster.resourceDialog
		return f != nil && f.open && a.resourceFormCurrent(f)
	}, func(v bool) {
		if f := a.cluster.resourceDialog; f != nil {
			f.open = v
			a.NotifyKube()
		}
	})
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		f := a.cluster.resourceDialog
		if f == nil {
			return
		}
		styleDialogPanel(backdrop, panel, 640)
		panel.Style(style.Height(484)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				dialogHeader(f.ref.Kind+" "+f.ref.Namespace+"/"+f.ref.Name, "", "kube-res-ed-x", func() {
					f.open = false
					a.NotifyKube()
				})
				a.resourceEditor(f)
			})
		})
	})
}
