package ui

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) dbOverviewView(c *ui.Context) {
	s := &a.dbView
	t := c.Theme()
	pal := Colors(t)
	ov := s.overview
	eng := dbview.NormalizeEngine(s.profile.Engine)

	a.canvasScroll(c, "db-overview-scroll", func() {
		ui.Column(c).Gap(16).Padding(0, 0, 8, 0).Children(func() {
			if s.overviewErr != "" {
				warningRow(c, s.overviewErr)
			}

			// KPI strip
			ui.Row(c).Gap(10).Wrap().AlignItems(ui.Stretch).Children(func() {
				engineVal := eng.DisplayName()
				if ov.Version != "" {
					ver := ov.Version
					if len(ver) > 22 {
						ver = ver[:22]
					}
					engineVal = ver
				}
				a.dbKPICard(c, locales.DbOverviewKPIEngine(), engineVal, locales.DbOverviewLatency(int(ov.Latency.Milliseconds())))
				if eng != dbview.EngineSQLite && eng != dbview.EngineRedis {
					a.dbKPICard(c, locales.DbOverviewKPIDBs(), strconv.Itoa(len(ov.Databases)), cmp.Or(ov.CurrentDatabase, s.profile.DBName))
				}
				if eng == dbview.EngineRedis {
					totalKeys := ov.TotalKeys
					if totalKeys == 0 && len(s.redis.keys) > 0 {
						totalKeys = int64(len(s.redis.keys))
					}
					a.dbKPICard(c, locales.DbTabKeys(), formatCompactInt(totalKeys), fmt.Sprintf("db%d", s.profile.RedisDB))
				} else {
					a.dbKPICard(c, locales.DbOverviewKPITables(), strconv.Itoa(len(s.tables)), cmp.Or(s.activeSchema, "main"))
				}
				var totalSize int64
				for _, db := range ov.Databases {
					if db.SizeBytes > 0 {
						totalSize += db.SizeBytes
					}
				}
				if totalSize == 0 && ov.MemoryUsedBytes > 0 {
					totalSize = ov.MemoryUsedBytes
				}
				sizeText := "—"
				if totalSize > 0 {
					sizeText = formatBytes(totalSize)
				}
				a.dbKPICard(c, locales.DbOverviewKPISize(), sizeText, "")
				if eng != dbview.EngineSQLite {
					connText := strconv.Itoa(ov.ActiveConnections)
					if ov.MaxConnections > 0 {
						connText = fmt.Sprintf("%d / %d", ov.ActiveConnections, ov.MaxConnections)
					}
					a.dbKPICard(c, locales.DbOverviewKPIConns(), connText, "")
				}
			})

			columns(c, 14, func() {
				// Left column: Databases on server
				ui.Column(c).Gap(6).Children(func() {
					ui.Row(c).Padding(0, 4).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, locales.DbOverviewDatabases()).FontSize(13.5).FontWeight(600).TextColor(t.Text).SingleLine()
						ui.Text(c, strconv.Itoa(len(ov.Databases))).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
						ui.Box(c).Grow(1)
						if eng == dbview.EnginePostgres || eng == dbview.EngineMySQL || eng == dbview.EngineMariaDB {
							plusActionButton(c.Key("ov-create-db"), locales.DbCreateDBBtn(), 24).Shrink(0).OnClick(func() {
								a.openCreateDBDialog()
							})
						}
					})
					ui.Column(c).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
						ui.Column(c).Margin(-1, 0, 0, 0).Children(func() {
							if eng == dbview.EngineSQLite {
								cardNote(c, locales.DbOverviewNoDatabases())
								return
							}
							if len(ov.Databases) == 0 {
								cardNote(c, locales.DatabaseNone())
								return
							}
							canDrop := eng == dbview.EnginePostgres || eng == dbview.EngineMySQL || eng == dbview.EngineMariaDB
							for i, db := range ov.Databases {
								item := db
								isCurrent := item.Name == ov.CurrentDatabase
								isSystem := item.Name == "postgres" || item.Name == "mysql" || item.Name == "information_schema" || item.Name == "performance_schema" || item.Name == "sys"
								row := ui.ButtonBase(c.Key("ov-db:"+strconv.Itoa(i))).Row().Gap(10).Padding(8, 14).MinHeight(44).
									AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).
									Label(item.Name).Transition(colorFade)
								switch {
								case isCurrent && row.Hovered():
									row.Background(pal.AccentSoft.Alpha(0.55))
								case isCurrent:
									row.Background(pal.AccentSoft.Alpha(0.32))
								case row.Hovered():
									row.Background(pal.RowHover)
								}
								childClicked := false
								row.Children(func() {
									ui.Icon(c, Icon("database")).Size(14, 14).TextColor(t.TextMuted).Shrink(0)
									ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
										ui.Text(c, item.Name).Font(FontMono).FontSize(12.5).FontWeight(500).SingleLine()
										if item.SizeBytes > 0 || item.Encoding != "" {
											var parts []string
											if item.SizeBytes > 0 {
												parts = append(parts, formatBytes(item.SizeBytes))
											}
											if item.Encoding != "" {
												parts = append(parts, item.Encoding)
											}
											ui.Text(c, strings.Join(parts, " · ")).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
										}
									})
									if isCurrent {
										chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.DbOverviewActiveDB())
									} else {
										chevCol := pal.TextFaint
										if row.Hovered() {
											chevCol = Accent
										}
										ui.Icon(c, Icon("chevron-right")).Size(14, 14).Shrink(0).TextColor(chevCol)
									}
									if canDrop {
										if !isSystem {
											delBtn := hoverDangerIconButton(c.Key("drop:"+item.Name), "trash-2", locales.DbOverviewDropDB(), func() {
												childClicked = true
												a.openDropDBDialog(item.Name)
											})
											_ = delBtn
										} else {
											ui.Box(c).Size(24, 24).Shrink(0)
										}
									}
								})
								if row.Clicked() && !childClicked {
									if isCurrent {
										switch {
										case len(s.tabs) > 0:
											s.activeTab = s.tabs[0].id
										case len(s.tables) > 0:
											a.openTableTab(s.tables[0].Schema, s.tables[0].Name, nil)
										default:
											s.quickJumpOpen = true
											s.quickJumpQuery = ""
											s.quickJumpSel = 0
										}
									} else {
										a.switchActiveDatabase(item.Name)
									}
								}
							}
						})
					})
				})
			}, func() {
				// Right column: Connection details card
				listCard(c, locales.DbOverviewConnectionCard(), eng.DisplayName(), func() {
					dsn := dbview.FormatDSN(s.profile)
					addr := profileEndpointLabel(s.profile)
					if eng == dbview.EngineSQLite {
						addr = tilde(s.profile.File, a.Home)
					}
					listRow(c, locales.PortsColAddress(), false, addr, nil)
					if s.profile.User != "" {
						listRow(c, locales.DbConnUserLabel(), false, s.profile.User, nil)
					}
					if s.profile.TLSMode != "" {
						listRow(c, locales.DbConnTLSLabel(), false, s.profile.TLSMode, nil)
					}
					if s.profile.SSHEnabled {
						sshTarget := s.profile.SSHHost
						if s.profile.SSHUser != "" {
							sshTarget = s.profile.SSHUser + "@" + sshTarget
						}
						listRow(c, locales.DbBadgeSSH(), false, sshTarget, nil)
					}
					roVal := locales.StateOff()
					if s.readOnly {
						roVal = locales.StateOn()
					}
					listRow(c, locales.DbSessionReadOnly(), false, roVal, func() {
						ro := s.readOnly
						sw := ui.Switch(c.Key("ov-ro-toggle"), &ro).Label(locales.DbSessionReadOnly())
						if sw.Changed() {
							s.readOnly = ro
							if a.SetDBReadOnly != nil && s.sessionID != 0 {
								a.SetDBReadOnly(s.sessionID, s.readOnly)
							}
						}
					})
					ui.Row(c).Gap(8).Padding(10, 14).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
						if dsn != "" {
							ui.Button(c.Key("ov-copy-dsn"), locales.McpCopyURL()).Height(28).Grow(1).MinWidth(0).
								Tooltip(locales.DatabaseCopyURL()).OnClick(func() {
								c.WriteClipboard(dsn)
								c.Toast(locales.DatabaseURLCopied())
							})
						}
						if s.profile.ID != "" {
							ui.Button(c.Key("ov-edit-profile"), locales.DbOverviewEditProfile()).Height(28).Shrink(0).OnClick(func() {
								a.openConnDialog(s.profile, true)
							})
						}
						if eng == dbview.EngineRedis {
							ui.Button(c.Key("ov-flush-redis"), locales.DbRedisFlushDB()).Height(28).Shrink(0).OnClick(func() {
								a.proposeRedisFlush()
							})
						}
					})
				})
			})

			// Active connections / queries table
			if eng != dbview.EngineSQLite {
				listCard(c, locales.DbOverviewActiveQueries(), strconv.Itoa(len(ov.Connections)), func() {
					if len(ov.Connections) == 0 {
						cardNote(c, locales.DbOverviewNoQueries())
						return
					}
					for i, q := range ov.Connections {
						ui.Row(c.Key("ov-q:"+strconv.Itoa(i))).Gap(12).Padding(8, 14).MinHeight(40).AlignItems(ui.Center).
							BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
							ui.Text(c, q.PID).Width(70).Shrink(0).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
							ui.Text(c, cmp.Or(q.User, "—")).Width(100).Shrink(0).Font(FontMono).FontSize(11.5).SingleLine()
							ui.Text(c, cmp.Or(q.Database, "—")).Width(100).Shrink(0).Font(FontMono).FontSize(11.5).TextColor(pal.MonoText).SingleLine()
							ui.Text(c, cmp.Or(q.State, "—")).Width(90).Shrink(0).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
							ui.Text(c, cmp.Or(q.Query, "—")).Grow(1).MinWidth(0).Font(FontMono).FontSize(11).TextColor(pal.MonoText).SingleLine()
						})
					}
				})
			}
		})
	})
}

func (a *App) dbKPICard(c *ui.Context, label, value, sub string) {
	t := c.Theme()
	pal := Colors(t)
	ui.Column(c).Grow(1).MinWidth(150).Padding(12, 14).Gap(3).Radius(12).
		Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(pal.TextFaint).SingleLine()
		ui.Text(c, value).Font(FontMono).FontSize(15).FontWeight(600).TextColor(t.Text).SingleLine()
		if sub != "" {
			ui.Text(c, sub).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
		}
	})
}
