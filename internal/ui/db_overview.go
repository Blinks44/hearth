package ui

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) dbOverviewView() {
	c := ui.Current()
	s := &a.dbView

	a.canvasScroll("db-overview-scroll", func() {
		ui.Dynamic(func() {
			a.readDB()
			ov := s.overview
			eng := dbview.NormalizeEngine(s.profile.Engine)
			ui.Column().Style(style.Gap(16), style.Padding(0, 0, 8, 0)).Children(func() {
				if s.overviewErr != "" {
					warningRow(s.overviewErr)
				}

				// KPI strip
				ui.Row().Style(style.Gap(10), style.Wrap(true), style.Align(style.Stretch)).Children(func() {
					engineVal := eng.DisplayName()
					if ov.Version != "" {
						ver := ov.Version
						if len(ver) > 22 {
							ver = ver[:22]
						}
						engineVal = ver
					}
					a.dbKPICard(locales.DbOverviewKPIEngine(), engineVal, locales.DbOverviewLatency(int(ov.Latency.Milliseconds())))
					if eng != dbview.EngineSQLite && eng != dbview.EngineRedis {
						a.dbKPICard(locales.DbOverviewKPIDBs(), strconv.Itoa(len(ov.Databases)), cmp.Or(ov.CurrentDatabase, s.profile.DBName))
					}
					if eng == dbview.EngineRedis {
						totalKeys := ov.TotalKeys
						if totalKeys == 0 && len(s.redis.keys) > 0 {
							totalKeys = int64(len(s.redis.keys))
						}
						a.dbKPICard(locales.DbTabKeys(), formatCompactInt(totalKeys), fmt.Sprintf("db%d", s.profile.RedisDB))
					} else {
						a.dbKPICard(locales.DbOverviewKPITables(), strconv.Itoa(len(s.tables)), cmp.Or(s.activeSchema, "main"))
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
					a.dbKPICard(locales.DbOverviewKPISize(), sizeText, "")
					if eng != dbview.EngineSQLite {
						connText := strconv.Itoa(ov.ActiveConnections)
						if ov.MaxConnections > 0 {
							connText = fmt.Sprintf("%d / %d", ov.ActiveConnections, ov.MaxConnections)
						}
						a.dbKPICard(locales.DbOverviewKPIConns(), connText, "")
					}
				})

				columns(14, func() {
					// Left column: Databases on server
					ui.Column().Style(style.Gap(6)).Children(func() {
						ui.Row().Style(style.Padding(0, 4), style.Gap(8), style.Align(style.Center)).Children(func() {
							ui.Text(locales.DbOverviewDatabases()).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
							ui.Text(strconv.Itoa(len(ov.Databases))).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
							ui.Box().Style(style.Grow(1))
							if eng == dbview.EnginePostgres || eng == dbview.EngineMySQL || eng == dbview.EngineMariaDB {
								plusActionButton(locales.DbCreateDBBtn(), 24).Key("ov-create-db").Style(style.NoShrink(true)).OnClick(func() {
									a.openCreateDBDialog()
								})
							}
						})
						ui.Column().Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
							ui.Column().Style(style.Margin(-1, 0, 0, 0)).Children(func() {
								if eng == dbview.EngineSQLite {
									cardNote(locales.DbOverviewNoDatabases())
									return
								}
								if len(ov.Databases) == 0 {
									cardNote(locales.DatabaseNone())
									return
								}
								canDrop := eng == dbview.EnginePostgres || eng == dbview.EngineMySQL || eng == dbview.EngineMariaDB
								for i, db := range ov.Databases {
									item := db
									isCurrent := item.Name == ov.CurrentDatabase
									isSystem := item.Name == "postgres" || item.Name == "mysql" || item.Name == "information_schema" || item.Name == "performance_schema" || item.Name == "sys"
									rowBg := style.Hover(style.Background(pal.RowHover))
									if isCurrent {
										rowBg = style.Of(
											style.Background(pal.AccentSoft.Alpha(0.32)),
											style.Hover(style.Background(pal.AccentSoft.Alpha(0.55))),
										)
									}
									ui.Row().Key("ov-db-row:"+strconv.Itoa(i)).Group().Style(
										style.Gap(10), style.Padding(8, 14), style.MinHeight(44),
										style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
										rowBg, colorFade,
									).Children(func() {
										ui.ButtonBase().Key("ov-db:"+strconv.Itoa(i)).Label(item.Name).Style(
											style.Direction(style.Horizontal), style.Gap(10), style.Grow(1), style.MinWidth(0),
											style.Align(style.Center),
										).OnClick(func() {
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
												a.NotifyDB()
											} else {
												a.switchActiveDatabase(item.Name)
											}
										}).Children(func() {
											ui.Icon(Icon("database")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
											ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
												ui.Text(item.Name).Style(style.Font(FontMono), style.FontSize(12.5), style.FontWeight(500), style.SingleLine(true))
												if item.SizeBytes > 0 || item.Encoding != "" {
													var parts []string
													if item.SizeBytes > 0 {
														parts = append(parts, formatBytes(item.SizeBytes))
													}
													if item.Encoding != "" {
														parts = append(parts, item.Encoding)
													}
													ui.Text(strings.Join(parts, " · ")).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
												}
											})
											if isCurrent {
												chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.DbOverviewActiveDB())
											} else {
												ui.Icon(Icon("chevron-right")).Style(
													style.Width(14), style.Height(14), style.NoShrink(true),
													style.TextColor(pal.TextFaint),
													style.GroupHover(style.TextColor(Accent)),
													colorFade,
												)
											}
										})
										if canDrop {
											if !isSystem {
												hoverDangerIconButton("trash-2", locales.DbOverviewDropDB(), func() {
													a.openDropDBDialog(item.Name)
												})
											} else {
												ui.Box().Style(style.Width(24), style.Height(24), style.NoShrink(true))
											}
										}
									})
								}
							})
						})
					})
				}, func() {
					// Right column: Connection details card
					listCard(locales.DbOverviewConnectionCard(), eng.DisplayName(), func() {
						dsn := dbview.FormatDSN(s.profile)
						addr := profileEndpointLabel(s.profile)
						if eng == dbview.EngineSQLite {
							addr = tilde(s.profile.File, a.Home)
						}
						listRow(locales.PortsColAddress(), false, addr, nil)
						if s.profile.User != "" {
							listRow(locales.DbConnUserLabel(), false, s.profile.User, nil)
						}
						if s.profile.TLSMode != "" {
							listRow(locales.DbConnTLSLabel(), false, s.profile.TLSMode, nil)
						}
						if s.profile.SSHEnabled {
							sshTarget := s.profile.SSHHost
							if s.profile.SSHUser != "" {
								sshTarget = s.profile.SSHUser + "@" + sshTarget
							}
							listRow(locales.DbBadgeSSH(), false, sshTarget, nil)
						}
						roVal := locales.StateOff()
						if s.readOnly {
							roVal = locales.StateOn()
						}
						listRow(locales.DbSessionReadOnly(), false, roVal, func() {
							toggleAction("ov-ro-toggle", func() bool {
								a.readDB()
								return s.readOnly
							}, func(next bool) {
								s.readOnly = next
								if a.SetDBReadOnly != nil && s.sessionID != 0 {
									a.SetDBReadOnly(s.sessionID, s.readOnly)
								}
								a.NotifyDB()
							}).Label(locales.DbSessionReadOnly())
						})
						ui.Row().Style(style.Gap(8), style.Padding(10, 14), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
							if dsn != "" {
								ui.Button(locales.McpCopyURL()).Key("ov-copy-dsn").Style(style.Height(28), style.Grow(1), style.MinWidth(0)).
									Tooltip(locales.DatabaseCopyURL()).OnClick(func() {
									c.WriteClipboard(dsn)
									c.Toast(locales.DatabaseURLCopied())
								})
							}
							if s.profile.ID != "" {
								ui.Button(locales.DbOverviewEditProfile()).Key("ov-edit-profile").Style(style.Height(28), style.NoShrink(true)).OnClick(func() {
									a.openConnDialog(s.profile, true)
								})
							}
							if eng == dbview.EngineRedis {
								ui.Button(locales.DbRedisFlushDB()).Key("ov-flush-redis").Style(style.Height(28), style.NoShrink(true)).OnClick(func() {
									a.proposeRedisFlush()
								})
							}
						})
					})
				})

				// Active connections / queries table
				if eng != dbview.EngineSQLite {
					listCard(locales.DbOverviewActiveQueries(), strconv.Itoa(len(ov.Connections)), func() {
						if len(ov.Connections) == 0 {
							cardNote(locales.DbOverviewNoQueries())
							return
						}
						for i, q := range ov.Connections {
							ui.Row().Key("ov-q:"+strconv.Itoa(i)).Style(style.Gap(12), style.Padding(8, 14), style.MinHeight(40), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
								ui.Text(q.PID).Style(style.Width(70), style.NoShrink(true), style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
								ui.Text(cmp.Or(q.User, "—")).Style(style.Width(100), style.NoShrink(true), style.Font(FontMono), style.FontSize(11.5), style.SingleLine(true))
								ui.Text(cmp.Or(q.Database, "—")).Style(style.Width(100), style.NoShrink(true), style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.MonoText), style.SingleLine(true))
								ui.Text(cmp.Or(q.State, "—")).Style(style.Width(90), style.NoShrink(true), style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
								ui.Text(cmp.Or(q.Query, "—")).Style(style.Grow(1), style.MinWidth(0), style.Font(FontMono), style.FontSize(11), style.TextColor(pal.MonoText), style.SingleLine(true))
							})
						}
					})
				}
			})
		})
	})
}

func (a *App) dbKPICard(label, value, sub string) {
	ui.Column().Style(style.Grow(1), style.MinWidth(150), style.Padding(12, 14), style.Gap(3), style.Radius(12), style.Background(style.Palette.
		Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		ui.Text(label).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
		ui.Text(value).Style(style.Font(FontMono), style.FontSize(15), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
		if sub != "" {
			ui.Text(sub).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
		}
	})
}
