package ui

import (
	"context"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/locales"
)

// agentInfo is how an agent shows: its name and its logo's slug, "" for
// one without a logo.
type agentInfo struct{ id, name, brand string }

// agentInfos are the agents Hearth knows, in its order.
var agentInfos = []agentInfo{
	{"claude", "Claude Code", "claude"},
	{"codex", "Codex", "openai"},
	{"copilot", "Copilot CLI", "githubcopilot"},
	{"antigravity", "Antigravity CLI", "antigravity"},
	{"gemini", "Gemini CLI", "googlegemini"},
	{"cursor", "Cursor", "cursor"},
	{"opencode", "OpenCode", "opencode"},
	{"devin", "Devin", ""},
	{"grok", "Grok Build", "grok"},
	{"kimi", "Kimi Code", "kimi"},
	{"aider", "Aider", ""},
}

func agentTitle(id string) string {
	for _, ag := range agentInfos {
		if ag.id == id {
			return ag.name
		}
	}
	return id
}

func agentDescription(id string) string {
	switch id {
	case "claude":
		return locales.AgentDescClaude()
	case "codex":
		return locales.AgentDescCodex()
	case "copilot":
		return locales.AgentDescCopilot()
	case "antigravity":
		return locales.AgentDescAntigravity()
	case "gemini":
		return locales.AgentDescGemini()
	case "cursor":
		return locales.AgentDescCursor()
	case "opencode":
		return locales.AgentDescOpencode()
	case "devin":
		return locales.AgentDescDevin()
	case "grok":
		return locales.AgentDescGrok()
	case "kimi":
		return locales.AgentDescKimi()
	case "aider":
		return locales.AgentDescAider()
	default:
		return ""
	}
}

func (a *App) agentLaunchArgv(ag inventory.Agent) []string {
	in := agentCopy(ag)
	if in == nil {
		return nil
	}
	return ai.AgentLaunchArgv(ag.ID, in.Path)
}

func (a *App) openAgentInTerminal(ag inventory.Agent) {
	if a.RunInTerminal == nil {
		return
	}
	argv := a.agentLaunchArgv(ag)
	if len(argv) == 0 {
		return
	}
	a.RunInTerminal(argv, func(err error) {
		if err != nil {
			a.planErr = err.Error()
			a.Notify()
		}
	})
}

// agentPage is the path of an agent's page, under the agents.
const agentPage = "/ai/agents/agent"

func agentPath(id string) string { return agentPage + "?id=" + url.QueryEscape(id) }

// agentIcon returns the logo or fallback icon key for the agent id.
func agentIcon(id string) string {
	for _, ag := range agentInfos {
		if ag.id == id && ag.brand != "" {
			return "brand/" + ag.brand
		}
	}
	return "lucide/bot"
}

// agentLogo is an agent's logo, size wide, in its colors.
func agentLogo(id string, size float32) {
	iconOrLogo(agentIcon(id), size, style.Palette.Text)
}

func agentLogoInverted(id string, size float32, color style.Color) {
	key := agentIcon(id)
	if slug, ok := strings.CutPrefix(key, "brand/"); ok {
		light, hasLight := loadIcon("logo/" + slug)
		dark, hasDark := loadIcon("logo/" + slug + "-dark")
		if hasDark && hasLight {
			c := ui.Current()
			ui.Image(func() ui.ImageSource {
				if c.Theme().Dark {
					return light
				}
				return dark
			}).Style(style.Width(size), style.Height(size))
			return
		}
		if hasLight {
			ui.Image(light).Style(style.Width(size), style.Height(size))
			return
		}
	}
	ui.Icon(mustIcon(key)).Style(style.Width(size), style.Height(size), style.TextColor(color))
}

// agentTile is an agent's logo on a tile size wide.
func agentTile(id string, size float32) {
	bg, border := pal.Subtle, pal.Line
	if size >= 40 {
		bg, border = style.Palette.Background, pal.Divider
	}
	ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Radius(size/4), style.Align(style.Center), style.Justify(style.Center), style.Background(bg), style.BorderWidth(1), style.BorderColor(border)).Children(func() { agentLogo(id, size*0.55) })
}

// agentAvatars are the logos of agents in small circles, as a list row
// ends with.
func agentAvatars(ids []string) {
	ui.Row().Style(style.Gap(3), style.NoShrink(true)).Children(func() {
		for _, id := range ids {
			ui.Box().Style(style.Width(20), style.Height(20), style.Radius(10), style.Align(style.Center), style.Justify(style.Center), style.BorderWidth(1), style.BorderColor(pal.Line), style.Background(style.Palette.Background)).Tooltip(agentTitle(id)).Children(func() { agentLogo(id, 11) })
		}
	})
}

// agents are the agents the last scan looked for, nil before the first.
func (a *App) agents() []inventory.Agent {
	if a.Snapshot == nil {
		return nil
	}
	return a.Snapshot.Agents
}

// foundAgents are the agents on the computer, in Hearth's order.
func (a *App) foundAgents() []inventory.Agent {
	var out []inventory.Agent
	for _, ag := range a.agents() {
		if ag.Found() {
			out = append(out, ag)
		}
	}
	return out
}

// foundIDs are the IDs of the agents on the computer.
func (a *App) foundIDs() []string {
	var out []string
	for _, ag := range a.foundAgents() {
		out = append(out, ag.ID)
	}
	return out
}

// allSkills are the user's skills, then the projects', in their order.
func (a *App) allSkills() []inventory.Skill {
	var out []inventory.Skill
	if a.Snapshot != nil {
		out = append(out, a.Snapshot.Skills...)
	}
	for _, p := range a.Projects {
		out = append(out, p.Skills...)
	}
	return out
}

// allServers are the MCP servers of the user's files, then the projects'.
func (a *App) allServers() []inventory.MCPServer {
	var out []inventory.MCPServer
	if a.Snapshot != nil {
		out = append(out, a.Snapshot.MCP...)
	}
	for _, p := range a.Projects {
		out = append(out, p.MCP...)
	}
	return out
}

// skillAgents are the agents finding sk, in the order of its paths.
func skillAgents(sk inventory.Skill) []string {
	var out []string
	for _, p := range sk.Paths {
		for _, id := range p.Agents {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

// agentCounts are the skills agent id can use and the MCP servers
// declared for it.
func (a *App) agentCounts(id string) (skills, servers int) {
	for _, sk := range a.allSkills() {
		if !sk.Broken && slices.Contains(skillAgents(sk), id) {
			skills++
		}
	}
	for _, s := range a.allServers() {
		if s.Agent == id {
			servers++
		}
	}
	return skills, servers
}

// agentCopy is the copy of an agent's command the terminal runs, else the
// first found; nil for none.
func agentCopy(ag inventory.Agent) *inventory.Installation {
	if len(ag.Installations) == 0 {
		return nil
	}
	if i := inventory.TerminalCopy(ag.Installations); i >= 0 {
		return &ag.Installations[i]
	}
	return &ag.Installations[0]
}

// agentVersion is the version of the copy the terminal runs, else of the
// app; "" when unknown.
func agentVersion(ag inventory.Agent) string {
	if in := agentCopy(ag); in != nil {
		return in.Version
	}
	return ag.AppVersion
}

// scopeName names where a skill or server counts: the user's, or a
// project's by its folder.
func scopeName(project string) string {
	if project == "" {
		return locales.ScopeUser()
	}
	return locales.ScopeProjectOf(filepath.Base(project))
}

// agentFilter is a chip per agent on the computer, and one for all,
// choosing chosen; count counts what an agent has, "" counting all.
func (a *App) agentFilter(key string, chosen *ui.Signal[string], count func(id string) int) {
	foundMemo := ui.NewMemoFunc(func() []string {
		a.readSnap()
		return a.foundIDs()
	}, slices.Equal)
	chipFor := func(id, label string) {
		on := func() bool { return chosen.Get() == id }
		b := ui.ButtonBase().Key(key+":"+id).Style(
			style.Gap(6), style.Padding(5, 10, 5, 9), style.Radius(13),
			style.Align(style.Center), style.BorderWidth(1),
			style.Background(style.Palette.Background), style.BorderColor(pal.ControlBorder),
			style.Hover(style.Background(pal.Subtle), style.BorderColor(pal.ControlBorder)),
			style.When(on,
				style.Background(style.Palette.Text), style.BorderColor(style.Palette.Text),
				style.Hover(style.Background(style.Palette.Text), style.BorderColor(style.Palette.Text)),
			),
			colorFade,
		).Label(label).OnClick(func() {
			chosen.Set(id)
		})
		b.Children(func() {
			if id != "" {
				ui.Show(on, func() {
					agentLogoInverted(id, 13, style.Palette.Background)
				}, func() {
					agentLogo(id, 13)
				})
			}
			ui.Text(label).Style(
				style.FontSize(12.5), style.TextColor(style.Palette.Text), style.SingleLine(true),
				style.When(on, style.TextColor(style.Palette.Background)),
			)
			ui.Text(func() string {
				a.readSnap()
				a.readAI()
				return strconv.Itoa(count(id))
			}).Style(
				style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true),
				style.When(on, style.TextColor(style.Palette.Background.Alpha(0.6))),
			)
		})
	}
	ui.Row().Style(style.Gap(6), style.Wrap(true), style.Grow(1), style.MinWidth(0)).Children(func() {
		ui.Dynamic(func() {
			ids := foundMemo.Get()
			chipFor("", locales.AllAgents())
			for _, id := range ids {
				chipFor(id, agentTitle(id))
			}
		})
	})
}

// scopeSegments switch scope between all, the user's and the projects'.
func scopeSegments(key string, scope *ui.Signal[int]) {
	segments(key, scope, []segment{{locales.TabAll(), ""}, {locales.ScopeUser(), ""}, {locales.ScopeProject(), ""}})
}

// inScope reports whether something of project shows under scope: 0 all,
// 1 the user's, 2 the projects'.
func inScope(scope int, project string) bool {
	return scope == 0 || (scope == 1) == (project == "")
}

// aiTag is a short label on a soft background.
func aiTag(label string, bg, fg style.Color) ui.Element {
	return ui.Text(label).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(fg), style.Padding(1, 6), style.Radius(5), style.Background(bg), style.SingleLine(true))
}

// detailSection is the title of a section of an AI page's details.
func detailSection(title string) {
	ui.Text(strings.ToUpper(title)).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(pal.TextFaint), style.Padding(14, 16, 6, 16), style.BorderColor(pal.Line), style.SingleLine(true), style.BorderWidth(1, 0, 0, 0))
}

// groupTitle is a list's heading of a scope: its name and where it comes
// from.
func groupTitle(name, from string) {
	ui.Row().Style(style.Gap(8), style.Padding(8, 14, 7, 14), style.Align(style.Center), style.Background(style.Palette.Background), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Text(strings.ToUpper(name)).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(pal.TextFaint), style.NoShrink(true), style.SingleLine(true))
		clipped(from).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.Grow(1), style.MinWidth(0))
	})
}

// listFrame is the bordered list of an AI page.
func listFrame(rows func()) {
	ui.Column().Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(rows)
}

// aiEmpty is an AI page's body before the first scan, or with nothing in
// it.
func (a *App) aiEmpty(icon, text string) {
	if a.Snapshot == nil {
		text = locales.NotChecked()
		if a.Scanning {
			text = locales.Checking()
		}
	}
	ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.Padding(0, 28)).Children(func() {
		ui.Icon(Icon(icon)).Style(style.Width(28), style.Height(28), style.TextColor(pal.TextFaint))
		ui.Text(text).Style(style.TextColor(style.Palette.TextMuted), style.TextAlign(style.Center))
	})
}

// agentsPage lists the agents found, with what they have, and the ones not
// found.
func (a *App) agentsPage(p page) {
	hasAny := ui.NewMemo(func() bool {
		a.readSnap()
		a.readGeneral()
		return len(a.foundAgents()) > 0 || len(a.agents()) > 0
	})
	isNarrow := narrowReader()
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.header(p.title(), p.subtitle())
		ui.Show(hasAny.Get, func() {
			a.canvasScroll("agents-scroll", func() {
				ui.Dynamic(func() {
					a.readSnap()
					a.readAI()
					a.readOps()
					a.readGeneral()
					narrowWin := isNarrow()
					found := a.foundAgents()
					ui.Column().Style(style.Gap(18), style.Padding(22, 28, 24, 28)).Children(func() {
						if len(found) > 0 {
							a.agentRadarCard()
							a.sharedInstructionsBanner()
							var selected *inventory.Agent
							for i := range found {
								if found[i].ID == a.agentSelected {
									selected = &found[i]
									break
								}
							}
							if selected == nil {
								a.agentSelected = ""
							}
							if selected != nil && !narrowWin {
								ui.Row().Style(style.Gap(18), style.Align(style.Start)).Children(func() {
									ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
										a.agentTable(found, true)
									})
									ui.Column().Style(style.Width(380), style.NoShrink(true)).Children(func() {
										a.agentDetailPanel(*selected)
									})
								})
							} else {
								a.agentTable(found, false)
								if selected != nil {
									a.agentDetailPanel(*selected)
								}
							}
						} else {
							listFrame(func() {
								cardNote(locales.NoAgents())
								ui.Row().Style(style.Padding(0, 14, 12, 14)).Children(func() { a.installPrimary("claude") })
							})
						}
						a.agentsNotFound()
					})
				})
			})
		}, func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.readGeneral()
				a.aiEmpty("bot", locales.NoAgents())
			})
		})
	})
}

// agentTable is a row per agent found: where it is, its version, what
// installed it, its skills, MCP servers and instructions.
func (a *App) agentTable(found []inventory.Agent, compact bool) {
	// Instructions wrap in a narrow window or when the detail panel is open.
	instructions := float32(220)
	if narrow() || compact {
		instructions = 130
	}
	listFrame(func() {
		ui.Row().Style(style.Gap(12), style.Padding(9, 16)).Children(func() {
			head := func(title string) ui.Element {
				return ui.Text(title).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
			}
			head(locales.ColumnAgent()).Style(style.Grow(1), style.MinWidth(0))
			head(locales.ColumnVersion()).Style(style.Width(110), style.NoShrink(true))
			if !compact {
				head(locales.ColumnInstall()).Style(style.Width(90), style.NoShrink(true))
			}
			head(locales.SkillsTitle()).Style(style.Width(56), style.NoShrink(true))
			head("MCP").Style(style.Width(46), style.NoShrink(true))
			if !compact {
				head(locales.ColumnInstructions()).Style(style.Width(instructions), style.NoShrink(true))
			}
			ui.Box().Style(style.Width(14), style.NoShrink(true))
		})
		for _, ag := range found {
			agentID := ag.ID
			skills, servers := a.agentCounts(agentID)
			in := agentCopy(ag)
			where := ag.App
			if in != nil {
				where = in.Path
			}
			isSelected := a.agentSelected == agentID
			bgAttr := style.Hover(style.Background(pal.RowHover))
			if isSelected {
				bgAttr = style.Background(pal.ActiveRow)
			}
			e := ui.ButtonBase().Key("agent:"+agentID).Style(
				style.Gap(12), style.Padding(10, 12, 10, 16), style.Align(style.Center),
				style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
				bgAttr, colorFade,
			).Label(agentTitle(agentID))
			e.Children(func() {
				ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Children(func() {
					agentTile(agentID, 28)
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
						ui.Text(agentTitle(agentID)).Style(style.FontSize(13.5), style.SingleLine(true))
						clipped(tilde(where, a.Home)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
					})
				})
				version := agentVersion(ag)
				if version == "" {
					version = "—"
				}
				ui.Column().Style(style.Width(110), style.NoShrink(true), style.Gap(1)).Children(func() {
					ui.Text(version).Style(style.Font(FontMono), style.FontSize(13), style.SingleLine(true))
					if in == nil {
						return
					}
					if _, pkg, ok := a.copyPackage(*in); ok && pkg.Available != "" {
						ui.Text(locales.AgentUpdateAvailable(pkg.Available)).Style(style.FontSize(11), style.TextColor(pal.Info), style.SingleLine(true))
					}
				})
				if !compact {
					ui.Row().Style(style.Width(90), style.NoShrink(true)).Children(func() {
						if in != nil {
							sourceBadge(in.Source)
						} else {
							ui.Text(locales.AppSource()).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.MonoText), style.Padding(2, 7), style.Radius(5), style.BorderWidth(1), style.BorderColor(pal.ControlBorder), style.SingleLine(true))
						}
					})
				}
				count := func(n int, width float32) {
					color, text := style.Palette.Text, strconv.Itoa(n)
					if n == 0 {
						color = pal.TextFaint
					}
					if agentID == "aider" { // it has neither skills nor MCP
						text = "—"
					}
					ui.Text(text).Style(style.FontSize(12.5), style.TextColor(color), style.Width(width), style.NoShrink(true), style.SingleLine(true))
				}
				count(skills, 56)
				count(servers, 46)
				if !compact {
					ui.Row().Style(style.Width(instructions), style.NoShrink(true), style.Gap(6), style.Wrap(true)).Children(func() {
						shown := 0
						for _, f := range ag.Files {
							if f.Kind == inventory.FileInstructions {
								ui.Text(filepath.Base(f.Path)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.MonoText), style.Padding(2, 6), style.Radius(5), style.Background(pal.Muted), style.SingleLine(true))
								shown++
							}
						}
						if shown == 0 {
							if ag.Instructions != nil && ag.Instructions.State == "shared" {
								chip(Accent, pal.AccentSoft, pal.AccentInk, locales.GlobalInstructionsChipShared())
							} else {
								ui.Text(locales.NoInstructions()).Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.SingleLine(true))
							}
						}
					})
				}
				ui.Icon(Icon("chevron-right")).Style(style.Width(14), style.Height(14), style.TextColor(pal.TextFaint))
			})
			e.OnClick(func() {
				if a.agentSelected == agentID {
					a.agentSelected = ""
				} else {
					a.agentSelected = agentID
				}
				a.NotifyAI()
			})
		}
	})
}

// agentDetailPanel renders the inline Agent Detail Drawer on /ai/agents:
// configured model, config file paths, permissions summary, hooks status,
// terminal launch, and navigation to the full agent page.
func (a *App) agentDetailPanel(ag inventory.Agent) {
	in := agentCopy(ag)
	version := agentVersion(ag)
	metaParts := []string{}
	if version != "" {
		metaParts = append(metaParts, version)
	}
	if in != nil {
		metaParts = append(metaParts, sourceName(in.Source))
	} else if ag.App != "" {
		metaParts = append(metaParts, locales.AppSource())
	}
	rules := a.agentAllRules(ag)
	hooks := a.agentAllHooks(ag)
	riskyCount := 0
	for _, r := range rules {
		if r.Risky {
			riskyCount++
		}
	}
	listFrame(func() {
		// Header with tile, name, version, and close button.
		ui.Column().Style(style.Gap(10), style.Padding(14, 16)).Children(func() {
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				agentTile(ag.ID, 34)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					ui.Text(agentTitle(ag.ID)).Style(style.FontSize(15.5), style.FontWeight(600), style.SingleLine(true))
					if len(metaParts) > 0 {
						ui.Text(strings.Join(metaParts, " · ")).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
					}
				})
				iconButton("x", locales.AgentDetailClose()).OnClick(func() {
					a.agentSelected = ""
					a.NotifyAI()
				})
			})
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
				if a.RunInTerminal != nil && len(a.agentLaunchArgv(ag)) > 0 {
					ui.PrimaryButton("").Key("agent-panel-terminal").Style(style.Height(controlHeight)).
						Label(locales.AgentDetailOpenTerminal()).OnClick(func() { a.openAgentInTerminal(ag) }).Children(func() {
						ui.Icon(Icon("terminal")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.Background))
						ui.Text(locales.AgentDetailOpenTerminal()).Style(style.TextColor(style.Palette.Background), style.SingleLine(true))
					})
				}
				ui.Button(locales.AgentDetailOpenPage()).Key("agent-panel-full").Style(style.Height(controlHeight)).OnClick(func() {
					a.router.Push(agentPath(ag.ID))
				})
			})
		})

		// Configured model row.
		detailSection(locales.AgentDetailModel())
		ui.Row().Style(style.Gap(8), style.Padding(6, 16, 10, 16), style.Align(style.Center)).Children(func() {
			if ag.Model != "" {
				ui.Text(ag.Model).Style(style.Font(FontMono), style.FontSize(12.5), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			} else {
				ui.Text(locales.AgentDetailModelDefault()).Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			}
		})

		// Config paths section.
		detailSection(locales.AgentDetailConfigs())
		if ag.Dir != "" {
			ui.Row().Style(style.Padding(4, 16, 6, 16)).Children(func() {
				pathChip(tilde(ag.Dir, a.Home), ag.Dir)
			})
		}
		if len(ag.Files) == 0 {
			ui.Text(locales.NoAgentFiles()).Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.Padding(4, 16, 10, 16))
		} else {
			for _, f := range ag.Files {
				path := f.Path
				ui.Row().Key("panel-file:"+path).Style(style.Gap(8), style.Padding(5, 16), style.Align(style.Center)).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
						clipped(tilde(path, a.Home)).Style(style.Font(FontMono), style.FontSize(11.5))
						ui.Text(fileKind(f.Kind)).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
					})
					if f.Kind == inventory.FileSkills {
						if a.Shell != nil {
							iconButton("folder-open", showInFolder()).OnClick(func() { a.Shell.ShowItemInFolder(path) })
						}
					} else if a.canOpenFile() {
						iconButton("external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(path) })
					}
				})
			}
			ui.Box().Style(style.Height(4))
		}

		// Permissions & Hooks summary for agents whose settings Hearth reads.
		if ai.AccessKnown(ag.ID) {
			detailSection(locales.AgentDetailPermissions())
			if len(rules) == 0 {
				ui.Text(locales.AgentDetailNoRules()).Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.Padding(4, 16, 10, 16))
			} else {
				ui.Row().Style(style.Gap(8), style.Padding(4, 16, 6, 16), style.Align(style.Center), style.Wrap(true)).Children(func() {
					ui.Text(locales.RulesCount(len(rules))).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
					if riskyCount > 0 {
						aiTag(locales.RuleUnasked(), pal.WarningSoft, pal.WarningText)
					}
				})
				for _, r := range rules[:min(len(rules), 4)] {
					ui.Row().Style(style.Gap(8), style.Padding(3, 16), style.Align(style.Center)).Children(func() {
						clipped(r.Rule).Style(style.Font(FontMono), style.FontSize(11.5), style.Grow(1), style.MinWidth(0))
						label, color := locales.RuleAllowed(), pal.SuccessText
						switch r.Kind {
						case inventory.RuleMode:
							label, color = locales.RuleMode(), pal.TextFaint
						case inventory.RuleAsk:
							label, color = locales.RuleAsks(), pal.TextFaint
						case inventory.RuleDeny:
							label, color = locales.RuleDenied(), pal.DangerText
						}
						if r.Risky {
							aiTag(locales.RuleUnasked(), pal.WarningSoft, pal.WarningText)
						} else {
							ui.Text(label).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(color), style.NoShrink(true), style.SingleLine(true))
						}
					})
				}
				ui.Box().Style(style.Height(6))
			}

			detailSection(locales.HooksCard())
			if len(hooks) == 0 {
				ui.Text(locales.NoHooksFor()).Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.Padding(4, 16, 8, 16))
			} else {
				for _, h := range hooks[:min(len(hooks), 3)] {
					ui.Row().Style(style.Gap(8), style.Padding(3, 16), style.Align(style.Center)).Children(func() {
						clipped(h.Command).Style(style.Font(FontMono), style.FontSize(11.5), style.Grow(1), style.MinWidth(0))
						ui.Text(h.Event).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.NoShrink(true), style.SingleLine(true))
					})
				}
				ui.Box().Style(style.Height(4))
			}
			if slices.Contains(ops.SupportedHookAgents, ag.ID) && a.BuildPlan != nil {
				agentID := ag.ID
				installed := a.hasHearthHooks(agentID)
				ui.Row().Style(style.Gap(8), style.Padding(4, 16, 12, 16), style.Align(style.Center)).Children(func() {
					ui.Text(locales.RadarHooksBannerTitle()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					if installed {
						aiTag(locales.RadarHooksInstalled(), pal.SuccessSoft, pal.SuccessText)
						ui.Button(locales.RadarHooksRemove()).Key("panel-hook-rm:" + agentID).Style(style.Height(rowControlHeight)).OnClick(func() {
							a.planAgentHooks(agentID, false)
						})
					} else {
						ui.Button(locales.RadarHooksInstall()).Key("panel-hook-add:" + agentID).Style(style.Height(rowControlHeight)).OnClick(func() {
							a.planAgentHooks(agentID, true)
						})
					}
				})
			} else {
				ui.Box().Style(style.Height(6))
			}
		}
	})
}

func (a *App) agentAllRules(ag inventory.Agent) []inventory.AgentRule {
	rules := slices.Clone(ag.Rules)
	for _, p := range a.Projects {
		for _, r := range p.Rules {
			if r.Agent == ag.ID {
				rules = append(rules, r)
			}
		}
	}
	return rules
}

func (a *App) agentAllHooks(ag inventory.Agent) []inventory.AgentHook {
	hooks := slices.Clone(ag.Hooks)
	for _, p := range a.Projects {
		for _, h := range p.Hooks {
			if h.Agent == ag.ID {
				hooks = append(hooks, h)
			}
		}
	}
	return hooks
}

// agentsNotFound lists the agents Hearth knows that the scan did not
// find, with matching icon tiles and short descriptions, noting leftover settings.
func (a *App) agentsNotFound() {
	c := ui.Current()
	var missing []inventory.Agent
	for _, ag := range a.agents() {
		if !ag.Found() {
			missing = append(missing, ag)
		}
	}
	if len(missing) == 0 {
		return
	}
	listCard(locales.NotFoundHere(), locales.NotFoundWhere(), func() {
		for _, ag := range missing {
			desc := agentDescription(ag.ID)
			leftover := ""
			// Skills directories other agents share say nothing of this one.
			if slices.ContainsFunc(ag.Files, func(f inventory.AgentFile) bool {
				return strings.HasPrefix(filepath.ToSlash(f.Path), filepath.ToSlash(ag.Dir)+"/")
			}) {
				leftover = locales.SettingsLeft(tilde(ag.Dir, a.Home))
			}
			ui.Row().Key("missing-agent:"+ag.ID).Style(style.Gap(10), style.Padding(9, 16), style.MinHeight(46), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				agentTile(ag.ID, 28)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Text(agentTitle(ag.ID)).Style(style.FontSize(13.5), style.SingleLine(true))
						if leftover != "" {
							aiTag(leftover, pal.Muted, style.Palette.TextMuted)
						}
					})
					if desc != "" {
						clipped(desc).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
					}
				})
				ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					a.installToolIconButton(ag.ID)
					if ag.ID == "antigravity" && !a.canInstallTool(ag.ID) {
						iconButton("external-link", locales.AntigravityDownload()).OnClick(func() {
							c.OpenURL("https://antigravity.google/download")
						})
					}
				})
			})
		}
	})
}

// agentDetail is an agent's page: where it stands, how it is installed,
// its files, the skills it can use and its MCP servers.
func (a *App) agentDetail(id string) {
	c := ui.Current()
	foundIdx := ui.NewMemo(func() int {
		a.readSnap()
		a.readGeneral()
		return slices.IndexFunc(a.agents(), func(ag inventory.Agent) bool { return ag.ID == id })
	})
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.headerWith(agentTitle(id), locales.SectionAI(), headerExtras{
			rootIcon:  "lucide/bot",
			rootLabel: locales.AgentsTitle(),
			rootClick: func() { a.router.Push("/ai/agents") },
		})
		ui.Show(func() bool { return foundIdx.Get() >= 0 }, func() {
			a.canvasScroll("agent-detail-scroll", func() {
				ui.Dynamic(func() {
					a.readSnap()
					a.readAI()
					a.readOps()
					a.readGeneral()
					i := slices.IndexFunc(a.agents(), func(ag inventory.Agent) bool { return ag.ID == id })
					if i < 0 {
						return
					}
					ag := a.agents()[i]
					ui.Column().Style(style.Gap(18), style.Padding(22, 28, 24, 28)).Children(func() {
						a.agentHero(ag)
						if ag.ID == "antigravity" {
							ui.Row().Children(func() {
								ui.Button(locales.AntigravityMigration()).Key("antigravity-migration").OnClick(func() {
									c.OpenURL("https://antigravity.google/docs/cli/gcli-migration")
								})
							})
						}
						if ag.Instructions != nil {
							a.globalInstructionsCard(ag.ID, ag.Instructions)
						}
						ui.Row().Style(style.Gap(18), style.Align(style.Start)).Children(func() {
							ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(14)).Children(func() {
								a.installCard(ag)
								a.agentFilesCard(ag)
								if ai.AccessKnown(ag.ID) {
									a.agentRulesCard(ag)
								}
							})
							ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(14)).Children(func() {
								a.agentSkillsCard(ag.ID)
								a.agentServersCard(ag.ID)
								if ai.AccessKnown(ag.ID) {
									a.agentHooksCard(ag)
								}
							})
						})
					})
				})
			})
		}, func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.readGeneral()
				text := locales.AgentNotFound()
				if a.Snapshot == nil {
					text = ""
				}
				a.aiEmpty("bot", text)
			})
		})
	})
}

// agentHero is the agent's logo and name, how it was installed, and the
// cards of its version, the terminal's copy and its settings.
func (a *App) agentHero(ag inventory.Agent) {
	in := agentCopy(ag)
	caption := locales.ToolNotInstalled(agentTitle(ag.ID))
	switch {
	case in != nil:
		caption = locales.AgentInstalledVia(sourceName(in.Source))
	case ag.App != "":
		caption = locales.AppSource() + " · " + tilde(ag.App, a.Home)
	}
	headRow(func() {
		agentTile(ag.ID, 48)
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
				ui.Text(agentTitle(ag.ID)).Style(style.FontSize(22), style.FontWeight(600), style.SingleLine(true))
				if ag.Model != "" {
					aiTag(ag.Model, pal.Subtle, style.Palette.TextMuted)
				}
			})
			ui.Text(caption).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			if a.RunInTerminal != nil && len(a.agentLaunchArgv(ag)) > 0 {
				ui.Row().Style(style.Padding(4, 0, 0, 0)).Children(func() {
					ui.Button("").Key("agent-hero-terminal:"+ag.ID).Style(style.Height(28), style.Padding(0, 10)).Label(locales.AgentDetailOpenTerminal()).OnClick(func() {
						a.openAgentInTerminal(ag)
					}).Children(func() {
						ui.Icon(Icon("terminal")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
						ui.Text(locales.AgentDetailOpenTerminal()).Style(style.FontSize(12), style.SingleLine(true))
					})
				})
			}
		})
	}, func() {
		version := agentVersion(ag)
		if version == "" {
			version = "—"
		}
		stateCard(pal.Info, locales.StateVersion(), version, locales.VersionsCount(len(ag.Installations)))
		term, termCaption, dot := "—", locales.NotInPath(), pal.TextFaint
		if i := inventory.TerminalCopy(ag.Installations); i >= 0 {
			term, termCaption, dot = filepath.Base(ag.Installations[i].Path), sourceName(ag.Installations[i].Source), style.Palette.Success
		}
		stateCard(dot, locales.StateInTerminal(), term, termCaption)
		settingsCaption := tilde(ag.Dir, a.Home)
		if u, ok := a.agentDirSize(ag.Dir); ok {
			settingsCaption = tilde(ag.Dir, a.Home) + " · " + formatUsage(u)
		}
		stateCard(pal.TextFaint, locales.StateSettings(), locales.FilesCount(len(ag.Files)), settingsCaption)
	})
}

func (a *App) agentDirSize(dir string) (inventory.Usage, bool) {
	if a.Sizes == nil || dir == "" {
		return inventory.Usage{}, false
	}
	u, ok := a.Sizes.Paths[dir]
	return u, ok
}

// installCard lists the copies of the agent's command, by where PATH has
// them, and its app.
func (a *App) installCard(ag inventory.Agent) {
	listCard(locales.InstallationCard(), "", func() {
		if len(ag.Installations) == 0 && ag.App == "" {
			listRow(locales.ToolNotInstalled(agentTitle(ag.ID)), false, "", func() {
				a.installToolButton(ag.ID)
			})
		}
		for _, in := range ag.Installations {
			where := locales.CopyGuiOnly()
			switch {
			case in.OnPath == 1:
				where = locales.CopyFirst()
			case in.OnPath > 1:
				where = locales.CopyOnPath(int(in.OnPath))
			}
			listRow(tilde(in.Path, a.Home), true, where+" · "+sourceName(in.Source), func() {
				ui.Text(in.Version).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
				a.agentCopyMenu(ag.ID, in)
			})
		}
		if ag.App != "" {
			listRow(tilde(ag.App, a.Home), true, locales.AppSource(), func() {
				ui.Text(ag.AppVersion).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
			})
		}
	})
}

// agentFilesCard lists the agent's files in the home folder, each to open.
func (a *App) agentFilesCard(ag inventory.Agent) {
	aside := tilde(ag.Dir, a.Home)
	if u, ok := a.agentDirSize(ag.Dir); ok {
		aside += " · " + formatUsage(u)
	}
	listCard(locales.SettingsCard(), aside, func() {
		if len(ag.Files) == 0 {
			cardNote(locales.NoAgentFiles())
		}
		for _, f := range ag.Files {
			listRow(tilde(f.Path, a.Home), false, fileKind(f.Kind), func() {
				path := f.Path
				if f.Kind == inventory.FileSkills {
					if a.Shell == nil {
						return
					}
					ui.Row().Key("file:" + path).Style(style.NoShrink(true)).Children(func() {
						iconButton("folder-open", showInFolder()).OnClick(func() { a.Shell.ShowItemInFolder(path) })
					})
					return
				}
				if !a.canOpenFile() {
					return
				}
				ui.Row().Key("file:" + path).Style(style.NoShrink(true)).Children(func() {
					iconButton("external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(path) })
				})
			})
		}
	})
}

// canOpenFile reports whether Hearth can open a file in an editor or the
// system app.
func (a *App) canOpenFile() bool {
	if a.Shell != nil {
		return true
	}
	_, ok := a.chosenEditor()
	return a.OpenInEditor != nil && ok
}

// openFile opens path in the editor chosen in Settings, or with the
// system's app when none is chosen or it is gone.
func (a *App) openFile(path string) {
	c := ui.Current()
	if e, ok := a.chosenEditor(); ok && a.OpenInEditor != nil {
		a.OpenInEditor(e.Path, e.Path, path, func(err error) {
			if err != nil {
				a.planErr = locales.OpenFailed(tilde(path, a.Home), err.Error())
				a.Notify()
			}
		})
		return
	}
	if a.Shell == nil {
		return
	}
	if err := a.Shell.OpenPath(path); err != nil {
		c.Toast(locales.OpenFailed(tilde(path, a.Home), err.Error()))
	}
}

// editorChoices are the editors files can open in: the common ones
// installed, then the IDEs the Editors page found with an app or a
// command, by name.
func (a *App) editorChoices() []run.App {
	choices := slices.Clone(a.EditorApps)
	if a.Snapshot == nil {
		return choices
	}
	for _, e := range a.editorsState().Editors {
		// An app bundle opens files on macOS; elsewhere the command does.
		path := e.App
		if !strings.HasSuffix(path, ".app") {
			path = e.CommandPath
		}
		if path != "" && !slices.ContainsFunc(choices, func(c run.App) bool { return c.Name == e.Name }) {
			choices = append(choices, run.App{Name: e.Name, Path: path})
		}
	}
	return choices
}

// chosenEditor is the editor chosen in Settings, while it is installed or a custom path/command.
func (a *App) chosenEditor() (run.App, bool) {
	if a.Editor == "" {
		return run.App{}, false
	}
	for _, e := range a.editorChoices() {
		if e.Name == a.Editor {
			return e, true
		}
	}
	if validCustomApp(a.Editor) {
		return run.App{Name: a.Editor, Path: a.Editor}, true
	}
	return run.App{}, false
}

func isCustomAppPath(p string) bool {
	trimmed := strings.TrimSpace(p)
	return filepath.IsAbs(trimmed) || strings.HasPrefix(trimmed, "~") || strings.ContainsAny(trimmed, `/\`)
}

// isPathCommand reports whether s is a single executable name (without path
// separators, whitespace, or shell metacharacters) suitable for PATH lookup.
func isPathCommand(s string) bool {
	if s == "" || s == "." || s == ".." || strings.HasPrefix(s, "-") {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.' || r == '-' || r == '_' || r == '+' || r == '@':
		default:
			return false
		}
	}
	return true
}

// validCustomApp reports whether s is an absolute path or a bare PATH command name.
func validCustomApp(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || strings.ContainsAny(trimmed, "\"'\r\n\x00") {
		return false
	}
	return filepath.IsAbs(trimmed) || isPathCommand(trimmed)
}

// fileKind says what an agent's file holds.
func fileKind(k inventory.FileKind) string {
	switch k {
	case inventory.FileInstructions:
		return locales.FileInstructions()
	case inventory.FileMCP:
		return locales.FileMcp()
	case inventory.FileSkills:
		return locales.FileSkills()
	}
	return locales.FileSettings()
}

// shownSkills is how many skills an agent's page lists; the rest are on
// the skills page.
const shownSkills = 8

// agentSkillsCard lists the skills the agent can use, with a way to all
// of them on the skills page.
func (a *App) agentSkillsCard(id string) {
	var skills []inventory.Skill
	for _, sk := range a.allSkills() {
		if !sk.Broken && slices.Contains(skillAgents(sk), id) {
			skills = append(skills, sk)
		}
	}
	listCard(locales.SkillsTitle(), strconv.Itoa(len(skills)), func() {
		if len(skills) == 0 {
			cardNote(locales.NoSkillsFor())
		}
		for _, sk := range skills[:min(len(skills), shownSkills)] {
			listRow(sk.Name, false, tilde(sk.Dir, a.Home), func() {
				ui.Text(strings.ToLower(scopeName(sk.Project))).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
			})
		}
		if len(skills) > 0 {
			moreLink("agent-skills", locales.AllInSkills(), func() {
				a.skillAgent = id
				a.NotifyAI()
				a.router.Push(skillsPage)
			})
		}
	})
}

// agentServersCard lists the MCP servers declared for the agent.
func (a *App) agentServersCard(id string) {
	var servers []inventory.MCPServer
	for _, s := range a.allServers() {
		if s.Agent == id {
			servers = append(servers, s)
		}
	}
	listCard("MCP", locales.ServersCount(len(servers)), func() {
		if len(servers) == 0 {
			cardNote(locales.NoServersFor())
		}
		for _, s := range servers {
			listRow(s.Name, false, strings.ToLower(scopeName(s.Project))+" · "+tilde(s.File, a.Home), func() {
				ui.Text(s.Transport).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
			})
		}
	})
}

// agentRulesCard lists what the agent may do without asking, must ask
// for or may not do: the user's settings, then the projects'.
func (a *App) agentRulesCard(ag inventory.Agent) {
	rules := slices.Clone(ag.Rules)
	files := map[string]bool{}
	for _, p := range a.Projects {
		for _, r := range p.Rules {
			if r.Agent == ag.ID {
				rules = append(rules, r)
			}
		}
	}
	for _, r := range rules {
		files[r.File] = true
	}
	aside := ""
	if len(rules) > 0 {
		aside = locales.RulesCount(len(rules)) + " · " + locales.FilesCount(len(files))
	}
	listCard(locales.RulesCard(), aside, func() {
		if len(rules) == 0 {
			cardNote(locales.NoRulesFor())
		}
		for _, r := range rules {
			listRow(r.Rule, true, strings.ToLower(scopeName(r.Project))+" · "+tilde(r.File, a.Home), func() {
				label, color := locales.RuleAllowed(), pal.SuccessText
				switch r.Kind {
				case inventory.RuleMode:
					label, color = locales.RuleMode(), pal.TextFaint
				case inventory.RuleAsk:
					label, color = locales.RuleAsks(), pal.TextFaint
				case inventory.RuleDeny:
					label, color = locales.RuleDenied(), pal.DangerText
				}
				if r.Risky {
					aiTag(locales.RuleUnasked(), pal.WarningSoft, pal.WarningText)
					return
				}
				ui.Text(label).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(color), style.SingleLine(true))
			})
		}
	})
}

// agentHooksCard lists the commands the agent's settings run on its
// events: the user's, then the projects'.
func (a *App) agentHooksCard(ag inventory.Agent) {
	hooks := slices.Clone(ag.Hooks)
	for _, p := range a.Projects {
		for _, h := range p.Hooks {
			if h.Agent == ag.ID {
				hooks = append(hooks, h)
			}
		}
	}
	listCard(locales.HooksCard(), locales.HooksCount(len(hooks)), func() {
		if len(hooks) == 0 {
			cardNote(locales.NoHooksFor())
		}
		for _, h := range hooks {
			caption := strings.ToLower(scopeName(h.Project)) + " · " + tilde(h.File, a.Home)
			if h.Matcher != "" {
				caption = h.Matcher + " · " + caption
			}
			listRow(h.Command, true, caption, func() {
				ui.Text(h.Event).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
			})
		}
		if slices.Contains(ops.SupportedHookAgents, ag.ID) && a.BuildPlan != nil {
			agentID := ag.ID
			installed := a.hasHearthHooks(agentID)
			listRow(locales.RadarHooksBannerTitle(), false, locales.RadarHooksBannerBody(), func() {
				if installed {
					aiTag(locales.RadarHooksInstalled(), pal.SuccessSoft, pal.SuccessText)
					ui.Button(locales.RadarHooksRemove()).Key("agent-hook-rm:" + agentID).Style(style.Height(controlHeight)).OnClick(func() {
						a.planAgentHooks(agentID, false)
					})
				} else {
					ui.Button(locales.RadarHooksInstall()).Key("agent-hook-add:" + agentID).Style(style.Height(controlHeight)).OnClick(func() {
						a.planAgentHooks(agentID, true)
					})
				}
			})
		}
	})
}

// moreLink is a list card's last row going elsewhere.
func moreLink(key, label string, onClick func()) {
	b := ui.ButtonBase().Group().Key(key).Style(
		style.Gap(4), style.Padding(9, 14), style.Align(style.Center),
		style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
	).Label(label).OnClick(onClick)
	b.Children(func() {
		ui.Text(label).Style(
			style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true),
			style.GroupHover(style.TextColor(style.Palette.Text)),
			colorFade,
		)
		ui.Icon(Icon("chevron-right")).Style(
			style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted),
			style.GroupHover(style.TextColor(style.Palette.Text)),
			colorFade,
		)
	})
}

// overviewAgents is the overview's card of the agents found, each with
// its version and how many skills and MCP servers it has.
func (a *App) overviewAgents() {
	if a.firstScan() {
		return
	}
	found := a.foundAgents()
	count := ""
	if len(found) > 0 {
		count = strconv.Itoa(len(found))
	}
	card(locales.AiAgentsTitle(), count, func() {
		a.pageLink("overview-ai", locales.SkillsAndMcp(), skillsPage)
	}, func() {
		if len(found) == 0 {
			cardNote(locales.NoAgents())
		}
		for _, ag := range found {
			agentID := ag.ID
			skills, servers := a.agentCounts(agentID)
			e := ui.ButtonBase().Key("overview-agent:"+agentID).Style(
				style.Gap(10), style.Padding(10, 14), style.Align(style.Center),
				style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
				style.Hover(style.Background(pal.RowHover)),
				colorFade,
			).Label(agentTitle(agentID))
			e.Children(func() {
				agentTile(agentID, 26)
				ui.Text(agentTitle(agentID)).Style(style.FontSize(13), style.NoShrink(true), style.SingleLine(true))
				ui.Text(agentVersion(ag)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				counts := "—"
				if skills+servers > 0 {
					counts = locales.AgentCounts(skills, servers)
				}
				ui.Text(counts).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.NoShrink(true), style.SingleLine(true))
			})
			e.OnClick(func() {
				a.router.Push(agentPath(agentID))
			})
		}
	})
}

// findAgent finds the agent id again for an operation's check; nil when
// the app cannot.
func (a *App) findAgent(id string) ops.FindAgent {
	d := a.DetectAgent
	if d == nil {
		return nil
	}
	return func(ctx context.Context) (inventory.Agent, error) { return d(ctx, id) }
}

// agentCopyMenu is the menu of in, a copy of the agent id: update it,
// remove it, through the package manager that installed it, or update it
// through npm. None when there is nothing to do.
func (a *App) agentCopyMenu(id string, in inventory.Installation) {
	pm, pkg, managed := a.copyPackage(in)
	managed = managed && a.packageCan(pm, pkg)
	npm, viaNpm := ops.AgentNpmUpdatePlan(id, agentTitle(id), in, a.findAgent(id))
	if !managed && !viaNpm {
		return
	}
	ui.Row().Key("menu:" + in.RealPath).Style(style.NoShrink(true)).Children(func() {
		rowMenu(iconButton("ellipsis", locales.MoreActions()), func(m *ui.Menu) {
			if viaNpm {
				m.Item(locales.AgentUpdateNpm()).Icon(menuIcon("circle-arrow-up")).OnClick(func() {
					a.Propose(npm)
				})
			}
			if managed {
				if viaNpm {
					m.Separator()
				}
				a.packageItems(m, pm, pkg)
			}
		})
	})
}
