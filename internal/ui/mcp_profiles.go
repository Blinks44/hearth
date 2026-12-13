package ui

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/proposals"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
	"github.com/Blinks44/hearth/resources"
)

type mcpProfileDialogState struct {
	open    bool
	editing bool
	id      string
	name    string
	servers map[string]bool
	agents  map[string]bool
	err     string
}

func (a *App) hearthMCPToolCount() int {
	if !a.HearthMCP.IsEnabled() {
		return 0
	}
	n := 0
	if a.HearthMCP.DiagnosticsEnabled() {
		n += 2
	}
	if a.HearthMCP.RuntimeLogsEnabled() {
		n += 2
	}
	if a.HearthMCP.DockerEnabled() {
		n += 1
	}
	if a.HearthMCP.KubernetesEnabled() {
		n += 2
	}
	if a.HearthMCP.DatabasesEnabled() {
		n += 3
	}
	if a.HearthMCP.ProposalsEnabled() {
		n += 6
	}
	return n
}

func (a *App) hearthMCPCapCount() int {
	if !a.HearthMCP.IsEnabled() {
		return 0
	}
	n := 0
	if a.HearthMCP.DiagnosticsEnabled() {
		n++
	}
	if a.HearthMCP.RuntimeLogsEnabled() {
		n++
	}
	if a.HearthMCP.DockerEnabled() {
		n++
	}
	if a.HearthMCP.KubernetesEnabled() {
		n++
	}
	if a.HearthMCP.DatabasesEnabled() {
		n++
	}
	if a.HearthMCP.ProposalsEnabled() {
		n++
	}
	return n
}

func (a *App) allowedMCPDBCount() int {
	n := 0
	for _, p := range a.DatabaseProfiles {
		if p.AllowMCP {
			n++
		}
	}
	return n
}

func (a *App) allowedMCPKubeCount() int {
	n := 0
	for _, k := range a.cliState().KubeContexts {
		if !k.Shadowed && a.HearthMCP.IsKubeContextAllowed(k.Name) {
			n++
		}
	}
	return n
}

func (a *App) activeMCPServerCount() int {
	n := 0
	for _, m := range a.mcpItems() {
		if m.builtin {
			if a.HearthMCP.IsEnabled() {
				n++
			}
			continue
		}
		if !m.off() {
			n++
		}
	}
	return n
}

func (a *App) mcpChecksByName() map[string]ai.MCPCheckSummary {
	if len(a.mcpChecks) == 0 {
		return nil
	}
	out := map[string]ai.MCPCheckSummary{}
	for _, m := range a.mcpItems() {
		if m.builtin {
			continue
		}
		if ch, ok := a.mcpChecks[mcpDeclKey(m, a.mcpSelectedDecl(m))]; ok && !ch.running && ch.err == nil {
			out[strings.ToLower(m.name)] = ai.MCPCheckSummary{
				Tools:        len(ch.res.Tools),
				SchemaTokens: ch.res.SchemaTokens,
			}
		}
	}
	return out
}

func formatCompactTokens(tokens int) string {
	if tokens <= 0 {
		return "0"
	}
	if tokens >= 1000 {
		v := float64(tokens) / 1000.0
		if v >= 10 || float64(int(v*10))/10 == float64(int(v)) {
			return fmt.Sprintf("%.0fk", v)
		}
		return fmt.Sprintf("%.1fk", v)
	}
	return strconv.Itoa(tokens)
}

func (a *App) openNewMCPProfileDialog() {
	servers := map[string]bool{}
	for _, m := range a.configuredMCPItems() {
		if !m.off() {
			servers[m.name] = true
		}
	}
	a.mcpProfileDlg = &mcpProfileDialogState{
		open:    true,
		servers: servers,
		agents:  map[string]bool{},
	}
}

func (a *App) openEditMCPProfileDialog(p store.MCPProfile) {
	servers := map[string]bool{}
	for _, s := range p.Servers {
		servers[s] = true
	}
	agents := map[string]bool{}
	for _, ag := range p.Agents {
		agents[ag] = true
	}
	a.mcpProfileDlg = &mcpProfileDialogState{
		open:    true,
		editing: true,
		id:      p.ID,
		name:    p.Name,
		servers: servers,
		agents:  agents,
	}
}

// SwitchMCPProfile builds and proposes an explicit plan that toggles MCP
// servers across agent configs to match profileID ("" means "All servers").
func (a *App) SwitchMCPProfile(profileID string) {
	var target store.MCPProfile
	if profileID == "" {
		var names []string
		for _, m := range a.configuredMCPItems() {
			names = append(names, m.name)
		}
		target = store.MCPProfile{
			ID:      "",
			Name:    locales.McpProfileAll(),
			Servers: names,
		}
	} else {
		p, ok := store.FindMCPProfile(a.MCPProfiles, profileID)
		if !ok {
			return
		}
		target = p
	}

	commitActive := func() {
		a.ActiveMCPProfile = target.ID
		if a.OnSettings != nil {
			a.OnSettings()
		}
	}
	if a.BuildPlan == nil {
		commitActive()
		return
	}

	servers := slices.Clone(a.allServers())
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.ApplyMCPProfilePlan(target, servers, env, agentTitle)
	}, func(plan ops.Plan, err error) {
		if errors.Is(err, ops.ErrMCPProfileUpToDate) {
			commitActive()
			return
		}
		if err != nil {
			a.planErr = err.Error()
			return
		}
		a.proposeThen(func() {
			commitActive()
			a.refreshAIAfter()
		})(plan, nil)
	})
}

func (a *App) mcpProfileBar(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)

	stats := ai.ComputeMCPProfileStats(a.allServers(), a.mcpChecksByName())

	ui.Row(c.Key("mcp-profile-bar")).Gap(8).Padding(8, 12).Radius(12).AlignItems(ui.Center).Wrap().
		Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Text(c, locales.McpProfileBarLabel()).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted).Shrink(0).SingleLine()

		// "All servers" pill
		allActive := a.ActiveMCPProfile == ""
		a.mcpProfilePill(c, "all", locales.McpProfileAll(), allActive, func() {
			a.SwitchMCPProfile("")
		}, nil)

		for _, prof := range a.MCPProfiles {
			p := prof
			isActive := a.ActiveMCPProfile == p.ID
			a.mcpProfilePill(c, p.ID, p.Name, isActive, func() {
				a.SwitchMCPProfile(p.ID)
			}, func() {
				a.openEditMCPProfileDialog(p)
			})
		}

		addBtn := ui.ButtonBase(c.Key("mcp-prof-new")).Row().Gap(4).Height(26).Padding(0, 9).Radius(999).
			AlignItems(ui.Center).Shrink(0).Background(t.Surface).BorderWidth(1).BorderColor(pal.ControlBorder).
			Label(locales.McpProfileNew()).OnClick(func() {
			a.openNewMCPProfileDialog()
		})
		if addBtn.Hovered() {
			addBtn.Background(pal.Muted)
		}
		addBtn.Children(func() {
			ui.Text(c, locales.McpProfileNew()).FontSize(12).FontWeight(500).TextColor(t.TextMuted).SingleLine()
		})

		ui.Box(c).Grow(1).MinWidth(8).Height(1)

		if stats.TotalServers > 0 {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Text(c, locales.McpProfileStats(stats.ActiveServers, stats.TotalServers)).
					FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				if stats.ActiveTools > 0 || stats.ActiveTokens > 0 {
					ui.Text(c, "·").FontSize(11).TextColor(pal.TextFaint).SingleLine()
					ui.Text(c, locales.McpProfileToolsTokens(stats.ActiveTools, formatCompactTokens(stats.ActiveTokens))).
						Font(FontMono).FontSize(11).TextColor(t.Text).SingleLine()
				}
				if stats.SavedTokens > 0 {
					aiTag(c, locales.McpProfileSavedDelta(formatCompactTokens(stats.SavedTokens)), pal.SuccessSoft, pal.SuccessText)
				}
			})
		}
	})
}

func (a *App) mcpProfilePill(c *ui.Context, id, label string, active bool, onSelect, onEdit func()) {
	t := c.Theme()
	pal := Colors(t)
	bg, fg, border := t.Surface, t.Text, pal.ControlBorder
	if active {
		bg, fg, border = t.Text, t.Background, t.Text
	}
	row := ui.Row(c.Key("mcp-prof:" + id)).Height(26).Radius(999).AlignItems(ui.Center).Shrink(0).
		Background(bg).BorderWidth(1).BorderColor(border)
	row.Children(func() {
		padR := float32(10)
		if onEdit != nil {
			padR = 4
		}
		btn := ui.ButtonBase(c.Key("sel")).Row().Gap(5).Height(24).Padding(0, padR, 0, 10).Radius(999).
			AlignItems(ui.Center).Label(label).OnClick(onSelect)
		if !active && btn.Hovered() {
			row.Background(pal.Muted)
		}
		btn.Children(func() {
			ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
		})
		if onEdit != nil {
			editBtn := ui.ButtonBase(c.Key("edit")).Size(20, 20).Center().Radius(999).Margin(0, 3, 0, 0).
				Label(locales.McpProfileModalEditTitle()).Tooltip(locales.McpProfileModalEditTitle()).OnClick(onEdit)
			icCol := pal.TextFaint
			if active {
				icCol = t.Background.Alpha(0.75)
			}
			if editBtn.Hovered() {
				icCol = fg
				if active {
					editBtn.Background(t.Background.Alpha(0.16))
				} else {
					editBtn.Background(pal.Divider)
				}
			}
			editBtn.Children(func() {
				ui.Icon(c, Icon("sliders-horizontal")).Size(11, 11).TextColor(icCol)
			})
		}
	})
}

func (a *App) mcpProfileDialog(c *ui.Context) {
	d := a.mcpProfileDlg
	if d == nil || !d.open {
		return
	}
	t := c.Theme()
	pal := Colors(t)

	items := a.configuredMCPItems()
	var serverNames []string
	for _, m := range items {
		if !slices.Contains(serverNames, m.name) {
			serverNames = append(serverNames, m.name)
		}
	}
	slices.Sort(serverNames)

	agentIDs := a.foundIDs()
	if len(agentIDs) == 0 {
		agentIDs = []string{"claude", "codex", "cursor"}
	}

	title := locales.McpProfileModalTitle()
	if d.editing {
		title = locales.McpProfileModalEditTitle()
	}

	saveAndApply := func() {
		name := strings.TrimSpace(d.name)
		if name == "" {
			d.err = locales.McpProfileNamePlaceholder()
			return
		}
		var chosenServers []string
		for _, s := range serverNames {
			if d.servers[s] {
				chosenServers = append(chosenServers, s)
			}
		}
		var chosenAgents []string
		for _, ag := range agentIDs {
			if d.agents[ag] {
				chosenAgents = append(chosenAgents, ag)
			}
		}
		id := d.id
		if id == "" {
			id = fmt.Sprintf("prof-%d", time.Now().UnixNano())
		}
		prof := store.MCPProfile{
			ID:      id,
			Name:    name,
			Servers: chosenServers,
			Agents:  chosenAgents,
		}
		a.MCPProfiles = store.UpsertMCPProfile(a.MCPProfiles, prof)
		if a.OnSettings != nil {
			a.OnSettings()
		}
		d.open = false
		a.SwitchMCPProfile(prof.ID)
	}

	dialogBase(c.Key("mcp-profile-dlg"), &d.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 500)
		panel.Children(func() {
			dialogHeader(c, title, "", "mcp-prof-x", func() { d.open = false })
			ui.Scroll(c).MaxHeight(480).Children(func() {
				ui.Column(c).Padding(16, dialogPadX).Gap(14).Children(func() {
					ui.Column(c).Gap(4).Children(func() {
						ui.Text(c, locales.McpProfileNameLabel()).FontSize(12).FontWeight(500).TextColor(t.TextMuted)
						ui.TextInput(c.Key("mcp-prof-name"), &d.name).Placeholder(locales.McpProfileNamePlaceholder()).
							Label(locales.McpProfileNameLabel()).Height(32).AutoFocus()
					})

					ui.Column(c).Gap(6).Children(func() {
						ui.Text(c, locales.McpProfileServersLabel()).FontSize(12).FontWeight(500).TextColor(t.TextMuted)
						if len(serverNames) == 0 {
							ui.Text(c, locales.NoServers()).FontSize(12).TextColor(pal.TextFaint)
						} else {
							ui.Column(c).Radius(10).BorderWidth(1).BorderColor(pal.Line).Background(pal.Subtle).
								Padding(6, 10).Gap(4).Children(func() {
								for _, name := range serverNames {
									srv := name
									checked := d.servers[srv]
									if ui.Checkbox(c.Key("mcp-prof-srv:"+srv), &checked, srv).Changed() {
										if d.servers == nil {
											d.servers = map[string]bool{}
										}
										d.servers[srv] = checked
									}
								}
							})
						}
					})

					ui.Column(c).Gap(6).Children(func() {
						ui.Text(c, locales.McpProfileAgentsLabel()).FontSize(12).FontWeight(500).TextColor(t.TextMuted)
						ui.Row(c).Gap(6).Wrap().Children(func() {
							for _, ag := range agentIDs {
								id := ag
								sel := d.agents[id]
								bg, fg, border := t.Surface, t.Text, pal.ControlBorder
								if sel {
									bg, fg, border = pal.AccentSoft, pal.AccentInk, t.Accent.Alpha(0.35)
								}
								b := ui.ButtonBase(c.Key("mcp-prof-ag:"+id)).Row().Gap(6).Height(26).Padding(0, 9).Radius(999).
									AlignItems(ui.Center).Background(bg).BorderWidth(1).BorderColor(border).
									Label(agentTitle(id)).OnClick(func() {
									if d.agents == nil {
										d.agents = map[string]bool{}
									}
									d.agents[id] = !d.agents[id]
								})
								b.Children(func() {
									ui.Text(c, agentTitle(id)).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
								})
							}
						})
					})

					if d.err != "" {
						warningRow(c, d.err)
					}
				})
			})
			dialogFooter(c, func() {
				if d.editing {
					ui.Button(c.Key("mcp-prof-del"), locales.McpProfileDelete()).Height(controlHeight).OnClick(func() {
						a.MCPProfiles = store.DeleteMCPProfile(a.MCPProfiles, d.id)
						if a.ActiveMCPProfile == d.id {
							a.ActiveMCPProfile = ""
						}
						if a.OnSettings != nil {
							a.OnSettings()
						}
						d.open = false
					})
					ui.Box(c).Grow(1)
				}
				ui.Button(c.Key("mcp-prof-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() { d.open = false })
				ui.PrimaryButton(c.Key("mcp-prof-save"), locales.McpProfileSaveAndApply()).Height(controlHeight).OnClick(saveAndApply)
			})
		})
	})
}

func (a *App) hearthBuiltinRow(c *ui.Context, m mcpItem, selected bool) {
	t := c.Theme()
	pal := Colors(t)

	bridgeStatus := locales.McpBridgeInactive()
	if a.MCPBridgeActive {
		bridgeStatus = locales.McpBridgeActive()
	}
	groupTitle(c, locales.McpBuiltinSection(), bridgeStatus)

	e := ui.ButtonBase(c.Key("mcp:"+m.key())).Gap(10).Padding(9, 14, 9, 12).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Label(m.name)
	switch {
	case selected:
		e.Background(pal.ActiveRow)
	case e.Hovered():
		e.Background(pal.RowHover)
	}
	logoOnce.Do(func() { logo, _ = ui.DecodeImage(resources.Logo) })
	e.Children(func() {
		ui.Box(c).Size(27, 27).Shrink(0).Radius(7).Clip().Center().Children(func() {
			ui.Image(c, logo).Size(27, 27)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, m.name).FontSize(13.5).FontWeight(500).SingleLine()
			meta := locales.McpBuiltinRowMeta(a.hearthMCPCapCount(), a.allowedMCPKubeCount(), a.allowedMCPDBCount())
			ui.Text(c, meta).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
		})
		if a.HearthMCP.IsEnabled() {
			aiTag(c, locales.McpBuiltinActiveTag(a.hearthMCPToolCount()), pal.SuccessSoft, pal.SuccessText)
		} else {
			aiTag(c, locales.McpDisabledLabel(), pal.Muted, t.TextMuted)
		}
		agentAvatars(c, m.agents())
	})
	if e.Clicked() {
		a.mcpChosen = m.key()
	}
}

func (a *App) hearthBuiltinCapabilitiesAndActivity(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)

	ui.Row(c).Gap(8).Padding(12, 16, 4, 16).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
		ui.Text(c, strings.ToUpper(locales.McpCapabilitiesHeader())).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
		ui.Box(c).Grow(1)
		ui.Text(c, locales.McpCapabilitiesHint()).FontSize(11).TextColor(pal.TextFaint).SingleLine()
	})

	enabled := a.HearthMCP.IsEnabled()
	capRow := func(key, title, sub string, val bool, set func(bool)) {
		on := val
		ui.Row(c.Key("mcp-cap:"+key)).Gap(10).Padding(7, 16).AlignItems(ui.Center).
			BorderWidth(1, 0, 0, 0).BorderColor(pal.Line.Alpha(0.5)).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, title).FontSize(12.5).FontWeight(500).SingleLine()
				clipped(c, sub).FontSize(11).TextColor(t.TextMuted)
			})
			toggle(c, "mcp-cap-tg:"+key, &on).Label(title).Disabled(!enabled).OnChange(func() {
				set(on)
				if a.OnSettings != nil {
					a.OnSettings()
				}
			})
		})
	}

	capRow("diag", locales.McpCapDiagnosticsTitle(), locales.McpCapDiagnosticsSub(),
		a.HearthMCP.DiagnosticsEnabled(), a.HearthMCP.SetDiagnostics)
	capRow("logs", locales.McpCapLogsTitle(), locales.McpCapLogsSub(),
		a.HearthMCP.RuntimeLogsEnabled(), a.HearthMCP.SetRuntimeLogs)
	capRow("docker", locales.McpCapDockerTitle(), locales.McpCapDockerSub(),
		a.HearthMCP.DockerEnabled(), a.HearthMCP.SetDocker)
	capRow("kube", locales.McpCapKubernetesTitle(), locales.McpCapKubernetesSub(a.allowedMCPKubeCount()),
		a.HearthMCP.KubernetesEnabled(), a.HearthMCP.SetKubernetes)
	capRow("db", locales.McpCapDatabasesTitle(), locales.McpCapDatabasesSub(a.allowedMCPDBCount()),
		a.HearthMCP.DatabasesEnabled(), a.HearthMCP.SetDatabases)
	capRow("prop", locales.McpCapProposalsTitle(), locales.McpCapProposalsSub(),
		a.HearthMCP.ProposalsEnabled(), a.HearthMCP.SetProposals)

	// MCP Activity feed
	ui.Row(c).Gap(8).Padding(12, 16, 4, 16).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
		ui.Text(c, strings.ToUpper(locales.McpActivityHeader())).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
		ui.Box(c).Grow(1)
		ui.Text(c, locales.McpActivityHint()).FontSize(11).TextColor(pal.TextFaint).SingleLine()
	})

	if len(a.MCPActivity) == 0 {
		ui.Text(c, locales.McpActivityEmpty()).FontSize(12).TextColor(pal.TextFaint).Padding(4, 16, 12, 16)
		return
	}

	limit := min(len(a.MCPActivity), 12)
	ui.Column(c).Padding(2, 0, 8, 0).Children(func() {
		for i := range limit {
			e := a.MCPActivity[i]
			a.mcpActivityRow(c, i, e)
		}
	})
}

func (a *App) mcpActivityRow(c *ui.Context, idx int, e proposals.MCPActivityEntry) {
	t := c.Theme()
	pal := Colors(t)

	statusLabel, bg, fg := "OK", pal.SuccessSoft, pal.SuccessText
	switch e.Status {
	case "draft":
		statusLabel, bg, fg = locales.McpActivityDraft(), pal.AccentSoft, pal.AccentInk
	case "denied":
		statusLabel, bg, fg = locales.McpActivityDenied(), pal.WarningSoft, pal.WarningText
	case "error":
		statusLabel, bg, fg = locales.McpActivityError(), pal.DangerSoft, pal.DangerText
	default:
		if e.DurationMS > 0 {
			statusLabel = fmt.Sprintf("OK · %dms", e.DurationMS)
		}
	}

	ui.Row(c.Key("mcp-act:"+strconv.Itoa(idx))).Gap(8).Padding(5, 16).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			line := e.Tool
			if e.Target != "" {
				line += " · " + e.Target
			}
			clipped(c, line).Font(FontMono).FontSize(11.5).TextColor(t.Text)
			meta := cmp.Or(e.Client, "AI")
			if e.Summary != "" && e.Status != "ok" {
				meta += " · " + e.Summary
			}
			if e.Timestamp > 0 {
				meta += " · " + ago(c, time.Unix(e.Timestamp, 0))
			}
			clipped(c, meta).FontSize(11).TextColor(pal.TextFaint)
		})
		aiTag(c, statusLabel, bg, fg)
	})
}

func mcpItemHasKeychain(m mcpItem) bool {
	return slices.ContainsFunc(m.decls, func(s inventory.MCPServer) bool {
		return len(s.KeychainSecrets) > 0
	})
}
