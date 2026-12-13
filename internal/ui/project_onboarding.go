package ui

import (
	"path/filepath"
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type onboardingState struct {
	open            bool
	dir             string
	name            string
	scanning        bool
	project         projects.Project
	dep             ops.DependencyInstall
	hasDep          bool
	missingRuntimes int
	totalRuntimes   int
	installRuntimes bool
	createEnv       bool
	installDeps     bool
	err             string
}

func (a *App) openOnboarding(dir string) {
	clean := filepath.Clean(dir)
	st := &onboardingState{
		open:     true,
		dir:      clean,
		name:     filepath.Base(clean),
		scanning: true,
	}
	a.onboardingDlg = st

	apply := func(p projects.Project, dep ops.DependencyInstall, hasDep bool) {
		if a.onboardingDlg != st {
			return
		}
		st.scanning = false
		st.project = p
		st.dep = dep
		st.hasDep = hasDep
		statuses := projects.Resolve(p, a.Snapshot, a.nodeLines())
		st.totalRuntimes = len(statuses)
		st.missingRuntimes = 0
		for _, s := range statuses {
			if statusProblem(s) != "" {
				st.missingRuntimes++
			}
		}
		st.installRuntimes = st.missingRuntimes > 0
		st.createEnv = p.Env != nil && !p.Env.HasEnv && p.Env.ExampleFile != ""
		st.installDeps = hasDep
		hasEnvAction := st.createEnv || (p.Env != nil && p.Env.HasEnv && len(p.Env.EmptyKeys) > 0)
		if !st.installRuntimes && !hasEnvAction && !st.installDeps {
			st.open = false
			a.onboardingDlg = nil
		}
	}

	if a.ScanProjectForOnboarding != nil {
		a.ScanProjectForOnboarding(clean, apply)
		return
	}

	// Fallback for tests without a host scanner: inspect in-memory project state.
	proj, ok := a.projectByDir(clean)
	if !ok {
		proj = projects.Project{Dir: clean}
	}
	dep, hasDep := ops.DetectDependencyInstall(clean, nil)
	apply(proj, dep, hasDep)
}

func (a *App) onboardingDialogView(c *ui.Context) {
	st := a.onboardingDlg
	if st == nil || !st.open {
		return
	}
	// Wait until the preceding Clone operation dialog closes so two modals never stack.
	if a.op != nil && a.op.open {
		return
	}
	t := c.Theme()
	pal := Colors(t)

	hasEnv := st.project.Env != nil && st.project.Env.HasEnv
	exampleFile := ""
	var emptyKeys []string
	if st.project.Env != nil {
		exampleFile = st.project.Env.ExampleFile
		emptyKeys = st.project.Env.EmptyKeys
	}
	canCreateEnv := !hasEnv && exampleFile != ""

	selectedCount := 0
	if st.installRuntimes && st.missingRuntimes > 0 {
		selectedCount++
	}
	if st.createEnv && canCreateEnv {
		selectedCount++
	}
	if st.installDeps && st.hasDep {
		selectedCount++
	}
	canSubmit := !st.scanning && selectedCount > 0 && a.BuildPlan != nil

	submit := func() {
		if !canSubmit {
			return
		}
		var snapCopy *inventory.Snapshot
		if a.Snapshot != nil {
			s := *a.Snapshot
			snapCopy = &s
		}
		input := ops.ProjectInput{
			Project:  st.project,
			Snapshot: snapCopy,
			Releases: a.projectReleases(),
			Lines:    a.nodeLines(),
			Setup:    a.setupHere(),
			Title:    toolTitle,
			Detect:   a.DetectTool,
		}
		opts := ops.OnboardingOptions{
			InstallRuntimes: st.installRuntimes && st.missingRuntimes > 0,
			CreateEnv:       st.createEnv && canCreateEnv,
			InstallDeps:     st.installDeps && st.hasDep,
			DepsArgv:        slices.Clone(st.dep.Argv),
		}
		dir := st.dir
		name := st.name
		st.open = false
		a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
			return ops.BuildOnboardingPlan(input, env, opts)
		}, a.proposeThen(func() {
			a.notice = locales.OnboardingDoneToast(name)
			if a.ScanProjectForOnboarding != nil {
				a.ScanProjectForOnboarding(dir, func(projects.Project, ops.DependencyInstall, bool) {})
			}
		}))
	}

	_, height := c.Size()
	bodyMaxH := min(float32(440), max(float32(220), height-240))

	dialogBase(c.Key("onboarding-dialog"), &st.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 560)
		ui.Column(c).Children(func() {
			ui.Row(c).Padding(16, dialogPadX, 14, dialogPadX).Gap(12).AlignItems(ui.Center).FillWidth().
				BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, Icon("sparkles")).Size(16, 16).TextColor(pal.AccentInk)
						ui.Text(c, locales.OnboardingTitle()).FontSize(dialogTitlePx).FontWeight(600)
					})
					ui.Text(c, locales.OnboardingNote(st.name)).FontSize(12).TextColor(t.TextMuted)
					clipped(c, tilde(st.dir, a.Home)).Font(FontMono).FontSize(11.5).TextColor(pal.TextFaint)
				})
				dialogCloseButton(c, "onb-x", locales.OpClose(), func() { st.open = false })
			})

			if st.scanning {
				ui.Row(c).Gap(8).Margin(14, dialogPadX).Padding(16).Radius(10).Background(pal.Subtle).
					BorderWidth(1).BorderColor(pal.Line).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, Icon("refresh-cw")).Size(14, 14).TextColor(t.TextMuted)
					ui.Text(c, locales.OnboardingScanning()).FontSize(13).TextColor(t.TextMuted)
				})
			} else {
				ui.Scroll(c.Key("onboarding-steps-scroll")).MaxHeight(bodyMaxH).Children(func() {
					ui.Column(c).Gap(10).Padding(14, dialogPadX).Children(func() {
						// Step 1: Runtimes & tools
						ui.Column(c.Key("onb-step-runtimes")).Gap(6).Padding(12, 14).Radius(10).
							Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Checkbox(c.Key("onb-check-runtimes"), &st.installRuntimes, locales.OnboardingStepRuntimes()).
									Disabled(st.missingRuntimes == 0)
								ui.Box(c).Grow(1).MinWidth(0).Height(1)
								switch {
								case st.missingRuntimes > 0:
									chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.OnboardingRuntimesMissing(st.missingRuntimes))
								case st.totalRuntimes > 0:
									chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.OnboardingRuntimesReady())
								default:
									ui.Text(c, locales.OnboardingRuntimesNone()).FontSize(11.5).TextColor(t.TextMuted)
								}
							})
						})

						// Step 2: .env file from .env.example
						if canCreateEnv || hasEnv {
							ui.Column(c.Key("onb-step-env")).Gap(8).Padding(12, 14).Radius(10).
								Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
								ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
									if canCreateEnv {
										ui.Checkbox(c.Key("onb-check-env"), &st.createEnv, locales.OnboardingStepEnv(exampleFile))
										ui.Box(c).Grow(1).MinWidth(0).Height(1)
										aiTag(c, locales.OnboardingEnvNoOverwrite(), t.Background, t.TextMuted)
									} else {
										ui.Icon(c, Icon("file-text")).Size(14, 14).TextColor(pal.SuccessText)
										ui.Text(c, locales.OnboardingEnvExists()).FontSize(13).FontWeight(500)
										ui.Box(c).Grow(1).MinWidth(0).Height(1)
										if a.canOpenFile() {
											envPath := filepath.Join(st.dir, ".env")
											ui.Button(c.Key("onb-open-env"), locales.OnboardingEnvOpenBtn()).Height(26).OnClick(func() {
												a.openFile(c, envPath)
											})
										}
									}
								})
								if len(emptyKeys) > 0 {
									ui.Text(c, locales.OnboardingEnvEmptyKeys()).FontSize(11.5).TextColor(t.TextMuted)
									ui.Row(c).Gap(4).Wrap().Children(func() {
										shown := min(len(emptyKeys), 12)
										for i := range shown {
											aiTag(c, emptyKeys[i], t.Background, t.Text)
										}
										if len(emptyKeys) > shown {
											aiTag(c, "+"+strconv.Itoa(len(emptyKeys)-shown), t.Background, t.TextMuted)
										}
									})
								}
							})
						}

						// Step 3: Dependencies
						ui.Column(c.Key("onb-step-deps")).Gap(6).Padding(12, 14).Radius(10).
							Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Checkbox(c.Key("onb-check-deps"), &st.installDeps, locales.OnboardingStepDeps()).
									Disabled(!st.hasDep)
								ui.Box(c).Grow(1).MinWidth(0).Height(1)
								if st.hasDep {
									aiTag(c, ops.Command(st.dep.Argv), t.Background, t.Text)
								} else {
									ui.Text(c, locales.OnboardingDepsNotDetected()).FontSize(11.5).TextColor(t.TextMuted)
								}
							})
						})
					})
				})
			}

			if st.err != "" {
				ui.Text(c, st.err).FontSize(12).TextColor(pal.WarningText).Padding(0, dialogPadX, 8, dialogPadX)
			}

			ui.Row(c).Gap(actionButtonGap).Padding(12, dialogPadX).AlignItems(ui.Center).
				BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				if hasEnv && a.canOpenFile() {
					envPath := filepath.Join(st.dir, ".env")
					ui.Button(c.Key("onb-footer-open-env"), locales.OnboardingEnvOpenBtn()).Height(controlHeight).OnClick(func() {
						a.openFile(c, envPath)
					})
				}
				ui.Box(c).Grow(1).MinWidth(0).Height(1)
				ui.Button(c.Key("onb-skip"), locales.OnboardingSkip()).Height(controlHeight).OnClick(func() {
					st.open = false
				})
				ui.PrimaryButton(c.Key("onb-submit"), locales.OnboardingAction()).Height(controlHeight).
					Disabled(!canSubmit).OnClick(submit)
			})
		})
	})

	if !st.open {
		a.onboardingDlg = nil
	}
}
