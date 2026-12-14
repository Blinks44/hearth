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
	authLabel      string
	presetLabel    string
	linterLabel    string
	buildToolLabel string
	uiFWLabel      string
	adapterLabel   string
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
	st.authLabel = laravelAuthLabel(st.req.Auth)
	st.presetLabel = nextjsPresetLabel(st.req.Preset)
	st.linterLabel = scaffoldLinterLabel(st.req.Linter)
	st.buildToolLabel = scaffoldBuildToolLabel(st.req.FrameworkID, st.req.BuildTool)
	st.uiFWLabel = astroUIFrameworkLabel(st.req.UIFramework)
	st.adapterLabel = scaffoldAdapterLabel(st.req.FrameworkID, st.req.Adapter)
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
	case "sqlsrv":
		return "SQL Server"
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
	case "SQL Server":
		return "sqlsrv"
	default:
		return "sqlite"
	}
}

func laravelAuthLabel(v string) string {
	switch v {
	case "workos":
		return "WorkOS"
	case "none":
		return locales.ProjectCreateStarterNone()
	default:
		return locales.ProjectCreateAuthBuiltin()
	}
}

func laravelAuthValue(lbl string) string {
	switch lbl {
	case "WorkOS":
		return "workos"
	case locales.ProjectCreateStarterNone():
		return "none"
	default:
		return ""
	}
}

func nextjsPresetLabel(v string) string {
	switch v {
	case "empty":
		return locales.ProjectCreatePresetEmpty()
	case "api":
		return locales.ProjectCreatePresetAPI()
	default:
		return locales.ProjectCreatePresetDefault()
	}
}

func nextjsPresetValue(lbl string) string {
	switch lbl {
	case locales.ProjectCreatePresetEmpty():
		return "empty"
	case locales.ProjectCreatePresetAPI():
		return "api"
	default:
		return ""
	}
}

func astroUIFrameworkLabel(v string) string {
	switch v {
	case "react":
		return "React"
	case "vue":
		return "Vue"
	case "svelte":
		return "Svelte"
	case "solid":
		return "Solid"
	case "preact":
		return "Preact"
	default:
		return locales.ProjectCreateStarterNone()
	}
}

func astroUIFrameworkValue(lbl string) string {
	switch lbl {
	case "React":
		return "react"
	case "Vue":
		return "vue"
	case "Svelte":
		return "svelte"
	case "Solid":
		return "solid"
	case "Preact":
		return "preact"
	default:
		return ""
	}
}

func scaffoldAdapterLabel(frameworkID, v string) string {
	switch v {
	case "node":
		return "Node"
	case "bun":
		return "Bun"
	case "static":
		return locales.ProjectCreateAdapterStatic()
	case "vercel":
		return "Vercel"
	case "cloudflare":
		return "Cloudflare"
	case "netlify":
		return "Netlify"
	case "nitro":
		return "Nitro"
	case "railway":
		return "Railway"
	case "render":
		return "Render"
	default:
		switch frameworkID {
		case "sveltekit":
			return locales.ProjectCreateAdapterAuto()
		case "astro":
			return locales.ProjectCreateAdapterStatic()
		default:
			return locales.ProjectCreateStarterNone()
		}
	}
}

func scaffoldAdapterValue(frameworkID, lbl string) string {
	switch lbl {
	case "Node":
		return "node"
	case "Bun":
		return "bun"
	case "Vercel":
		return "vercel"
	case "Cloudflare":
		return "cloudflare"
	case "Netlify":
		return "netlify"
	case "Nitro":
		return "nitro"
	case "Railway":
		return "railway"
	case "Render":
		return "render"
	case locales.ProjectCreateAdapterStatic():
		if frameworkID == "sveltekit" {
			return "static"
		}
		return ""
	case locales.ProjectCreateAdapterAuto():
		return "auto"
	default:
		return ""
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
	case "oxlint":
		return "Oxlint"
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
	case "Oxlint":
		return "oxlint"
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

type scaffoldAddOnItem struct {
	id    string
	label string
}

func toggleScaffoldAddOn(selected *[]string, id string) {
	if idx := slices.Index(*selected, id); idx >= 0 {
		*selected = slices.Delete(*selected, idx, idx+1)
		return
	}
	*selected = append(*selected, id)
}

func scaffoldAddOnChips(c *ui.Context, prefix, title string, selected *[]string, items []scaffoldAddOnItem) {
	t := c.Theme()
	pal := Colors(t)
	ui.Column(c).Gap(6).FillWidth().Children(func() {
		ui.Text(c, title).FontSize(12).FontWeight(500)
		ui.Row(c).Gap(6).Wrap().FillWidth().Children(func() {
			for _, item := range items {
				active := slices.Contains(*selected, item.id)
				bg := pal.Subtle
				fg := t.TextMuted
				border := pal.Line
				if active {
					bg = pal.AccentSoft
					fg = pal.AccentInk
					border = Accent.Alpha(0.35)
				}
				id := item.id
				ui.ButtonBase(c.Key("scaffold-addon:"+prefix+":"+id)).Height(26).Padding(0, 10).Radius(99).
					Background(bg).Border(1, border).AlignItems(ui.Center).Label(item.label).
					OnClick(func() { toggleScaffoldAddOn(selected, id) }).Children(func() {
					ui.Text(c, item.label).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
				})
			}
		})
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
					opts := []string{"SQLite", "PostgreSQL", "MySQL", "MariaDB", "SQL Server"}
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
			if st.req.StarterKit != "" {
				ui.Row(c).Gap(16).AlignItems(ui.End).Wrap().FillWidth().Children(func() {
					ui.Column(c).Width(170).Shrink(0).Gap(4).Children(func() {
						ui.Text(c, locales.ProjectCreateAuth()).FontSize(12).FontWeight(500)
						opts := []string{locales.ProjectCreateAuthBuiltin(), "WorkOS", locales.ProjectCreateStarterNone()}
						styledSelect(c.Key("laravel-auth"), &st.authLabel, opts).Label(locales.ProjectCreateAuth()).Height(controlHeight).FillWidth().OnChange(func() {
							st.req.Auth = laravelAuthValue(st.authLabel)
						})
					})
					ui.Row(c).Gap(16).Padding(0, 0, 6, 0).AlignItems(ui.Center).Wrap().Children(func() {
						ui.Checkbox(c.Key("laravel-teams"), &st.req.Teams, locales.ProjectCreateTeams())
						if st.req.StarterKit == "livewire" {
							ui.Checkbox(c.Key("laravel-livewire-class"), &st.req.LivewireClass, locales.ProjectCreateLivewireClass())
						}
					})
				})
			}
			ui.Row(c).Gap(16).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Checkbox(c.Key("laravel-boost"), &st.req.Boost, locales.ProjectCreateBoost())
				ui.Checkbox(c.Key("laravel-npm"), &st.req.InstallNPM, locales.ProjectCreateInstallNPM())
			})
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
			ui.Row(c).Gap(10).FillWidth().Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreatePreset()).FontSize(12).FontWeight(500)
					opts := []string{locales.ProjectCreatePresetDefault(), locales.ProjectCreatePresetEmpty(), locales.ProjectCreatePresetAPI()}
					styledSelect(c.Key("nextjs-preset"), &st.presetLabel, opts).Label(locales.ProjectCreatePreset()).Height(controlHeight).FillWidth().OnChange(func() {
						st.req.Preset = nextjsPresetValue(st.presetLabel)
					})
				})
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
			ui.Row(c).Gap(14).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Checkbox(c.Key("nextjs-ts"), &st.req.TypeScript, locales.ProjectCreateTypeScript())
				ui.Checkbox(c.Key("nextjs-tw"), &st.req.Tailwind, locales.ProjectCreateTailwind())
				ui.Checkbox(c.Key("nextjs-src"), &st.req.SrcDir, locales.ProjectCreateSrcDir())
				ui.Checkbox(c.Key("nextjs-rc"), &st.req.ReactCompiler, locales.ProjectCreateReactCompiler())
				ui.Checkbox(c.Key("nextjs-cc"), &st.req.CacheComponents, locales.ProjectCreateCacheComponents())
				ui.Checkbox(c.Key("nextjs-agents"), &st.req.AgentsMD, locales.ProjectCreateAgentsMD())
				ui.Checkbox(c.Key("scaffold-git"), &st.req.GitInit, locales.ProjectCreateGitInit())
			})
		})

	case "nuxt":
		ui.Column(c).Gap(10).FillWidth().Children(func() {
			ui.Row(c).Gap(16).AlignItems(ui.End).Wrap().FillWidth().Children(func() {
				ui.Column(c).Width(220).Shrink(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("nuxt-tpl"), &st.req.Template, []string{"minimal", "ui", "content", "module"}).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
				})
				ui.Box(c).Padding(0, 0, 6, 0).Children(func() {
					ui.Checkbox(c.Key("scaffold-git"), &st.req.GitInit, locales.ProjectCreateGitInit())
				})
			})
			scaffoldAddOnChips(c, "nuxt", locales.ProjectCreateModules(), &st.req.AddOns, []scaffoldAddOnItem{
				{id: "eslint", label: "ESLint"},
				{id: "ui", label: "UI"},
				{id: "content", label: "Content"},
				{id: "image", label: "Image"},
				{id: "icon", label: "Icon"},
				{id: "fonts", label: "Fonts"},
				{id: "test-utils", label: "Test Utils"},
				{id: "scripts", label: "Scripts"},
			})
		})

	case "rsbuild":
		supportsTools := ops.RsbuildSupportsTools(st.req.Template)
		supportsTS := strings.HasSuffix(st.req.Template, "-ts")
		isReact := strings.HasPrefix(st.req.Template, "react-")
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
			ui.Row(c).Gap(14).AlignItems(ui.Center).Wrap().Children(func() {
				if supportsTS {
					ui.Checkbox(c.Key("rsbuild-ts"), &st.req.TypeScript, locales.ProjectCreateTypeScript())
				}
				if supportsTools {
					ui.Checkbox(c.Key("rsbuild-tw"), &st.req.Tailwind, locales.ProjectCreateTailwind())
					if isReact {
						ui.Checkbox(c.Key("rsbuild-rc"), &st.req.ReactCompiler, locales.ProjectCreateReactCompiler())
					}
				}
				ui.Checkbox(c.Key("scaffold-git"), &st.req.GitInit, locales.ProjectCreateGitInit())
			})
			if supportsTools {
				scaffoldAddOnChips(c, "rsbuild", locales.ProjectCreateAddOns(), &st.req.AddOns, []scaffoldAddOnItem{
					{id: "prettier", label: "Prettier"},
					{id: "rstest", label: "Rstest"},
					{id: "storybook", label: "Storybook"},
				})
			}
		})

	case "sveltekit":
		ui.Column(c).Gap(10).FillWidth().Children(func() {
			ui.Row(c).Gap(12).FillWidth().Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("svelte-tpl"), &st.req.Template, []string{"minimal", "demo", "library"}).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateAdapter()).FontSize(12).FontWeight(500)
					opts := []string{locales.ProjectCreateAdapterAuto(), "Node", "Bun", locales.ProjectCreateAdapterStatic(), "Vercel", "Cloudflare", "Netlify"}
					styledSelect(c.Key("svelte-adapter"), &st.adapterLabel, opts).Label(locales.ProjectCreateAdapter()).Height(controlHeight).FillWidth().OnChange(func() {
						st.req.Adapter = scaffoldAdapterValue("sveltekit", st.adapterLabel)
					})
				})
			})
			ui.Row(c).Gap(16).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Checkbox(c.Key("svelte-ts"), &st.req.TypeScript, locales.ProjectCreateTypeScript())
				ui.Checkbox(c.Key("svelte-tw"), &st.req.Tailwind, locales.ProjectCreateTailwind())
			})
			scaffoldAddOnChips(c, "sveltekit", locales.ProjectCreateAddOns(), &st.req.AddOns, []scaffoldAddOnItem{
				{id: "eslint", label: "ESLint"},
				{id: "prettier", label: "Prettier"},
				{id: "vitest", label: "Vitest"},
				{id: "playwright", label: "Playwright"},
				{id: "devtools", label: "DevTools"},
			})
		})

	case "astro":
		ui.Column(c).Gap(10).FillWidth().Children(func() {
			ui.Row(c).Gap(10).FillWidth().Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("astro-tpl"), &st.req.Template, []string{"minimal", "basics", "blog", "starlight"}).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateUIFramework()).FontSize(12).FontWeight(500)
					opts := []string{locales.ProjectCreateStarterNone(), "React", "Vue", "Svelte", "Solid", "Preact"}
					styledSelect(c.Key("astro-ui"), &st.uiFWLabel, opts).Label(locales.ProjectCreateUIFramework()).Height(controlHeight).FillWidth().OnChange(func() {
						st.req.UIFramework = astroUIFrameworkValue(st.uiFWLabel)
					})
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateAdapter()).FontSize(12).FontWeight(500)
					opts := []string{locales.ProjectCreateAdapterStatic(), "Node", "Cloudflare", "Vercel", "Netlify"}
					styledSelect(c.Key("astro-adapter"), &st.adapterLabel, opts).Label(locales.ProjectCreateAdapter()).Height(controlHeight).FillWidth().OnChange(func() {
						st.req.Adapter = scaffoldAdapterValue("astro", st.adapterLabel)
					})
				})
			})
			ui.Row(c).Gap(16).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Checkbox(c.Key("astro-tw"), &st.req.Tailwind, locales.ProjectCreateTailwind())
				ui.Checkbox(c.Key("astro-ai"), &st.req.AgentsMD, locales.ProjectCreateAIFiles())
				ui.Checkbox(c.Key("scaffold-git"), &st.req.GitInit, locales.ProjectCreateGitInit())
			})
			scaffoldAddOnChips(c, "astro", locales.ProjectCreateAddOns(), &st.req.AddOns, []scaffoldAddOnItem{
				{id: "mdx", label: "MDX"},
				{id: "sitemap", label: "Sitemap"},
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
				ui.Column(c).Width(130).Shrink(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateBuildTool()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("tanstack-bundler"), &st.buildToolLabel, []string{"Vite", "Rsbuild"}).Label(locales.ProjectCreateBuildTool()).Height(controlHeight).FillWidth().OnChange(func() {
						st.req.BuildTool = scaffoldBuildToolValue(st.buildToolLabel)
					})
				})
			})
			ui.Row(c).Gap(10).FillWidth().Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateLinter()).FontSize(12).FontWeight(500)
					opts := []string{locales.ProjectCreateLinterNone(), "Biome", "ESLint"}
					styledSelect(c.Key("tanstack-linter"), &st.linterLabel, opts).Label(locales.ProjectCreateLinter()).Height(controlHeight).FillWidth().OnChange(func() {
						st.req.Linter = scaffoldLinterValue(st.linterLabel)
					})
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateDeployment()).FontSize(12).FontWeight(500)
					opts := []string{locales.ProjectCreateStarterNone(), "Cloudflare", "Vercel", "Netlify", "Nitro", "Railway", "Render"}
					styledSelect(c.Key("tanstack-deploy"), &st.adapterLabel, opts).Label(locales.ProjectCreateDeployment()).Height(controlHeight).FillWidth().OnChange(func() {
						st.req.Adapter = scaffoldAdapterValue("tanstack-start", st.adapterLabel)
					})
				})
			})
			ui.Row(c).Gap(14).AlignItems(ui.Center).Wrap().Children(func() {
				if st.req.Template != "blank" {
					ui.Checkbox(c.Key("tanstack-examples"), &st.req.IncludeExamples, locales.ProjectCreateExamples())
				}
				ui.Checkbox(c.Key("tanstack-intent"), &st.req.TanStackIntent, locales.ProjectCreateTanStackIntent())
				ui.Checkbox(c.Key("scaffold-git"), &st.req.GitInit, locales.ProjectCreateGitInit())
			})
			scaffoldAddOnChips(c, "tanstack", locales.ProjectCreateAddOns(), &st.req.AddOns, []scaffoldAddOnItem{
				{id: "tanstack-query", label: "Query"},
				{id: "shadcn", label: "shadcn"},
				{id: "better-auth", label: "Better Auth"},
				{id: "table", label: "Table"},
				{id: "form", label: "Form"},
				{id: "compiler", label: "Compiler"},
				{id: "t3env", label: "t3env"},
				{id: "mcp", label: "MCP"},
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
		isReact := st.req.Template == "react-ts" || st.req.Template == "react-compiler-ts"
		ui.Column(c).Gap(10).FillWidth().Children(func() {
			ui.Row(c).Gap(12).FillWidth().Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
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
				if isReact {
					ui.Column(c).Width(160).Shrink(0).Gap(4).Children(func() {
						ui.Text(c, locales.ProjectCreateLinter()).FontSize(12).FontWeight(500)
						styledSelect(c.Key("vite-linter"), &st.linterLabel, []string{"Oxlint", "ESLint"}).Label(locales.ProjectCreateLinter()).Height(controlHeight).FillWidth().OnChange(func() {
							st.req.Linter = scaffoldLinterValue(st.linterLabel)
						})
					})
				}
			})
			ui.Row(c).Gap(16).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Checkbox(c.Key("vite-ts"), &st.req.TypeScript, locales.ProjectCreateTypeScript())
				ui.Checkbox(c.Key("vite-devtools"), &st.req.DevTools, locales.ProjectCreateDevTools())
			})
		})

	case "hono":
		ui.Column(c).Width(260).Gap(4).Children(func() {
			ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
			tpls := []string{
				"nodejs",
				"bun",
				"cloudflare-workers",
				"deno",
				"vercel",
				"netlify",
				"nextjs",
				"aws-lambda",
				"lambda-edge",
				"fastly",
			}
			styledSelect(c.Key("hono-tpl"), &st.req.Template, tpls).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
		})

	case "expo":
		ui.Column(c).Gap(10).FillWidth().Children(func() {
			ui.Column(c).Width(260).Gap(4).Children(func() {
				ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
				styledSelect(c.Key("expo-tpl"), &st.req.Template, []string{"default", "blank-typescript", "blank", "tabs", "bare-minimum"}).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
			})
			ui.Checkbox(c.Key("expo-agents"), &st.req.AgentsMD, locales.ProjectCreateAgentsMD())
		})
	}
}
