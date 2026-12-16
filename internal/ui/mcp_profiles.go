package ui

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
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
	a.NotifyAI()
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
	a.NotifyAI()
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
		a.NotifyAI()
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
			a.Notify()
			return
		}
		a.proposeThen(func() {
			commitActive()
			a.refreshAIAfter()
		})(plan, nil)
	})
}

func (a *App) mcpProfileBar() {
	stats := ai.ComputeMCPProfileStats(a.allServers(), a.mcpChecksByName())

	ui.Row().Key("mcp-profile-bar").Style(style.Gap(8), style.Padding(8, 12), style.Radius(12), style.Align(style.Center), style.Wrap(true), style.Background(style.Palette.
		Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		ui.Text(locales.McpProfileBarLabel()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.NoShrink(true), style.SingleLine(true))

		// "All servers" pill
		allActive := a.ActiveMCPProfile == ""
		a.mcpProfilePill("all", locales.McpProfileAll(), allActive, func() {
			a.SwitchMCPProfile("")
		}, nil)

		for _, prof := range a.MCPProfiles {
			p := prof
			isActive := a.ActiveMCPProfile == p.ID
			a.mcpProfilePill(p.ID, p.Name, isActive, func() {
				a.SwitchMCPProfile(p.ID)
			}, func() {
				a.openEditMCPProfileDialog(p)
			})
		}

		addBtn := ui.ButtonBase().Key("mcp-prof-new").Style(style.Direction(style.Horizontal), style.Gap(4), style.Height(26), style.Padding(0, 9), style.Radius(999), style.Align(style.Center), style.NoShrink(true), style.Background(style.Palette.
			Surface), style.BorderWidth(1), style.BorderColor(pal.ControlBorder), style.Hover(style.Background(pal.Muted)), colorFade).
			Label(locales.McpProfileNew()).OnClick(func() {
			a.openNewMCPProfileDialog()
		})
		addBtn.Children(func() {
			ui.Text(locales.McpProfileNew()).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		})

		ui.Box().Style(style.Grow(1), style.MinWidth(8), style.Height(1))

		if stats.TotalServers > 0 {
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				ui.Text(locales.McpProfileStats(stats.ActiveServers, stats.TotalServers)).
					Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				if stats.ActiveTools > 0 || stats.ActiveTokens > 0 {
					ui.Text("·").Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
					ui.Text(locales.McpProfileToolsTokens(stats.ActiveTools, formatCompactTokens(stats.ActiveTokens))).
						Style(style.Font(FontMono), style.FontSize(11), style.TextColor(style.Palette.Text), style.SingleLine(true))
				}
				if stats.SavedTokens > 0 {
					aiTag(locales.McpProfileSavedDelta(formatCompactTokens(stats.SavedTokens)), pal.SuccessSoft, pal.SuccessText)
				}
			})
		}
	})
}

func (a *App) mcpProfilePill(id, label string, active bool, onSelect, onEdit func()) {
	bg, fg, border := style.Palette.Surface, style.Palette.Text, pal.ControlBorder
	rowHover := style.Hover(style.Background(pal.Muted))
	if active {
		bg, fg, border = style.Palette.Text, style.Palette.Background, style.Palette.Text
		rowHover = style.Of()
	}
	row := ui.Row().Key("mcp-prof:"+id).Style(
		style.Height(26), style.Radius(999), style.Align(style.Center), style.NoShrink(true),
		style.Background(bg), style.BorderWidth(1), style.BorderColor(border),
		rowHover, colorFade,
	)
	row.Children(func() {
		padR := float32(10)
		if onEdit != nil {
			padR = 4
		}
		btn := ui.ButtonBase().Key("sel").Style(style.Direction(style.Horizontal), style.Gap(5), style.Height(24), style.Padding(0, padR, 0, 10), style.Radius(999), style.Align(style.Center)).Label(label).OnClick(onSelect)
		btn.Children(func() {
			ui.Text(label).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
		})
		if onEdit != nil {
			icCol := pal.TextFaint
			editHoverBg := pal.Divider
			if active {
				icCol = style.Palette.Background.Alpha(0.75)
				editHoverBg = style.Palette.Background.Alpha(0.16)
			}
			editBtn := ui.ButtonBase().Key("edit").Group().
				Style(
					style.Width(20), style.Height(20), style.Align(style.Center), style.Justify(style.Center),
					style.Radius(999), style.Margin(0, 3, 0, 0),
					style.Hover(style.Background(editHoverBg)),
					colorFade,
				).
				Label(locales.McpProfileModalEditTitle()).Tooltip(locales.McpProfileModalEditTitle()).OnClick(onEdit)
			editBtn.Children(func() {
				ui.Icon(Icon("sliders-horizontal")).Style(
					style.Width(11), style.Height(11),
					style.TextColor(icCol),
					style.GroupHover(style.TextColor(fg)),
					colorFade,
				)
			})
		}
	})
}

func (a *App) mcpProfileDialog() {
	openSig := boundSignal(
		func() bool {
			a.readAI()
			return a.mcpProfileDlg != nil && a.mcpProfileDlg.open
		},
		func(v bool) {
			if !v && a.mcpProfileDlg != nil {
				a.mcpProfileDlg.open = false
				a.NotifyAI()
			}
		},
	)
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		d := a.mcpProfileDlg
		if d == nil {
			return
		}
		closeDlg := func() { openSig.Set(false) }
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

		nameSig := ui.NewSignal(d.name)
		ui.Watch(nameSig.Get, func(v, _ string) { d.name = v })
		errSig := ui.NewSignal(d.err)

		saveAndApply := func() {
			name := strings.TrimSpace(nameSig.Peek())
			if name == "" {
				d.err = locales.McpProfileNamePlaceholder()
				errSig.Set(d.err)
				return
			}
			d.err = ""
			errSig.Set("")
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
			closeDlg()
			a.SwitchMCPProfile(prof.ID)
		}

		styleDialogPanel(backdrop, panel, 500)
		panel.Children(func() {
			dialogHeader(title, "", "mcp-prof-x", closeDlg)
			ui.ScrollView().Style(style.MaxHeight(480)).Children(func() {
				ui.Column().Style(style.Padding(16, dialogPadX), style.Gap(14)).Children(func() {
					ui.Column().Style(style.Gap(4)).Children(func() {
						ui.Text(locales.McpProfileNameLabel()).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
						ui.TextInput(nameSig).Placeholder(locales.McpProfileNamePlaceholder()).Key("mcp-prof-name").
							Label(locales.McpProfileNameLabel()).Style(style.Height(32)).AutoFocus()
					})

					ui.Column().Style(style.Gap(6)).Children(func() {
						ui.Text(locales.McpProfileServersLabel()).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
						if len(serverNames) == 0 {
							ui.Text(locales.NoServers()).Style(style.FontSize(12), style.TextColor(pal.TextFaint))
						} else {
							ui.Column().Style(style.Radius(10), style.BorderWidth(1), style.BorderColor(pal.Line), style.Background(pal.Subtle), style.Padding(6, 10), style.Gap(4)).Children(func() {
								for _, name := range serverNames {
									srv := name
									checkedSig := ui.NewSignal(d.servers[srv])
									ui.Checkbox(checkedSig, srv).Key("mcp-prof-srv:" + srv).OnChange(func() {
										if d.servers == nil {
											d.servers = map[string]bool{}
										}
										d.servers[srv] = checkedSig.Peek()
									})
								}
							})
						}
					})

					ui.Column().Style(style.Gap(6)).Children(func() {
						ui.Text(locales.McpProfileAgentsLabel()).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
						ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
							for _, ag := range agentIDs {
								id := ag
								selSig := ui.NewSignal(d.agents[id])
								b := ui.ButtonBase().Key("mcp-prof-ag:"+id).Style(
									style.Direction(style.Horizontal), style.Gap(6), style.Height(26),
									style.Padding(0, 9), style.Radius(999), style.Align(style.Center),
									style.BorderWidth(1),
									style.Dynamic(func() style.Attr {
										if selSig.Get() {
											return style.Of(style.Background(pal.AccentSoft), style.BorderColor(style.Palette.Accent.Alpha(0.35)))
										}
										return style.Of(style.Background(style.Palette.Surface), style.BorderColor(pal.ControlBorder))
									}),
									colorFade,
								).Label(agentTitle(id)).OnClick(func() {
									if d.agents == nil {
										d.agents = map[string]bool{}
									}
									next := !selSig.Peek()
									d.agents[id] = next
									selSig.Set(next)
								})
								b.Children(func() {
									ui.Text(agentTitle(id)).Style(
										style.FontSize(12), style.FontWeight(500), style.SingleLine(true),
										style.TextColor(func() style.Color {
											if selSig.Get() {
												return pal.AccentInk
											}
											return style.Palette.Text
										}),
									)
								})
							}
						})
					})

					ui.DynamicOn(errSig.Get, func(msg string) {
						if msg != "" {
							warningRow(msg)
						}
					})
				})
			})
			dialogFooter(func() {
				if d.editing {
					ui.Button(locales.McpProfileDelete()).Key("mcp-prof-del").Style(style.Height(controlHeight)).OnClick(func() {
						a.MCPProfiles = store.DeleteMCPProfile(a.MCPProfiles, d.id)
						if a.ActiveMCPProfile == d.id {
							a.ActiveMCPProfile = ""
						}
						if a.OnSettings != nil {
							a.OnSettings()
						}
						closeDlg()
					})
					ui.Box().Style(style.Grow(1))
				}
				ui.Button(locales.Cancel()).Key("mcp-prof-cancel").Style(style.Height(controlHeight)).OnClick(closeDlg)
				ui.PrimaryButton(locales.McpProfileSaveAndApply()).Key("mcp-prof-save").Style(style.Height(controlHeight)).OnClick(saveAndApply)
			})
		})
	})
}

func (a *App) hearthBuiltinRow(m mcpItem, selected bool) {
	bridgeStatus := locales.McpBridgeInactive()
	if a.MCPBridgeActive {
		bridgeStatus = locales.McpBridgeActive()
	}
	groupTitle(locales.McpBuiltinSection(), bridgeStatus)

	bgAttr := style.Hover(style.Background(pal.RowHover))
	if selected {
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
	logoOnce.Do(func() { logo, _ = ui.DecodeImage(resources.Logo) })
	e.Children(func() {
		ui.Box().Style(style.Width(27), style.Height(27), style.NoShrink(true), style.Radius(7), style.Overflow(style.Clip), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Image(func() ui.ImageSource { return logo }).Style(style.Width(27), style.Height(27))
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(m.name).Style(style.FontSize(13.5), style.FontWeight(500), style.SingleLine(true))
			meta := locales.McpBuiltinRowMeta(a.hearthMCPCapCount(), a.allowedMCPKubeCount(), a.allowedMCPDBCount())
			ui.Text(meta).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
		})
		if a.HearthMCP.IsEnabled() {
			aiTag(locales.McpBuiltinActiveTag(a.hearthMCPToolCount()), pal.SuccessSoft, pal.SuccessText)
		} else {
			aiTag(locales.McpDisabledLabel(), pal.Muted, style.Palette.TextMuted)
		}
		agentAvatars(m.agents())
	})
}

func (a *App) hearthBuiltinCapabilitiesAndActivity() {
	ui.Row().Style(style.Gap(8), style.Padding(12, 16, 4, 16), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Text(strings.ToUpper(locales.McpCapabilitiesHeader())).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
		ui.Box().Style(style.Grow(1))
		ui.Text(locales.McpCapabilitiesHint()).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
	})

	enabled := a.HearthMCP.IsEnabled()
	capRow := func(key, title, sub string, val bool, set func(bool)) {
		onSig := ui.NewSignal(val)
		ui.Row().Key("mcp-cap:"+key).Style(style.Gap(10), style.Padding(7, 16), style.Align(style.Center), style.BorderColor(pal.Line.Alpha(0.5)), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
				ui.Text(title).Style(style.FontSize(12.5), style.FontWeight(500), style.SingleLine(true))
				clipped(sub).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			})
			toggle("mcp-cap-tg:"+key, onSig).Label(title).Disabled(!enabled).OnChange(func() {
				set(onSig.Peek())
				if a.OnSettings != nil {
					a.OnSettings()
				}
				a.NotifyAI()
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
	ui.Row().Style(style.Gap(8), style.Padding(12, 16, 4, 16), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Text(strings.ToUpper(locales.McpActivityHeader())).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
		ui.Box().Style(style.Grow(1))
		ui.Text(locales.McpActivityHint()).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
	})

	if len(a.MCPActivity) == 0 {
		ui.Text(locales.McpActivityEmpty()).Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.Padding(4, 16, 12, 16))
		return
	}

	limit := min(len(a.MCPActivity), 12)
	ui.Column().Style(style.Padding(2, 0, 8, 0)).Children(func() {
		for i := range limit {
			e := a.MCPActivity[i]
			a.mcpActivityRow(i, e)
		}
	})
}

func (a *App) mcpActivityRow(idx int, e proposals.MCPActivityEntry) {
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

	ui.Row().Key("mcp-act:"+strconv.Itoa(idx)).Style(style.Gap(8), style.Padding(5, 16), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			line := e.Tool
			if e.Target != "" {
				line += " · " + e.Target
			}
			clipped(line).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.Text))
			meta := cmp.Or(e.Client, "AI")
			if e.Summary != "" && e.Status != "ok" {
				meta += " · " + e.Summary
			}
			if e.Timestamp > 0 {
				meta += " · " + ago(time.Unix(e.Timestamp, 0))
			}
			clipped(meta).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
		})
		aiTag(statusLabel, bg, fg)
	})
}

func mcpItemHasKeychain(m mcpItem) bool {
	return slices.ContainsFunc(m.decls, func(s inventory.MCPServer) bool {
		return len(s.KeychainSecrets) > 0
	})
}
