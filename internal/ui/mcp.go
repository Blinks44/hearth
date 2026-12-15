package ui

import (
	"cmp"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/issues"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// mcpItem is an MCP server as the list shows it: one name in one scope,
// with each agent's declaration of it.
type mcpItem struct {
	name, project string
	builtin       bool
	decls         []inventory.MCPServer
}

func (m mcpItem) key() string { return m.project + "\x00" + m.name }

// conflict reports that the agents declare it differently.
func (m mcpItem) conflict() bool {
	return slices.ContainsFunc(m.decls, func(s inventory.MCPServer) bool { return launch(s) != launch(m.decls[0]) })
}

// missing reports that a declaration in use starts a command that is not
// there; off, that every one is turned off.
func (m mcpItem) missing() bool {
	return slices.ContainsFunc(m.decls, func(s inventory.MCPServer) bool { return s.Missing && !s.Disabled })
}

func (m mcpItem) off() bool {
	return !slices.ContainsFunc(m.decls, func(s inventory.MCPServer) bool { return !s.Disabled })
}

func (m mcpItem) agents() []string {
	var out []string
	for _, s := range m.decls {
		if s.Agent != "" && !slices.Contains(out, s.Agent) {
			out = append(out, s.Agent)
		}
	}
	return out
}

// launch is how a server starts: its command line, or its URL.
func launch(s inventory.MCPServer) string {
	if s.Transport != "stdio" {
		return s.URL
	}
	return strings.Join(append([]string{s.Command}, s.Args...), " ")
}

// mcpItems groups the servers by scope and name: the projects' first, in
// the order of the projects, then those Claude Code keeps of other
// folders, then the user's.
func (a *App) mcpItems() []mcpItem {
	var items []mcpItem
	for _, s := range a.allServers() {
		i := slices.IndexFunc(items, func(m mcpItem) bool { return m.name == s.Name && m.project == s.Project })
		if i < 0 {
			items = append(items, mcpItem{name: s.Name, project: s.Project})
			i = len(items) - 1
		}
		items[i].decls = append(items[i].decls, s)
	}
	hearthIdx := slices.IndexFunc(items, func(m mcpItem) bool { return m.name == "hearth" && m.project == "" })
	if hearthIdx >= 0 {
		items[hearthIdx].builtin = true
	} else if a.HearthExecutable != "" || a.MCPBridgeActive || len(a.MCPActivity) > 0 {
		cmd := cmp.Or(a.HearthExecutable, "hearth")
		items = append(items, mcpItem{name: "hearth", builtin: true, decls: []inventory.MCPServer{{Name: "hearth", Transport: "stdio", Command: cmd, Args: []string{"mcp"}}}})
	}
	rank := func(m mcpItem) int {
		if m.project == "" {
			return len(a.Projects) + 1
		}
		if i := slices.IndexFunc(a.Projects, func(p projects.Project) bool { return p.Dir == m.project }); i >= 0 {
			return i
		}
		return len(a.Projects)
	}
	slices.SortStableFunc(items, func(x, y mcpItem) int { return cmp.Or(rank(x)-rank(y), a.byTitle(x.name, y.name)) })
	return items
}

func (a *App) configuredMCPItems() []mcpItem {
	all := a.mcpItems()
	out := make([]mcpItem, 0, len(all))
	for _, m := range all {
		if !m.builtin {
			out = append(out, m)
		}
	}
	return out
}

// mcpSelectedDecl returns the declaration index currently chosen for checking m.
func (a *App) mcpSelectedDecl(m mcpItem) int {
	idx := 0
	if i := slices.IndexFunc(m.decls, func(s inventory.MCPServer) bool { return !s.Disabled }); i >= 0 {
		idx = i
	}
	if a.mcpCheckDecl != nil {
		if saved, ok := a.mcpCheckDecl[m.key()]; ok && saved >= 0 && saved < len(m.decls) {
			idx = saved
		}
	}
	return idx
}

func mcpDeclKey(m mcpItem, idx int) string {
	s := m.decls[idx]
	return m.key() + "\x00" + strconv.Itoa(idx) + "\x00" + s.Agent + "\x00" + s.File
}

func (a *App) startMCPCheck(m mcpItem, idx int) {
	if a.CheckMCP == nil || idx < 0 || idx >= len(m.decls) {
		return
	}
	s := m.decls[idx]
	key := mcpDeclKey(m, idx)
	if a.mcpChecks == nil {
		a.mcpChecks = map[string]mcpCheck{}
	}
	if prev, ok := a.mcpChecks[key]; ok && prev.running {
		return
	}
	a.mcpChecks[key] = mcpCheck{key: key, running: true}
	a.NotifyAI()
	a.CheckMCP(s, func(res ai.MCPCheck, err error) {
		if a.mcpChecks == nil {
			return
		}
		if cur, ok := a.mcpChecks[key]; ok && cur.key == key {
			a.mcpChecks[key] = mcpCheck{key: key, res: res, err: err}
			a.NotifyAI()
		}
	})
}

func (a *App) mcpPageView(p page) {
	agentSig := boundSignal(
		func() string { a.readAI(); return a.mcpAgent },
		func(v string) { a.mcpAgent = v; a.NotifyAI() },
	)
	scopeSig := boundSignal(
		func() int { a.readAI(); return a.mcpScope },
		func(v int) { a.mcpScope = v; a.NotifyAI() },
	)
	querySig := boundSignal(
		func() string { a.readAI(); return a.mcpQuery },
		func(v string) { a.mcpQuery = v; a.NotifyAI() },
	)
	computeState := func() (all []mcpItem, found []issues.Issue, shown []mcpItem, chosen int) {
		all = a.mcpItems()
		for _, is := range a.issues() {
			if len(is.MCP) > 0 {
				found = append(found, is)
			}
		}
		q := strings.ToLower(strings.TrimSpace(a.mcpQuery))
		for _, m := range all {
			if !inScope(a.mcpScope, m.project) ||
				(!m.builtin && a.mcpAgent != "" && !slices.Contains(m.agents(), a.mcpAgent)) {
				continue
			}
			if q != "" && !strings.Contains(strings.ToLower(m.name), q) &&
				!slices.ContainsFunc(m.decls, func(s inventory.MCPServer) bool {
					return strings.Contains(strings.ToLower(launch(s)), q)
				}) {
				continue
			}
			shown = append(shown, m)
		}
		// Keep built-in Hearth MCP at the top of the list (its own section).
		slices.SortStableFunc(shown, func(x, y mcpItem) int {
			if x.builtin != y.builtin {
				if x.builtin {
					return -1
				}
				return 1
			}
			return 0
		})
		chosen = slices.IndexFunc(shown, func(m mcpItem) bool { return m.key() == a.mcpChosen })
		if chosen < 0 && len(shown) > 0 {
			chosen = 0
		}
		return
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{after: func() {
			ui.Show(func() bool {
				a.readSnap()
				a.readAI()
				if a.CheckMCP == nil {
					return false
				}
				for _, m := range a.mcpItems() {
					if !m.builtin && !m.off() {
						return true
					}
				}
				return false
			}, func() {
				ui.Button(locales.McpCheckAll()).Key("mcp-check-all").Style(style.Height(controlHeight)).Disabled(func() bool {
					a.readSnap()
					a.readAI()
					for _, m := range a.mcpItems() {
						if !m.builtin && !m.off() {
							if ch, ok := a.mcpChecks[mcpDeclKey(m, a.mcpSelectedDecl(m))]; ok && ch.running {
								return true
							}
						}
					}
					return false
				}).OnClick(func() {
					for _, m := range a.mcpItems() {
						if !m.builtin && !m.off() {
							a.startMCPCheck(m, a.mcpSelectedDecl(m))
						}
					}
				})
			})
			if a.BuildPlan != nil {
				ui.PrimaryButton(locales.McpAddButton()).Key("mcp-add").Style(style.Height(controlHeight)).OnClick(func() {
					a.openAddMCPForm()
				})
			}
		}})
		ui.DynamicOn(func() bool {
			a.readSnap()
			a.readAI()
			return len(a.mcpItems()) == 0 && (a.Snapshot == nil || len(a.Snapshot.MCPErrs) == 0)
		}, func(empty bool) {
			if empty {
				a.aiEmpty("plug", locales.NoServers())
				return
			}
			filters := func() {
				ui.DynamicOn(func() string {
					a.readSnap()
					a.readAI()
					return a.mcpProfileBarKey()
				}, func(_ string) {
					a.mcpProfileBar()
				})
				ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(narrowReader())).Children(func() {
					ui.DynamicOn(func() string {
						a.readSnap()
						a.readAI()
						return a.mcpAgentFilterKey(a.mcpItems())
					}, func(_ string) {
						all := a.mcpItems()
						a.agentFilter("mcp-agent", agentSig, func(id string) int {
							n := 0
							for _, m := range all {
								if m.builtin {
									continue
								}
								if id == "" || slices.Contains(m.agents(), id) {
									n++
								}
							}
							return n
						})
					})
					scopeSegments("mcp-scope", scopeSig)
				})
			}
			renderList := func() {
				ui.DynamicOn(func() string {
					a.readSnap()
					a.readAI()
					a.readOps()
					_, _, shown, chosen := computeState()
					return a.mcpListKey(shown, chosen)
				}, func(_ string) {
					_, _, shown, chosen := computeState()
					a.mcpListRows(shown, chosen)
				})
			}
			renderProblems := func() {
				ui.DynamicOn(func() string {
					a.readSnap()
					a.readAI()
					_, found, _, _ := computeState()
					return a.mcpProblemsKey(found)
				}, func(_ string) {
					_, found, _, _ := computeState()
					a.mcpProblems(found)
				})
			}
			ui.DynamicOn(narrowReader(), func(isNarrow bool) {
				if isNarrow {
					ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(20, 28, 0, 28), style.Gap(14)).Children(func() {
						ui.Column().Style(style.NoShrink(true), style.Gap(12)).Children(filters)
						a.canvasScroll("mcp-narrow-scroll", func() {
							ui.Column().Style(style.Gap(16), style.Padding(0, 0, 24, 0)).Children(func() {
								listFrame(func() {
									a.mcpSearchHeader(querySig)
									renderList()
								})
								renderProblems()
								ui.DynamicOn(func() string {
									a.readSnap()
									a.readAI()
									a.readOps()
									_, _, shown, chosen := computeState()
									return a.mcpDetailKey(shown, chosen)
								}, func(_ string) {
									_, _, shown, chosen := computeState()
									if chosen >= 0 {
										a.mcpDetail(shown[chosen])
									}
								})
							})
						})
					})
					return
				}
				ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(14), style.Padding(20, 28, 24, 28)).Children(func() {
					ui.Column().Style(style.NoShrink(true), style.Gap(12)).Children(func() {
						filters()
						renderProblems()
					})
					ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Gap(18), style.Align(style.Stretch)).Children(func() {
						scrollIslandSized(ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)), "mcp-list-scroll",
							func() { a.mcpSearchHeader(querySig) },
							renderList,
							nil,
						)
						ui.DynamicOn(func() string {
							a.readSnap()
							a.readAI()
							a.readOps()
							_, _, shown, chosen := computeState()
							return a.mcpDetailKey(shown, chosen)
						}, func(_ string) {
							_, _, shown, chosen := computeState()
							if chosen >= 0 {
								m := shown[chosen]
								scrollIslandSized(ui.Column().Style(style.Width(422), style.NoShrink(true)), "mcp-detail-scroll", nil, func() {
									a.mcpDetailBody(m)
								}, nil)
							}
						})
					})
				})
			})
		})
	})
}

func (a *App) mcpSearchHeader(query *ui.Signal[string]) {
	ui.Row().Style(style.Padding(6, 10), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.SearchField(query).Placeholder(locales.SearchServers()).Key("mcp-search").Ref(&a.filterField).Style(style.Grow(1))
	})
}

func (a *App) mcpListRows(shown []mcpItem, chosen int) {
	if len(shown) == 0 {
		cardNote(locales.NothingMatches())
	}
	for i, m := range shown {
		if m.builtin {
			a.hearthBuiltinRow(m, i == chosen)
			continue
		}
		if i == 0 || shown[i-1].builtin || shown[i-1].project != m.project {
			groupTitle(scopeName(m.project), a.mcpFiles(shown, m.project))
		}
		bgAttr := style.Hover(style.Background(pal.RowHover))
		if i == chosen {
			bgAttr = style.Background(pal.ActiveRow)
		}
		key := m.key()
		e := ui.ButtonBase().Key("mcp:"+key).Style(
			style.Gap(10), style.Padding(9, 14, 9, 12), style.Align(style.Center),
			style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
			bgAttr, colorFade,
		).Label(m.name).OnClick(func() {
			a.mcpChosen = key
			a.NotifyAI()
		})
		first := m.decls[0]
		e.Children(func() {
			icon := "terminal"
			if first.Transport != "stdio" {
				icon = "globe"
			}
			ui.Box().Style(style.Width(27), style.Height(27), style.NoShrink(true), style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
				ui.Icon(Icon(icon)).Style(style.Width(15), style.Height(15), style.TextColor(style.Palette.TextMuted))
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(m.name).Style(style.FontSize(13.5), style.SingleLine(true))
				ui.Text(first.Transport+" · "+tilde(launch(first), a.Home)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
			})
			if mcpItemHasKeychain(m) {
				aiTag(locales.McpKeychainTag(), pal.SuccessSoft, pal.SuccessText)
			}
			if ch, ok := a.mcpChecks[mcpDeclKey(m, a.mcpSelectedDecl(m))]; ok {
				switch {
				case ch.running:
					ui.Spinner().Label(locales.McpChecking())
				case ch.err == nil:
					aiTag(locales.McpStatusOK(len(ch.res.Tools)), pal.SuccessSoft, pal.SuccessText)
				default:
					aiTag(locales.McpStatusFailed(), pal.WarningSoft, pal.WarningText)
				}
			}
			switch {
			case m.missing():
				aiTag(locales.TagNoCommand(), pal.WarningSoft, pal.WarningText)
			case m.conflict():
				aiTag(locales.TagConflict(), pal.WarningSoft, pal.WarningText)
			case m.off():
				if a.ActiveMCPProfile != "" {
					aiTag(locales.McpProfileOffTag(), pal.Muted, style.Palette.TextMuted)
				} else {
					aiTag(locales.TagOff(), pal.Muted, style.Palette.TextMuted)
				}
			}
			agentAvatars(m.agents())
		})
	}
}

// mcpFiles are the files declaring the servers of a scope, as
// "~/.claude.json · ~/.codex/config.toml", relative to the project for a
// project's, and Claude Code's of one folder marked local.
func (a *App) mcpFiles(items []mcpItem, project string) string {
	var out []string
	for _, m := range items {
		if m.project != project || m.builtin {
			continue
		}
		for _, s := range m.decls {
			f := a.declFile(s)
			if !slices.Contains(out, f) {
				out = append(out, f)
			}
		}
	}
	return strings.Join(out, " · ")
}

// declFile is the file a server is declared in, as the list shows it.
func (a *App) declFile(s inventory.MCPServer) string {
	if s.Project != "" {
		if rel, err := filepath.Rel(s.Project, s.File); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
		return tilde(s.File, a.Home) + " (" + locales.ScopeLocal() + ")"
	}
	return tilde(s.File, a.Home)
}

// mcpProblems are the MCP issues, and the files that could not be read.
func (a *App) mcpProblems(found []issues.Issue) {
	var lines []string
	for _, is := range found {
		title, _ := issueText(is, a.Home)
		lines = append(lines, title)
	}
	if a.Snapshot != nil {
		lines = append(lines, a.Snapshot.MCPErrs...)
	}
	if len(lines) == 0 {
		return
	}
	ui.Row().Style(style.Gap(10), style.Padding(10, 12), style.Radius(12), style.Align(style.Start), style.Background(pal.WarningSoft)).Children(func() {
		ui.Icon(Icon("triangle-alert")).Style(style.Width(16), style.Height(16), style.NoShrink(true), style.TextColor(style.Palette.Warning))
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			for _, l := range lines {
				ui.Text(l).Style(style.FontSize(12), style.TextColor(pal.WarningText))
			}
		})
	})
}

// mcpDetail is the chosen server: how it starts, its variables with their
// values hidden, which agents declare it and where, and actions.
func (a *App) mcpDetail(m mcpItem) {
	listFrame(func() {
		a.mcpDetailBody(m)
	})
}

func (a *App) mcpDetailBody(m mcpItem) {
	c := ui.Current()
	first := m.decls[0]
	headerServer := first
	if m.builtin && a.HearthExecutable != "" {
		headerServer = inventory.MCPServer{Transport: "stdio", Command: a.HearthExecutable, Args: []string{"mcp"}}
	}
	ui.Column().Children(func() {
		ui.Column().Style(style.Gap(6), style.Padding(16, 16, 14, 16)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(m.name).Style(style.FontSize(17), style.FontWeight(500), style.Shrink(1), style.MinWidth(0), style.SingleLine(true))
				if m.builtin {
					aiTag(locales.McpBuiltinTag(), pal.AccentSoft, pal.AccentInk)
					ui.Box().Style(style.Grow(1))
					on := a.HearthMCP.IsEnabled()
					lbl := locales.McpEnabledLabel()
					if !on {
						lbl = locales.McpDisabledLabel()
					}
					ui.Text(lbl).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true), style.SingleLine(true))
					onSig := ui.NewSignal(on)
					toggle("mcp-hearth-enabled", onSig).Label(lbl).OnChange(func() {
						a.HearthMCP.SetEnabled(onSig.Peek())
						if a.OnSettings != nil {
							a.OnSettings()
						}
						a.NotifyAI()
					})
				} else {
					aiTag(scopeName(m.project)+" · "+first.Transport, pal.AccentSoft, pal.AccentInk)
				}
			})
			text := locales.DeclaredBy(len(m.agents()))
			if m.builtin {
				text = locales.HearthMCPDescription()
			}
			if m.conflict() {
				text += " " + locales.CommandsDiffer()
			}
			ui.Text(text).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
			ui.Row().Style(style.AlignSelf(style.Start), style.Gap(6), style.Padding(3, 4, 3, 8), style.Radius(6), style.Align(style.Center), style.MaxWidth(390), style.BorderWidth(1), style.BorderColor(pal.ControlBorder)).Children(func() {
				icon, copyLabel, copiedToast := "terminal", locales.McpCopyCommand(), locales.McpCommandCopied()
				if headerServer.Transport != "stdio" {
					icon, copyLabel, copiedToast = "globe", locales.McpCopyURL(), locales.McpURLCopied()
				}
				ui.Icon(Icon(icon)).Style(style.Width(13), style.Height(13), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
				clipped(launch(headerServer)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.MonoText), style.Shrink(1), style.MinWidth(0))
				iconButton("copy", copyLabel).OnClick(func() {
					c.WriteClipboard(launch(headerServer))
					c.Toast(copiedToast)
				})
			})
		})
		if m.builtin {
			a.hearthBuiltinCapabilitiesAndActivity()
		} else {
			a.mcpSecrets(m)
			a.mcpCheckView(m)
			detailSection(locales.VariablesHidden())
			var env, headers, kcKeys []string
			for _, s := range m.decls {
				for _, n := range s.Env {
					if !slices.Contains(env, n) {
						env = append(env, n)
					}
				}
				for _, n := range s.Headers {
					if !slices.Contains(headers, n) {
						headers = append(headers, n)
					}
				}
				for _, n := range s.KeychainSecrets {
					if !slices.Contains(kcKeys, n) {
						kcKeys = append(kcKeys, n)
					}
				}
			}
			if len(env)+len(headers)+len(kcKeys) == 0 {
				ui.Text(locales.NoVariables()).Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.Padding(4, 16, 10, 16))
			}
			// plain reports a value of the name some declaration writes out.
			plain := func(name string, header bool) bool {
				return slices.ContainsFunc(m.decls, func(s inventory.MCPServer) bool {
					if header {
						return slices.Contains(s.PlainHeaders, name)
					}
					return slices.Contains(s.PlainEnv, name)
				})
			}
			variable := func(name, caption string, plain bool) {
				ui.Row().Style(style.Gap(8), style.Padding(5, 16), style.Align(style.Center)).Children(func() {
					ui.Text(name).Style(style.Font(FontMono), style.FontSize(12), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					color := pal.TextFaint
					if plain {
						caption, color = "  "+locales.PlainText(), pal.WarningText
					}
					ui.Text("••••••"+caption).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(color), style.SingleLine(true))
				})
			}
			for _, n := range kcKeys {
				ui.Row().Style(style.Gap(8), style.Padding(5, 16), style.Align(style.Center)).Children(func() {
					ui.Text(n).Style(style.Font(FontMono), style.FontSize(12), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					aiTag(locales.McpKeychainTag(), pal.SuccessSoft, pal.SuccessText)
				})
			}
			for _, n := range env {
				variable(n, "", plain(n, false))
			}
			for _, n := range headers {
				variable(n, "  "+locales.HeaderCaption(), plain(n, true))
			}
		}
		detailSection(locales.WhereDeclared())
		ids := a.foundIDs()
		for _, id := range m.agents() {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		for _, id := range ids {
			i := slices.IndexFunc(m.decls, func(s inventory.MCPServer) bool { return s.Agent == id })
			ui.Row().Style(style.Gap(10), style.Padding(5, 16), style.Align(style.Center)).Children(func() {
				agentTile(id, 24)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					ui.Text(agentTitle(id)).Style(style.FontSize(13), style.SingleLine(true))
					if i < 0 {
						ui.Text(locales.NotDeclared()).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
						return
					}
					s := m.decls[i]
					caption, color := a.declFile(s)+" · "+tilde(s.Command, a.Home), pal.TextFaint
					if s.Transport != "stdio" {
						caption = a.declFile(s)
					}
					pathMismatch := m.builtin && a.HearthExecutable != "" && !hearthMCPPathMatches(s, a.HearthExecutable)
					switch {
					case s.Missing:
						caption, color = caption+" · "+locales.CommandMissing(), pal.WarningText
					case pathMismatch:
						caption, color = caption+" · "+locales.HearthMCPPathDiffers(), pal.WarningText
					case launch(s) != launch(headerServer):
						color = pal.WarningText
					}
					tipIfTruncated(ui.Text(caption).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(color), style.SingleLine(true)), caption)
				})
				if i >= 0 && m.builtin && a.HearthExecutable != "" && !hearthMCPPathMatches(m.decls[i], a.HearthExecutable) && a.BuildPlan != nil && ops.MCPEditable(m.decls[i]) {
					srv := m.decls[i]
					ui.Button(locales.HearthMCPUpdatePath()).Key("mcp-update-path:"+id).Style(style.Height(24), style.Padding(0, 8), style.NoShrink(true)).
						Tooltip(locales.HearthMCPUpdatePathTip(tilde(a.HearthExecutable, a.Home))).Disabled(a.op.running()).
						OnClick(func() {
							a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
								return ops.HearthMCPUpdatePlan(srv, a.HearthExecutable, env, agentTitle)
							}, a.proposeThen(a.refreshAIAfter))
						})
				}
				if i >= 0 && m.decls[i].Disabled {
					aiTag(locales.TagOff(), pal.Muted, style.Palette.TextMuted)
				} else if i >= 0 && m.decls[i].AutoApproved {
					aiTag(locales.McpAutoApprovedTag(), pal.SuccessSoft, pal.SuccessText)
				}
				a.mcpAgentControl(m, id, i)
			})
		}
		if !m.builtin && (a.canOpenFile() || a.Shell != nil) {
			openLabel := locales.OpenFile(filepath.Base(first.File))
			ui.Row().Style(style.Gap(8), style.Padding(12, 16, 14, 16), style.BorderColor(pal.Line), style.Align(style.Center), style.Wrap(true), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				if a.canOpenFile() {
					ui.Button("").Key("mcp-open").Style(style.Height(controlHeight), style.NoShrink(true)).Label(openLabel).Tooltip(openLabel).OnClick(func() { a.openFile(first.File) }).Children(func() {
						ui.Icon(Icon("external-link")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
						ui.Text(locales.OpenShort()).Style(style.SingleLine(true))
					})
				}
				if a.Shell != nil {
					ui.Button("").Key("mcp-reveal").Style(style.Height(controlHeight), style.NoShrink(true)).Label(showInFolder()).Tooltip(showInFolder()).OnClick(func() { a.Shell.ShowItemInFolder(first.File) }).Children(func() {
						ui.Icon(Icon("folder-open")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
						ui.Text(showInFolderShort()).Style(style.SingleLine(true))
					})
				}
			})
		}
	})
}

// mcpSecrets warns of the secrets m's declarations write out, each with
// buttons to move them into OS Keychain (via hearth env exec) or env vars.
func (a *App) mcpSecrets(m mcpItem) {
	for _, s := range m.decls {
		if !s.PlainSecret() {
			continue
		}
		srv := s
		canKeychain := a.BuildKeychainSecretPlan != nil && a.KeychainAvailable != nil && a.KeychainAvailable() && ops.SecretKeychainMovable(srv)
		canEnv := a.BuildPlan != nil && ops.SecretMovable(srv)
		ui.Row().Style(style.Gap(10), style.Margin(0, 16, 12, 16), style.Padding(10, 10, 10, 12), style.Radius(10), style.Align(style.Center), style.Background(pal.WarningSoft)).Children(func() {
			ui.Icon(Icon("triangle-alert")).Style(style.Width(16), style.Height(16), style.NoShrink(true), style.TextColor(style.Palette.Warning))
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(locales.McpSecretTitle()+" · "+agentTitle(srv.Agent)).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(pal.WarningText))
				text := a.declFile(srv) + " · " + secretWhat(srv)
				if (!canKeychain && !canEnv) || srv.PlainArgs {
					text += ". " + locales.SecretByHand()
				}
				ui.Text(text).Style(style.FontSize(11.5), style.TextColor(pal.WarningText))
			})
			if canKeychain || canEnv {
				ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					if canKeychain {
						ui.Button("").Key("mcp-secret-kc:"+srv.Agent).Style(style.Height(24), style.Padding(0, 10), style.NoShrink(true), style.Background(style.Palette.Text), style.BorderColor(style.Palette.Text)).
							Label(locales.McpMoveToKeychain()).OnClick(func() {
							a.BuildKeychainSecretPlan(srv, agentTitle, a.proposeThen(a.refreshAIAfter))
						}).Children(func() {
							ui.Text(locales.McpMoveToKeychain()).Style(style.FontSize(12), style.TextColor(style.Palette.Background), style.SingleLine(true))
						})
					}
					if canEnv {
						if canKeychain {
							ui.Button(locales.McpMoveToEnvVar()).Key("mcp-secret:"+srv.Agent).Style(style.Height(24), style.Padding(0, 8), style.NoShrink(true)).
								OnClick(func() { a.moveSecrets(srv) })
						} else {
							ui.Button("").Key("mcp-secret:"+srv.Agent).Style(style.Height(24), style.Padding(0, 10), style.NoShrink(true), style.Background(style.Palette.Text), style.BorderColor(style.Palette.Text)).
								Label(locales.SecretMove()).OnClick(func() { a.moveSecrets(srv) }).Children(func() {
								ui.Text(locales.SecretMove()).Style(style.FontSize(12), style.TextColor(style.Palette.Background), style.SingleLine(true))
							})
						}
					}
				})
			}
		})
	}
}

// mcpAgentControl is what the agent id can do with m, i its declaration
// in m.decls or -1: connect the server as another agent declares it,
// turn it on or off where the agent has a setting for it, remove it, and
// open the file that declares it. The plans are made in the background:
// they read the files.
func (a *App) mcpAgentControl(m mcpItem, id string, i int) {
	plans := a.BuildPlan != nil && id != "aider"
	propose := func(build func(env sysenv.Env) (ops.Plan, error)) {
		a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) { return build(env) }, a.proposeThen(a.refreshAIAfter))
	}
	if i < 0 {
		if plans {
			from := m.decls[0]
			toggleAction("mcp-connect:"+id, func() bool { return false }, func(bool) {
				propose(func(env sysenv.Env) (ops.Plan, error) {
					if m.builtin {
						return ops.HearthMCPPlan(a.HearthExecutable, id, env, agentTitle)
					}
					return ops.MCPConnectPlan(from, id, env, agentTitle)
				})
			}).Label(locales.SkillConnect()).Tooltip(locales.McpAgentConnectFor(agentTitle(id))).Disabled(a.op.running())
		}
		return
	}
	s := m.decls[i]
	removable := plans && ops.MCPRemovable(s)
	editable := plans && ops.MCPEditable(s)
	approvable := plans && ops.MCPAutoApproves(s)
	canFile := a.canOpenFile() || a.Shell != nil
	if canFile || removable || editable || approvable {
		ui.Row().Key("mcp-menu:" + id).Style(style.NoShrink(true)).Children(func() {
			rowMenu(iconButton("ellipsis", locales.MoreActions()), func(menu *ui.Menu) {
				if canFile {
					if a.canOpenFile() {
						menu.Item(locales.OpenFile(filepath.Base(s.File))).Icon(menuIcon("file-text")).OnClick(func() {
							a.openFile(s.File)
						})
					}
					if a.Shell != nil {
						menu.Item(showInFolder()).Icon(menuIcon("folder-open")).OnClick(func() {
							a.Shell.ShowItemInFolder(s.File)
						})
					}
				}
				if approvable {
					if canFile {
						menu.Separator()
					}
					if s.AutoApproved {
						menu.Item(locales.McpRequireConfirmAction()).Icon(menuIcon("shield")).OnClick(func() {
							propose(func(env sysenv.Env) (ops.Plan, error) {
								return ops.MCPAutoApprovePlan(s, false, env, agentTitle)
							})
						})
					} else {
						menu.Item(locales.McpAutoApproveAction()).Icon(menuIcon("shield")).OnClick(func() {
							propose(func(env sysenv.Env) (ops.Plan, error) {
								return ops.MCPAutoApprovePlan(s, true, env, agentTitle)
							})
						})
					}
				}
				if editable {
					if canFile || approvable {
						menu.Separator()
					}
					if m.builtin && a.HearthExecutable != "" && !hearthMCPPathMatches(s, a.HearthExecutable) {
						menu.Item(locales.HearthMCPUpdatePath()).Icon(menuIcon("refresh-cw")).OnClick(func() {
							propose(func(env sysenv.Env) (ops.Plan, error) {
								return ops.HearthMCPUpdatePlan(s, a.HearthExecutable, env, agentTitle)
							})
						})
					}
					menu.Item(locales.McpEditEllipsis()).Icon(menuIcon("sliders-horizontal")).OnClick(func() {
						a.openEditMCPForm(s)
					})
				}
				if removable {
					if canFile || approvable || editable {
						menu.Separator()
					}
					dangerItem(menu.Item(locales.McpRemove(agentTitle(id))).Icon(menuIcon("trash-2"))).OnClick(func() {
						propose(func(env sysenv.Env) (ops.Plan, error) { return ops.MCPRemovePlan(s, env, agentTitle) })
					})
				}
			})
		})
	}
	if plans && ops.MCPToggles(s) {
		label := locales.McpOnFor(agentTitle(id))
		toggleAction("mcp-on:"+id, func() bool { return !s.Disabled }, func(next bool) {
			propose(func(env sysenv.Env) (ops.Plan, error) { return ops.MCPEnablePlan(s, next, env, agentTitle) })
		}).Label(label).Tooltip(label).Disabled(a.op.running())
	} else if removable {
		label := locales.McpAgentToggleFor(agentTitle(id))
		toggleAction("mcp-on:"+id, func() bool { return true }, func(bool) {
			propose(func(env sysenv.Env) (ops.Plan, error) { return ops.MCPRemovePlan(s, env, agentTitle) })
		}).Label(label).Tooltip(label).Disabled(a.op.running())
	}
}

func hearthMCPPathMatches(s inventory.MCPServer, executable string) bool {
	if executable == "" {
		return true
	}
	if s.Transport != "stdio" || !slices.Equal(s.Args, []string{"mcp"}) {
		return false
	}
	return filepath.Clean(s.Command) == filepath.Clean(executable)
}

// mcpCheck is the last check of an MCP server: the key of its item and
// declaration, and once done, what the server answered or why it failed.
type mcpCheck struct {
	key      string
	running  bool
	res      ai.MCPCheck
	err      error
	allTools bool
}

const (
	// shownTools is how many tools a check lists before "Show N more".
	shownTools = 8
	// shownErrLines is how many last lines of a failure it shows.
	shownErrLines = 12
)

// mcpCheckView checks m on a button: Hearth starts, or reaches, the chosen
// declaration as the agent would, and lists its tools, resources, prompts and
// stderr, or says why it does not answer. When multiple declarations exist,
// the user can select which one to test.
func (a *App) mcpCheckView(m mcpItem) {
	if a.CheckMCP == nil {
		return
	}
	idx := a.mcpSelectedDecl(m)
	detailSection(locales.McpCheckSection())
	if len(m.decls) > 1 {
		agentCounts := map[string]int{}
		for _, d := range m.decls {
			agentCounts[d.Agent]++
		}
		segs := make([]segment, len(m.decls))
		for i, d := range m.decls {
			label := agentTitle(d.Agent)
			if agentCounts[d.Agent] > 1 && d.File != "" {
				label += " · " + filepath.Base(d.File)
			}
			segs[i] = segment{label: label}
		}
		selSig := ui.NewSignal(idx)
		ui.Row().Style(style.Padding(0, 16, 8, 16), style.Wrap(true)).Children(func() {
			segments("mcp-check-decl:"+m.key(), selSig, segs).OnChange(func() {
				if a.mcpCheckDecl == nil {
					a.mcpCheckDecl = map[string]int{}
				}
				a.mcpCheckDecl[m.key()] = selSig.Peek()
				a.NotifyAI()
			})
		})
	}
	s := m.decls[idx]
	declKey := mcpDeclKey(m, idx)
	ch := a.mcpChecks[declKey]
	check := func() {
		a.startMCPCheck(m, idx)
	}
	// The icon stays by the first line of a long message.
	ui.Row().Style(style.Gap(8), style.Padding(0, 16, 10, 16), style.Align(style.Start)).Children(func() {
		text := func(s string, color style.Color) {
			ui.Text(s).Style(style.FontSize(12.5), style.TextColor(color), style.Grow(1), style.MinWidth(0))
		}
		switch {
		case ch.running:
			ui.Spinner().Label(locales.McpChecking())
			text(locales.McpChecking(), style.Palette.TextMuted)
		case ch.key == "":
			text(locales.McpCheckHint(agentTitle(s.Agent)), style.Palette.TextMuted)
		case ch.err == nil:
			ui.Icon(Icon("circle-check")).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.Margin(2, 0, 0, 0), style.TextColor(style.Palette.Success))
			name := strings.TrimSpace(ch.res.Server + " " + ch.res.Version)
			text(locales.McpAnswered(cmp.Or(name, m.name), seconds(ch.res.Took), len(ch.res.Tools)), style.Palette.Text)
		default:
			ui.Icon(Icon("circle-alert")).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.Margin(2, 0, 0, 0), style.TextColor(pal.WarningText))
			text(mcpFailure(ch.err), pal.WarningText)
		}
		if !ch.running {
			label := locales.McpCheck()
			if ch.key != "" {
				label = locales.McpCheckAgain()
			}
			ui.Button(label).Key("mcp-check").Style(style.NoShrink(true)).OnClick(check)
		}
	})
	if ch.running || ch.key == "" {
		return
	}
	if ch.err != nil {
		lines := strings.Split(ch.err.Error(), "\n")
		lines = lines[max(0, len(lines)-shownErrLines):]
		ui.Text(strings.Join(lines, "\n")).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.MonoText), style.Margin(0, 16, 12, 16), style.Padding(8, 10), style.Radius(6), style.Background(pal.Subtle)).Selectable()
		if trimmed := strings.TrimSpace(ch.res.Stderr); trimmed != "" && trimmed != strings.TrimSpace(ch.err.Error()) {
			ui.Text(locales.McpTabStderr()).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(pal.TextFaint), style.Padding(0, 16, 4, 16))
			ui.Text(trimmed).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.MonoText), style.Margin(0, 16, 12, 16), style.Padding(8, 10), style.Radius(6), style.Background(pal.Subtle)).Selectable()
		}
		return
	}
	tab := 0
	if a.mcpCheckTab != nil {
		tab = a.mcpCheckTab[declKey]
	}
	stderrCount := ""
	if trimmed := strings.TrimSpace(ch.res.Stderr); trimmed != "" {
		stderrCount = strconv.Itoa(len(strings.Split(trimmed, "\n")))
	}
	tabSegs := []segment{
		{label: locales.McpTabTools(), count: strconv.Itoa(len(ch.res.Tools))},
		{label: locales.McpTabResources(), count: strconv.Itoa(len(ch.res.Resources))},
		{label: locales.McpTabPrompts(), count: strconv.Itoa(len(ch.res.Prompts))},
		{label: locales.McpTabStderr(), count: stderrCount},
	}
	tabSig := ui.NewSignal(tab)
	ui.Row().Style(style.Padding(0, 16, 8, 16), style.Wrap(true)).Children(func() {
		segments("mcp-check-tabs:"+declKey, tabSig, tabSegs).OnChange(func() {
			if a.mcpCheckTab == nil {
				a.mcpCheckTab = map[string]int{}
			}
			a.mcpCheckTab[declKey] = tabSig.Peek()
			a.NotifyAI()
		})
	})
	switch tab {
	case 0:
		if len(ch.res.Tools) == 0 {
			ui.Text(locales.McpNoTools()).Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.Padding(0, 16, 10, 16))
			return
		}
		tools := ch.res.Tools
		if !ch.allTools && len(tools) > shownTools {
			tools = tools[:shownTools]
		}
		for _, tool := range tools {
			ui.Row().Style(style.Gap(10), style.Padding(3, 16), style.Align(style.Baseline)).Children(func() {
				clipped(tool.Name).Style(style.Font(FontMono), style.FontSize(12), style.NoShrink(true), style.MaxWidth(200))
				clipped(tool.Description).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.Shrink(1), style.MinWidth(0))
			})
		}
		if more := len(ch.res.Tools) - len(tools); more > 0 {
			ui.Row().Style(style.Padding(4, 16, 10, 16)).Children(func() {
				key := declKey
				ui.Button(locales.McpMoreTools(more)).Key("mcp-tools-more").OnClick(func() {
					if cur, ok := a.mcpChecks[key]; ok {
						cur.allTools = true
						a.mcpChecks[key] = cur
						a.NotifyAI()
					}
				})
			})
		} else {
			ui.Box().Style(style.Height(8))
		}
	case 1:
		if len(ch.res.Resources) == 0 {
			ui.Text(locales.McpNoResources()).Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.Padding(0, 16, 10, 16))
			return
		}
		for _, res := range ch.res.Resources {
			ui.Column().Style(style.Gap(1), style.Padding(4, 16)).Children(func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					clipped(cmp.Or(res.Name, res.URI)).Style(style.Font(FontMono), style.FontSize(12), style.Grow(1), style.MinWidth(0))
					if res.MIMEType != "" {
						ui.Text(res.MIMEType).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.NoShrink(true), style.SingleLine(true))
					}
				})
				meta := res.URI
				if res.Description != "" {
					meta = res.URI + " · " + res.Description
				}
				if meta != "" {
					clipped(meta).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
				}
			})
		}
		ui.Box().Style(style.Height(8))
	case 2:
		if len(ch.res.Prompts) == 0 {
			ui.Text(locales.McpNoPrompts()).Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.Padding(0, 16, 10, 16))
			return
		}
		for _, pr := range ch.res.Prompts {
			ui.Row().Style(style.Gap(10), style.Padding(3, 16), style.Align(style.Baseline)).Children(func() {
				clipped(pr.Name).Style(style.Font(FontMono), style.FontSize(12), style.NoShrink(true), style.MaxWidth(200))
				clipped(pr.Description).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.Shrink(1), style.MinWidth(0))
			})
		}
		ui.Box().Style(style.Height(8))
	case 3:
		trimmed := strings.TrimSpace(ch.res.Stderr)
		if trimmed == "" {
			ui.Text(locales.McpNoStderr()).Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.Padding(0, 16, 10, 16))
			return
		}
		a.containScroll("mcp-stderr:"+declKey, ui.ScrollView().Key("mcp-stderr-scroll:"+declKey)).Style(style.MaxHeight(180), style.Margin(0, 16, 12, 16), style.Radius(6), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
			ui.Text(trimmed).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.MonoText), style.Padding(8, 10)).Selectable()
		})
	}
}

// mcpFailure says why a check failed.
func mcpFailure(err error) string {
	e, ok := errors.AsType[*ai.MCPError](err)
	if !ok {
		return locales.McpFailed()
	}
	switch e.Kind {
	case ai.MCPNotFound:
		return locales.McpFailNotFound()
	case ai.MCPExited:
		return locales.McpFailExited()
	case ai.MCPTimedOut:
		return locales.McpFailTimedOut()
	case ai.MCPUnreachable:
		return locales.McpFailUnreachable()
	case ai.MCPDenied:
		return locales.McpFailDenied()
	}
	return locales.McpFailed()
}

var mcpCapableAgents = []string{"claude", "codex", "copilot", "gemini", "antigravity", "cursor", "opencode", "devin", "grok", "kimi"}

type mcpKVRow struct {
	key    string
	val    string
	reveal bool
}

type mcpFormState struct {
	open       bool
	edit       bool
	loading    bool
	err        string
	orig       inventory.MCPServer
	name       string
	agent      int
	agentLabel string
	scope      int
	scopeLabel string
	transport  int // 0=stdio, 1=http, 2=sse
	command    string
	args       string
	argsRows   []string
	url        string
	env        string
	envRows    []mcpKVRow
	headers    string
	headerRows []mcpKVRow
}

func (a *App) defaultMCPAgentIndex() int {
	for _, id := range a.foundIDs() {
		if idx := slices.Index(mcpCapableAgents, id); idx >= 0 {
			return idx
		}
	}
	return 0
}

func (a *App) openAddMCPForm() {
	idx := a.defaultMCPAgentIndex()
	a.mcpForm = &mcpFormState{
		open:       true,
		agent:      idx,
		agentLabel: agentTitle(mcpCapableAgents[idx]),
		scopeLabel: locales.ScopeUser(),
	}
	a.NotifyAI()
}

func mapToKVRows(m map[string]string) []mcpKVRow {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]mcpKVRow, len(keys))
	for i, k := range keys {
		out[i] = mcpKVRow{key: k, val: m[k]}
	}
	return out
}

func kvRowsToMap(rows []mcpKVRow) (map[string]string, error) {
	var out map[string]string
	for _, r := range rows {
		k := strings.TrimSpace(r.key)
		v := strings.TrimSpace(r.val)
		if k == "" && v == "" {
			continue
		}
		if k == "" {
			return nil, errors.New(locales.McpFormBadKV(v))
		}
		if out == nil {
			out = map[string]string{}
		}
		out[k] = v
	}
	return out, nil
}

func (a *App) openEditMCPForm(s inventory.MCPServer) {
	f := &mcpFormState{
		open:    true,
		edit:    true,
		loading: true,
		orig:    s,
		name:    s.Name,
		agent:   max(0, slices.Index(mcpCapableAgents, s.Agent)),
	}
	a.mcpForm = f
	if a.BuildPlan == nil {
		f.loading = false
		a.NotifyAI()
		return
	}
	a.NotifyAI()
	var loaded ai.MCPDef
	a.BuildPlan(func(_ sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		var err error
		loaded, err = ai.ReadMCPDef(s)
		return ops.Plan{}, err
	}, func(_ ops.Plan, err error) {
		if a.mcpForm != f {
			return
		}
		f.loading = false
		if err != nil {
			f.err = err.Error()
			a.NotifyAI()
			return
		}
		switch loaded.Transport {
		case "http":
			f.transport = 1
		case "sse":
			f.transport = 2
		default:
			f.transport = 0
		}
		f.command = loaded.Command
		f.args = joinMCPArgs(loaded.Args)
		f.argsRows = slices.Clone(loaded.Args)
		f.url = loaded.URL
		f.env = formatKVLines(loaded.Env, "=")
		f.envRows = mapToKVRows(loaded.Env)
		f.headers = formatKVLines(loaded.Headers, ": ")
		f.headerRows = mapToKVRows(loaded.Headers)
		a.NotifyAI()
	})
}

func (a *App) mcpKVEditor(idPrefix, title, keyPlaceholder, addLabel, hint string, rows *[]mcpKVRow) {
	rev := ui.NewSignal(0)
	bump := func() { rev.Update(func(v int) int { return v + 1 }) }
	ui.Column().Style(style.Gap(6)).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
			ui.Text(title).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1))
			ui.Button(addLabel).Key(idPrefix+"-add").Style(style.Height(26), style.Padding(0, 8)).OnClick(func() {
				*rows = append(*rows, mcpKVRow{})
				bump()
			})
		})
		ui.DynamicOn(func() [2]int {
			a.readAI()
			return [2]int{rev.Get(), len(*rows)}
		}, func(_ [2]int) {
			for i := range *rows {
				idx := i
				keySig := ui.NewSignal((*rows)[idx].key)
				valSig := ui.NewSignal((*rows)[idx].val)
				revealSig := ui.NewSignal((*rows)[idx].reveal)
				ui.Watch(keySig.Get, func(v, _ string) {
					if idx < len(*rows) {
						(*rows)[idx].key = v
					}
				})
				ui.Watch(valSig.Get, func(v, _ string) {
					if idx < len(*rows) {
						(*rows)[idx].val = v
					}
				})
				ui.Row().Key(idPrefix+"-row-"+strconv.Itoa(idx)).Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.TextInput(keySig).
						Placeholder(keyPlaceholder).
						Key(idPrefix+"-k-"+strconv.Itoa(idx)).
						Style(style.Font(FontMono), style.Width(160), style.NoShrink(true)).Label(keyPlaceholder)
					ui.TextInput(valSig).
						Placeholder(locales.McpFormValuePlaceholder()).
						Password(func() bool { return !revealSig.Get() }).
						Key(idPrefix+"-v-"+strconv.Itoa(idx)).
						Style(style.Font(FontMono), style.Grow(1), style.MinWidth(0)).Label(locales.McpFormValuePlaceholder())
					toggleReveal := func() {
						next := !revealSig.Peek()
						revealSig.Set(next)
						if idx < len(*rows) {
							(*rows)[idx].reveal = next
						}
					}
					ui.Show(revealSig.Get, func() {
						iconButton("eye-off", locales.McpFormHideValue()).OnClick(toggleReveal)
					}, func() {
						iconButton("eye", locales.McpFormShowValue()).OnClick(toggleReveal)
					})
					iconButton("x", locales.McpFormRemoveRow()).OnClick(func() {
						if idx < len(*rows) {
							*rows = slices.Delete(slices.Clone(*rows), idx, idx+1)
							bump()
						}
					})
				})
			}
		})
		if hint != "" {
			ui.Text(hint).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
		}
	})
}

func (a *App) mcpFormDialog() {
	openSig := boundSignal(
		func() bool {
			a.readAI()
			return a.mcpForm != nil && a.mcpForm.open
		},
		func(v bool) {
			if !v && a.mcpForm != nil {
				f := a.mcpForm
				f.open = false
				f.env = ""
				f.headers = ""
				f.envRows = nil
				f.headerRows = nil
				a.NotifyAI()
			}
		},
	)
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		f := a.mcpForm
		if f == nil {
			return
		}
		closeDlg := func() { openSig.Set(false) }
		styleDialogPanel(backdrop, panel, 580)
		title := locales.McpFormAddTitle()
		if f.edit {
			title = locales.McpFormEditTitle(f.orig.Name)
		}
		agentOptions := make([]string, len(mcpCapableAgents))
		for i, id := range mcpCapableAgents {
			agentOptions[i] = agentTitle(id)
		}
		if f.agent < 0 || f.agent >= len(agentOptions) {
			f.agent = 0
		}
		f.agentLabel = agentOptions[f.agent]
		scopeOptions := []string{locales.ScopeUser()}
		baseCounts := make(map[string]int, len(a.Projects))
		for _, pr := range a.Projects {
			baseCounts[filepath.Base(pr.Dir)]++
		}
		for _, pr := range a.Projects {
			base := filepath.Base(pr.Dir)
			if baseCounts[base] > 1 {
				base = tilde(pr.Dir, a.Home)
			}
			scopeOptions = append(scopeOptions, base)
		}
		if f.scope < 0 || f.scope >= len(scopeOptions) {
			f.scope = 0
		}
		f.scopeLabel = scopeOptions[f.scope]
		transportNames := []string{"stdio", "http", "sse"}
		submit := func() {
			f.err = ""
			a.NotifyAI()
			def := ai.MCPDef{Transport: transportNames[f.transport]}
			if def.Transport == "stdio" {
				def.Command = strings.TrimSpace(f.command)
				if len(f.argsRows) > 0 {
					for _, arg := range f.argsRows {
						if trimmed := strings.TrimSpace(arg); trimmed != "" {
							def.Args = append(def.Args, trimmed)
						}
					}
				} else if strings.TrimSpace(f.args) != "" {
					def.Args = splitMCPArgs(f.args)
				}
				var envMap map[string]string
				var err error
				if len(f.envRows) > 0 {
					envMap, err = kvRowsToMap(f.envRows)
				} else if strings.TrimSpace(f.env) != "" {
					envMap, err = parseKVLines(f.env, false)
				}
				if err != nil {
					f.err = err.Error()
					a.NotifyAI()
					return
				}
				def.Env = envMap
			} else {
				def.URL = strings.TrimSpace(f.url)
				var hdrMap map[string]string
				var err error
				if len(f.headerRows) > 0 {
					hdrMap, err = kvRowsToMap(f.headerRows)
				} else if strings.TrimSpace(f.headers) != "" {
					hdrMap, err = parseKVLines(f.headers, true)
				}
				if err != nil {
					f.err = err.Error()
					a.NotifyAI()
					return
				}
				def.Headers = hdrMap
			}
			if a.BuildPlan == nil {
				return
			}
			if f.edit {
				orig := f.orig
				a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
					return ops.MCPEditPlan(orig, def, env, agentTitle)
				}, func(p ops.Plan, err error) {
					if err != nil {
						f.err = err.Error()
						a.NotifyAI()
						return
					}
					closeDlg()
					a.proposeThen(a.refreshAIAfter)(p, nil)
				})
				return
			}
			agentID := mcpCapableAgents[f.agent]
			project := ""
			if f.scope > 0 && f.scope-1 < len(a.Projects) {
				project = a.Projects[f.scope-1].Dir
			}
			name := strings.TrimSpace(f.name)
			a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
				return ops.MCPAddPlan(name, agentID, project, def, env, agentTitle)
			}, func(p ops.Plan, err error) {
				if err != nil {
					f.err = err.Error()
					a.NotifyAI()
					return
				}
				closeDlg()
				a.proposeThen(a.refreshAIAfter)(p, nil)
			})
		}
		ui.Column().Children(func() {
			dialogHeader(title, "", "mcp-form-x", closeDlg)
			ui.ScrollView().Style(style.MaxHeight(520)).Children(func() {
				ui.Column().Style(style.Gap(12), style.Padding(16, dialogPadX)).Children(func() {
					ui.DynamicOn(func() bool {
						a.readAI()
						return f.loading
					}, func(loading bool) {
						if loading {
							ui.Text(locales.Loading()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
							return
						}
						nameSig := ui.NewSignal(f.name)
						ui.Watch(nameSig.Get, func(v, _ string) { f.name = v })
						agentSig := ui.NewSignal(f.agentLabel)
						scopeSig := ui.NewSignal(f.scopeLabel)
						transportSig := boundSignal(
							func() int { a.readAI(); return f.transport },
							func(v int) { f.transport = v; a.NotifyAI() },
						)
						commandSig := ui.NewSignal(f.command)
						ui.Watch(commandSig.Get, func(v, _ string) { f.command = v })
						urlSig := ui.NewSignal(f.url)
						ui.Watch(urlSig.Get, func(v, _ string) { f.url = v })

						if f.edit {
							ui.Text(agentTitle(f.orig.Agent)+" · "+a.declFile(f.orig)).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
						} else {
							ui.Column().Style(style.Gap(4)).Children(func() {
								ui.Text(locales.McpFormName()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
								ui.TextInput(nameSig).Placeholder("github").Key("mcp-form-name").Label(locales.McpFormName()).AutoFocus()
							})
							ui.Row().Style(style.Gap(12)).Children(func() {
								ui.Column().Style(style.Grow(1), style.Basis(0), style.Gap(4)).Children(func() {
									ui.Text(locales.McpFormAgent()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
									styledSelect(agentSig, agentOptions).Label(locales.McpFormAgent()).Style(style.Width(style.Fill)).OnChange(func() {
										f.agentLabel = agentSig.Peek()
										if i := slices.Index(agentOptions, f.agentLabel); i >= 0 {
											f.agent = i
										}
									})
								})
								ui.Column().Style(style.Grow(1), style.Basis(0), style.Gap(4)).Children(func() {
									ui.Text(locales.McpFormScope()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
									styledSelect(scopeSig, scopeOptions).Label(locales.McpFormScope()).Style(style.Width(style.Fill)).OnChange(func() {
										f.scopeLabel = scopeSig.Peek()
										if i := slices.Index(scopeOptions, f.scopeLabel); i >= 0 {
											f.scope = i
										}
									})
								})
							})
						}
						ui.Column().Style(style.Gap(4)).Children(func() {
							ui.Text(locales.McpFormTransport()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
							segments("mcp-form-transport", transportSig, []segment{{label: "stdio"}, {label: "http"}, {label: "sse"}})
						})
						ui.DynamicOn(transportSig.Get, func(tr int) {
							if tr == 0 {
								ui.Column().Style(style.Gap(4)).Children(func() {
									ui.Text(locales.McpFormCommand()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
									ui.TextInput(commandSig).Placeholder("npx").Key("mcp-form-command").Label(locales.McpFormCommand())
								})
								argsRev := ui.NewSignal(0)
								bumpArgs := func() { argsRev.Update(func(v int) int { return v + 1 }) }
								ui.Column().Style(style.Gap(6)).Children(func() {
									ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
										ui.Text(locales.McpFormArgs()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1))
										ui.Button(locales.McpFormAddArg()).Key("mcp-form-arg-add").Style(style.Height(26), style.Padding(0, 8)).OnClick(func() {
											f.argsRows = append(f.argsRows, "")
											bumpArgs()
										})
									})
									ui.DynamicOn(func() [2]int {
										a.readAI()
										return [2]int{argsRev.Get(), len(f.argsRows)}
									}, func(_ [2]int) {
										for i := range f.argsRows {
											idx := i
											argSig := ui.NewSignal(f.argsRows[idx])
											ui.Watch(argSig.Get, func(v, _ string) {
												if idx < len(f.argsRows) {
													f.argsRows[idx] = v
												}
											})
											ui.Row().Key("mcp-form-arg-row-"+strconv.Itoa(idx)).Style(style.Gap(6), style.Align(style.Center)).Children(func() {
												ui.TextInput(argSig).
													Placeholder(locales.McpFormArgPlaceholder()).
													Key("mcp-form-arg-"+strconv.Itoa(idx)).
													Style(style.Font(FontMono), style.Grow(1), style.MinWidth(0)).Label(locales.McpFormArgs())
												iconButton("x", locales.McpFormRemoveArg()).OnClick(func() {
													if idx < len(f.argsRows) {
														f.argsRows = slices.Delete(slices.Clone(f.argsRows), idx, idx+1)
														bumpArgs()
													}
												})
											})
										}
									})
								})
								a.mcpKVEditor("mcp-form-env", locales.McpFormEnv(), locales.McpFormKeyPlaceholder(), locales.McpFormAddEnv(), locales.McpFormEnvHint(), &f.envRows)
							} else {
								ui.Column().Style(style.Gap(4)).Children(func() {
									ui.Text(locales.McpFormURL()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
									ui.TextInput(urlSig).Placeholder("https://mcp.example.com/mcp").Key("mcp-form-url").Label(locales.McpFormURL())
								})
								a.mcpKVEditor("mcp-form-hdr", locales.McpFormHeaders(), locales.McpFormHeaderKeyPlaceholder(), locales.McpFormAddHeader(), locales.McpFormHeadersHint(), &f.headerRows)
							}
						})
					})
					ui.Show(func() bool {
						a.readAI()
						return f.err != ""
					}, func() {
						ui.Text(func() string {
							a.readAI()
							return f.err
						}).Style(style.FontSize(12), style.TextColor(pal.WarningText))
					})
				})
			})
			dialogFooter(func() {
				ui.Button(locales.Cancel()).Style(style.Height(controlHeight)).OnClick(closeDlg)
				ui.PrimaryButton(locales.GlobalInstructionsPlan()).Style(style.Height(controlHeight)).Disabled(func() bool {
					a.readAI()
					return f.loading
				}).OnClick(submit)
			})
		})
	})
}

func splitMCPArgs(raw string) []string {
	var args []string
	var cur strings.Builder
	var quote rune
	inTok := false
	for _, r := range raw {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
			inTok = true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if inTok {
				args = append(args, cur.String())
				cur.Reset()
				inTok = false
			}
		default:
			cur.WriteRune(r)
			inTok = true
		}
	}
	if inTok {
		args = append(args, cur.String())
	}
	return args
}

func joinMCPArgs(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		if strings.ContainsAny(a, " \t\"'") {
			out[i] = strconv.Quote(a)
		} else {
			out[i] = a
		}
	}
	return strings.Join(out, " ")
}

func formatKVLines(m map[string]string, sep string) string {
	if len(m) == 0 {
		return ""
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	lines := make([]string, len(keys))
	for i, k := range keys {
		lines[i] = k + sep + m[k]
	}
	return strings.Join(lines, "\n")
}

func parseKVLines(raw string, allowColon bool) (map[string]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	out := map[string]string{}
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var k, v string
		var ok bool
		if allowColon {
			k, v, ok = strings.Cut(line, ":")
			if !ok {
				k, v, ok = strings.Cut(line, "=")
			}
		} else {
			k, v, ok = strings.Cut(line, "=")
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if !ok || k == "" {
			return nil, errors.New(locales.McpFormBadKV(line))
		}
		out[k] = v
	}
	return out, nil
}

func (a *App) mcpProfileBarKey() string {
	stats := ai.ComputeMCPProfileStats(a.allServers(), a.mcpChecksByName())
	var b strings.Builder
	b.WriteString(a.ActiveMCPProfile)
	b.WriteByte('|')
	b.WriteString(strconv.Itoa(stats.ActiveServers))
	b.WriteByte('/')
	b.WriteString(strconv.Itoa(stats.TotalServers))
	b.WriteByte('/')
	b.WriteString(strconv.Itoa(stats.ActiveTools))
	b.WriteByte('/')
	b.WriteString(strconv.Itoa(stats.ActiveTokens))
	b.WriteByte('/')
	b.WriteString(strconv.Itoa(stats.SavedTokens))
	for _, p := range a.MCPProfiles {
		b.WriteByte('|')
		b.WriteString(p.ID)
		b.WriteByte(':')
		b.WriteString(p.Name)
	}
	return b.String()
}

func (a *App) mcpAgentFilterKey(all []mcpItem) string {
	var b strings.Builder
	b.WriteString(strconv.Itoa(len(all)))
	if a.Snapshot != nil {
		for _, ag := range a.Snapshot.Agents {
			b.WriteByte('|')
			b.WriteString(ag.ID)
			b.WriteByte(':')
			b.WriteString(strconv.Itoa(len(ag.Installations)))
			if ag.App != "" {
				b.WriteByte('A')
			}
		}
	}
	for _, m := range all {
		if m.builtin {
			continue
		}
		b.WriteByte(';')
		b.WriteString(m.key())
		for _, id := range m.agents() {
			b.WriteByte(',')
			b.WriteString(id)
		}
	}
	return b.String()
}

func (a *App) mcpProblemsKey(found []issues.Issue) string {
	var b strings.Builder
	for _, is := range found {
		title, _ := issueText(is, a.Home)
		b.WriteString(title)
		b.WriteByte('\n')
	}
	if a.Snapshot != nil {
		for _, e := range a.Snapshot.MCPErrs {
			b.WriteString(e)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func (a *App) mcpCheckSummary(b *strings.Builder, m mcpItem) {
	declKey := mcpDeclKey(m, a.mcpSelectedDecl(m))
	if ch, ok := a.mcpChecks[declKey]; ok {
		b.WriteByte(':')
		if ch.running {
			b.WriteByte('R')
		}
		if ch.err != nil {
			b.WriteString("E:")
			b.WriteString(ch.err.Error())
		}
		if ch.allTools {
			b.WriteByte('A')
		}
		b.WriteString(strconv.Itoa(len(ch.res.Tools)))
		b.WriteByte('/')
		b.WriteString(strconv.Itoa(len(ch.res.Resources)))
		b.WriteByte('/')
		b.WriteString(strconv.Itoa(len(ch.res.Prompts)))
		b.WriteByte('/')
		b.WriteString(strconv.Itoa(ch.res.SchemaTokens))
	}
}

func (a *App) mcpListKey(shown []mcpItem, chosen int) string {
	var b strings.Builder
	b.WriteString(strconv.Itoa(chosen))
	if a.op.running() {
		b.WriteString("|op")
	}
	if a.HearthMCP.IsEnabled() {
		b.WriteString("|hmcp")
	}
	for _, m := range shown {
		b.WriteByte('\n')
		b.WriteString(m.key())
		b.WriteByte('|')
		if m.builtin {
			b.WriteByte('B')
		}
		if m.off() {
			b.WriteByte('0')
		} else {
			b.WriteByte('1')
		}
		b.WriteByte('|')
		b.WriteString(strconv.Itoa(len(m.decls)))
		for _, d := range m.decls {
			b.WriteByte(',')
			b.WriteString(d.Agent)
			if d.Disabled {
				b.WriteByte('0')
			}
		}
		a.mcpCheckSummary(&b, m)
	}
	return b.String()
}

func (a *App) mcpDetailKey(shown []mcpItem, chosen int) string {
	if chosen < 0 || chosen >= len(shown) {
		return ""
	}
	m := shown[chosen]
	var b strings.Builder
	b.WriteString(m.key())
	if a.op.running() {
		b.WriteString("|op")
	}
	if m.builtin {
		if a.HearthMCP.IsEnabled() {
			b.WriteString("|on")
		}
		b.WriteByte('|')
		b.WriteString(a.HearthExecutable)
	}
	idx := a.mcpSelectedDecl(m)
	b.WriteByte('|')
	b.WriteString(strconv.Itoa(idx))
	declKey := mcpDeclKey(m, idx)
	if a.mcpCheckTab != nil {
		b.WriteByte('|')
		b.WriteString(strconv.Itoa(a.mcpCheckTab[declKey]))
	}
	for _, d := range m.decls {
		b.WriteByte('\n')
		b.WriteString(d.Agent)
		b.WriteByte('|')
		b.WriteString(d.File)
		b.WriteByte('|')
		b.WriteString(d.Command)
		b.WriteByte('|')
		b.WriteString(d.URL)
		b.WriteByte('|')
		b.WriteString(strings.Join(d.Args, " "))
		if d.Disabled {
			b.WriteString("|off")
		}
		b.WriteByte('|')
		b.WriteString(strconv.Itoa(len(d.Env)))
		b.WriteByte('/')
		b.WriteString(strconv.Itoa(len(d.Headers)))
	}
	a.mcpCheckSummary(&b, m)
	return b.String()
}
