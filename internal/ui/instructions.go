package ui

import (
	"path/filepath"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

const instructionsPage = "/ai/instructions"

type projectInstructionCreate struct {
	dir      string
	text     string
	detected bool
	open     bool
}

func instructionState(state string) string {
	switch state {
	case "agents":
		return locales.InstructionsAgents()
	case "claude":
		return locales.InstructionsClaude()
	case "same":
		return locales.InstructionsSame()
	case "linked":
		return locales.InstructionsLinked()
	case "different":
		return locales.InstructionsDifferent()
	case "unreadable":
		return locales.InstructionsUnreadable()
	default:
		return locales.InstructionsMissing()
	}
}

func instructionProjectState(in projects.Instructions) string {
	state := in.State()
	if state == "missing" && len(in.ExtraFiles()) > 0 {
		return locales.InstructionsOther()
	}
	return instructionState(state)
}

func instructionConnectLabel(state string) string {
	switch state {
	case "agents":
		return locales.InstructionsConnectAgents()
	case "claude":
		return locales.InstructionsConnectClaude()
	case "different":
		return locales.InstructionsConnectBoth()
	default:
		return locales.InstructionsConnect()
	}
}

func (a *App) connectInstructions(dir string) {
	a.BuildPlan(func(_ sysenv.Env, _ ops.Terminal) (ops.Plan, error) { return ops.InstructionPlan(dir) }, a.proposeOrSay)
}

func (a *App) createProjectInstructions(dir, text string) {
	a.BuildPlan(func(_ sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.CreateProjectInstructionsPlan(dir, text)
	}, a.proposeOrSay)
}

func (a *App) openCreateProjectInstructions(dir string) {
	a.projectInstructionsCreate = &projectInstructionCreate{
		dir:  dir,
		text: locales.ProjectInstructionsTemplate(),
		open: true,
	}
	a.NotifyAI()
}

func hasDetectedProjectStack(p projects.Project) bool {
	return len(p.Requirements) > 0 || len(p.Scripts) > 0 || len(p.Databases) > 0
}

// buildProjectAgentsTemplate builds a starter AGENTS.md prefilled with the
// tools, commands, and local services Hearth detected in p.
func buildProjectAgentsTemplate(p projects.Project) string {
	if !hasDetectedProjectStack(p) {
		return locales.ProjectInstructionsTemplate()
	}
	var b strings.Builder
	b.WriteString("# ")
	b.WriteString(filepath.Base(p.Dir))
	b.WriteString("\n\n")
	if len(p.Requirements) > 0 {
		b.WriteString("## Stack\n\n")
		seen := map[string]bool{}
		for _, r := range p.Requirements {
			key := r.Tool + ":" + r.Want
			if seen[key] {
				continue
			}
			seen[key] = true
			b.WriteString("- ")
			b.WriteString(r.Tool)
			if r.Want != "" {
				b.WriteString(" ")
				b.WriteString(r.Want)
			}
			if r.File != "" {
				b.WriteString(" (`")
				b.WriteString(r.File)
				b.WriteString("`)")
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	if len(p.Scripts) > 0 {
		b.WriteString("## Commands\n\n")
		limit := min(len(p.Scripts), 8)
		for _, sc := range p.Scripts[:limit] {
			b.WriteString("- `")
			if sc.Command != "" {
				b.WriteString(sc.Command)
			} else {
				b.WriteString(sc.Name)
			}
			b.WriteString("`")
			if sc.Name != "" && sc.Command != "" && sc.Name != sc.Command {
				b.WriteString(" — ")
				b.WriteString(sc.Name)
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	if len(p.Databases) > 0 {
		b.WriteString("## Local services\n\n")
		seen := map[string]bool{}
		for _, db := range p.Databases {
			label := db.Kind
			if db.Service != "" {
				label += " (" + db.Service + ")"
			}
			if seen[label] {
				continue
			}
			seen[label] = true
			b.WriteString("- ")
			b.WriteString(label)
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("## Conventions\n\n- Keep changes minimal and covered by tests.\n- Run project checks before finishing.\n")
	return b.String()
}

func (a *App) openGenerateProjectInstructions(p projects.Project) {
	a.projectInstructionsCreate = &projectInstructionCreate{
		dir:      p.Dir,
		text:     buildProjectAgentsTemplate(p),
		detected: hasDetectedProjectStack(p),
		open:     true,
	}
	a.NotifyAI()
}

func (a *App) projectInstructionsCreateDialog() {
	openSig := boundSignal(func() bool {
		a.readAI()
		return a.projectInstructionsCreate != nil && a.projectInstructionsCreate.open
	}, func(v bool) {
		if !v && a.projectInstructionsCreate != nil {
			a.projectInstructionsCreate.open = false
			a.NotifyAI()
		}
	})
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		d := a.projectInstructionsCreate
		if d == nil {
			return
		}
		closeDlg := func() {
			d.open = false
			a.NotifyAI()
		}
		textSig := boundSignal(func() string {
			a.readAI()
			return d.text
		}, func(v string) {
			d.text = v
			a.NotifyAI()
		})
		name := filepath.Base(d.dir)
		path := filepath.Join(d.dir, "AGENTS.md")
		styleDialogPanel(backdrop, panel, 640)
		prompt := locales.InstructionsCreatePrompt(name)
		if d.detected {
			prompt = locales.InstructionsStarterDetected()
		}
		ui.Column().Children(func() {
			dialogHeader(locales.InstructionsCreateTitle(name), prompt, "project-instructions-x", closeDlg)
			ui.Column().Style(s.Padding(16, dialogPadX), s.Gap(10)).Children(func() {
				ui.Text(tilde(path, a.Home)).Style(s.Font(FontMono), s.FontSize(12))
				ui.TextArea(textSig).Key("project-instructions-text").Style(s.Height(240), s.Font(FontMono)).Label(locales.InstructionsCreateTitle(name))
			})
			dialogFooter(func() {
				ui.Button(locales.Cancel()).Style(s.Height(controlHeight)).OnClick(closeDlg)
				ui.PrimaryButton(locales.GlobalInstructionsPlan()).Style(s.Height(controlHeight)).
					Disabled(func() bool { return strings.TrimSpace(textSig.Get()) == "" }).
					OnClick(func() {
						closeDlg()
						a.createProjectInstructions(d.dir, d.text)
					})
			})
		})
	})
}

func (a *App) globalInstructionAgents() []inventory.Agent {
	if a.Snapshot == nil {
		return nil
	}
	var out []inventory.Agent
	for _, ag := range a.Snapshot.Agents {
		if ag.Instructions != nil {
			out = append(out, ag)
		}
	}
	return out
}

func (a *App) projectsWithInstructions() int {
	n := 0
	for _, pr := range a.Projects {
		if pr.Instructions.HasAny() {
			n++
		}
	}
	return n
}

func sharedWithInstalledAgent(ag inventory.Agent, all []inventory.Agent) bool {
	if ag.Found() || ag.Instructions == nil || ag.Instructions.Native.Path == "" {
		return false
	}
	for _, other := range all {
		if other.ID == ag.ID || !other.Found() || other.Instructions == nil || other.Instructions.Native.Path == "" {
			continue
		}
		if sysenv.SamePath(ag.Instructions.Native.Path, other.Instructions.Native.Path) {
			return true
		}
	}
	return false
}

func (a *App) instructionsView(p page) {
	querySig := boundSignal(func() string {
		a.readAI()
		return a.instructionsQuery
	}, func(v string) {
		a.instructionsQuery = v
		a.NotifyAI()
	})
	hasAny := ui.NewMemo(func() bool {
		a.readSnap()
		a.readGeneral()
		return len(a.Projects) > 0 || len(a.globalInstructionAgents()) > 0
	})
	isNarrow := narrowReader()

	type resolvedInstructions struct {
		query             string
		shownGlobal       []inventory.Agent
		visibleGlobal     []inventory.Agent
		hiddenGlobalCount int
		shownProjects     []projects.Project
		chosenAgent       *inventory.Agent
		chosenProject     *projects.Project
	}
	resolve := func() resolvedInstructions {
		globalAgents := a.globalInstructionAgents()
		query := strings.ToLower(strings.TrimSpace(querySig.Get()))
		var shownGlobal []inventory.Agent
		for _, ag := range globalAgents {
			title := strings.ToLower(agentTitle(ag.ID))
			path := strings.ToLower(ag.Instructions.Native.Path)
			if query == "" || strings.Contains(title, query) || strings.Contains(strings.ToLower(ag.ID), query) || strings.Contains(path, query) {
				shownGlobal = append(shownGlobal, ag)
			}
		}
		var shownProjects []projects.Project
		for _, pr := range a.Projects {
			if query == "" || strings.Contains(strings.ToLower(pr.Dir), query) {
				shownProjects = append(shownProjects, pr)
			}
		}
		var chosenAgent *inventory.Agent
		var chosenProject *projects.Project
		for i := range shownGlobal {
			if a.instructionsChosen == "agent:"+shownGlobal[i].ID {
				chosenAgent = &shownGlobal[i]
				break
			}
		}
		if chosenAgent == nil {
			for i := range shownProjects {
				if a.instructionsChosen == "project:"+shownProjects[i].Dir || a.instructionsChosen == shownProjects[i].Dir {
					chosenProject = &shownProjects[i]
					break
				}
			}
		}
		if chosenAgent == nil && chosenProject == nil {
			if len(shownProjects) > 0 {
				chosenProject = &shownProjects[0]
			} else if len(shownGlobal) > 0 {
				chosenAgent = &shownGlobal[0]
			}
		}
		// When not searching, keep installed agents and any agent with
		// existing global instructions upfront, and collapse the rest so
		// the Projects section stays visible without scrolling.
		visibleGlobal := shownGlobal
		hiddenGlobalCount := 0
		if query == "" && !a.instructionsShowAllGlobal {
			var primary, other []inventory.Agent
			chosenInOther := false
			for _, ag := range shownGlobal {
				if ag.Found() || (ag.Instructions.State != "missing" && !sharedWithInstalledAgent(ag, globalAgents)) {
					primary = append(primary, ag)
				} else {
					if chosenAgent != nil && chosenAgent.ID == ag.ID {
						chosenInOther = true
					}
					other = append(other, ag)
				}
			}
			if len(other) > 0 && !chosenInOther && (len(primary) > 0 || len(shownProjects) > 0) {
				visibleGlobal = primary
				hiddenGlobalCount = len(other)
			}
		}
		return resolvedInstructions{
			query:             query,
			shownGlobal:       shownGlobal,
			visibleGlobal:     visibleGlobal,
			hiddenGlobalCount: hiddenGlobalCount,
			shownProjects:     shownProjects,
			chosenAgent:       chosenAgent,
			chosenProject:     chosenProject,
		}
	}

	searchHeader := func() {
		ui.SearchField(querySig).
			Placeholder(locales.InstructionsSearch()).Key("instructions-search").Ref(&a.filterField).
			Style(s.Height(controlHeight), s.Width(s.Fill))
	}

	renderList := func(r resolvedInstructions) {
		ui.Column().Style(s.Gap(12)).Children(func() {
			if r.query != "" && len(r.shownGlobal) == 0 && len(r.shownProjects) == 0 {
				groupIsland("instructions-none", func() {
					cardNote(locales.NothingMatches())
				})
				return
			}
			if len(r.visibleGlobal) > 0 {
				titledGroupIsland("instructions-global", nil, locales.InstructionsGlobal(), func() {
					ui.Text(strconv.Itoa(len(r.shownGlobal))).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
				}, func() {
					for i := range r.visibleGlobal {
						ag := r.visibleGlobal[i]
						agentID := ag.ID
						selected := r.chosenAgent != nil && r.chosenAgent.ID == agentID
						title := agentTitle(agentID)
						path := ag.Instructions.Native.Path
						if path == "" {
							path = ag.Instructions.Shared.Path
						}
						bgAttr := s.Hover(s.Background(pal.RowHover))
						if selected {
							bgAttr = s.Background(pal.ActiveRow)
						}
						e := ui.ButtonBase().Key("instructions:agent:"+agentID).Style(
							s.Padding(9, 16), s.Gap(10), s.Align(s.Center), bgAttr, colorFade,
						).Label(title)
						if i > 0 {
							e.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.Line))
						}
						e.Children(func() {
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
								ui.Text(title).Style(s.FontSize(13.5), s.SingleLine(true))
								clipped(tilde(path, a.Home)).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
							})
							ui.Text(globalInstructionState(ag.Instructions.State)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						})
						e.OnClick(func() {
							a.instructionsChosen = "agent:" + agentID
							a.NotifyAI()
						})
					}
					if r.hiddenGlobalCount > 0 {
						moreLabel := locales.PkgShowMore(r.hiddenGlobalCount)
						more := ui.ButtonBase().Key("instructions:more-global").Style(
							s.Padding(8, 16), s.Gap(6), s.Align(s.Center),
							s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0),
							s.Hover(s.Background(pal.RowHover)), colorFade,
						).Label(moreLabel).OnClick(func() {
							a.instructionsShowAllGlobal = true
							a.NotifyAI()
						})
						more.Children(func() {
							ui.Text(moreLabel).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true))
							ui.Icon(Icon("chevron-down")).Style(s.Width(13), s.Height(13), s.TextColor(pal.TextFaint))
						})
					}
				})
			}
			if len(r.shownProjects) > 0 || (len(a.Projects) == 0 && r.query == "") {
				titledGroupIsland("instructions-projects", nil, locales.InstructionsProjects(), func() {
					ui.Text(strconv.Itoa(len(r.shownProjects))).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
				}, func() {
					if len(a.Projects) == 0 && r.query == "" {
						a.noProjects(locales.InstructionsEmpty())
					}
					for i := range r.shownProjects {
						pr := r.shownProjects[i]
						dir := pr.Dir
						selected := r.chosenProject != nil && r.chosenProject.Dir == dir
						bgAttr := s.Hover(s.Background(pal.RowHover))
						if selected {
							bgAttr = s.Background(pal.ActiveRow)
						}
						e := ui.ButtonBase().Key("instructions:"+dir).Style(
							s.Padding(9, 16), s.Gap(10), s.Align(s.Center), bgAttr, colorFade,
						).Label(filepath.Base(dir))
						if i > 0 {
							e.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.Line))
						}
						e.Children(func() {
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
								ui.Text(filepath.Base(dir)).Style(s.FontSize(13.5), s.SingleLine(true))
								clipped(tilde(dir, a.Home)).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
							})
							ui.Text(instructionProjectState(pr.Instructions)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						})
						e.OnClick(func() {
							a.instructionsChosen = "project:" + dir
							a.NotifyAI()
						})
					}
				})
			}
		})
	}

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{
			help: func() {
				helpSection(locales.InstructionsTitle(), "", true, func() {
					helpRow("", locales.InstructionsScope(), true)
				})
			},
		})
		ui.Show(hasAny.Get, func() {
			ui.Show(isNarrow, func() {
				a.canvasScroll("instructions-narrow-scroll", func() {
					ui.Column().Style(s.Gap(14), s.Padding(20, 28, 24, 28)).Children(func() {
						ui.Dynamic(func() {
							a.readSnap()
							a.readAI()
							a.readGeneral()
							a.sharedInstructionsBanner()
						})
						searchHeader()
						ui.Dynamic(func() {
							a.readSnap()
							a.readAI()
							a.readOps()
							a.readGeneral()
							r := resolve()
							renderList(r)
							switch {
							case r.chosenAgent != nil:
								ui.Column().Style(s.Gap(12)).Children(func() {
									a.globalInstructionsCard(r.chosenAgent.ID, r.chosenAgent.Instructions)
									a.globalInstructionMarkdownCard(r.chosenAgent.ID, r.chosenAgent.Instructions)
								})
							case r.chosenProject != nil:
								a.instructionDetail(*r.chosenProject)
							}
						})
					})
				})
			}, func() {
				ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Gap(14), s.Padding(20, 28, 24, 28)).Children(func() {
					ui.Dynamic(func() {
						a.readSnap()
						a.readAI()
						a.readGeneral()
						a.sharedInstructionsBanner()
					})
					ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Gap(18), s.Align(s.Stretch)).Children(func() {
						ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0), s.Gap(12)).Children(func() {
							ui.Box().Style(s.NoShrink(true)).Children(searchHeader)
							a.canvasScroll("instructions-list-scroll", func() {
								ui.Dynamic(func() {
									a.readSnap()
									a.readAI()
									a.readGeneral()
									renderList(resolve())
								})
							})
						})
						ui.Dynamic(func() {
							a.readSnap()
							a.readAI()
							a.readOps()
							a.readGeneral()
							r := resolve()
							switch {
							case r.chosenAgent != nil:
								ag := *r.chosenAgent
								ui.ScrollView().Key("instructions-detail-scroll").Style(s.Width(422), s.NoShrink(true), s.MinHeight(0)).Children(func() {
									ui.Column().Style(s.Gap(12)).Children(func() {
										a.globalInstructionsCard(ag.ID, ag.Instructions)
										a.globalInstructionMarkdownCard(ag.ID, ag.Instructions)
									})
								})
							case r.chosenProject != nil:
								a.instructionDetailIsland(*r.chosenProject)
							}
						})
					})
				})
			})
		}, func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.readAI()
				a.readGeneral()
				ui.Column().Style(s.Grow(1), s.Padding(20, 28, 24, 28), s.Gap(16)).Children(func() {
					a.sharedInstructionsBanner()
					listFrame(func() { a.noProjects(locales.InstructionsEmpty()) })
				})
			})
		})
	})
}

func (a *App) instructionMarkdownBody(key, text string) {
	if strings.TrimSpace(text) == "" {
		cardNote(locales.InstructionsPreviewEmpty())
		return
	}
	const maxPreviewRunes = 4000
	runes := []rune(text)
	if len(runes) > maxPreviewRunes {
		text = string(runes[:maxPreviewRunes]) + "\n…"
	}
	ui.Column().Key(key).Style(s.Padding(8, 16, 12, 16)).Children(func() {
		a.containScroll("inst-md:"+key, ui.ScrollView().Key("inst-md-scroll:"+key)).Style(s.MaxHeight(280), s.Radius(8), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
			ui.Column().Style(s.Padding(10, 12)).Children(func() {
				markdown.View(text, &a.markdown)
			})
		})
	})
}

func (a *App) instructionDetailIsland(p projects.Project) {
	title, aside, body := a.instructionDetailParts(p)
	scrollIslandSized(ui.Column().Style(s.Width(422), s.NoShrink(true)), "instructions-detail-scroll", func() {
		ui.Row().Style(s.Gap(8), s.Padding(13, 16), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Text(title).Style(s.FontSize(13.5), s.FontWeight(600), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			if aside != "" {
				ui.Text(aside).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.NoShrink(true), s.SingleLine(true))
			}
		})
	}, body, nil)
}

func (a *App) instructionDetail(p projects.Project) {
	title, aside, body := a.instructionDetailParts(p)
	listCard(title, aside, body)
}

func (a *App) instructionDetailParts(p projects.Project) (string, string, func()) {
	in := p.Instructions
	state := in.State()
	files := []struct {
		name string
		file projects.InstructionFile
	}{{"AGENTS.md", in.Agents}, {"CLAUDE.md", in.Claude}}
	for _, ef := range in.ExtraFiles() {
		files = append(files, struct {
			name string
			file projects.InstructionFile
		}{ef.Path, ef})
	}
	totalTokens := 0
	for _, f := range files {
		if f.file.Exists && f.file.Err == "" {
			totalTokens += projects.EstimateTokens(f.file.Text)
		}
	}
	aside := instructionProjectState(in)
	if totalTokens > 0 {
		aside += " · " + locales.InstructionsTotalTokens(usageCompactTokens(int64(totalTokens)))
	}
	return filepath.Base(p.Dir), aside, func() {
		for _, f := range files {
			if !f.file.Exists {
				continue
			}
			fullPath := filepath.Join(p.Dir, filepath.FromSlash(f.name))
			tok := 0
			if f.file.Err == "" {
				tok = projects.EstimateTokens(f.file.Text)
			}
			listRow(f.name, true, tilde(fullPath, a.Home), func() {
				if tok > 0 {
					ui.Text(locales.InstructionsTokensApprox(usageCompactTokens(int64(tok)))).
						Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.NoShrink(true), s.SingleLine(true))
				}
				if a.canOpenFile() {
					iconButton("external-link", locales.OpenInEditor()).OnClick(func() {
						a.openFile(fullPath)
					})
				}
			})
			if f.file.Err != "" {
				cardNote(f.file.Err)
			} else {
				a.instructionMarkdownBody("proj-md:"+f.name, f.file.Text)
			}
		}
		if state == "different" {
			ui.Column().Style(s.Gap(6), s.Padding(10, 16), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(locales.InstructionsDiffTitle()).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
				if len(in.Agents.Text) > 32*1024 || len(in.Claude.Text) > 32*1024 || strings.Count(in.Agents.Text, "\n") > 500 || strings.Count(in.Claude.Text, "\n") > 500 {
					ui.Text(locales.GlobalInstructionsTextLimit()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				} else {
					a.containScroll("inst-diff:"+p.Dir, ui.ScrollView().Key("inst-diff-scroll:"+p.Dir)).Style(s.MaxHeight(280)).Children(func() {
						diff := (ops.FileEdit{Before: in.Agents.Text, After: in.Claude.Text}).PreviewDiff()
						compareDiffCard("AGENTS.md ↔ CLAUDE.md", diff)
					})
				}
			})
		}
		if state == "agents" {
			cardNote(locales.InstructionsReviewAgents())
		} else {
			cardNote(locales.InstructionsReviewText())
		}
		canConnect := a.BuildPlan != nil && state != "missing" && state != "linked" && state != "unreadable" && !in.Agents.Link && !in.Claude.Link
		canCreate := a.BuildPlan != nil && !in.Agents.Exists && in.Agents.Err == ""
		if canConnect || canCreate {
			ui.Row().Style(s.Gap(8), s.Padding(12, 16), s.Wrap(true)).Children(func() {
				if canConnect {
					ui.Button(instructionConnectLabel(state)).Key("instructions-connect:" + p.Dir).Style(s.Height(controlHeight)).OnClick(func() {
						a.connectInstructions(p.Dir)
					})
				}
				if canCreate {
					if hasDetectedProjectStack(p) {
						ui.PrimaryButton(locales.InstructionsGenerateStarter()).Key("instructions-generate:" + p.Dir).Style(s.Height(controlHeight)).OnClick(func() {
							a.openGenerateProjectInstructions(p)
						})
					}
					ui.Button(locales.InstructionsCreate()).Key("instructions-create:" + p.Dir).Style(s.Height(controlHeight)).OnClick(func() {
						a.openCreateProjectInstructions(p.Dir)
					})
				}
			})
		}
	}
}
