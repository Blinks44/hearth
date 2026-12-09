package ui

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type createProjectState struct {
	open          bool
	req           ops.ScaffoldRequest
	lastLaravelID string
	err           string
	// Bound select display labels kept in sync with req fields.
	starterLabel   string
	dbLabel        string
	testLabel      string
	linterLabel    string
	buildToolLabel string
}

func (a *App) defaultScaffoldPM() string {
	for _, pm := range []string{"pnpm", "bun", "npm", "yarn"} {
		if a.hasScaffoldTool(pm) {
			return pm
		}
	}
	return "pnpm"
}

func (a *App) hasScaffoldTool(id string) bool {
	if a.Snapshot == nil {
		return true
	}
	switch id {
	case "npm":
		return a.version("npm") != "" || a.version("node") != ""
	case "git":
		_, ok := a.realGitPath()
		return ok
	default:
		return a.version(id) != ""
	}
}

func (a *App) openCreateProjectDialog() {
	pm := a.defaultScaffoldPM()
	fwID := a.lastScaffoldFramework
	if _, ok := ops.FindScaffoldFramework(fwID); !ok {
		fwID = ops.ScaffoldFrameworks()[0].ID
	}
	req := ops.DefaultScaffoldRequest(fwID, pm)
	req.ParentDir = a.defaultCloneParent()
	lastLaravel := "laravel-php"
	if strings.HasPrefix(fwID, "laravel-") {
		lastLaravel = fwID
	}
	st := &createProjectState{
		open:          true,
		req:           req,
		lastLaravelID: lastLaravel,
	}
	st.syncSelectLabels()
	a.createForm = st
	if strings.HasPrefix(fwID, "laravel-") {
		a.ensureLaravelCLIProbe(false)
	}
}

func (a *App) selectScaffoldFramework(st *createProjectState, id string) {
	st.selectFramework(id)
	a.lastScaffoldFramework = id
	if strings.HasPrefix(id, "laravel-") {
		a.ensureLaravelCLIProbe(false)
	}
}

func (a *App) ensureLaravelCLIProbe(force bool) {
	if a.ProbeLaravelCLI == nil || a.laravelCLIProbing {
		return
	}
	if !force && a.laravelCLIProbed {
		return
	}
	a.laravelCLIProbing = true
	a.ProbeLaravelCLI(force, func(status ops.LaravelCLIStatus) {
		a.laravelCLIProbing = false
		a.laravelCLIProbed = true
		a.laravelCLI = status
	})
}

func (st *createProjectState) syncSelectLabels() {
	st.starterLabel = laravelStarterLabel(st.req.StarterKit)
	st.dbLabel = laravelDBLabel(st.req.Database)
	st.testLabel = laravelTestLabel(st.req.TestRunner)
	st.linterLabel = scaffoldLinterLabel(st.req.Linter)
	st.buildToolLabel = scaffoldBuildToolLabel(st.req.FrameworkID, st.req.BuildTool)
}

func (st *createProjectState) selectFramework(id string) {
	name := st.req.Name
	parent := st.req.ParentDir
	pm := st.req.PackageManager
	st.req = ops.DefaultScaffoldRequest(id, pm)
	st.req.Name = name
	st.req.ParentDir = parent
	if strings.HasPrefix(id, "laravel-") {
		st.lastLaravelID = id
	}
	st.err = ""
	st.syncSelectLabels()
}

func laravelStarterLabel(v string) string {
	switch v {
	case "react":
		return "React"
	case "vue":
		return "Vue"
	case "svelte":
		return "Svelte"
	case "livewire":
		return "Livewire"
	default:
		return locales.ProjectCreateStarterNone()
	}
}

func laravelStarterValue(lbl string) string {
	switch lbl {
	case "React":
		return "react"
	case "Vue":
		return "vue"
	case "Svelte":
		return "svelte"
	case "Livewire":
		return "livewire"
	default:
		return ""
	}
}

func laravelDBLabel(v string) string {
	switch v {
	case "pgsql":
		return "PostgreSQL"
	case "mysql":
		return "MySQL"
	case "mariadb":
		return "MariaDB"
	default:
		return "SQLite"
	}
}

func laravelDBValue(lbl string) string {
	switch lbl {
	case "PostgreSQL":
		return "pgsql"
	case "MySQL":
		return "mysql"
	case "MariaDB":
		return "mariadb"
	default:
		return "sqlite"
	}
}

func laravelTestLabel(v string) string {
	if v == "phpunit" {
		return "PHPUnit"
	}
	return "Pest"
}

func laravelTestValue(lbl string) string {
	if lbl == "PHPUnit" {
		return "phpunit"
	}
	return "pest"
}

func scaffoldLinterLabel(v string) string {
	switch v {
	case "rslint":
		return "Rslint"
	case "biome":
		return "Biome"
	case "eslint":
		return "ESLint"
	default:
		return locales.ProjectCreateLinterNone()
	}
}

func scaffoldLinterValue(lbl string) string {
	switch lbl {
	case "Rslint":
		return "rslint"
	case "Biome":
		return "biome"
	case "ESLint":
		return "eslint"
	default:
		return "none"
	}
}

func scaffoldBuildToolLabel(frameworkID, v string) string {
	switch v {
	case "rsbuild":
		return "Rsbuild"
	case "rspack":
		return "Rspack"
	case "vite":
		return "Vite"
	case "turbopack":
		return "Turbopack"
	default:
		if frameworkID == "nextjs" {
			return "Turbopack"
		}
		return "Vite"
	}
}

func scaffoldBuildToolValue(lbl string) string {
	switch lbl {
	case "Rsbuild":
		return "rsbuild"
	case "Rspack":
		return "rspack"
	case "Turbopack":
		return "turbopack"
	default:
		return "vite"
	}
}

type scaffoldRailEntry struct {
	key       string
	name      string
	logo      string
	targetID  string
	isLaravel bool
}

func scaffoldRailEntries(st *createProjectState) []scaffoldRailEntry {
	laravelTarget := st.lastLaravelID
	if laravelTarget == "" {
		laravelTarget = "laravel-php"
	}
	var out []scaffoldRailEntry
	laravelAdded := false
	for _, item := range ops.ScaffoldFrameworks() {
		if item.IsLaravel {
			if laravelAdded {
				continue
			}
			laravelAdded = true
			out = append(out, scaffoldRailEntry{
				key:       "laravel",
				name:      "Laravel",
				logo:      item.Logo,
				targetID:  laravelTarget,
				isLaravel: true,
			})
			continue
		}
		out = append(out, scaffoldRailEntry{
			key:      item.ID,
			name:     item.Name,
			logo:     item.Logo,
			targetID: item.ID,
		})
	}
	return out
}

func scaffoldHeroTitle(fw ops.ScaffoldFramework) string {
	if fw.IsLaravel {
		return "Laravel"
	}
	return fw.Name
}

func scaffoldHeroSubtitle(fw ops.ScaffoldFramework) string {
	switch fw.ID {
	case "laravel-php", "laravel-go", "laravel-rust":
		return locales.ProjectCreateLaravelSubtitle()
	case "nextjs":
		return "create-next-app"
	case "nuxt":
		return "create-nuxt"
	case "rsbuild":
		return "create-rsbuild"
	case "sveltekit":
		return "sv create"
	case "astro":
		return "create-astro"
	case "tanstack-start":
		return "@tanstack/cli"
	case "adonisjs":
		return "create-adonisjs"
	case "vite":
		return "create-vite"
	case "hono":
		return "create-hono"
	case "expo":
		return "create-expo-app"
	default:
		return ""
	}
}

func laravelRuntimeLabel(id string) (name, logo string) {
	switch id {
	case "laravel-go":
		return "Go", "go"
	case "laravel-rust":
		return "Rust", "rust"
	default:
		return "PHP", "php"
	}
}

func (a *App) createProjectButton(c *ui.Context) {
	if a.BuildPlan == nil {
		return
	}
	ui.Button(c.Key("create-project"), "").Label(locales.ProjectCreateButton()).Height(controlHeight).OnClick(a.openCreateProjectDialog).Children(func() {
		ui.Icon(c, Icon("sparkles")).Size(14, 14).TextColor(c.Theme().TextMuted)
		ui.Text(c, locales.ProjectCreateButton()).SingleLine()
	})
}

func (a *App) missingScaffoldTools(fw ops.ScaffoldFramework, req ops.ScaffoldRequest) []string {
	var missing []string
	add := func(id string) {
		if id == "" || slices.Contains(missing, id) {
			return
		}
		if !a.hasScaffoldTool(id) {
			missing = append(missing, id)
		}
	}
	for _, id := range fw.RequiredTools {
		// Hono on Bun doesn't require Node when Bun is chosen.
		if fw.ID == "hono" && id == "node" && req.PackageManager == "bun" && a.hasScaffoldTool("bun") {
			continue
		}
		add(id)
	}
	if fw.UsesJS {
		add(req.PackageManager)
	}
	return missing
}

func (a *App) createProjectDialog(c *ui.Context) {
	st := a.createForm
	if st == nil {
		return
	}
	if !st.open {
		a.createForm = nil
		return
	}
	t := c.Theme()
	pal := Colors(t)

	fw, ok := ops.FindScaffoldFramework(st.req.FrameworkID)
	if !ok {
		fw = ops.ScaffoldFrameworks()[0]
		a.selectScaffoldFramework(st, fw.ID)
	}

	missing := a.missingScaffoldTools(fw, st.req)
	parentExpanded := ops.ExpandCloneParent(st.req.ParentDir, a.Home)
	nameClean := strings.TrimSpace(st.req.Name)
	destination := ""
	if parentExpanded != "" && nameClean != "" {
		destination = filepath.Join(parentExpanded, nameClean)
	}

	previewArgv, _ := ops.ScaffoldPreviewArgv(st.req)
	previewCmd := strings.Join(previewArgv, " ")
	pmOptions := []string{"pnpm", "npm", "bun", "yarn"}

	submit := func() {
		if len(missing) > 0 {
			st.err = locales.ProjectCreateMissingBody(strings.Join(missing, ", "))
			return
		}
		name := strings.TrimSpace(st.req.Name)
		if err := ops.ValidateScaffoldName(name); err != nil {
			st.err = err.Error()
			return
		}
		parent := ops.ExpandCloneParent(st.req.ParentDir, a.Home)
		if parent == "" || !filepath.IsAbs(parent) {
			st.err = locales.ProjectCreateErrParent()
			return
		}
		parent = filepath.Clean(parent)
		target := filepath.Join(parent, name)
		reqCopy := st.req
		reqCopy.Name = name
		reqCopy.ParentDir = parent
		st.err = ""
		st.open = false
		if a.BuildPlan == nil {
			return
		}
		isLaravel := fw.IsLaravel
		after := func() {
			if isLaravel {
				a.laravelCLIProbed = false
			}
			canonical := store.CanonicalProjectPath(target)
			if a.AddProjects != nil {
				a.AddProjects([]string{canonical})
			}
			a.router.Push(projectPath(canonical))
		}
		a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
			return ops.ScaffoldPlan(reqCopy, env)
		}, a.proposeThen(after))
	}

	openInteractive := func() {
		if a.RunScriptInTerminal == nil {
			return
		}
		parent := ops.ExpandCloneParent(st.req.ParentDir, a.Home)
		if parent == "" || !filepath.IsAbs(parent) {
			st.err = locales.ProjectCreateErrParent()
			return
		}
		argv, err := ops.ScaffoldInteractiveArgv(st.req)
		if err != nil {
			st.err = err.Error()
			return
		}
		st.err = ""
		st.open = false
		a.RunScriptInTerminal(filepath.Clean(parent), argv, func(err error) {
			if err != nil {
				a.notice = err.Error()
			}
		})
	}

	canSubmit := nameClean != "" && strings.TrimSpace(st.req.ParentDir) != "" && len(missing) == 0

	dialogBase(c.Key("project-create-dialog"), &st.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 780)
		ui.Column(c).Children(func() {
			// Header.
			ui.Row(c).Padding(16, dialogPadX, 14, dialogPadX).Gap(12).AlignItems(ui.Center).FillWidth().
				BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, locales.ProjectCreateTitle()).FontSize(dialogTitlePx).FontWeight(600)
					ui.Text(c, locales.ProjectCreateNote()).FontSize(12).TextColor(t.TextMuted)
				})
				dialogCloseButton(c, "project-create-close", locales.SettingsClose(), func() { st.open = false })
			})

			// Split body: framework rail on the left, configuration canvas on the right.
			ui.Row(c).FillWidth().AlignItems(ui.Stretch).Children(func() {
				// Left rail.
				railCol := ui.Column(c.Key("project-create-rail")).Width(220).Shrink(0).Background(pal.Subtle).Padding(14, 10, 14, 12).Gap(2)
				railCol.Children(func() {
					ui.Box(c).Padding(0, 10, 6, 10).Children(func() {
						ui.Text(c, strings.ToUpper(locales.ProjectCreateFrameworkLabel())).
							FontSize(10).FontWeight(600).TextColor(pal.TextFaint)
					})
					var activeBtn ui.Element
					var hasActive bool
					for _, entry := range scaffoldRailEntries(st) {
						selected := (entry.isLaravel && fw.IsLaravel) || (!entry.isLaravel && fw.ID == entry.targetID)
						btn := ui.ButtonBase(c.Key("fw-rail:"+entry.key)).
							Label(entry.name).FillWidth().Height(36).Padding(0, 11).
							Radius(8).BorderWidth(1).
							OnClick(func() {
								if entry.isLaravel && fw.IsLaravel {
									return
								}
								a.selectScaffoldFramework(st, entry.targetID)
							})
						if selected {
							activeBtn = btn
							hasActive = true
						}
						switch {
						case selected:
							if !canSlideIndicator(railCol, btn) {
								btn.Background(pal.SidebarChosen).BorderColor(pal.ControlBorder).
									Shadow(0, 1, 3, 0, pal.Shadow)
							} else {
								btn.Background(ui.Transparent).BorderColor(ui.Transparent)
							}
						case btn.Hovered():
							btn.Background(pal.SidebarHover).BorderColor(ui.Transparent)
						default:
							btn.Background(ui.Transparent).BorderColor(ui.Transparent)
						}
						btn.Children(func() {
							ui.Row(c).Gap(10).AlignItems(ui.Center).FillWidth().Children(func() {
								iconOrLogo(c, "brand/"+entry.logo, 18, t.TextMuted)
								color := t.TextMuted
								if selected || btn.Hovered() {
									color = t.Text
								}
								clipped(c, entry.name).FontSize(13).FontWeight(500).TextColor(color).Grow(1).MinWidth(0)
							})
						})
					}
					if hasActive {
						slidingIndicator(c, "project-create-rail", railCol, activeBtn, 0, func(pill ui.Element) {
							pill.Radius(8).BorderWidth(1).
								Background(pal.SidebarChosen).BorderColor(pal.ControlBorder).
								Shadow(0, 1, 3, 0, pal.Shadow)
						})
					}
				})

				ui.Box(c).Width(1).Shrink(0).Background(pal.Divider)

				// Right configuration pane.
				ui.Column(c).Grow(1).MinWidth(0).MinHeight(464).Padding(20, 24, 18, 24).Gap(14).Children(func() {
					// 1. Selected framework identity + optional Laravel runtime switcher.
					ui.Row(c).Gap(12).AlignItems(ui.Center).FillWidth().Children(func() {
						entityTile(c, "brand/"+fw.Logo, 36)
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							ui.Text(c, scaffoldHeroTitle(fw)).FontSize(15).FontWeight(600)
							if sub := scaffoldHeroSubtitle(fw); sub != "" {
								subEl := clipped(c, sub).FontSize(11.5).TextColor(t.TextMuted)
								if fw.IsLaravel {
									subEl.Tooltip(locales.ProjectCreateLaravelCLINote())
								}
							}
						})
						if fw.IsLaravel {
							a.laravelRuntimeSwitcher(c, fw, st, pal)
						}
					})

					// 2. Project name (+ Package Manager for JS frameworks) & full-width Parent folder.
					ui.Column(c).Gap(12).FillWidth().Children(func() {
						ui.Row(c).Gap(12).FillWidth().AlignItems(ui.End).Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
								ui.Text(c, locales.ProjectCreateNameLabel()).FontSize(12).FontWeight(500)
								prev := st.req.Name
								ui.TextInput(c.Key("project-create-name"), &st.req.Name).
									Placeholder(locales.ProjectCreateNamePlaceholder()).
									Height(controlHeight).FillWidth().AutoFocus().OnSubmit(submit)
								if st.req.Name != prev {
									st.err = ""
								}
							})
							if fw.UsesJS {
								ui.Column(c).Width(156).Shrink(0).Gap(4).Children(func() {
									ui.Text(c, locales.ProjectCreatePackageManager()).FontSize(12).FontWeight(500)
									styledSelect(c.Key("scaffold-pm"), &st.req.PackageManager, pmOptions).
										Label(locales.ProjectCreatePackageManager()).Height(controlHeight).FillWidth()
								})
							}
						})

						ui.Column(c).Gap(4).FillWidth().Children(func() {
							ui.Text(c, locales.ProjectCreateParentLabel()).FontSize(12).FontWeight(500)
							ui.Row(c).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
								prev := st.req.ParentDir
								ui.TextInput(c.Key("project-create-parent"), &st.req.ParentDir).
									Grow(1).MinWidth(0).Height(controlHeight).OnSubmit(submit)
								if st.req.ParentDir != prev {
									st.err = ""
								}
								if a.PickPath != nil {
									ui.Button(c.Key("project-create-browse"), locales.SettingsBrowse()).
										Height(controlHeight).Shrink(0).OnClick(func() {
										a.PickPath(locales.ProjectCreatePickParent(), true, func(path string, err error) {
											if err != nil {
												st.err = err.Error()
												return
											}
											if path != "" {
												st.req.ParentDir = path
												st.err = ""
											}
										})
									})
								}
							})
							if destination != "" {
								ui.Row(c).Gap(5).Padding(2, 0, 0, 2).AlignItems(ui.Center).FillWidth().Children(func() {
									ui.Text(c, "→").Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
									clipped(c, locales.ProjectCreateDestination(tilde(destination, a.Home))).
										Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Grow(1).MinWidth(0)
								})
							}
						})
					})

					// 3. Framework-specific options.
					ui.Box(c).FillWidth().Height(1).Background(pal.Divider)
					a.createFrameworkOptions(c, fw, st, pal)

					// Anchor status & command preview cleanly to the bottom of the right canvas.
					ui.Spacer(c)

					ui.Column(c).Gap(8).FillWidth().Children(func() {
						if len(missing) > 0 {
							firstMissing := missing[0]
							canInstall := a.canInstallTool(firstMissing)
							missingCSV := strings.Join(missing, ", ")
							ui.Row(c).Gap(8).Padding(7, 11).Radius(8).AlignItems(ui.Center).FillWidth().
								Background(pal.WarningSoft).BorderWidth(1).BorderColor(pal.Line).
								Tooltip(locales.ProjectCreateMissingBody(missingCSV)).Children(func() {
								ui.Icon(c, Icon("triangle-alert")).Size(14, 14).TextColor(pal.WarningText).Shrink(0)
								clipped(c, locales.ProjectCreateMissingShort(missingCSV)).
									FontSize(12).FontWeight(600).TextColor(pal.WarningText).Grow(1).MinWidth(0)
								if canInstall {
									ui.Button(c.Key("project-create-install:"+firstMissing), locales.ProjectCreateInstallTool(setupTitle(firstMissing))).
										Height(26).Shrink(0).OnClick(func() {
										st.open = false
										a.installTool(firstMissing)
									})
								}
							})
						}

						if fw.IsLaravel && a.laravelCLI.HasUpdate() {
							cliStatus := a.laravelCLI
							bannerText := locales.ProjectCreateLaravelCLIUpdateBanner(cliStatus.Version, cliStatus.Latest)
							ui.Row(c).Gap(8).Padding(7, 11).Radius(8).AlignItems(ui.Center).FillWidth().
								Background(pal.InfoSoft).BorderWidth(1).BorderColor(pal.Line).
								Tooltip(bannerText).Children(func() {
								ui.Icon(c, Icon("circle-arrow-up")).Size(14, 14).TextColor(pal.InfoText).Shrink(0)
								clipped(c, bannerText).
									FontSize(12).FontWeight(600).TextColor(pal.InfoText).Grow(1).MinWidth(0)
								if a.BuildPlan != nil {
									ui.Button(c.Key("project-create-update-laravel-cli"), locales.ProjectCreateLaravelCLIUpdateAction()).
										Height(26).Shrink(0).OnClick(func() {
										st.open = false
										runner := cmp.Or[run.Runner](a.Runner, run.Exec{})
										after := func() {
											a.laravelCLI.Version = cliStatus.Latest
											a.ensureLaravelCLIProbe(true)
										}
										a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
											return ops.UpdateLaravelCLIPlan(cliStatus, runner, env)
										}, a.proposeThen(after))
									})
								}
							})
						}

						if st.err != "" {
							ui.Text(c, st.err).FontSize(12).TextColor(pal.DangerText)
						}

						if previewCmd != "" {
							ui.Row(c).Gap(8).Padding(7, 11).Radius(8).AlignItems(ui.Center).FillWidth().
								Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Divider).
								Tooltip(previewCmd).Children(func() {
								ui.Icon(c, Icon("terminal")).Size(13, 13).TextColor(pal.TextFaint).Shrink(0)
								clipped(c, previewCmd).Font(FontMono).FontSize(11).TextColor(pal.MonoText).Grow(1).MinWidth(0)
							})
						}
					})
				})
			})

			// Footer.
			ui.Row(c).Padding(12, dialogPadX).Gap(actionButtonGap).AlignItems(ui.Center).FillWidth().
				BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				if a.RunScriptInTerminal != nil {
					ui.Button(c.Key("project-create-terminal"), "").Label(locales.ProjectCreateOpenTerminal()).Height(controlHeight).
						Disabled(strings.TrimSpace(st.req.ParentDir) == "").OnClick(openInteractive).Children(func() {
						ui.Icon(c, Icon("square-terminal")).Size(14, 14).TextColor(t.TextMuted)
						ui.Text(c, locales.ProjectCreateOpenTerminal()).SingleLine()
					})
				}
				ui.Spacer(c)
				ui.Button(c.Key("project-create-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() { st.open = false })
				ui.PrimaryButton(c.Key("project-create-submit"), locales.ProjectCreateAction()).Height(controlHeight).
					Disabled(!canSubmit).OnClick(submit)
			})
		})
	})

	if !st.open {
		a.createForm = nil
	}
}

func (a *App) laravelRuntimeSwitcher(c *ui.Context, active ops.ScaffoldFramework, st *createProjectState, pal Palette) {
	t := c.Theme()
	track := ui.Row(c.Key("laravel-runtime")).Padding(3, 3).Gap(2).Radius(8).Shrink(0).
		Background(pal.Muted).BorderWidth(1).BorderColor(pal.Divider)
	track.Children(func() {
		var activePill ui.Element
		var hasActive bool
		for _, item := range ops.ScaffoldFrameworks() {
			if !item.IsLaravel {
				continue
			}
			rtName, rtLogo := laravelRuntimeLabel(item.ID)
			selected := item.ID == active.ID
			pill := ui.ButtonBase(c.Key("fw:"+item.ID)).Label(item.Name).
				Height(26).Padding(0, 9).Radius(6).BorderWidth(1).
				OnClick(func() { a.selectScaffoldFramework(st, item.ID) })
			if selected {
				activePill = pill
				hasActive = true
			}
			switch {
			case selected:
				if !canSlideIndicator(track, pill) {
					pill.Background(pal.SidebarChosen).BorderColor(pal.ControlBorder).
						Shadow(0, 1, 2, 0, pal.Shadow)
				} else {
					pill.Background(ui.Transparent).BorderColor(ui.Transparent)
				}
			case pill.Hovered():
				pill.Background(pal.SidebarHover).BorderColor(ui.Transparent)
			default:
				pill.Background(ui.Transparent).BorderColor(ui.Transparent)
			}
			pill.Children(func() {
				ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
					iconOrLogo(c, "brand/"+rtLogo, 13, t.TextMuted)
					color := t.TextMuted
					if selected || pill.Hovered() {
						color = t.Text
					}
					ui.Text(c, rtName).FontSize(12).FontWeight(500).TextColor(color).SingleLine()
					if item.Beta {
						ui.Box(c).Padding(1, 5).Radius(4).Background(pal.Divider).Children(func() {
							ui.Text(c, locales.ProjectCreateBeta()).FontSize(9.5).FontWeight(500).TextColor(t.TextMuted).SingleLine()
						})
					}
				})
			})
		}
		if hasActive {
			slidingIndicator(c, "laravel-runtime", track, activePill, 1, func(pill ui.Element) {
				pill.Radius(6).BorderWidth(1).
					Background(pal.SidebarChosen).BorderColor(pal.ControlBorder).
					Shadow(0, 1, 2, 0, pal.Shadow)
			})
		}
	})
}

func (a *App) createFrameworkOptions(c *ui.Context, fw ops.ScaffoldFramework, st *createProjectState, pal Palette) {
	t := c.Theme()

	switch fw.ID {
	case "laravel-php":
		ui.Column(c).Gap(10).FillWidth().Children(func() {
			ui.Row(c).Gap(10).FillWidth().Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateStarterKit()).FontSize(12).FontWeight(500)
					opts := []string{locales.ProjectCreateStarterNone(), "React", "Vue", "Svelte", "Livewire"}
					styledSelect(c.Key("laravel-starter"), &st.starterLabel, opts).Label(locales.ProjectCreateStarterKit()).Height(controlHeight).FillWidth().OnChange(func() {
						st.req.StarterKit = laravelStarterValue(st.starterLabel)
					})
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateDatabase()).FontSize(12).FontWeight(500)
					opts := []string{"SQLite", "PostgreSQL", "MySQL", "MariaDB"}
					styledSelect(c.Key("laravel-db"), &st.dbLabel, opts).Label(locales.ProjectCreateDatabase()).Height(controlHeight).FillWidth().OnChange(func() {
						st.req.Database = laravelDBValue(st.dbLabel)
					})
				})
				ui.Column(c).Width(120).Shrink(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateTesting()).FontSize(12).FontWeight(500)
					opts := []string{"Pest", "PHPUnit"}
					styledSelect(c.Key("laravel-test"), &st.testLabel, opts).Label(locales.ProjectCreateTesting()).Height(controlHeight).FillWidth().OnChange(func() {
						st.req.TestRunner = laravelTestValue(st.testLabel)
					})
				})
			})
			ui.Checkbox(c.Key("laravel-boost"), &st.req.Boost, locales.ProjectCreateBoost())
		})

	case "laravel-go", "laravel-rust":
		if fw.RuntimeNote != "" {
			_, rtLogo := laravelRuntimeLabel(fw.ID)
			ui.Row(c).Gap(9).Padding(10, 12).Radius(8).AlignItems(ui.Center).FillWidth().
				Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
				iconOrLogo(c, "brand/"+rtLogo, 15, t.TextMuted)
				ui.Text(c, locales.ProjectCreateLaravelRuntimeNote(fw.RuntimeNote)).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0)
			})
		}

	case "nextjs":
		ui.Column(c).Gap(10).FillWidth().Children(func() {
			ui.Row(c).Gap(12).FillWidth().Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateLinter()).FontSize(12).FontWeight(500)
					opts := []string{"ESLint", "Biome", locales.ProjectCreateLinterNone()}
					styledSelect(c.Key("nextjs-linter"), &st.linterLabel, opts).Label(locales.ProjectCreateLinter()).Height(controlHeight).FillWidth().OnChange(func() {
						st.req.Linter = scaffoldLinterValue(st.linterLabel)
					})
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateBuildTool()).FontSize(12).FontWeight(500)
					opts := []string{"Turbopack", "Rspack"}
					styledSelect(c.Key("nextjs-bundler"), &st.buildToolLabel, opts).Label(locales.ProjectCreateBuildTool()).Height(controlHeight).FillWidth().OnChange(func() {
						st.req.BuildTool = scaffoldBuildToolValue(st.buildToolLabel)
					})
				})
			})
			ui.Row(c).Gap(16).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Checkbox(c.Key("nextjs-ts"), &st.req.TypeScript, locales.ProjectCreateTypeScript())
				ui.Checkbox(c.Key("nextjs-tw"), &st.req.Tailwind, locales.ProjectCreateTailwind())
				ui.Checkbox(c.Key("nextjs-rc"), &st.req.ReactCompiler, locales.ProjectCreateReactCompiler())
				ui.Checkbox(c.Key("scaffold-git"), &st.req.GitInit, locales.ProjectCreateGitInit())
			})
		})

	case "nuxt":
		ui.Column(c).Gap(10).FillWidth().Children(func() {
			ui.Column(c).Width(240).Gap(4).Children(func() {
				ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
				styledSelect(c.Key("nuxt-tpl"), &st.req.Template, []string{"minimal", "ui", "content", "module"}).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
			})
			ui.Checkbox(c.Key("scaffold-git"), &st.req.GitInit, locales.ProjectCreateGitInit())
		})

	case "rsbuild":
		supportsTools := ops.RsbuildSupportsTools(st.req.Template)
		ui.Column(c).Gap(10).FillWidth().Children(func() {
			ui.Row(c).Gap(12).FillWidth().Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
					tpls := []string{
						"react-ts",
						"tanstack-start-react",
						"vue-ts",
						"svelte-ts",
						"solid-ts",
						"tanstack-start-solid",
						"preact-ts",
						"lit-ts",
						"vanilla-ts",
					}
					styledSelect(c.Key("rsbuild-tpl"), &st.req.Template, tpls).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
				})
				if supportsTools {
					ui.Column(c).Width(180).Shrink(0).Gap(4).Children(func() {
						ui.Text(c, locales.ProjectCreateLinter()).FontSize(12).FontWeight(500)
						opts := []string{locales.ProjectCreateLinterNone(), "Rslint", "Biome", "ESLint"}
						styledSelect(c.Key("rsbuild-linter"), &st.linterLabel, opts).Label(locales.ProjectCreateLinter()).Height(controlHeight).FillWidth().OnChange(func() {
							st.req.Linter = scaffoldLinterValue(st.linterLabel)
						})
					})
				}
			})
			ui.Row(c).Gap(16).AlignItems(ui.Center).Wrap().Children(func() {
				if supportsTools {
					ui.Checkbox(c.Key("rsbuild-tw"), &st.req.Tailwind, locales.ProjectCreateTailwind())
				}
				ui.Checkbox(c.Key("scaffold-git"), &st.req.GitInit, locales.ProjectCreateGitInit())
			})
		})

	case "sveltekit":
		ui.Column(c).Gap(10).FillWidth().Children(func() {
			ui.Column(c).Width(240).Gap(4).Children(func() {
				ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
				styledSelect(c.Key("svelte-tpl"), &st.req.Template, []string{"minimal", "demo", "library"}).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
			})
			ui.Row(c).Gap(16).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Checkbox(c.Key("svelte-ts"), &st.req.TypeScript, locales.ProjectCreateTypeScript())
				ui.Checkbox(c.Key("svelte-tw"), &st.req.Tailwind, locales.ProjectCreateTailwind())
			})
		})

	case "astro":
		ui.Column(c).Gap(10).FillWidth().Children(func() {
			ui.Column(c).Width(240).Gap(4).Children(func() {
				ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
				styledSelect(c.Key("astro-tpl"), &st.req.Template, []string{"minimal", "basics", "blog", "starlight"}).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
			})
			ui.Row(c).Gap(16).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Checkbox(c.Key("astro-tw"), &st.req.Tailwind, locales.ProjectCreateTailwind())
				ui.Checkbox(c.Key("scaffold-git"), &st.req.GitInit, locales.ProjectCreateGitInit())
			})
		})

	case "tanstack-start":
		ui.Column(c).Gap(10).FillWidth().Children(func() {
			ui.Row(c).Gap(10).FillWidth().Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("tanstack-tpl"), &st.req.Template, []string{"starter", "blank", "router-only"}).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateUIFramework()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("tanstack-ui"), &st.req.UIFramework, []string{"React", "Solid"}).Label(locales.ProjectCreateUIFramework()).Height(controlHeight).FillWidth()
				})
				ui.Column(c).Width(136).Shrink(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateBuildTool()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("tanstack-bundler"), &st.buildToolLabel, []string{"Vite", "Rsbuild"}).Label(locales.ProjectCreateBuildTool()).Height(controlHeight).FillWidth().OnChange(func() {
						st.req.BuildTool = scaffoldBuildToolValue(st.buildToolLabel)
					})
				})
			})
			ui.Row(c).Gap(16).AlignItems(ui.End).FillWidth().Children(func() {
				ui.Column(c).Width(176).Shrink(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateLinter()).FontSize(12).FontWeight(500)
					opts := []string{locales.ProjectCreateLinterNone(), "Biome", "ESLint"}
					styledSelect(c.Key("tanstack-linter"), &st.linterLabel, opts).Label(locales.ProjectCreateLinter()).Height(controlHeight).FillWidth().OnChange(func() {
						st.req.Linter = scaffoldLinterValue(st.linterLabel)
					})
				})
				ui.Box(c).Padding(0, 0, 6, 0).Children(func() {
					ui.Checkbox(c.Key("scaffold-git"), &st.req.GitInit, locales.ProjectCreateGitInit())
				})
			})
		})

	case "adonisjs":
		ui.Column(c).Gap(10).FillWidth().Children(func() {
			ui.Column(c).Width(240).Gap(4).Children(func() {
				ui.Text(c, locales.ProjectCreateStarterKit()).FontSize(12).FontWeight(500)
				styledSelect(c.Key("adonis-kit"), &st.req.StarterKit, []string{"react", "vue", "hypermedia", "api", "api-monorepo"}).Label(locales.ProjectCreateStarterKit()).Height(controlHeight).FillWidth()
			})
			ui.Checkbox(c.Key("scaffold-git"), &st.req.GitInit, locales.ProjectCreateGitInit())
		})

	case "vite":
		ui.Column(c).Width(260).Gap(4).Children(func() {
			ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
			tpls := []string{
				"react-ts",
				"react-compiler-ts",
				"vue-ts",
				"svelte-ts",
				"solid-ts",
				"preact-ts",
				"lit-ts",
				"qwik-ts",
				"vanilla-ts",
			}
			styledSelect(c.Key("vite-tpl"), &st.req.Template, tpls).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
		})

	case "hono":
		ui.Column(c).Width(260).Gap(4).Children(func() {
			ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
			tpls := []string{
				"nodejs",
				"bun",
				"cloudflare-workers",
				"cloudflare-workers+vite",
				"deno",
				"vercel",
				"netlify",
				"nextjs",
			}
			styledSelect(c.Key("hono-tpl"), &st.req.Template, tpls).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
		})

	case "expo":
		ui.Column(c).Width(260).Gap(4).Children(func() {
			ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
			styledSelect(c.Key("expo-tpl"), &st.req.Template, []string{"default", "blank-typescript", "blank", "tabs", "bare-minimum"}).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
		})
	}
}
