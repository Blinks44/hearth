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

func (a *App) databases(c *ui.Context, p page) {
	ui.Column(c).Fill().Children(func() {
		a.headerWith(c, p.title(), locales.DatabaseSubtitle(), headerExtras{
			after: func() {
				a.refreshScanButton(c, "databases-refresh")
				plusActionButton(c.Key("database-new-conn"), locales.DbNewConnection(), controlHeight).Shrink(0).OnClick(func() {
					a.openConnDialog(store.DatabaseProfile{}, false)
				})
				a.databaseInstallMenu(c)
			},
			help: func() {
				helpSection(c, p.title(), "", true, func() {
					helpRow(c, locales.DatabaseServers(), locales.DatabaseReadOnly(), true)
				})
			},
		})
		st, ok := a.Snapshot.Tool("databases")
		if !ok || st.Databases == nil {
			a.toolEmpty(c, "databases", p.title())
			return
		}
		d := st.Databases
		servers := inventory.DatabaseServers(a.Snapshot)
		sqliteFiles, sqliteBytes := a.collectSQLiteFiles()
		kubeProfiles := a.activeKubeDBProfiles()
		var conflicts []issues.Issue
		for _, is := range a.issues(c) {
			if is.Kind == issues.DatabasePortConflict {
				conflicts = append(conflicts, is)
			}
		}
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
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Gap(18).Padding(22, 28, 24, 28).Children(func() {
				pal := Colors(c.Theme())
				for _, is := range conflicts {
					title, explain := issueText(is, a.Home)
					var action func()
					dirKey := ""
					if len(is.Dirs) > 0 {
						dirKey = is.Dirs[0]
					}
					if plan, ok := a.conflictPlan(is, servers); ok {
						action = func() {
							ui.Button(c.Key("stop:"+is.Project+dirKey), locales.ServiceStop()).Shrink(0).OnClick(func() { a.RunDirect(plan, nil) })
						}
					} else if ct, ok := a.conflictContainer(is, servers); ok {
						target, hasTarget := a.selectedDockerTarget()
						canStop := hasTarget && docker.ContainerID(ct.ID) && a.BuildPlan != nil && !a.op.running() && !a.databaseBusy
						canOpen := a.canOpenDockerContainer()
						if canStop || canOpen {
							action = func() {
								ui.Row(c).Gap(6).Shrink(0).AlignItems(ui.Center).Children(func() {
									if canStop {
										ui.Button(c.Key("stop-container:"+is.Project+dirKey), locales.DatabaseStopContainer()).Shrink(0).OnClick(func() {
											item := docker.Container{ID: ct.ID, Name: ct.Name}
											item.State.Status = "running"
											a.planDockerDatabase(target, item, ops.DockerStop)
										})
									}
									if canOpen {
										ui.Button(c.Key("open-docker:"+is.Project+dirKey), locales.OpenInDocker()).Shrink(0).OnClick(func() {
											a.openDockerContainer(ct.ID, ct.Name)
										})
									}
								})
							}
						}
					}
					warningWith(c, title+". "+explain, action)
				}
				if a.databaseErr != "" {
					warningRow(c, a.databaseErr)
				}
				if len(d.Warnings) > 0 {
					warningRow(c, locales.DatabaseProbeFailed(strings.Join(d.Warnings, ", ")))
				}
				if dockerSt, ok := a.Snapshot.Tool("docker"); ok && dockerSt.Docker != nil && dockerSt.Docker.DatabaseErr {
					warningRow(c, locales.DatabaseContainersFailed())
				}
				toolbar := ui.Row(c).Gap(12).AlignItems(ui.Center)
				if narrow(c) {
					toolbar.Wrap()
				}
				toolbar.Children(func() {
					segments(c, "database-tabs", &a.databaseTab, []segment{
						{locales.TabAll(), strconv.Itoa(len(servers))},
						{locales.DatabaseServices(), strconv.Itoa(servicesCount)},
						{locales.ProjectsTitle(), strconv.Itoa(projectsCount)},
						{locales.DatabaseContainers(), strconv.Itoa(containersCount)},
					})
					ui.Box(c).Grow(1)
					ui.SearchField(c.Key("database-filter"), &a.databaseFilter).Bind(&a.filterField).Placeholder(locales.DatabaseFilter()).Height(controlHeight).Width(200)
				})
				if a.databaseTab == 0 && (len(a.DatabaseProfiles) > 0 || len(kubeProfiles) > 0) {
					a.databaseConnectionsCard(c, kubeProfiles)
				}
				if a.databaseTab == 2 {
					a.databaseProjects(c, true)
				} else {
					a.databaseTable(c, servers, d.Clients, d.Listeners)
				}
				columns(c, 12, func() {
					if a.databaseTab != 2 {
						a.databaseProjects(c, false)
					}
					if len(sqliteFiles) > 0 {
						a.databaseSQLiteCard(c, sqliteFiles, sqliteBytes)
					}
					listCard(c, locales.DatabaseListeners(), locales.DatabaseObserved(), func() {
						shown := 0
						for _, l := range d.Listeners {
							if !slices.Contains([]string{"5432", "3306", "6379", "27017", "1433"}, l.Port) && !databaseProjectPort(a, l.Port) {
								continue
							}
							shown++
							listRow(c, l.Address+":"+l.Port, true, l.Process, func() { ui.Text(c, l.PID).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint) })
						}
						if shown == 0 {
							cardNote(c, locales.DatabaseNoListeners())
						}
					})
				}, func() {
					if a.databaseTab == 0 {
						a.databaseDevServicesCard(c)
					}
					listCard(c, locales.DatabaseClients(), "", func() {
						for i, client := range d.Clients {
							ui.Row(c.Key("client-"+strconv.Itoa(i))).Gap(10).Padding(9, 14).MinHeight(46).AlignItems(ui.Center).
								BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
								entityTile(c, databaseKindIconKey(databaseClientKind(client.Tool), client.Tool), 26)
								ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
									clipped(c, client.Tool+" "+client.Version).FontSize(12.5).FontWeight(500)
									clippedTip(c, tilde(client.Path, a.Home), FontMono, 10.5, 0).TextColor(pal.TextFaint)
								})
								if a.OpenDBClient != nil && client.Path != "" {
									iconButton(c.Key("client-open:"+client.Path), "terminal", locales.DatabaseOpenClient(client.Tool)).OnClick(func() {
										a.launchDBClient([]string{client.Path})
									})
								}
							})
						}
						if len(d.Clients) == 0 {
							cardNote(c, locales.DatabaseNoClients())
						}
					})
					listCard(c, locales.DatabaseAutostart(), "", func() {
						shown := 0
						for _, db := range servers {
							if db.Service == "" || db.Source == "docker" {
								continue
							}
							shown++
							text, _ := databaseStatus(c, db.Status)
							listRow(c, db.Service, false, text, func() { a.autostartSwitch(c, db) })
						}
						if shown == 0 {
							cardNote(c, locales.DatabaseNoServices())
						}
					})
				})
			})
		})
	})
}

func databaseStatus(c *ui.Context, status string) (string, ui.Color) {
	switch status {
	case "running":
		return locales.DatabaseRunning(), c.Theme().Success
	case "stopped":
		return locales.DatabaseStopped(), Colors(c.Theme()).TextFaint
	case "error":
		return locales.DatabaseError(), c.Theme().Warning
	default:
		return locales.DatabaseUnknown(), Colors(c.Theme()).TextFaint
	}
}

func (a *App) launchDBClient(argv []string) {
	if a.OpenDBClient == nil || len(argv) == 0 {
		return
	}
	a.databaseErr = ""
	a.OpenDBClient(argv, func(err error) {
		if err != nil {
			a.databaseErr = err.Error()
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
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.PlanDockerContainers(target, env, []docker.Container{ct}, action)
	}, func(p ops.Plan, err error) {
		a.databaseBusy = false
		if err != nil {
			a.databaseErr = err.Error()
			return
		}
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
	a.PingDatabase(kind, "127.0.0.1", port, func(lat time.Duration, err error) {
		if a.dbPings == nil {
			a.dbPings = map[string]dbPingState{}
		}
		if err != nil {
			a.dbPings[key] = dbPingState{err: err.Error()}
			return
		}
		a.dbPings[key] = dbPingState{ok: true, latency: lat}
	})
}

func (a *App) databaseTable(c *ui.Context, servers []inventory.Database, clients []inventory.Installation, listeners []inventory.DatabaseListener) {
	t := c.Theme()
	pal := Colors(t)
	user := filepath.Base(a.Home)
	isNarrow := narrow(c)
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
	ui.Column(c).Radius(12).Clip().Background(c.Theme().Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Row(c).Gap(12).Padding(9, 16).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.DatabaseServer()).Width(serverW).Shrink(0).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
			ui.Text(c, locales.KubeClusterStatus()).Width(statusW).Shrink(0).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
			ui.Text(c, locales.ColumnSource()).Width(sourceW).Shrink(0).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
			if hasProject {
				ui.Text(c, locales.ColumnProject()).Width(projectW).Shrink(0).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
			}
			ui.Text(c, locales.PortsColAddress()).Grow(1).MinWidth(0).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
			if hasSize {
				ui.Text(c, locales.PkgSize()).Width(sizeW).Shrink(0).TextAlign(ui.End).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
			}
			if actionsW > 0 {
				ui.Box(c).Width(actionsW).Shrink(0)
			}
		})
		shown := 0
		filter := strings.ToLower(strings.TrimSpace(a.databaseFilter))
		for i, db := range servers {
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
			var row ui.Element
			if canView {
				row = ui.ButtonBase(c.Key(strconv.Itoa(i))).Row().Gap(12).Padding(10, 16).MinHeight(52).
					AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).
					Label(title).Transition(colorFade)
				if row.Hovered() {
					row.Background(pal.RowHover)
				}
			} else {
				row = ui.Row(c.Key(strconv.Itoa(i))).Gap(12).Padding(10, 16).MinHeight(52).
					AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
			}
			childClicked := false
			row.Children(func() {
				ui.Row(c).Width(serverW).Shrink(0).Gap(10).AlignItems(ui.Center).Children(func() {
					entityTile(c, databaseKindIconKey(db.Kind, db.Name), 28)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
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
						clippedTip(c, title, FontMono, 12, 500)
						if rowSub != "" {
							clippedTip(c, rowSub, "", 10.5, 0).TextColor(pal.TextFaint)
						}
					})
				})
				ui.Row(c).Width(statusW).Shrink(0).Gap(5).Wrap().AlignItems(ui.Center).Children(func() {
					text, dot := databaseStatus(c, db.Status)
					bg, ink := pal.Muted, pal.MonoText
					if db.Status == "running" {
						bg, ink = pal.SuccessSoft, pal.SuccessText
						if pingState.pending {
							text += " · " + locales.DatabasePingPending()
						} else if pingState.ok {
							text += " · " + formatPingLatency(pingState.latency)
						}
					}
					chip(c, dot, bg, ink, text)
					if db.Status == "running" && !pingState.pending && pingState.err != "" {
						chip(c, t.Danger, pal.DangerSoft, pal.DangerText, locales.DatabasePingFailed()).Tooltip(pingState.err)
					}
				})
				ui.Text(c, databaseSource(db.Source)).Width(sourceW).Shrink(0).FontSize(11).TextColor(pal.MonoText).SingleLine()
				if hasProject {
					ui.Row(c).Width(projectW).Shrink(0).AlignItems(ui.Center).Children(func() {
						if db.Project != "" {
							if a.databaseProjectChip(c, db.Project) {
								childClicked = true
							}
						} else {
							ui.Text(c, "—").Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
						}
					})
				}
				ui.Row(c).Grow(1).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
					address := cmp.Or(url, tilde(db.Path, a.Home))
					if db.Source == "docker" && address == "" {
						address = strings.Join(db.Ports, ", ")
					}
					if address == "" {
						address = "—"
					}
					if address == "—" {
						ui.Text(c, "—").Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine().Shrink(0)
					} else {
						clippedTip(c, address, FontMono, 11, 0).TextColor(pal.MonoText).Shrink(1).MinWidth(0)
					}
					if password && url != "" {
						ui.Box(c).Size(14, 14).Center().Shrink(0).Tooltip(locales.DatabasePassword()).Children(func() {
							ui.Icon(c, Icon("key-round")).Size(11, 11).TextColor(pal.TextFaint)
						})
					}
				})
				if hasSize {
					sizeText := "—"
					if db.DataSize > 0 {
						sizeText = formatBytes(db.DataSize)
					}
					sizeEl := ui.Text(c, sizeText).Width(sizeW).Shrink(0).TextAlign(ui.End).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
					if db.DataDir != "" {
						sizeEl.Tooltip(tilde(db.DataDir, a.Home))
					}
				}
				// Variable icons sit on the left; 4 constant slots (Copy DSN, Ping, Start/Stop, More) stay aligned on the right.
				ui.Row(c).Width(actionsW).Shrink(0).Gap(2).AlignItems(ui.Center).Justify(ui.End).Children(func() {
					if canView {
						viewBtn := iconButton(c.Key("db-view"), "arrow-up-right", locales.DbOpenViewer())
						if viewBtn.Clicked() {
							childClicked = true
							a.openDetectedDatabase(db, listeners)
						}
					}
					if len(clientCmd) > 0 {
						clientBtn := iconButton(c.Key("db-client"), "terminal", locales.DatabaseOpenClient(client.Tool))
						if clientBtn.Clicked() {
							childClicked = true
							a.launchDBClient(clientCmd)
						}
					}
					if canDockerOpen {
						dockerBtn := iconButton(c.Key("db-docker"), "container", locales.OpenInDocker())
						if dockerBtn.Clicked() {
							childClicked = true
							a.openDockerContainer(db.ContainerID, db.Name)
						}
					}
					if hasCopy {
						if url != "" {
							copyBtn := iconButton(c.Key("db-copy-dsn"), "copy", locales.DatabaseCopyURL())
							if copyBtn.Clicked() {
								childClicked = true
								c.WriteClipboard(url)
								c.Toast(locales.DatabaseURLCopied())
							}
						} else {
							disabledIconButton(c.Key("db-copy-dsn"), "copy", locales.DatabaseCopyURL())
						}
					}
					if hasPing {
						if canPing {
							btn := ui.ButtonBase(c.Key("db-ping")).Size(24, 24).Shrink(0).Radius(6).Center().
								Label(locales.DatabasePing()).Tooltip(locales.DatabasePing()).
								Disabled(pingState.pending)
							if btn.Clicked() {
								childClicked = true
								a.pingDatabase(pingKey, db.Kind, port)
							}
							iconColor := t.TextMuted
							switch {
							case pingState.ok:
								iconColor = t.Success
							case pingState.err != "":
								iconColor = t.Danger
							}
							if btn.Hovered() {
								btn.Background(pal.Muted)
							}
							btn.Children(func() {
								ui.Icon(c, Icon("activity")).Size(14, 14).TextColor(iconColor)
							})
						} else {
							disabledIconButton(c.Key("db-ping"), "activity", locales.DatabasePing())
						}
					}
					if hasPower {
						switch {
						case canService:
							icon, label := "play", locales.ServiceStart()
							if db.Status == "running" {
								icon, label = "square", locales.ServiceStop()
							}
							svcBtn := iconButton(c.Key("service-power"), icon, label)
							if svcBtn.Clicked() {
								childClicked = true
								a.RunDirect(plan, nil)
							}
						case canDockerPower:
							icon, label := "play", locales.DatabaseStartContainer()
							if dockerAction == ops.DockerStop {
								icon, label = "square", locales.DatabaseStopContainer()
							}
							dckBtn := iconButton(c.Key("docker-power"), icon, label)
							if dckBtn.Clicked() {
								childClicked = true
								a.planDockerDatabase(dockerTarget, dockerCt, dockerAction)
							}
						default:
							disabledIconButton(c.Key("db-power"), "play", locales.ServiceStart())
						}
					}
					rowHasMenu := canView || canService || canRestart || canDockerPower || canDockerOpen || len(clientCmd) > 0 || url != "" || db.Path != "" || db.DataDir != ""
					if hasMenu {
						if rowHasMenu {
							moreBtn := iconButton(c, "ellipsis", locales.MoreActions())
							if moreBtn.Clicked() {
								childClicked = true
							}
							rowMenu(c, moreBtn, func(menu *ui.Menu) {
								hasTop := false
								if canView {
									hasTop = true
									if menu.Item(locales.DbOpenViewer()).Icon(menuIcon("arrow-up-right")).Chosen() {
										a.openDetectedDatabase(db, listeners)
									}
								}
								if len(clientCmd) > 0 {
									hasTop = true
									if menu.Item(locales.DatabaseOpenClient(client.Tool)).Icon(menuIcon("terminal")).Chosen() {
										a.launchDBClient(clientCmd)
									}
								}
								if canDockerOpen {
									hasTop = true
									if menu.Item(locales.OpenInDocker()).Icon(menuIcon("container")).Chosen() {
										a.openDockerContainer(db.ContainerID, db.Name)
									}
								}
								if url != "" {
									hasTop = true
									if menu.Item(locales.DatabaseCopyURL()).Icon(menuIcon("copy")).Chosen() {
										c.WriteClipboard(url)
										c.Toast(locales.DatabaseURLCopied())
									}
								}
								if db.DataDir != "" {
									hasTop = true
									if menu.Item(locales.DatabaseCopyDataDir()).Icon(menuIcon("copy")).Chosen() {
										c.WriteClipboard(db.DataDir)
										c.Toast(locales.PathCopied())
									}
									if a.Shell != nil && menu.Item(locales.DatabaseOpenDataDir()).Icon(menuIcon("folder-open")).Chosen() {
										a.Shell.ShowItemInFolder(db.DataDir)
									}
								}
								if db.Path != "" {
									hasTop = true
									if menu.Item(locales.CopyPath()).Icon(menuIcon("copy")).Chosen() {
										c.WriteClipboard(db.Path)
										c.Toast(locales.PathCopied())
									}
									if a.Shell != nil && menu.Item(showInFolder()).Icon(menuIcon("folder-open")).Chosen() {
										a.Shell.ShowItemInFolder(db.Path)
									}
								}
								if canPing {
									hasTop = true
									if menu.Item(locales.DatabasePing()).Icon(menuIcon("activity")).Chosen() {
										a.pingDatabase(pingKey, db.Kind, port)
									}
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
										if menu.Item(label).Icon(menuIcon(ic)).Chosen() {
											a.RunDirect(plan, nil)
										}
									}
									if canRestart && menu.Item(locales.ServiceRestart()).Icon(menuIcon("refresh-cw")).Chosen() {
										a.RunDirect(restartPlan, nil)
									}
									if canDockerPower {
										label, ic := locales.DatabaseStartContainer(), "play"
										if dockerAction == ops.DockerStop {
											label, ic = locales.DatabaseStopContainer(), "square"
										}
										if menu.Item(label).Icon(menuIcon(ic)).Chosen() {
											a.planDockerDatabase(dockerTarget, dockerCt, dockerAction)
										}
									}
								}
							})
						} else {
							disabledIconButton(c, "ellipsis", locales.MoreActions())
						}
					}
				})
			})
			if canView && row.Clicked() && !childClicked {
				a.openDetectedDatabase(db, listeners)
			}
		}
		if shown == 0 {
			cardNote(c, locales.DatabaseNone())
		}
	})
}

func (a *App) databaseSQLiteCard(c *ui.Context, files []sqliteEntry, totalBytes int64) {
	pal := Colors(c.Theme())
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
	listCard(c, locales.DatabaseSQLiteInProjects(), meta, func() {
		for i, entry := range visible {
			f := entry.file
			name := filepath.Base(f.Path)
			openable := a.OpenDatabaseSession != nil
			var row ui.Element
			if openable {
				row = ui.ButtonBase(c.Key("sqlite-"+strconv.Itoa(i))).Row().Gap(10).Padding(9, 14).MinHeight(50).
					AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).
					Label(name).Transition(colorFade)
				if row.Hovered() {
					row.Background(pal.RowHover)
				}
			} else {
				row = ui.Row(c.Key("sqlite-"+strconv.Itoa(i))).Gap(10).Padding(9, 14).MinHeight(50).AlignItems(ui.Center).
					BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
			}
			childClicked := false
			row.Children(func() {
				entityTile(c, "lucide/database", 28)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					clippedTip(c, name, FontMono, 12, 500)
					clipped(c, tilde(f.Path, a.Home)).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).Tooltip(f.Path)
				})
				if a.databaseProjectChip(c, entry.projectDir) {
					childClicked = true
				}
				ui.Text(c, formatBytes(f.Size)).Width(64).TextAlign(ui.End).Font(FontMono).FontSize(11).TextColor(pal.MonoText).SingleLine().Shrink(0)
				if openable {
					chevCol := pal.TextFaint
					if row.Hovered() {
						chevCol = Accent
					}
					ui.Icon(c, Icon("chevron-right")).Size(14, 14).Shrink(0).TextColor(chevCol)
					rowActionDivider(c)
				}
				ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
					copyBtn := iconButton(c.Key("sqlite-copy"), "copy", locales.CopyPath())
					if copyBtn.Clicked() {
						childClicked = true
						c.WriteClipboard(f.Path)
						c.Toast(locales.PathCopied())
					}
					if a.Shell != nil {
						revBtn := iconButton(c.Key("sqlite-reveal"), "folder-open", showInFolder())
						if revBtn.Clicked() {
							childClicked = true
							a.Shell.ShowItemInFolder(f.Path)
						}
					}
				})
			})
			if openable && row.Clicked() && !childClicked {
				a.openSQLiteDatabase(f.Path)
			}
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

func (a *App) databaseConnectionsCard(c *ui.Context, kubeProfiles []store.DatabaseProfile) {
	pal := Colors(c.Theme())
	filter := strings.ToLower(strings.TrimSpace(a.databaseFilter))
	total := len(a.DatabaseProfiles) + len(kubeProfiles)
	listCard(c, locales.DbSavedConnections(), strconv.Itoa(total), func() {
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
				if openable && m.Item(locales.DbOpenViewer()).Icon(menuIcon("arrow-up-right")).Chosen() {
					a.openDatabaseProfile(p, dbview.Credentials{})
				}
				if dsn := dbview.FormatDSN(p); dsn != "" {
					if m.Item(locales.DatabaseCopyURL()).Icon(menuIcon("copy")).Chosen() {
						c.WriteClipboard(dsn)
						c.Toast(locales.DatabaseURLCopied())
					}
				}
				if m.Item(locales.DbEditConnection()).Icon(menuIcon("settings")).Chosen() {
					a.openConnDialog(p, true)
				}
				m.Separator()
				if dangerItem(m.Item(locales.DbDeleteConnection()).Icon(menuIcon("trash-2"))).Chosen() {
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
				}
			}
			var row ui.Element
			if openable {
				row = ui.ButtonBase(c.Key("saved-conn-"+strconv.Itoa(i))).Row().Gap(10).Padding(9, 16).MinHeight(50).
					AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).
					Label(cmp.Or(p.Name, eng.DisplayName())).Transition(colorFade)
				if row.Hovered() {
					row.Background(pal.RowHover)
				}
			} else {
				row = ui.Row(c.Key("saved-conn-"+strconv.Itoa(i))).Gap(10).Padding(9, 16).MinHeight(50).AlignItems(ui.Center).
					BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
			}
			contextMenu(c, row, menu)
			childClicked := false
			row.Children(func() {
				entityTile(c, databaseKindIconKey(eng.DisplayName(), p.Name), 28)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
						clippedTip(c, cmp.Or(p.Name, eng.DisplayName()), "", 12.5, 600).Shrink(1).MinWidth(0)
						a.dbEnvBadge(c, p.Env, ro)
						if p.SSHEnabled {
							chip(c, ui.Color{}, pal.Muted, pal.MonoText, "SSH")
						}
						if p.TLSMode != "" && p.TLSMode != string(dbview.TLSOff) {
							chip(c, ui.Color{}, pal.Muted, pal.MonoText, "TLS")
						}
					})
					endpoint := profileEndpointLabel(p)
					if p.DBName != "" && eng != dbview.EngineSQLite {
						endpoint += " / " + p.DBName
					}
					clippedTip(c, endpoint, FontMono, 11, 0).TextColor(pal.TextFaint)
				})
				if openable {
					chevCol := pal.TextFaint
					if row.Hovered() {
						chevCol = Accent
					}
					ui.Icon(c, Icon("chevron-right")).Size(14, 14).Shrink(0).TextColor(chevCol)
					rowActionDivider(c)
				}
				moreBtn := iconButton(c.Key("saved-more"), "ellipsis", locales.MoreActions())
				if moreBtn.Clicked() {
					childClicked = true
				}
				rowMenu(c, moreBtn, menu)
			})
			if openable && row.Clicked() && !childClicked {
				a.openDatabaseProfile(p, dbview.Credentials{})
			}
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
				row = ui.ButtonBase(c.Key("kube-conn-"+strconv.Itoa(i))).Row().Gap(10).Padding(9, 16).MinHeight(50).
					AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).
					Label(p.Name).Transition(colorFade)
				if row.Hovered() {
					row.Background(pal.RowHover)
				}
			} else {
				row = ui.Row(c.Key("kube-conn-"+strconv.Itoa(i))).Gap(10).Padding(9, 16).MinHeight(50).AlignItems(ui.Center).
					BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
			}
			row.Children(func() {
				entityTile(c, databaseKindIconKey(eng.DisplayName(), p.Name), 28)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
						clippedTip(c, p.Name, "", 12.5, 600).Shrink(1).MinWidth(0)
						chip(c, ui.Color{}, pal.AccentSoft, pal.AccentInk, locales.DbKubeForwardTag())
					})
					clippedTip(c, profileEndpointLabel(p), FontMono, 11, 0).TextColor(pal.TextFaint)
				})
				if openable {
					chevCol := pal.TextFaint
					if row.Hovered() {
						chevCol = Accent
					}
					ui.Icon(c, Icon("chevron-right")).Size(14, 14).Shrink(0).TextColor(chevCol)
				}
			})
			if openable && row.Clicked() {
				a.openDatabaseProfile(p, dbview.Credentials{})
			}
		}
		if shown == 0 {
			cardNote(c, locales.NothingMatches())
		}
	})
}

func (a *App) databaseDevServicesCard(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	services := inventory.ResolveDevServices(a.Snapshot)
	filter := strings.ToLower(strings.TrimSpace(a.databaseFilter))
	target, hasDocker := a.selectedDockerTarget()
	listCard(c, locales.DbDevServicesTitle(), locales.DbDevServicesMeta(), func() {
		shown := 0
		for _, svc := range services {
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
			ui.Row(c.Key("devsvc-"+svc.ID)).Gap(10).Padding(9, 14).MinHeight(48).AlignItems(ui.Center).
				BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				entityTile(c, devServiceIconKey(svc.ID), 26)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
						clippedTip(c, svc.Name, "", 12.5, 500).Shrink(1).MinWidth(0)
						switch svc.Status {
						case "running":
							chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.DatabaseRunning())
						case "stopped":
							chip(c, pal.TextFaint, pal.Muted, pal.MonoText, locales.DatabaseStopped())
						default:
							chip(c, pal.TextFaint, pal.Muted, pal.TextFaint, locales.DbDevServiceNotInstalled())
						}
					})
					if len(subParts) > 0 {
						clippedTip(c, strings.Join(subParts, " · "), FontMono, 10.5, 0).TextColor(pal.TextFaint)
					}
				})
				ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
					if svc.Status == "running" && webURL != "" && a.Shell != nil {
						iconButton(c.Key("devsvc-ui"), "external-link", locales.DbDevServiceWebUI()).OnClick(func() {
							_ = a.Shell.OpenPath(webURL)
						})
					}
					if hasSpec && spec.EnvSnippet != "" {
						iconButton(c.Key("devsvc-env"), "copy", locales.DbDevServiceCopyEnv()).OnClick(func() {
							c.WriteClipboard(spec.EnvSnippet)
							c.Toast(locales.DbDevServiceEnvCopied())
						})
					}
					if svc.Status != "running" && !a.op.running() && a.BuildPlan != nil {
						if svc.Status == "stopped" && svc.Source == "docker" && hasDocker && docker.ContainerID(svc.ContainerID) {
							iconButton(c.Key("devsvc-start-ct"), "play", locales.DatabaseStartContainer()).OnClick(func() {
								ct := docker.Container{ID: svc.ContainerID, Name: svc.Name}
								ct.State.Status = "exited"
								a.planDockerDatabase(target, ct, ops.DockerStart)
							})
						} else if hasDocker {
							iconButton(c.Key("devsvc-docker"), "play", locales.DbDevServiceStartDocker()).OnClick(func() {
								if plan, err := ops.StartDevServiceDockerPlan(target, svc.ID); err == nil {
									a.Propose(plan)
								}
							})
						} else if goos == "darwin" && hasSpec && spec.BrewFormula != "" {
							iconButton(c.Key("devsvc-brew"), "download", locales.DbDevServiceInstallBrew()).OnClick(func() {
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
			cardNote(c, locales.NothingMatches())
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

func (a *App) databaseProjectChip(c *ui.Context, dir string) bool {
	pal := Colors(c.Theme())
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
		btn := ui.ButtonBase(c.Key("db-proj:"+matched)).MinWidth(0).Gap(4).Padding(2, 7).Radius(999).AlignItems(ui.Center).
			Background(pal.Subtle).Label(label).Tooltip(tilde(matched, a.Home))
		clicked := btn.Clicked()
		if clicked {
			a.router.Push(projectPath(matched))
		}
		if btn.Hovered() {
			btn.Background(pal.Muted)
		}
		btn.Children(func() {
			ui.Icon(c, Icon("folder-git-2")).Size(11, 11).TextColor(pal.AccentInk).Shrink(0)
			ui.Text(c, label).SingleLine().FontSize(11).TextColor(pal.AccentInk).MinWidth(0)
		})
		return clicked
	}
	ui.Row(c).MinWidth(0).Gap(4).Padding(2, 7).Radius(999).AlignItems(ui.Center).Background(pal.Muted).
		Tooltip(tilde(dir, a.Home)).Children(func() {
		ui.Icon(c, Icon("folder-git-2")).Size(11, 11).TextColor(pal.TextFaint).Shrink(0)
		ui.Text(c, label).SingleLine().FontSize(11).TextColor(pal.MonoText).MinWidth(0)
	})
	return false
}

func (a *App) databaseProjects(c *ui.Context, applyFilter bool) {
	t := c.Theme()
	pal := Colors(t)
	servers := inventory.DatabaseServers(a.Snapshot)
	listCard(c, locales.DatabaseProjects(), "compose · .env", func() {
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
				btn := ui.ButtonBase(c.Key(key)).Row().Gap(10).MinHeight(50).Padding(9, 14).AlignItems(ui.Center).
					Label(locales.Details()).Tooltip(tilde(dir, a.Home)).Transition(colorFade).
					BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).
					OnClick(func() { a.router.Push(projectPath(dir)) })
				chevColor := pal.TextFaint
				if btn.Hovered() {
					btn.Background(pal.Subtle)
					chevColor = t.Text
				}
				btn.Children(func() {
					entityTile(c, databaseKindIconKey(ref.Kind, ref.Service), 28)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						clippedTip(c, title, "", 13, 600)
						ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
							ui.Row(c).Gap(4).Padding(1, 5).Radius(4).Background(pal.Muted).AlignItems(ui.Center).Shrink(0).Children(func() {
								ui.Icon(c, Icon("folder-git-2")).Size(10, 10).TextColor(pal.TextFaint).Shrink(0)
								ui.Text(c, projName).FontSize(11).TextColor(pal.MonoText).SingleLine()
							})
							if subMeta != "" {
								clippedTip(c, subMeta, FontMono, 11, 0).TextColor(pal.TextFaint).Shrink(1).MinWidth(0)
							}
						})
					})
					if hasLive {
						text, dot := databaseStatus(c, liveStatus)
						bg, ink := pal.Muted, pal.MonoText
						if liveStatus == "running" {
							bg, ink = pal.SuccessSoft, pal.SuccessText
						}
						chip(c, dot, bg, ink, text)
					}
					ui.Icon(c, Icon("chevron-right")).Size(14, 14).Shrink(0).TextColor(chevColor)
				})
			}
		}
		if shown == 0 {
			if total > 0 && filter != "" {
				cardNote(c, locales.NothingMatches())
			} else {
				cardNote(c, locales.DatabaseNoProjects())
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
func (a *App) databaseInstallMenu(c *ui.Context) {
	in := a.setupHere()
	offers := a.setupOffers(in, catalog.Database)
	if a.BuildPlan == nil || len(offers) == 0 {
		return
	}
	trigger := ui.PrimaryButton(c.Key("database-install"), locales.DatabaseInstall()).Height(controlHeight).Shrink(0)
	rowMenu(c, trigger, func(m *ui.Menu) {
		m.MaxWidth(300)
		for _, e := range offers {
			title := setupTitle(e.ID)
			db, have := a.databaseServer(catalog.DatabaseKinds[e.ID])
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
				versions = catalog.PackageVersions(e.ID, method.Manager)
			}
			var item *ui.MenuItem
			var subtitle string
			switch {
			case have:
				item = m.Item(title).ID(e.ID).Disabled(true).Trailing(locales.InstalledVersion(db.Version))
			case conflict != "":
				subtitle = locales.SetupConflicts(setupTitle(conflict))
				item = m.Item(title).ID(e.ID).Disabled(true)
			case !usable:
				item = m.Item(title).ID(e.ID).Disabled(true)
			case len(versions) > 1:
				labels := make([]string, len(versions))
				for i, v := range versions {
					labels[i] = v.Version
				}
				subtitle = strings.Join(labels, ", ") + " · " + managerTitle(method)
				item = m.Submenu(title, func(sub *ui.Menu) {
					for i, v := range versions {
						vi := sub.Item(title + " " + v.Version).ID(e.ID + ":" + v.Package)
						if i == 0 {
							vi.Trailing(locales.TagRecommended())
						}
						if vi.Chosen() {
							a.installToolPackage(e.ID, v.Package, v.Version)
						}
					}
				}).ID(e.ID)
			default:
				subtitle = locales.SetupVia(managerTitle(method))
				item = m.Item(title).ID(e.ID)
				if item.Chosen() {
					a.installTool(e.ID)
				}
			}
			iconID := e.ID
			sub := subtitle
			item.Content(func(mc ui.MenuItemContent) {
				t := mc.Context.Theme()
				ui.Row(mc.Context).Gap(10).AlignItems(ui.Center).Children(func() {
					logoBox := ui.Box(mc.Context).Size(18, 18).Center().Shrink(0)
					if mc.Disabled {
						logoBox.Opacity(0.45)
					}
					logoBox.Children(func() {
						iconOrLogo(mc.Context, "brand/"+iconID, 16, t.TextMuted)
					})
					ui.Column(mc.Context).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Text(mc.Context, title).FontSize(13).TextColor(mc.Text).SingleLine()
						if sub != "" {
							ui.Text(mc.Context, sub).FontSize(11).TextColor(mc.Muted).SingleLine()
						}
					})
				})
			})
		}
	})
}

// autostartSwitch is the switch that turns db's service's autostart on
// and off through a plan; a service whose autostart is not known, or
// Hearth cannot change, shows none.
func (a *App) autostartSwitch(c *ui.Context, db inventory.Database) {
	if db.Autostart == "" {
		return
	}
	plan, ok := ops.AutostartPlan(db.Autostart != "on", db, a.detect("databases"))
	if !ok {
		return
	}
	on := db.Autostart == "on"
	label := locales.DatabaseAutostartFor(db.Service)
	if toggle(c, "autostart:"+db.Service, &on).Label(label).Tooltip(label).Disabled(a.op.running()).Changed() {
		a.Propose(plan)
	}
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
