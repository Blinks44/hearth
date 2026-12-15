package ui

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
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
	a.Notify()
}

func (a *App) selectScaffoldFramework(st *createProjectState, id string) {
	st.selectFramework(id)
	a.lastScaffoldFramework = id
	if strings.HasPrefix(id, "laravel-") {
		a.ensureLaravelCLIProbe(false)
	}
	a.Notify()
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
		a.Notify()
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

func (a *App) createProjectButton() {
	if a.BuildPlan == nil {
		return
	}
	ui.Button("").Key("create-project").Label(locales.ProjectCreateButton()).Style(s.Height(controlHeight)).OnClick(a.openCreateProjectDialog).Children(func() {
		ui.Icon(Icon("sparkles")).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
		ui.Text(locales.ProjectCreateButton()).Style(s.SingleLine(true))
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

func (a *App) createProjectDialog() {
	openSig := ui.NewSignal(a.createForm != nil && a.createForm.open)
	ui.Watch(a.readGeneral, func(_, _ uint64) {
		openSig.Set(a.createForm != nil && a.createForm.open)
	})

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		st := a.createForm
		if st == nil {
			return
		}
		ui.OnCleanup(func() {
			st.open = false
			if a.createForm == st {
				a.createForm = nil
			}
		})
		closeDlg := func() {
			st.open = false
			if a.createForm == st {
				a.createForm = nil
			}
			a.Notify()
		}

		if _, ok := ops.FindScaffoldFramework(st.req.FrameworkID); !ok {
			a.selectScaffoldFramework(st, ops.ScaffoldFrameworks()[0].ID)
		}

		curFW := func() ops.ScaffoldFramework {
			a.readGeneral()
			fw, ok := ops.FindScaffoldFramework(st.req.FrameworkID)
			if !ok {
				fw = ops.ScaffoldFrameworks()[0]
			}
			return fw
		}

		fwIDMemo := ui.NewMemo(func() string {
			return curFW().ID
		})

		nameSig := ui.NewSignal(st.req.Name)
		parentSig := ui.NewSignal(st.req.ParentDir)
		pmSig := ui.NewSignal(st.req.PackageManager)
		ui.Watch(a.readGeneral, func(_, _ uint64) {
			nameSig.Set(st.req.Name)
			parentSig.Set(st.req.ParentDir)
			pmSig.Set(st.req.PackageManager)
		})

		pmOptions := []string{"pnpm", "npm", "bun", "yarn"}

		submit := func() {
			fw := curFW()
			missing := a.missingScaffoldTools(fw, st.req)
			if len(missing) > 0 {
				st.err = locales.ProjectCreateMissingBody(strings.Join(missing, ", "))
				a.Notify()
				return
			}
			name := strings.TrimSpace(st.req.Name)
			if err := ops.ValidateScaffoldName(name); err != nil {
				st.err = err.Error()
				a.Notify()
				return
			}
			parent := ops.ExpandCloneParent(st.req.ParentDir, a.Home)
			if parent == "" || !filepath.IsAbs(parent) {
				st.err = locales.ProjectCreateErrParent()
				a.Notify()
				return
			}
			parent = filepath.Clean(parent)
			target := filepath.Join(parent, name)
			reqCopy := st.req
			reqCopy.Name = name
			reqCopy.ParentDir = parent
			st.err = ""
			closeDlg()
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
				a.Go(projectPath(canonical))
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
				a.Notify()
				return
			}
			argv, err := ops.ScaffoldInteractiveArgv(st.req)
			if err != nil {
				st.err = err.Error()
				a.Notify()
				return
			}
			st.err = ""
			closeDlg()
			a.RunScriptInTerminal(filepath.Clean(parent), argv, func(err error) {
				if err != nil {
					a.notice = err.Error()
					a.Notify()
				}
			})
		}

		canSubmit := func() bool {
			a.readGeneral()
			a.readSnap()
			fw := curFW()
			missing := a.missingScaffoldTools(fw, st.req)
			return strings.TrimSpace(nameSig.Get()) != "" && strings.TrimSpace(parentSig.Get()) != "" && len(missing) == 0
		}

		styleDialogPanel(backdrop, panel, 780)
		ui.Column().Children(func() {
			// Header.
			ui.Row().Style(s.Padding(16, dialogPadX, 14, dialogPadX), s.Gap(12), s.Align(s.Center), s.Width(s.Fill), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(locales.ProjectCreateTitle()).Style(s.FontSize(dialogTitlePx), s.FontWeight(600))
					ui.Text(locales.ProjectCreateNote()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
				dialogCloseButton("project-create-close", locales.SettingsClose(), closeDlg)
			})

			// Split body: framework rail on the left, configuration canvas on the right.
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Stretch)).Children(func() {
				// Left rail.
				ui.Column().Key("project-create-rail").Style(s.Width(220), s.NoShrink(true), s.Background(pal.Subtle), s.Padding(14, 10, 14, 12), s.Gap(2)).Children(func() {
					ui.Box().Style(s.Padding(0, 10, 6, 10)).Children(func() {
						ui.Text(strings.ToUpper(locales.ProjectCreateFrameworkLabel())).
							Style(s.FontSize(10), s.FontWeight(600), s.TextColor(pal.TextFaint))
					})
					for _, entry := range scaffoldRailEntries(st) {
						ent := entry
						selected := func() bool {
							fw := curFW()
							return (ent.isLaravel && fw.IsLaravel) || (!ent.isLaravel && fw.ID == ent.targetID)
						}
						btn := ui.ButtonBase().Key("fw-rail:"+ent.key).
							Label(ent.name).Style(
							s.Width(s.Fill), s.Height(36), s.Padding(0, 11), s.Radius(8),
							s.BorderWidth(1), s.BorderColor(s.Transparent),
							s.Background(s.Transparent),
							s.TextColor(s.Palette.TextMuted),
							s.Hover(s.Background(pal.SidebarHover), s.TextColor(s.Palette.Text)),
							s.When(selected,
								s.Background(pal.SidebarChosen),
								s.BorderColor(pal.ControlBorder),
								s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: pal.Shadow}),
								s.TextColor(s.Palette.Text),
								s.Hover(s.Background(pal.SidebarChosen)),
							),
							colorFade,
						).OnClick(func() {
							if ent.isLaravel {
								if curFW().IsLaravel {
									return
								}
								target := st.lastLaravelID
								if target == "" {
									target = "laravel-php"
								}
								a.selectScaffoldFramework(st, target)
								return
							}
							a.selectScaffoldFramework(st, ent.targetID)
						})
						btn.Children(func() {
							ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
								iconOrLogo("brand/"+ent.logo, 18, s.Palette.TextMuted)
								clipped(ent.name).Style(s.FontSize(13), s.FontWeight(500), s.When(selected, s.FontWeight(600)), s.Grow(1), s.MinWidth(0))
							})
						})
					}
				})

				ui.Box().Style(s.Width(1), s.NoShrink(true), s.Background(pal.Divider))

				// Right configuration pane.
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(464), s.Padding(20, 24, 18, 24), s.Gap(14)).Children(func() {
					// 1. Selected framework identity + optional Laravel runtime switcher.
					ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
						ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(12), s.Align(s.Center)).Children(func() {
							ui.DynamicOn(fwIDMemo.Get, func(fwID string) {
								fw, ok := ops.FindScaffoldFramework(fwID)
								if !ok {
									fw = ops.ScaffoldFrameworks()[0]
								}
								entityTile("brand/"+fw.Logo, 36)
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
									ui.Text(scaffoldHeroTitle(fw)).Style(s.FontSize(15), s.FontWeight(600))
									if sub := scaffoldHeroSubtitle(fw); sub != "" {
										subEl := clipped(sub).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
										if fw.IsLaravel {
											subEl.Tooltip(locales.ProjectCreateLaravelCLINote())
										}
									}
								})
							})
						})
						ui.Show(func() bool { return curFW().IsLaravel }, func() {
							a.laravelRuntimeSwitcher(st)
						})
					})

					// 2. Project name (+ Package Manager for JS frameworks) & full-width Parent folder.
					ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
						ui.Row().Style(s.Gap(12), s.Width(s.Fill), s.Align(s.End)).Children(func() {
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
								ui.Text(locales.ProjectCreateNameLabel()).Style(s.FontSize(12), s.FontWeight(500))
								ui.TextInput(nameSig).
									Placeholder(locales.ProjectCreateNamePlaceholder()).
									OnSubmit(submit).
									Key("project-create-name").
									Style(s.Height(controlHeight), s.Width(s.Fill)).
									AutoFocus().
									OnChange(func() {
										st.req.Name = nameSig.Peek()
										st.err = ""
										a.Notify()
									})
							})
							ui.Show(func() bool { return curFW().UsesJS }, func() {
								ui.Column().Style(s.Width(156), s.NoShrink(true), s.Gap(4)).Children(func() {
									ui.Text(locales.ProjectCreatePackageManager()).Style(s.FontSize(12), s.FontWeight(500))
									styledSelect(pmSig, pmOptions).
										Label(locales.ProjectCreatePackageManager()).Style(s.Height(controlHeight), s.Width(s.Fill)).
										OnChange(func() {
											st.req.PackageManager = pmSig.Peek()
											a.Notify()
										})
								})
							})
						})

						ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
							ui.Text(locales.ProjectCreateParentLabel()).Style(s.FontSize(12), s.FontWeight(500))
							ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
								ui.TextInput(parentSig).
									OnSubmit(submit).
									Key("project-create-parent").
									Style(s.Grow(1), s.MinWidth(0), s.Height(controlHeight)).
									OnChange(func() {
										st.req.ParentDir = parentSig.Peek()
										st.err = ""
										a.Notify()
									})
								if a.PickPath != nil {
									ui.Button(locales.SettingsBrowse()).Key("project-create-browse").
										Style(s.Height(controlHeight), s.NoShrink(true)).OnClick(func() {
										a.PickPath(locales.ProjectCreatePickParent(), true, func(path string, err error) {
											if err != nil {
												st.err = err.Error()
												a.Notify()
												return
											}
											if path != "" {
												st.req.ParentDir = path
												st.err = ""
												a.Notify()
											}
										})
									})
								}
							})
							destMemo := ui.NewMemo(func() string {
								parentExpanded := ops.ExpandCloneParent(parentSig.Get(), a.Home)
								nameClean := strings.TrimSpace(nameSig.Get())
								if parentExpanded != "" && nameClean != "" {
									return filepath.Join(parentExpanded, nameClean)
								}
								return ""
							})
							ui.Show(func() bool { return destMemo.Get() != "" }, func() {
								ui.Row().Style(s.Gap(5), s.Padding(2, 0, 0, 2), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
									ui.Text("→").Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint))
									clipped(func() string {
										return locales.ProjectCreateDestination(tilde(destMemo.Get(), a.Home))
									}).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0))
								})
							})
						})
					})

					// 3. Framework-specific options (remounted only when framework ID switches).
					ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(pal.Divider))
					ui.DynamicOn(fwIDMemo.Get, func(fwID string) {
						fw, ok := ops.FindScaffoldFramework(fwID)
						if !ok {
							fw = ops.ScaffoldFrameworks()[0]
						}
						a.createFrameworkOptions(fw, st)
					})

					// Anchor status & command preview cleanly to the bottom of the right canvas.
					ui.Spacer()

					ui.Dynamic(func() {
						a.readGeneral()
						a.readSnap()
						_ = nameSig.Get()
						_ = parentSig.Get()
						_ = pmSig.Get()

						fw := curFW()
						missing := a.missingScaffoldTools(fw, st.req)
						previewArgv, _ := ops.ScaffoldPreviewArgv(st.req)
						previewCmd := strings.Join(previewArgv, " ")

						ui.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
							if len(missing) > 0 {
								firstMissing := missing[0]
								canInstall := a.canInstallTool(firstMissing)
								missingCSV := strings.Join(missing, ", ")
								ui.Row().Style(s.Gap(8), s.Padding(7, 11), s.Radius(8), s.Align(s.Center), s.Width(s.Fill), s.Background(pal.WarningSoft), s.BorderWidth(1), s.BorderColor(pal.Line)).
									Tooltip(locales.ProjectCreateMissingBody(missingCSV)).Children(func() {
									ui.Icon(Icon("triangle-alert")).Style(s.Width(14), s.Height(14), s.TextColor(pal.WarningText), s.NoShrink(true))
									clipped(locales.ProjectCreateMissingShort(missingCSV)).
										Style(s.FontSize(12), s.FontWeight(600), s.TextColor(pal.WarningText), s.Grow(1), s.MinWidth(0))
									if canInstall {
										ui.Button(locales.ProjectCreateInstallTool(setupTitle(firstMissing))).Key("project-create-install:"+firstMissing).
											Style(s.Height(26), s.NoShrink(true)).OnClick(func() {
											closeDlg()
											a.installTool(firstMissing)
										})
									}
								})
							}

							if fw.IsLaravel && a.laravelCLI.HasUpdate() {
								cliStatus := a.laravelCLI
								bannerText := locales.ProjectCreateLaravelCLIUpdateBanner(cliStatus.Version, cliStatus.Latest)
								ui.Row().Style(s.Gap(8), s.Padding(7, 11), s.Radius(8), s.Align(s.Center), s.Width(s.Fill), s.Background(pal.InfoSoft), s.BorderWidth(1), s.BorderColor(pal.Line)).
									Tooltip(bannerText).Children(func() {
									ui.Icon(Icon("circle-arrow-up")).Style(s.Width(14), s.Height(14), s.TextColor(pal.InfoText), s.NoShrink(true))
									clipped(bannerText).
										Style(s.FontSize(12), s.FontWeight(600), s.TextColor(pal.InfoText), s.Grow(1), s.MinWidth(0))
									if a.BuildPlan != nil {
										ui.Button(locales.ProjectCreateLaravelCLIUpdateAction()).Key("project-create-update-laravel-cli").
											Style(s.Height(26), s.NoShrink(true)).OnClick(func() {
											closeDlg()
											runner := cmp.Or[run.Runner](a.Runner, run.Exec{})
											after := func() {
												a.laravelCLI.Version = cliStatus.Latest
												a.ensureLaravelCLIProbe(true)
												a.Notify()
											}
											a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
												return ops.UpdateLaravelCLIPlan(cliStatus, runner, env)
											}, a.proposeThen(after))
										})
									}
								})
							}

							if st.err != "" {
								ui.Text(st.err).Style(s.FontSize(12), s.TextColor(pal.DangerText))
							}

							if previewCmd != "" {
								ui.Row().Style(s.Gap(8), s.Padding(7, 11), s.Radius(8), s.Align(s.Center), s.Width(s.Fill), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Divider)).
									Tooltip(previewCmd).Children(func() {
									ui.Icon(Icon("terminal")).Style(s.Width(13), s.Height(13), s.TextColor(pal.TextFaint), s.NoShrink(true))
									clipped(previewCmd).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.MonoText), s.Grow(1), s.MinWidth(0))
								})
							}
						})
					})
				})
			})

			// Footer.
			ui.Row().Style(s.Padding(12, dialogPadX), s.Gap(actionButtonGap), s.Align(s.Center), s.Width(s.Fill), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				if a.RunScriptInTerminal != nil {
					ui.Button("").Key("project-create-terminal").Label(locales.ProjectCreateOpenTerminal()).Style(s.Height(controlHeight)).
						Disabled(func() bool { return strings.TrimSpace(parentSig.Get()) == "" }).OnClick(openInteractive).Children(func() {
						ui.Icon(Icon("square-terminal")).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
						ui.Text(locales.ProjectCreateOpenTerminal()).Style(s.SingleLine(true))
					})
				}
				ui.Spacer()
				ui.Button(locales.Cancel()).Key("project-create-cancel").Style(s.Height(controlHeight)).OnClick(closeDlg)
				ui.PrimaryButton(locales.ProjectCreateAction()).Key("project-create-submit").Style(s.Height(controlHeight)).
					Disabled(func() bool { return !canSubmit() }).OnClick(submit)
			})
		})
	})
}

func (a *App) laravelRuntimeSwitcher(st *createProjectState) {
	ui.Row().Key("laravel-runtime").Style(s.Padding(3, 3), s.Gap(2), s.Radius(8), s.NoShrink(true), s.Background(pal.Muted), s.BorderWidth(1), s.BorderColor(pal.Divider)).Children(func() {
		for _, item := range ops.ScaffoldFrameworks() {
			if !item.IsLaravel {
				continue
			}
			it := item
			rtName, rtLogo := laravelRuntimeLabel(it.ID)
			selected := func() bool {
				a.readGeneral()
				return st.req.FrameworkID == it.ID
			}
			pill := ui.ButtonBase().Key("fw:"+it.ID).Label(it.Name).
				Style(
					s.Height(26), s.Padding(0, 9), s.Radius(6),
					s.BorderWidth(1), s.BorderColor(s.Transparent),
					s.Background(s.Transparent),
					s.TextColor(s.Palette.TextMuted),
					s.Hover(s.Background(pal.SidebarHover), s.TextColor(s.Palette.Text)),
					s.When(selected,
						s.Background(pal.SidebarChosen),
						s.BorderColor(pal.ControlBorder),
						s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: pal.Shadow}),
						s.TextColor(s.Palette.Text),
						s.Hover(s.Background(pal.SidebarChosen)),
					),
					colorFade,
				).OnClick(func() { a.selectScaffoldFramework(st, it.ID) })
			pill.Children(func() {
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					iconOrLogo("brand/"+rtLogo, 13, s.Palette.TextMuted)
					ui.Text(rtName).Style(s.FontSize(12), s.FontWeight(500), s.SingleLine(true))
					if it.Beta {
						ui.Box().Style(s.Padding(1, 5), s.Radius(4), s.Background(pal.Divider)).Children(func() {
							ui.Text(locales.ProjectCreateBeta()).Style(s.FontSize(9.5), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						})
					}
				})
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

func (a *App) scaffoldAddOnChips(prefix, title string, selected *[]string, items []scaffoldAddOnItem) {
	ui.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
		ui.Text(title).Style(s.FontSize(12), s.FontWeight(500))
		ui.Row().Style(s.Gap(6), s.Wrap(true), s.Width(s.Fill)).Children(func() {
			for _, item := range items {
				id := item.id
				lbl := item.label
				active := func() bool {
					a.readGeneral()
					return slices.Contains(*selected, id)
				}
				ui.ButtonBase().Key("scaffold-addon:"+prefix+":"+id).Style(
					s.Height(26), s.Padding(0, 10), s.Radius(99), s.BorderWidth(1), s.Align(s.Center),
					s.Background(func() s.Color {
						if active() {
							return pal.AccentSoft
						}
						return pal.Subtle
					}),
					s.BorderColor(func() s.Color {
						if active() {
							return Accent.Alpha(0.35)
						}
						return pal.Line
					}),
					colorFade,
				).Label(lbl).OnClick(func() {
					toggleScaffoldAddOn(selected, id)
					a.Notify()
				}).Children(func() {
					ui.Text(lbl).Style(
						s.FontSize(11.5), s.FontWeight(500), s.SingleLine(true),
						s.TextColor(func() s.Color {
							if active() {
								return pal.AccentInk
							}
							return s.Palette.TextMuted
						}),
					)
				})
			}
		})
	})
}

func (a *App) createFrameworkOptions(fw ops.ScaffoldFramework, st *createProjectState) {
	boolCheck := func(ptr *bool, label, key string) {
		sig := ui.NewSignal(*ptr)
		ui.Checkbox(sig, label).Key(key).OnChange(func() {
			*ptr = sig.Peek()
			a.Notify()
		})
	}
	strSelect := func(ptr *string, opts []string, label string, after func(string)) {
		sig := ui.NewSignal(*ptr)
		styledSelect(sig, opts).Label(label).Style(s.Height(controlHeight), s.Width(s.Fill)).OnChange(func() {
			v := sig.Peek()
			*ptr = v
			if after != nil {
				after(v)
			}
			a.Notify()
		})
	}

	switch fw.ID {
	case "laravel-php":
		ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreateStarterKit()).Style(s.FontSize(12), s.FontWeight(500))
					opts := []string{locales.ProjectCreateStarterNone(), "React", "Vue", "Svelte", "Livewire"}
					strSelect(&st.starterLabel, opts, locales.ProjectCreateStarterKit(), func(v string) { st.req.StarterKit = laravelStarterValue(v) })
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreateDatabase()).Style(s.FontSize(12), s.FontWeight(500))
					opts := []string{"SQLite", "PostgreSQL", "MySQL", "MariaDB", "SQL Server"}
					strSelect(&st.dbLabel, opts, locales.ProjectCreateDatabase(), func(v string) { st.req.Database = laravelDBValue(v) })
				})
				ui.Column().Style(s.Width(120), s.NoShrink(true), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreateTesting()).Style(s.FontSize(12), s.FontWeight(500))
					opts := []string{"Pest", "PHPUnit"}
					strSelect(&st.testLabel, opts, locales.ProjectCreateTesting(), func(v string) { st.req.TestRunner = laravelTestValue(v) })
				})
			})
			ui.Show(func() bool {
				a.readGeneral()
				return st.req.StarterKit != ""
			}, func() {
				ui.Row().Style(s.Gap(16), s.Align(s.End), s.Wrap(true), s.Width(s.Fill)).Children(func() {
					ui.Column().Style(s.Width(170), s.NoShrink(true), s.Gap(4)).Children(func() {
						ui.Text(locales.ProjectCreateAuth()).Style(s.FontSize(12), s.FontWeight(500))
						opts := []string{locales.ProjectCreateAuthBuiltin(), "WorkOS", locales.ProjectCreateStarterNone()}
						strSelect(&st.authLabel, opts, locales.ProjectCreateAuth(), func(v string) { st.req.Auth = laravelAuthValue(v) })
					})
					ui.Row().Style(s.Gap(16), s.Padding(0, 0, 6, 0), s.Align(s.Center), s.Wrap(true)).Children(func() {
						boolCheck(&st.req.Teams, locales.ProjectCreateTeams(), "laravel-teams")
						ui.Show(func() bool {
							a.readGeneral()
							return st.req.StarterKit == "livewire"
						}, func() {
							boolCheck(&st.req.LivewireClass, locales.ProjectCreateLivewireClass(), "laravel-livewire-class")
						})
					})
				})
			})
			ui.Row().Style(s.Gap(16), s.Align(s.Center), s.Wrap(true)).Children(func() {
				boolCheck(&st.req.Boost, locales.ProjectCreateBoost(), "laravel-boost")
				boolCheck(&st.req.InstallNPM, locales.ProjectCreateInstallNPM(), "laravel-npm")
			})
		})

	case "laravel-go", "laravel-rust":
		if fw.RuntimeNote != "" {
			_, rtLogo := laravelRuntimeLabel(fw.ID)
			ui.Row().Style(s.Gap(9), s.Padding(10, 12), s.Radius(8), s.Align(s.Center), s.Width(s.Fill), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Divider)).Children(func() {
				iconOrLogo("brand/"+rtLogo, 15, s.Palette.TextMuted)
				ui.Text(locales.ProjectCreateLaravelRuntimeNote(fw.RuntimeNote)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0))
			})
		}

	case "nextjs":
		ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreatePreset()).Style(s.FontSize(12), s.FontWeight(500))
					opts := []string{locales.ProjectCreatePresetDefault(), locales.ProjectCreatePresetEmpty(), locales.ProjectCreatePresetAPI()}
					strSelect(&st.presetLabel, opts, locales.ProjectCreatePreset(), func(v string) { st.req.Preset = nextjsPresetValue(v) })
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreateLinter()).Style(s.FontSize(12), s.FontWeight(500))
					opts := []string{"ESLint", "Biome", locales.ProjectCreateLinterNone()}
					strSelect(&st.linterLabel, opts, locales.ProjectCreateLinter(), func(v string) { st.req.Linter = scaffoldLinterValue(v) })
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreateBuildTool()).Style(s.FontSize(12), s.FontWeight(500))
					opts := []string{"Turbopack", "Rspack"}
					strSelect(&st.buildToolLabel, opts, locales.ProjectCreateBuildTool(), func(v string) { st.req.BuildTool = scaffoldBuildToolValue(v) })
				})
			})
			ui.Row().Style(s.Gap(14), s.Align(s.Center), s.Wrap(true)).Children(func() {
				boolCheck(&st.req.TypeScript, locales.ProjectCreateTypeScript(), "nextjs-ts")
				boolCheck(&st.req.Tailwind, locales.ProjectCreateTailwind(), "nextjs-tw")
				boolCheck(&st.req.SrcDir, locales.ProjectCreateSrcDir(), "nextjs-src")
				boolCheck(&st.req.ReactCompiler, locales.ProjectCreateReactCompiler(), "nextjs-rc")
				boolCheck(&st.req.CacheComponents, locales.ProjectCreateCacheComponents(), "nextjs-cc")
				boolCheck(&st.req.AgentsMD, locales.ProjectCreateAgentsMD(), "nextjs-agents")
				boolCheck(&st.req.GitInit, locales.ProjectCreateGitInit(), "scaffold-git")
			})
		})

	case "nuxt":
		ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Gap(16), s.Align(s.End), s.Wrap(true), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(220), s.NoShrink(true), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreateTemplate()).Style(s.FontSize(12), s.FontWeight(500))
					strSelect(&st.req.Template, []string{"minimal", "ui", "content", "module"}, locales.ProjectCreateTemplate(), nil)
				})
				ui.Box().Style(s.Padding(0, 0, 6, 0)).Children(func() {
					boolCheck(&st.req.GitInit, locales.ProjectCreateGitInit(), "scaffold-git")
				})
			})
			a.scaffoldAddOnChips("nuxt", locales.ProjectCreateModules(), &st.req.AddOns, []scaffoldAddOnItem{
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
		tplSig := ui.NewSignal(st.req.Template)
		supportsTools := func() bool { return ops.RsbuildSupportsTools(tplSig.Get()) }
		supportsTS := func() bool { return strings.HasSuffix(tplSig.Get(), "-ts") }
		isReact := func() bool { return strings.HasPrefix(tplSig.Get(), "react-") }

		ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreateTemplate()).Style(s.FontSize(12), s.FontWeight(500))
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
					styledSelect(tplSig, tpls).Label(locales.ProjectCreateTemplate()).Style(s.Height(controlHeight), s.Width(s.Fill)).OnChange(func() {
						st.req.Template = tplSig.Peek()
						a.Notify()
					})
				})
				ui.Show(supportsTools, func() {
					ui.Column().Style(s.Width(180), s.NoShrink(true), s.Gap(4)).Children(func() {
						ui.Text(locales.ProjectCreateLinter()).Style(s.FontSize(12), s.FontWeight(500))
						opts := []string{locales.ProjectCreateLinterNone(), "Rslint", "Biome", "ESLint"}
						strSelect(&st.linterLabel, opts, locales.ProjectCreateLinter(), func(v string) { st.req.Linter = scaffoldLinterValue(v) })
					})
				})
			})
			ui.Row().Style(s.Gap(14), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Show(supportsTS, func() {
					boolCheck(&st.req.TypeScript, locales.ProjectCreateTypeScript(), "rsbuild-ts")
				})
				ui.Show(supportsTools, func() {
					boolCheck(&st.req.Tailwind, locales.ProjectCreateTailwind(), "rsbuild-tw")
					ui.Show(isReact, func() {
						boolCheck(&st.req.ReactCompiler, locales.ProjectCreateReactCompiler(), "rsbuild-rc")
					})
				})
				boolCheck(&st.req.GitInit, locales.ProjectCreateGitInit(), "scaffold-git")
			})
			ui.Show(supportsTools, func() {
				a.scaffoldAddOnChips("rsbuild", locales.ProjectCreateAddOns(), &st.req.AddOns, []scaffoldAddOnItem{
					{id: "prettier", label: "Prettier"},
					{id: "rstest", label: "Rstest"},
					{id: "storybook", label: "Storybook"},
				})
			})
		})

	case "sveltekit":
		ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreateTemplate()).Style(s.FontSize(12), s.FontWeight(500))
					strSelect(&st.req.Template, []string{"minimal", "demo", "library"}, locales.ProjectCreateTemplate(), nil)
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreateAdapter()).Style(s.FontSize(12), s.FontWeight(500))
					opts := []string{locales.ProjectCreateAdapterAuto(), "Node", "Bun", locales.ProjectCreateAdapterStatic(), "Vercel", "Cloudflare", "Netlify"}
					strSelect(&st.adapterLabel, opts, locales.ProjectCreateAdapter(), func(v string) { st.req.Adapter = scaffoldAdapterValue("sveltekit", v) })
				})
			})
			ui.Row().Style(s.Gap(16), s.Align(s.Center), s.Wrap(true)).Children(func() {
				boolCheck(&st.req.TypeScript, locales.ProjectCreateTypeScript(), "svelte-ts")
				boolCheck(&st.req.Tailwind, locales.ProjectCreateTailwind(), "svelte-tw")
			})
			a.scaffoldAddOnChips("sveltekit", locales.ProjectCreateAddOns(), &st.req.AddOns, []scaffoldAddOnItem{
				{id: "eslint", label: "ESLint"},
				{id: "prettier", label: "Prettier"},
				{id: "vitest", label: "Vitest"},
				{id: "playwright", label: "Playwright"},
				{id: "devtools", label: "DevTools"},
			})
		})

	case "astro":
		ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreateTemplate()).Style(s.FontSize(12), s.FontWeight(500))
					strSelect(&st.req.Template, []string{"minimal", "basics", "blog", "starlight"}, locales.ProjectCreateTemplate(), nil)
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreateUIFramework()).Style(s.FontSize(12), s.FontWeight(500))
					opts := []string{locales.ProjectCreateStarterNone(), "React", "Vue", "Svelte", "Solid", "Preact"}
					strSelect(&st.uiFWLabel, opts, locales.ProjectCreateUIFramework(), func(v string) { st.req.UIFramework = astroUIFrameworkValue(v) })
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreateAdapter()).Style(s.FontSize(12), s.FontWeight(500))
					opts := []string{locales.ProjectCreateAdapterStatic(), "Node", "Cloudflare", "Vercel", "Netlify"}
					strSelect(&st.adapterLabel, opts, locales.ProjectCreateAdapter(), func(v string) { st.req.Adapter = scaffoldAdapterValue("astro", v) })
				})
			})
			ui.Row().Style(s.Gap(16), s.Align(s.Center), s.Wrap(true)).Children(func() {
				boolCheck(&st.req.Tailwind, locales.ProjectCreateTailwind(), "astro-tw")
				boolCheck(&st.req.AgentsMD, locales.ProjectCreateAIFiles(), "astro-ai")
				boolCheck(&st.req.GitInit, locales.ProjectCreateGitInit(), "scaffold-git")
			})
			a.scaffoldAddOnChips("astro", locales.ProjectCreateAddOns(), &st.req.AddOns, []scaffoldAddOnItem{
				{id: "mdx", label: "MDX"},
				{id: "sitemap", label: "Sitemap"},
			})
		})

	case "tanstack-start":
		tplSig := ui.NewSignal(st.req.Template)

		ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreateTemplate()).Style(s.FontSize(12), s.FontWeight(500))
					styledSelect(tplSig, []string{"starter", "blank", "router-only"}).Label(locales.ProjectCreateTemplate()).Style(s.Height(controlHeight), s.Width(s.Fill)).OnChange(func() {
						st.req.Template = tplSig.Peek()
						a.Notify()
					})
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreateUIFramework()).Style(s.FontSize(12), s.FontWeight(500))
					strSelect(&st.req.UIFramework, []string{"React", "Solid"}, locales.ProjectCreateUIFramework(), nil)
				})
				ui.Column().Style(s.Width(130), s.NoShrink(true), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreateBuildTool()).Style(s.FontSize(12), s.FontWeight(500))
					strSelect(&st.buildToolLabel, []string{"Vite", "Rsbuild"}, locales.ProjectCreateBuildTool(), func(v string) { st.req.BuildTool = scaffoldBuildToolValue(v) })
				})
			})
			ui.Row().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreateLinter()).Style(s.FontSize(12), s.FontWeight(500))
					opts := []string{locales.ProjectCreateLinterNone(), "Biome", "ESLint"}
					strSelect(&st.linterLabel, opts, locales.ProjectCreateLinter(), func(v string) { st.req.Linter = scaffoldLinterValue(v) })
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreateDeployment()).Style(s.FontSize(12), s.FontWeight(500))
					opts := []string{locales.ProjectCreateStarterNone(), "Cloudflare", "Vercel", "Netlify", "Nitro", "Railway", "Render"}
					strSelect(&st.adapterLabel, opts, locales.ProjectCreateDeployment(), func(v string) { st.req.Adapter = scaffoldAdapterValue("tanstack-start", v) })
				})
			})
			ui.Row().Style(s.Gap(14), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Show(func() bool { return tplSig.Get() != "blank" }, func() {
					boolCheck(&st.req.IncludeExamples, locales.ProjectCreateExamples(), "tanstack-examples")
				})
				boolCheck(&st.req.TanStackIntent, locales.ProjectCreateTanStackIntent(), "tanstack-intent")
				boolCheck(&st.req.GitInit, locales.ProjectCreateGitInit(), "scaffold-git")
			})
			a.scaffoldAddOnChips("tanstack", locales.ProjectCreateAddOns(), &st.req.AddOns, []scaffoldAddOnItem{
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
		ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(240), s.Gap(4)).Children(func() {
				ui.Text(locales.ProjectCreateStarterKit()).Style(s.FontSize(12), s.FontWeight(500))
				strSelect(&st.req.StarterKit, []string{"react", "vue", "hypermedia", "api", "api-monorepo"}, locales.ProjectCreateStarterKit(), nil)
			})
			boolCheck(&st.req.GitInit, locales.ProjectCreateGitInit(), "scaffold-git")
		})

	case "vite":
		tplSig := ui.NewSignal(st.req.Template)
		isReact := func() bool {
			t := tplSig.Get()
			return t == "react-ts" || t == "react-compiler-ts"
		}

		ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(locales.ProjectCreateTemplate()).Style(s.FontSize(12), s.FontWeight(500))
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
					styledSelect(tplSig, tpls).Label(locales.ProjectCreateTemplate()).Style(s.Height(controlHeight), s.Width(s.Fill)).OnChange(func() {
						st.req.Template = tplSig.Peek()
						a.Notify()
					})
				})
				ui.Show(isReact, func() {
					ui.Column().Style(s.Width(160), s.NoShrink(true), s.Gap(4)).Children(func() {
						ui.Text(locales.ProjectCreateLinter()).Style(s.FontSize(12), s.FontWeight(500))
						strSelect(&st.linterLabel, []string{"Oxlint", "ESLint"}, locales.ProjectCreateLinter(), func(v string) { st.req.Linter = scaffoldLinterValue(v) })
					})
				})
			})
			ui.Row().Style(s.Gap(16), s.Align(s.Center), s.Wrap(true)).Children(func() {
				boolCheck(&st.req.TypeScript, locales.ProjectCreateTypeScript(), "vite-ts")
				boolCheck(&st.req.DevTools, locales.ProjectCreateDevTools(), "vite-devtools")
			})
		})

	case "hono":
		ui.Column().Style(s.Width(260), s.Gap(4)).Children(func() {
			ui.Text(locales.ProjectCreateTemplate()).Style(s.FontSize(12), s.FontWeight(500))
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
			strSelect(&st.req.Template, tpls, locales.ProjectCreateTemplate(), nil)
		})

	case "expo":
		ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(260), s.Gap(4)).Children(func() {
				ui.Text(locales.ProjectCreateTemplate()).Style(s.FontSize(12), s.FontWeight(500))
				strSelect(&st.req.Template, []string{"default", "blank-typescript", "blank", "tabs", "bare-minimum"}, locales.ProjectCreateTemplate(), nil)
			})
			boolCheck(&st.req.AgentsMD, locales.ProjectCreateAgentsMD(), "expo-agents")
		})
	}
}
