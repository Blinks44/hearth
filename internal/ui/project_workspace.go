package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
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
	a.Notify()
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
	a.Notify()
}

// SetPlanError queues an error toast to be rendered on the next UI frame.
func (a *App) SetPlanError(msg string) {
	a.planErr = msg
	a.Notify()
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
	a.Notify()
}

// projectWorkspaceHeaderControl renders the compact icon-only split control
// (Play/Stop + Configure preset) in the Project Detail header.
func (a *App) projectWorkspaceHeaderControl(p projects.Project) {
	ui.Dynamic(func() {
		a.readGeneral()
		a.readDocker()
		a.readSnap()

		ws, hasPreset := a.ProjectWorkspace(p.Dir)
		configured := hasPreset && !ws.Empty()
		st := a.workspaceRunState(p.Dir)
		busy := st.Phase == ops.WorkspaceStarting || st.Phase == ops.WorkspaceStopping
		active := a.workspaceActive(p)

		var mainIcon, mainTip string
		iconColor := s.Palette.TextMuted
		btnBg := s.Transparent
		switch {
		case st.Phase == ops.WorkspaceStarting:
			mainIcon = "refresh-cw"
			mainTip = locales.WorkspaceStarting()
			iconColor = pal.AccentInk
		case st.Phase == ops.WorkspaceStopping:
			mainIcon = "refresh-cw"
			mainTip = locales.WorkspaceStopping()
			iconColor = s.Palette.TextMuted
		case active:
			mainIcon = "square"
			mainTip = locales.WorkspaceStopSteps(ws.StepCount())
			iconColor = s.Palette.Danger
			btnBg = pal.SuccessSoft
		case configured:
			mainIcon = "play"
			mainTip = locales.WorkspaceStartSteps(ws.StepCount())
			iconColor = pal.SuccessText
		default:
			mainIcon = "play"
			mainTip = locales.WorkspaceConfigure()
			iconColor = s.Palette.TextMuted
		}

		ui.Row().Key("project-workspace-split").Style(
			s.Height(controlHeight), s.Radius(8), s.Overflow(s.Clip),
			s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Line), s.Align(s.Center),
		).Children(func() {
			ui.ButtonBase().Key("project-workspace-toggle").Style(
				s.Width(controlHeight-2), s.Height(controlHeight-2),
				s.Align(s.Center), s.Justify(s.Center), s.Background(btnBg),
				s.Hover(s.Background(pal.Subtle)), colorFade,
			).Disabled(busy).Label(mainTip).Tooltip(mainTip).
				OnClick(func() { a.triggerWorkspaceToggle(p) }).Children(func() {
				if busy {
					spinIcon(mainIcon, 14, iconColor, true)
				} else {
					ui.Icon(Icon(mainIcon)).Style(s.Width(14), s.Height(14), s.TextColor(iconColor))
				}
			})
			ui.Box().Style(s.Width(1), s.Height(16), s.Background(pal.Line))
			ui.ButtonBase().Key("project-workspace-config").Style(
				s.Width(controlHeight-2), s.Height(controlHeight-2),
				s.Align(s.Center), s.Justify(s.Center),
				s.Hover(s.Background(pal.Subtle)), colorFade,
			).Label(locales.WorkspaceConfigure()).Tooltip(locales.WorkspaceConfigure()).
				OnClick(func() { a.openWorkspaceDialog(p) }).Children(func() {
				ui.Icon(Icon("sliders-horizontal")).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
			})
		})
	})
}

func (a *App) workspaceDialogView() {
	openSig := ui.NewSignal(a.workspaceDlg != nil && a.workspaceDlg.open)
	ui.Watch(a.readGeneral, func(_, _ uint64) {
		openSig.Set(a.workspaceDlg != nil && a.workspaceDlg.open)
	})

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		st := a.workspaceDlg
		if st == nil {
			return
		}
		ui.OnCleanup(func() {
			st.open = false
			if a.workspaceDlg == st {
				a.workspaceDlg = nil
			}
		})
		closeDlg := func() {
			st.open = false
			if a.workspaceDlg == st {
				a.workspaceDlg = nil
			}
			a.Notify()
		}

		proj, _ := a.projectByDir(st.projectDir)
		hasCompose := len(composeProjects(proj)) > 0
		route, _ := a.ProjectDomainRoute(st.projectDir)
		domainURL := a.LocalDomainURLForRoute(route)

		dbSelSig := ui.NewSignal(st.dbSelection)
		composeEnabledSig := ui.NewSignal(st.composeEnabled)
		composeProfileSig := ui.NewSignal(st.composeProfile)
		waitPortsSig := ui.NewSignal(st.waitPortsText)
		domainEnabledSig := ui.NewSignal(st.domainEnabled)
		ui.Watch(a.readGeneral, func(_, _ uint64) {
			dbSelSig.Set(st.dbSelection)
			composeEnabledSig.Set(st.composeEnabled)
			composeProfileSig.Set(st.composeProfile)
			waitPortsSig.Set(st.waitPortsText)
			domainEnabledSig.Set(st.domainEnabled)
		})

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
				a.Notify()
				return
			}
			st.err = ""
			a.SaveProjectWorkspace(ws)
			projectDir := st.projectDir
			closeDlg()
			if andStart && !ws.Empty() && a.StartWorkspace != nil {
				a.StartWorkspace(projectDir)
			}
		}

		canStart := func() bool {
			a.readGeneral()
			_ = dbSelSig.Get()
			_ = composeEnabledSig.Get()
			_ = composeProfileSig.Get()
			_ = waitPortsSig.Get()
			_ = domainEnabledSig.Get()
			previewWS, _ := buildPreset()
			return !previewWS.Empty() && a.StartWorkspace != nil
		}

		winSize := ui.Current().Size()
		bodyMaxH := func() float32 {
			return min(float32(460), max(float32(220), winSize.Get().Height-220))
		}

		styleDialogPanel(backdrop, panel, 560)
		ui.Column().Children(func() {
			// Header
			ui.Row().Style(s.Padding(16, dialogPadX, 14, dialogPadX), s.Gap(12), s.Align(s.Center), s.Width(s.Fill), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(locales.WorkspaceTitle()).Style(s.FontSize(dialogTitlePx), s.FontWeight(600))
						aiTag(locales.WorkspaceStoredLocally(), pal.Subtle, s.Palette.TextMuted)
					})
					ui.Text(st.projectName+" · "+locales.WorkspaceSubtitle()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
				dialogCloseButton("ws-x", locales.OpClose(), closeDlg)
			})

			// Step cards inside scroll area so tall script lists scroll cleanly.
			ui.ScrollView().Key("workspace-steps-scroll").Style(s.MaxHeight(bodyMaxH)).Children(func() {
				ui.Column().Style(s.Gap(10), s.Padding(14, dialogPadX)).Children(func() {
					// Step 1: Local DB
					workspaceStepCard(1, "database", locales.WorkspaceStepDB(), func() {
						styledSelect(dbSelSig, st.dbOptions).
							Label(locales.WorkspaceStepDB()).Style(s.Width(s.Fill)).
							OnChange(func() { st.dbSelection = dbSelSig.Peek(); a.Notify() })
						ui.Text(locales.WorkspaceStepDBHint()).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					})

					// Step 2: Docker Compose & wait ports
					workspaceStepCard(2, "container", locales.WorkspaceStepCompose(), func() {
						ui.Checkbox(composeEnabledSig, locales.WorkspaceStepCompose()).Key("ws-compose-check").
							Disabled(!hasCompose).
							OnChange(func() { st.composeEnabled = composeEnabledSig.Peek(); a.Notify() })
						ui.Show(func() bool {
							return hasCompose && composeEnabledSig.Get()
						}, func() {
							ui.Row().Style(s.Gap(10)).Children(func() {
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
									ui.Text(locales.WorkspaceStepComposeProfile()).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
									ui.TextInput(composeProfileSig).
										Placeholder(locales.WorkspaceStepComposeProfileNone()).
										Key("ws-compose-profile").
										Style(s.Height(controlHeight), s.Width(s.Fill)).
										OnChange(func() { st.composeProfile = composeProfileSig.Peek(); a.Notify() })
								})
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
									ui.Text(locales.WorkspaceStepWaitPorts()).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
									ui.TextInput(waitPortsSig).
										Placeholder(locales.WorkspaceStepWaitPortsPlaceholder()).
										Key("ws-wait-ports").
										Style(s.Height(controlHeight), s.Width(s.Fill)).
										OnChange(func() { st.waitPortsText = waitPortsSig.Peek(); a.Notify() })
								})
							})
						}, func() {
							if !hasCompose {
								ui.Column().Style(s.Gap(4)).Children(func() {
									ui.Text(locales.WorkspaceStepWaitPorts()).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
									ui.TextInput(waitPortsSig).
										Placeholder(locales.WorkspaceStepWaitPortsPlaceholder()).
										Key("ws-wait-ports-db").
										Style(s.Height(controlHeight), s.Width(s.Fill)).
										OnChange(func() { st.waitPortsText = waitPortsSig.Peek(); a.Notify() })
								})
							}
						})
					})

					// Step 3: Project scripts
					workspaceStepCard(3, "terminal", locales.WorkspaceStepScripts(), func() {
						runnable := make([]projects.Script, 0, len(proj.Scripts))
						for _, sc := range proj.Scripts {
							if len(sc.Argv) > 0 {
								runnable = append(runnable, sc)
							}
						}
						if len(runnable) == 0 {
							ui.Text(locales.WorkspaceStepScriptsEmpty()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							return
						}
						ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
							for _, sc := range runnable {
								name := sc.Name
								selected := func() bool {
									a.readGeneral()
									return slices.Contains(st.scripts, name)
								}
								ui.ButtonBase().Key("ws-script:"+name).Style(
									s.Direction(s.Horizontal), s.Gap(6), s.Padding(5, 10), s.Radius(7), s.Align(s.Center),
									s.BorderWidth(1),
									s.Background(func() s.Color {
										if selected() {
											return Accent.Alpha(0.12)
										}
										return s.Palette.Background
									}),
									s.BorderColor(func() s.Color {
										if selected() {
											return Accent
										}
										return pal.Line
									}),
									colorFade,
								).Label(name).OnClick(func() {
									if slices.Contains(st.scripts, name) {
										st.scripts = slices.DeleteFunc(st.scripts, func(v string) bool { return v == name })
									} else {
										st.scripts = append(st.scripts, name)
									}
									a.Notify()
								}).Children(func() {
									ui.Show(selected, func() {
										ui.Icon(Icon("check")).Style(s.Width(12), s.Height(12), s.TextColor(pal.AccentInk))
									})
									ui.Text(name).Style(
										s.Font(FontMono), s.FontSize(12), s.SingleLine(true),
										s.TextColor(func() s.Color {
											if selected() {
												return pal.AccentInk
											}
											return s.Palette.Text
										}),
									)
								})
							}
						})
					})

					// Step 4: Local HTTPS domain
					workspaceStepCard(4, "globe", locales.WorkspaceStepDomain(), func() {
						ui.Checkbox(domainEnabledSig, locales.WorkspaceStepDomain()).Key("ws-domain-check").
							OnChange(func() { st.domainEnabled = domainEnabledSig.Peek(); a.Notify() })
						ui.Text(locales.WorkspaceStepDomainHint(domainURL)).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					})
				})
			})

			ui.Show(func() bool {
				a.readGeneral()
				return st.err != ""
			}, func() {
				ui.Text(func() string {
					a.readGeneral()
					return st.err
				}).Style(s.FontSize(12), s.TextColor(pal.WarningText), s.Padding(0, dialogPadX, 8, dialogPadX))
			})

			// Footer
			ui.Row().Style(s.Gap(actionButtonGap), s.Padding(12, dialogPadX), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				if st.hadExisting {
					ui.Button(locales.WorkspaceClear()).Key("ws-clear").Style(s.Height(controlHeight)).OnClick(func() {
						a.SaveProjectWorkspace(store.ProjectWorkspace{ProjectPath: st.projectDir})
						closeDlg()
					})
				}
				ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(1))
				ui.Button(locales.Cancel()).Key("ws-cancel").Style(s.Height(controlHeight)).OnClick(closeDlg)
				ui.Button(locales.WorkspaceSave()).Key("ws-save").Style(s.Height(controlHeight)).OnClick(func() {
					save(false)
				})
				ui.PrimaryButton(locales.WorkspaceSaveAndStart()).Key("ws-save-start").Style(s.Height(controlHeight)).
					Disabled(func() bool { return !canStart() }).OnClick(func() {
					save(true)
				})
			})
		})
	})
}

func workspaceStepCard(num int, icon, title string, body func()) {
	ui.Column().Key("ws-step-"+strconv.Itoa(num)).Style(s.Gap(8), s.Padding(12, 14), s.Radius(10), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(20), s.Height(20), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
				ui.Text(strconv.Itoa(num)).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
			})
			ui.Icon(Icon(icon)).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
			ui.Text(title).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true))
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
