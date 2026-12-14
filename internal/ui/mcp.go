package ui

import (
	"cmp"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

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
	a.CheckMCP(s, func(res ai.MCPCheck, err error) {
		if a.mcpChecks == nil {
			return
		}
		if cur, ok := a.mcpChecks[key]; ok && cur.key == key {
			a.mcpChecks[key] = mcpCheck{key: key, res: res, err: err}
		}
	})
}

func (a *App) mcpPageView(c *ui.Context, p page) {
	all := a.mcpItems()
	var checkable []mcpItem
	for _, m := range all {
		if !m.builtin && !m.off() {
			checkable = append(checkable, m)
		}
	}
	anyChecking := false
	for _, m := range checkable {
		if ch, ok := a.mcpChecks[mcpDeclKey(m, a.mcpSelectedDecl(m))]; ok && ch.running {
			anyChecking = true
			break
		}
	}
	ui.Column(c).Fill().Children(func() {
		a.headerWith(c, p.title(), p.subtitle(), headerExtras{after: func() {
			if a.CheckMCP != nil && len(checkable) > 0 {
				items := slices.Clone(checkable)
				ui.Button(c.Key("mcp-check-all"), locales.McpCheckAll()).Height(controlHeight).Disabled(anyChecking).OnClick(func() {
					for _, m := range items {
						a.startMCPCheck(m, a.mcpSelectedDecl(m))
					}
				})
			}
			if a.BuildPlan != nil {
				ui.PrimaryButton(c.Key("mcp-add"), locales.McpAddButton()).Height(controlHeight).OnClick(func() {
					a.openAddMCPForm()
				})
			}
		}})
		if len(all) == 0 && (a.Snapshot == nil || len(a.Snapshot.MCPErrs) == 0) {
			a.aiEmpty(c, "plug", locales.NoServers())
			return
		}
		var found []issues.Issue
		for _, is := range a.issues(c) {
			if len(is.MCP) > 0 {
				found = append(found, is)
			}
		}
		q := strings.ToLower(strings.TrimSpace(a.mcpQuery))
		var shown []mcpItem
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
		chosen := slices.IndexFunc(shown, func(m mcpItem) bool { return m.key() == a.mcpChosen })
		if chosen < 0 && len(shown) > 0 {
			chosen = 0
		}
		filters := func() {
			a.mcpProfileBar(c)
			bar := ui.Row(c).Gap(10).AlignItems(ui.Center)
			if narrow(c) {
				bar.Wrap()
			}
			bar.Children(func() {
				a.agentFilter(c, "mcp-agent", &a.mcpAgent, func(id string) int {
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
				scopeSegments(c, "mcp-scope", &a.mcpScope)
			})
		}
		if narrow(c) {
			ui.Column(c).Grow(1).MinHeight(0).Padding(20, 28, 0, 28).Gap(14).Children(func() {
				ui.Column(c).Shrink(0).Gap(12).Children(filters)
				a.canvasScroll(c, "mcp-narrow-scroll", func() {
					ui.Column(c).Gap(16).Padding(0, 0, 24, 0).Children(func() {
						a.mcpList(c, shown, chosen)
						a.mcpProblems(c, found)
						if chosen >= 0 {
							a.mcpDetail(c, shown[chosen])
						}
					})
				})
			})
			return
		}
		ui.Column(c).Grow(1).MinHeight(0).Gap(14).Padding(20, 28, 24, 28).Children(func() {
			ui.Column(c).Shrink(0).Gap(12).Children(func() {
				filters()
				a.mcpProblems(c, found)
			})
			ui.Row(c).Grow(1).MinHeight(0).Gap(18).AlignItems(ui.Stretch).Children(func() {
				scrollIslandSized(c, ui.Column(c).Grow(1).Basis(0).MinWidth(0), "mcp-list-scroll",
					func() { a.mcpSearchHeader(c) },
					func() { a.mcpListRows(c, shown, chosen) },
					nil,
				)
				if chosen >= 0 {
					m := shown[chosen]
					scrollIslandSized(c, ui.Column(c).Width(422).Shrink(0), "mcp-detail-scroll", nil, func() {
						a.mcpDetailBody(c, m)
					}, nil)
				}
			})
		})
	})
}

func (a *App) mcpSearchHeader(c *ui.Context) {
	pal := Colors(c.Theme())
	ui.Row(c).Padding(6, 10).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
		ui.SearchField(c.Key("mcp-search"), &a.mcpQuery).Bind(&a.filterField).Placeholder(locales.SearchServers()).Grow(1)
	})
}

// mcpList is the search field and the servers by scope.
func (a *App) mcpList(c *ui.Context, shown []mcpItem, chosen int) {
	listFrame(c, func() {
		a.mcpSearchHeader(c)
		a.mcpListRows(c, shown, chosen)
	})
}

func (a *App) mcpListRows(c *ui.Context, shown []mcpItem, chosen int) {
	t := c.Theme()
	pal := Colors(t)
	if len(shown) == 0 {
		cardNote(c, locales.NothingMatches())
	}
	for i, m := range shown {
		if m.builtin {
			a.hearthBuiltinRow(c, m, i == chosen)
			continue
		}
		if i == 0 || shown[i-1].builtin || shown[i-1].project != m.project {
			groupTitle(c, scopeName(m.project), a.mcpFiles(shown, m.project))
		}
		e := ui.ButtonBase(c.Key("mcp:"+m.key())).Gap(10).Padding(9, 14, 9, 12).AlignItems(ui.Center).
			BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Label(m.name)
		switch {
		case i == chosen:
			e.Background(pal.ActiveRow)
		case e.Hovered():
			e.Background(pal.RowHover)
		}
		first := m.decls[0]
		e.Children(func() {
			icon := "terminal"
			if first.Transport != "stdio" {
				icon = "globe"
			}
			ui.Box(c).Size(27, 27).Shrink(0).Radius(7).Center().Background(pal.Subtle).
				BorderWidth(1).BorderColor(pal.Line).Children(func() {
				ui.Icon(c, Icon(icon)).Size(15, 15).TextColor(t.TextMuted)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, m.name).FontSize(13.5).SingleLine()
				ui.Text(c, first.Transport+" · "+tilde(launch(first), a.Home)).Font(FontMono).FontSize(11).
					TextColor(pal.TextFaint).SingleLine()
			})
			if mcpItemHasKeychain(m) {
				aiTag(c, locales.McpKeychainTag(), pal.SuccessSoft, pal.SuccessText)
			}
			if ch, ok := a.mcpChecks[mcpDeclKey(m, a.mcpSelectedDecl(m))]; ok {
				switch {
				case ch.running:
					ui.Spinner(c).Label(locales.McpChecking())
				case ch.err == nil:
					aiTag(c, locales.McpStatusOK(len(ch.res.Tools)), pal.SuccessSoft, pal.SuccessText)
				default:
					aiTag(c, locales.McpStatusFailed(), pal.WarningSoft, pal.WarningText)
				}
			}
			switch {
			case m.missing():
				aiTag(c, locales.TagNoCommand(), pal.WarningSoft, pal.WarningText)
			case m.conflict():
				aiTag(c, locales.TagConflict(), pal.WarningSoft, pal.WarningText)
			case m.off():
				if a.ActiveMCPProfile != "" {
					aiTag(c, locales.McpProfileOffTag(), pal.Muted, t.TextMuted)
				} else {
					aiTag(c, locales.TagOff(), pal.Muted, t.TextMuted)
				}
			}
			agentAvatars(c, m.agents())
		})
		if e.Clicked() {
			a.mcpChosen = m.key()
		}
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
func (a *App) mcpProblems(c *ui.Context, found []issues.Issue) {
	t := c.Theme()
	pal := Colors(t)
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
	ui.Row(c).Gap(10).Padding(10, 12).Radius(12).AlignItems(ui.Start).Background(pal.WarningSoft).Children(func() {
		ui.Icon(c, Icon("triangle-alert")).Size(16, 16).Shrink(0).TextColor(t.Warning)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			for _, l := range lines {
				ui.Text(c, l).FontSize(12).TextColor(pal.WarningText)
			}
		})
	})
}

// mcpDetail is the chosen server: how it starts, its variables with their
// values hidden, which agents declare it and where, and actions.
func (a *App) mcpDetail(c *ui.Context, m mcpItem) {
	listFrame(c, func() {
		a.mcpDetailBody(c, m)
	})
}

func (a *App) mcpDetailBody(c *ui.Context, m mcpItem) {
	t := c.Theme()
	pal := Colors(t)
	first := m.decls[0]
	headerServer := first
	if m.builtin && a.HearthExecutable != "" {
		headerServer = inventory.MCPServer{Transport: "stdio", Command: a.HearthExecutable, Args: []string{"mcp"}}
	}
	ui.Column(c).Children(func() {
		ui.Column(c).Gap(6).Padding(16, 16, 14, 16).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, m.name).FontSize(17).FontWeight(500).Shrink(1).MinWidth(0).SingleLine()
				if m.builtin {
					aiTag(c, locales.McpBuiltinTag(), pal.AccentSoft, pal.AccentInk)
					ui.Box(c).Grow(1)
					on := a.HearthMCP.IsEnabled()
					lbl := locales.McpEnabledLabel()
					if !on {
						lbl = locales.McpDisabledLabel()
					}
					ui.Text(c, lbl).FontSize(12).TextColor(t.TextMuted).Shrink(0).SingleLine()
					toggle(c, "mcp-hearth-enabled", &on).Label(lbl).OnChange(func() {
						a.HearthMCP.SetEnabled(on)
						if a.OnSettings != nil {
							a.OnSettings()
						}
					})
				} else {
					aiTag(c, scopeName(m.project)+" · "+first.Transport, pal.AccentSoft, pal.AccentInk)
				}
			})
			text := locales.DeclaredBy(len(m.agents()))
			if m.builtin {
				text = locales.HearthMCPDescription()
			}
			if m.conflict() {
				text += " " + locales.CommandsDiffer()
			}
			ui.Text(c, text).FontSize(12.5).TextColor(t.TextMuted)
			ui.Row(c).AlignSelf(ui.Start).Gap(6).Padding(3, 4, 3, 8).Radius(6).AlignItems(ui.Center).MaxWidth(390).
				BorderWidth(1).BorderColor(pal.ControlBorder).Children(func() {
				icon, copyLabel, copiedToast := "terminal", locales.McpCopyCommand(), locales.McpCommandCopied()
				if headerServer.Transport != "stdio" {
					icon, copyLabel, copiedToast = "globe", locales.McpCopyURL(), locales.McpURLCopied()
				}
				ui.Icon(c, Icon(icon)).Size(13, 13).Shrink(0).TextColor(t.TextMuted)
				clipped(c, launch(headerServer)).Font(FontMono).FontSize(11).TextColor(pal.MonoText).Shrink(1).MinWidth(0)
				iconButton(c, "copy", copyLabel).OnClick(func() {
					c.WriteClipboard(launch(headerServer))
					c.Toast(copiedToast)
				})
			})
		})
		if m.builtin {
			a.hearthBuiltinCapabilitiesAndActivity(c)
		} else {
			a.mcpSecrets(c, m)
			a.mcpCheckView(c, m)
			detailSection(c, locales.VariablesHidden())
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
				ui.Text(c, locales.NoVariables()).FontSize(12).TextColor(pal.TextFaint).Padding(4, 16, 10, 16)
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
				ui.Row(c).Gap(8).Padding(5, 16).AlignItems(ui.Center).Children(func() {
					ui.Text(c, name).Font(FontMono).FontSize(12).Grow(1).MinWidth(0).SingleLine()
					color := pal.TextFaint
					if plain {
						caption, color = "  "+locales.PlainText(), pal.WarningText
					}
					ui.Text(c, "••••••"+caption).Font(FontMono).FontSize(11).TextColor(color).SingleLine()
				})
			}
			for _, n := range kcKeys {
				ui.Row(c).Gap(8).Padding(5, 16).AlignItems(ui.Center).Children(func() {
					ui.Text(c, n).Font(FontMono).FontSize(12).Grow(1).MinWidth(0).SingleLine()
					aiTag(c, locales.McpKeychainTag(), pal.SuccessSoft, pal.SuccessText)
				})
			}
			for _, n := range env {
				variable(n, "", plain(n, false))
			}
			for _, n := range headers {
				variable(n, "  "+locales.HeaderCaption(), plain(n, true))
			}
		}
		detailSection(c, locales.WhereDeclared())
		ids := a.foundIDs()
		for _, id := range m.agents() {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		for _, id := range ids {
			i := slices.IndexFunc(m.decls, func(s inventory.MCPServer) bool { return s.Agent == id })
			ui.Row(c).Gap(10).Padding(5, 16).AlignItems(ui.Center).Children(func() {
				agentTile(c, id, 24)
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, agentTitle(id)).FontSize(13).SingleLine()
					if i < 0 {
						ui.Text(c, locales.NotDeclared()).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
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
					tipIfTruncated(ui.Text(c, caption).Font(FontMono).FontSize(11).TextColor(color).SingleLine(), caption)
				})
				if i >= 0 && m.builtin && a.HearthExecutable != "" && !hearthMCPPathMatches(m.decls[i], a.HearthExecutable) && a.BuildPlan != nil && ops.MCPEditable(m.decls[i]) {
					srv := m.decls[i]
					ui.Button(c.Key("mcp-update-path:"+id), locales.HearthMCPUpdatePath()).Height(24).Padding(0, 8).Shrink(0).
						Tooltip(locales.HearthMCPUpdatePathTip(tilde(a.HearthExecutable, a.Home))).Disabled(a.op.running()).
						OnClick(func() {
							a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
								return ops.HearthMCPUpdatePlan(srv, a.HearthExecutable, env, agentTitle)
							}, a.proposeThen(a.refreshAIAfter))
						})
				}
				if i >= 0 && m.decls[i].Disabled {
					aiTag(c, locales.TagOff(), pal.Muted, t.TextMuted)
				} else if i >= 0 && m.decls[i].AutoApproved {
					aiTag(c, locales.McpAutoApprovedTag(), pal.SuccessSoft, pal.SuccessText)
				}
				a.mcpAgentControl(c, m, id, i)
			})
		}
		if !m.builtin && (a.canOpenFile() || a.Shell != nil) {
			openLabel := locales.OpenFile(filepath.Base(first.File))
			ui.Row(c).Gap(8).Padding(12, 16, 14, 16).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).AlignItems(ui.Center).Wrap().Children(func() {
				if a.canOpenFile() {
					ui.Button(c.Key("mcp-open"), "").Height(controlHeight).Label(openLabel).Tooltip(openLabel).Shrink(0).OnClick(func() { a.openFile(c, first.File) }).Children(func() {
						ui.Icon(c, Icon("external-link")).Size(13, 13).TextColor(t.TextMuted)
						ui.Text(c, locales.OpenShort()).SingleLine()
					})
				}
				if a.Shell != nil {
					ui.Button(c.Key("mcp-reveal"), "").Height(controlHeight).Label(showInFolder()).Tooltip(showInFolder()).Shrink(0).OnClick(func() { a.Shell.ShowItemInFolder(first.File) }).Children(func() {
						ui.Icon(c, Icon("folder-open")).Size(13, 13).TextColor(t.TextMuted)
						ui.Text(c, showInFolderShort()).SingleLine()
					})
				}
			})
		}
	})
}

// mcpSecrets warns of the secrets m's declarations write out, each with
// buttons to move them into OS Keychain (via hearth env exec) or env vars.
func (a *App) mcpSecrets(c *ui.Context, m mcpItem) {
	t := c.Theme()
	pal := Colors(t)
	for _, s := range m.decls {
		if !s.PlainSecret() {
			continue
		}
		srv := s
		canKeychain := a.BuildKeychainSecretPlan != nil && a.KeychainAvailable != nil && a.KeychainAvailable() && ops.SecretKeychainMovable(srv)
		canEnv := a.BuildPlan != nil && ops.SecretMovable(srv)
		ui.Row(c).Gap(10).Margin(0, 16, 12, 16).Padding(10, 10, 10, 12).Radius(10).AlignItems(ui.Center).
			Background(pal.WarningSoft).Children(func() {
			ui.Icon(c, Icon("triangle-alert")).Size(16, 16).Shrink(0).TextColor(t.Warning)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, locales.McpSecretTitle()+" · "+agentTitle(srv.Agent)).FontSize(12.5).FontWeight(500).TextColor(pal.WarningText)
				text := a.declFile(srv) + " · " + secretWhat(srv)
				if (!canKeychain && !canEnv) || srv.PlainArgs {
					text += ". " + locales.SecretByHand()
				}
				ui.Text(c, text).FontSize(11.5).TextColor(pal.WarningText)
			})
			if canKeychain || canEnv {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
					if canKeychain {
						ui.Button(c.Key("mcp-secret-kc:"+srv.Agent), "").Height(24).Padding(0, 10).Shrink(0).Background(t.Text).BorderColor(t.Text).
							Label(locales.McpMoveToKeychain()).OnClick(func() {
							a.BuildKeychainSecretPlan(srv, agentTitle, a.proposeThen(a.refreshAIAfter))
						}).Children(func() {
							ui.Text(c, locales.McpMoveToKeychain()).FontSize(12).TextColor(t.Background).SingleLine()
						})
					}
					if canEnv {
						if canKeychain {
							ui.Button(c.Key("mcp-secret:"+srv.Agent), locales.McpMoveToEnvVar()).Height(24).Padding(0, 8).Shrink(0).
								OnClick(func() { a.moveSecrets(srv) })
						} else {
							ui.Button(c.Key("mcp-secret:"+srv.Agent), "").Height(24).Padding(0, 10).Shrink(0).Background(t.Text).BorderColor(t.Text).
								Label(locales.SecretMove()).OnClick(func() { a.moveSecrets(srv) }).Children(func() {
								ui.Text(c, locales.SecretMove()).FontSize(12).TextColor(t.Background).SingleLine()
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
func (a *App) mcpAgentControl(c *ui.Context, m mcpItem, id string, i int) {
	plans := a.BuildPlan != nil && id != "aider"
	propose := func(build func(env sysenv.Env) (ops.Plan, error)) {
		a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) { return build(env) }, a.proposeThen(a.refreshAIAfter))
	}
	if i < 0 {
		if plans {
			from := m.decls[0]
			on := false
			toggle(c, "mcp-connect:"+id, &on).Label(locales.SkillConnect()).Tooltip(locales.McpAgentConnectFor(agentTitle(id))).
				Disabled(a.op.running()).OnChange(func() {
				propose(func(env sysenv.Env) (ops.Plan, error) {
					if m.builtin {
						return ops.HearthMCPPlan(a.HearthExecutable, id, env, agentTitle)
					}
					return ops.MCPConnectPlan(from, id, env, agentTitle)
				})
			})
		}
		return
	}
	s := m.decls[i]
	removable := plans && ops.MCPRemovable(s)
	editable := plans && ops.MCPEditable(s)
	approvable := plans && ops.MCPAutoApproves(s)
	canFile := a.canOpenFile() || a.Shell != nil
	if canFile || removable || editable || approvable {
		ui.Row(c.Key("mcp-menu:" + id)).Shrink(0).Children(func() {
			rowMenu(c, iconButton(c, "ellipsis", locales.MoreActions()), func(menu *ui.Menu) {
				if canFile {
					if a.canOpenFile() && menu.Item(locales.OpenFile(filepath.Base(s.File))).Icon(menuIcon("file-text")).Chosen() {
						a.openFile(c, s.File)
					}
					if a.Shell != nil && menu.Item(showInFolder()).Icon(menuIcon("folder-open")).Chosen() {
						a.Shell.ShowItemInFolder(s.File)
					}
				}
				if approvable {
					if canFile {
						menu.Separator()
					}
					if s.AutoApproved {
						if menu.Item(locales.McpRequireConfirmAction()).Icon(menuIcon("shield")).Chosen() {
							propose(func(env sysenv.Env) (ops.Plan, error) {
								return ops.MCPAutoApprovePlan(s, false, env, agentTitle)
							})
						}
					} else {
						if menu.Item(locales.McpAutoApproveAction()).Icon(menuIcon("shield")).Chosen() {
							propose(func(env sysenv.Env) (ops.Plan, error) {
								return ops.MCPAutoApprovePlan(s, true, env, agentTitle)
							})
						}
					}
				}
				if editable {
					if canFile || approvable {
						menu.Separator()
					}
					if m.builtin && a.HearthExecutable != "" && !hearthMCPPathMatches(s, a.HearthExecutable) {
						if menu.Item(locales.HearthMCPUpdatePath()).Icon(menuIcon("refresh-cw")).Chosen() {
							propose(func(env sysenv.Env) (ops.Plan, error) {
								return ops.HearthMCPUpdatePlan(s, a.HearthExecutable, env, agentTitle)
							})
						}
					}
					if menu.Item(locales.McpEditEllipsis()).Icon(menuIcon("sliders-horizontal")).Chosen() {
						a.openEditMCPForm(s)
					}
				}
				if removable {
					if canFile || approvable || editable {
						menu.Separator()
					}
					if dangerItem(menu.Item(locales.McpRemove(agentTitle(id))).Icon(menuIcon("trash-2"))).Chosen() {
						propose(func(env sysenv.Env) (ops.Plan, error) { return ops.MCPRemovePlan(s, env, agentTitle) })
					}
				}
			})
		})
	}
	if plans && ops.MCPToggles(s) {
		on := !s.Disabled
		label := locales.McpOnFor(agentTitle(id))
		toggle(c, "mcp-on:"+id, &on).Label(label).Tooltip(label).Disabled(a.op.running()).OnChange(func() {
			propose(func(env sysenv.Env) (ops.Plan, error) { return ops.MCPEnablePlan(s, on, env, agentTitle) })
		})
	} else if removable {
		on := true
		label := locales.McpAgentToggleFor(agentTitle(id))
		toggle(c, "mcp-on:"+id, &on).Label(label).Tooltip(label).Disabled(a.op.running()).OnChange(func() {
			propose(func(env sysenv.Env) (ops.Plan, error) { return ops.MCPRemovePlan(s, env, agentTitle) })
		})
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
func (a *App) mcpCheckView(c *ui.Context, m mcpItem) {
	if a.CheckMCP == nil {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	idx := a.mcpSelectedDecl(m)
	detailSection(c, locales.McpCheckSection())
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
		sel := idx
		ui.Row(c).Padding(0, 16, 8, 16).Wrap().Children(func() {
			segments(c, "mcp-check-decl:"+m.key(), &sel, segs).OnChange(func() {
				if a.mcpCheckDecl == nil {
					a.mcpCheckDecl = map[string]int{}
				}
				a.mcpCheckDecl[m.key()] = sel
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
	ui.Row(c).Gap(8).Padding(0, 16, 10, 16).AlignItems(ui.Start).Children(func() {
		text := func(s string, color ui.Color) {
			ui.Text(c, s).FontSize(12.5).TextColor(color).Grow(1).MinWidth(0)
		}
		switch {
		case ch.running:
			ui.Spinner(c).Label(locales.McpChecking())
			text(locales.McpChecking(), t.TextMuted)
		case ch.key == "":
			text(locales.McpCheckHint(agentTitle(s.Agent)), t.TextMuted)
		case ch.err == nil:
			ui.Icon(c, Icon("circle-check")).Size(14, 14).Shrink(0).Margin(2, 0, 0, 0).TextColor(t.Success)
			name := strings.TrimSpace(ch.res.Server + " " + ch.res.Version)
			text(locales.McpAnswered(cmp.Or(name, m.name), seconds(ch.res.Took), len(ch.res.Tools)), t.Text)
		default:
			ui.Icon(c, Icon("circle-alert")).Size(14, 14).Shrink(0).Margin(2, 0, 0, 0).TextColor(pal.WarningText)
			text(mcpFailure(ch.err), pal.WarningText)
		}
		if !ch.running {
			label := locales.McpCheck()
			if ch.key != "" {
				label = locales.McpCheckAgain()
			}
			ui.Button(c.Key("mcp-check"), label).Shrink(0).OnClick(check)
		}
	})
	if ch.running || ch.key == "" {
		return
	}
	if ch.err != nil {
		lines := strings.Split(ch.err.Error(), "\n")
		lines = lines[max(0, len(lines)-shownErrLines):]
		ui.Text(c, strings.Join(lines, "\n")).Font(FontMono).FontSize(11).TextColor(pal.MonoText).
			Margin(0, 16, 12, 16).Padding(8, 10).Radius(6).Background(pal.Subtle).Selectable()
		if trimmed := strings.TrimSpace(ch.res.Stderr); trimmed != "" && trimmed != strings.TrimSpace(ch.err.Error()) {
			ui.Text(c, locales.McpTabStderr()).FontSize(11).FontWeight(500).TextColor(pal.TextFaint).Padding(0, 16, 4, 16)
			ui.Text(c, trimmed).Font(FontMono).FontSize(11).TextColor(pal.MonoText).
				Margin(0, 16, 12, 16).Padding(8, 10).Radius(6).Background(pal.Subtle).Selectable()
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
	ui.Row(c).Padding(0, 16, 8, 16).Wrap().Children(func() {
		segments(c, "mcp-check-tabs:"+declKey, &tab, tabSegs).OnChange(func() {
			if a.mcpCheckTab == nil {
				a.mcpCheckTab = map[string]int{}
			}
			a.mcpCheckTab[declKey] = tab
		})
	})
	switch tab {
	case 0:
		if len(ch.res.Tools) == 0 {
			ui.Text(c, locales.McpNoTools()).FontSize(12).TextColor(pal.TextFaint).Padding(0, 16, 10, 16)
			return
		}
		tools := ch.res.Tools
		if !ch.allTools && len(tools) > shownTools {
			tools = tools[:shownTools]
		}
		for _, tool := range tools {
			ui.Row(c).Gap(10).Padding(3, 16).AlignItems(ui.Baseline).Children(func() {
				clipped(c, tool.Name).Font(FontMono).FontSize(12).Shrink(0).MaxWidth(200)
				clipped(c, tool.Description).FontSize(11.5).TextColor(pal.TextFaint).Shrink(1).MinWidth(0)
			})
		}
		if more := len(ch.res.Tools) - len(tools); more > 0 {
			ui.Row(c).Padding(4, 16, 10, 16).Children(func() {
				key := declKey
				ui.Button(c.Key("mcp-tools-more"), locales.McpMoreTools(more)).OnClick(func() {
					if cur, ok := a.mcpChecks[key]; ok {
						cur.allTools = true
						a.mcpChecks[key] = cur
					}
				})
			})
		} else {
			ui.Box(c).Height(8)
		}
	case 1:
		if len(ch.res.Resources) == 0 {
			ui.Text(c, locales.McpNoResources()).FontSize(12).TextColor(pal.TextFaint).Padding(0, 16, 10, 16)
			return
		}
		for _, res := range ch.res.Resources {
			ui.Column(c).Gap(1).Padding(4, 16).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					clipped(c, cmp.Or(res.Name, res.URI)).Font(FontMono).FontSize(12).Grow(1).MinWidth(0)
					if res.MIMEType != "" {
						ui.Text(c, res.MIMEType).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).Shrink(0).SingleLine()
					}
				})
				meta := res.URI
				if res.Description != "" {
					meta = res.URI + " · " + res.Description
				}
				if meta != "" {
					clipped(c, meta).FontSize(11).TextColor(pal.TextFaint)
				}
			})
		}
		ui.Box(c).Height(8)
	case 2:
		if len(ch.res.Prompts) == 0 {
			ui.Text(c, locales.McpNoPrompts()).FontSize(12).TextColor(pal.TextFaint).Padding(0, 16, 10, 16)
			return
		}
		for _, pr := range ch.res.Prompts {
			ui.Row(c).Gap(10).Padding(3, 16).AlignItems(ui.Baseline).Children(func() {
				clipped(c, pr.Name).Font(FontMono).FontSize(12).Shrink(0).MaxWidth(200)
				clipped(c, pr.Description).FontSize(11.5).TextColor(pal.TextFaint).Shrink(1).MinWidth(0)
			})
		}
		ui.Box(c).Height(8)
	case 3:
		trimmed := strings.TrimSpace(ch.res.Stderr)
		if trimmed == "" {
			ui.Text(c, locales.McpNoStderr()).FontSize(12).TextColor(pal.TextFaint).Padding(0, 16, 10, 16)
			return
		}
		a.containScroll("mcp-stderr:"+declKey, ui.Scroll(c.Key("mcp-stderr-scroll:"+declKey))).MaxHeight(180).Margin(0, 16, 12, 16).Radius(6).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
			ui.Text(c, trimmed).Font(FontMono).FontSize(11).TextColor(pal.MonoText).Padding(8, 10).Selectable()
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
		return
	}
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
	})
}

func mcpKVEditor(c *ui.Context, idPrefix, title, keyPlaceholder, addLabel, hint string, rows *[]mcpKVRow) {
	t, pal := c.Theme(), Colors(c.Theme())
	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, title).FontSize(12).TextColor(t.TextMuted).Grow(1)
			ui.Button(c.Key(idPrefix+"-add"), addLabel).Height(26).Padding(0, 8).OnClick(func() {
				*rows = append(*rows, mcpKVRow{})
			})
		})
		for i := range *rows {
			idx := i
			ui.Row(c.Key(idPrefix + "-row-" + strconv.Itoa(idx))).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.TextInput(c.Key(idPrefix+"-k-"+strconv.Itoa(idx)), &(*rows)[idx].key).
					Placeholder(keyPlaceholder).Font(FontMono).Width(160).Shrink(0).Label(keyPlaceholder)
				valIn := ui.TextInput(c.Key(idPrefix+"-v-"+strconv.Itoa(idx)), &(*rows)[idx].val).
					Placeholder(locales.McpFormValuePlaceholder()).Font(FontMono).Grow(1).MinWidth(0).Label(locales.McpFormValuePlaceholder())
				if !(*rows)[idx].reveal {
					valIn.Password()
				}
				visIcon, visLabel := "eye", locales.McpFormShowValue()
				if (*rows)[idx].reveal {
					visIcon, visLabel = "eye-off", locales.McpFormHideValue()
				}
				iconButton(c.Key(idPrefix+"-vis-"+strconv.Itoa(idx)), visIcon, visLabel).OnClick(func() {
					if idx < len(*rows) {
						(*rows)[idx].reveal = !(*rows)[idx].reveal
					}
				})
				iconButton(c.Key(idPrefix+"-del-"+strconv.Itoa(idx)), "x", locales.McpFormRemoveRow()).OnClick(func() {
					if idx < len(*rows) {
						*rows = slices.Delete(slices.Clone(*rows), idx, idx+1)
					}
				})
			})
		}
		if hint != "" {
			ui.Text(c, hint).FontSize(11).TextColor(pal.TextFaint)
		}
	})
}

func (a *App) mcpFormDialog(c *ui.Context) {
	f := a.mcpForm
	if f == nil || !f.open {
		return
	}
	t, pal := c.Theme(), Colors(c.Theme())
	dialogBase(c.Key("mcp-form"), &f.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 580)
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
						return
					}
					f.open = false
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
					return
				}
				f.open = false
				a.proposeThen(a.refreshAIAfter)(p, nil)
			})
		}
		ui.Column(c).Children(func() {
			dialogHeader(c, title, "", "mcp-form-x", func() { f.open = false })
			ui.Scroll(c).MaxHeight(520).Children(func() {
				ui.Column(c).Gap(12).Padding(16, dialogPadX).Children(func() {
					if f.loading {
						ui.Text(c, locales.Loading()).FontSize(12).TextColor(t.TextMuted)
						return
					}
					if f.edit {
						ui.Text(c, agentTitle(f.orig.Agent)+" · "+a.declFile(f.orig)).Font(FontMono).FontSize(12).TextColor(t.TextMuted)
					} else {
						ui.Column(c).Gap(4).Children(func() {
							ui.Text(c, locales.McpFormName()).FontSize(12).TextColor(t.TextMuted)
							ui.TextInput(c.Key("mcp-form-name"), &f.name).Placeholder("github").Label(locales.McpFormName()).AutoFocus()
						})
						ui.Row(c).Gap(12).Children(func() {
							ui.Column(c).Grow(1).Basis(0).Gap(4).Children(func() {
								ui.Text(c, locales.McpFormAgent()).FontSize(12).TextColor(t.TextMuted)
								styledSelect(c.Key("mcp-form-agent"), &f.agentLabel, agentOptions).Label(locales.McpFormAgent()).FillWidth().OnChange(func() {
									if i := slices.Index(agentOptions, f.agentLabel); i >= 0 {
										f.agent = i
									}
								})
							})
							ui.Column(c).Grow(1).Basis(0).Gap(4).Children(func() {
								ui.Text(c, locales.McpFormScope()).FontSize(12).TextColor(t.TextMuted)
								styledSelect(c.Key("mcp-form-scope"), &f.scopeLabel, scopeOptions).Label(locales.McpFormScope()).FillWidth().OnChange(func() {
									if i := slices.Index(scopeOptions, f.scopeLabel); i >= 0 {
										f.scope = i
									}
								})
							})
						})
					}
					ui.Column(c).Gap(4).Children(func() {
						ui.Text(c, locales.McpFormTransport()).FontSize(12).TextColor(t.TextMuted)
						segments(c, "mcp-form-transport", &f.transport, []segment{{label: "stdio"}, {label: "http"}, {label: "sse"}})
					})
					if f.transport == 0 {
						ui.Column(c).Gap(4).Children(func() {
							ui.Text(c, locales.McpFormCommand()).FontSize(12).TextColor(t.TextMuted)
							ui.TextInput(c.Key("mcp-form-command"), &f.command).Placeholder("npx").Label(locales.McpFormCommand())
						})
						ui.Column(c).Gap(6).Children(func() {
							ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
								ui.Text(c, locales.McpFormArgs()).FontSize(12).TextColor(t.TextMuted).Grow(1)
								ui.Button(c.Key("mcp-form-arg-add"), locales.McpFormAddArg()).Height(26).Padding(0, 8).OnClick(func() {
									f.argsRows = append(f.argsRows, "")
								})
							})
							for i := range f.argsRows {
								idx := i
								ui.Row(c.Key("mcp-form-arg-row-" + strconv.Itoa(idx))).Gap(6).AlignItems(ui.Center).Children(func() {
									ui.TextInput(c.Key("mcp-form-arg-"+strconv.Itoa(idx)), &f.argsRows[idx]).
										Placeholder(locales.McpFormArgPlaceholder()).Font(FontMono).Grow(1).MinWidth(0).Label(locales.McpFormArgs())
									iconButton(c.Key("mcp-form-arg-del-"+strconv.Itoa(idx)), "x", locales.McpFormRemoveArg()).OnClick(func() {
										if idx < len(f.argsRows) {
											f.argsRows = slices.Delete(slices.Clone(f.argsRows), idx, idx+1)
										}
									})
								})
							}
						})
						mcpKVEditor(c, "mcp-form-env", locales.McpFormEnv(), locales.McpFormKeyPlaceholder(), locales.McpFormAddEnv(), locales.McpFormEnvHint(), &f.envRows)
					} else {
						ui.Column(c).Gap(4).Children(func() {
							ui.Text(c, locales.McpFormURL()).FontSize(12).TextColor(t.TextMuted)
							ui.TextInput(c.Key("mcp-form-url"), &f.url).Placeholder("https://mcp.example.com/mcp").Label(locales.McpFormURL())
						})
						mcpKVEditor(c, "mcp-form-hdr", locales.McpFormHeaders(), locales.McpFormHeaderKeyPlaceholder(), locales.McpFormAddHeader(), locales.McpFormHeadersHint(), &f.headerRows)
					}
					if f.err != "" {
						ui.Text(c, f.err).FontSize(12).TextColor(pal.WarningText)
					}
				})
			})
			dialogFooter(c, func() {
				ui.Button(c, locales.Cancel()).Height(controlHeight).OnClick(func() { f.open = false })
				ui.PrimaryButton(c, locales.GlobalInstructionsPlan()).Height(controlHeight).Disabled(f.loading).OnClick(submit)
			})
		})
	})
	if !f.open {
		f.env = ""
		f.headers = ""
		f.envRows = nil
		f.headerRows = nil
	}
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
