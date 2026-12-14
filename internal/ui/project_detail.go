package ui

import (
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/locales"
)

// projectHeaderActions renders the interactive Git branch pill and compact
// icon-only quick actions (Workspace preset split control, Editor, Terminal,
// README) with tooltips before the overflow menu.
func (a *App) projectHeaderActions(c *ui.Context, p projects.Project) {
	t := c.Theme()
	pal := Colors(t)

	if p.Git != nil && p.Git.Branch != "" {
		a.projectGitPill(c, p)
		ui.Box(c).Size(1, 16).Background(pal.Line)
	}

	a.projectWorkspaceHeaderControl(c, p)

	hasRight := a.canOpenFile() || a.OpenTerminalInDir != nil
	if hasRight {
		ui.Box(c).Size(1, 16).Background(pal.Line)
	}

	quickBtn := func(key, icon, fullLabel string, onClick func()) {
		ui.Button(c.Key(key), "").Size(controlHeight, controlHeight).Padding(0).
			Label(fullLabel).Tooltip(fullLabel).OnClick(onClick).Children(func() {
			ui.Icon(c, Icon(icon)).Size(14, 14).TextColor(t.TextMuted)
		})
	}
	if a.canOpenFile() {
		quickBtn("project-open-editor", "external-link", locales.OpenInEditor(), func() {
			a.openFile(c, p.Dir)
		})
	}
	if a.OpenTerminalInDir != nil {
		dir := p.Dir
		quickBtn("project-open-terminal", "terminal", locales.ProjectOpenTerminal(), func() {
			a.OpenTerminalInDir(dir, func(err error) {
				if err != nil {
					a.planErr = err.Error()
				}
			})
		})
	}
	if p.Readme != "" && a.canOpenFile() {
		readmePath := filepath.Join(p.Dir, p.Readme)
		quickBtn("project-open-readme", "book-open", locales.ProjectOpenReadme(p.Readme), func() {
			a.openFile(c, readmePath)
		})
	}
}

func (a *App) projectServicesCount(p projects.Project) int {
	n := len(p.Scripts) + len(p.Databases) + a.projectRunningCounts(p) + len(a.projectComposeContainers(p)) + len(composeProjects(p))
	if _, linked := a.KubeLinks[p.Dir]; linked || len(p.Kube) > 0 {
		n++
	}
	return n
}

func (a *App) projectAICount(p projects.Project) int {
	return len(p.Skills) + len(p.MCP) + len(p.Rules) + len(p.Hooks)
}

func (a *App) projectTabs(c *ui.Context, p projects.Project, statuses []projects.Status) {
	if p.Git != nil {
		a.ensureWorktreesLoaded(p.Dir, false)
	}
	runningN := a.projectRunningCounts(p) + len(a.projectComposeContainers(p))
	envIssues := projectEnvIssueCount(p, statuses)
	wtN := a.projectWorktreeCount(p.Dir)
	wtBadge := ""
	if wtN > 1 {
		wtBadge = strconv.Itoa(wtN)
	}
	aiN := a.projectAICount(p)
	if aiN == 0 {
		aiN = len(p.AI)
	}
	countStr := func(n int) string {
		if n <= 0 {
			return ""
		}
		return strconv.Itoa(n)
	}
	warnIdx := -1
	if envIssues > 0 {
		warnIdx = 1
	}
	row := ui.Row(c).Gap(12).AlignItems(ui.Center)
	if narrow(c) {
		row.Wrap()
	}
	row.Children(func() {
		tabs := []segment{
			{locales.ProjectTabRun(), countStr(runningN)},
			{locales.ProjectTabEnvironment(), countStr(envIssues)},
			{locales.ProjectTabWorktrees(), wtBadge},
			{locales.SectionAI(), countStr(aiN)},
		}
		if match, ok := a.projectForgeMatch(p); ok {
			forgeBadge := ""
			if match.Connected && a.forge.repo.hostID == match.Host.ID && a.forge.repo.repo == match.Remote.RepoPath && len(a.forge.repo.prs) > 0 {
				forgeBadge = strconv.Itoa(len(a.forge.repo.prs))
			}
			tabs = append(tabs, segment{forgeProviderTitle(match.Kind), forgeBadge})
		}
		segmentsWithWarn(c, "project-detail-tabs", &a.projectTab, tabs, warnIdx)
	})
}

func (a *App) projectRunTab(c *ui.Context, p projects.Project) {
	hasCompose := len(composeProjects(p)) > 0
	hasProcesses := a.projectRunningCounts(p) > 0 || (!hasCompose && len(a.projectComposeContainers(p)) > 0)
	hasScripts := len(p.Scripts) > 0

	a.projectLocalDomainCard(c, p)

	if hasCompose {
		a.projectDockerCard(c, p)
	}
	if hasProcesses {
		a.projectRunningCard(c, p)
	}
	if hasScripts {
		a.projectScriptsCard(c, p)
	}
	if !hasCompose && !hasProcesses && !hasScripts {
		listCard(c, locales.ProjectTabRun(), "", func() {
			cardNote(c, locales.ProjectServicesEmpty())
		})
	}
}

func (a *App) projectEnvironmentTab(c *ui.Context, p projects.Project, statuses []projects.Status) {
	if banner := problemBanner(statuses); banner.Title != "" {
		warningBanner(c, banner.Title, banner.Meta, nil)
	}
	if len(statuses) > 0 {
		a.requirementTable(c, p, statuses)
	}
	a.projectEnvCard(c, p)

	hasVolumesOrDirs := len(composeProjects(p)) > 0 || len(p.Installs) > 0
	hasDB := len(p.Databases) > 0
	hasAPI := len(p.HTTPFiles) > 0 || len(p.OpenAPIFiles) > 0
	_, kubeLinked := a.KubeLinks[p.Dir]
	hasKube := kubeLinked || len(p.Kube) > 0

	renderLeft := func() {
		if hasVolumesOrDirs {
			a.projectVolumesCard(c, p)
		}
		if hasAPI {
			a.projectAPIFilesCard(c, p)
		}
		a.filesCard(c, p)
	}
	renderRight := func() {
		if hasDB {
			a.projectDatabasesCard(c, p)
		}
		if hasKube {
			a.projectKubeCard(c, p)
		}
	}

	if narrow(c) || (!hasDB && !hasKube) {
		renderLeft()
		renderRight()
		return
	}
	ui.Row(c).Gap(16).AlignItems(ui.Start).Children(func() {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(16).Children(renderLeft)
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(16).Children(renderRight)
	})
}

func (a *App) projectAPIFilesCard(c *ui.Context, p projects.Project) {
	t := c.Theme()
	pal := Colors(t)
	projName := filepath.Base(p.Dir)
	titledGroupIsland(c, "project-api-files", nil, locales.ApiProjectAPIFiles(), func() {
		total := len(p.HTTPFiles) + len(p.OpenAPIFiles)
		ui.Text(c, strconv.Itoa(total)).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
	}, func() {
		for i, rel := range p.HTTPFiles {
			full := filepath.Join(p.Dir, filepath.FromSlash(rel))
			item := apiSourceItem{
				id:         "http:" + full,
				kind:       apiSourceHTTPFile,
				name:       projName + " · " + filepath.Base(rel),
				subtitle:   tilde(full, a.Home),
				projectDir: p.Dir,
				filePath:   full,
				envID:      "local",
			}
			navListRow(c, "proj-http:"+rel, rel, ".http", locales.ApiTitle(), func() {
				a.openAPISource(item)
			})
			if i < len(p.HTTPFiles)-1 || len(p.OpenAPIFiles) > 0 {
				ui.Box(c).Height(1).FillWidth().Background(pal.Line)
			}
		}
		for i, rel := range p.OpenAPIFiles {
			full := filepath.Join(p.Dir, filepath.FromSlash(rel))
			item := apiSourceItem{
				id:         "openapi:" + full,
				kind:       apiSourceOpenAPI,
				name:       projName + " · " + filepath.Base(rel),
				subtitle:   tilde(full, a.Home),
				projectDir: p.Dir,
				filePath:   full,
				envID:      "local",
			}
			navListRow(c, "proj-oa:"+rel, rel, "OpenAPI", locales.ApiTitle(), func() {
				a.openAPISource(item)
			})
			if i < len(p.OpenAPIFiles)-1 {
				ui.Box(c).Height(1).FillWidth().Background(pal.Line)
			}
		}
	})
	_ = t
}

func (a *App) projectAITab(c *ui.Context, p projects.Project) {
	a.projectSkillsCard(c, p)
	a.projectMCPCard(c, p)
	a.projectInstructionsCard(c, p)
	a.projectAccessCard(c, p)
}

func (a *App) projectSkillsCard(c *ui.Context, p projects.Project) {
	t := c.Theme()
	pal := Colors(t)
	foundIDs := a.foundIDs()
	ui.Column(c.Key("project-ai-skills-section")).Gap(6).Children(func() {
		ui.Row(c).Gap(8).Padding(0, 4).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Text(c, locales.SkillsTitle()).FontSize(13.5).FontWeight(600).TextColor(t.Text).SingleLine()
			if len(p.Skills) > 0 {
				ui.Text(c, strconv.Itoa(len(p.Skills))).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
			}
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			if a.BuildPlan != nil {
				ui.Button(c.Key("project-skill-create"), locales.SkillCreateButton()).Height(controlHeight).OnClick(func() {
					a.openSkillCreate(p.Dir)
				})
				if a.LoadCatalog != nil || a.SearchSkillsSh != nil {
					ui.Button(c.Key("project-skill-install"), locales.ProjectSkillsInstall()).Height(controlHeight).OnClick(func() {
						a.openSkillCatalogForProject(p.Dir)
					})
				}
			}
			pageLinkAction(c, "project-skills-all", locales.ProjectSkillsOpenAll(), func() {
				a.skillScope = 2
				a.skillProject = p.Dir
				a.router.Push("/ai/skills")
			})
		})
		ui.Column(c.Key("project-ai-skills")).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
			ui.Column(c).Margin(-1, 0, 0, 0).Children(func() {
				if len(p.Skills) == 0 {
					cardNote(c, locales.ProjectSkillsEmpty())
					return
				}
				skills := slices.Clone(p.Skills)
				slices.SortStableFunc(skills, func(x, y inventory.Skill) int { return a.byTitle(x.Name, y.Name) })
				for _, sk := range skills {
					skill := sk
					key := skillKey(skill)
					ui.Column(c.Key("proj-skill:"+key)).Gap(8).Padding(10, 14).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
						ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
							openRow := ui.ButtonBase(c.Key("proj-skill-open:" + key)).Row().Grow(1).MinWidth(0).Gap(10).
								AlignItems(ui.Center).Label(skill.Name).OnClick(func() {
								a.skillScope = 2
								a.skillProject = p.Dir
								a.skillChosen = key
								a.router.Push("/ai/skills")
							})
							openRow.Children(func() {
								ui.Box(c).Size(27, 27).Shrink(0).Radius(7).Center().Background(pal.Subtle).
									BorderWidth(1).BorderColor(pal.Line).Children(func() {
									ui.Icon(c, Icon("book-open")).Size(14, 14).TextColor(t.TextMuted)
								})
								ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
									ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
										ui.Text(c, skill.Name).FontSize(13.5).FontWeight(500).SingleLine()
										if skill.Broken {
											aiTag(c, locales.TagBroken(), pal.WarningSoft, pal.WarningText)
										}
									})
									if skill.Description != "" {
										clipped(c, skill.Description).FontSize(11.5).TextColor(t.TextMuted)
									}
								})
							})
							if a.canOpenFile() && !skill.Broken {
								iconButton(c.Key("proj-skill-edit:"+key), "external-link", locales.OpenInEditor()).OnClick(func() {
									a.openFile(c, filepath.Join(skill.Dir, "SKILL.md"))
								})
							}
							if a.Shell != nil && !skill.Broken {
								iconButton(c.Key("proj-skill-dir:"+key), "folder-open", showInFolder()).OnClick(func() {
									a.Shell.ShowItemInFolder(skill.Dir)
								})
							}
						})
						if len(foundIDs) > 0 {
							ui.Row(c).Gap(10).Padding(0, 0, 0, 37).AlignItems(ui.Center).Wrap().Children(func() {
								for _, id := range foundIDs {
									if id == "aider" {
										continue
									}
									var via *inventory.SkillPath
									for j, sp := range skill.Paths {
										if slices.Contains(sp.Agents, id) {
											via = &skill.Paths[j]
											break
										}
									}
									ui.Row(c.Key("proj-skill-ag:"+key+":"+id)).Gap(6).Padding(4, 8).Radius(7).
										AlignItems(ui.Center).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
										agentLogo(c, id, 13)
										ui.Text(c, agentTitle(id)).FontSize(11.5).SingleLine()
										if via != nil {
											if via.Link {
												aiTag(c, locales.TagSymlink(), pal.Info.Alpha(0.12), pal.Info)
											} else {
												ui.Box(c).Shrink(0).Padding(2, 6).Radius(5).Background(pal.SuccessSoft).Tooltip(locales.SkillNativeHint()).Children(func() {
													ui.Text(c, locales.TagNative()).FontSize(10).FontWeight(500).TextColor(pal.SuccessText).SingleLine()
												})
											}
										}
										a.skillAgentControl(c, skill, id, via)
									})
								}
							})
						}
					})
				}
			})
		})
	})
}

func (a *App) projectMCPCard(c *ui.Context, p projects.Project) {
	t := c.Theme()
	pal := Colors(t)
	ui.Column(c.Key("project-ai-mcp-section")).Gap(6).Children(func() {
		ui.Row(c).Gap(8).Padding(0, 4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.McpTitle()).FontSize(13.5).FontWeight(600).TextColor(t.Text).SingleLine()
			if len(p.MCP) > 0 {
				ui.Text(c, strconv.Itoa(len(p.MCP))).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
			}
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			a.pageLink(c, "project-mcp-all", locales.ProjectMcpOpenAll(), "/ai/mcp")
		})
		ui.Column(c.Key("project-ai-mcp")).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
			ui.Column(c).Margin(-1, 0, 0, 0).Children(func() {
				if len(p.MCP) == 0 {
					cardNote(c, locales.ProjectMcpEmpty())
					return
				}
				for i, s := range p.MCP {
					caption := launch(s)
					if s.Agent != "" {
						if caption != "" {
							caption = agentTitle(s.Agent) + " · " + caption
						} else {
							caption = agentTitle(s.Agent)
						}
					}
					listRow(c, s.Name, false, caption, func() {
						if s.PlainSecret() {
							aiTag(c, locales.McpSecretTitle(), pal.WarningSoft, pal.WarningText)
						}
						switch {
						case s.Disabled:
							chip(c, pal.TextFaint, pal.Muted, t.TextMuted, locales.TagOff())
						case s.Missing:
							chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.CommandMissing())
						default:
							chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, s.Transport)
						}
						if s.File != "" && a.canOpenFile() {
							cfg := s.File
							iconButton(c.Key("proj-mcp-open:"+strconv.Itoa(i)), "external-link", locales.OpenInEditor()).OnClick(func() {
								a.openFile(c, cfg)
							})
						}
					})
				}
			})
		})
	})
}

func (a *App) projectInstructionsCard(c *ui.Context, p projects.Project) {
	t := c.Theme()
	pal := Colors(t)
	state := p.Instructions.State()
	canConnect := a.BuildPlan != nil && (state == "agents" || state == "claude" || state == "same")
	stateChip := func() {
		switch state {
		case "linked", "same":
			chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, instructionProjectState(p.Instructions))
		case "different", "unreadable":
			chip(c, t.Warning, pal.WarningSoft, pal.WarningText, instructionProjectState(p.Instructions))
		default:
			chip(c, pal.TextFaint, pal.Muted, t.TextMuted, instructionProjectState(p.Instructions))
		}
	}
	ui.Column(c.Key("project-ai-instructions-section")).Gap(6).Children(func() {
		ui.Row(c).Gap(8).Padding(0, 4).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Text(c, locales.InstructionsTitle()).FontSize(13.5).FontWeight(600).TextColor(t.Text).SingleLine()
			if state != "none" || len(p.AI) > 0 {
				stateChip()
			}
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			if canConnect {
				ui.Button(c.Key("project-instr-connect"), instructionConnectLabel(state)).Height(controlHeight).OnClick(func() {
					a.connectInstructions(p.Dir)
				})
			}
			pageLinkAction(c, "project-instr-open", locales.ProjectInstructionsOpen(), func() {
				a.instructionsChosen = p.Dir
				a.router.Push(instructionsPage)
			})
		})
		ui.Column(c.Key("project-ai-instructions")).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
			ui.Column(c).Margin(-1, 0, 0, 0).Children(func() {
				if state == "none" && len(p.AI) == 0 {
					cardNote(c, instructionProjectState(p.Instructions))
					return
				}
				for _, f := range p.AI {
					name := f
					full := filepath.Join(p.Dir, filepath.FromSlash(name))
					listRow(c, name, false, aiFileCaption(name), func() {
						if p.Dir == "" {
							return
						}
						switch name {
						case ".claude", ".agents", ".agent", "_agents", "_agent", ".cursor":
							if a.Shell != nil {
								iconButton(c.Key("proj-ai-tab-open:"+name), "folder-open", showInFolder()).OnClick(func() {
									if err := a.Shell.OpenPath(full); err != nil {
										c.Toast(locales.OpenFailed(tilde(full, a.Home), err.Error()))
									}
								})
							}
						default:
							if a.canOpenFile() {
								iconButton(c.Key("proj-ai-tab-open:"+name), "external-link", locales.OpenInEditor()).OnClick(func() {
									a.openFile(c, full)
								})
							}
						}
					})
				}
			})
		})
	})
}

// projectAccessCard shows project-level agent permissions (allow/ask/deny) and
// hooks in a compact standalone card, separate from prose instructions.
func (a *App) projectAccessCard(c *ui.Context, p projects.Project) {
	if len(p.Rules) == 0 && len(p.Hooks) == 0 {
		return
	}
	t := c.Theme()
	pal := Colors(t)

	type ruleGroup struct {
		agent            string
		file             string
		allow, ask, deny int
		total            int
	}
	var ruleGroups []ruleGroup
	ruleIndex := map[string]int{}
	var seenAgents []string
	recordAgent := func(id string) {
		if id != "" && !slices.Contains(seenAgents, id) {
			seenAgents = append(seenAgents, id)
		}
	}
	for _, r := range p.Rules {
		recordAgent(r.Agent)
		k := r.Agent + "\x00" + r.File
		idx, ok := ruleIndex[k]
		if !ok {
			idx = len(ruleGroups)
			ruleIndex[k] = idx
			ruleGroups = append(ruleGroups, ruleGroup{agent: r.Agent, file: r.File})
		}
		g := &ruleGroups[idx]
		g.total++
		switch r.Kind {
		case inventory.RuleAllow:
			g.allow++
		case inventory.RuleAsk:
			g.ask++
		case inventory.RuleDeny:
			g.deny++
		}
	}

	type hookGroup struct {
		agent string
		file  string
		total int
	}
	var hookGroups []hookGroup
	hookIndex := map[string]int{}
	for _, h := range p.Hooks {
		recordAgent(h.Agent)
		k := h.Agent + "\x00" + h.File
		idx, ok := hookIndex[k]
		if !ok {
			idx = len(hookGroups)
			hookIndex[k] = idx
			hookGroups = append(hookGroups, hookGroup{agent: h.Agent, file: h.File})
		}
		hookGroups[idx].total++
	}

	targetRoute := "/ai/agents"
	if len(seenAgents) == 1 && slices.ContainsFunc(a.agents(), func(ag inventory.Agent) bool { return ag.ID == seenAgents[0] }) {
		targetRoute = agentPath(seenAgents[0])
	}

	ui.Column(c.Key("project-ai-access-section")).Gap(6).Children(func() {
		ui.Row(c).Gap(8).Padding(0, 4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.ProjectRulesTitle()).FontSize(13.5).FontWeight(600).TextColor(t.Text).SingleLine()
			ui.Text(c, strconv.Itoa(len(p.Rules)+len(p.Hooks))).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			a.pageLink(c, "project-access-open", locales.ProjectAgentsOpen(), targetRoute)
		})
		ui.Column(c.Key("project-ai-access")).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
			ui.Column(c).Margin(-1, 0, 0, 0).Children(func() {
				for i, g := range ruleGroups {
					title := locales.ProjectRulesTitle()
					if g.agent != "" {
						title = agentTitle(g.agent)
					}
					var parts []string
					if rel := projectRelPath(p.Dir, g.file, a.Home); rel != "" {
						parts = append(parts, rel)
					}
					if g.allow > 0 {
						parts = append(parts, locales.ProjectRulesAllow(g.allow))
					}
					if g.ask > 0 {
						parts = append(parts, locales.ProjectRulesAsk(g.ask))
					}
					if g.deny > 0 {
						parts = append(parts, locales.ProjectRulesDeny(g.deny))
					}
					if g.allow == 0 && g.ask == 0 && g.deny == 0 {
						parts = append(parts, locales.ProjectRulesCount(g.total))
					}
					file := g.file
					listRow(c, title, false, strings.Join(parts, " · "), func() {
						if file != "" && a.canOpenFile() {
							iconButton(c.Key("proj-rule-open:"+strconv.Itoa(i)), "external-link", locales.OpenInEditor()).OnClick(func() {
								a.openFile(c, file)
							})
						}
					})
				}
				for i, g := range hookGroups {
					title := locales.HooksCard()
					if g.agent != "" {
						title = agentTitle(g.agent) + " · " + locales.HooksCard()
					}
					var parts []string
					if rel := projectRelPath(p.Dir, g.file, a.Home); rel != "" {
						parts = append(parts, rel)
					}
					parts = append(parts, locales.ProjectHooksCount(g.total))
					file := g.file
					listRow(c, title, false, strings.Join(parts, " · "), func() {
						if file != "" && a.canOpenFile() {
							iconButton(c.Key("proj-hook-open:"+strconv.Itoa(i)), "external-link", locales.OpenInEditor()).OnClick(func() {
								a.openFile(c, file)
							})
						}
					})
				}
			})
		})
	})
}

func projectRelPath(projectDir, file, home string) string {
	if file == "" {
		return ""
	}
	if projectDir != "" {
		if rel, err := filepath.Rel(projectDir, file); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	return tilde(file, home)
}

// projectDatabaseStartPlan finds a stopped local service matching ref.Kind
// that Hearth can start directly.
func (a *App) projectDatabaseStartPlan(ref projects.DatabaseReference, servers []inventory.Database) (ops.Plan, bool) {
	for _, db := range servers {
		if db.Kind != ref.Kind || db.Status != "stopped" || db.Source == "docker" || db.Service == "" {
			continue
		}
		if plan, ok := a.servicePlan(db); ok {
			return plan, true
		}
	}
	return ops.Plan{}, false
}

func portsPathWithFilter(filter string) string {
	if filter == "" {
		return portsPage
	}
	return portsPage + "?filter=" + url.QueryEscape(filter)
}
