package ui

import (
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/locales"
)

// projectHeaderActions renders the interactive Git branch pill and compact
// icon-only quick actions (Workspace preset split control, Editor, Terminal,
// README) with tooltips before the overflow menu.
func (a *App) projectHeaderActions(p projects.Project) {
	if p.Git != nil && p.Git.Branch != "" {
		a.projectGitPill(p)
		ui.Box().Style(style.Width(1), style.Height(16), style.Background(pal.Line))
	}

	a.projectWorkspaceHeaderControl(p)

	hasRight := a.canOpenFile() || a.OpenTerminalInDir != nil
	if hasRight {
		ui.Box().Style(style.Width(1), style.Height(16), style.Background(pal.Line))
	}

	quickBtn := func(key, icon, fullLabel string, onClick func()) {
		ui.Button("").Key(key).Style(style.Width(controlHeight), style.Height(controlHeight), style.Padding(0)).
			Label(fullLabel).Tooltip(fullLabel).OnClick(onClick).Children(func() {
			ui.Icon(Icon(icon)).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
		})
	}
	if a.canOpenFile() {
		quickBtn("project-open-editor", "external-link", locales.OpenInEditor(), func() {
			a.openFile(p.Dir)
		})
	}
	if a.OpenTerminalInDir != nil {
		dir := p.Dir
		quickBtn("project-open-terminal", "terminal", locales.ProjectOpenTerminal(), func() {
			a.OpenTerminalInDir(dir, func(err error) {
				if err != nil {
					a.planErr = err.Error()
					a.Notify()
				}
			})
		})
	}
	if p.Readme != "" && a.canOpenFile() {
		readmePath := filepath.Join(p.Dir, p.Readme)
		quickBtn("project-open-readme", "book-open", locales.ProjectOpenReadme(p.Readme), func() {
			a.openFile(readmePath)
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

func (a *App) projectTabs(canonicalDir string, tabSig *ui.Signal[int]) {
	ui.Effect(func() {
		a.readSnap()
		ui.Untrack(func() struct{} {
			if idx := findProjectIndex(a.Projects, canonicalDir); idx >= 0 && a.Projects[idx].Git != nil {
				a.ensureWorktreesLoaded(a.Projects[idx].Dir, false)
			}
			return struct{}{}
		})
	})

	type tabStripState struct {
		runningN   int
		envIssues  int
		wtBadge    string
		aiN        int
		hasForge   bool
		runTitle   string
		envTitle   string
		wtTitle    string
		aiTitle    string
		forgeTitle string
		forgeBadge string
	}

	stripMemo := ui.NewMemo(func() tabStripState {
		a.readSnap()
		a.readGeneral()
		a.readDocker()
		a.readKube()
		a.readForge()

		idx := findProjectIndex(a.Projects, canonicalDir)
		if idx < 0 {
			return tabStripState{}
		}
		p := a.Projects[idx]
		statuses := projects.Resolve(p, a.Snapshot, a.nodeLines())
		wtN := a.projectWorktreeCount(p.Dir)
		wtBadge := ""
		if wtN > 1 {
			wtBadge = strconv.Itoa(wtN)
		}
		aiN := a.projectAICount(p)
		if aiN == 0 {
			aiN = len(p.AI)
		}
		st := tabStripState{
			runningN:  a.projectRunningCounts(p) + len(a.projectComposeContainers(p)),
			envIssues: projectEnvIssueCount(p, statuses),
			wtBadge:   wtBadge,
			aiN:       aiN,
			runTitle:  locales.ProjectTabRun(),
			envTitle:  locales.ProjectTabEnvironment(),
			wtTitle:   locales.ProjectTabWorktrees(),
			aiTitle:   locales.SectionAI(),
		}
		if match, ok := a.projectForgeMatch(p); ok {
			st.hasForge = true
			st.forgeTitle = forgeProviderTitle(match.Kind)
			if match.Connected && a.forge.repo.hostID == match.Host.ID && a.forge.repo.repo == match.Remote.RepoPath && len(a.forge.repo.prs) > 0 {
				st.forgeBadge = strconv.Itoa(len(a.forge.repo.prs))
			}
		}
		return st
	})

	countStr := func(n int) string {
		if n <= 0 {
			return ""
		}
		return strconv.Itoa(n)
	}

	ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Wrap(narrowReader())).Children(func() {
		ui.DynamicOn(stripMemo.Get, func(st tabStripState) {
			warnIdx := -1
			if st.envIssues > 0 {
				warnIdx = 1
			}
			tabs := []segment{
				{st.runTitle, countStr(st.runningN)},
				{st.envTitle, countStr(st.envIssues)},
				{st.wtTitle, st.wtBadge},
				{st.aiTitle, countStr(st.aiN)},
			}
			if st.hasForge {
				tabs = append(tabs, segment{st.forgeTitle, st.forgeBadge})
			}
			segmentsWithWarn("project-detail-tabs", tabSig, tabs, warnIdx)
		})
	})
}

func (a *App) projectRunTab(p projects.Project) {
	hasCompose := len(composeProjects(p)) > 0
	hasScripts := len(p.Scripts) > 0

	a.projectLocalDomainCard(p)

	if hasCompose {
		a.projectDockerCard(p)
	}
	a.projectRunningCard(p)
	if hasScripts {
		a.projectScriptsCard(p)
	}
	if !hasCompose && !hasScripts {
		ui.Show(func() bool {
			a.readGeneral()
			a.readSnap()
			a.readDocker()
			a.readKube()
			return a.projectRunningCounts(p) == 0 && len(a.projectComposeContainers(p)) == 0
		}, func() {
			listCard(locales.ProjectTabRun(), "", func() {
				cardNote(locales.ProjectServicesEmpty())
			})
		})
	}
}

func (a *App) projectEnvironmentTab(p projects.Project, statuses []projects.Status) {
	if banner := problemBanner(statuses); banner.Title != "" {
		warningBanner(banner.Title, banner.Meta, nil)
	}
	if len(statuses) > 0 {
		a.requirementTable(p, statuses)
	}
	a.projectEnvCard(p)

	hasVolumesOrDirs := len(composeProjects(p)) > 0 || len(p.Installs) > 0
	hasDB := len(p.Databases) > 0
	hasAPI := len(p.HTTPFiles) > 0 || len(p.OpenAPIFiles) > 0
	_, kubeLinked := a.KubeLinks[p.Dir]
	hasKube := kubeLinked || len(p.Kube) > 0

	renderLeft := func() {
		if hasVolumesOrDirs {
			a.projectVolumesCard(p)
		}
		if hasAPI {
			a.projectAPIFilesCard(p)
		}
		a.filesCard(p)
	}
	renderRight := func() {
		if hasDB {
			a.projectDatabasesCard(p)
		}
		if hasKube {
			a.projectKubeCard(p)
		}
	}

	if !hasDB && !hasKube {
		renderLeft()
		return
	}
	ui.Show(narrowReader(), func() {
		renderLeft()
		renderRight()
	}, func() {
		ui.Row().Style(style.Gap(16), style.Align(style.Start)).Children(func() {
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(16)).Children(renderLeft)
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(16)).Children(renderRight)
		})
	})
}

func (a *App) projectAPIFilesCard(p projects.Project) {
	projName := filepath.Base(p.Dir)
	titledGroupIsland("project-api-files", nil, locales.ApiProjectAPIFiles(), func() {
		total := len(p.HTTPFiles) + len(p.OpenAPIFiles)
		ui.Text(strconv.Itoa(total)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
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
			navListRow("proj-http:"+rel, rel, ".http", locales.ApiTitle(), func() {
				a.openAPISource(item)
			})
			if i < len(p.HTTPFiles)-1 || len(p.OpenAPIFiles) > 0 {
				ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(pal.Line))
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
			navListRow("proj-oa:"+rel, rel, "OpenAPI", locales.ApiTitle(), func() {
				a.openAPISource(item)
			})
			if i < len(p.OpenAPIFiles)-1 {
				ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(pal.Line))
			}
		}
	})
}

func (a *App) projectAITab(p projects.Project) {
	a.projectSkillsCard(p)
	a.projectMCPCard(p)
	a.projectInstructionsCard(p)
	a.projectAccessCard(p)
}

func (a *App) projectSkillsCard(p projects.Project) {
	foundIDs := a.foundIDs()
	ui.Column().Key("project-ai-skills-section").Style(style.Gap(6)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Padding(0, 4), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Text(locales.SkillsTitle()).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
			if len(p.Skills) > 0 {
				ui.Text(strconv.Itoa(len(p.Skills))).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
			}
			ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
			if a.BuildPlan != nil {
				ui.Button(locales.SkillCreateButton()).Key("project-skill-create").Style(style.Height(controlHeight)).OnClick(func() {
					a.openSkillCreate(p.Dir)
				})
				if a.LoadCatalog != nil || a.SearchSkillsSh != nil {
					ui.Button(locales.ProjectSkillsInstall()).Key("project-skill-install").Style(style.Height(controlHeight)).OnClick(func() {
						a.openSkillCatalogForProject(p.Dir)
					})
				}
			}
			pageLinkAction("project-skills-all", locales.ProjectSkillsOpenAll(), func() {
				a.skillScope = 2
				a.skillProject = p.Dir
				a.NotifyAI()
				a.Go("/ai/skills")
			})
		})
		ui.Column().Key("project-ai-skills").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
			ui.Column().Style(style.Margin(-1, 0, 0, 0)).Children(func() {
				if len(p.Skills) == 0 {
					cardNote(locales.ProjectSkillsEmpty())
					return
				}
				skills := slices.Clone(p.Skills)
				slices.SortStableFunc(skills, func(x, y inventory.Skill) int { return a.byTitle(x.Name, y.Name) })
				for _, sk := range skills {
					skill := sk
					key := skillKey(skill)
					ui.Column().Key("proj-skill:"+key).Style(style.Gap(8), style.Padding(10, 14), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
						ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
							openRow := ui.ButtonBase().Key("proj-skill-open:"+key).Style(style.Direction(style.Horizontal), style.Grow(1), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Label(skill.Name).OnClick(func() {
								a.skillScope = 2
								a.skillProject = p.Dir
								a.skillChosen = key
								a.NotifyAI()
								a.Go("/ai/skills")
							})
							openRow.Children(func() {
								ui.Box().Style(style.Width(27), style.Height(27), style.NoShrink(true), style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
									ui.Icon(Icon("book-open")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
								})
								ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
									ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
										ui.Text(skill.Name).Style(style.FontSize(13.5), style.FontWeight(500), style.SingleLine(true))
										if skill.Broken {
											aiTag(locales.TagBroken(), pal.WarningSoft, pal.WarningText)
										}
									})
									if skill.Description != "" {
										clipped(skill.Description).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
									}
								})
							})
							if a.canOpenFile() && !skill.Broken {
								iconButton("external-link", locales.OpenInEditor()).OnClick(func() {
									a.openFile(filepath.Join(skill.Dir, "SKILL.md"))
								})
							}
							if a.Shell != nil && !skill.Broken {
								iconButton("folder-open", showInFolder()).OnClick(func() {
									a.Shell.ShowItemInFolder(skill.Dir)
								})
							}
						})
						if len(foundIDs) > 0 {
							ui.Row().Style(style.Gap(10), style.Padding(0, 0, 0, 37), style.Align(style.Center), style.Wrap(true)).Children(func() {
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
									ui.Row().Key("proj-skill-ag:"+key+":"+id).Style(style.Gap(6), style.Padding(4, 8), style.Radius(7), style.Align(style.Center), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
										agentLogo(id, 13)
										ui.Text(agentTitle(id)).Style(style.FontSize(11.5), style.SingleLine(true))
										if via != nil {
											if via.Link {
												aiTag(locales.TagSymlink(), pal.Info.Alpha(0.12), pal.Info)
											} else {
												ui.Box().Style(style.NoShrink(true), style.Padding(2, 6), style.Radius(5), style.Background(pal.SuccessSoft)).Tooltip(locales.SkillNativeHint()).Children(func() {
													ui.Text(locales.TagNative()).Style(style.FontSize(10), style.FontWeight(500), style.TextColor(pal.SuccessText), style.SingleLine(true))
												})
											}
										}
										a.skillAgentControl(skill, id, via)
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

func (a *App) projectMCPCard(p projects.Project) {
	ui.Column().Key("project-ai-mcp-section").Style(style.Gap(6)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Padding(0, 4), style.Align(style.Center)).Children(func() {
			ui.Text(locales.McpTitle()).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
			if len(p.MCP) > 0 {
				ui.Text(strconv.Itoa(len(p.MCP))).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
			}
			ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
			a.pageLink("project-mcp-all", locales.ProjectMcpOpenAll(), "/ai/mcp")
		})
		ui.Column().Key("project-ai-mcp").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
			ui.Column().Style(style.Margin(-1, 0, 0, 0)).Children(func() {
				if len(p.MCP) == 0 {
					cardNote(locales.ProjectMcpEmpty())
					return
				}
				for _, s := range p.MCP {
					srv := s
					caption := launch(srv)
					if srv.Agent != "" {
						if caption != "" {
							caption = agentTitle(srv.Agent) + " · " + caption
						} else {
							caption = agentTitle(srv.Agent)
						}
					}
					listRow(srv.Name, false, caption, func() {
						if srv.PlainSecret() {
							aiTag(locales.McpSecretTitle(), pal.WarningSoft, pal.WarningText)
						}
						switch {
						case srv.Disabled:
							chip(pal.TextFaint, pal.Muted, style.Palette.TextMuted, locales.TagOff())
						case srv.Missing:
							chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.CommandMissing())
						default:
							chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, srv.Transport)
						}
						if srv.File != "" && a.canOpenFile() {
							cfg := srv.File
							iconButton("external-link", locales.OpenInEditor()).OnClick(func() {
								a.openFile(cfg)
							})
						}
					})
				}
			})
		})
	})
}

func (a *App) projectInstructionsCard(p projects.Project) {
	c := ui.Current()
	state := p.Instructions.State()
	canConnect := a.BuildPlan != nil && (state == "agents" || state == "claude" || state == "same")
	stateChip := func() {
		switch state {
		case "linked", "same":
			chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, instructionProjectState(p.Instructions))
		case "different", "unreadable":
			chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, instructionProjectState(p.Instructions))
		default:
			chip(pal.TextFaint, pal.Muted, style.Palette.TextMuted, instructionProjectState(p.Instructions))
		}
	}
	ui.Column().Key("project-ai-instructions-section").Style(style.Gap(6)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Padding(0, 4), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Text(locales.InstructionsTitle()).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
			if state != "none" || len(p.AI) > 0 {
				stateChip()
			}
			ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
			if canConnect {
				ui.Button(instructionConnectLabel(state)).Key("project-instr-connect").Style(style.Height(controlHeight)).OnClick(func() {
					a.connectInstructions(p.Dir)
				})
			}
			pageLinkAction("project-instr-open", locales.ProjectInstructionsOpen(), func() {
				a.instructionsChosen = p.Dir
				a.NotifyAI()
				a.Go(instructionsPage)
			})
		})
		ui.Column().Key("project-ai-instructions").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
			ui.Column().Style(style.Margin(-1, 0, 0, 0)).Children(func() {
				if state == "none" && len(p.AI) == 0 {
					cardNote(instructionProjectState(p.Instructions))
					return
				}
				for _, f := range p.AI {
					name := f
					full := filepath.Join(p.Dir, filepath.FromSlash(name))
					listRow(name, false, aiFileCaption(name), func() {
						if p.Dir == "" {
							return
						}
						switch name {
						case ".claude", ".agents", ".agent", "_agents", "_agent", ".cursor":
							if a.Shell != nil {
								iconButton("folder-open", showInFolder()).OnClick(func() {
									if err := a.Shell.OpenPath(full); err != nil {
										c.Toast(locales.OpenFailed(tilde(full, a.Home), err.Error()))
									}
								})
							}
						default:
							if a.canOpenFile() {
								iconButton("external-link", locales.OpenInEditor()).OnClick(func() {
									a.openFile(full)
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
func (a *App) projectAccessCard(p projects.Project) {
	if len(p.Rules) == 0 && len(p.Hooks) == 0 {
		return
	}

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

	ui.Column().Key("project-ai-access-section").Style(style.Gap(6)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Padding(0, 4), style.Align(style.Center)).Children(func() {
			ui.Text(locales.ProjectRulesTitle()).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
			ui.Text(strconv.Itoa(len(p.Rules)+len(p.Hooks))).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
			ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
			a.pageLink("project-access-open", locales.ProjectAgentsOpen(), targetRoute)
		})
		ui.Column().Key("project-ai-access").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
			ui.Column().Style(style.Margin(-1, 0, 0, 0)).Children(func() {
				for _, g := range ruleGroups {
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
					listRow(title, false, strings.Join(parts, " · "), func() {
						if file != "" && a.canOpenFile() {
							iconButton("external-link", locales.OpenInEditor()).OnClick(func() {
								a.openFile(file)
							})
						}
					})
				}
				for _, g := range hookGroups {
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
					listRow(title, false, strings.Join(parts, " · "), func() {
						if file != "" && a.canOpenFile() {
							iconButton("external-link", locales.OpenInEditor()).OnClick(func() {
								a.openFile(file)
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
