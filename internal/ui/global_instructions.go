package ui

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type globalInstructionPreview struct {
	agent                     string
	open, create, loading     bool
	text, shared, native, err string
	files                     inventory.GlobalInstructions
}

func globalInstructionState(state string) string {
	switch state {
	case "shared":
		return locales.GlobalInstructionsShared()
	case "native":
		return locales.GlobalInstructionsReady()
	case "override":
		return locales.GlobalInstructionsOverride()
	case "linked":
		return locales.GlobalInstructionsLinked()
	case "same":
		return locales.GlobalInstructionsSame()
	case "different":
		return locales.InstructionsDifferent()
	case "unreadable":
		return locales.InstructionsUnreadable()
	case "empty":
		return locales.GlobalInstructionsEmpty()
	default:
		return locales.InstructionsMissing()
	}
}

func (a *App) globalInstructionsCard(agentID string, in *inventory.GlobalInstructions) {
	if in == nil {
		return
	}
	name := agentTitle(agentID)
	listFrame(func() {
		ui.Row().Style(style.Gap(8), style.Padding(12, 14, 10, 14), style.Align(style.Center)).Children(func() {
			ui.Text(locales.GlobalInstructionsTitle()).Style(style.FontSize(14), style.FontWeight(600), style.Grow(1), style.SingleLine(true))
			switch in.State {
			case "linked":
				chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.GlobalInstructionsChipLinked())
			case "native", "same":
				chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.GlobalInstructionsChipReady())
			case "shared":
				chip(Accent, pal.AccentSoft, pal.AccentInk, locales.GlobalInstructionsChipShared())
			case "missing":
				chip(pal.TextFaint, pal.Muted, style.Palette.TextMuted, locales.GlobalInstructionsChipMissing())
			default:
				chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.GlobalInstructionsChipCheck())
			}
		})
		// One sentence says what the state means and what to do.
		lead := globalInstructionState(in.State)
		switch in.State {
		case "linked":
			if in.Native.Link {
				lead = locales.GlobalInstructionsLinkedLead(name)
			} else {
				lead = locales.GlobalInstructionsImportedLead(name)
			}
		case "shared":
			lead = locales.GlobalInstructionsLead(name)
		}
		ui.Text(lead).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.Padding(0, 14, 12, 14))
		for i, row := range []struct {
			label string
			f     inventory.InstructionFile
		}{
			{locales.GlobalInstructionsSharedFile(), in.Shared},
			{locales.GlobalInstructionsAgentFile(), in.Native},
			{locales.GlobalInstructionsOverrideFile(), in.Override},
		} {
			if i == 2 && (row.f.Path == "" || (!row.f.Exists && row.f.Err == "")) {
				continue
			}
			status := locales.GlobalInstructionsNotFound()
			switch {
			case row.f.Err != "":
				status = locales.InstructionsUnreadable()
			case i == 1 && in.State == "linked":
				if row.f.Link {
					status = locales.GlobalInstructionsLinkFile()
				} else {
					status = locales.GlobalInstructionsImportedFile()
				}
			case in.Active != "" && row.f.Path == in.Active:
				status = locales.GlobalInstructionsActive(name)
			case row.f.Exists && row.f.Empty:
				status = locales.GlobalInstructionsEmptyFile()
			case row.f.Exists:
				status = locales.GlobalInstructionsFound()
			}
			ui.Row().Key(row.label).Style(style.Gap(10), style.Padding(8, 12, 8, 14), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(row.label).Style(style.FontSize(12.5), style.Width(136), style.NoShrink(true), style.SingleLine(true))
				clipped(tilde(row.f.Path, a.Home)).Style(style.Font(FontMono), style.FontSize(12), style.Grow(1))
				color := pal.TextFaint
				if in.Active != "" && row.f.Path == in.Active {
					color = style.Palette.TextMuted
				}
				ui.Text(status).Style(style.FontSize(11.5), style.TextColor(color), style.SingleLine(true))
				if row.f.Exists && a.canOpenFile() {
					path := row.f.Path
					iconButton("external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(path) })
				} else {
					ui.Box().Style(style.Width(24), style.Height(24), style.NoShrink(true))
				}
			})
		}
		// A linked file is the shared one: comparing it with itself says nothing.
		compare := in.Shared.Exists && in.Native.Exists && in.State != "unreadable" && in.State != "linked"
		if in.State != "shared" && in.State != "missing" && !compare {
			return
		}
		ui.Row().Style(style.Gap(8), style.Padding(10, 14, 12, 14), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			switch in.State {
			case "shared":
				ui.PrimaryButton(locales.GlobalInstructionsConnect()).Key("global-connect:" + agentID).Style(style.Height(controlHeight)).Disabled(a.BuildPlan == nil).OnClick(func() { a.globalInstructionPlan(agentID, "link", "") })
			case "missing":
				ui.Button(locales.GlobalInstructionsCreate()).Key("global-create:" + agentID).Style(style.Height(controlHeight)).Disabled(a.BuildPlan == nil).OnClick(func() { a.previewGlobalInstructions(agentID, true) })
			}
			if compare {
				ui.Button(locales.GlobalInstructionsCompare()).Key("global-compare:" + agentID).Style(style.Height(controlHeight)).Disabled(a.BuildPlan == nil).OnClick(func() { a.previewGlobalInstructions(agentID, false) })
			}
		})
	})
}

func (a *App) globalInstructionPlan(agentID, mode, text string) {
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.GlobalInstructionPlan(agentID, agentTitle(agentID), env, mode, text)
	}, a.proposeOrSay)
}

func (a *App) previewGlobalInstructions(agentID string, create bool) {
	p := &globalInstructionPreview{agent: agentID, open: true, create: create, loading: true}
	a.globalInstructions = p
	a.NotifyAI()
	var files inventory.GlobalInstructions
	var shared, native string
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		var ok bool
		files, ok = ai.AgentInstructions(agentID, env)
		if !ok {
			return ops.Plan{}, errors.New(locales.GlobalInstructionsChanged())
		}
		var err error
		if !create {
			shared, err = ai.InstructionText(files.Shared.Path)
			if err == nil {
				native, err = ai.InstructionText(files.Native.Path)
			}
			// The shared diff widget computes a line LCS on the UI thread.
			// Keep this preview within the same bounds as operation plans.
			if err == nil && (len(shared) > 32*1024 || len(native) > 32*1024 || strings.Count(shared, "\n") > 500 || strings.Count(native, "\n") > 500) {
				err = errors.New(locales.GlobalInstructionsTextLimit())
			}
		}
		return ops.Plan{}, err
	}, func(_ ops.Plan, err error) {
		if a.globalInstructions != p {
			return
		}
		p.loading = false
		p.files, p.shared, p.native = files, shared, native
		if err != nil {
			p.err = err.Error()
		}
		if create {
			p.text = locales.GlobalInstructionsTemplate()
		}
		a.NotifyAI()
	})
}

func (a *App) globalInstructionsDialog() {
	openSig := ui.NewSignal(a.globalInstructions != nil && a.globalInstructions.open)
	ui.Watch(a.readAI, func(_, _ uint64) {
		openSig.Set(a.globalInstructions != nil && a.globalInstructions.open)
	})
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		p := a.globalInstructions
		if p == nil {
			return
		}
		ui.OnCleanup(func() { p.open = false })
		closeDlg := func() {
			p.open = false
			a.NotifyAI()
		}
		textSig := ui.NewSignal(p.text)
		ui.Watch(a.readAI, func(_, _ uint64) { textSig.Set(p.text) })
		phase := ui.NewMemo(func() string {
			a.readAI()
			switch {
			case p.loading:
				return "loading"
			case p.err != "":
				return "err:" + p.err
			case p.create:
				return "create"
			default:
				return "compare"
			}
		})
		name := agentTitle(p.agent)
		styleDialogPanel(backdrop, panel, 640)
		ui.Column().Children(func() {
			dialogHeader(locales.GlobalInstructionsTitle(), "", "global-instructions-x", closeDlg)
			ui.Column().Style(style.Padding(16, dialogPadX), style.Gap(10)).Children(func() {
				ui.DynamicOn(phase.Get, func(ph string) {
					switch {
					case ph == "loading":
						ui.Text(locales.Loading()).Style(style.FontSize(12))
					case strings.HasPrefix(ph, "err:"):
						ui.Text(p.err).Style(style.FontSize(12))
					case ph == "create":
						ui.Text(locales.GlobalInstructionsCreateWhy(filepath.Base(p.files.Native.Path), name)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
						ui.Text(tilde(p.files.Native.Path, a.Home)).Style(style.Font(FontMono), style.FontSize(12))
						ui.TextArea(textSig).Key("global-instructions-text").Style(style.Height(240), style.Font(FontMono)).Label(locales.GlobalInstructionsTitle()).
							OnChange(func() { p.text = textSig.Peek(); a.NotifyAI() })
					default:
						ui.Text(locales.GlobalInstructionsCompareWhy(name)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
						ui.ScrollView().Style(style.MaxHeight(340)).Children(func() {
							a.editDiff(ops.FileEdit{Path: tilde(p.files.Native.Path, a.Home) + " ↔ " + tilde(p.files.Shared.Path, a.Home), Before: p.native, After: p.shared}, true)
						})
					}
				})
			})
			dialogFooter(func() {
				dismiss := locales.Cancel()
				if !p.create {
					dismiss = locales.SettingsClose()
				}
				ui.Button(dismiss).Style(style.Height(controlHeight)).OnClick(closeDlg)
				if p.create {
					ui.PrimaryButton(locales.GlobalInstructionsPlan()).Style(style.Height(controlHeight)).
						Disabled(func() bool {
							a.readAI()
							return p.loading || p.err != "" || strings.TrimSpace(textSig.Get()) == ""
						}).
						OnClick(func() {
							closeDlg()
							a.globalInstructionPlan(p.agent, "create", p.text)
						})
				}
			})
		})
	})
}

type sharedAgentOption struct {
	id          string
	name        string
	nativePath  string
	hasFile     bool
	isLink      bool
	isEmpty     bool
	hasOverride bool
	migrable    bool
	selected    bool
}

type sharedInstructionsSetup struct {
	open, loading bool
	mode          int // 0 = template, 1 = migrate existing file
	sharedPath    string
	sourceAgent   string
	templateText  string
	sourceTexts   map[string]string
	sourceErrs    map[string]string
	agents        []sharedAgentOption
	err           string
}

type globalMarkdownCache struct {
	path, sum string
	loading   bool
	text, err string
}

// sharedInstructionsCandidates returns installed agents with file-based global
// instructions when ~/.agents/AGENTS.md does not yet exist.
func (a *App) sharedInstructionsCandidates() []inventory.Agent {
	if a.Snapshot == nil {
		return nil
	}
	var out []inventory.Agent
	for _, ag := range a.foundAgents() {
		if ag.Instructions == nil || ag.Instructions.Shared.Path == "" {
			continue
		}
		if ag.Instructions.Shared.Exists || ag.Instructions.Shared.Err != "" {
			return nil
		}
		out = append(out, ag)
	}
	return out
}

// sharedInstructionsBanner shows a calm, unobtrusive suggestion to create or
// migrate to ~/.agents/AGENTS.md when at least one agent is installed and the
// shared file does not exist yet.
func (a *App) sharedInstructionsBanner() {
	if a.BuildPlan == nil {
		return
	}
	candidates := a.sharedInstructionsCandidates()
	if len(candidates) == 0 {
		return
	}
	var migratePath string
	for _, ag := range candidates {
		in := ag.Instructions
		if in.Native.Exists && !in.Native.Link && !in.Native.Empty && in.Native.Err == "" && !in.Override.Exists {
			migratePath = tilde(in.Native.Path, a.Home)
			break
		}
	}
	desc := locales.SharedInstructionsBannerText()
	if migratePath != "" {
		desc = locales.SharedInstructionsBannerMigrateText(migratePath)
	}
	row := ui.Row().Key("shared-instructions-banner").Style(
		style.Gap(12), style.Padding(12, 16), style.Radius(12), style.Align(style.Center),
		style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider),
		style.Wrap(narrowReader()),
	)
	row.Children(func() {
		ui.Box().Style(style.Width(32), style.Height(32), style.NoShrink(true), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Background(pal.AccentSoft)).Children(func() {
			ui.Icon(Icon("file-text")).Style(style.Width(16), style.Height(16), style.TextColor(Accent))
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(locales.SharedInstructionsBannerTitle()).Style(style.FontSize(13), style.FontWeight(600))
			ui.Text(desc).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		})
		ui.Button(locales.SharedInstructionsSetup()).Key("shared-instructions-setup").Style(style.Height(controlHeight)).
			OnClick(func() { a.openSharedInstructionsSetup() })
	})
}

func (a *App) openSharedInstructionsSetup() {
	candidates := a.sharedInstructionsCandidates()
	if len(candidates) == 0 || a.BuildPlan == nil {
		return
	}
	ids := make([]string, 0, len(candidates))
	for _, ag := range candidates {
		ids = append(ids, ag.ID)
	}
	st := &sharedInstructionsSetup{
		open:         true,
		loading:      true,
		templateText: locales.GlobalInstructionsTemplate(),
		sourceTexts:  map[string]string{},
		sourceErrs:   map[string]string{},
	}
	a.sharedInstructions = st
	a.NotifyAI()
	var loaded []sharedAgentOption
	var sharedPath string
	sourceTexts := map[string]string{}
	sourceErrs := map[string]string{}
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		for _, id := range ids {
			in, ok := ai.AgentInstructions(id, env)
			if !ok {
				continue
			}
			if in.Shared.Exists || in.Shared.Err != "" {
				return ops.Plan{}, errors.New(locales.GlobalInstructionsChanged())
			}
			if sharedPath == "" {
				sharedPath = in.Shared.Path
			}
			migrable := in.Native.Exists && !in.Native.Link && !in.Native.Empty && in.Native.Err == "" && !in.Override.Exists
			if migrable {
				txt, err := ai.InstructionText(in.Native.Path)
				if err != nil {
					sourceErrs[id] = err.Error()
					migrable = false
				} else if len(txt) > 32*1024 || strings.Count(txt, "\n") > 500 {
					sourceErrs[id] = locales.GlobalInstructionsTextLimit()
					migrable = false
				} else {
					sourceTexts[id] = txt
				}
			}
			canLink := !in.Native.Exists && in.Native.Err == "" && !in.Override.Exists
			loaded = append(loaded, sharedAgentOption{
				id:          id,
				name:        agentTitle(id),
				nativePath:  in.Native.Path,
				hasFile:     in.Native.Exists,
				isLink:      in.Native.Link,
				isEmpty:     in.Native.Empty,
				hasOverride: in.Override.Exists,
				migrable:    migrable,
				selected:    canLink,
			})
		}
		if sharedPath == "" {
			return ops.Plan{}, errors.New(locales.GlobalInstructionsChanged())
		}
		return ops.Plan{}, nil
	}, func(_ ops.Plan, err error) {
		if a.sharedInstructions != st {
			return
		}
		st.loading = false
		if err != nil {
			st.err = err.Error()
			a.NotifyAI()
			return
		}
		st.sharedPath = sharedPath
		st.agents = loaded
		st.sourceTexts = sourceTexts
		st.sourceErrs = sourceErrs
		for _, opt := range loaded {
			if opt.migrable {
				st.mode = 1
				st.sourceAgent = opt.id
				break
			}
		}
		a.NotifyAI()
	})
}

func (a *App) proposeSharedInstructions(req ops.SharedInstructionsRequest) {
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.SharedInstructionsPlan(req, env)
	}, a.proposeOrSay)
}

func (a *App) sharedInstructionsDialog() {
	openSig := ui.NewSignal(a.sharedInstructions != nil && a.sharedInstructions.open)
	ui.Watch(a.readAI, func(_, _ uint64) {
		openSig.Set(a.sharedInstructions != nil && a.sharedInstructions.open)
	})
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		st := a.sharedInstructions
		if st == nil {
			return
		}
		ui.OnCleanup(func() { st.open = false })
		closeDlg := func() {
			st.open = false
			a.NotifyAI()
		}
		curActiveText := func() string {
			if st.mode == 1 && st.sourceAgent != "" {
				return st.sourceTexts[st.sourceAgent]
			}
			return st.templateText
		}
		modeSig := ui.NewSignal(st.mode)
		sourceSig := ui.NewSignal(st.sourceAgent)
		activeTextSig := ui.NewSignal(curActiveText())
		ui.Watch(a.readAI, func(_, _ uint64) {
			modeSig.Set(st.mode)
			sourceSig.Set(st.sourceAgent)
			activeTextSig.Set(curActiveText())
		})
		phase := ui.NewMemo(func() string {
			a.readAI()
			switch {
			case st.loading:
				return "loading"
			case st.err != "":
				return "err:" + st.err
			default:
				return "ready"
			}
		})
		ui.Watch(phase.Get, func(ph, _ string) {
			if ph != "ready" {
				return
			}
			var firstMigrable string
			for _, opt := range st.agents {
				if opt.migrable {
					firstMigrable = opt.id
					break
				}
			}
			if firstMigrable != "" {
				if st.sourceAgent == "" {
					st.sourceAgent = firstMigrable
					sourceSig.Set(st.sourceAgent)
					activeTextSig.Set(curActiveText())
				}
			} else if st.mode != 0 {
				st.mode = 0
				modeSig.Set(0)
				activeTextSig.Set(curActiveText())
			}
		})

		styleDialogPanel(backdrop, panel, 640)
		ui.Column().Children(func() {
			dialogHeader(locales.SharedInstructionsDialogTitle(), "", "shared-inst-x", closeDlg)
			ui.Column().Style(style.Padding(16, dialogPadX), style.Gap(12)).Children(func() {
				ui.DynamicOn(phase.Get, func(ph string) {
					switch {
					case ph == "loading":
						ui.Text(locales.Loading()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					case strings.HasPrefix(ph, "err:"):
						ui.Text(st.err).Style(style.FontSize(12), style.TextColor(pal.DangerText))
					default:
						var migrable []sharedAgentOption
						for _, opt := range st.agents {
							if opt.migrable {
								migrable = append(migrable, opt)
							}
						}
						if len(migrable) > 0 {
							segments("shared-inst-mode", modeSig, []segment{
								{locales.SharedInstructionsModeTemplate(), ""},
								{locales.SharedInstructionsModeMigrate(), ""},
							}).OnChange(func() {
								st.mode = modeSig.Peek()
								activeTextSig.Set(curActiveText())
								a.NotifyAI()
							})
						}
						ui.Show(func() bool { return modeSig.Get() == 1 && len(migrable) > 0 }, func() {
							ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
								ui.Text(locales.SharedInstructionsSourceLabel()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
								for _, opt := range migrable {
									optID := opt.id
									optName := opt.name
									optBase := filepath.Base(opt.nativePath)
									active := func() bool { return sourceSig.Get() == optID }
									btn := ui.ButtonBase().Key("src:"+optID).Style(
										style.Gap(6), style.Padding(4, 10), style.Radius(8),
										style.Align(style.Center), style.BorderWidth(1),
										style.Background(style.Palette.Background), style.BorderColor(pal.ControlBorder),
										style.Hover(style.Background(pal.Subtle)),
										style.When(active,
											style.Background(style.Palette.Text), style.BorderColor(style.Palette.Text),
											style.Hover(style.Background(style.Palette.Text), style.BorderColor(style.Palette.Text)),
										),
										colorFade,
									).Label(optName).OnClick(func() {
										st.sourceAgent = optID
										sourceSig.Set(optID)
										activeTextSig.Set(curActiveText())
										a.NotifyAI()
									})
									btn.Children(func() {
										ui.Text(optName).Style(
											style.FontSize(12), style.TextColor(style.Palette.Text), style.SingleLine(true),
											style.When(active, style.TextColor(style.Palette.Background)),
										)
										ui.Text(optBase).Style(
											style.Font(FontMono), style.FontSize(11), style.TextColor(style.Palette.Text.Alpha(0.75)), style.SingleLine(true),
											style.When(active, style.TextColor(style.Palette.Background.Alpha(0.75))),
										)
									})
								}
							})
						})
						ui.Text(tilde(st.sharedPath, a.Home)).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
						ui.TextArea(activeTextSig).Key("shared-inst-text").Style(style.Height(150), style.Font(FontMono)).Label(locales.SharedInstructionsDialogTitle()).
							OnChange(func() {
								v := activeTextSig.Peek()
								if st.mode == 1 && st.sourceAgent != "" {
									st.sourceTexts[st.sourceAgent] = v
								} else {
									st.templateText = v
								}
								a.NotifyAI()
							})
						ui.Text(locales.SharedInstructionsAgentsLabel()).Style(style.FontSize(12.5), style.FontWeight(600))
						ui.ScrollView().Style(style.MaxHeight(130)).Children(func() {
							ui.Column().Style(style.Radius(10), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
								for i := range st.agents {
									opt := &st.agents[i]
									optID := opt.id
									isMigrated := func() bool { return modeSig.Get() == 1 && optID == sourceSig.Get() }
									blocked := func() bool { return !isMigrated() && (opt.hasFile || opt.hasOverride) }
									chkVal := func() bool {
										if isMigrated() {
											return true
										}
										if blocked() {
											return false
										}
										return opt.selected
									}
									chkSig := ui.NewSignal(ui.Untrack(chkVal))
									ui.Watch(chkVal, func(v, _ bool) { chkSig.Set(v) })
									ui.Row().Key("shared-agent:"+optID).Style(style.Gap(10), style.Padding(8, 12), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
										ui.Checkbox(chkSig, "").Key("chk:" + optID).Label(opt.name).Disabled(func() bool { return isMigrated() || blocked() }).
											OnChange(func() {
												if !ui.Untrack(isMigrated) && !ui.Untrack(blocked) {
													opt.selected = chkSig.Peek()
													a.NotifyAI()
												}
											})
										agentTile(optID, 22)
										ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
											ui.Text(opt.name).Style(style.FontSize(12.5), style.FontWeight(500), style.SingleLine(true))
											clipped(tilde(opt.nativePath, a.Home)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
										})
										ui.Text(func() string {
											if isMigrated() {
												return locales.SharedInstructionsAgentMigrateNote()
											}
											if blocked() {
												return locales.SharedInstructionsAgentExistsNote()
											}
											return locales.SharedInstructionsAgentLinkNote()
										}).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
									})
								}
							})
						})
					}
				})
			})
			dialogFooter(func() {
				ui.Button(locales.Cancel()).Style(style.Height(controlHeight)).OnClick(closeDlg)
				ui.PrimaryButton(locales.GlobalInstructionsPlan()).Style(style.Height(controlHeight)).
					Disabled(func() bool {
						a.readAI()
						return st.loading || st.err != "" || strings.TrimSpace(activeTextSig.Get()) == ""
					}).
					OnClick(func() {
						activeText := st.templateText
						if st.mode == 1 && st.sourceAgent != "" {
							activeText = st.sourceTexts[st.sourceAgent]
						}
						req := ops.SharedInstructionsRequest{Text: activeText}
						if st.mode == 1 && st.sourceAgent != "" {
							req.MigrateFrom = st.sourceAgent
							req.MigrateFromName = agentTitle(st.sourceAgent)
						}
						for _, opt := range st.agents {
							if st.mode == 1 && opt.id == st.sourceAgent {
								continue
							}
							if opt.selected && !opt.hasFile && !opt.hasOverride {
								req.LinkAgents = append(req.LinkAgents, opt.id)
							}
						}
						closeDlg()
						a.proposeSharedInstructions(req)
					})
			})
		})
	})
}

// globalInstructionMarkdownCard renders a read-only Markdown preview of the
// agent's active (or available shared) global instruction file, loaded off the
// UI thread via ReadInstruction.
func (a *App) globalInstructionMarkdownCard(agentID string, in *inventory.GlobalInstructions) {
	if in == nil || a.ReadInstruction == nil {
		return
	}
	var path, sum string
	switch {
	case in.Active != "" && in.Active == in.Native.Path && in.Native.Exists && in.Native.Err == "":
		path, sum = in.Native.Path, in.Native.Sum
	case in.Active != "" && in.Active == in.Override.Path && in.Override.Exists && in.Override.Err == "":
		path, sum = in.Override.Path, in.Override.Sum
	case in.Native.Exists && in.Native.Err == "":
		path, sum = in.Native.Path, in.Native.Sum
	case in.Shared.Exists && in.Shared.Err == "":
		path, sum = in.Shared.Path, in.Shared.Sum
	default:
		return
	}
	if a.globalPreviewCache == nil {
		a.globalPreviewCache = map[string]*globalMarkdownCache{}
	}
	key := agentID + ":" + path
	entry := a.globalPreviewCache[key]
	if entry == nil || entry.sum != sum {
		entry = &globalMarkdownCache{path: path, sum: sum, loading: true}
		a.globalPreviewCache[key] = entry
		cur := entry
		a.ReadInstruction(path, func(txt string, err error) {
			if a.globalPreviewCache[key] != cur {
				return
			}
			cur.loading = false
			if err != nil {
				cur.err = err.Error()
			} else {
				cur.text = txt
			}
			a.NotifyAI()
		})
	}
	aside := tilde(path, a.Home)
	if !entry.loading && entry.err == "" && entry.text != "" {
		if tok := projects.EstimateTokens(entry.text); tok > 0 {
			aside += " · " + locales.InstructionsTokensApprox(usageCompactTokens(int64(tok)))
		}
	}
	listCard(filepath.Base(path), aside, func() {
		switch {
		case entry.loading:
			cardNote(locales.Loading())
		case entry.err != "":
			cardNote(entry.err)
		default:
			a.instructionMarkdownBody("global-md:"+key, entry.text)
		}
	})
}
