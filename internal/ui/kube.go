package ui

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// kubePage is Kubernetes: kubeconfig's contexts by file, kubectl and Helm.
const kubePage = "/tools/kubernetes"

// kubeCommands are the Kubernetes tools the page lists, which CLI & clouds
// leaves to it.
var kubeCommands = []string{"kubectl", "helm", "kind"}

// kubeNamespaceDialog asks for the namespace of a context.
type kubeNamespaceDialog struct {
	open                bool
	context, from, file string
	value               string
}

// kubeCurrent is kubectl's current context, nil when none is chosen.
func kubeCurrent(cli inventory.CliState) *inventory.KubeContext {
	cc := cliContext(cli, "kubectl")
	if cc == nil {
		return nil
	}
	for i, k := range cli.KubeContexts {
		if k.Name == cc.Name && !k.Shadowed {
			return &cli.KubeContexts[i]
		}
	}
	// A current context no file defines.
	return &inventory.KubeContext{Name: cc.Name, File: cc.File}
}

// kubeContextCount is how many contexts kubectl can use: a shadowed one
// is not among them.
func kubeContextCount(cli inventory.CliState) int {
	n := 0
	for _, k := range cli.KubeContexts {
		if !k.Shadowed {
			n++
		}
	}
	return n
}

// kubeExistingFiles counts kubeconfig files that exist on disk.
func kubeExistingFiles(cli inventory.CliState) int {
	n := 0
	for _, f := range cli.KubeFiles {
		if !f.Missing {
			n++
		}
	}
	return n
}

// kubeFileExists reports whether path appears in cli.KubeFiles as an existing
// file on disk.
func kubeFileExists(cli inventory.CliState, path string) bool {
	for _, f := range cli.KubeFiles {
		if f.Path == path {
			return !f.Missing
		}
	}
	return false
}

// kubeCurrentBroken reports that kubectl's current-context is set, but no
// kubeconfig file defines a context with that name.
func kubeCurrentBroken(cli inventory.CliState, current *inventory.KubeContext) bool {
	if current == nil {
		return false
	}
	for _, k := range cli.KubeContexts {
		if k.Name == current.Name && !k.Shadowed {
			return false
		}
	}
	return true
}

// namespaceOf is the namespace a context selects, default when it names none.
func namespaceOf(k inventory.KubeContext) string {
	if k.Namespace == "" {
		return "default"
	}
	return k.Namespace
}

func (a *App) kubeView(p page) {
	kubeTabSig := boundSignal(
		func() int { a.readKube(); return a.kubeTab },
		func(v int) { a.kubeTab = v; a.NotifyKube() },
	)
	kubeFilterSig := boundSignal(
		func() string { a.readKube(); return a.kubeFilter },
		func(v string) { a.kubeFilter = v; a.NotifyKube() },
	)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{
			after: func() {
				ui.Dynamic(func() {
					a.readSnap()
					a.readKube()
					if a.Snapshot == nil {
						return
					}
					cli := a.cliState()
					current := kubeCurrent(cli)
					if current != nil && a.kubeContext(current.Name) != nil && a.WatchCluster != nil {
						name := current.Name
						ui.Button(locales.KindCreateButton()).Key("kind-create").Style(s.Height(controlHeight)).OnClick(a.openKindDialog)
						ui.PrimaryButton(locales.DockerOpenContext(name)).Key("kube-open-context").Style(s.Height(controlHeight)).OnClick(func() { a.openCluster(name) })
						return
					}
					ui.PrimaryButton(locales.KindCreateButton()).Key("kind-create").Style(s.Height(controlHeight)).OnClick(a.openKindDialog)
				})
			},
			help: func() {
				helpSection(locales.KubeHow(), "", true, func() {
					helpRow(locales.KubeHowScan(), locales.KubeHowScanCaption(), true)
					helpRow(locales.KubeHowPlan(), locales.KubeHowPlanCaption(), false)
					helpRow(locales.KubeHowSecrets(), locales.KubeHowSecretsCaption(), false)
				})
			},
		})
		a.kubeNamespaceDialog()
		a.kubeConfigCreateDialog()
		a.kindDialog()
		a.kubeLinkView()
		ui.Column().Style(s.NoShrink(true), s.Padding(20, 28, 10, 28)).Children(func() {
			ui.Row().Style(
				s.Gap(10),
				s.Align(s.Center),
				s.When(narrow, s.Wrap(true)),
			).Children(func() {
				ui.DynamicOn(func() [4]int {
					a.readSnap()
					a.readKube()
					cli := a.cliState()
					existingFiles := kubeExistingFiles(cli)
					filesCount := len(cli.KubeFiles)
					if !cli.KubeconfigSet && existingFiles == 0 {
						filesCount = 0
					}
					return [4]int{kubeContextCount(cli), cliFound(cli, kubeCommands), a.kubeProjectsCount(), filesCount}
				}, func(counts [4]int) {
					segments("kube-tabs", kubeTabSig, []segment{
						{locales.KubeContextsCard(), strconv.Itoa(counts[0])},
						{locales.KubeToolsTab(), strconv.Itoa(counts[1])},
						{locales.KubeProjectsTab(), strconv.Itoa(counts[2])},
						{locales.KubeFilesTab(), strconv.Itoa(counts[3])},
					})
				})
				ui.Box().Style(s.Grow(1), s.Height(1))
				ui.Show(func() bool {
					a.readSnap()
					a.readKube()
					cli := a.cliState()
					_, ok := cliCopy(cli, "kubectl")
					return ok && a.kubeTab == 0 && a.CheckKube != nil && kubeContextCount(cli) > 0
				}, func() {
					headerRefreshButton(
						"kube-check-all",
						func() string {
							a.readSnap()
							if kubeContextCount(a.cliState()) == 1 {
								return locales.KubeCheckAccess()
							}
							return locales.KubeCheckAll()
						},
						func() bool {
							a.readKube()
							a.readSnap()
							return slices.ContainsFunc(a.cliState().KubeContexts, func(k inventory.KubeContext) bool { return a.kubeChecks[k.Name].running })
						},
						false,
						func() {
							cli := a.cliState()
							in, ok := cliCopy(cli, "kubectl")
							if !ok {
								return
							}
							for _, k := range cli.KubeContexts {
								if !k.Shadowed {
									a.checkKube(in.Path, k)
								}
							}
						},
					)
				})
				ui.SearchField(kubeFilterSig).Placeholder(locales.KubeFilter()).Key("kube-filter").Ref(&a.filterField).Style(s.Height(controlHeight), s.Width(200))
			})
		})
		a.canvasScroll("kube-scroll", func() {
			ui.Column().Style(s.Gap(18), s.Padding(4, 28, 24, 28)).Children(func() {
				columns(12, func() {
					ui.Dynamic(func() {
						a.readSnap()
						a.readKube()
						a.readGeneral()
						if a.Snapshot == nil {
							toolNote(locales.CleanupWaiting())
							return
						}
						cli := a.cliState()
						current := kubeCurrent(cli)
						switch a.kubeTab {
						case 1:
							a.kubeTools(cli)
						case 2:
							a.kubeProjectTable()
						case 3:
							a.kubeFiles(cli)
						default:
							a.kubeContextTable(cli, current)
						}
					})
				}, func() {
					ui.Dynamic(func() {
						a.readSnap()
						a.readKube()
						a.readGeneral()
						cli := a.cliState()
						current := kubeCurrent(cli)
						if a.Snapshot != nil {
							a.kubeMissingCard(cli)
							a.forwardList("")
							a.kindClustersCard(cli, current)
						}
						a.kubeTerminalCard(cli, current)
					})
				})
			})
		})
	})
}

// kubeMatch reports that a row fits the page's filter.
func (a *App) kubeMatch(words ...string) bool {
	filter := strings.ToLower(strings.TrimSpace(a.kubeFilter))
	return filter == "" || slices.ContainsFunc(words, func(w string) bool { return strings.Contains(strings.ToLower(w), filter) })
}

// kubeContextTable lists the contexts by kubeconfig file, in kubectl's
// merge order.
func (a *App) kubeContextTable(cli inventory.CliState, current *inventory.KubeContext) {
	shown := 0
	ui.Column().Style(s.Gap(12)).Children(func() {
		for _, f := range cli.KubeFiles {
			rows := slices.DeleteFunc(slices.Clone(cli.KubeContexts), func(k inventory.KubeContext) bool {
				return k.File != f.Path || !a.kubeMatch(k.Name, k.Cluster, k.Namespace)
			})
			if len(rows) == 0 {
				continue
			}
			file, grpRows := f, rows
			ui.Column().Key("kube-group:" + file.Path).Style(s.Gap(6)).Children(func() {
				a.kubeFileGroupHead(file, len(grpRows))
				groupIsland("", func() {
					for _, k := range grpRows {
						a.kubeContextRow(cli, k, current)
					}
				})
			})
			shown += len(rows)
		}
		if shown == 0 {
			groupIsland("kube-empty", func() {
				if len(cli.KubeContexts) > 0 {
					cardNote(locales.CleanupNone())
				} else {
					a.kubeEmptyState(cli)
				}
			})
		}
	})
}

func (a *App) kubeFileGroupHead(f inventory.KubeFile, n int) {
	groupSectionHeader(nil, tilde(f.Path, a.Home), func() {
		ui.Text(strconv.Itoa(n)).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
		if a.canOpenFile() && !f.Missing {
			path := f.Path
			iconButton("external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(path) })
		}
	})
}

func kubeContextIcon(k inventory.KubeContext) string {
	hay := strings.ToLower(k.Name + " " + k.Cluster + " " + k.Auth)
	switch {
	case strings.Contains(hay, "arn:aws") || strings.Contains(hay, "eks") || strings.Contains(hay, "aws"):
		return "brand/aws"
	case strings.Contains(hay, "gke_") || strings.Contains(hay, "gke") || strings.Contains(hay, "gcloud") || strings.Contains(hay, "gcp"):
		return "brand/googlecloud"
	case strings.Contains(hay, "aks") || strings.Contains(hay, "azure") || strings.Contains(hay, "kubelogin"):
		return "brand/azure"
	case strings.Contains(hay, "colima"):
		return "brand/colima"
	case strings.Contains(hay, "rancher-desktop") || strings.Contains(hay, "rancher"):
		return "brand/rancher"
	case strings.Contains(hay, "k3s") || strings.Contains(hay, "k3d-"):
		return "brand/k3s"
	case strings.Contains(hay, "docker-desktop") || strings.Contains(hay, "orbstack"):
		return "brand/docker"
	case strings.Contains(hay, "kind-") ||
		strings.Contains(hay, "minikube") ||
		strings.Contains(hay, "microk8s") ||
		strings.Contains(hay, "localhost") ||
		strings.Contains(hay, "127.0.0.1"):
		return "lucide/container"
	default:
		return "brand/kubernetes"
	}
}

// kubeContextRow is a context: its cluster, namespace and sign-in program,
// whether kubectl uses it, what its last check found, and the check and
// the plans to use it or change its namespace.
func (a *App) kubeContextRow(cli inventory.CliState, k inventory.KubeContext, current *inventory.KubeContext) {
	c := ui.Current()
	isCurrent := current != nil && !k.Shadowed && k.Name == current.Name
	parts := []string{locales.KubeCluster(k.Cluster), locales.KubeNamespace(namespaceOf(k))}
	if k.Auth != "" {
		// Shown before a check runs it.
		parts = append(parts, locales.KubeAuthVia(tilde(k.Auth, a.Home)))
	}
	for _, name := range a.kubeProjectsOf(k.Name) {
		parts = append(parts, locales.KubeProjectOf(name))
	}
	if k.Shadowed {
		parts = []string{locales.KubeShadowedCaption()}
	}
	in, found := cliCopy(cli, "kubectl")
	plans := found && a.BuildPlan != nil && !k.Shadowed
	// A shadowed context is never checked: its name is the other one's.
	check, checked := a.kubeChecks[k.Name]
	checked = checked && !k.Shadowed
	from := ""
	if current != nil {
		from = current.Name
	}
	// The row's right-click and its ⋯ open the same menu.
	menu := func(m *ui.Menu) {
		if found && a.CheckKube != nil {
			m.Item(locales.KubeCheckAccess()).Icon(menuIcon("activity")).Disabled(check.running).OnClick(func() {
				a.checkKube(in.Path, k)
			})
		}
		if plans {
			m.Item(locales.KubeUse()).Icon(menuIcon("check")).Disabled(isCurrent).OnClick(func() {
				a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
					return ops.KubeContextPlan(in.Path, from, k.Name, env, run.Exec{})
				}, a.proposeThen(a.refreshKubeConfigAfter))
			})
			m.Item(locales.KubeNamespaceChange()).Icon(menuIcon("folder-tree")).OnClick(func() {
				a.kubeNS = kubeNamespaceDialog{open: true, context: k.Name, from: k.Namespace, file: k.File, value: k.Namespace}
				a.NotifyKube()
			})
		}
		pinLabel, pinIcon := locales.KubeContextPin(), "star"
		if a.isContextPinned(k.Name) {
			pinLabel, pinIcon = locales.KubeContextUnpin(), "star-filled"
		}
		m.Item(pinLabel).Icon(menuIcon(pinIcon)).OnClick(func() {
			a.togglePinContext(k.Name)
		})
		mcpAllowed := a.HearthMCP.IsKubeContextAllowed(k.Name)
		mcpLabel, mcpIcon := locales.KubeContextAllowMCP(), "shield"
		if mcpAllowed {
			mcpLabel, mcpIcon = locales.KubeContextRevokeMCP(), "eye-off"
		}
		m.Item(mcpLabel).Icon(menuIcon(mcpIcon)).OnClick(func() {
			a.HearthMCP.SetKubeContextAllowed(k.Name, !mcpAllowed)
			if a.OnSettings != nil {
				a.OnSettings()
			}
			a.NotifyKube()
		})
		m.Separator()
		m.Item(locales.KubeCopyContext()).Icon(menuIcon("copy")).OnClick(func() {
			c.WriteClipboard(k.Name)
			c.Toast(locales.KubeNameCopied(k.Name))
		})
		if a.canOpenFile() {
			m.Item(locales.KubeOpenKubeconfig(filepath.Base(k.File))).Icon(menuIcon("file-text")).OnClick(func() {
				a.openFile(k.File)
			})
		}
		if plans {
			m.Separator()
			dangerItem(m.Item(locales.KubeDeleteContext()).Icon(menuIcon("trash-2"))).OnClick(func() {
				a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
					return ops.KubeContextDeletePlan(in.Path, k.Name, from, tilde(k.File, a.Home), a.kubeProjectsOf(k.Name), env, run.Exec{})
				}, a.proposeThen(a.refreshKubeConfigAfter))
			})
		}
	}
	openable := !k.Shadowed && a.WatchCluster != nil
	var row ui.Element
	if openable {
		row = ui.ButtonBase().Key("kube-ctx:"+k.Name).
			Group().
			Style(
				s.Direction(s.Horizontal),
				s.Gap(10),
				s.Padding(6, 16),
				s.MinHeight(kubeRowMinHeight),
				s.Align(s.Center),
				s.BorderColor(pal.Line),
				s.BorderWidth(0, 0, 1, 0),
				s.Hover(s.Background(pal.RowHover)),
				colorFade,
			).
			Label(k.Name).
			OnClick(func() { a.openCluster(k.Name) })
	} else {
		row = ui.Row().Key("kube-ctx:"+k.Name).Style(s.Gap(10), s.Padding(6, 16), s.MinHeight(kubeRowMinHeight), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0))
	}
	if !k.Shadowed {
		contextMenu(row, menu)
	}
	row.Children(func() {
		entityTile(kubeContextIcon(k), 28)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			clipped(k.Name).Style(s.FontSize(13))
			clipped(strings.Join(parts, " · ")).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint))
			if detail := kubeAccessDetail(k, check); checked && detail != "" {
				clipped(detail).Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted))
			}
		})
		if isCurrent {
			aiTag(locales.KubeInKubectl(), pal.InfoSoft, pal.InfoText)
		}
		if !k.Shadowed && a.HearthMCP.IsKubeContextAllowed(k.Name) {
			aiTag(locales.DbMCPRoPill(), pal.AccentSoft, pal.AccentInk)
		}
		if k.Shadowed {
			aiTag(locales.KubeShadowed(), pal.Muted, s.Palette.TextMuted)
			disabledIconButton("ellipsis", locales.MoreActions())
			return
		}
		if checked {
			a.kubeAccessTag(k, check)
		}
		if openable {
			ui.Icon(Icon("chevron-right")).Style(
				s.Width(14),
				s.Height(14),
				s.NoShrink(true),
				s.TextColor(pal.TextFaint),
				s.GroupHover(s.TextColor(Accent)),
			)
			rowActionDivider()
		}
		moreBtn := iconButton("ellipsis", locales.MoreActions())
		rowMenu(moreBtn, menu)
	})
}

// kubeMissingCard offers the Kubernetes tools the computer lacks, as the
// other tools' pages offer theirs: kubectl reads the clusters, Helm its
// releases and kind makes local ones. A sign-in program a check did not
// find is named, for its maker installs it.
func (a *App) kubeMissingCard(cli inventory.CliState) {
	var tools []string
	for _, cmd := range kubeCommands {
		if _, ok := cliCopy(cli, cmd); !ok {
			tools = append(tools, cmd)
		}
	}
	var programs []string
	for _, k := range cli.KubeContexts {
		if ch, ok := a.kubeChecks[k.Name]; ok && ch.res.State == detect.KubeNoAuthProgram && ch.res.Detail != "" && !slices.Contains(programs, ch.res.Detail) {
			programs = append(programs, ch.res.Detail)
		}
	}
	if len(tools) == 0 && len(programs) == 0 {
		return
	}
	listCard(locales.KubeMissingTitle(), "", func() {
		for _, cmd := range tools {
			listRow(locales.ToolNotInstalled(setupTitle(cmd)), false, kubeToolNeed(cmd), func() { a.installToolIconButton(cmd) })
		}
		for _, program := range programs {
			listRow(locales.KubeProgramMissing(filepath.Base(program)), false, locales.KubeProgramMissingCaption(), func() {})
		}
	})
}

// kubeToolNeed says what the tool is for on this page.
func kubeToolNeed(cmd string) string {
	switch cmd {
	case "kubectl":
		return locales.KubeNeedKubectl()
	case "helm":
		return locales.KubeNeedHelm()
	}
	return locales.KubeNeedKind()
}

// kubeCheck is the last check of a context's cluster this session.
type kubeCheck struct {
	context inventory.KubeContext
	kubectl string
	running bool
	res     detect.KubeAccess
}

// checkKube asks the context's cluster through kubectl, in the
// background; a check started again replaces the last one's result.
func (a *App) checkKube(kubectl string, k inventory.KubeContext) {
	if a.kubeChecks == nil {
		a.kubeChecks = map[string]kubeCheck{}
	}
	check := kubeCheck{context: k, kubectl: kubectl, running: true}
	a.kubeChecks[k.Name] = check
	entry := &a.cluster.entry
	if entry.context == k && entry.kubectl == kubectl {
		entry.verified = false
	}
	a.NotifyKube()
	a.CheckKube(kubectl, k, func(res detect.KubeAccess) {
		if a.kubeChecks[k.Name] != check {
			return
		}
		a.kubeChecks[k.Name] = kubeCheck{context: k, kubectl: kubectl, res: res}
		if entry.context == k && entry.kubectl == kubectl {
			entry.verified = res.State == detect.KubeReachable
		}
		a.NotifyKube()
	})
}

// kubeAccessDetail is the line that says why a check failed: kubectl's or
// the sign-in program's own, or that the program is not on the PATH.
func kubeAccessDetail(k inventory.KubeContext, ch kubeCheck) string {
	switch {
	case ch.running || ch.res.State == detect.KubeReachable:
		return ""
	case ch.res.State == detect.KubeNoAuthProgram && ch.res.Detail == k.Auth:
		return locales.KubeAccessNoProgramDetail(k.Auth)
	}
	return ch.res.Detail
}

// kubeAccessTag says what a check found, as the design's chips do.
func (a *App) kubeAccessTag(k inventory.KubeContext, ch kubeCheck) {
	if ch.running {
		aiTag(locales.KubeChecking(), pal.InfoSoft, pal.InfoText)
		return
	}
	switch ch.res.State {
	case detect.KubeReachable:
		aiTag(locales.KubeAccessOk(), pal.SuccessSoft, pal.SuccessText).Tooltip(locales.KubeAccessOkTip(ch.res.Version, ch.res.Took.Round(time.Millisecond).String()))
	case detect.KubeUnreachable:
		aiTag(locales.KubeAccessUnreachable(), pal.DangerSoft, pal.DangerText)
	case detect.KubeNoAuthProgram:
		aiTag(locales.KubeAccessNoProgram(k.Auth), pal.WarningSoft, pal.WarningText)
	case detect.KubeNeedsLogin:
		aiTag(locales.KubeAccessLogin(), pal.WarningSoft, pal.WarningText)
	case detect.KubeAuthFailed:
		aiTag(locales.KubeAccessAuthFailed(), pal.WarningSoft, pal.WarningText)
	case detect.KubeForbidden:
		aiTag(locales.KubeAccessForbidden(), pal.DangerSoft, pal.DangerText)
	default:
		aiTag(locales.KubeAccessUnknown(), pal.Muted, s.Palette.TextMuted)
	}
}

// kubeTools are kubectl's, Helm's and kind's rows, as CLI & clouds had
// them; one not found installs from the catalog.
func (a *App) kubeTools(cli inventory.CliState) {
	ui.Column().Style(s.Radius(12), s.Overflow(s.Clip), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Divider)).Children(func() {
		shown := 0
		for _, cmd := range kubeCommands {
			if a.kubeMatch(cmd) {
				a.cliRow(cli, cmd)
				shown++
			}
		}
		if shown == 0 {
			cardNote(locales.CleanupNone())
		}
	})
}

// kubeFiles are the kubeconfig files kubectl reads, in merge order.
func (a *App) kubeFiles(cli inventory.CliState) {
	cc := cliContext(cli, "kubectl")
	ui.Column().Style(s.Radius(12), s.Overflow(s.Clip), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Divider)).Children(func() {
		shown := 0
		for i, f := range cli.KubeFiles {
			if !a.kubeMatch(f.Path) {
				continue
			}
			shown++
			var parts []string
			aboutColor := pal.TextFaint
			switch {
			case f.Missing:
				parts = append(parts, locales.KubeFileMissing())
			case f.Invalid:
				aboutColor = pal.WarningText
				parts = append(parts, locales.KubeFileInvalid())
			default:
				n := 0
				for _, k := range cli.KubeContexts {
					if k.File == f.Path {
						n++
					}
				}
				parts = append(parts, locales.KubeFileContexts(n))
				if cc != nil && cc.File == f.Path {
					parts = append(parts, locales.KubeFileCurrent(cc.Name))
				}
			}
			path := f.Path
			cliTableRowIcon("lucide/code-xml", tilde(path, a.Home), strings.Join(parts, " · "), aboutColor, nil, strconv.Itoa(i+1), func() {
				if f.Missing {
					if a.BuildPlan != nil {
						ui.Button(locales.KubeCreateButton()).Key("kube-file-create:" + path).Style(s.NoShrink(true)).OnClick(func() { a.openKubeConfigCreate(path) })
					}
					return
				}
				if f.Invalid {
					aiTag(locales.KubeFileInvalidBadge(), pal.WarningSoft, pal.WarningText)
				}
				if a.Shell != nil {
					iconButton("folder-open", showInFolder()).OnClick(func() { a.Shell.ShowItemInFolder(path) })
				}
				if a.canOpenFile() {
					iconButton("external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(path) })
				}
			})
		}
		if shown == 0 {
			cardNote(locales.CleanupNone())
		}
	})
}

// kubeTerminalCard says what kubectl in a terminal uses: the context and
// namespace, the files, the tools.
func (a *App) kubeTerminalCard(cli inventory.CliState, current *inventory.KubeContext) {
	singleFile := ""
	if len(cli.KubeFiles) == 1 && !cli.KubeFiles[0].Missing {
		singleFile = cli.KubeFiles[0].Path
	}
	listCard(locales.KubeTerminal(), "", func() {
		if current != nil {
			// The file that sets current-context, which need not define it.
			cc := cliContext(cli, "kubectl")
			broken := kubeCurrentBroken(cli, current)
			showOpen := cc != nil && cc.File != "" && kubeFileExists(cli, cc.File) && a.canOpenFile() && cc.File != singleFile
			if broken {
				listRow(current.Name, false, locales.KubeCurrentMissingIn(tilde(cc.File, a.Home)), func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						aiTag(locales.KubeCurrentMissingBadge(), pal.WarningSoft, pal.WarningText)
						if showOpen {
							path := cc.File
							iconButton("external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(path) })
						}
					})
				})
			} else {
				listRow(current.Name+" · "+namespaceOf(*current), false, locales.KubeCurrentFrom(tilde(cc.File, a.Home)), func() {
					if showOpen {
						path := cc.File
						iconButton("external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(path) })
					}
				})
			}
		} else {
			listRow(locales.KubeNoCurrent(), false, "", func() {})
		}
		var files []string
		for _, f := range cli.KubeFiles {
			files = append(files, tilde(f.Path, a.Home))
		}
		switch {
		case len(files) == 0:
		case cli.KubeconfigSet:
			listRow(locales.KubeconfigSet(len(files)), false, strings.Join(files, ", "), func() {
				switch {
				case len(cli.KubeFiles) == 1 && cli.KubeFiles[0].Missing:
					if a.BuildPlan != nil {
						path := cli.KubeFiles[0].Path
						ui.Button(locales.KubeCreateButton()).Key("kube-term-create").Style(s.NoShrink(true)).OnClick(func() { a.openKubeConfigCreate(path) })
					}
				case len(cli.KubeFiles) == 1:
					if a.canOpenFile() {
						path := cli.KubeFiles[0].Path
						iconButton("external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(path) })
					}
				default:
					ui.Button(locales.KubeFilesTab()).Key("kube-term-files").Style(s.NoShrink(true)).OnClick(func() {
						a.kubeTab = 3
						a.NotifyKube()
					})
				}
			})
		default:
			f := cli.KubeFiles[0]
			if f.Missing {
				listRow(locales.KubeconfigUnset(), false, locales.KubeconfigMissingDefault(tilde(f.Path, a.Home)), func() {
					if a.BuildPlan != nil {
						path := f.Path
						ui.Button(locales.KubeCreateButton()).Key("kube-term-create").Style(s.NoShrink(true)).OnClick(func() { a.openKubeConfigCreate(path) })
					}
				})
			} else {
				listRow(locales.KubeconfigUnset(), false, locales.KubeconfigOnly(strings.Join(files, ", ")), func() {
					if a.canOpenFile() {
						path := f.Path
						iconButton("external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(path) })
					}
				})
			}
		}
		var versions, sources []string
		for _, cmd := range kubeCommands {
			if in, ok := cliCopy(cli, cmd); ok {
				versions = append(versions, cmd+" "+in.Version)
				sources = append(sources, cmd+": "+sourceName(in.Source))
			}
		}
		if len(versions) > 0 {
			listRow(strings.Join(versions, " · "), false, strings.Join(sources, " · "), func() {})
		}
	})
}

// kubeNamespaceDialog asks for the namespace of a context, then proposes
// the plan that sets it.
func (a *App) kubeNamespaceDialog() {
	d := &a.kubeNS
	openSig := boundSignal(
		func() bool { a.readKube(); return d.open },
		func(v bool) { d.open = v; a.NotifyKube() },
	)
	valSig := boundSignal(
		func() string { a.readKube(); return d.value },
		func(v string) { d.value = v; a.NotifyKube() },
	)
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, 460)
		canSubmit := func() bool {
			a.readKube()
			a.readSnap()
			_, found := cliCopy(a.cliState(), "kubectl")
			value := strings.TrimSpace(d.value)
			return found && a.BuildPlan != nil && ops.KubeNamespaceValid(value) && value != d.from
		}
		next := func() {
			if !canSubmit() {
				return
			}
			in, _ := cliCopy(a.cliState(), "kubectl")
			value := strings.TrimSpace(d.value)
			name, from, file := d.context, d.from, d.file
			d.open = false
			a.NotifyKube()
			a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
				return ops.KubeNamespacePlan(in.Path, name, from, value, tilde(file, a.Home), env, run.Exec{})
			}, a.proposeThen(a.refreshKubeConfigAfter))
		}
		ui.Column().Children(func() {
			dialogHeader(locales.KubeNamespaceDialogTitle(d.context), locales.KubeNamespaceDialogLead(tilde(d.file, a.Home)), "kube-ns-x", func() {
				d.open = false
				a.NotifyKube()
			})
			ui.Column().Style(s.Gap(8), s.Padding(16, dialogPadX)).Children(func() {
				ui.TextInput(valSig).Placeholder("default").OnSubmit(next).Key("kube-namespace-name").Label(locales.KubeNamespaceLabel()).AutoFocus()
				ui.Show(func() bool {
					a.readKube()
					value := strings.TrimSpace(d.value)
					return value != "" && !ops.KubeNamespaceValid(value)
				}, func() {
					ui.Text(locales.KubeNamespaceInvalid()).Style(s.FontSize(12), s.TextColor(pal.WarningText))
				})
			})
			dialogFooter(func() {
				ui.Button(locales.Cancel()).Style(s.Height(controlHeight)).OnClick(func() {
					d.open = false
					a.NotifyKube()
				})
				ui.PrimaryButton(locales.Next()).Style(s.Height(controlHeight)).Disabled(func() bool { return !canSubmit() }).OnClick(next)
			})
		})
	})
}

// kindEngine is the selected local Docker context, the engine kind runs
// its nodes in, the Docker state the scan found, and whether the engine
// answered the scan.
func (a *App) kindEngine() (inventory.DockerContext, *inventory.DockerState, bool) {
	st, ok := a.Snapshot.Tool("docker")
	if !ok || st.Docker == nil {
		return inventory.DockerContext{}, nil, false
	}
	for _, ctx := range st.Docker.Contexts {
		if ctx.Name == st.Docker.Selected && ctx.Local {
			return ctx, st.Docker, ctx.Status == "available"
		}
	}
	return inventory.DockerContext{}, st.Docker, false
}

// engineName names a Docker context's engine, its context's name when
// the engine is not known.
func engineName(ctx inventory.DockerContext) string {
	if ctx.Engine != "" {
		return ctx.Engine
	}
	return ctx.Name
}

// kindState says how many of a cluster's nodes run.
func kindState(k inventory.KindCluster) string {
	switch k.Running {
	case k.Nodes:
		return locales.KindRunning()
	case 0:
		return locales.KindStopped()
	}
	return locales.KindPartly(strconv.Itoa(k.Running), strconv.Itoa(k.Nodes))
}

// localClusterStatusText formats the status of a non-kind local cluster.
func localClusterStatusText(status string) string {
	switch status {
	case "running":
		return locales.KindRunning()
	case "stopped":
		return locales.KindStopped()
	case "partial":
		return locales.KindPartly("1", "2")
	default:
		return status
	}
}

func localEngineDisplayName(engine string) string {
	switch engine {
	case "kind":
		return "kind"
	case "k3d":
		return "k3d"
	case "minikube":
		return "minikube"
	case "colima":
		return "Colima"
	case "orbstack":
		return "OrbStack"
	case "docker-desktop":
		return "Docker Desktop"
	default:
		return engine
	}
}

func localEngineCLI(engine string) string {
	if engine == "orbstack" {
		return "orbctl"
	}
	return engine
}

// kindClustersCard lists all detected local Kubernetes clusters (kind plus
// minikube, k3d, Colima, OrbStack, and Docker Desktop), showing only engines
// that actually have clusters on this machine.
func (a *App) kindClustersCard(cli inventory.CliState, current *inventory.KubeContext) {
	engine, d, up := a.kindEngine()
	kindIn, kindFound := cliCopy(cli, "kind")
	aside := ""
	if up {
		aside = locales.KindInDocker(engineName(engine))
	}
	var kindClusters []inventory.KindCluster
	if up && d != nil {
		kindClusters = d.KindClusters
	}
	localClusters := cli.LocalClusters
	listCard(locales.KindLocalClusters(), aside, func() {
		if len(kindClusters) == 0 && len(localClusters) == 0 {
			if !up {
				listRow(locales.KindEngineDown(), false, locales.KindEngineDownCaption(), func() {})
				return
			}
			cardNote(locales.KindNoClusters())
			return
		}
		cur := ""
		if current != nil {
			cur = current.Name
		}
		for _, k := range kindClusters {
			parts := []string{"kind"}
			if k.Version != "" {
				parts = append(parts, k.Version)
			}
			parts = append(parts, locales.KindNodes(k.Nodes), kindState(k))
			ctxName := "kind-" + k.Name
			listRow(k.Name, false, strings.Join(parts, " · "), func() {
				if a.WatchCluster != nil && a.kubeContext(ctxName) != nil {
					ui.Button(locales.SettingsOpen()).Key("kind:" + k.Name + ":open").Style(s.NoShrink(true)).OnClick(func() { a.openCluster(ctxName) })
				}
				if !kindFound || a.BuildPlan == nil {
					return
				}
				ui.Button(locales.KindDelete()).Key("kind:" + k.Name + ":delete").Style(s.NoShrink(true)).OnClick(func() {
					a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
						return ops.KindDeletePlan(kindIn.Path, k.Name, cur, a.kubeProjectsOf(ctxName), env, run.Exec{})
					}, a.proposeOrSay)
				})
			})
		}
		for _, lc := range localClusters {
			status := lc.Status
			if lc.Engine == "docker-desktop" && status == "unknown" && d != nil {
				for _, dc := range d.Contexts {
					if dc.Name == "desktop-linux" || dc.Name == "docker-desktop" {
						if dc.Status == "available" {
							status = "running"
						} else {
							status = "stopped"
						}
						break
					}
				}
			}
			parts := []string{localEngineDisplayName(lc.Engine)}
			if lc.Version != "" {
				parts = append(parts, lc.Version)
			}
			if lc.Nodes > 1 {
				parts = append(parts, locales.KindNodes(lc.Nodes))
			}
			if status != "" && status != "unknown" {
				if lc.Status == "partial" && lc.Nodes > 0 {
					parts = append(parts, locales.KindPartly(strconv.Itoa(lc.Running), strconv.Itoa(lc.Nodes)))
				} else {
					parts = append(parts, localClusterStatusText(status))
				}
			}
			lc := lc
			keyBase := "local:" + lc.Engine + ":" + lc.Name
			cliIn, cliFound := cliCopy(cli, localEngineCLI(lc.Engine))
			canManage := cliFound && a.BuildPlan != nil && lc.Engine != "docker-desktop"
			canDelete := canManage && lc.Engine != "orbstack"
			listRow(lc.Name, false, strings.Join(parts, " · "), func() {
				if a.WatchCluster != nil && lc.Context != "" && a.kubeContext(lc.Context) != nil {
					ui.Button(locales.SettingsOpen()).Key(keyBase + ":open").Style(s.NoShrink(true)).OnClick(func() { a.openCluster(lc.Context) })
				}
				if !canManage {
					return
				}
				action, label := "start", locales.KubeLocalStart()
				if status == "running" {
					action, label = "stop", locales.KubeLocalStop()
				}
				ui.Button(label).Key(keyBase + ":" + action).Style(s.NoShrink(true)).OnClick(func() {
					a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
						return ops.LocalClusterActionPlan(lc.Engine, cliIn.Path, action, lc.Name, env, run.Exec{})
					}, a.proposeThen(a.refreshKubeConfigAfter))
				})
				if canDelete {
					rowMenu(iconButton("ellipsis", locales.MoreActions()), func(m *ui.Menu) {
						dangerItem(m.Item(locales.KubeLocalDelete()).Icon(menuIcon("trash-2"))).OnClick(func() {
							a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
								return ops.LocalClusterActionPlan(lc.Engine, cliIn.Path, "delete", lc.Name, env, run.Exec{})
							}, a.proposeThen(a.refreshKubeConfigAfter))
						})
					})
				}
			})
		}
	})
}

var localCreateEngines = []struct {
	id    string
	label string
}{
	{id: "kind", label: "kind"},
	{id: "k3d", label: "k3d"},
	{id: "minikube", label: "minikube"},
	{id: "colima", label: "Colima"},
}

// kindCreateDialog is the dialog that creates a local Kubernetes cluster
// across kind, k3d, minikube, or Colima.
type kindCreateDialog struct {
	open bool
	// engine indexes localCreateEngines: 0 kind, 1 k3d, 2 minikube, 3 colima.
	engine int
	name   string
	// nodes is the nodes segment for kind: 0 one node, 1 one and two workers.
	nodes int
	// project is the label of the project to link the cluster to once it
	// is created, the first of kindProjects' labels for none.
	project string
}

// kindProjects are the labels the kind dialog offers to link a cluster
// to, not linking first, and the projects' folders by label.
func (a *App) kindProjects() (labels, dirs []string) {
	labels, dirs = []string{locales.KindNoProject()}, []string{""}
	for _, p := range a.Projects {
		labels, dirs = append(labels, filepath.Base(p.Dir)), append(dirs, p.Dir)
	}
	return labels, dirs
}

// openKindDialog opens the dialog with the first installed engine and the
// first free name of dev, dev-2, dev-3…
func (a *App) openKindDialog() {
	cli := a.cliState()
	engIdx := 0
	for i, eng := range localCreateEngines {
		if _, ok := cliCopy(cli, eng.id); ok {
			engIdx = i
			break
		}
	}
	var taken []string
	if _, d, _ := a.kindEngine(); d != nil {
		for _, k := range d.KindClusters {
			taken = append(taken, k.Name)
		}
	}
	for _, lc := range cli.LocalClusters {
		taken = append(taken, lc.Name)
	}
	name := "dev"
	for i := 2; slices.Contains(taken, name); i++ {
		name = "dev-" + strconv.Itoa(i)
	}
	a.kind = kindCreateDialog{open: true, engine: engIdx, name: name, project: locales.KindNoProject()}
	a.NotifyKube()
}

// openKindDialogFor opens the dialog to create again the cluster name,
// which the project in dir links to.
func (a *App) openKindDialogFor(name, dir string) {
	a.kind = kindCreateDialog{open: true, engine: 0, name: name, project: filepath.Base(dir)}
	a.NotifyKube()
}

// kindDialog asks for the new cluster's engine, name, and options, says what
// will happen, then proposes the plan that creates it.
func (a *App) kindDialog() {
	d := &a.kind
	openSig := boundSignal(
		func() bool { a.readKube(); return d.open },
		func(v bool) { d.open = v; a.NotifyKube() },
	)
	engineSig := boundSignal(
		func() int { a.readKube(); return d.engine },
		func(v int) { d.engine = v; a.NotifyKube() },
	)
	nameSig := boundSignal(
		func() string { a.readKube(); return d.name },
		func(v string) { d.name = v; a.NotifyKube() },
	)
	nodesSig := boundSignal(
		func() int { a.readKube(); return d.nodes },
		func(v int) { d.nodes = v; a.NotifyKube() },
	)
	projectSig := boundSignal(
		func() string { a.readKube(); return d.project },
		func(v string) { d.project = v; a.NotifyKube() },
	)
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, 600)
		eval := func() (
			eng struct{ id, label string },
			toolIn inventory.Installation,
			kubectl inventory.Installation,
			found bool,
			isKind bool,
			needsDocker bool,
			dockerEng inventory.DockerContext,
			up bool,
			from string,
			name string,
			valid bool,
			taken bool,
			workers int,
			ctxName string,
			project string,
			ok bool,
		) {
			a.readKube()
			a.readSnap()
			cli := a.cliState()
			idx := d.engine
			if idx < 0 || idx >= len(localCreateEngines) {
				idx = 0
			}
			eng = localCreateEngines[idx]
			isKind = eng.id == "kind"
			needsDocker = eng.id == "kind" || eng.id == "k3d"
			toolIn, found = cliCopy(cli, eng.id)
			kubectl, _ = cliCopy(cli, "kubectl")
			var docker *inventory.DockerState
			dockerEng, docker, up = a.kindEngine()
			if current := kubeCurrent(cli); current != nil && kubectl.Path != "" {
				from = current.Name
			}
			name = strings.TrimSpace(d.name)
			valid = ops.KindNameValid(name)
			if isKind {
				taken = docker != nil && slices.ContainsFunc(docker.KindClusters, func(k inventory.KindCluster) bool { return k.Name == name })
			} else {
				taken = slices.ContainsFunc(cli.LocalClusters, func(lc inventory.LocalKubeCluster) bool {
					return lc.Engine == eng.id && lc.Name == name
				})
			}
			workers = 2 * d.nodes
			ctxName = ops.LocalClusterContextName(eng.id, name)
			dockerReady := !needsDocker || up
			ok = found && dockerReady && a.BuildPlan != nil && valid && !taken
			labels, dirs := a.kindProjects()
			if i := slices.Index(labels, d.project); i >= 0 {
				project = dirs[i]
			}
			return
		}
		next := func() {
			eng, toolIn, kubectl, _, isKind, _, _, _, from, name, _, _, workers, ctxName, project, ok := eval()
			if !ok {
				return
			}
			d.open = false
			a.NotifyKube()
			done := a.proposeThen(a.refreshKubeConfigAfter)
			if project != "" && a.LinkKube != nil {
				done = a.proposeThen(func() {
					a.LinkKube(project, &store.KubeLink{Context: ctxName, Namespace: "default"})
					a.refreshKubeConfigAfter()
				})
			}
			if isKind {
				a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
					return ops.KindCreatePlan(toolIn.Path, kubectl.Path, name, workers, from, env, run.Exec{})
				}, done)
				return
			}
			a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
				return ops.LocalClusterCreatePlan(eng.id, toolIn.Path, kubectl.Path, name, from, env, run.Exec{})
			}, done)
		}
		row := func(label string, body func()) {
			ui.Row().Style(s.Gap(12), s.MinHeight(32), s.Align(s.Center)).Children(func() {
				ui.Text(label).Style(s.FontSize(13), s.Width(150), s.NoShrink(true))
				body()
			})
		}
		ui.Column().Children(func() {
			dialogHeader(locales.KindDialogTitle(), locales.KubeLocalCreateLead(), "kind-create-x", func() {
				d.open = false
				a.NotifyKube()
			})
			ui.Column().Style(s.Gap(6), s.Padding(14, dialogPadX)).Children(func() {
				row(locales.KubeLocalEngine(), func() {
					segs := make([]segment, len(localCreateEngines))
					for i, e := range localCreateEngines {
						segs[i] = segment{label: e.label}
					}
					segments("local-engine", engineSig, segs)
				})
				row(locales.KindTool(), func() {
					ui.Dynamic(func() {
						eng, toolIn, _, found, isKind, _, _, _, _, _, _, _, _, _, _, _ := eval()
						if found {
							ui.Text(eng.label + " " + toolIn.Version + " · " + sourceName(toolIn.Source)).Style(s.FontSize(12.5))
						} else if isKind {
							ui.Text(locales.KindNotInstalled()).Style(s.FontSize(12), s.TextColor(pal.WarningText))
						} else {
							ui.Text(locales.KubeLocalEngineMissing(eng.label)).Style(s.FontSize(12), s.TextColor(pal.WarningText))
						}
					})
				})
				row(locales.KindNameLabel(), func() {
					ui.TextInput(nameSig).Placeholder("dev").OnSubmit(next).Key("kind-name").Label(locales.KindNameLabel()).Style(s.Width(200)).AutoFocus()
					hintInfo := func() (string, s.Color) {
						_, _, _, _, _, _, _, _, _, name, valid, taken, _, ctxName, _, _ := eval()
						switch {
						case name != "" && !valid:
							return locales.KindNameInvalid(), pal.WarningText
						case taken:
							return locales.KindExists(name), pal.WarningText
						default:
							return locales.KindContextHint(ctxName), pal.TextFaint
						}
					}
					ui.Text(func() string {
						h, _ := hintInfo()
						return h
					}).Style(s.FontSize(11.5), s.TextColor(func() s.Color {
						_, col := hintInfo()
						return col
					}), s.Grow(1), s.MinWidth(0))
				})
				ui.Show(func() bool {
					_, _, _, _, isKind, _, _, _, _, _, _, _, _, _, _, _ := eval()
					return isKind
				}, func() {
					row(locales.KindNodesLabel(), func() {
						segments("kind-nodes", nodesSig, []segment{{locales.KindOneNode(), ""}, {locales.KindWithWorkers(), ""}})
					})
					ui.Dynamic(func() {
						_, toolIn, _, found, _, _, _, _, _, _, _, _, _, _, _, _ := eval()
						if found {
							row("Kubernetes", func() {
								ui.Text(locales.KindVersionDefault(toolIn.Version)).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
							})
						}
					})
				})
				ui.Show(func() bool {
					_, _, _, _, _, needsDocker, _, _, _, _, _, _, _, _, _, _ := eval()
					return needsDocker
				}, func() {
					row(locales.KindEngine(), func() {
						ui.Dynamic(func() {
							_, _, _, _, _, _, dockerEng, up, _, _, _, _, _, _, _, _ := eval()
							if up {
								aiTag(locales.KindEngineReady(engineName(dockerEng)), pal.SuccessSoft, pal.SuccessText)
							} else {
								aiTag(locales.KindEngineDown(), pal.WarningSoft, pal.WarningText)
							}
						})
					})
				})
				labels, _ := a.kindProjects()
				if len(labels) > 1 && a.LinkKube != nil {
					row(locales.KindProject(), func() {
						styledSelect(projectSig, labels).Label(locales.KindProject()).Style(s.Width(200))
						ui.Text(locales.KindProjectHint()).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0))
					})
				}
			})
			ui.Dynamic(func() {
				eng, _, _, found, isKind, _, _, _, from, name, valid, _, workers, ctxName, project, _ := eval()
				if !found || !valid {
					return
				}
				var argv []string
				switch eng.id {
				case "kind":
					argv = []string{"kind", "create", "cluster", "--name", name, "--wait", "3m"}
					if workers > 0 {
						argv = append(argv, "--config", "…")
					}
				case "k3d":
					argv = []string{"k3d", "cluster", "create", name, "--wait"}
				case "minikube":
					argv = []string{"minikube", "start", "-p", name}
				case "colima":
					if name == "default" {
						argv = []string{"colima", "start", "--kubernetes"}
					} else {
						argv = []string{"colima", "start", "--profile", name, "--kubernetes"}
					}
				}
				lines := []string{ops.Command(argv), locales.KindContextAdded(ctxName)}
				if from != "" {
					lines = append(lines, locales.KindContextKept(from))
				} else {
					lines = append(lines, locales.KindContextNow(ctxName))
				}
				if project != "" && a.LinkKube != nil {
					lines = append(lines, locales.KindLinkLine(filepath.Base(project), ctxName))
				}
				if isKind {
					lines = append(lines, locales.KindImageNoteText())
				}
				ui.Column().Style(s.Gap(6), s.Padding(12, dialogPadX, 14, dialogPadX), s.Background(pal.Subtle), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
					ui.Text(strings.ToUpper(locales.KindWhatHappens())).Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(pal.TextFaint))
					for i, line := range lines {
						ui.Row().Style(s.Gap(12)).Children(func() {
							ui.Text(strconv.Itoa(i+1)).Style(s.FontSize(12), s.TextColor(pal.TextFaint), s.Width(10), s.NoShrink(true))
							text := ui.Text(line).Style(s.FontSize(12.5), s.Grow(1), s.MinWidth(0))
							if i == 0 {
								text.Style(s.Font(FontMono), s.FontSize(11.5), s.SingleLine(true))
							}
						})
					}
				})
			})
			dialogFooter(func() {
				ui.Button(locales.Cancel()).Style(s.Height(controlHeight)).OnClick(func() {
					d.open = false
					a.NotifyKube()
				})
				ui.PrimaryButton(locales.Next()).Style(s.Height(controlHeight)).Disabled(func() bool {
					_, _, _, _, _, _, _, _, _, _, _, _, _, _, _, ok := eval()
					return !ok
				}).OnClick(next)
			})
		})
	})
}
