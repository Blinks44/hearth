package ui

import (
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type cloneProjectState struct {
	open         bool
	repoURL      string
	lastURL      string
	parent       string
	folder       string
	autoFolder   string
	folderEdited bool
	err          string
}

func (a *App) openCloneDialog() {
	a.cloneForm = &cloneProjectState{
		open:   true,
		parent: a.defaultCloneParent(),
	}
	a.Notify()
}

func (a *App) openCloneDialogWithURL(repoURL string) {
	a.cloneForm = &cloneProjectState{
		open:    true,
		repoURL: strings.TrimSpace(repoURL),
		parent:  a.defaultCloneParent(),
	}
	a.Notify()
}

func (a *App) defaultCloneParent() string {
	counts := map[string]int{}
	best, bestN := "", 0
	for _, p := range a.Projects {
		if p.Dir == "" {
			continue
		}
		dir := filepath.Dir(p.Dir)
		if dir == "" || dir == "." || dir == p.Dir {
			continue
		}
		counts[dir]++
		if counts[dir] > bestN || (counts[dir] == bestN && dir < best) {
			best, bestN = dir, counts[dir]
		}
	}
	if best != "" {
		return best
	}
	return a.Home
}

// realGitPath returns the path to a real (non-stub) Git executable from the
// latest snapshot, or ("", false) when Git is missing or only the macOS stub.
func (a *App) realGitPath() (string, bool) {
	if a.Snapshot == nil {
		return "", false
	}
	st, ok := a.Snapshot.Tool("git")
	if !ok {
		return "", false
	}
	if active := inventory.TerminalCopy(st.Installations); active >= 0 && !st.Installations[active].Stub {
		return st.Installations[active].Path, true
	}
	for _, in := range st.Installations {
		if !in.Stub && in.Path != "" {
			return in.Path, true
		}
	}
	return "", false
}

func (a *App) cloneProjectButton() {
	if a.BuildPlan == nil {
		return
	}
	ui.Button("").Key("clone-project").Label(locales.GitCloneButton()).Style(s.Height(controlHeight)).OnClick(a.openCloneDialog).Children(func() {
		ui.Icon(Icon("git-branch")).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
		ui.Text(locales.GitCloneButton()).Style(s.SingleLine(true))
	})
}

func (a *App) cloneDialog() {
	openSig := boundSignal(func() bool {
		a.readGeneral()
		return a.cloneForm != nil && a.cloneForm.open
	}, func(v bool) {
		if !v && a.cloneForm != nil {
			a.cloneForm.open = false
			a.cloneForm = nil
			a.Notify()
		}
	})

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		st := a.cloneForm
		if st == nil {
			return
		}
		closeDlg := func() {
			st.open = false
			if a.cloneForm == st {
				a.cloneForm = nil
			}
			a.Notify()
		}

		repoURLSig := boundSignal(func() string {
			a.readGeneral()
			return st.repoURL
		}, func(v string) {
			st.repoURL = v
			a.Notify()
		})
		parentSig := boundSignal(func() string {
			a.readGeneral()
			return st.parent
		}, func(v string) {
			st.parent = v
			st.err = ""
			a.Notify()
		})
		folderSig := boundSignal(func() string {
			a.readGeneral()
			return st.folder
		}, func(v string) {
			st.folder = v
			st.err = ""
			st.folderEdited = strings.TrimSpace(v) != "" && v != st.autoFolder
			a.Notify()
		})

		// Auto-derive the folder name from the repository URL while the user has
		// not manually overridden it.
		ui.Watch(func() string {
			a.readGeneral()
			return repoURLSig.Get()
		}, func(curURL, _ string) {
			if curURL != st.repoURL {
				st.repoURL = curURL
			}
			if st.repoURL == st.lastURL {
				return
			}
			st.lastURL = st.repoURL
			st.err = ""
			if _, name, err := ops.ParseGitCloneURL(st.repoURL); err == nil {
				if !st.folderEdited || strings.TrimSpace(st.folder) == "" || st.folder == st.autoFolder {
					st.folder = name
					st.autoFolder = name
					st.folderEdited = false
				}
			} else if !st.folderEdited && st.folder == st.autoFolder {
				st.folder = ""
				st.autoFolder = ""
			}
			if folderSig.Peek() != st.folder {
				folderSig.Set(st.folder)
			}
		})

		gitInfo := func() (string, bool, bool) {
			a.readSnap()
			gitPath, hasGit := a.realGitPath()
			canInstallGit := !hasGit && a.canInstallTool("git")
			return gitPath, hasGit, canInstallGit
		}

		submit := func() {
			gitPath, hasGit, canInstallGit := gitInfo()
			if !hasGit && !canInstallGit {
				st.err = locales.GitCloneNoGitUnavailable()
				a.Notify()
				return
			}
			cloneURL, defaultName, err := ops.ParseGitCloneURL(st.repoURL)
			if err != nil {
				st.err = err.Error()
				a.Notify()
				return
			}
			folder := strings.TrimSpace(st.folder)
			if folder == "" {
				folder = defaultName
			}
			if err := ops.ValidateCloneFolderName(folder); err != nil {
				st.err = err.Error()
				a.Notify()
				return
			}
			parent := ops.ExpandCloneParent(st.parent, a.Home)
			if parent == "" || !filepath.IsAbs(parent) {
				st.err = locales.GitCloneErrParent()
				a.Notify()
				return
			}
			parent = filepath.Clean(parent)
			target := filepath.Join(parent, folder)
			st.err = ""
			closeDlg()
			if a.BuildPlan == nil {
				return
			}
			after := func() {
				canonical := store.CanonicalProjectPath(target)
				if a.AddProjects != nil {
					a.AddProjects([]string{canonical})
				}
				a.Go(projectPath(canonical))
				a.openOnboarding(canonical)
			}
			if hasGit {
				a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
					return ops.GitClonePlan(gitPath, cloneURL, parent, folder, env)
				}, a.proposeThen(after))
				return
			}
			setup := a.installSetup("git")
			a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
				installPlan, _, err := ops.SetupPlan(setup, env)
				if err != nil {
					return ops.Plan{}, err
				}
				return ops.GitCloneWithInstallPlan(installPlan, cloneURL, parent, folder, env)
			}, a.proposeThen(after))
		}

		canSubmit := func() bool {
			a.readGeneral()
			_, hasGit, canInstallGit := gitInfo()
			return strings.TrimSpace(repoURLSig.Get()) != "" && strings.TrimSpace(parentSig.Get()) != "" && (hasGit || canInstallGit)
		}

		styleDialogPanel(backdrop, panel, 520)
		ui.Column().Children(func() {
			dialogHeader(locales.GitCloneTitle(), locales.GitCloneNote(), "git-clone-x", closeDlg)

			ui.Column().Style(s.Padding(16, dialogPadX), s.Gap(12)).Children(func() {
				ui.Show(func() bool {
					_, hasGit, _ := gitInfo()
					return !hasGit
				}, func() {
					ui.Row().Style(s.Gap(10), s.Padding(10, 12), s.Radius(8), s.Align(s.Start), s.Background(pal.WarningSoft), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
						ui.Icon(Icon("triangle-alert")).Style(s.Width(15), s.Height(15), s.TextColor(pal.WarningText), s.Margin(1, 0, 0, 0))
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							ui.Text(locales.GitCloneNoGitTitle()).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(pal.WarningText))
							ui.Text(func() string {
								_, _, canInstallGit := gitInfo()
								if !canInstallGit {
									return locales.GitCloneNoGitUnavailable()
								}
								return locales.GitCloneNoGitText()
							}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						})
					})
				})

				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.Text(locales.GitCloneUrlLabel()).Style(s.FontSize(12), s.FontWeight(500))
					ui.TextInput(repoURLSig).
						Placeholder(locales.GitCloneUrlPlaceholder()).
						OnSubmit(submit).
						Key("git-clone-url").
						Style(s.Height(controlHeight), s.Width(s.Fill)).
						AutoFocus()
				})

				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.Text(locales.GitCloneParentLabel()).Style(s.FontSize(12), s.FontWeight(500))
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.TextInput(parentSig).
							OnSubmit(submit).
							Key("git-clone-parent").
							Style(s.Grow(1), s.Height(controlHeight))
						if a.PickPath != nil {
							ui.Button(locales.PathAddBrowse()).Key("git-clone-browse").Style(s.Height(controlHeight)).OnClick(func() {
								a.PickPath(locales.GitClonePickParent(), true, func(path string, err error) {
									if err != nil {
										st.err = err.Error()
										a.Notify()
										return
									}
									if path != "" {
										st.parent = path
										st.err = ""
										a.Notify()
									}
								})
							})
						}
					})
				})

				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.Text(locales.GitCloneFolderLabel()).Style(s.FontSize(12), s.FontWeight(500))
					ui.TextInput(folderSig).
						OnSubmit(submit).
						Key("git-clone-folder").
						Style(s.Height(controlHeight), s.Width(s.Fill))
				})

				destMemo := ui.NewMemo(func() string {
					a.readGeneral()
					parentExpanded := ops.ExpandCloneParent(parentSig.Get(), a.Home)
					folderClean := strings.TrimSpace(folderSig.Get())
					if parentExpanded != "" && folderClean != "" {
						return filepath.Join(parentExpanded, folderClean)
					}
					return ""
				})
				ui.Show(func() bool { return destMemo.Get() != "" }, func() {
					ui.Row().Style(s.Gap(6), s.Padding(8, 10), s.Radius(8), s.Background(pal.Subtle), s.Align(s.Center)).Children(func() {
						ui.Icon(Icon("folder-git-2")).Style(s.Width(14), s.Height(14), s.TextColor(pal.TextFaint))
						clipped(func() string {
							return locales.GitCloneDestination(tilde(destMemo.Get(), a.Home))
						}).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0))
					})
				})

				ui.Show(func() bool {
					a.readGeneral()
					return st.err != ""
				}, func() {
					ui.Text(func() string {
						a.readGeneral()
						return st.err
					}).Style(s.FontSize(12), s.TextColor(pal.WarningText))
				})
			})

			dialogFooter(func() {
				ui.Button(locales.Cancel()).Style(s.Height(controlHeight)).OnClick(closeDlg)
				ui.PrimaryButton(func() string {
					_, hasGit, canInstallGit := gitInfo()
					if !hasGit && canInstallGit {
						return locales.GitCloneInstallAction()
					}
					return locales.GitCloneAction()
				}).Key("git-clone-submit").Style(s.Height(controlHeight)).
					Disabled(func() bool { return !canSubmit() }).OnClick(submit)
			})
		})
	})
}
