package ui

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type createProjectState struct {
	open bool
	req  ops.ScaffoldRequest
	err  string
	// Bound select display labels kept in sync with req fields.
	starterLabel string
	dbLabel      string
	testLabel    string
	linterLabel  string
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
	req := ops.DefaultScaffoldRequest("laravel-php", pm)
	req.ParentDir = a.defaultCloneParent()
	st := &createProjectState{
		open: true,
		req:  req,
	}
	st.syncSelectLabels()
	a.createForm = st
}

func (st *createProjectState) syncSelectLabels() {
	st.starterLabel = laravelStarterLabel(st.req.StarterKit)
	st.dbLabel = laravelDBLabel(st.req.Database)
	st.testLabel = laravelTestLabel(st.req.TestRunner)
	st.linterLabel = nextLinterLabel(st.req.Linter)
}

func (st *createProjectState) selectFramework(id string) {
	name := st.req.Name
	parent := st.req.ParentDir
	pm := st.req.PackageManager
	st.req = ops.DefaultScaffoldRequest(id, pm)
	st.req.Name = name
	st.req.ParentDir = parent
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

func nextLinterLabel(v string) string {
	switch v {
	case "biome":
		return "Biome"
	case "none":
		return locales.ProjectCreateLinterNone()
	default:
		return "ESLint"
	}
}

func nextLinterValue(lbl string) string {
	switch lbl {
	case "Biome":
		return "biome"
	case "ESLint":
		return "eslint"
	default:
		return "none"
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
		st.selectFramework(fw.ID)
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
		after := func() {
			if a.AddProjects != nil {
				a.AddProjects([]string{target})
			}
			a.router.Push(projectPath(target))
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
		backdrop.Background(ui.RGBA(0, 0, 0, 0.25))
		panel.Width(620).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.18))
		ui.Column(c).Children(func() {
			// Header.
			ui.Column(c).Padding(18, 20, 12, 20).Gap(4).Children(func() {
				ui.Text(c, locales.ProjectCreateTitle()).FontSize(18).FontWeight(600)
				ui.Text(c, locales.ProjectCreateNote()).FontSize(12).TextColor(t.TextMuted)
			})
			ui.Box(c).FillWidth().Height(1).Background(pal.Divider)

			// Scrollable body.
			ui.Scroll(c.Key("project-create-scroll")).MaxHeight(460).Children(func() {
				ui.Column(c).Padding(14, 20, 16, 20).Gap(14).Children(func() {
					// 1. Framework grid (3 columns).
					ui.Column(c).Gap(6).Children(func() {
						ui.Text(c, locales.ProjectCreateFrameworkLabel()).FontSize(12).FontWeight(500)
						fws := ops.ScaffoldFrameworks()
						for rowStart := 0; rowStart < len(fws); rowStart += 3 {
							rowEnd := min(rowStart+3, len(fws))
							ui.Row(c).Gap(6).FillWidth().Children(func() {
								for _, item := range fws[rowStart:rowEnd] {
									selected := item.ID == fw.ID
									btn := ui.ButtonBase(c.Key("fw:"+item.ID)).
										Label(item.Name).Grow(1).MinWidth(0).Height(34).Padding(0, 10).
										Radius(8).BorderWidth(1).
										OnClick(func() { st.selectFramework(item.ID) })
									switch {
									case selected:
										btn.Background(pal.AccentSoft).BorderColor(Accent)
									case btn.Hovered():
										btn.Background(pal.Muted).BorderColor(pal.Line)
									default:
										btn.Background(pal.Subtle).BorderColor(pal.Line)
									}
									btn.Children(func() {
										ui.Row(c).Gap(7).AlignItems(ui.Center).FillWidth().Children(func() {
											iconOrLogo(c, "brand/"+item.Logo, 14, t.TextMuted)
											nameColor := t.Text
											if selected {
												nameColor = pal.AccentInk
											}
											clipped(c, item.Name).FontSize(12.5).FontWeight(500).TextColor(nameColor).Grow(1).MinWidth(0)
											if item.Beta {
												ui.Box(c).Padding(1, 5).Radius(4).Background(pal.Muted).Children(func() {
													ui.Text(c, locales.ProjectCreateBeta()).FontSize(10).FontWeight(500).TextColor(t.TextMuted).SingleLine()
												})
											}
										})
									})
								}
							})
						}
					})

					// 2. Project name & parent folder.
					ui.Row(c).Gap(10).FillWidth().AlignItems(ui.End).Children(func() {
						ui.Column(c).Width(200).Gap(4).Children(func() {
							ui.Text(c, locales.ProjectCreateNameLabel()).FontSize(12).FontWeight(500)
							prev := st.req.Name
							ui.TextInput(c.Key("project-create-name"), &st.req.Name).
								Placeholder(locales.ProjectCreateNamePlaceholder()).
								Height(controlHeight).FillWidth().AutoFocus().OnSubmit(submit)
							if st.req.Name != prev {
								st.err = ""
							}
						})
						ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
							ui.Text(c, locales.ProjectCreateParentLabel()).FontSize(12).FontWeight(500)
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								prev := st.req.ParentDir
								ui.TextInput(c.Key("project-create-parent"), &st.req.ParentDir).
									Grow(1).MinWidth(0).Height(controlHeight).OnSubmit(submit)
								if st.req.ParentDir != prev {
									st.err = ""
								}
								if a.PickPath != nil {
									ui.Button(c.Key("project-create-browse"), locales.PathAddBrowse()).Height(controlHeight).OnClick(func() {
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
						})
					})

					// 3. Framework-specific options.
					a.createFrameworkOptions(c, fw, st, pal)

					// 4. Prerequisite banners.
					if fw.IsLaravel {
						ui.Row(c).Gap(8).Padding(8, 10).Radius(8).AlignItems(ui.Start).
							Background(pal.InfoSoft).BorderWidth(1).BorderColor(pal.Line).Children(func() {
							ui.Icon(c, Icon("info")).Size(14, 14).TextColor(pal.InfoText).Margin(1, 0, 0, 0)
							ui.Text(c, locales.ProjectCreateLaravelCLINote()).FontSize(11.5).TextColor(t.TextMuted).Grow(1).MinWidth(0)
						})
					}

					if len(missing) > 0 {
						firstMissing := missing[0]
						canInstall := a.canInstallTool(firstMissing)
						ui.Row(c).Gap(10).Padding(10, 12).Radius(8).AlignItems(ui.Center).
							Background(pal.WarningSoft).BorderWidth(1).BorderColor(pal.Line).Children(func() {
							ui.Icon(c, Icon("triangle-alert")).Size(15, 15).TextColor(pal.WarningText)
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Text(c, locales.ProjectCreateMissingTitle()).FontSize(12.5).FontWeight(600).TextColor(pal.WarningText)
								ui.Text(c, locales.ProjectCreateMissingBody(strings.Join(missing, ", "))).FontSize(11.5).TextColor(t.TextMuted)
							})
							if canInstall {
								ui.Button(c.Key("project-create-install:"+firstMissing), locales.ProjectCreateInstallTool(setupTitle(firstMissing))).
									Height(26).OnClick(func() {
									st.open = false
									a.installTool(firstMissing)
								})
							}
						})
					}

					// 5. Command & destination preview.
					ui.Column(c).Gap(6).Padding(10, 12).Radius(8).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
						if previewCmd != "" {
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								ui.Icon(c, Icon("terminal")).Size(13, 13).TextColor(pal.TextFaint)
								clipped(c, previewCmd).Font(FontMono).FontSize(11.5).TextColor(t.Text).Grow(1).MinWidth(0)
							})
						}
						if destination != "" {
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								ui.Icon(c, Icon("folder-open")).Size(13, 13).TextColor(pal.TextFaint)
								clipped(c, locales.ProjectCreateDestination(tilde(destination, a.Home))).
									Font(FontMono).FontSize(11).TextColor(t.TextMuted).Grow(1).MinWidth(0)
							})
						}
					})

					if st.err != "" {
						ui.Text(c, st.err).FontSize(12).TextColor(pal.WarningText)
					}
				})
			})

			// Footer.
			ui.Box(c).FillWidth().Height(1).Background(pal.Divider)
			ui.Row(c).Padding(12, 20).Gap(8).AlignItems(ui.Center).Children(func() {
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

func (a *App) createFrameworkOptions(c *ui.Context, fw ops.ScaffoldFramework, st *createProjectState, pal Palette) {
	t := c.Theme()
	pmOptions := []string{"pnpm", "npm", "bun", "yarn"}

	switch fw.ID {
	case "laravel-php":
		ui.Column(c).Gap(8).Children(func() {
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
				ui.Column(c).Width(120).Gap(4).Children(func() {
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
			ui.Row(c).Gap(8).Padding(8, 10).Radius(8).AlignItems(ui.Center).
				Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
				iconOrLogo(c, "brand/"+fw.Logo, 14, t.TextMuted)
				ui.Text(c, locales.ProjectCreateLaravelRuntimeNote(fw.RuntimeNote)).FontSize(12).TextColor(t.TextMuted)
			})
		}

	case "nextjs":
		ui.Column(c).Gap(8).Children(func() {
			ui.Row(c).Gap(10).FillWidth().Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreatePackageManager()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("scaffold-pm"), &st.req.PackageManager, pmOptions).Label(locales.ProjectCreatePackageManager()).Height(controlHeight).FillWidth()
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateLinter()).FontSize(12).FontWeight(500)
					opts := []string{"ESLint", "Biome", locales.ProjectCreateLinterNone()}
					styledSelect(c.Key("nextjs-linter"), &st.linterLabel, opts).Label(locales.ProjectCreateLinter()).Height(controlHeight).FillWidth().OnChange(func() {
						st.req.Linter = nextLinterValue(st.linterLabel)
					})
				})
			})
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				ui.Checkbox(c.Key("nextjs-ts"), &st.req.TypeScript, locales.ProjectCreateTypeScript())
				ui.Checkbox(c.Key("nextjs-tw"), &st.req.Tailwind, locales.ProjectCreateTailwind())
				ui.Checkbox(c.Key("scaffold-git"), &st.req.GitInit, locales.ProjectCreateGitInit())
			})
		})

	case "nuxt":
		ui.Column(c).Gap(8).Children(func() {
			ui.Row(c).Gap(10).FillWidth().Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("nuxt-tpl"), &st.req.Template, []string{"minimal", "ui", "content"}).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreatePackageManager()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("scaffold-pm"), &st.req.PackageManager, pmOptions).Label(locales.ProjectCreatePackageManager()).Height(controlHeight).FillWidth()
				})
			})
			ui.Checkbox(c.Key("scaffold-git"), &st.req.GitInit, locales.ProjectCreateGitInit())
		})

	case "sveltekit":
		ui.Column(c).Gap(8).Children(func() {
			ui.Row(c).Gap(10).FillWidth().Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("svelte-tpl"), &st.req.Template, []string{"minimal", "demo"}).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreatePackageManager()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("scaffold-pm"), &st.req.PackageManager, pmOptions).Label(locales.ProjectCreatePackageManager()).Height(controlHeight).FillWidth()
				})
			})
			ui.Checkbox(c.Key("svelte-ts"), &st.req.TypeScript, locales.ProjectCreateTypeScript())
		})

	case "astro":
		ui.Column(c).Gap(8).Children(func() {
			ui.Row(c).Gap(10).FillWidth().Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("astro-tpl"), &st.req.Template, []string{"minimal", "blog", "starlight"}).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreatePackageManager()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("scaffold-pm"), &st.req.PackageManager, pmOptions).Label(locales.ProjectCreatePackageManager()).Height(controlHeight).FillWidth()
				})
			})
			ui.Checkbox(c.Key("scaffold-git"), &st.req.GitInit, locales.ProjectCreateGitInit())
		})

	case "tanstack-start":
		ui.Column(c).Gap(8).Children(func() {
			ui.Row(c).Gap(10).FillWidth().Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("tanstack-tpl"), &st.req.Template, []string{"starter", "blank"}).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateUIFramework()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("tanstack-ui"), &st.req.UIFramework, []string{"React", "Solid"}).Label(locales.ProjectCreateUIFramework()).Height(controlHeight).FillWidth()
				})
				ui.Column(c).Width(130).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreatePackageManager()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("scaffold-pm"), &st.req.PackageManager, pmOptions).Label(locales.ProjectCreatePackageManager()).Height(controlHeight).FillWidth()
				})
			})
			ui.Checkbox(c.Key("scaffold-git"), &st.req.GitInit, locales.ProjectCreateGitInit())
		})

	case "adonisjs":
		ui.Column(c).Gap(8).Children(func() {
			ui.Row(c).Gap(10).FillWidth().Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreateStarterKit()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("adonis-kit"), &st.req.StarterKit, []string{"react", "vue", "hypermedia", "api"}).Label(locales.ProjectCreateStarterKit()).Height(controlHeight).FillWidth()
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, locales.ProjectCreatePackageManager()).FontSize(12).FontWeight(500)
					styledSelect(c.Key("scaffold-pm"), &st.req.PackageManager, pmOptions).Label(locales.ProjectCreatePackageManager()).Height(controlHeight).FillWidth()
				})
			})
			ui.Checkbox(c.Key("scaffold-git"), &st.req.GitInit, locales.ProjectCreateGitInit())
		})

	case "vite":
		ui.Row(c).Gap(10).FillWidth().Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
				styledSelect(c.Key("vite-tpl"), &st.req.Template, []string{"react-ts", "vue-ts", "svelte-ts", "solid-ts", "vanilla-ts"}).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, locales.ProjectCreatePackageManager()).FontSize(12).FontWeight(500)
				styledSelect(c.Key("scaffold-pm"), &st.req.PackageManager, pmOptions).Label(locales.ProjectCreatePackageManager()).Height(controlHeight).FillWidth()
			})
		})

	case "hono":
		ui.Row(c).Gap(10).FillWidth().Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
				styledSelect(c.Key("hono-tpl"), &st.req.Template, []string{"nodejs", "bun", "cloudflare-workers"}).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, locales.ProjectCreatePackageManager()).FontSize(12).FontWeight(500)
				styledSelect(c.Key("scaffold-pm"), &st.req.PackageManager, pmOptions).Label(locales.ProjectCreatePackageManager()).Height(controlHeight).FillWidth()
			})
		})

	case "expo":
		ui.Row(c).Gap(10).FillWidth().Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, locales.ProjectCreateTemplate()).FontSize(12).FontWeight(500)
				styledSelect(c.Key("expo-tpl"), &st.req.Template, []string{"default", "blank-typescript", "tabs"}).Label(locales.ProjectCreateTemplate()).Height(controlHeight).FillWidth()
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, locales.ProjectCreatePackageManager()).FontSize(12).FontWeight(500)
				styledSelect(c.Key("scaffold-pm"), &st.req.PackageManager, pmOptions).Label(locales.ProjectCreatePackageManager()).Height(controlHeight).FillWidth()
			})
		})
	}
}
