package ui

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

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

func (a *App) kubeView(c *ui.Context, p page) {
	cli := a.cliState()
	current := kubeCurrent(cli)
	existingFiles := kubeExistingFiles(cli)
	filesCount := len(cli.KubeFiles)
	if !cli.KubeconfigSet && existingFiles == 0 {
		filesCount = 0
	}
	ui.Column(c).Fill().Children(func() {
		a.headerWith(c, p.title(), p.subtitle(), headerExtras{
			after: func() {
				if a.Snapshot == nil {
					return
				}
				if current != nil && a.kubeContext(current.Name) != nil && a.WatchCluster != nil {
					name := current.Name
					ui.Button(c.Key("kind-create"), locales.KindCreateButton()).Height(controlHeight).OnClick(a.openKindDialog)
					ui.PrimaryButton(c.Key("kube-open-context"), locales.DockerOpenContext(name)).Height(controlHeight).OnClick(func() { a.openCluster(name) })
					return
				}
				ui.PrimaryButton(c.Key("kind-create"), locales.KindCreateButton()).Height(controlHeight).OnClick(a.openKindDialog)
			},
			help: func() {
				helpSection(c, locales.KubeHow(), "", true, func() {
					helpRow(c, locales.KubeHowScan(), locales.KubeHowScanCaption(), true)
					helpRow(c, locales.KubeHowPlan(), locales.KubeHowPlanCaption(), false)
					helpRow(c, locales.KubeHowSecrets(), locales.KubeHowSecretsCaption(), false)
				})
			},
		})
		a.kubeNamespaceDialog(c)
		a.kubeConfigCreateDialog(c)
		a.kindDialog(c)
		a.kubeLinkView(c)
		t := c.Theme()
		pal := Colors(t)
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Gap(18).Padding(22, 28, 24, 28).Children(func() {
				kpiStrip(c, func() {
					contextsCaption := locales.KubeFromFiles(filesCount)
					if existingFiles == 0 && !cli.KubeconfigSet {
						contextsCaption = locales.KubeNoConfigFile()
					}
					kpiCard(c, pal.TextFaint, locales.KubeContextsCard(), strconv.Itoa(kubeContextCount(cli)), contextsCaption)
					switch {
					case kubeCurrentBroken(cli, current):
						kpiCard(c, t.Warning, locales.KubeKubectlNow(), current.Name, locales.KubeCurrentMissing())
					case current != nil:
						kpiCard(c, t.Success, locales.KubeKubectlNow(), current.Name, locales.KubeNamespace(namespaceOf(*current)))
					default:
						kpiCard(c, pal.TextFaint, locales.KubeKubectlNow(), "–", locales.KubeNoCurrent())
					}
					var versions []string
					for _, cmd := range kubeCommands {
						if in, ok := cliCopy(cli, cmd); ok {
							versions = append(versions, cmd+" "+in.Version)
						}
					}
					caption := strings.Join(versions, " · ")
					if caption == "" {
						caption = locales.KubeNoTools()
					}
					kpiCard(c, pal.TextFaint, locales.KubeToolsTab(), strconv.Itoa(len(versions)), caption)
				})
				toolbar := ui.Row(c).Gap(10).AlignItems(ui.Center)
				if narrow(c) {
					toolbar.Wrap()
				}
				toolbar.Children(func() {
					segments(c, "kube-tabs", &a.kubeTab, []segment{
						{locales.KubeContextsCard(), strconv.Itoa(kubeContextCount(cli))},
						{locales.KubeToolsTab(), strconv.Itoa(cliFound(cli, kubeCommands))},
						{locales.KubeProjectsTab(), strconv.Itoa(a.kubeProjectsCount())},
						{locales.KubeFilesTab(), strconv.Itoa(filesCount)},
					})
					ui.Box(c).Grow(1).Height(1)
					if in, ok := cliCopy(cli, "kubectl"); ok && a.kubeTab == 0 && a.CheckKube != nil && kubeContextCount(cli) > 0 {
						busy := slices.ContainsFunc(cli.KubeContexts, func(k inventory.KubeContext) bool { return a.kubeChecks[k.Name].running })
						checkLabel := locales.KubeCheckAll()
						if kubeContextCount(cli) == 1 {
							checkLabel = locales.KubeCheckAccess()
						}
						ui.Button(c.Key("kube-check-all"), "").Height(controlHeight).Label(checkLabel).Disabled(busy).Children(func() {
							spinIcon(c, "refresh-cw", 14, t.Text, busy)
							ui.Text(c, checkLabel).FontSize(12.5).SingleLine()
						}).OnClick(func() {
							for _, k := range cli.KubeContexts {
								if !k.Shadowed {
									a.checkKube(in.Path, k)
								}
							}
						})
					}
					ui.SearchField(c.Key("kube-filter"), &a.kubeFilter).Bind(&a.filterField).Placeholder(locales.KubeFilter()).Height(controlHeight).Width(220)
				})
				columns(c, 12, func() {
					if a.Snapshot == nil {
						toolNote(c, locales.CleanupWaiting())
						return
					}
					switch a.kubeTab {
					case 1:
						a.kubeTools(c, cli)
					case 2:
						a.kubeProjectTable(c)
					case 3:
						a.kubeFiles(c, cli)
					default:
						a.kubeContextTable(c, cli, current)
					}
				}, func() {
					if a.Snapshot != nil {
						a.kubeMissingCard(c, cli)
						a.forwardList(c, "")
						a.kindClustersCard(c, cli, current)
					}
					a.kubeTerminalCard(c, cli, current)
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
func (a *App) kubeContextTable(c *ui.Context, cli inventory.CliState, current *inventory.KubeContext) {
	pal := Colors(c.Theme())
	shown := 0
	ui.Column(c).Radius(12).Clip().BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		for _, f := range cli.KubeFiles {
			rows := slices.DeleteFunc(slices.Clone(cli.KubeContexts), func(k inventory.KubeContext) bool {
				return k.File != f.Path || !a.kubeMatch(k.Name, k.Cluster, k.Namespace)
			})
			if len(rows) == 0 {
				continue
			}
			a.kubeFileGroupHead(c, f, len(rows))
			for _, k := range rows {
				a.kubeContextRow(c.Key("kube:"+k.File+":"+k.Name), cli, k, current)
			}
			shown += len(rows)
		}
		if shown == 0 {
			if len(cli.KubeContexts) > 0 {
				cardNote(c, locales.CleanupNone())
			} else {
				a.kubeEmptyState(c, cli)
			}
		}
	})
}

func (a *App) kubeFileGroupHead(c *ui.Context, f inventory.KubeFile, n int) {
	pal := Colors(c.Theme())
	ui.Row(c.Key("kube-group:"+f.Path)).Gap(8).Padding(6, 12, 6, 16).AlignItems(ui.Center).Background(pal.Subtle).
		BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
		ui.Text(c, strings.ToUpper(tilde(f.Path, a.Home))).Grow(1).FontSize(10.5).FontWeight(500).TextColor(pal.TextFaint).SingleLine()
		ui.Text(c, strconv.Itoa(n)).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint)
		if a.canOpenFile() && !f.Missing {
			path := f.Path
			iconButton(c.Key("open-group:"+path), "external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(c, path) })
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
func (a *App) kubeContextRow(c *ui.Context, cli inventory.CliState, k inventory.KubeContext, current *inventory.KubeContext) {
	pal := Colors(c.Theme())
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
		if found && a.CheckKube != nil && m.Item(locales.KubeCheckAccess()).Icon(menuIcon("activity")).Disabled(check.running).Chosen() {
			a.checkKube(in.Path, k)
		}
		if plans && m.Item(locales.KubeUse()).Icon(menuIcon("check")).Disabled(isCurrent).Chosen() {
			a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
				return ops.KubeContextPlan(in.Path, from, k.Name, env, run.Exec{})
			}, a.proposeThen(a.refreshKubeConfigAfter))
		}
		if plans && m.Item(locales.KubeNamespaceChange()).Icon(menuIcon("folder-tree")).Chosen() {
			a.kubeNS = kubeNamespaceDialog{open: true, context: k.Name, from: k.Namespace, file: k.File, value: k.Namespace}
		}
		pinLabel, pinIcon := locales.KubeContextPin(), "star"
		if a.isContextPinned(k.Name) {
			pinLabel, pinIcon = locales.KubeContextUnpin(), "star-filled"
		}
		if m.Item(pinLabel).Icon(menuIcon(pinIcon)).Chosen() {
			a.togglePinContext(k.Name)
		}
		m.Separator()
		if m.Item(locales.KubeCopyContext()).Icon(menuIcon("copy")).Chosen() {
			c.WriteClipboard(k.Name)
			c.Toast(locales.KubeNameCopied(k.Name))
		}
		if a.canOpenFile() && m.Item(locales.KubeOpenKubeconfig(filepath.Base(k.File))).Icon(menuIcon("file-text")).Chosen() {
			a.openFile(c, k.File)
		}
		if plans {
			m.Separator()
			if dangerItem(m.Item(locales.KubeDeleteContext()).Icon(menuIcon("trash-2"))).Chosen() {
				a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
					return ops.KubeContextDeletePlan(in.Path, k.Name, from, tilde(k.File, a.Home), a.kubeProjectsOf(k.Name), env, run.Exec{})
				}, a.proposeThen(a.refreshKubeConfigAfter))
			}
		}
	}
	openable := !k.Shadowed && a.WatchCluster != nil
	var row ui.Element
	if openable {
		row = ui.ButtonBase(c.Key("kube-ctx:"+k.Name)).Row().Gap(10).Padding(6, 16).MinHeight(44).
			AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).
			Label(k.Name).Transition(colorFade)
	} else {
		row = ui.Row(c).Gap(10).Padding(6, 16).MinHeight(44).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
	}
	if !k.Shadowed {
		contextMenu(c, row, menu)
	}
	if openable && row.Hovered() {
		row.Background(pal.Subtle)
	}
	childClicked := false
	row.Children(func() {
		entityTile(c, kubeContextIcon(k), 28)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			clipped(c, k.Name).FontSize(13)
			clipped(c, strings.Join(parts, " · ")).FontSize(10.5).TextColor(pal.TextFaint)
			if detail := kubeAccessDetail(k, check); checked && detail != "" {
				clipped(c, detail).Font(FontMono).FontSize(10.5).TextColor(c.Theme().TextMuted)
			}
		})
		if isCurrent {
			aiTag(c, locales.KubeInKubectl(), pal.SuccessSoft, pal.SuccessText)
		}
		if k.Shadowed {
			aiTag(c, locales.KubeShadowed(), pal.Muted, c.Theme().TextMuted)
			disabledIconButton(c, "ellipsis", locales.MoreActions())
			return
		}
		if checked {
			a.kubeAccessTag(c, k, check)
		}
		if openable {
			chevCol := pal.TextFaint
			if row.Hovered() {
				chevCol = Accent
			}
			ui.Icon(c, Icon("chevron-right")).Size(14, 14).Shrink(0).TextColor(chevCol)
			rowActionDivider(c)
		}
		moreBtn := iconButton(c, "ellipsis", locales.MoreActions())
		if moreBtn.Clicked() {
			childClicked = true
		}
		rowMenu(c, moreBtn, menu)
	})
	if openable && row.Clicked() && !childClicked {
		a.openCluster(k.Name)
	}
}

// kubeMissingCard offers the Kubernetes tools the computer lacks, as the
// other tools' pages offer theirs: kubectl reads the clusters, Helm its
// releases and kind makes local ones. A sign-in program a check did not
// find is named, for its maker installs it.
func (a *App) kubeMissingCard(c *ui.Context, cli inventory.CliState) {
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
	listCard(c, locales.KubeMissingTitle(), "", func() {
		for _, cmd := range tools {
			listRow(c, locales.ToolNotInstalled(setupTitle(cmd)), false, kubeToolNeed(cmd), func() { a.installToolIconButton(c, cmd) })
		}
		for _, program := range programs {
			listRow(c, locales.KubeProgramMissing(filepath.Base(program)), false, locales.KubeProgramMissingCaption(), func() {})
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
	a.CheckKube(kubectl, k, func(res detect.KubeAccess) {
		if a.kubeChecks[k.Name] != check {
			return
		}
		a.kubeChecks[k.Name] = kubeCheck{context: k, kubectl: kubectl, res: res}
		if entry.context == k && entry.kubectl == kubectl {
			entry.verified = res.State == detect.KubeReachable
		}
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
func (a *App) kubeAccessTag(c *ui.Context, k inventory.KubeContext, ch kubeCheck) {
	pal := Colors(c.Theme())
	if ch.running {
		aiTag(c, locales.KubeChecking(), pal.InfoSoft, pal.InfoText)
		return
	}
	switch ch.res.State {
	case detect.KubeReachable:
		aiTag(c, locales.KubeAccessOk(), pal.SuccessSoft, pal.SuccessText).Tooltip(locales.KubeAccessOkTip(ch.res.Version, ch.res.Took.Round(time.Millisecond).String()))
	case detect.KubeUnreachable:
		aiTag(c, locales.KubeAccessUnreachable(), pal.DangerSoft, pal.DangerText)
	case detect.KubeNoAuthProgram:
		aiTag(c, locales.KubeAccessNoProgram(k.Auth), pal.WarningSoft, pal.WarningText)
	case detect.KubeNeedsLogin:
		aiTag(c, locales.KubeAccessLogin(), pal.WarningSoft, pal.WarningText)
	case detect.KubeAuthFailed:
		aiTag(c, locales.KubeAccessAuthFailed(), pal.WarningSoft, pal.WarningText)
	case detect.KubeForbidden:
		aiTag(c, locales.KubeAccessForbidden(), pal.DangerSoft, pal.DangerText)
	default:
		aiTag(c, locales.KubeAccessUnknown(), pal.Muted, c.Theme().TextMuted)
	}
}

// kubeTools are kubectl's, Helm's and kind's rows, as CLI & clouds had
// them; one not found installs from the catalog.
func (a *App) kubeTools(c *ui.Context, cli inventory.CliState) {
	pal := Colors(c.Theme())
	ui.Column(c).Radius(12).Clip().BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		shown := 0
		for _, cmd := range kubeCommands {
			if a.kubeMatch(cmd) {
				a.cliRow(c.Key("cli:"+cmd), cli, cmd)
				shown++
			}
		}
		if shown == 0 {
			cardNote(c, locales.CleanupNone())
		}
	})
}

// kubeFiles are the kubeconfig files kubectl reads, in merge order.
func (a *App) kubeFiles(c *ui.Context, cli inventory.CliState) {
	pal := Colors(c.Theme())
	cc := cliContext(cli, "kubectl")
	ui.Column(c).Radius(12).Clip().BorderWidth(1).BorderColor(pal.Divider).Children(func() {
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
			cliTableRowIcon(c.Key("kube-file:"+path), "lucide/code-xml", tilde(path, a.Home), strings.Join(parts, " · "), aboutColor, nil, strconv.Itoa(i+1), func() {
				if f.Missing {
					if a.BuildPlan != nil {
						ui.Button(c.Key("kube-file-create:"+path), locales.KubeCreateButton()).Shrink(0).OnClick(func() { a.openKubeConfigCreate(path) })
					}
					return
				}
				if f.Invalid {
					aiTag(c, locales.KubeFileInvalidBadge(), pal.WarningSoft, pal.WarningText)
				}
				if a.Shell != nil {
					iconButton(c.Key("kube-file-reveal:"+path), "folder-open", showInFolder()).OnClick(func() { a.Shell.ShowItemInFolder(path) })
				}
				if a.canOpenFile() {
					iconButton(c.Key("kube-file-open:"+path), "external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(c, path) })
				}
			})
		}
		if shown == 0 {
			cardNote(c, locales.CleanupNone())
		}
	})
}

// kubeTerminalCard says what kubectl in a terminal uses: the context and
// namespace, the files, the tools.
func (a *App) kubeTerminalCard(c *ui.Context, cli inventory.CliState, current *inventory.KubeContext) {
	pal := Colors(c.Theme())
	singleFile := ""
	if len(cli.KubeFiles) == 1 && !cli.KubeFiles[0].Missing {
		singleFile = cli.KubeFiles[0].Path
	}
	listCard(c, locales.KubeTerminal(), "", func() {
		if current != nil {
			// The file that sets current-context, which need not define it.
			cc := cliContext(cli, "kubectl")
			broken := kubeCurrentBroken(cli, current)
			showOpen := cc != nil && cc.File != "" && kubeFileExists(cli, cc.File) && a.canOpenFile() && cc.File != singleFile
			if broken {
				listRow(c, current.Name, false, locales.KubeCurrentMissingIn(tilde(cc.File, a.Home)), func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
						aiTag(c, locales.KubeCurrentMissingBadge(), pal.WarningSoft, pal.WarningText)
						if showOpen {
							path := cc.File
							iconButton(c.Key("kube-term-open-cur"), "external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(c, path) })
						}
					})
				})
			} else {
				listRow(c, current.Name+" · "+namespaceOf(*current), false, locales.KubeCurrentFrom(tilde(cc.File, a.Home)), func() {
					if showOpen {
						path := cc.File
						iconButton(c.Key("kube-term-open-cur"), "external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(c, path) })
					}
				})
			}
		} else {
			listRow(c, locales.KubeNoCurrent(), false, "", func() {})
		}
		var files []string
		for _, f := range cli.KubeFiles {
			files = append(files, tilde(f.Path, a.Home))
		}
		switch {
		case len(files) == 0:
		case cli.KubeconfigSet:
			listRow(c, locales.KubeconfigSet(len(files)), false, strings.Join(files, ", "), func() {
				switch {
				case len(cli.KubeFiles) == 1 && cli.KubeFiles[0].Missing:
					if a.BuildPlan != nil {
						path := cli.KubeFiles[0].Path
						ui.Button(c.Key("kube-term-create"), locales.KubeCreateButton()).Shrink(0).OnClick(func() { a.openKubeConfigCreate(path) })
					}
				case len(cli.KubeFiles) == 1:
					if a.canOpenFile() {
						path := cli.KubeFiles[0].Path
						iconButton(c.Key("kube-term-open-file"), "external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(c, path) })
					}
				default:
					ui.Button(c.Key("kube-term-files"), locales.KubeFilesTab()).Shrink(0).OnClick(func() { a.kubeTab = 3 })
				}
			})
		default:
			f := cli.KubeFiles[0]
			if f.Missing {
				listRow(c, locales.KubeconfigUnset(), false, locales.KubeconfigMissingDefault(tilde(f.Path, a.Home)), func() {
					if a.BuildPlan != nil {
						path := f.Path
						ui.Button(c.Key("kube-term-create"), locales.KubeCreateButton()).Shrink(0).OnClick(func() { a.openKubeConfigCreate(path) })
					}
				})
			} else {
				listRow(c, locales.KubeconfigUnset(), false, locales.KubeconfigOnly(strings.Join(files, ", ")), func() {
					if a.canOpenFile() {
						path := f.Path
						iconButton(c.Key("kube-term-open-file"), "external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(c, path) })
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
			listRow(c, strings.Join(versions, " · "), false, strings.Join(sources, " · "), func() {})
		}
	})
}

// kubeNamespaceDialog asks for the namespace of a context, then proposes
// the plan that sets it.
func (a *App) kubeNamespaceDialog(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	d := &a.kubeNS
	dialogBase(c.Key("kube-namespace"), &d.open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.25))
		panel.Width(460).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.18))
		in, found := cliCopy(a.cliState(), "kubectl")
		value := strings.TrimSpace(d.value)
		ok := found && a.BuildPlan != nil && ops.KubeNamespaceValid(value) && value != d.from
		next := func() {
			if !ok {
				return
			}
			name, from, file := d.context, d.from, d.file
			d.open = false
			a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
				return ops.KubeNamespacePlan(in.Path, name, from, value, tilde(file, a.Home), env, run.Exec{})
			}, a.proposeThen(a.refreshKubeConfigAfter))
		}
		ui.Column(c).Children(func() {
			ui.Column(c).Gap(4).Padding(20, 20, 16, 20).Children(func() {
				ui.Text(c, locales.KubeNamespaceDialogTitle(d.context)).FontSize(18).FontWeight(600)
				ui.Text(c, locales.KubeNamespaceDialogLead(tilde(d.file, a.Home))).FontSize(12).TextColor(t.TextMuted)
				field := ui.TextInput(c.Key("kube-namespace-name"), &d.value).Placeholder("default").Label(locales.KubeNamespaceLabel()).Margin(10, 0, 0, 0).AutoFocus()
				if field.Submitted() {
					next()
				}
				if value != "" && !ops.KubeNamespaceValid(value) {
					ui.Text(c, locales.KubeNamespaceInvalid()).FontSize(12).TextColor(pal.WarningText)
				}
			})
			ui.Row(c).Gap(8).Padding(12, 20).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				ui.Box(c).Grow(1).Height(1)
				ui.Button(c, locales.Cancel()).Height(controlHeight).OnClick(func() { d.open = false })
				ui.PrimaryButton(c, locales.Next()).Height(controlHeight).Disabled(!ok).OnClick(next)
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
func (a *App) kindClustersCard(c *ui.Context, cli inventory.CliState, current *inventory.KubeContext) {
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
	listCard(c, locales.KindLocalClusters(), aside, func() {
		if len(kindClusters) == 0 && len(localClusters) == 0 {
			if !up {
				listRow(c, locales.KindEngineDown(), false, locales.KindEngineDownCaption(), func() {})
				return
			}
			cardNote(c, locales.KindNoClusters())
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
			kc := c.Key("kind:" + k.Name)
			ctxName := "kind-" + k.Name
			listRow(kc, k.Name, false, strings.Join(parts, " · "), func() {
				if a.WatchCluster != nil && a.kubeContext(ctxName) != nil {
					ui.Button(kc.Key("open"), locales.SettingsOpen()).Shrink(0).OnClick(func() { a.openCluster(ctxName) })
				}
				if !kindFound || a.BuildPlan == nil {
					return
				}
				ui.Button(kc.Key("delete"), locales.KindDelete()).Shrink(0).OnClick(func() {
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
			kc := c.Key("local:" + lc.Engine + ":" + lc.Name)
			cliIn, cliFound := cliCopy(cli, localEngineCLI(lc.Engine))
			canManage := cliFound && a.BuildPlan != nil && lc.Engine != "docker-desktop"
			canDelete := canManage && lc.Engine != "orbstack"
			listRow(kc, lc.Name, false, strings.Join(parts, " · "), func() {
				if a.WatchCluster != nil && lc.Context != "" && a.kubeContext(lc.Context) != nil {
					ui.Button(kc.Key("open"), locales.SettingsOpen()).Shrink(0).OnClick(func() { a.openCluster(lc.Context) })
				}
				if !canManage {
					return
				}
				action, label := "start", locales.KubeLocalStart()
				if status == "running" {
					action, label = "stop", locales.KubeLocalStop()
				}
				ui.Button(kc.Key(action), label).Shrink(0).OnClick(func() {
					a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
						return ops.LocalClusterActionPlan(lc.Engine, cliIn.Path, action, lc.Name, env, run.Exec{})
					}, a.proposeThen(a.refreshKubeConfigAfter))
				})
				if canDelete {
					rowMenu(kc, iconButton(kc.Key("more"), "ellipsis", locales.MoreActions()), func(m *ui.Menu) {
						if dangerItem(m.Item(locales.KubeLocalDelete()).Icon(menuIcon("trash-2"))).Chosen() {
							a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
								return ops.LocalClusterActionPlan(lc.Engine, cliIn.Path, "delete", lc.Name, env, run.Exec{})
							}, a.proposeThen(a.refreshKubeConfigAfter))
						}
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
}

// openKindDialogFor opens the dialog to create again the cluster name,
// which the project in dir links to.
func (a *App) openKindDialogFor(name, dir string) {
	a.kind = kindCreateDialog{open: true, engine: 0, name: name, project: filepath.Base(dir)}
}

// kindDialog asks for the new cluster's engine, name, and options, says what
// will happen, then proposes the plan that creates it.
func (a *App) kindDialog(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	d := &a.kind
	dialogBase(c.Key("kind-create"), &d.open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.25))
		panel.Width(600).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.18))
		cli := a.cliState()
		if d.engine < 0 || d.engine >= len(localCreateEngines) {
			d.engine = 0
		}
		eng := localCreateEngines[d.engine]
		isKind := eng.id == "kind"
		needsDocker := eng.id == "kind" || eng.id == "k3d"
		toolIn, found := cliCopy(cli, eng.id)
		kubectl, _ := cliCopy(cli, "kubectl")
		dockerEng, docker, up := a.kindEngine()
		from := ""
		if current := kubeCurrent(cli); current != nil && kubectl.Path != "" {
			from = current.Name
		}
		name := strings.TrimSpace(d.name)
		valid := ops.KindNameValid(name)
		taken := false
		if isKind {
			taken = docker != nil && slices.ContainsFunc(docker.KindClusters, func(k inventory.KindCluster) bool { return k.Name == name })
		} else {
			taken = slices.ContainsFunc(cli.LocalClusters, func(lc inventory.LocalKubeCluster) bool {
				return lc.Engine == eng.id && lc.Name == name
			})
		}
		workers := 2 * d.nodes
		ctxName := ops.LocalClusterContextName(eng.id, name)
		dockerReady := !needsDocker || up
		ok := found && dockerReady && a.BuildPlan != nil && valid && !taken
		labels, dirs := a.kindProjects()
		project := ""
		if i := slices.Index(labels, d.project); i >= 0 {
			project = dirs[i]
		}
		next := func() {
			if !ok {
				return
			}
			d.open = false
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
			ui.Row(c).Gap(12).MinHeight(32).AlignItems(ui.Center).Children(func() {
				ui.Text(c, label).FontSize(13).Width(150).Shrink(0)
				body()
			})
		}
		ui.Column(c).Children(func() {
			ui.Column(c).Gap(4).Padding(20, 20, 12, 20).Children(func() {
				ui.Text(c, locales.KindDialogTitle()).FontSize(18).FontWeight(600)
				ui.Text(c, locales.KubeLocalCreateLead()).FontSize(12).TextColor(t.TextMuted)
			})
			ui.Column(c).Gap(4).Padding(4, 20, 14, 20).Children(func() {
				row(locales.KubeLocalEngine(), func() {
					segs := make([]segment, len(localCreateEngines))
					for i, e := range localCreateEngines {
						segs[i] = segment{label: e.label}
					}
					segments(c, "local-engine", &d.engine, segs)
				})
				row(locales.KindTool(), func() {
					if found {
						ui.Text(c, eng.label+" "+toolIn.Version+" · "+sourceName(toolIn.Source)).FontSize(12.5)
					} else if isKind {
						ui.Text(c, locales.KindNotInstalled()).FontSize(12).TextColor(pal.WarningText)
					} else {
						ui.Text(c, locales.KubeLocalEngineMissing(eng.label)).FontSize(12).TextColor(pal.WarningText)
					}
				})
				row(locales.KindNameLabel(), func() {
					field := ui.TextInput(c.Key("kind-name"), &d.name).Placeholder("dev").Label(locales.KindNameLabel()).Width(200).AutoFocus()
					if field.Submitted() {
						next()
					}
					hint, color := locales.KindContextHint(ctxName), pal.TextFaint
					switch {
					case name != "" && !valid:
						hint, color = locales.KindNameInvalid(), pal.WarningText
					case taken:
						hint, color = locales.KindExists(name), pal.WarningText
					}
					ui.Text(c, hint).FontSize(11.5).TextColor(color).Grow(1).MinWidth(0)
				})
				if isKind {
					row(locales.KindNodesLabel(), func() {
						segments(c, "kind-nodes", &d.nodes, []segment{{locales.KindOneNode(), ""}, {locales.KindWithWorkers(), ""}})
					})
					if found {
						row("Kubernetes", func() {
							ui.Text(c, locales.KindVersionDefault(toolIn.Version)).FontSize(12.5).TextColor(t.TextMuted)
						})
					}
				}
				if needsDocker {
					row(locales.KindEngine(), func() {
						if up {
							aiTag(c, locales.KindEngineReady(engineName(dockerEng)), pal.SuccessSoft, pal.SuccessText)
						} else {
							aiTag(c, locales.KindEngineDown(), pal.WarningSoft, pal.WarningText)
						}
					})
				}
				if len(labels) > 1 && a.LinkKube != nil {
					row(locales.KindProject(), func() {
						styledSelect(c.Key("kind-project"), &d.project, labels).Label(locales.KindProject()).Width(200)
						ui.Text(c, locales.KindProjectHint()).FontSize(11.5).TextColor(pal.TextFaint).Grow(1).MinWidth(0)
					})
				}
			})
			if found && valid {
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
				ui.Column(c).Gap(6).Padding(12, 20, 14, 20).Background(pal.Subtle).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
					ui.Text(c, strings.ToUpper(locales.KindWhatHappens())).FontSize(10.5).FontWeight(500).TextColor(pal.TextFaint)
					for i, line := range lines {
						ui.Row(c).Gap(12).Children(func() {
							ui.Text(c, strconv.Itoa(i+1)).FontSize(12).TextColor(pal.TextFaint).Width(10).Shrink(0)
							text := ui.Text(c, line).FontSize(12.5).Grow(1).MinWidth(0)
							if i == 0 {
								text.Font(FontMono).FontSize(11.5).SingleLine()
							}
						})
					}
				})
			}
			ui.Row(c).Gap(8).Padding(12, 20).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				ui.Box(c).Grow(1).Height(1)
				ui.Button(c, locales.Cancel()).Height(controlHeight).OnClick(func() { d.open = false })
				ui.PrimaryButton(c, locales.Next()).Height(controlHeight).Disabled(!ok).OnClick(next)
			})
		})
	})
}
