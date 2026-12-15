package ui

import (
	"cmp"
	"net"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/catalog"
	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/issues"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type dbPingState struct {
	pending bool
	ok      bool
	latency time.Duration
	err     string
}

type sqliteEntry struct {
	projectDir string
	file       projects.SQLiteFile
}

func (a *App) collectSQLiteFiles() ([]sqliteEntry, int64) {
	var out []sqliteEntry
	var total int64
	for _, pr := range a.Projects {
		for _, f := range pr.SQLiteFiles {
			out = append(out, sqliteEntry{projectDir: pr.Dir, file: f})
			total += f.Size
		}
	}
	return out, total
}

func (a *App) databases(p page) {
	tabSig := boundSignal(func() int {
		a.readDB()
		return a.databaseTab
	}, func(v int) {
		a.databaseTab = v
		a.NotifyDB()
	})
	filterSig := boundSignal(func() string {
		a.readDB()
		return a.databaseFilter
	}, func(v string) {
		a.databaseFilter = v
		a.NotifyDB()
	})

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.headerWith(p.title(), locales.DatabaseSubtitle(), headerExtras{
			after: func() {
				a.refreshScanButton("databases-refresh")
				plusActionButton(locales.DbNewConnection(), controlHeight).Key("db-new-conn").Style(s.NoShrink(true)).OnClick(func() {
					a.openConnDialog(store.DatabaseProfile{}, false)
				})
				a.databaseInstallMenu()
			},
			help: func() {
				helpSection(p.title(), "", true, func() {
					helpRow(locales.DatabaseServers(), locales.DatabaseReadOnly(), true)
				})
			},
		})
		ui.Show(func() bool {
			a.readSnap()
			st, ok := a.Snapshot.Tool("databases")
			return !ok || st.Databases == nil
		}, func() {
			a.toolEmpty("databases", p.title())
		}, func() {
			a.canvasScroll("databases-scroll", func() {
				ui.Column().Style(s.Gap(18), s.Padding(22, 28, 24, 28)).Children(func() {
					ui.Dynamic(func() {
						a.readSnap()
						a.readDB()
						a.readDocker()
						a.readOps()
						st, ok := a.Snapshot.Tool("databases")
						if !ok || st.Databases == nil {
							return
						}
						d := st.Databases
						servers := inventory.DatabaseServers(a.Snapshot)
						var conflicts []issues.Issue
						for _, is := range a.issues() {
							if is.Kind == issues.DatabasePortConflict {
								conflicts = append(conflicts, is)
							}
						}
						for _, is := range conflicts {
							title, explain := issueText(is, a.Home)
							var action func()
							dirKey := ""
							if len(is.Dirs) > 0 {
								dirKey = is.Dirs[0]
							}
							if plan, ok := a.conflictPlan(is, servers); ok {
								action = func() {
									ui.Button(locales.ServiceStop()).Key("stop:" + is.Project + dirKey).Style(s.NoShrink(true)).OnClick(func() { a.RunDirect(plan, nil) })
								}
							} else if ct, ok := a.conflictContainer(is, servers); ok {
								target, hasTarget := a.selectedDockerTarget()
								canStop := hasTarget && docker.ContainerID(ct.ID) && a.BuildPlan != nil && !a.op.running() && !a.databaseBusy
								canOpen := a.canOpenDockerContainer()
								if canStop || canOpen {
									action = func() {
										ui.Row().Style(s.Gap(6), s.NoShrink(true), s.Align(s.Center)).Children(func() {
											if canStop {
												ui.Button(locales.DatabaseStopContainer()).Key("stop-container:" + is.Project + dirKey).Style(s.NoShrink(true)).OnClick(func() {
													item := docker.Container{ID: ct.ID, Name: ct.Name}
													item.State.Status = "running"
													a.planDockerDatabase(target, item, ops.DockerStop)
												})
											}
											if canOpen {
												ui.Button(locales.OpenInDocker()).Key("open-docker:" + is.Project + dirKey).Style(s.NoShrink(true)).OnClick(func() {
													a.openDockerContainer(ct.ID, ct.Name)
												})
											}
										})
									}
								}
							}
							warningWith(title+". "+explain, action)
						}
						if a.databaseErr != "" {
							warningRow(a.databaseErr)
						}
						if len(d.Warnings) > 0 {
							warningRow(locales.DatabaseProbeFailed(strings.Join(d.Warnings, ", ")))
						}
						if dockerSt, ok := a.Snapshot.Tool("docker"); ok && dockerSt.Docker != nil && dockerSt.Docker.DatabaseErr {
							warningRow(locales.DatabaseContainersFailed())
						}
					})

					ui.Row().Style(
						s.Gap(12), s.Align(s.Center),
						s.Dynamic(func() s.Attr {
							if narrow() {
								return s.Wrap(true)
							}
							return s.Of()
						}),
					).Children(func() {
						ui.Dynamic(func() {
							a.readSnap()
							a.readDocker()
							servers := inventory.DatabaseServers(a.Snapshot)
							servicesCount, containersCount, projectsCount := 0, 0, 0
							for _, db := range servers {
								if db.Source == "docker" {
									containersCount++
								} else if db.Service != "" {
									servicesCount++
								}
							}
							for _, pr := range a.Projects {
								projectsCount += len(pr.Databases)
							}
							segments("database-tabs", tabSig, []segment{
								{locales.TabAll(), strconv.Itoa(len(servers))},
								{locales.DatabaseServices(), strconv.Itoa(servicesCount)},
								{locales.ProjectsTitle(), strconv.Itoa(projectsCount)},
								{locales.DatabaseContainers(), strconv.Itoa(containersCount)},
							})
						})
						ui.Box().Style(s.Grow(1))
						ui.SearchField(filterSig).Placeholder(locales.DatabaseFilter()).Key("database-filter").Ref(&a.filterField).Style(s.Height(controlHeight), s.Width(200))
					})

					ui.Dynamic(func() {
						a.readSnap()
						a.readDB()
						a.readDocker()
						a.readKube()
						a.readOps()
						a.readGeneral()
						_ = tabSig.Get()
						_ = filterSig.Get()
						st, ok := a.Snapshot.Tool("databases")
						if !ok || st.Databases == nil {
							return
						}
						d := st.Databases
						servers := inventory.DatabaseServers(a.Snapshot)
						sqliteFiles, sqliteBytes := a.collectSQLiteFiles()
						kubeProfiles := a.activeKubeDBProfiles()

						if a.databaseTab == 0 && (len(a.DatabaseProfiles) > 0 || len(kubeProfiles) > 0) {
							a.databaseConnectionsCard(kubeProfiles)
						}
						if a.databaseTab == 2 {
							a.databaseProjects(true)
						} else {
							a.databaseTable(servers, d.Clients, d.Listeners)
						}
						columns(12, func() {
							if a.databaseTab != 2 {
								a.databaseProjects(false)
							}
							if len(sqliteFiles) > 0 {
								a.databaseSQLiteCard(sqliteFiles, sqliteBytes)
							}
							listCard(locales.DatabaseListeners(), locales.DatabaseObserved(), func() {
								shown := 0
								for _, l := range d.Listeners {
									if !slices.Contains([]string{"5432", "3306", "6379", "27017", "1433"}, l.Port) && !databaseProjectPort(a, l.Port) {
										continue
									}
									shown++
									listRow(l.Address+":"+l.Port, true, l.Process, func() {
										ui.Text(l.PID).Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(pal.TextFaint))
									})
								}
								if shown == 0 {
									cardNote(locales.DatabaseNoListeners())
								}
							})
						}, func() {
							if a.databaseTab == 0 {
								a.databaseDevServicesCard()
							}
							listCard(locales.DatabaseClients(), "", func() {
								for i, client := range d.Clients {
									cl := client
									ui.Row().Key("client-"+strconv.Itoa(i)).Style(s.Gap(10), s.Padding(9, 14), s.MinHeight(46), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
										entityTile(databaseKindIconKey(databaseClientKind(cl.Tool), cl.Tool), 26)
										ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
											clipped(cl.Tool+" "+cl.Version).Style(s.FontSize(12.5), s.FontWeight(500))
											clippedTip(tilde(cl.Path, a.Home), FontMono, 10.5, 0).Style(s.TextColor(pal.TextFaint))
										})
										if a.OpenDBClient != nil && cl.Path != "" {
											iconButton("terminal", locales.DatabaseOpenClient(cl.Tool)).OnClick(func() {
												a.launchDBClient([]string{cl.Path})
											})
										}
									})
								}
								if len(d.Clients) == 0 {
									cardNote(locales.DatabaseNoClients())
								}
							})
							listCard(locales.DatabaseAutostart(), "", func() {
								shown := 0
								for _, db := range servers {
									if db.Service == "" || db.Source == "docker" {
										continue
									}
									shown++
									text, _ := databaseStatus(db.Status)
									curDB := db
									listRow(curDB.Service, false, text, func() { a.autostartSwitch(curDB) })
								}
								if shown == 0 {
									cardNote(locales.DatabaseNoServices())
								}
							})
						})
					})
				})
			})
		})
	})
}

func databaseStatus(status string) (string, s.Color) {
	switch status {
	case "running":
		return locales.DatabaseRunning(), s.Palette.Success
	case "stopped":
		return locales.DatabaseStopped(), pal.TextFaint
	case "error":
		return locales.DatabaseError(), s.Palette.Warning
	default:
		return locales.DatabaseUnknown(), pal.TextFaint
	}
}

func (a *App) launchDBClient(argv []string) {
	if a.OpenDBClient == nil || len(argv) == 0 {
		return
	}
	a.databaseErr = ""
	a.NotifyDB()
	a.OpenDBClient(argv, func(err error) {
		if err != nil {
			a.databaseErr = err.Error()
			a.NotifyDB()
		}
	})
}

func (a *App) dockerDatabaseAction(db inventory.Database) (ops.DockerAction, docker.Target, docker.Container, bool) {
	if db.Source != "docker" || !docker.ContainerID(db.ContainerID) || a.BuildPlan == nil || a.op.running() || a.databaseBusy {
		return "", docker.Target{}, docker.Container{}, false
	}
	target, ok := a.selectedDockerTarget()
	if !ok {
		return "", docker.Target{}, docker.Container{}, false
	}
	ct := docker.Container{ID: db.ContainerID, Name: db.Name}
	switch db.Status {
	case "running":
		ct.State.Status = "running"
		return ops.DockerStop, target, ct, true
	case "stopped":
		ct.State.Status = "exited"
		return ops.DockerStart, target, ct, true
	default:
		return "", docker.Target{}, docker.Container{}, false
	}
}

func (a *App) planDockerDatabase(target docker.Target, ct docker.Container, action ops.DockerAction) {
	if a.BuildPlan == nil || a.op.running() || a.databaseBusy {
		return
	}
	a.databaseBusy = true
	a.databaseErr = ""
	a.NotifyDB()
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.PlanDockerContainers(target, env, []docker.Container{ct}, action)
	}, func(p ops.Plan, err error) {
		a.databaseBusy = false
		if err != nil {
			a.databaseErr = err.Error()
			a.NotifyDB()
			return
		}
		a.NotifyDB()
		if a.router.Path() != "/tools/databases" || a.op.running() {
			return
		}
		a.RunDirect(p, nil)
	})
}

func dbPingKey(db inventory.Database, port string) string {
	return strings.Join([]string{db.Source, db.Kind, db.Name, db.Service, db.ContainerID, port}, "|")
}

func formatPingLatency(d time.Duration) string {
	ms := int(d / time.Millisecond)
	if ms < 1 {
		return locales.DatabasePingSubMs()
	}
	return locales.DatabasePingLatency(ms)
}

func (a *App) pingDatabase(key, kind, port string) {
	if a.PingDatabase == nil || port == "" {
		return
	}
	if a.dbPings == nil {
		a.dbPings = map[string]dbPingState{}
	}
	a.dbPings[key] = dbPingState{pending: true}
	a.NotifyDB()
	a.PingDatabase(kind, "127.0.0.1", port, func(lat time.Duration, err error) {
		if a.dbPings == nil {
			a.dbPings = map[string]dbPingState{}
		}
		if err != nil {
			a.dbPings[key] = dbPingState{err: err.Error()}
			a.NotifyDB()
			return
		}
		a.dbPings[key] = dbPingState{ok: true, latency: lat}
		a.NotifyDB()
	})
}

func (a *App) databaseTable(servers []inventory.Database, clients []inventory.Installation, listeners []inventory.DatabaseListener) {
	c := ui.Current()
	user := filepath.Base(a.Home)
	isNarrow := narrow()
	hasMenu := false
	hasCopy := false
	hasPing := false
	hasPower := false
	hasSize := false
	hasProject := false
	maxExtra := 0
	for _, db := range servers {
		port := databasePort(db, listeners)
		url, _ := databaseURL(db, user, port)
		_, canService := a.servicePlan(db)
		_, canRestart := a.restartServicePlan(db)
		_, _, _, canDockerPower := a.dockerDatabaseAction(db)
		canDockerOpen := db.Source == "docker" && a.canOpenDockerContainer() && (db.ContainerID != "" || db.Name != "")
		client, hasClient := databaseClientFor(db, clients)
		hasClientCmd := hasClient && a.OpenDBClient != nil && db.Status == "running" && len(databaseClientCommand(db, client, port, user)) > 0
		canView := a.OpenDatabaseSession != nil && db.Status == "running" && dbview.NormalizeEngine(db.Kind) != "" && port != ""
		extra := 0
		if canView {
			extra++
		}
		if hasClientCmd {
			extra++
		}
		if canDockerOpen {
			extra++
		}
		if extra > maxExtra {
			maxExtra = extra
		}
		if url != "" {
			hasCopy = true
		}
		if a.PingDatabase != nil && db.Status == "running" && port != "" {
			hasPing = true
		}
		if canService || canDockerPower {
			hasPower = true
		}
		if canView || canService || canRestart || canDockerPower || canDockerOpen || hasClientCmd || url != "" || db.Path != "" || db.DataDir != "" {
			hasMenu = true
		}
		if db.DataSize > 0 {
			hasSize = true
		}
		if db.Project != "" {
			hasProject = true
		}
	}
	constSlots := 0
	for _, on := range []bool{hasCopy, hasPing, hasPower, hasMenu} {
		if on {
			constSlots++
		}
	}
	totalSlots := maxExtra + constSlots
	var actionsW float32
	if totalSlots > 0 {
		actionsW = float32(totalSlots)*rowControlHeight + float32(totalSlots-1)*2
	}
	serverW, statusW, sourceW, projectW, sizeW := float32(228), float32(118), float32(64), float32(112), float32(72)
	if isNarrow {
		serverW, statusW, sourceW, projectW, sizeW = 168, 104, 54, 92, 62
	}
	ui.Column().Style(s.Radius(12), s.Overflow(s.Clip), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Divider)).Children(func() {
		ui.Row().Style(s.Gap(12), s.Padding(9, 16), s.Align(s.Center)).Children(func() {
			ui.Text(locales.DatabaseServer()).Style(s.Width(serverW), s.NoShrink(true), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.SingleLine(true))
			ui.Text(locales.KubeClusterStatus()).Style(s.Width(statusW), s.NoShrink(true), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.SingleLine(true))
			ui.Text(locales.ColumnSource()).Style(s.Width(sourceW), s.NoShrink(true), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.SingleLine(true))
			if hasProject {
				ui.Text(locales.ColumnProject()).Style(s.Width(projectW), s.NoShrink(true), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.SingleLine(true))
			}
			ui.Text(locales.PortsColAddress()).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.SingleLine(true))
			if hasSize {
				ui.Text(locales.PkgSize()).Style(s.Width(sizeW), s.NoShrink(true), s.TextAlign(s.End), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.SingleLine(true))
			}
			if actionsW > 0 {
				ui.Box().Style(s.Width(actionsW), s.NoShrink(true))
			}
		})
		shown := 0
		filter := strings.ToLower(strings.TrimSpace(a.databaseFilter))
		for i, dbItem := range servers {
			db := dbItem
			if a.databaseTab == 1 && (db.Service == "" || db.Source == "docker") || a.databaseTab == 3 && db.Source != "docker" {
				continue
			}
			if filter != "" && !strings.Contains(strings.ToLower(strings.Join([]string{
				db.Name, db.Kind, db.Source, db.Version, db.Service, db.Status,
				db.Project, filepath.Base(db.Project), db.Path, db.DataDir, strings.Join(db.Ports, " "),
			}, " ")), filter) {
				continue
			}
			shown++
			port := databasePort(db, listeners)
			url, password := databaseURL(db, user, port)
			client, hasClient := databaseClientFor(db, clients)
			var clientCmd []string
			if hasClient && a.OpenDBClient != nil && db.Status == "running" {
				clientCmd = databaseClientCommand(db, client, port, user)
			}
			pingKey := dbPingKey(db, port)
			pingState := a.dbPings[pingKey]
			plan, canService := a.servicePlan(db)
			restartPlan, canRestart := a.restartServicePlan(db)
			dockerAction, dockerTarget, dockerCt, canDockerPower := a.dockerDatabaseAction(db)
			canDockerOpen := db.Source == "docker" && a.canOpenDockerContainer() && (db.ContainerID != "" || db.Name != "")
			canPing := a.PingDatabase != nil && db.Status == "running" && port != ""
			canView := a.OpenDatabaseSession != nil && db.Status == "running" && dbview.NormalizeEngine(db.Kind) != "" && port != ""
			title, subtitle := db.Name+" "+db.Version, db.Service
			if db.Source == "docker" {
				title, subtitle = db.Version, db.Name
			}
			childClicked := false
			var row ui.Element
			if canView {
				row = ui.ButtonBase().Key(strconv.Itoa(i)).Style(
					s.Direction(s.Horizontal), s.Gap(12), s.Padding(10, 16), s.MinHeight(52), s.Align(s.Center),
					s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0),
					s.Hover(s.Background(pal.RowHover)), colorFade,
				).Label(title).OnClick(func() {
					if childClicked {
						childClicked = false
						return
					}
					a.openDetectedDatabase(db, listeners)
				})
			} else {
				row = ui.Row().Key(strconv.Itoa(i)).Style(s.Gap(12), s.Padding(10, 16), s.MinHeight(52), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0))
			}
			row.Children(func() {
				ui.Row().Style(s.Width(serverW), s.NoShrink(true), s.Gap(10), s.Align(s.Center)).Children(func() {
					entityTile(databaseKindIconKey(db.Kind, db.Name), 28)
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						rowSub := subtitle
						for _, cl := range clients {
							if db.Path == "" || filepath.Dir(cl.RealPath) != filepath.Dir(db.Path) && filepath.Dir(cl.Path) != filepath.Dir(db.Path) || databaseClientKind(cl.Tool) != db.Kind {
								continue
							}
							clNote := locales.DatabaseClient(cl.Tool + " " + cl.Version)
							if rowSub == "" {
								rowSub = clNote
							} else {
								rowSub += " · " + clNote
							}
							break
						}
						clippedTip(title, FontMono, 12, 500)
						if rowSub != "" {
							clippedTip(rowSub, "", 10.5, 0).Style(s.TextColor(pal.TextFaint))
						}
					})
				})
				ui.Row().Style(s.Width(statusW), s.NoShrink(true), s.Gap(5), s.Wrap(true), s.Align(s.Center)).Children(func() {
					text, dot := databaseStatus(db.Status)
					bg, ink := pal.Muted, pal.MonoText
					if db.Status == "running" {
						bg, ink = pal.SuccessSoft, pal.SuccessText
						if pingState.pending {
							text += " · " + locales.DatabasePingPending()
						} else if pingState.ok {
							text += " · " + formatPingLatency(pingState.latency)
						}
					}
					chip(dot, bg, ink, text)
					if db.Status == "running" && !pingState.pending && pingState.err != "" {
						chip(s.Palette.Danger, pal.DangerSoft, pal.DangerText, locales.DatabasePingFailed()).Tooltip(pingState.err)
					}
				})
				ui.Text(databaseSource(db.Source)).Style(s.Width(sourceW), s.NoShrink(true), s.FontSize(11), s.TextColor(pal.MonoText), s.SingleLine(true))
				if hasProject {
					ui.Row().Style(s.Width(projectW), s.NoShrink(true), s.Align(s.Center)).Children(func() {
						if db.Project != "" {
							a.databaseProjectChip(db.Project, func() { childClicked = true })
						} else {
							ui.Text("—").Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
						}
					})
				}
				ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(6), s.Align(s.Center)).Children(func() {
					address := cmp.Or(url, tilde(db.Path, a.Home))
					if db.Source == "docker" && address == "" {
						address = strings.Join(db.Ports, ", ")
					}
					if address == "" {
						address = "—"
					}
					if address == "—" {
						ui.Text("—").Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true), s.NoShrink(true))
					} else {
						clippedTip(address, FontMono, 11, 0).Style(s.TextColor(pal.MonoText), s.Shrink(1), s.MinWidth(0))
					}
					if password && url != "" {
						ui.Box().Style(s.Width(14), s.Height(14), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Tooltip(locales.DatabasePassword()).Children(func() {
							ui.Icon(Icon("key-round")).Style(s.Width(11), s.Height(11), s.TextColor(pal.TextFaint))
						})
					}
				})
				if hasSize {
					sizeText := "—"
					if db.DataSize > 0 {
						sizeText = formatBytes(db.DataSize)
					}
					sizeEl := ui.Text(sizeText).Style(s.Width(sizeW), s.NoShrink(true), s.TextAlign(s.End), s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
					if db.DataDir != "" {
						sizeEl.Tooltip(tilde(db.DataDir, a.Home))
					}
				}
				// Variable icons sit on the left; 4 constant slots (Copy DSN, Ping, Start/Stop, More) stay aligned on the right.
				ui.Row().Style(s.Width(actionsW), s.NoShrink(true), s.Gap(2), s.Align(s.Center), s.Justify(s.End)).Children(func() {
					if canView {
						viewBtn := iconButton("arrow-up-right", locales.DbOpenViewer())
						viewBtn.OnClick(func() {
							childClicked = true
							a.openDetectedDatabase(db, listeners)
						})
					}
					if len(clientCmd) > 0 {
						clientBtn := iconButton("terminal", locales.DatabaseOpenClient(client.Tool))
						clientBtn.OnClick(func() {
							childClicked = true
							a.launchDBClient(clientCmd)
						})
					}
					if canDockerOpen {
						dockerBtn := iconButton("container", locales.OpenInDocker())
						dockerBtn.OnClick(func() {
							childClicked = true
							a.openDockerContainer(db.ContainerID, db.Name)
						})
					}
					if hasCopy {
						if url != "" {
							copyBtn := iconButton("copy", locales.DatabaseCopyURL())
							copyBtn.OnClick(func() {
								childClicked = true
								c.WriteClipboard(url)
								c.Toast(locales.DatabaseURLCopied())
							})
						} else {
							disabledIconButton("copy", locales.DatabaseCopyURL())
						}
					}
					if hasPing {
						if canPing {
							btn := ui.ButtonBase().Key("db-ping").Style(
								s.Width(24), s.Height(24), s.NoShrink(true), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
								s.Hover(s.Background(pal.Muted)),
							).Label(locales.DatabasePing()).Tooltip(locales.DatabasePing()).
								Disabled(pingState.pending).OnClick(func() {
								childClicked = true
								a.pingDatabase(pingKey, db.Kind, port)
							})
							iconColor := s.Palette.TextMuted
							switch {
							case pingState.ok:
								iconColor = s.Palette.Success
							case pingState.err != "":
								iconColor = s.Palette.Danger
							}
							btn.Children(func() {
								ui.Icon(Icon("activity")).Style(s.Width(14), s.Height(14), s.TextColor(iconColor))
							})
						} else {
							disabledIconButton("activity", locales.DatabasePing())
						}
					}
					if hasPower {
						switch {
						case canService:
							icon, label := "play", locales.ServiceStart()
							if db.Status == "running" {
								icon, label = "square", locales.ServiceStop()
							}
							svcBtn := iconButton(icon, label)
							svcBtn.OnClick(func() {
								childClicked = true
								a.RunDirect(plan, nil)
							})
						case canDockerPower:
							icon, label := "play", locales.DatabaseStartContainer()
							if dockerAction == ops.DockerStop {
								icon, label = "square", locales.DatabaseStopContainer()
							}
							dckBtn := iconButton(icon, label)
							dckBtn.OnClick(func() {
								childClicked = true
								a.planDockerDatabase(dockerTarget, dockerCt, dockerAction)
							})
						default:
							disabledIconButton("play", locales.ServiceStart())
						}
					}
					rowHasMenu := canView || canService || canRestart || canDockerPower || canDockerOpen || len(clientCmd) > 0 || url != "" || db.Path != "" || db.DataDir != ""
					if hasMenu {
						if rowHasMenu {
							moreBtn := iconButton("ellipsis", locales.MoreActions())
							moreBtn.OnClick(func() {
								childClicked = true
							})
							rowMenu(moreBtn, func(menu *ui.Menu) {
								hasTop := false
								if canView {
									hasTop = true
									menu.Item(locales.DbOpenViewer()).Icon(menuIcon("arrow-up-right")).OnClick(func() {
										a.openDetectedDatabase(db, listeners)
									})
								}
								if len(clientCmd) > 0 {
									hasTop = true
									menu.Item(locales.DatabaseOpenClient(client.Tool)).Icon(menuIcon("terminal")).OnClick(func() {
										a.launchDBClient(clientCmd)
									})
								}
								if canDockerOpen {
									hasTop = true
									menu.Item(locales.OpenInDocker()).Icon(menuIcon("container")).OnClick(func() {
										a.openDockerContainer(db.ContainerID, db.Name)
									})
								}
								if url != "" {
									hasTop = true
									menu.Item(locales.DatabaseCopyURL()).Icon(menuIcon("copy")).OnClick(func() {
										c.WriteClipboard(url)
										c.Toast(locales.DatabaseURLCopied())
									})
								}
								if db.DataDir != "" {
									hasTop = true
									menu.Item(locales.DatabaseCopyDataDir()).Icon(menuIcon("copy")).OnClick(func() {
										c.WriteClipboard(db.DataDir)
										c.Toast(locales.PathCopied())
									})
									if a.Shell != nil {
										menu.Item(locales.DatabaseOpenDataDir()).Icon(menuIcon("folder-open")).OnClick(func() {
											a.Shell.ShowItemInFolder(db.DataDir)
										})
									}
								}
								if db.Path != "" {
									hasTop = true
									menu.Item(locales.CopyPath()).Icon(menuIcon("copy")).OnClick(func() {
										c.WriteClipboard(db.Path)
										c.Toast(locales.PathCopied())
									})
									if a.Shell != nil {
										menu.Item(showInFolder()).Icon(menuIcon("folder-open")).OnClick(func() {
											a.Shell.ShowItemInFolder(db.Path)
										})
									}
								}
								if canPing {
									hasTop = true
									menu.Item(locales.DatabasePing()).Icon(menuIcon("activity")).OnClick(func() {
										a.pingDatabase(pingKey, db.Kind, port)
									})
								}
								if canService || canRestart || canDockerPower {
									if hasTop {
										menu.Separator()
									}
									if canService {
										label, ic := locales.ServiceStart(), "play"
										if db.Status == "running" {
											label, ic = locales.ServiceStop(), "square"
										}
										menu.Item(label).Icon(menuIcon(ic)).OnClick(func() {
											a.RunDirect(plan, nil)
										})
									}
									if canRestart {
										menu.Item(locales.ServiceRestart()).Icon(menuIcon("refresh-cw")).OnClick(func() {
											a.RunDirect(restartPlan, nil)
										})
									}
									if canDockerPower {
										label, ic := locales.DatabaseStartContainer(), "play"
										if dockerAction == ops.DockerStop {
											label, ic = locales.DatabaseStopContainer(), "square"
										}
										menu.Item(label).Icon(menuIcon(ic)).OnClick(func() {
											a.planDockerDatabase(dockerTarget, dockerCt, dockerAction)
										})
									}
								}
							})
						} else {
							disabledIconButton("ellipsis", locales.MoreActions())
						}
					}
				})
			})
		}
		if shown == 0 {
			cardNote(locales.DatabaseNone())
		}
	})
}

func (a *App) databaseSQLiteCard(files []sqliteEntry, totalBytes int64) {
	c := ui.Current()
	filter := strings.ToLower(strings.TrimSpace(a.databaseFilter))
	var visible []sqliteEntry
	for _, entry := range files {
		if filter != "" {
			hay := strings.ToLower(filepath.Base(entry.file.Path) + " " + entry.file.RelPath + " " + filepath.Base(entry.projectDir))
			if !strings.Contains(hay, filter) {
				continue
			}
		}
		visible = append(visible, entry)
	}
	if len(visible) == 0 && filter != "" {
		return
	}
	meta := strconv.Itoa(len(files)) + " · " + formatBytes(totalBytes) + " · sqlite3"
	listCard(locales.DatabaseSQLiteInProjects(), meta, func() {
		for i, entryItem := range visible {
			entry := entryItem
			f := entry.file
			name := filepath.Base(f.Path)
			openable := a.OpenDatabaseSession != nil
			childClicked := false
			var row ui.Element
			if openable {
				row = ui.ButtonBase().Key("sqlite-"+strconv.Itoa(i)).Group().Style(
					s.Direction(s.Horizontal), s.Gap(10), s.Padding(9, 14), s.MinHeight(50), s.Align(s.Center),
					s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0),
					s.Hover(s.Background(pal.RowHover)), colorFade,
				).Label(name).OnClick(func() {
					if childClicked {
						childClicked = false
						return
					}
					a.openSQLiteDatabase(f.Path)
				})
			} else {
				row = ui.Row().Key("sqlite-"+strconv.Itoa(i)).Style(s.Gap(10), s.Padding(9, 14), s.MinHeight(50), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0))
			}
			row.Children(func() {
				entityTile("lucide/database", 28)
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					clippedTip(name, FontMono, 12, 500)
					clipped(tilde(f.Path, a.Home)).Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(pal.TextFaint)).Tooltip(f.Path)
				})
				a.databaseProjectChip(entry.projectDir, func() { childClicked = true })
				ui.Text(formatBytes(f.Size)).Style(s.Width(64), s.TextAlign(s.End), s.Font(FontMono), s.FontSize(11), s.TextColor(pal.MonoText), s.SingleLine(true), s.NoShrink(true))
				if openable {
					ui.Icon(Icon("chevron-right")).Style(
						s.Width(14), s.Height(14), s.NoShrink(true),
						s.TextColor(pal.TextFaint), s.GroupHover(s.TextColor(Accent)),
					)
					rowActionDivider()
				}
				ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					copyBtn := iconButton("copy", locales.CopyPath())
					copyBtn.OnClick(func() {
						childClicked = true
						c.WriteClipboard(f.Path)
						c.Toast(locales.PathCopied())
					})
					if a.Shell != nil {
						revBtn := iconButton("folder-open", showInFolder())
						revBtn.OnClick(func() {
							childClicked = true
							a.Shell.ShowItemInFolder(f.Path)
						})
					}
				})
			})
		}
	})
}

func (a *App) activeKubeDBProfiles() []store.DatabaseProfile {
	var out []store.DatabaseProfile
	for _, pf := range a.activeForwards() {
		if prof, ok := dbview.ProfileFromKubeForward(pf.target.Context, pf.target.Namespace, pf.target.Name, pf.target.Local, pf.target.Remote); ok {
			out = append(out, prof)
		}
	}
	return out
}

func (a *App) databaseConnectionsCard(kubeProfiles []store.DatabaseProfile) {
	c := ui.Current()
	filter := strings.ToLower(strings.TrimSpace(a.databaseFilter))
	total := len(a.DatabaseProfiles) + len(kubeProfiles)
	listCard(locales.DbSavedConnections(), strconv.Itoa(total), func() {
		shown := 0
		for i, prof := range a.DatabaseProfiles {
			if filter != "" {
				hay := strings.ToLower(strings.Join([]string{prof.Name, prof.Engine, prof.Host, prof.DBName, prof.File, prof.Env}, " "))
				if !strings.Contains(hay, filter) {
					continue
				}
			}
			shown++
			p := prof
			eng := dbview.NormalizeEngine(p.Engine)
			ro := dbview.EffectiveReadOnly(p)
			openable := a.OpenDatabaseSession != nil
			menu := func(m *ui.Menu) {
				if openable {
					m.Item(locales.DbOpenViewer()).Icon(menuIcon("arrow-up-right")).OnClick(func() {
						a.openDatabaseProfile(p, dbview.Credentials{})
					})
				}
				if dsn := dbview.FormatDSN(p); dsn != "" {
					m.Item(locales.DatabaseCopyURL()).Icon(menuIcon("copy")).OnClick(func() {
						c.WriteClipboard(dsn)
						c.Toast(locales.DatabaseURLCopied())
					})
				}
				m.Item(locales.DbEditConnection()).Icon(menuIcon("settings")).OnClick(func() {
					a.openConnDialog(p, true)
				})
				m.Separator()
				dangerItem(m.Item(locales.DbDeleteConnection()).Icon(menuIcon("trash-2"))).OnClick(func() {
					a.DatabaseProfiles = store.DeleteDatabaseProfile(a.DatabaseProfiles, p.ID)
					if p.RememberPassword && eng != dbview.EngineSQLite && a.DeleteDatabaseSecret != nil {
						a.DeleteDatabaseSecret(p.PasswordSecretKey())
						if p.SSHEnabled {
							a.DeleteDatabaseSecret(p.SSHPassphraseSecretKey())
						}
					}
					if a.OnSettings != nil {
						a.OnSettings()
					}
					a.NotifyDB()
				})
			}
			childClicked := false
			var row ui.Element
			if openable {
				row = ui.ButtonBase().Key("saved-conn-"+strconv.Itoa(i)).Group().Style(
					s.Direction(s.Horizontal), s.Gap(10), s.Padding(9, 16), s.MinHeight(50), s.Align(s.Center),
					s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0),
					s.Hover(s.Background(pal.RowHover)), colorFade,
				).Label(cmp.Or(p.Name, eng.DisplayName())).OnClick(func() {
					if childClicked {
						childClicked = false
						return
					}
					a.openDatabaseProfile(p, dbview.Credentials{})
				})
			} else {
				row = ui.Row().Key("saved-conn-"+strconv.Itoa(i)).Style(s.Gap(10), s.Padding(9, 16), s.MinHeight(50), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0))
			}
			contextMenu(row, menu)
			row.Children(func() {
				entityTile(databaseKindIconKey(eng.DisplayName(), p.Name), 28)
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
						clippedTip(cmp.Or(p.Name, eng.DisplayName()), "", 12.5, 600).Style(s.Shrink(1), s.MinWidth(0))
						a.dbEnvBadge(p.Env, ro)
						if p.SSHEnabled {
							chip(s.Color{}, pal.Muted, pal.MonoText, "SSH")
						}
						if p.TLSMode != "" && p.TLSMode != string(dbview.TLSOff) {
							chip(s.Color{}, pal.Muted, pal.MonoText, "TLS")
						}
					})
					endpoint := profileEndpointLabel(p)
					if p.DBName != "" && eng != dbview.EngineSQLite {
						endpoint += " / " + p.DBName
					}
					clippedTip(endpoint, FontMono, 11, 0).Style(s.TextColor(pal.TextFaint))
				})
				if openable {
					ui.Icon(Icon("chevron-right")).Style(
						s.Width(14), s.Height(14), s.NoShrink(true),
						s.TextColor(pal.TextFaint), s.GroupHover(s.TextColor(Accent)),
					)
					rowActionDivider()
				}
				moreBtn := iconButton("ellipsis", locales.MoreActions())
				moreBtn.OnClick(func() {
					childClicked = true
				})
				rowMenu(moreBtn, menu)
			})
		}
		for i, prof := range kubeProfiles {
			if filter != "" {
				hay := strings.ToLower(strings.Join([]string{prof.Name, prof.Engine, prof.KubeContext, strconv.Itoa(prof.Port)}, " "))
				if !strings.Contains(hay, filter) {
					continue
				}
			}
			shown++
			p := prof
			eng := dbview.NormalizeEngine(p.Engine)
			openable := a.OpenDatabaseSession != nil
			var row ui.Element
			if openable {
				row = ui.ButtonBase().Key("kube-conn-"+strconv.Itoa(i)).Group().Style(
					s.Direction(s.Horizontal), s.Gap(10), s.Padding(9, 16), s.MinHeight(50), s.Align(s.Center),
					s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0),
					s.Hover(s.Background(pal.RowHover)), colorFade,
				).Label(p.Name).OnClick(func() {
					a.openDatabaseProfile(p, dbview.Credentials{})
				})
			} else {
				row = ui.Row().Key("kube-conn-"+strconv.Itoa(i)).Style(s.Gap(10), s.Padding(9, 16), s.MinHeight(50), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0))
			}
			row.Children(func() {
				entityTile(databaseKindIconKey(eng.DisplayName(), p.Name), 28)
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
						clippedTip(p.Name, "", 12.5, 600).Style(s.Shrink(1), s.MinWidth(0))
						chip(s.Color{}, pal.AccentSoft, pal.AccentInk, locales.DbKubeForwardTag())
					})
					clippedTip(profileEndpointLabel(p), FontMono, 11, 0).Style(s.TextColor(pal.TextFaint))
				})
				if openable {
					ui.Icon(Icon("chevron-right")).Style(
						s.Width(14), s.Height(14), s.NoShrink(true),
						s.TextColor(pal.TextFaint), s.GroupHover(s.TextColor(Accent)),
					)
				}
			})
		}
		if shown == 0 {
			cardNote(locales.NothingMatches())
		}
	})
}

func (a *App) databaseDevServicesCard() {
	c := ui.Current()
	services := inventory.ResolveDevServices(a.Snapshot)
	filter := strings.ToLower(strings.TrimSpace(a.databaseFilter))
	target, hasDocker := a.selectedDockerTarget()
	listCard(locales.DbDevServicesTitle(), locales.DbDevServicesMeta(), func() {
		shown := 0
		for _, svcItem := range services {
			svc := svcItem
			if filter != "" {
				hay := strings.ToLower(strings.Join([]string{svc.Name, svc.Description, svc.Status, svc.ServicePort, svc.WebUIPort}, " "))
				if !strings.Contains(hay, filter) {
					continue
				}
			}
			shown++
			spec, hasSpec := ops.FindDevServiceSpec(svc.ID)
			webURL := ops.DevServiceWebURL(svc)
			var subParts []string
			if tag := devServiceShortTag(svc.ID); tag != "" {
				subParts = append(subParts, tag)
			}
			if svc.ServicePort != "" {
				portInfo := ":" + svc.ServicePort
				if svc.WebUIPort != "" && svc.WebUIPort != svc.ServicePort {
					portInfo += " · UI :" + svc.WebUIPort
				}
				subParts = append(subParts, portInfo)
			}
			ui.Row().Key("devsvc-"+svc.ID).Style(s.Gap(10), s.Padding(9, 14), s.MinHeight(48), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				entityTile(devServiceIconKey(svc.ID), 26)
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
						clippedTip(svc.Name, "", 12.5, 500).Style(s.Shrink(1), s.MinWidth(0))
						switch svc.Status {
						case "running":
							chip(s.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.DatabaseRunning())
						case "stopped":
							chip(pal.TextFaint, pal.Muted, pal.MonoText, locales.DatabaseStopped())
						default:
							chip(pal.TextFaint, pal.Muted, pal.TextFaint, locales.DbDevServiceNotInstalled())
						}
					})
					if len(subParts) > 0 {
						clippedTip(strings.Join(subParts, " · "), FontMono, 10.5, 0).Style(s.TextColor(pal.TextFaint))
					}
				})
				ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					if svc.Status == "running" && webURL != "" && a.Shell != nil {
						iconButton("external-link", locales.DbDevServiceWebUI()).OnClick(func() {
							_ = a.Shell.OpenPath(webURL)
						})
					}
					if hasSpec && spec.EnvSnippet != "" {
						iconButton("copy", locales.DbDevServiceCopyEnv()).OnClick(func() {
							c.WriteClipboard(spec.EnvSnippet)
							c.Toast(locales.DbDevServiceEnvCopied())
						})
					}
					if svc.Status != "running" && !a.op.running() && a.BuildPlan != nil {
						if svc.Status == "stopped" && svc.Source == "docker" && hasDocker && docker.ContainerID(svc.ContainerID) {
							iconButton("play", locales.DatabaseStartContainer()).OnClick(func() {
								ct := docker.Container{ID: svc.ContainerID, Name: svc.Name}
								ct.State.Status = "exited"
								a.planDockerDatabase(target, ct, ops.DockerStart)
							})
						} else if hasDocker {
							iconButton("play", locales.DbDevServiceStartDocker()).OnClick(func() {
								if plan, err := ops.StartDevServiceDockerPlan(target, svc.ID); err == nil {
									a.Propose(plan)
								}
							})
						} else if goos == "darwin" && hasSpec && spec.BrewFormula != "" {
							iconButton("download", locales.DbDevServiceInstallBrew()).OnClick(func() {
								if plan, err := ops.InstallDevServiceBrewPlan(svc.ID); err == nil {
									a.Propose(plan)
								}
							})
						}
					}
				})
			})
		}
		if shown == 0 {
			cardNote(locales.NothingMatches())
		}
	})
}

func devServiceShortTag(id string) string {
	switch id {
	case "mailpit":
		return "SMTP"
	case "minio":
		return "S3"
	case "meilisearch":
		return "Search"
	case "rabbitmq":
		return "AMQP"
	case "nats":
		return "Pub/Sub"
	default:
		return ""
	}
}

func devServiceIconKey(id string) string {
	switch id {
	case "mailpit":
		return "lucide/file-text"
	case "minio":
		return "lucide/hard-drive"
	case "meilisearch":
		return "lucide/search"
	case "rabbitmq":
		return "lucide/layers"
	case "nats":
		return "lucide/network"
	default:
		return "lucide/box"
	}
}

func (a *App) databaseProjectChip(dir string, onClick func()) {
	cleanDir := filepath.ToSlash(filepath.Clean(dir))
	label := filepath.Base(dir)
	var matched string
	for _, p := range a.Projects {
		if p.Dir != "" && within(cleanDir, filepath.ToSlash(filepath.Clean(p.Dir))) {
			matched = p.Dir
			label = filepath.Base(p.Dir)
			break
		}
	}
	if matched != "" {
		btn := ui.ButtonBase().Key("db-proj:"+matched).Style(
			s.MinWidth(0), s.Gap(4), s.Padding(2, 7), s.Radius(999), s.Align(s.Center),
			s.Background(pal.Subtle), s.Hover(s.Background(pal.Muted)),
		).Label(label).Tooltip(tilde(matched, a.Home)).OnClick(func() {
			if onClick != nil {
				onClick()
			}
			a.router.Push(projectPath(matched))
		})
		btn.Children(func() {
			ui.Icon(Icon("folder-git-2")).Style(s.Width(11), s.Height(11), s.TextColor(pal.AccentInk), s.NoShrink(true))
			ui.Text(label).Style(s.SingleLine(true), s.FontSize(11), s.TextColor(pal.AccentInk), s.MinWidth(0))
		})
		return
	}
	ui.Row().Style(s.MinWidth(0), s.Gap(4), s.Padding(2, 7), s.Radius(999), s.Align(s.Center), s.Background(pal.Muted)).
		Tooltip(tilde(dir, a.Home)).Children(func() {
		ui.Icon(Icon("folder-git-2")).Style(s.Width(11), s.Height(11), s.TextColor(pal.TextFaint), s.NoShrink(true))
		ui.Text(label).Style(s.SingleLine(true), s.FontSize(11), s.TextColor(pal.MonoText), s.MinWidth(0))
	})
}

func (a *App) databaseProjects(applyFilter bool) {
	servers := inventory.DatabaseServers(a.Snapshot)
	listCard(locales.DatabaseProjects(), "compose · .env", func() {
		filter := ""
		if applyFilter {
			filter = strings.ToLower(strings.TrimSpace(a.databaseFilter))
		}
		total, shown := 0, 0
		for _, p := range a.Projects {
			for idx, ref := range p.Databases {
				total++
				haystack := strings.ToLower(filepath.Base(p.Dir) + " " + ref.File + " " + ref.Kind + " " + ref.Service + " " + strings.Join(ref.Ports, " "))
				if filter != "" && !strings.Contains(haystack, filter) {
					continue
				}
				shown++
				dir := p.Dir
				title := cmp.Or(ref.Kind, ref.Service, filepath.Base(dir))
				if ref.Kind != "" && ref.Service != "" && !strings.EqualFold(ref.Kind, ref.Service) {
					title = ref.Kind + " · " + ref.Service
				}
				liveStatus, livePort, hasLive := databaseProjectStatus(servers, dir, ref)
				var subParts []string
				if ref.File != "" {
					subParts = append(subParts, ref.File)
				}
				ports := ref.Ports
				if len(ports) == 0 && livePort != "" {
					ports = []string{livePort}
				}
				if len(ports) > 0 {
					var fmtPorts []string
					for _, pt := range ports {
						if strings.HasPrefix(pt, ":") {
							fmtPorts = append(fmtPorts, pt)
						} else {
							fmtPorts = append(fmtPorts, ":"+pt)
						}
					}
					subParts = append(subParts, strings.Join(fmtPorts, ", "))
				}
				projName := filepath.Base(dir)
				subMeta := strings.Join(subParts, " · ")
				key := "db-proj:" + dir + ":" + ref.File + ":" + ref.Kind + ":" + strconv.Itoa(idx)
				btn := ui.ButtonBase().Key(key).Group().Style(
					s.Direction(s.Horizontal), s.Gap(10), s.MinHeight(50), s.Padding(9, 14), s.Align(s.Center),
					s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0),
					s.Hover(s.Background(pal.RowHover)), colorFade,
				).Label(locales.Details()).Tooltip(tilde(dir, a.Home)).
					OnClick(func() { a.router.Push(projectPath(dir)) })
				btn.Children(func() {
					entityTile(databaseKindIconKey(ref.Kind, ref.Service), 28)
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						clippedTip(title, "", 13, 600)
						ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
							ui.Row().Style(s.Gap(4), s.Padding(1, 5), s.Radius(4), s.Background(pal.Muted), s.Align(s.Center), s.NoShrink(true)).Children(func() {
								ui.Icon(Icon("folder-git-2")).Style(s.Width(10), s.Height(10), s.TextColor(pal.TextFaint), s.NoShrink(true))
								ui.Text(projName).Style(s.FontSize(11), s.TextColor(pal.MonoText), s.SingleLine(true))
							})
							if subMeta != "" {
								clippedTip(subMeta, FontMono, 11, 0).Style(s.TextColor(pal.TextFaint), s.Shrink(1), s.MinWidth(0))
							}
						})
					})
					if hasLive {
						text, dot := databaseStatus(liveStatus)
						bg, ink := pal.Muted, pal.MonoText
						if liveStatus == "running" {
							bg, ink = pal.SuccessSoft, pal.SuccessText
						}
						chip(dot, bg, ink, text)
					}
					ui.Icon(Icon("chevron-right")).Style(
						s.Width(14), s.Height(14), s.NoShrink(true),
						s.TextColor(pal.TextFaint), s.GroupHover(s.TextColor(s.Palette.Text)),
					)
				})
			}
		}
		if shown == 0 {
			if total > 0 && filter != "" {
				cardNote(locales.NothingMatches())
			} else {
				cardNote(locales.DatabaseNoProjects())
			}
		}
	})
}

func databaseProjectPort(a *App, port string) bool {
	for _, p := range a.Projects {
		for _, ref := range p.Databases {
			if slices.Contains(ref.Ports, port) {
				return true
			}
		}
	}
	return false
}

// databaseSource names a server's source: its manager, or the kind of
// place for one no manager keeps.
func databaseSource(source string) string {
	switch source {
	case "":
		return "—"
	case "installer":
		return locales.SourceInstaller()
	case "system":
		return locales.SourceSystem()
	}
	return source
}

func databaseClientKind(command string) string {
	switch command {
	case "psql":
		return "PostgreSQL"
	case "mysql":
		return "MySQL"
	case "mariadb":
		return "MariaDB"
	case "redis-cli":
		return "Redis"
	case "mongosh":
		return "MongoDB"
	case "sqlcmd":
		return "SQL Server"
	}
	return ""
}

func databaseDefaultPort(kind string) string {
	switch kind {
	case "PostgreSQL":
		return "5432"
	case "MySQL", "MariaDB":
		return "3306"
	case "Redis":
		return "6379"
	case "MongoDB":
		return "27017"
	case "SQL Server":
		return "1433"
	}
	return ""
}

// databasePort resolves the real observed TCP port for db when available,
// falling back to the kind's default port for local servers. Docker containers
// without a published host port return "".
func databasePort(db inventory.Database, listeners []inventory.DatabaseListener) string {
	if len(db.Ports) > 0 {
		return db.Ports[0]
	}
	if db.Source == "docker" {
		return ""
	}
	if db.Status == "stopped" {
		return databaseDefaultPort(db.Kind)
	}
	if db.Path != "" {
		clean := filepath.Clean(db.Path)
		for _, l := range listeners {
			if l.Path != "" && l.Port != "" && filepath.Clean(l.Path) == clean {
				return l.Port
			}
		}
	}
	var ports []string
	for _, l := range listeners {
		if l.Port == "" || l.Process == "" {
			continue
		}
		procKind := serverProcesses[strings.TrimSuffix(l.Process, ".exe")]
		same := procKind == db.Kind ||
			(db.Kind == "MySQL" && procKind == "MariaDB") ||
			(db.Kind == "MariaDB" && procKind == "MySQL")
		if same && !slices.Contains(ports, l.Port) {
			ports = append(ports, l.Port)
		}
	}
	if len(ports) == 1 {
		return ports[0]
	}
	return databaseDefaultPort(db.Kind)
}

func databaseClientFor(db inventory.Database, clients []inventory.Installation) (inventory.Installation, bool) {
	if db.Path != "" {
		dir := filepath.Dir(db.Path)
		for _, cl := range clients {
			if cl.Path == "" || databaseClientKind(cl.Tool) != db.Kind {
				continue
			}
			if filepath.Dir(cl.RealPath) == dir || filepath.Dir(cl.Path) == dir {
				return cl, true
			}
		}
	}
	for _, cl := range clients {
		if cl.Path != "" && databaseClientKind(cl.Tool) == db.Kind {
			return cl, true
		}
	}
	if db.Kind == "MariaDB" || db.Kind == "MySQL" {
		for _, cl := range clients {
			if cl.Path != "" && (cl.Tool == "mysql" || cl.Tool == "mariadb") {
				return cl, true
			}
		}
	}
	return inventory.Installation{}, false
}

func databaseClientCommand(db inventory.Database, client inventory.Installation, port, user string) []string {
	if client.Path == "" || port == "" {
		return nil
	}
	url, password := databaseURL(db, user, port)
	switch client.Tool {
	case "psql":
		if url == "" {
			return nil
		}
		return []string{client.Path, url}
	case "mysql", "mariadb":
		args := []string{client.Path, "-h", "127.0.0.1", "-P", port, "-u", "root"}
		if password {
			args = append(args, "-p")
		}
		return args
	case "redis-cli":
		return []string{client.Path, "-h", "127.0.0.1", "-p", port}
	case "mongosh":
		if url == "" {
			return nil
		}
		return []string{client.Path, url}
	case "sqlcmd":
		return []string{client.Path, "-S", "localhost," + port, "-U", "sa"}
	}
	return nil
}

// servicePlan is the plan that starts db's service when it is stopped
// and stops it when it runs; ok is false for a status not known, or a
// server without a service Hearth changes.
func (a *App) servicePlan(db inventory.Database) (ops.Plan, bool) {
	switch db.Status {
	case "running":
		return ops.ServicePlan(ops.ServiceStop, db, a.detect("databases"))
	case "stopped", "error":
		return ops.ServicePlan(ops.ServiceStart, db, a.detect("databases"))
	}
	return ops.Plan{}, false
}

func (a *App) restartServicePlan(db inventory.Database) (ops.Plan, bool) {
	if db.Status != "running" {
		return ops.Plan{}, false
	}
	return ops.ServicePlan(ops.ServiceRestart, db, a.detect("databases"))
}

// conflictPlan is the plan that stops the service holding is's port: the
// one running service of the kind the project asks for there, when no
// container publishes the port.
func (a *App) conflictPlan(is issues.Issue, servers []inventory.Database) (ops.Plan, bool) {
	if len(is.Dirs) == 0 {
		return ops.Plan{}, false
	}
	port := is.Dirs[0]
	if _, hasContainer := a.portContainer(port); hasContainer {
		return ops.Plan{}, false
	}
	var listeners []inventory.DatabaseListener
	if a.Snapshot != nil {
		if st, ok := a.Snapshot.Tool("databases"); ok && st.Databases != nil {
			listeners = st.Databases.Listeners
		}
	}
	kind := ""
	for _, p := range a.Projects {
		if p.Dir != is.Project {
			continue
		}
		for _, ref := range p.Databases {
			if slices.Contains(ref.Ports, port) {
				kind = ref.Kind
			}
		}
	}
	var holder []inventory.Database
	for _, db := range servers {
		if db.Source == "docker" && db.Status == "running" && slices.Contains(db.Ports, port) {
			return ops.Plan{}, false
		}
		if db.Service != "" && db.Source != "docker" && db.Status == "running" && db.Kind == kind {
			if len(listeners) > 0 && databasePort(db, listeners) != port {
				continue
			}
			holder = append(holder, db)
		}
	}
	if kind == "" || len(holder) != 1 {
		return ops.Plan{}, false
	}
	return ops.ServicePlan(ops.ServiceStop, holder[0], a.detect("databases"))
}

// conflictContainer finds a running Docker container publishing the conflicting
// port, checking database containers and all port-publishing containers.
func (a *App) conflictContainer(is issues.Issue, servers []inventory.Database) (inventory.DockerPortContainer, bool) {
	if len(is.Dirs) == 0 {
		return inventory.DockerPortContainer{}, false
	}
	port := is.Dirs[0]
	for _, db := range servers {
		if db.Source == "docker" && db.Status == "running" && slices.Contains(db.Ports, port) {
			return inventory.DockerPortContainer{
				ID:     db.ContainerID,
				Name:   db.Name,
				Image:  db.Version,
				Status: db.Status,
				Ports:  db.Ports,
			}, true
		}
	}
	return a.portContainer(port)
}

// databaseServer is the first server of kind the system or a package
// manager keeps, not a container's; false when there is none.
func (a *App) databaseServer(kind string) (inventory.Database, bool) {
	for _, db := range inventory.DatabaseServers(a.Snapshot) {
		if db.Kind == kind && db.Source != "docker" {
			return db, true
		}
	}
	return inventory.Database{}, false
}

// databaseInstallMenu is the header's button whose menu installs the
// catalog's database servers that install here: those there show their
// version, one that clashes with a server there says so, and engines
// with multiple catalog versions offer a version submenu.
func (a *App) databaseInstallMenu() {
	ui.Show(func() bool {
		a.readSnap()
		in := a.setupHere()
		return a.BuildPlan != nil && len(a.setupOffers(in, catalog.Database)) > 0
	}, func() {
		trigger := ui.PrimaryButton(locales.DatabaseInstall()).Key("database-install").Style(s.Height(controlHeight), s.NoShrink(true))
		rowMenu(trigger, func(m *ui.Menu) {
			in := a.setupHere()
			offers := a.setupOffers(in, catalog.Database)
			m.MaxWidth(300)
			for _, e := range offers {
				id := e.ID
				title := setupTitle(id)
				db, have := a.databaseServer(catalog.DatabaseKinds[id])
				conflict := a.setupConflict(e)
				var method catalog.Method
				var usable bool
				if ms := e.On(goos); len(ms) > 0 {
					if i := slices.IndexFunc(ms, in.Usable); i >= 0 {
						method, usable = ms[i], true
					}
				}
				var versions []catalog.PackageVersion
				if !have && conflict == "" && usable {
					versions = catalog.PackageVersions(id, method.Manager)
				}
				var item *ui.MenuItem
				var subtitle string
				switch {
				case have:
					item = m.Item(title).ID(id).Disabled(true).Trailing(locales.InstalledVersion(db.Version))
				case conflict != "":
					subtitle = locales.SetupConflicts(setupTitle(conflict))
					item = m.Item(title).ID(id).Disabled(true)
				case !usable:
					item = m.Item(title).ID(id).Disabled(true)
				case len(versions) > 1:
					labels := make([]string, len(versions))
					for i, v := range versions {
						labels[i] = v.Version
					}
					subtitle = strings.Join(labels, ", ") + " · " + managerTitle(method)
					item = m.Submenu(title, func(sub *ui.Menu) {
						for i, v := range versions {
							pkg, ver := v.Package, v.Version
							vi := sub.Item(title + " " + ver).ID(id + ":" + pkg).OnClick(func() {
								a.installToolPackage(id, pkg, ver)
							})
							if i == 0 {
								vi.Trailing(locales.TagRecommended())
							}
						}
					}).ID(id)
				default:
					subtitle = locales.SetupVia(managerTitle(method))
					item = m.Item(title).ID(id).OnClick(func() {
						a.installTool(id)
					})
				}
				iconID := id
				sub := subtitle
				item.Content(func(mc ui.MenuItemContent) {
					ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
						logoBox := ui.Box().Style(s.Width(18), s.Height(18), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))
						if mc.Disabled {
							logoBox.Style(s.Opacity(0.45))
						}
						logoBox.Children(func() {
							iconOrLogo("brand/"+iconID, 16, s.Palette.TextMuted)
						})
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
							textColor := s.Palette.Text
							if mc.Disabled {
								textColor = pal.TextFaint
							}
							ui.Text(title).Style(s.TextColor(textColor), s.SingleLine(true))
							if sub != "" {
								ui.Text(sub).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
							}
						})
					})
				})
			}
		})
	})
}

// autostartSwitch is the switch that turns db's service's autostart on
// and off through a plan; a service whose autostart is not known, or
// Hearth cannot change, shows none.
func (a *App) autostartSwitch(db inventory.Database) {
	if db.Autostart == "" {
		return
	}
	plan, ok := ops.AutostartPlan(db.Autostart != "on", db, a.detect("databases"))
	if !ok {
		return
	}
	on := db.Autostart == "on"
	label := locales.DatabaseAutostartFor(db.Service)
	toggleAction("autostart:"+db.Service, func() bool { return on }, func(bool) {
		a.Propose(plan)
	}).Label(label).Tooltip(label).Disabled(a.op.running())
}

// databaseURL is the string a client connects to db with, at port (or its
// kind's default for local servers), as the server sets its users up:
// Homebrew's PostgreSQL lets the user in as themselves, its MySQL root,
// without a password; password reports a server that asks one. "" for a kind
// Hearth has none for, or a Docker container without a published port.
func databaseURL(db inventory.Database, user, port string) (rawURL string, password bool) {
	if port == "" {
		if db.Source == "docker" {
			return "", false
		}
		port = databaseDefaultPort(db.Kind)
	}
	host := net.JoinHostPort("localhost", port)
	switch db.Kind {
	case "PostgreSQL":
		if db.Source == "brew" && validDBUser(user) {
			u := url.URL{Scheme: "postgresql", User: url.User(user), Host: host, Path: "/postgres"}
			return u.String(), false
		}
		return "postgresql://postgres@" + host + "/postgres", true
	case "MySQL":
		return "mysql://root@" + host, db.Source != "brew"
	case "MariaDB":
		return "mysql://root@" + host, true
	case "Redis":
		return "redis://" + host, false
	case "MongoDB":
		return "mongodb://" + host, false
	case "SQL Server":
		return "sqlserver://sa@" + host, true
	}
	return "", false
}

func validDBUser(user string) bool {
	return user != "" && user != "." && user != "/" && user != string(filepath.Separator)
}
