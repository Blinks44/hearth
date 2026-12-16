package ui

import (
	"path/filepath"
	"slices"
	"strconv"

	"github.com/egoist/mygo/style"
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
	a.Notify()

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
		a.Notify()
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

func (a *App) onboardingDialogView() {
	openSig := boundSignal(func() bool {
		a.readGeneral()
		a.readOps()
		// Wait until the preceding Clone operation dialog closes so two modals never stack.
		if a.op != nil && a.op.open {
			return false
		}
		return a.onboardingDlg != nil && a.onboardingDlg.open
	}, func(v bool) {
		if !v && a.onboardingDlg != nil && (a.op == nil || !a.op.open) {
			a.onboardingDlg.open = false
			a.onboardingDlg = nil
			a.Notify()
		}
	})

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		st := a.onboardingDlg
		if st == nil {
			return
		}
		closeDlg := func() {
			st.open = false
			if a.onboardingDlg == st {
				a.onboardingDlg = nil
			}
			a.Notify()
		}

		installRuntimesSig := boundSignal(func() bool {
			a.readGeneral()
			return st.installRuntimes
		}, func(v bool) {
			st.installRuntimes = v
			a.Notify()
		})
		createEnvSig := boundSignal(func() bool {
			a.readGeneral()
			return st.createEnv
		}, func(v bool) {
			st.createEnv = v
			a.Notify()
		})
		installDepsSig := boundSignal(func() bool {
			a.readGeneral()
			return st.installDeps
		}, func(v bool) {
			st.installDeps = v
			a.Notify()
		})

		envInfo := func() (hasEnv, canCreateEnv bool, exampleFile string, emptyKeys []string) {
			if st.project.Env != nil {
				hasEnv = st.project.Env.HasEnv
				exampleFile = st.project.Env.ExampleFile
				emptyKeys = st.project.Env.EmptyKeys
			}
			canCreateEnv = !hasEnv && exampleFile != ""
			return
		}

		canSubmit := func() bool {
			a.readGeneral()
			if st.scanning || a.BuildPlan == nil {
				return false
			}
			_, canCreateEnv, _, _ := envInfo()
			selectedCount := 0
			if installRuntimesSig.Get() && st.missingRuntimes > 0 {
				selectedCount++
			}
			if createEnvSig.Get() && canCreateEnv {
				selectedCount++
			}
			if installDepsSig.Get() && st.hasDep {
				selectedCount++
			}
			return selectedCount > 0
		}

		submit := func() {
			if !canSubmit() {
				return
			}
			_, canCreateEnv, _, _ := envInfo()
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
			closeDlg()
			a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
				return ops.BuildOnboardingPlan(input, env, opts)
			}, a.proposeThen(func() {
				a.notice = locales.OnboardingDoneToast(name)
				a.Notify()
				if a.ScanProjectForOnboarding != nil {
					a.ScanProjectForOnboarding(dir, func(projects.Project, ops.DependencyInstall, bool) {})
				}
			}))
		}

		winSize := ui.Current().Size()
		bodyMaxH := func() float32 {
			return min(float32(440), max(float32(220), winSize.Get().Height-240))
		}

		styleDialogPanel(backdrop, panel, 560)
		ui.Column().Children(func() {
			ui.Row().Style(style.Padding(16, dialogPadX, 14, dialogPadX), style.Gap(12), style.Align(style.Center), style.Width(style.Fill), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Icon(Icon("sparkles")).Style(style.Width(16), style.Height(16), style.TextColor(pal.AccentInk))
						ui.Text(locales.OnboardingTitle()).Style(style.FontSize(dialogTitlePx), style.FontWeight(600))
					})
					ui.Text(locales.OnboardingNote(st.name)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					clipped(tilde(st.dir, a.Home)).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.TextFaint))
				})
				dialogCloseButton("onb-x", locales.OpClose(), closeDlg)
			})

			ui.Show(func() bool {
				a.readGeneral()
				return st.scanning
			}, func() {
				ui.Row().Style(style.Gap(8), style.Margin(14, dialogPadX), style.Padding(16), style.Radius(10), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line), style.Align(style.Center)).Children(func() {
					spinIcon("refresh-cw", 14, style.Palette.TextMuted, true)
					ui.Text(locales.OnboardingScanning()).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
				})
			}, func() {
				hasEnv, canCreateEnv, exampleFile, emptyKeys := envInfo()
				ui.ScrollView().Key("onboarding-steps-scroll").Style(style.MaxHeight(bodyMaxH)).Children(func() {
					ui.Column().Style(style.Gap(10), style.Padding(14, dialogPadX)).Children(func() {
						// Step 1: Runtimes & tools
						ui.Column().Key("onb-step-runtimes").Style(style.Gap(6), style.Padding(12, 14), style.Radius(10), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
							ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
								ui.Checkbox(installRuntimesSig, locales.OnboardingStepRuntimes()).Key("onb-check-runtimes").
									Disabled(st.missingRuntimes == 0)
								ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
								switch {
								case st.missingRuntimes > 0:
									chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.OnboardingRuntimesMissing(st.missingRuntimes))
								case st.totalRuntimes > 0:
									chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.OnboardingRuntimesReady())
								default:
									ui.Text(locales.OnboardingRuntimesNone()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
								}
							})
						})

						// Step 2: .env file from .env.example
						if canCreateEnv || hasEnv {
							ui.Column().Key("onb-step-env").Style(style.Gap(8), style.Padding(12, 14), style.Radius(10), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
								ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
									if canCreateEnv {
										ui.Checkbox(createEnvSig, locales.OnboardingStepEnv(exampleFile)).Key("onb-check-env")
										ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
										aiTag(locales.OnboardingEnvNoOverwrite(), style.Palette.Background, style.Palette.TextMuted)
									} else {
										ui.Icon(Icon("file-text")).Style(style.Width(14), style.Height(14), style.TextColor(pal.SuccessText))
										ui.Text(locales.OnboardingEnvExists()).Style(style.FontSize(13), style.FontWeight(500))
										ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
										if a.canOpenFile() {
											envPath := filepath.Join(st.dir, ".env")
											ui.Button(locales.OnboardingEnvOpenBtn()).Key("onb-open-env").Style(style.Height(26)).OnClick(func() {
												a.openFile(envPath)
											})
										}
									}
								})
								if len(emptyKeys) > 0 {
									ui.Text(locales.OnboardingEnvEmptyKeys()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
									ui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
										shown := min(len(emptyKeys), 12)
										for i := range shown {
											aiTag(emptyKeys[i], style.Palette.Background, style.Palette.Text)
										}
										if len(emptyKeys) > shown {
											aiTag("+"+strconv.Itoa(len(emptyKeys)-shown), style.Palette.Background, style.Palette.TextMuted)
										}
									})
								}
							})
						}

						// Step 3: Dependencies
						ui.Column().Key("onb-step-deps").Style(style.Gap(6), style.Padding(12, 14), style.Radius(10), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
							ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
								ui.Checkbox(installDepsSig, locales.OnboardingStepDeps()).Key("onb-check-deps").
									Disabled(!st.hasDep)
								ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
								if st.hasDep {
									aiTag(ops.Command(st.dep.Argv), style.Palette.Background, style.Palette.Text)
								} else {
									ui.Text(locales.OnboardingDepsNotDetected()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
								}
							})
						})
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
				}).Style(style.FontSize(12), style.TextColor(pal.WarningText), style.Padding(0, dialogPadX, 8, dialogPadX))
			})

			ui.Row().Style(style.Gap(actionButtonGap), style.Padding(12, dialogPadX), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Show(func() bool {
					a.readGeneral()
					hasEnv, _, _, _ := envInfo()
					return hasEnv && a.canOpenFile()
				}, func() {
					envPath := filepath.Join(st.dir, ".env")
					ui.Button(locales.OnboardingEnvOpenBtn()).Key("onb-footer-open-env").Style(style.Height(controlHeight)).OnClick(func() {
						a.openFile(envPath)
					})
				})
				ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
				ui.Button(locales.OnboardingSkip()).Key("onb-skip").Style(style.Height(controlHeight)).OnClick(closeDlg)
				ui.PrimaryButton(locales.OnboardingAction()).Key("onb-submit").Style(style.Height(controlHeight)).
					Disabled(func() bool { return !canSubmit() }).OnClick(submit)
			})
		})
	})
}
