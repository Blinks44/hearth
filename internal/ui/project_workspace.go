package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

type workspaceDialogState struct {
	open           bool
	projectDir     string
	projectName    string
	hadExisting    bool
	dbSelection    string
	dbOptions      []string
	dbEntries      []workspaceDBChoice
	composeEnabled bool
	composeProfile string
	waitPortsText  string
	scripts        []string
	domainEnabled  bool
	err            string
}

type workspaceDBChoice struct {
	label   string
	service string
	source  string
}

// ProjectWorkspace returns the persisted launch preset for dir, if configured.
func (a *App) ProjectWorkspace(dir string) (store.ProjectWorkspace, bool) {
	return store.FindWorkspace(a.ProjectWorkspaces, dir)
}

// SaveProjectWorkspace persists ws (or removes it when ws.Empty()) in settings.
func (a *App) SaveProjectWorkspace(ws store.ProjectWorkspace) {
	a.ProjectWorkspaces = store.UpsertWorkspace(a.ProjectWorkspaces, ws)
	a.savePreferences()
}

// WorkspaceDockerTarget returns the active Docker engine target for workspace orchestration.
func (a *App) WorkspaceDockerTarget() docker.Target {
	dt := a.dockerTarget()
	return docker.Target{
		Docker:   dt.CLI,
		Context:  dt.Context,
		Endpoint: dt.Endpoint,
	}
}

// ProjectCompose returns the primary Docker Compose stack for p, if present.
func (a *App) ProjectCompose(p projects.Project) (docker.ComposeProject, bool) {
	return composeProject(p)
}

// SetNotice queues a toast notification to be rendered on the next UI frame.
func (a *App) SetNotice(msg string) {
	a.notice = msg
}

// SetPlanError queues an error toast to be rendered on the next UI frame.
func (a *App) SetPlanError(msg string) {
	a.planErr = msg
}

// StartProjectScripts starts each named script belonging to project dir.
func (a *App) StartProjectScripts(dir string, names []string) error {
	if a.RunScript == nil {
		return fmt.Errorf("script runner unavailable")
	}
	proj, ok := a.projectByDir(dir)
	if !ok {
		return fmt.Errorf("project not found: %s", dir)
	}
	for _, name := range names {
		sc, found := findProjectScriptByName(proj, name)
		if !found {
			continue
		}
		a.startScript(proj.Dir, sc)
	}
	return nil
}

// StopProjectScripts stops running scripts belonging to project dir matching names
// (or all running scripts for dir when names is empty).
func (a *App) StopProjectScripts(dir string, names []string) error {
	keyDir := store.ProjectPathKey(dir)
	for _, r := range a.scriptRuns {
		if !r.running || store.ProjectPathKey(r.dir) != keyDir {
			continue
		}
		if len(names) > 0 && !slices.Contains(names, r.script.Name) {
			continue
		}
		a.stopScript(r)
	}
	return nil
}

// EnableProjectLocalDomain enables the local HTTPS domain route for project dir.
func (a *App) EnableProjectLocalDomain(dir string) error {
	route, _ := a.ProjectDomainRoute(dir)
	if !route.Enabled {
		route.Enabled = true
		a.setProjectDomainRoute(route)
	} else if a.ReconcileLocalProxy != nil {
		a.ReconcileLocalProxy()
	}
	return nil
}

// RunningProjectsList returns tracked projects (excluding excludeDir) that currently
// have running scripts, dev servers, or Docker Compose containers.
func (a *App) RunningProjectsList(excludeDir string) []projects.Project {
	excl := store.ProjectPathKey(excludeDir)
	var out []projects.Project
	for _, p := range a.Projects {
		if store.ProjectPathKey(p.Dir) == excl {
			continue
		}
		if a.projectRunningCounts(p) > 0 || len(a.projectComposeContainers(p)) > 0 {
			out = append(out, p)
		}
	}
	return out
}

// ActiveWorkspacesList returns presets (excluding excludeDir) that are currently
// starting or running.
func (a *App) ActiveWorkspacesList(excludeDir string) []store.ProjectWorkspace {
	excl := store.ProjectPathKey(excludeDir)
	var out []store.ProjectWorkspace
	for _, ws := range a.ProjectWorkspaces {
		key := store.ProjectPathKey(ws.ProjectPath)
		if key == excl {
			continue
		}
		st := a.WorkspaceStates[key]
		if st.Phase == ops.WorkspaceRunning || st.Phase == ops.WorkspaceStarting {
			out = append(out, ws)
			continue
		}
		if proj, ok := a.projectByDir(ws.ProjectPath); ok && a.workspaceActive(proj) {
			out = append(out, ws)
		}
	}
	return out
}

func (a *App) projectByDir(dir string) (projects.Project, bool) {
	key := store.ProjectPathKey(dir)
	for _, p := range a.Projects {
		if store.ProjectPathKey(p.Dir) == key {
			return p, true
		}
	}
	return projects.Project{}, false
}

func findProjectScriptByName(p projects.Project, name string) (projects.Script, bool) {
	for _, sc := range p.Scripts {
		if sc.Name == name && len(sc.Argv) > 0 {
			return sc, true
		}
	}
	return projects.Script{}, false
}

func (a *App) workspaceRunState(dir string) ops.WorkspaceRunState {
	if len(a.WorkspaceStates) == 0 {
		return ops.WorkspaceRunState{}
	}
	return a.WorkspaceStates[store.ProjectPathKey(dir)]
}

func (a *App) workspaceDBRunning(ws store.ProjectWorkspace) bool {
	if strings.TrimSpace(ws.DBService) == "" || a.Snapshot == nil {
		return false
	}
	for _, db := range inventory.DatabaseServers(a.Snapshot) {
		if db.Source == "docker" || db.Service == "" {
			continue
		}
		if strings.EqualFold(db.Service, ws.DBService) &&
			(ws.DBSource == "" || strings.EqualFold(db.Source, ws.DBSource)) {
			return db.Status == "running"
		}
	}
	return false
}

func (a *App) workspaceComposeRunning(p projects.Project) bool {
	return len(a.projectComposeContainers(p)) > 0
}

func (a *App) workspaceScriptsRunningCount(p projects.Project, names []string) int {
	n := 0
	keyDir := store.ProjectPathKey(p.Dir)
	for _, name := range names {
		for _, r := range a.scriptRuns {
			if r.running && store.ProjectPathKey(r.dir) == keyDir && r.script.Name == name {
				n++
				break
			}
		}
	}
	return n
}

func (a *App) workspaceActive(p projects.Project) bool {
	ws, ok := a.ProjectWorkspace(p.Dir)
	if !ok || ws.Empty() {
		return false
	}
	st := a.workspaceRunState(p.Dir)
	switch st.Phase {
	case ops.WorkspaceStarting, ops.WorkspaceRunning:
		return true
	case ops.WorkspaceStopping:
		return false
	}
	if len(ws.Scripts) > 0 && a.workspaceScriptsRunningCount(p, ws.Scripts) > 0 {
		return true
	}
	if ws.ComposeEnabled && a.workspaceComposeRunning(p) {
		return true
	}
	return false
}

func (a *App) workspaceProgress(p projects.Project, ws store.ProjectWorkspace) (done, total int) {
	st := a.workspaceRunState(p.Dir)
	if st.Phase == ops.WorkspaceStarting && st.Total > 0 {
		return st.Completed, st.Total
	}
	if strings.TrimSpace(ws.DBService) != "" {
		total++
		if a.workspaceDBRunning(ws) {
			done++
		}
	}
	if ws.ComposeEnabled && len(composeProjects(p)) > 0 {
		total++
		if a.workspaceComposeRunning(p) {
			done++
		}
	}
	if len(ws.Scripts) > 0 {
		total++
		if a.workspaceScriptsRunningCount(p, ws.Scripts) == len(ws.Scripts) {
			done++
		}
	}
	if ws.LocalDomainEnabled {
		total++
		route, ok := a.ProjectDomainRoute(p.Dir)
		if ok && route.Enabled {
			done++
		}
	}
	return done, total
}

func (a *App) triggerWorkspaceToggle(p projects.Project) {
	ws, ok := a.ProjectWorkspace(p.Dir)
	if !ok || ws.Empty() {
		a.openWorkspaceDialog(p)
		return
	}
	st := a.workspaceRunState(p.Dir)
	if st.Phase == ops.WorkspaceStarting || st.Phase == ops.WorkspaceStopping {
		return
	}
	if a.workspaceActive(p) {
		if a.StopWorkspace != nil {
			a.StopWorkspace(p.Dir)
		}
		return
	}
	if a.StartWorkspace != nil {
		a.StartWorkspace(p.Dir)
	}
}

func (a *App) openWorkspaceDialog(p projects.Project) {
	existing, hasExisting := a.ProjectWorkspace(p.Dir)
	if !hasExisting {
		existing = store.ProjectWorkspace{ProjectPath: p.Dir}
	}

	noneLabel := locales.WorkspaceStepDBNone()
	choices := []workspaceDBChoice{{label: noneLabel}}
	options := []string{noneLabel}
	if a.Snapshot != nil {
		seen := map[string]bool{}
		for _, db := range inventory.DatabaseServers(a.Snapshot) {
			if db.Source == "docker" || strings.TrimSpace(db.Service) == "" {
				continue
			}
			k := strings.ToLower(db.Source + ":" + db.Service)
			if seen[k] {
				continue
			}
			seen[k] = true
			lbl := db.Service
			if db.Source != "" {
				lbl = db.Service + " (" + db.Source + ")"
			}
			choices = append(choices, workspaceDBChoice{label: lbl, service: db.Service, source: db.Source})
			options = append(options, lbl)
		}
	}

	selectedDB := noneLabel
	if existing.DBService != "" {
		found := false
		for _, ch := range choices[1:] {
			if strings.EqualFold(ch.service, existing.DBService) &&
				(existing.DBSource == "" || strings.EqualFold(ch.source, existing.DBSource)) {
				selectedDB = ch.label
				found = true
				break
			}
		}
		if !found {
			lbl := existing.DBService
			if existing.DBSource != "" {
				lbl = existing.DBService + " (" + existing.DBSource + ")"
			}
			choices = append(choices, workspaceDBChoice{label: lbl, service: existing.DBService, source: existing.DBSource})
			options = append(options, lbl)
			selectedDB = lbl
		}
	}

	var portStrs []string
	for _, port := range existing.WaitPorts {
		if port > 0 && port <= 65535 {
			portStrs = append(portStrs, strconv.Itoa(port))
		}
	}

	a.workspaceDlg = &workspaceDialogState{
		open:           true,
		projectDir:     p.Dir,
		projectName:    filepath.Base(p.Dir),
		hadExisting:    hasExisting && !existing.Empty(),
		dbSelection:    selectedDB,
		dbOptions:      options,
		dbEntries:      choices,
		composeEnabled: existing.ComposeEnabled,
		composeProfile: existing.ComposeProfile,
		waitPortsText:  strings.Join(portStrs, ", "),
		scripts:        slices.Clone(existing.Scripts),
		domainEnabled:  existing.LocalDomainEnabled,
	}
}

// projectWorkspaceHeaderControl renders the compact icon-only split control
// (Play/Stop + Configure preset) in the Project Detail header.
func (a *App) projectWorkspaceHeaderControl(c *ui.Context, p projects.Project) {
	t := c.Theme()
	pal := Colors(t)
	ws, hasPreset := a.ProjectWorkspace(p.Dir)
	configured := hasPreset && !ws.Empty()
	st := a.workspaceRunState(p.Dir)
	busy := st.Phase == ops.WorkspaceStarting || st.Phase == ops.WorkspaceStopping
	active := a.workspaceActive(p)

	var mainIcon, mainTip string
	iconColor := t.TextMuted
	btnBg := ui.Transparent
	switch {
	case st.Phase == ops.WorkspaceStarting:
		mainIcon = "refresh-cw"
		mainTip = locales.WorkspaceStarting()
		iconColor = pal.AccentInk
	case st.Phase == ops.WorkspaceStopping:
		mainIcon = "refresh-cw"
		mainTip = locales.WorkspaceStopping()
		iconColor = t.TextMuted
	case active:
		mainIcon = "square"
		mainTip = locales.WorkspaceStopSteps(ws.StepCount())
		iconColor = t.Danger
		btnBg = pal.SuccessSoft
	case configured:
		mainIcon = "play"
		mainTip = locales.WorkspaceStartSteps(ws.StepCount())
		iconColor = pal.SuccessText
	default:
		mainIcon = "play"
		mainTip = locales.WorkspaceConfigure()
		iconColor = t.TextMuted
	}

	ui.Row(c.Key("project-workspace-split")).Height(controlHeight).Radius(8).Clip().
		Background(t.Background).BorderWidth(1).BorderColor(pal.Line).AlignItems(ui.Center).Children(func() {
		ui.ButtonBase(c.Key("project-workspace-toggle")).Size(controlHeight-2, controlHeight-2).Center().
			Background(btnBg).Disabled(busy).Label(mainTip).Tooltip(mainTip).
			OnClick(func() { a.triggerWorkspaceToggle(p) }).Children(func() {
			ui.Icon(c, Icon(mainIcon)).Size(14, 14).TextColor(iconColor)
		})
		ui.Box(c).Size(1, 16).Background(pal.Line)
		ui.ButtonBase(c.Key("project-workspace-config")).Size(controlHeight-2, controlHeight-2).Center().
			Label(locales.WorkspaceConfigure()).Tooltip(locales.WorkspaceConfigure()).
			OnClick(func() { a.openWorkspaceDialog(p) }).Children(func() {
			ui.Icon(c, Icon("sliders-horizontal")).Size(14, 14).TextColor(t.TextMuted)
		})
	})
}

func (a *App) workspaceDialogView(c *ui.Context) {
	st := a.workspaceDlg
	if st == nil || !st.open {
		return
	}
	t := c.Theme()
	pal := Colors(t)

	proj, _ := a.projectByDir(st.projectDir)
	hasCompose := len(composeProjects(proj)) > 0
	route, _ := a.ProjectDomainRoute(st.projectDir)
	domainURL := a.LocalDomainURLForRoute(route)

	buildPreset := func() (store.ProjectWorkspace, error) {
		ws := store.ProjectWorkspace{
			ProjectPath:        st.projectDir,
			ComposeEnabled:     hasCompose && st.composeEnabled,
			ComposeProfile:     strings.TrimSpace(st.composeProfile),
			Scripts:            slices.Clone(st.scripts),
			LocalDomainEnabled: st.domainEnabled,
		}
		for _, ch := range st.dbEntries {
			if ch.label == st.dbSelection {
				ws.DBService = ch.service
				ws.DBSource = ch.source
				break
			}
		}
		ports, err := parseWaitPortsInput(st.waitPortsText)
		if err != nil {
			return store.ProjectWorkspace{}, err
		}
		ws.WaitPorts = ports
		return ws, nil
	}

	save := func(andStart bool) {
		ws, err := buildPreset()
		if err != nil {
			st.err = err.Error()
			return
		}
		st.err = ""
		a.SaveProjectWorkspace(ws)
		st.open = false
		if andStart && !ws.Empty() && a.StartWorkspace != nil {
			a.StartWorkspace(st.projectDir)
		}
	}

	_, height := c.Size()
	bodyMaxH := min(float32(460), max(float32(220), height-220))

	dialogBase(c.Key("workspace-config-dialog"), &st.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 560)
		ui.Column(c).Children(func() {
			// Header
			ui.Row(c).Padding(16, dialogPadX, 14, dialogPadX).Gap(12).AlignItems(ui.Center).FillWidth().
				BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, locales.WorkspaceTitle()).FontSize(dialogTitlePx).FontWeight(600)
						aiTag(c, locales.WorkspaceStoredLocally(), pal.Subtle, t.TextMuted)
					})
					ui.Text(c, st.projectName+" · "+locales.WorkspaceSubtitle()).FontSize(12).TextColor(t.TextMuted)
				})
				dialogCloseButton(c, "ws-x", locales.OpClose(), func() { st.open = false })
			})

			// Step cards inside scroll area so tall script lists scroll cleanly.
			ui.Scroll(c.Key("workspace-steps-scroll")).MaxHeight(bodyMaxH).Children(func() {
				ui.Column(c).Gap(10).Padding(14, dialogPadX).Children(func() {
					// Step 1: Local DB
					workspaceStepCard(c, 1, "database", locales.WorkspaceStepDB(), func() {
						styledSelect(c.Key("ws-db-select"), &st.dbSelection, st.dbOptions).
							Label(locales.WorkspaceStepDB()).FillWidth()
						ui.Text(c, locales.WorkspaceStepDBHint()).FontSize(11.5).TextColor(t.TextMuted)
					})

					// Step 2: Docker Compose & wait ports
					workspaceStepCard(c, 2, "container", locales.WorkspaceStepCompose(), func() {
						ui.Checkbox(c.Key("ws-compose-check"), &st.composeEnabled, locales.WorkspaceStepCompose()).
							Disabled(!hasCompose)
						if hasCompose && st.composeEnabled {
							ui.Row(c).Gap(10).Children(func() {
								ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
									ui.Text(c, locales.WorkspaceStepComposeProfile()).FontSize(11.5).TextColor(t.TextMuted)
									ui.TextInput(c.Key("ws-compose-profile"), &st.composeProfile).
										Placeholder(locales.WorkspaceStepComposeProfileNone()).
										Height(controlHeight).FillWidth()
								})
								ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
									ui.Text(c, locales.WorkspaceStepWaitPorts()).FontSize(11.5).TextColor(t.TextMuted)
									ui.TextInput(c.Key("ws-wait-ports"), &st.waitPortsText).
										Placeholder(locales.WorkspaceStepWaitPortsPlaceholder()).
										Height(controlHeight).FillWidth()
								})
							})
						} else if !hasCompose {
							ui.Column(c).Gap(4).Children(func() {
								ui.Text(c, locales.WorkspaceStepWaitPorts()).FontSize(11.5).TextColor(t.TextMuted)
								ui.TextInput(c.Key("ws-wait-ports-db"), &st.waitPortsText).
									Placeholder(locales.WorkspaceStepWaitPortsPlaceholder()).
									Height(controlHeight).FillWidth()
							})
						}
					})

					// Step 3: Project scripts
					workspaceStepCard(c, 3, "terminal", locales.WorkspaceStepScripts(), func() {
						runnable := make([]projects.Script, 0, len(proj.Scripts))
						for _, sc := range proj.Scripts {
							if len(sc.Argv) > 0 {
								runnable = append(runnable, sc)
							}
						}
						if len(runnable) == 0 {
							ui.Text(c, locales.WorkspaceStepScriptsEmpty()).FontSize(12).TextColor(t.TextMuted)
							return
						}
						ui.Row(c).Gap(6).Wrap().Children(func() {
							for _, sc := range runnable {
								name := sc.Name
								selected := slices.Contains(st.scripts, name)
								bg := t.Background
								border := pal.Line
								txtColor := t.Text
								if selected {
									bg = Accent.Alpha(0.12)
									border = Accent
									txtColor = pal.AccentInk
								}
								ui.ButtonBase(c.Key("ws-script:"+name)).Row().Gap(6).Padding(5, 10).Radius(7).
									AlignItems(ui.Center).Background(bg).BorderWidth(1).BorderColor(border).
									Label(name).OnClick(func() {
									if slices.Contains(st.scripts, name) {
										st.scripts = slices.DeleteFunc(st.scripts, func(v string) bool { return v == name })
									} else {
										st.scripts = append(st.scripts, name)
									}
								}).Children(func() {
									if selected {
										ui.Icon(c, Icon("check")).Size(12, 12).TextColor(pal.AccentInk)
									}
									ui.Text(c, name).Font(FontMono).FontSize(12).TextColor(txtColor).SingleLine()
								})
							}
						})
					})

					// Step 4: Local HTTPS domain
					workspaceStepCard(c, 4, "globe", locales.WorkspaceStepDomain(), func() {
						ui.Checkbox(c.Key("ws-domain-check"), &st.domainEnabled, locales.WorkspaceStepDomain())
						ui.Text(c, locales.WorkspaceStepDomainHint(domainURL)).FontSize(11.5).TextColor(t.TextMuted)
					})
				})
			})

			if st.err != "" {
				ui.Text(c, st.err).FontSize(12).TextColor(pal.WarningText).Padding(0, dialogPadX, 8, dialogPadX)
			}

			// Footer
			previewWS, _ := buildPreset()
			canStart := !previewWS.Empty() && a.StartWorkspace != nil
			ui.Row(c).Gap(actionButtonGap).Padding(12, dialogPadX).AlignItems(ui.Center).
				BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				if st.hadExisting {
					ui.Button(c.Key("ws-clear"), locales.WorkspaceClear()).Height(controlHeight).OnClick(func() {
						a.SaveProjectWorkspace(store.ProjectWorkspace{ProjectPath: st.projectDir})
						st.open = false
					})
				}
				ui.Box(c).Grow(1).MinWidth(0).Height(1)
				ui.Button(c.Key("ws-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() {
					st.open = false
				})
				ui.Button(c.Key("ws-save"), locales.WorkspaceSave()).Height(controlHeight).OnClick(func() {
					save(false)
				})
				ui.PrimaryButton(c.Key("ws-save-start"), locales.WorkspaceSaveAndStart()).Height(controlHeight).
					Disabled(!canStart).OnClick(func() {
					save(true)
				})
			})
		})
	})

	if !st.open {
		a.workspaceDlg = nil
	}
}

func workspaceStepCard(c *ui.Context, num int, icon, title string, body func()) {
	t := c.Theme()
	pal := Colors(t)
	ui.Column(c.Key("ws-step-"+strconv.Itoa(num))).Gap(8).Padding(12, 14).Radius(10).
		Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(20, 20).Radius(10).Center().Background(t.Background).
				BorderWidth(1).BorderColor(pal.Line).Children(func() {
				ui.Text(c, strconv.Itoa(num)).FontSize(11).FontWeight(600).TextColor(t.TextMuted)
			})
			ui.Icon(c, Icon(icon)).Size(14, 14).TextColor(t.TextMuted)
			ui.Text(c, title).FontSize(13).FontWeight(600).SingleLine()
		})
		body()
	})
}

func parseWaitPortsInput(raw string) ([]int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var ports []int
	for part := range strings.FieldsFuncSeq(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == ';' || r == '\t'
	}) {
		p, err := strconv.Atoi(part)
		if err != nil || p < 1 || p > 65535 {
			return nil, fmt.Errorf("invalid port %q", part)
		}
		if !slices.Contains(ports, p) {
			ports = append(ports, p)
		}
	}
	return ports, nil
}
