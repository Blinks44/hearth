package ui

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// kubeReady is where a project's Kubernetes link stands, from what the
// scan found: Hearth does not ask the cluster for it.
type kubeReady struct {
	// ctx is the linked context, nil when kubeconfig has it no more.
	ctx *inventory.KubeContext
	// cluster is the kind cluster of a kind context, "" for another one;
	// kind is that cluster in the engine, nil when the engine has none
	// such or is down.
	cluster  string
	kind     *inventory.KindCluster
	engineUp bool
	// current is kubectl's current context, "" when none is chosen.
	current string
}

// kubeReadiness finds where link stands.
func (a *App) kubeReadiness(link store.KubeLink) kubeReady {
	cli := a.cliState()
	var r kubeReady
	for i, k := range cli.KubeContexts {
		if k.Name == link.Context && !k.Shadowed {
			r.ctx = &cli.KubeContexts[i]
		}
	}
	if cur := kubeCurrent(cli); cur != nil {
		r.current = cur.Name
	}
	if name, ok := strings.CutPrefix(link.Context, "kind-"); ok && a.Snapshot != nil {
		r.cluster = name
		_, d, up := a.kindEngine()
		r.engineUp = up
		if up {
			if i := slices.IndexFunc(d.KindClusters, func(k inventory.KindCluster) bool { return k.Name == name }); i >= 0 {
				r.kind = &d.KindClusters[i]
			}
		}
	}
	return r
}

// kubeContextNames are the contexts kubectl can use, the ones a project
// links to.
func kubeContextNames(cli inventory.CliState) []string {
	var names []string
	for _, k := range cli.KubeContexts {
		if !k.Shadowed {
			names = append(names, k.Name)
		}
	}
	return names
}

// kubeLinkDialog links a project to a context and namespace.
type kubeLinkDialog struct {
	open               bool
	dir                string
	context, namespace string
	// linked says the project has a link, which the dialog may remove.
	linked bool
}

// openKubeLink opens the link dialog of the project in dir, on its link,
// or else on kubectl's current context.
func (a *App) openKubeLink(dir string) {
	cli := a.cliState()
	names := kubeContextNames(cli)
	link, linked := a.KubeLinks[dir]
	d := kubeLinkDialog{open: true, dir: dir, linked: linked, namespace: link.Namespace}
	switch {
	case slices.Contains(names, link.Context):
		d.context = link.Context
	case kubeCurrent(cli) != nil && slices.Contains(names, kubeCurrent(cli).Name):
		d.context = kubeCurrent(cli).Name
	case len(names) > 0:
		d.context = names[0]
	}
	if d.context != link.Context {
		d.namespace = ""
	}
	a.kubeLink = d
	a.NotifyKube()
}

// kubeLinkView is the link dialog: the context, its namespace and what
// linking changes, which is Hearth's settings alone.
func (a *App) kubeLinkView() {
	d := &a.kubeLink
	openSig := boundSignal(
		func() bool { a.readKube(); return d.open },
		func(v bool) { d.open = v; a.NotifyKube() },
	)
	ctxSig := boundSignal(
		func() string { a.readKube(); return d.context },
		func(v string) { d.context = v; a.NotifyKube() },
	)
	nsSig := boundSignal(
		func() string { a.readKube(); return d.namespace },
		func(v string) { d.namespace = v; a.NotifyKube() },
	)
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, 600)
		eval := func() (inventory.CliState, []string, inventory.KubeContext, string, bool) {
			a.readKube()
			a.readSnap()
			cli := a.cliState()
			names := kubeContextNames(cli)
			var ctx inventory.KubeContext
			if i := slices.IndexFunc(cli.KubeContexts, func(k inventory.KubeContext) bool { return k.Name == d.context && !k.Shadowed }); i >= 0 {
				ctx = cli.KubeContexts[i]
			}
			value := strings.TrimSpace(d.namespace)
			ns := value
			if ns == "" {
				ns = namespaceOf(ctx)
			}
			ok := a.LinkKube != nil && ctx.Name != "" && ops.KubeNamespaceValid(ns)
			return cli, names, ctx, ns, ok
		}
		save := func() {
			_, _, ctx, ns, ok := eval()
			if !ok {
				return
			}
			d.open = false
			a.NotifyKube()
			a.LinkKube(d.dir, &store.KubeLink{Context: ctx.Name, Namespace: ns})
		}
		row := func(label string, body func()) {
			ui.Row().Style(s.Gap(12), s.MinHeight(32), s.Align(s.Center)).Children(func() {
				ui.Text(label).Style(s.FontSize(13), s.Width(150), s.NoShrink(true))
				body()
			})
		}
		ui.Column().Children(func() {
			dialogHeader(locales.KubeLinkTitle(filepath.Base(d.dir)), locales.KubeLinkLead(), "kube-link-x", func() {
				d.open = false
				a.NotifyKube()
			})
			ui.Column().Style(s.Gap(6), s.Padding(14, dialogPadX)).Children(func() {
				_, names, ctx, _, _ := eval()
				if len(names) == 0 {
					ui.Text(locales.KubeNoContexts()).Style(s.FontSize(12), s.TextColor(pal.WarningText))
					return
				}
				row(locales.KubeContextLabel(), func() {
					styledSelect(ctxSig, names).Label(locales.KubeContextLabel()).Style(s.Width(220))
					clipped(func() string {
						_, _, curCtx, _, _ := eval()
						return locales.KubeLinkContextHint(curCtx.Cluster, tilde(curCtx.File, a.Home))
					}).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0))
				})
				row(locales.KubeNamespaceLabel(), func() {
					ui.TextInput(nsSig).Placeholder(namespaceOf(ctx)).OnSubmit(save).Key("kube-link-namespace").Label(locales.KubeNamespaceLabel()).Style(s.Width(220))
					hintInfo := func() (string, s.Color) {
						_, _, _, ns, _ := eval()
						if !ops.KubeNamespaceValid(ns) {
							return locales.KubeNamespaceInvalid(), pal.WarningText
						}
						return locales.KubeNamespaceMayMiss(), pal.TextFaint
					}
					ui.Text(func() string {
						h, _ := hintInfo()
						return h
					}).Style(s.FontSize(11.5), s.TextColor(func() s.Color {
						_, col := hintInfo()
						return col
					}), s.Grow(1), s.MinWidth(0))
				})
			})
			ui.Dynamic(func() {
				cli, _, ctx, _, _ := eval()
				if ctx.Name == "" {
					return
				}
				lines := []string{locales.KubeLinkSaved()}
				if cur := kubeCurrent(cli); cur != nil && cur.Name != ctx.Name {
					lines = append(lines, locales.KubeLinkKubectlKept(cur.Name, ctx.Name))
				}
				lines = append(lines, locales.KubeLinkManifests())
				ui.Column().Style(s.Gap(6), s.Padding(12, dialogPadX, 14, dialogPadX), s.Background(pal.Subtle), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
					ui.Text(strings.ToUpper(locales.KindWhatHappens())).Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(pal.TextFaint))
					for i, line := range lines {
						ui.Row().Style(s.Gap(12)).Children(func() {
							ui.Text(strconv.Itoa(i+1)).Style(s.FontSize(12), s.TextColor(pal.TextFaint), s.Width(10), s.NoShrink(true))
							ui.Text(line).Style(s.FontSize(12.5), s.Grow(1), s.MinWidth(0))
						})
					}
				})
			})
			ui.Row().Style(s.Gap(actionButtonGap), s.Padding(12, dialogPadX), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				if d.linked && a.LinkKube != nil {
					ui.Button(locales.KubeUnlink()).Key("kube-unlink").Style(s.Height(controlHeight)).OnClick(func() {
						d.open = false
						a.LinkKube(d.dir, nil)
						a.NotifyKube()
					})
				}
				ui.Box().Style(s.Grow(1), s.Height(1))
				ui.Button(locales.Cancel()).Style(s.Height(controlHeight)).OnClick(func() {
					d.open = false
					a.NotifyKube()
				})
				ui.PrimaryButton(locales.KubeLinkSave()).Key("kube-link-save").Style(s.Height(controlHeight)).Disabled(func() bool {
					_, _, _, _, ok := eval()
					return !ok
				}).OnClick(save)
			})
		})
	})
}

// projectKubeCard is the project's Kubernetes: the linked context and
// its access, the kind cluster behind it, kubectl's own context, and the
// manifests. Shown when the project has
// manifests or a link.
func (a *App) projectKubeCard(p projects.Project) {
	ui.Dynamic(func() {
		a.readKube()
		a.readSnap()
		link, linked := a.KubeLinks[p.Dir]
		if !linked && len(p.Kube) == 0 {
			return
		}
		var r kubeReady
		if linked {
			r = a.kubeReadiness(link)
		}
		cli := a.cliState()
		kubectl, hasKubectl := cliCopy(cli, "kubectl")
		ui.Column().Style(s.Gap(6)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Padding(0, 4), s.Align(s.Center)).Children(func() {
				ui.Text("Kubernetes").Style(s.FontSize(13.5), s.FontWeight(600), s.TextColor(s.Palette.Text), s.SingleLine(true), s.NoShrink(true))
				clipped(locales.KubeCardAside()).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0))
				switch {
				case !linked || a.LinkKube == nil:
				case r.ctx == nil:
					ui.Button(locales.KubeUnlink()).Key("kube-unlink").Style(s.Height(rowControlHeight)).OnClick(func() {
						a.LinkKube(p.Dir, nil)
						a.NotifyKube()
					})
				default:
					ui.Button(locales.KubeLinkChange()).Key("kube-link").Style(s.Height(rowControlHeight)).OnClick(func() { a.openKubeLink(p.Dir) })
				}
			})
			ui.Column().Style(s.Radius(12), s.Overflow(s.Clip), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Divider)).Children(func() {
				ui.Column().Style(s.Margin(-1, 0, 0, 0)).Children(func() {
					if !linked {
						listRow(locales.KubeNotLinked(), false, locales.KubeNotLinkedCaption(), func() {
							if a.LinkKube != nil && len(kubeContextNames(cli)) > 0 {
								ui.Button(locales.KubeLinkButton()).Key("kube-link").Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() { a.openKubeLink(p.Dir) })
							}
						})
					} else {
						title := locales.KubeLinkName(link.Context, link.Namespace)
						if r.ctx == nil {
							listRow(title, false, locales.KubeContextGone(), func() {
								aiTag(locales.KubeContextMissing(), pal.DangerSoft, pal.DangerText)
								if a.LinkKube != nil && len(kubeContextNames(cli)) > 0 {
									ui.Button(locales.KubeChooseOther()).Key("kube-other").Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() { a.openKubeLink(p.Dir) })
								}
							})
						} else {
							k := *r.ctx
							listRow(title, false, locales.KubeLinkCaption(tilde(k.File, a.Home)), func() {
								if check, ok := a.kubeChecks[k.Name]; ok {
									a.kubeAccessTag(k, check)
								}
								if hasKubectl && a.CheckKube != nil {
									ui.Button(locales.KubeCheck()).Key("kube-check").Style(s.Height(rowControlHeight), s.NoShrink(true)).Disabled(a.kubeChecks[k.Name].running).OnClick(func() { a.checkKube(kubectl.Path, k) })
								}
								if a.WatchCluster != nil {
									ui.Button(locales.KubeClusterOpen()).Key("kube-open").Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() {
										a.setNamespaces(k.Name, []string{cmp.Or(link.Namespace, namespaceOf(k))})
										a.cluster.kind = kindServices
										a.openCluster(k.Name)
									})
								}
							})
						}
						a.projectKindRow(p.Dir, r)
						if r.ctx != nil && r.current != link.Context {
							title := locales.KubeNoCurrentTitle()
							if r.current != "" {
								title = locales.KubeOtherCurrent(r.current)
							}
							listRow(title, false, locales.KubeOtherCurrentCaption(), func() {
								if r.current != "" {
									aiTag(locales.KubeOtherTag(), pal.WarningSoft, pal.WarningText)
								}
								if hasKubectl && a.BuildPlan != nil {
									from, to := r.current, link.Context
									ui.Button(locales.KubeUseFor(to)).Key("kube-use").Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() {
										a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
											return ops.KubeContextPlan(kubectl.Path, from, to, env, run.Exec{})
										}, a.proposeThen(a.refreshKubeConfigAfter))
									})
								}
							})
						}
					}
					canApply := hasKubectl && r.ctx != nil && a.BuildPlan != nil && a.PickManifest != nil
					if len(p.Kube) > 0 || canApply {
						label, caption := locales.KubeApplySource(), ""
						if len(p.Kube) > 0 {
							label, caption = locales.KubeManifests(strings.Join(p.Kube, " · ")), locales.KubeManifestsCaption()
						}
						listRow(label, false, caption, func() {
							if a.Shell != nil && len(p.Kube) > 0 {
								first := filepath.Join(p.Dir, strings.TrimSuffix(p.Kube[0], "/"))
								iconButton("folder-open", locales.PrepareOpenFolder()).OnClick(func() { a.Shell.ShowItemInFolder(first) })
							}
							if canApply {
								ui.Button(locales.KubeApplyOpen()).Key("kube-apply").Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() {
									a.openProjectApply(p, kubectl.Path, link.Context, cmp.Or(link.Namespace, namespaceOf(*r.ctx)))
								})
							}
						})
					}
				})
			})
		})
	})
}

// projectKindRow is the kind cluster behind a project's kind context: how
// its nodes run, or that the engine has it no more, to create again.
func (a *App) projectKindRow(dir string, r kubeReady) {
	if r.cluster == "" {
		return
	}
	switch {
	case r.kind != nil:
		engine, _, _ := a.kindEngine()
		parts := []string{locales.KindNodes(r.kind.Nodes)}
		if r.kind.Version != "" {
			parts = append(parts, "Kubernetes "+r.kind.Version)
		}
		parts = append(parts, locales.KindInDocker(engineName(engine)))
		listRow(locales.KindClusterTitle(r.cluster), false, strings.Join(parts, " · "), func() {
			bg, fg := pal.SuccessSoft, pal.SuccessText
			if r.kind.Running != r.kind.Nodes {
				bg, fg = pal.WarningSoft, pal.WarningText
			}
			aiTag(kindState(*r.kind), bg, fg)
			ui.Button(locales.SettingsOpen()).Key("kind-open").Style(s.NoShrink(true)).OnClick(func() {
				if r.ctx != nil && a.WatchCluster != nil {
					a.openCluster(r.ctx.Name)
					return
				}
				a.router.Push(kubePage)
			})
		})
	case !r.engineUp:
		listRow(locales.KindEngineDown(), false, locales.KindEngineDownCaption(), func() {})
	default:
		listRow(locales.KubeKindGone(r.cluster), false, locales.KubeKindGoneCaption(), func() {
			if _, found := cliCopy(a.cliState(), "kind"); found && a.BuildPlan != nil {
				ui.Button(locales.KubeKindCreate()).Key("kind-again").Style(s.NoShrink(true)).OnClick(func() { a.openKindDialogFor(r.cluster, dir) })
			}
		})
	}
}

// kubeProjectTag says where a linked project stands, in a word: the
// context gone, its check, its kind cluster.
func (a *App) kubeProjectTag(r kubeReady) {
	switch {
	case r.ctx == nil:
		aiTag(locales.KubeContextMissing(), pal.DangerSoft, pal.DangerText)
	case a.kubeChecks[r.ctx.Name] != (kubeCheck{}):
		a.kubeAccessTag(*r.ctx, a.kubeChecks[r.ctx.Name])
	case r.kind != nil && r.kind.Running == r.kind.Nodes:
		aiTag(kindState(*r.kind), pal.SuccessSoft, pal.SuccessText)
	case r.kind != nil:
		aiTag(kindState(*r.kind), pal.WarningSoft, pal.WarningText)
	case r.cluster != "" && r.engineUp:
		aiTag(locales.KubeKindMissingTag(), pal.WarningSoft, pal.WarningText)
	}
}

// kubeProjectsCount is how many projects the Projects tab lists: the
// linked ones and the ones with manifests.
func (a *App) kubeProjectsCount() int {
	n := 0
	for _, p := range a.Projects {
		if _, linked := a.KubeLinks[p.Dir]; linked || len(p.Kube) > 0 {
			n++
		}
	}
	return n
}

// kubeProjectTable lists the projects linked to a context, and the ones
// with manifests and no link.
func (a *App) kubeProjectTable() {
	var linked, unlinked []projects.Project
	for _, p := range a.Projects {
		link, ok := a.KubeLinks[p.Dir]
		switch {
		case ok && a.kubeMatch(filepath.Base(p.Dir), p.Dir, link.Context, link.Namespace):
			linked = append(linked, p)
		case !ok && len(p.Kube) > 0 && a.kubeMatch(filepath.Base(p.Dir), p.Dir):
			unlinked = append(unlinked, p)
		}
	}
	manifestTags := func(dirs []string) func() {
		if len(dirs) == 0 {
			return nil
		}
		return func() {
			for _, m := range dirs[:min(len(dirs), 3)] {
				aiTag(m, pal.Muted, pal.MonoText).Style(s.NoShrink(true))
			}
			if len(dirs) > 3 {
				aiTag("+"+strconv.Itoa(len(dirs)-3), pal.Muted, pal.TextFaint).Style(s.NoShrink(true))
			}
		}
	}
	ui.Column().Style(s.Gap(12)).Children(func() {
		if len(linked)+len(unlinked) == 0 {
			groupIsland("kube-no-projects", func() {
				cardNote(locales.KubeNoProjects())
			})
			return
		}
		if len(linked) > 0 {
			titledGroupIsland("kube-linked", nil, locales.KubeLinkedGroup(), func() {
				ui.Text(strconv.Itoa(len(linked))).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
			}, func() {
				for i, p := range linked {
					proj := p
					link := a.KubeLinks[proj.Dir]
					r := a.kubeReadiness(link)
					projectRow(projectRowSpec{
						key:            "kube-project:" + proj.Dir,
						iconKey:        a.projectIconKey(proj),
						name:           filepath.Base(proj.Dir),
						subtitle:       locales.KubeLinkName(link.Context, link.Namespace) + " · " + tilde(proj.Dir, a.Home),
						inlineTags:     manifestTags(proj.Kube),
						actionLabel:    locales.Details(),
						showChevron:    true,
						interactiveEnd: true,
						first:          i == 0,
						onClick:        func() { a.router.Push(projectPath(proj.Dir)) },
						end: func() {
							a.kubeProjectTag(r)
							if r.ctx != nil && a.WatchCluster != nil {
								ctxName := r.ctx.Name
								ns := cmp.Or(link.Namespace, namespaceOf(*r.ctx))
								ui.Button(locales.KubeOpenCluster()).Key("open-cluster").Style(s.NoShrink(true)).OnClick(func() {
									if ns != "" {
										a.setNamespaces(ctxName, []string{ns})
									}
									a.openCluster(ctxName)
								})
							}
						},
					})
				}
			})
		}
		if len(unlinked) > 0 {
			titledGroupIsland("kube-unlinked", nil, locales.KubeUnlinkedGroup(), func() {
				ui.Text(strconv.Itoa(len(unlinked))).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
			}, func() {
				for i, p := range unlinked {
					proj := p
					projectRow(projectRowSpec{
						key:            "kube-project:" + proj.Dir,
						iconKey:        a.projectIconKey(proj),
						name:           filepath.Base(proj.Dir),
						subtitle:       tilde(proj.Dir, a.Home),
						inlineTags:     manifestTags(proj.Kube),
						actionLabel:    locales.Details(),
						showChevron:    true,
						interactiveEnd: true,
						first:          i == 0,
						onClick:        func() { a.router.Push(projectPath(proj.Dir)) },
						end: func() {
							aiTag(locales.KubeNotLinkedTag(), pal.Muted, s.Palette.TextMuted)
							if a.LinkKube != nil && len(kubeContextNames(a.cliState())) > 0 {
								ui.Button(locales.KubeLinkButton()).Key("link").OnClick(func() { a.openKubeLink(proj.Dir) })
							}
						},
					})
				}
			})
		}
	})
}

// kubeProjectsOf names the projects linked to the context.
func (a *App) kubeProjectsOf(context string) []string {
	var names []string
	for _, p := range a.Projects {
		if link, ok := a.KubeLinks[p.Dir]; ok && link.Context == context {
			names = append(names, filepath.Base(p.Dir))
		}
	}
	return names
}
