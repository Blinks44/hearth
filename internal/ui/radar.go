package ui

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) hasHearthHooks(agentID string) bool {
	if a.RadarHooksInstalled[agentID] {
		return true
	}
	if ag, ok := a.agent(agentID); ok {
		needle := "notify --agent " + agentID
		for _, h := range ag.Hooks {
			if strings.Contains(h.Command, needle) {
				return true
			}
		}
	}
	return false
}

func (a *App) planAgentHooks(agentID string, install bool) {
	if a.BuildPlan == nil || a.op.running() {
		return
	}
	title := agentTitle(agentID)
	home := a.Home
	exe := a.HearthExecutable
	a.BuildPlan(func(_ sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		if install {
			return ops.PlanInstallAgentHooks(agentID, title, home, exe)
		}
		return ops.PlanRemoveAgentHooks(agentID, title, home)
	}, func(p ops.Plan, err error) {
		if err != nil {
			a.planErr = err.Error()
			a.Notify()
			return
		}
		a.Propose(p)
	})
}

func radarSessionKey(s inventory.ActiveAgentSession) string {
	return s.Agent + ":" + s.PID + ":" + s.SessionID + ":" + s.Cwd
}

func radarStatusChip(status inventory.AgentSessionStatus) {
	switch status {
	case inventory.AgentStatusWaiting:
		chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.RadarStatusWaiting())
	case inventory.AgentStatusWorking:
		chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.RadarStatusWorking())
	case inventory.AgentStatusFinished:
		chip(pal.TextFaint, pal.Muted, style.Palette.TextMuted, locales.RadarStatusFinished())
	default:
		chip(pal.TextFaint, pal.Muted, style.Palette.TextMuted, locales.RadarStatusQuiet())
	}
}

func (a *App) radarSessionProject(s inventory.ActiveAgentSession) (label, projDir string) {
	if s.ProjectName != "" || s.ProjectDir != "" {
		lbl := s.ProjectName
		if lbl == "" && s.ProjectDir != "" {
			lbl = filepath.Base(s.ProjectDir)
		}
		return lbl, s.ProjectDir
	}
	if s.Cwd == "" {
		return "", ""
	}
	if dir := a.portProject([]string{s.Cwd}); dir != "" {
		return filepath.Base(dir), dir
	}
	if a.Home != "" && filepath.Clean(s.Cwd) == filepath.Clean(a.Home) {
		return "", ""
	}
	return filepath.Base(s.Cwd), ""
}

func (a *App) supportedInstalledHookAgents() []inventory.Agent {
	var out []inventory.Agent
	for _, ag := range a.foundAgents() {
		if slices.Contains(ops.SupportedHookAgents, ag.ID) {
			out = append(out, ag)
		}
	}
	return out
}

// agentRadarCard displays active AI coding sessions (waiting for approval,
// working, quiet, finished) and opt-in lifecycle hook setup controls.
func (a *App) agentRadarCard() {
	supported := a.supportedInstalledHookAgents()
	if len(a.RadarSessions) == 0 && len(supported) == 0 {
		return
	}
	waiting := a.WaitingAgentsCount()
	todayCost := a.TodayUsageCostUSD()

	ui.Column().Key("agent-radar-section").Style(style.Gap(6)).Children(func() {
		// Section header above island: title + sessions/waiting summary chip + right today's cost & refresh button.
		ui.Row().Style(style.Gap(8), style.Padding(0, 4), style.Align(style.Center)).Children(func() {
			ui.Text(locales.RadarCardTitle()).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
			if len(a.RadarSessions) > 0 {
				summary := locales.RadarSessionsCount(len(a.RadarSessions))
				if waiting > 0 {
					summary += " · " + locales.TrayPopoverWaitingChip(waiting)
					chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, summary)
				} else {
					aiTag(summary, pal.Muted, style.Palette.TextMuted)
				}
			}
			ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
			if todayCost > 0 {
				ui.Text(locales.TrayPopoverTodayCost(usageAxisCost(todayCost))).
					Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			}
			if a.RefreshRadar != nil {
				ui.Button("").Key("radar-refresh").Style(
					style.Width(26), style.Height(26), style.Padding(0), style.Radius(6),
					style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider),
				).
					Disabled(a.RadarRefreshing).
					Tooltip(locales.RadarRefresh()).
					OnClick(func() { a.RefreshRadarNow() }).
					Children(func() {
						spinIcon("refresh-cw", 13, style.Palette.TextMuted, a.RadarRefreshing)
					})
			}
		})

		ui.Column().Key("agent-radar-card").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
			ui.Column().Style(style.Margin(-1, 0, 0, 0)).Children(func() {
				if len(a.RadarSessions) == 0 {
					cardNote(locales.RadarEmpty())
				} else {
					seenKeys := map[string]int{}
					for _, sess := range a.RadarSessions {
						s := sess
						baseKey := radarSessionKey(s)
						seenKeys[baseKey]++
						key := baseKey
						if seenKeys[baseKey] > 1 {
							key += "#" + strconv.Itoa(seenKeys[baseKey])
						}
						projLabel, projDir := a.radarSessionProject(s)
						var meta []string
						if s.Branch != "" {
							b := s.Branch
							if s.WorktreePath != "" {
								b += " (worktree)"
							}
							meta = append(meta, b)
						}
						if s.Cwd != "" {
							meta = append(meta, tilde(s.Cwd, a.Home))
						}
						if s.Exact {
							meta = append(meta, locales.RadarExactHint())
						} else {
							meta = append(meta, locales.RadarPassiveHint())
						}
						if s.Model != "" {
							meta = append(meta, s.Model)
						}
						if s.Tokens > 0 {
							meta = append(meta, usageCompactTokens(s.Tokens))
						}
						if s.PID != "" && s.Model == "" && s.Tokens == 0 {
							meta = append(meta, locales.PortsPID(s.PID))
						}
						if !s.UpdatedAt.IsZero() {
							meta = append(meta, ago(s.UpdatedAt))
						}

						row := ui.Row().Key("radar-row:"+key).
							Style(style.Gap(10), style.Padding(10, 14), style.MinHeight(54), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0))
						if s.Status == inventory.AgentStatusWaiting {
							row.Style(style.Background(pal.WarningSoft.Alpha(0.45)))
						}
						row.Children(func() {
							agentTile(s.Agent, 28)
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
								title := agentTitle(s.Agent)
								if projLabel != "" {
									title += " · " + projLabel
								}
								clipped(title).Style(style.FontSize(13), style.FontWeight(600))
								if len(meta) > 0 {
									metaColor := style.Palette.TextMuted
									if s.Status == inventory.AgentStatusWaiting {
										metaColor = pal.WarningText
									}
									clipped(strings.Join(meta, " · ")).Style(style.FontSize(11.5), style.TextColor(metaColor))
								}
							})
							radarStatusChip(s.Status)
							if s.CostUSD > 0 {
								ui.Text(usageAxisCost(s.CostUSD)).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true))
							}
							if s.Cwd != "" && a.OpenTerminalInDir != nil {
								dir := s.Cwd
								subtleSquareIconButton("radar-term:"+key, "terminal", locales.ProjectOpenTerminal(), 28, func() {
									a.OpenTerminalInDir(dir, func(err error) {
										if err != nil {
											a.planErr = err.Error()
											a.Notify()
										}
									})
								})
							}
							var onOpen func()
							if projDir != "" {
								dir := projDir
								onOpen = func() { a.OpenProject(dir) }
							} else if _, ok := a.agent(s.Agent); ok {
								id := s.Agent
								onOpen = func() { a.router.Push(agentPath(id)) }
							}
							if onOpen != nil {
								if s.Status == inventory.AgentStatusWaiting {
									ui.PrimaryButton(locales.RadarActionGo()).Key("radar-act:" + key).
										Style(style.Height(28)).OnClick(onOpen)
								} else {
									ui.Button(locales.RadarActionDetails()).Key("radar-act:" + key).
										Style(style.Height(28)).OnClick(onOpen)
								}
							}
						})
					}
				}

				// Compact privacy & hooks footer strip matching Sketch 07.
				if len(supported) > 0 && a.BuildPlan != nil {
					ui.Row().Key("radar-hooks-strip").Style(
						style.Gap(10), style.Padding(9, 14), style.MinHeight(42), style.Align(style.Center),
						style.Background(style.Palette.Background), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
					).Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
							ui.Text(locales.RadarHooksPrivacyLine()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
							var installedAgents []inventory.Agent
							for _, ag := range supported {
								if a.hasHearthHooks(ag.ID) {
									installedAgents = append(installedAgents, ag)
								}
							}
							if len(installedAgents) > 0 {
								ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
									for _, ag := range installedAgents {
										aiTag(agentTitle(ag.ID)+" · "+locales.RadarHooksInstalled(), pal.SuccessSoft, pal.SuccessText)
									}
								})
							}
						})
						if len(supported) == 1 && !a.hasHearthHooks(supported[0].ID) {
							agentID := supported[0].ID
							ui.Button(locales.RadarHooksConnect()).Key("radar-hook-add:" + agentID).
								Style(style.Height(28)).OnClick(func() { a.planAgentHooks(agentID, true) })
						} else {
							btn := ui.Button(locales.RadarHooksConnect()).Key("radar-hooks-menu").Style(style.Height(28))
							rowMenu(btn, func(m *ui.Menu) {
								for _, ag := range supported {
									agentID := ag.ID
									installed := a.hasHearthHooks(agentID)
									label := agentTitle(agentID) + " · " + locales.RadarHooksInstall()
									if installed {
										label = agentTitle(agentID) + " · " + locales.RadarHooksRemove()
									}
									var it *ui.MenuItem
									if installed {
										it = dangerItem(m.Item(label)).Icon(menuIcon("circle-x"))
									} else {
										it = m.Item(label).Icon(menuIcon("plug"))
									}
									it.OnClick(func() {
										a.planAgentHooks(agentID, !installed)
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
