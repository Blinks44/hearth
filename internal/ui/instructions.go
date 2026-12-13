package ui

import (
	"path/filepath"
	"strconv"
	"strings"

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
}

func (a *App) projectInstructionsCreateDialog(c *ui.Context) {
	d := a.projectInstructionsCreate
	if d == nil || !d.open {
		return
	}
	name := filepath.Base(d.dir)
	path := filepath.Join(d.dir, "AGENTS.md")
	dialogBase(c.Key("project-instructions-create"), &d.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, c.Theme(), 640)
		prompt := locales.InstructionsCreatePrompt(name)
		if d.detected {
			prompt = locales.InstructionsStarterDetected()
		}
		ui.Column(c).Children(func() {
			dialogHeader(c, locales.InstructionsCreateTitle(name), prompt, "project-instructions-x", func() { d.open = false })
			ui.Column(c).Padding(16, dialogPadX).Gap(10).Children(func() {
				ui.Text(c, tilde(path, a.Home)).Font(FontMono).FontSize(12)
				ui.TextArea(c.Key("project-instructions-text"), &d.text).Height(240).Font(FontMono).Label(locales.InstructionsCreateTitle(name))
			})
			dialogFooter(c, func() {
				ui.Button(c, locales.Cancel()).Height(controlHeight).OnClick(func() { d.open = false })
				ui.PrimaryButton(c, locales.GlobalInstructionsPlan()).Height(controlHeight).Disabled(strings.TrimSpace(d.text) == "").OnClick(func() {
					d.open = false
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

func (a *App) instructionsView(c *ui.Context, p page) {
	ui.Column(c).Fill().Children(func() {
		a.headerWith(c, p.title(), p.subtitle(), headerExtras{
			help: func() {
				helpSection(c, locales.InstructionsTitle(), "", true, func() {
					helpRow(c, "", locales.InstructionsScope(), true)
				})
			},
		})
		pal := Colors(c.Theme())
		globalAgents := a.globalInstructionAgents()
		if len(a.Projects) == 0 && len(globalAgents) == 0 {
			ui.Column(c).Grow(1).Padding(20, 28, 24, 28).Gap(16).Children(func() {
				a.sharedInstructionsBanner(c)
				listFrame(c, func() { a.noProjects(c, locales.InstructionsEmpty()) })
			})
			return
		}
		query := strings.ToLower(strings.TrimSpace(a.instructionsQuery))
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
		searchHeader := func() {
			ui.SearchField(c.Key("instructions-search"), &a.instructionsQuery).Bind(&a.filterField).
				Placeholder(locales.InstructionsSearch()).Height(controlHeight).FillWidth()
		}
		listBody := func() {
			ui.Column(c).Gap(12).Children(func() {
				if query != "" && len(shownGlobal) == 0 && len(shownProjects) == 0 {
					groupIsland(c, "instructions-none", func() {
						cardNote(c, locales.NothingMatches())
					})
					return
				}
				if len(visibleGlobal) > 0 {
					groupIsland(c, "instructions-global", func() {
						groupIslandHeader(c, nil, locales.InstructionsGlobal(), func() {
							ui.Text(c, strconv.Itoa(len(shownGlobal))).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
						})
						for i := range visibleGlobal {
							ag := visibleGlobal[i]
							selected := chosenAgent != nil && chosenAgent.ID == ag.ID
							title := agentTitle(ag.ID)
							path := ag.Instructions.Native.Path
							if path == "" {
								path = ag.Instructions.Shared.Path
							}
							e := ui.ButtonBase(c.Key("instructions:agent:"+ag.ID)).Padding(9, 16).Gap(10).AlignItems(ui.Center).Label(title)
							if i > 0 {
								e.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
							}
							if selected {
								e.Background(pal.ActiveRow)
							} else if e.Hovered() {
								e.Background(pal.RowHover)
							}
							e.Children(func() {
								ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
									ui.Text(c, title).FontSize(13.5).SingleLine()
									clipped(c, tilde(path, a.Home)).Font(FontMono).FontSize(11).TextColor(c.Theme().TextMuted)
								})
								ui.Text(c, globalInstructionState(ag.Instructions.State)).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
							})
							if e.Clicked() {
								a.instructionsChosen = "agent:" + ag.ID
							}
						}
						if hiddenGlobalCount > 0 {
							moreLabel := locales.PkgShowMore(hiddenGlobalCount)
							more := ui.ButtonBase(c.Key("instructions:more-global")).Padding(8, 16).Gap(6).AlignItems(ui.Center).
								BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Label(moreLabel).OnClick(func() {
								a.instructionsShowAllGlobal = true
							})
							if more.Hovered() {
								more.Background(pal.RowHover)
							}
							more.Children(func() {
								ui.Text(c, moreLabel).FontSize(12).TextColor(c.Theme().TextMuted).Grow(1).SingleLine()
								ui.Icon(c, Icon("chevron-down")).Size(13, 13).TextColor(pal.TextFaint)
							})
						}
					})
				}
				if len(shownProjects) > 0 || (len(a.Projects) == 0 && query == "") {
					groupIsland(c, "instructions-projects", func() {
						groupIslandHeader(c, nil, locales.InstructionsProjects(), func() {
							ui.Text(c, strconv.Itoa(len(shownProjects))).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
						})
						if len(a.Projects) == 0 && query == "" {
							a.noProjects(c, locales.InstructionsEmpty())
						}
						for i := range shownProjects {
							pr := shownProjects[i]
							selected := chosenProject != nil && chosenProject.Dir == pr.Dir
							e := ui.ButtonBase(c.Key("instructions:"+pr.Dir)).Padding(9, 16).Gap(10).AlignItems(ui.Center).Label(filepath.Base(pr.Dir))
							if i > 0 {
								e.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
							}
							if selected {
								e.Background(pal.ActiveRow)
							} else if e.Hovered() {
								e.Background(pal.RowHover)
							}
							e.Children(func() {
								ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
									ui.Text(c, filepath.Base(pr.Dir)).FontSize(13.5).SingleLine()
									clipped(c, tilde(pr.Dir, a.Home)).Font(FontMono).FontSize(11).TextColor(c.Theme().TextMuted)
								})
								ui.Text(c, instructionProjectState(pr.Instructions)).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
							})
							if e.Clicked() {
								a.instructionsChosen = "project:" + pr.Dir
							}
						}
					})
				}
			})
		}
		if narrow(c) {
			a.canvasScroll(c, "instructions-narrow-scroll", func() {
				ui.Column(c).Gap(14).Padding(20, 28, 24, 28).Children(func() {
					a.sharedInstructionsBanner(c)
					searchHeader()
					listBody()
					switch {
					case chosenAgent != nil:
						ui.Column(c).Gap(12).Children(func() {
							a.globalInstructionsCard(c, chosenAgent.ID, chosenAgent.Instructions)
							a.globalInstructionMarkdownCard(c, chosenAgent.ID, chosenAgent.Instructions)
						})
					case chosenProject != nil:
						a.instructionDetail(c, *chosenProject)
					}
				})
			})
			return
		}
		ui.Column(c).Grow(1).MinHeight(0).Gap(14).Padding(20, 28, 24, 28).Children(func() {
			a.sharedInstructionsBanner(c)
			ui.Row(c).Grow(1).MinHeight(0).Gap(18).AlignItems(ui.Stretch).Children(func() {
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).MinHeight(0).Gap(12).Children(func() {
					ui.Box(c).Shrink(0).Children(searchHeader)
					a.canvasScroll(c, "instructions-list-scroll", listBody)
				})
				switch {
				case chosenAgent != nil:
					ag := *chosenAgent
					ui.Scroll(c.Key("instructions-detail-scroll")).Width(422).Shrink(0).MinHeight(0).Children(func() {
						ui.Column(c).Gap(12).Children(func() {
							a.globalInstructionsCard(c, ag.ID, ag.Instructions)
							a.globalInstructionMarkdownCard(c, ag.ID, ag.Instructions)
						})
					})
				case chosenProject != nil:
					pr := *chosenProject
					a.instructionDetailIsland(c, pr)
				}
			})
		})
	})
}

func (a *App) instructionMarkdownBody(c *ui.Context, key, text string) {
	if strings.TrimSpace(text) == "" {
		cardNote(c, locales.InstructionsPreviewEmpty())
		return
	}
	const maxPreviewRunes = 4000
	runes := []rune(text)
	if len(runes) > maxPreviewRunes {
		text = string(runes[:maxPreviewRunes]) + "\n…"
	}
	pal := Colors(c.Theme())
	ui.Column(c.Key(key)).Padding(8, 16, 12, 16).Children(func() {
		a.containScroll("inst-md:"+key, ui.Scroll(c.Key("inst-md-scroll:"+key))).MaxHeight(280).Radius(8).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
			ui.Column(c).Padding(10, 12).Children(func() {
				markdown.View(c, text, &a.markdown)
			})
		})
	})
}

func (a *App) instructionDetailIsland(c *ui.Context, p projects.Project) {
	title, aside, body := a.instructionDetailParts(c, p)
	pal := Colors(c.Theme())
	scrollIslandSized(c, ui.Column(c).Width(422).Shrink(0), "instructions-detail-scroll", func() {
		ui.Row(c).Gap(8).Padding(13, 16).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			ui.Text(c, title).FontSize(13.5).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
			if aside != "" {
				ui.Text(c, aside).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Shrink(0).SingleLine()
			}
		})
	}, body, nil)
}

func (a *App) instructionDetail(c *ui.Context, p projects.Project) {
	title, aside, body := a.instructionDetailParts(c, p)
	listCard(c, title, aside, body)
}

func (a *App) instructionDetailParts(c *ui.Context, p projects.Project) (string, string, func()) {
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
			listRow(c, f.name, true, tilde(fullPath, a.Home), func() {
				if tok > 0 {
					ui.Text(c, locales.InstructionsTokensApprox(usageCompactTokens(int64(tok)))).
						Font(FontMono).FontSize(11).TextColor(Colors(c.Theme()).TextFaint).Shrink(0).SingleLine()
				}
				if a.canOpenFile() && iconButton(c.Key("inst-open:"+fullPath), "external-link", locales.OpenInEditor()).Clicked() {
					a.openFile(c, fullPath)
				}
			})
			if f.file.Err != "" {
				cardNote(c, f.file.Err)
			} else {
				a.instructionMarkdownBody(c, "proj-md:"+f.name, f.file.Text)
			}
		}
		if state == "different" {
			pal := Colors(c.Theme())
			ui.Column(c).Gap(6).Padding(10, 16).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				ui.Text(c, locales.InstructionsDiffTitle()).FontSize(12).FontWeight(600).TextColor(c.Theme().TextMuted)
				if len(in.Agents.Text) > 32*1024 || len(in.Claude.Text) > 32*1024 || strings.Count(in.Agents.Text, "\n") > 500 || strings.Count(in.Claude.Text, "\n") > 500 {
					ui.Text(c, locales.GlobalInstructionsTextLimit()).FontSize(12).TextColor(c.Theme().TextMuted)
				} else {
					a.containScroll("inst-diff:"+p.Dir, ui.Scroll(c.Key("inst-diff-scroll:"+p.Dir))).MaxHeight(280).Children(func() {
						diff := (ops.FileEdit{Before: in.Agents.Text, After: in.Claude.Text}).PreviewDiff()
						compareDiffCard(c, "AGENTS.md ↔ CLAUDE.md", diff)
					})
				}
			})
		}
		if state == "agents" {
			cardNote(c, locales.InstructionsReviewAgents())
		} else {
			cardNote(c, locales.InstructionsReviewText())
		}
		canConnect := a.BuildPlan != nil && state != "missing" && state != "linked" && state != "unreadable" && !in.Agents.Link && !in.Claude.Link
		canCreate := a.BuildPlan != nil && !in.Agents.Exists && in.Agents.Err == ""
		if canConnect || canCreate {
			ui.Row(c).Gap(8).Padding(12, 16).Wrap().Children(func() {
				if canConnect {
					if ui.Button(c.Key("instructions-connect:"+p.Dir), instructionConnectLabel(state)).Height(controlHeight).Clicked() {
						a.connectInstructions(p.Dir)
					}
				}
				if canCreate {
					if hasDetectedProjectStack(p) {
						if ui.PrimaryButton(c.Key("instructions-generate:"+p.Dir), locales.InstructionsGenerateStarter()).Height(controlHeight).Clicked() {
							a.openGenerateProjectInstructions(p)
						}
					}
					if ui.Button(c.Key("instructions-create:"+p.Dir), locales.InstructionsCreate()).Height(controlHeight).Clicked() {
						a.openCreateProjectInstructions(p.Dir)
					}
				}
			})
		}
	}
}
