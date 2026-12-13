package ui

import (
	"cmp"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/locales"
)

func portItemKey(r portRow) string {
	return "port:" + r.Port + ":" + r.PID
}

func forwardItemKey(f *portForward) string {
	return "fwd:" + strconv.Itoa(f.target.Local)
}

func (a *App) portInspectorPanel(c *ui.Context, item *portTableItem, fwd *portForward, target docker.Target, innerScroll bool) {
	if item != nil {
		a.portRowInspector(c, *item, target, innerScroll)
		return
	}
	if fwd != nil {
		a.portForwardInspector(c, fwd, innerScroll)
	}
}

func (a *App) portRowInspector(c *ui.Context, it portTableItem, target docker.Target, innerScroll bool) {
	t := c.Theme()
	pal := Colors(t)
	r := it.row
	port := r.Port

	projDir := r.Project
	if projDir == "" && it.managedRun != nil {
		projDir = it.managedRun.dir
	}
	portNum, _ := strconv.Atoi(port)
	domURL, _, hasDom := a.LocalDomainForPort(portNum, projDir)
	activeTun := a.TunnelForPort(portNum)
	openURL := it.httpURL
	if hasDom && a.LocalProxyStatus.Running {
		openURL = domURL
	}

	outer := ui.Column(c.Key("port-inspector:" + portItemKey(r))).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider)
	if innerScroll {
		outer.Grow(1).MinHeight(0)
	}
	outer.Children(func() {
		// Header block: port, title, kind tag, bind scope chip, close button, meta line, context bar.
		ui.Column(c).Shrink(0).Gap(8).Padding(14, 16).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, ":"+port).Font(FontMono).FontSize(15).FontWeight(600).Shrink(0).SingleLine()
				clipped(c, it.title).Grow(1).MinWidth(0).FontSize(14).FontWeight(600)
				if it.tagText != "" {
					aiTag(c, it.tagText, it.tagBg, it.tagFg).Shrink(0)
				}
				if r.Network {
					chip(c, pal.Info, pal.InfoSoft, pal.InfoText, locales.PortsNetworkChip()).Shrink(0)
				} else {
					chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.PortsBindLocal()).Shrink(0)
				}
				iconButton(c.Key("ports-inspector-close"), "x", locales.PortsInspectorClose()).OnClick(func() {
					a.portsSelectedKey = ""
				})
			})

			var meta []string
			if r.PID != "" {
				meta = append(meta, locales.PortsPID(r.PID))
			}
			startedAt := r.StartedAt
			if startedAt.IsZero() && it.managedRun != nil {
				startedAt = it.managedRun.startedAt
			}
			if !startedAt.IsZero() {
				meta = append(meta, locales.PortsInspectorStartedAgo(ago(c, startedAt), startedAt.Format("15:04")))
			}
			if r.CPUPercent >= 0.05 || r.MemoryBytes > 0 {
				meta = append(meta, locales.PortsCpuPercent(formatDecimal(r.CPUPercent, 1)))
			}
			if r.MemoryBytes > 0 {
				meta = append(meta, formatBytes(r.MemoryBytes))
			}
			if len(meta) > 0 {
				ui.Text(c, strings.Join(meta, " · ")).FontSize(11.5).TextColor(pal.TextFaint).Wrap()
			}

			canHTTP := !inventory.IsNonHTTPPort(port) && it.httpOpenable && (r.Own || it.hasContainer || it.managedRun != nil)
			hasActions := canHTTP || it.managedRun != nil || it.canDocker || it.canStopDocker || it.stoppable
			if projDir != "" || hasActions {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if projDir != "" {
						pLabel := filepath.Base(projDir) + " · " + tilde(projDir, a.Home)
						btn := ui.ButtonBase(c.Key("inspector-open-project")).Height(podActionHeight).Padding(0, 10).Radius(8).
							Gap(6).AlignItems(ui.Center).MinWidth(0).Shrink(1).
							BorderWidth(1).BorderColor(pal.ControlBorder).Background(pal.Subtle).
							Label(locales.OpenProject()).Tooltip(projDir).
							OnClick(func() { a.router.Push(projectPath(projDir)) })
						if btn.Hovered() {
							btn.Background(t.Background)
						}
						btn.Children(func() {
							ui.Icon(c, Icon("folder-git-2")).Size(13, 13).Shrink(0).TextColor(t.TextMuted)
							clipped(c, pLabel).MinWidth(0).FontSize(11.5).TextColor(t.Text)
							ui.Text(c, "›").FontSize(12).TextColor(pal.TextFaint).Shrink(0).SingleLine()
						})
					}
					ui.Box(c).Grow(1).Height(1)
					if canHTTP {
						kubeIconAction(c.Key("inspector-http"), "external-link", locales.PortsOpenBrowser()).
							OnClick(func() { c.OpenURL(openURL) })
						kubeIconAction(c.Key("inspector-traffic"), "activity", locales.ApiInspectorTitle()).
							OnClick(func() {
								a.apiState.inspector.filterTab = 0
								if activeTun != nil && activeTun.PublicURL != "" {
									a.apiState.inspector.filterTab = 2
								}
								a.router.Push(apiInspectorPage)
							})
						if activeTun == nil && portNum > 0 && a.StartTunnel != nil {
							kubeIconAction(c.Key("inspector-share"), "arrow-up-right", locales.TunnelShareBtn()).
								OnClick(func() {
									projName := ""
									if projDir != "" {
										projName = filepath.Base(projDir)
									}
									a.openTunnelDialog(portNum, projDir, projName, it.title)
								})
						}
					}
					if it.managedRun != nil {
						runCopy := it.managedRun
						kubeIconAction(c.Key("inspector-restart"), "refresh-cw", locales.ProjectScriptsRestart()).
							OnClick(func() { a.restartScript(runCopy) })
					} else if it.restartScript != nil {
						sc := *it.restartScript
						l := r.DatabaseListener
						dir := r.Project
						kubeIconAction(c.Key("inspector-restart"), "refresh-cw", locales.ProjectScriptsRestart()).
							OnClick(func() { a.RestartProcessFromTray(l, dir, sc, a.RefreshPortsNow) })
					}
					if it.canDocker {
						kubeIconAction(c.Key("inspector-docker"), "container", locales.OpenInDocker()).
							OnClick(func() { a.openDockerContainer(it.ct.ID, it.ct.Name) })
					}
					switch {
					case it.managedRun != nil:
						runCopy := it.managedRun
						kubeDangerIconAction(c.Key("inspector-stop"), "square", locales.ProjectScriptsStop()).
							OnClick(func() { a.stopScript(runCopy) })
					case it.canStopDocker:
						ctCopy := it.ct
						kubeDangerIconAction(c.Key("inspector-stop-docker"), "square", locales.DatabaseStopContainer()).
							OnClick(func() { a.planDockerPortStop(target, ctCopy) })
					case it.stoppable:
						kubeDangerIconAction(c.Key("inspector-stop-proc"), "square", locales.PortsStop()).
							OnClick(func() {
								if it.directStop {
									a.RunDirect(it.plan, a.RefreshPortsNow)
								} else {
									a.Propose(it.plan)
								}
							})
					}
				})
			}
		})

		body := func() {
			// Process inspector details (redacted argv + cwd / parent / listening / launch).
			ui.Column(c).Gap(10).Padding(14, 16).Children(func() {
				if activeTun != nil {
					a.activeTunnelStrip(c, "inspector-tun:"+port, *activeTun, false)
				}

				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, strings.ToUpper(locales.PortsInspectorTitle())).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
					ui.Box(c).Grow(1).Height(1)
					ui.Box(c).Padding(2, 7).Radius(99).Background(pal.Subtle).Children(func() {
						ui.Text(c, locales.PortsSecretsHidden()).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
					})
				})

				cmdArgv := r.Args
				if len(cmdArgv) == 0 && r.Path != "" {
					cmdArgv = []string{r.Path}
				}
				if len(cmdArgv) > 0 {
					a.inspectorCommandBox(c, "port:"+port+":"+r.PID, redactArgv(cmdArgv), pal.Subtle, 11.5, true)
				}

				ui.Column(c).Gap(6).Children(func() {
					if hasDom {
						inspectorKV(c, locales.PortsInspectorDomain(), domURL, true)
					}
					cwd := ""
					if len(r.Dirs) > 0 {
						cwd = r.Dirs[0]
					} else if it.managedRun != nil {
						cwd = it.managedRun.dir
					}
					if cwd != "" {
						inspectorKV(c, locales.PortsInspectorCwd(), tilde(cwd, a.Home), true)
					}

					parentVal := ""
					switch {
					case r.ParentProcess != "" && r.PPID != "":
						parentVal = r.ParentProcess + " (" + locales.PortsPID(r.PPID) + ")"
					case r.ParentProcess != "":
						parentVal = r.ParentProcess
					case r.PPID != "":
						parentVal = locales.PortsPID(r.PPID)
					}
					if parentVal != "" {
						inspectorKV(c, locales.PortsInspectorParent(), parentVal, false)
					}

					listenVal := formatListeningDetail(r.Addresses, port, r.Network)
					inspectorKV(c, locales.PortsInspectorListening(), listenVal, true)

					launchVal := it.about
					switch {
					case it.managedRun != nil:
						launchVal = locales.PortsInspectorLaunchScript(it.managedRun.script.Name, filepath.Base(it.managedRun.dir))
					case it.hasContainer:
						launchVal = locales.PortsContainer(it.ct.Name)
					case launchVal == "" && r.Path != "":
						launchVal = tilde(r.Path, a.Home)
					}
					if launchVal != "" {
						inspectorKV(c, locales.PortsInspectorLaunch(), launchVal, false)
					}
				})
			})

			// Inline live logs for Hearth-managed scripts.
			if it.managedRun != nil {
				runCopy := it.managedRun
				a.inspectorLogsSection(
					c,
					"script:"+runCopy.key,
					locales.PortsInspectorLogsLive(),
					scriptInspectorLogEntries(runCopy.logs.lines),
					func() {
						runCopy.logs.lines = nil
						runCopy.logs.revision++
					},
				)
			}
		}
		if innerScroll {
			ui.Scroll(c.Key("ports-inspector-scroll")).Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).Children(body)
			})
		} else {
			body()
		}
	})
}

func (a *App) portForwardInspector(c *ui.Context, f *portForward, innerScroll bool) {
	t := c.Theme()
	pal := Colors(t)
	portStr := strconv.Itoa(f.target.Local)
	title := f.target.Name
	if f.target.Context != "" {
		title = f.target.Context + " · " + f.target.Name
	}
	httpURL := listenerURL(portStr)
	canHTTP := !f.stopping && !inventory.IsNonHTTPPort(portStr) && !inventory.IsNonHTTPPort(strconv.Itoa(f.target.Remote))

	outer := ui.Column(c.Key("port-inspector:" + forwardItemKey(f))).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider)
	if innerScroll {
		outer.Grow(1).MinHeight(0)
	}
	outer.Children(func() {
		ui.Column(c).Shrink(0).Gap(8).Padding(14, 16).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, ":"+portStr).Font(FontMono).FontSize(15).FontWeight(600).Shrink(0).SingleLine()
				clipped(c, title).Grow(1).MinWidth(0).FontSize(14).FontWeight(600)
				aiTag(c, "k8s", pal.WarningSoft, pal.WarningText).Shrink(0)
				chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.PortsBindLocal()).Shrink(0)
				iconButton(c.Key("ports-inspector-close"), "x", locales.PortsInspectorClose()).OnClick(func() {
					a.portsSelectedKey = ""
				})
			})

			var meta []string
			if f.pod.PID > 0 {
				meta = append(meta, locales.PortsPID(strconv.Itoa(f.pod.PID)))
			}
			if !f.startedAt.IsZero() {
				meta = append(meta, locales.PortsInspectorStartedAgo(ago(c, f.startedAt), f.startedAt.Format("15:04")))
			}
			if len(meta) > 0 {
				ui.Text(c, strings.Join(meta, " · ")).FontSize(11.5).TextColor(pal.TextFaint).Wrap()
			}

			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if f.target.Context != "" {
					btn := ui.ButtonBase(c.Key("inspector-open-cluster")).Height(podActionHeight).Padding(0, 10).Radius(8).
						Gap(6).AlignItems(ui.Center).MinWidth(0).Shrink(1).
						BorderWidth(1).BorderColor(pal.ControlBorder).Background(pal.Subtle).
						Label(f.target.Context).
						OnClick(func() { a.openCluster(f.target.Context) })
					if btn.Hovered() {
						btn.Background(t.Background)
					}
					btn.Children(func() {
						ui.Icon(c, Icon("cable")).Size(13, 13).Shrink(0).TextColor(t.TextMuted)
						tipIfTruncated(clipped(c, f.target.Context).MinWidth(0).FontSize(11.5).TextColor(t.Text), f.target.Context)
						ui.Text(c, "›").FontSize(12).TextColor(pal.TextFaint).Shrink(0).SingleLine()
					})
				}
				ui.Box(c).Grow(1).Height(1)
				if canHTTP {
					kubeIconAction(c.Key("inspector-fwd-http"), "external-link", locales.PortsOpenBrowser()).
						OnClick(func() { c.OpenURL(httpURL) })
				}
				if f.stop != nil && !f.stopping {
					kubeDangerIconAction(c.Key("inspector-fwd-stop"), "square", locales.ProjectScriptsStop()).
						OnClick(func() {
							f.stopping = true
							f.stop()
						})
				}
			})
		})

		body := func() {
			ui.Column(c).Gap(10).Padding(14, 16).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, strings.ToUpper(locales.PortsInspectorTitle())).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
					ui.Box(c).Grow(1).Height(1)
					ui.Box(c).Padding(2, 7).Radius(99).Background(pal.Subtle).Children(func() {
						ui.Text(c, locales.PortsSecretsHidden()).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
					})
				})

				cmdArgs := []string{"kubectl"}
				if f.target.Context != "" {
					cmdArgs = append(cmdArgs, "--context", f.target.Context)
				}
				if f.target.Namespace != "" {
					cmdArgs = append(cmdArgs, "-n", f.target.Namespace)
				}
				cmdArgs = append(cmdArgs, "port-forward", f.target.Kind+"/"+f.target.Name, portStr+":"+strconv.Itoa(f.target.Remote))
				a.inspectorCommandBox(c, "fwd:"+portStr, redactArgv(cmdArgs), pal.Subtle, 11.5, true)

				ui.Column(c).Gap(6).Children(func() {
					inspectorKV(c, locales.PortsInspectorListening(), formatListeningDetail([]string{"127.0.0.1"}, portStr, false), true)
					dest := f.target.Namespace + "/" + f.target.Kind + "/" + f.target.Name + ":" + strconv.Itoa(f.target.Remote)
					if f.target.Kind == "service" && f.pod.Name != "" {
						dest += " → pod/" + f.pod.Name + ":" + strconv.Itoa(f.pod.Port)
					}
					inspectorKV(c, locales.PortsInspectorLaunch(), "kubectl port-forward → "+dest, false)
				})
			})

			a.inspectorLogsSection(
				c,
				"fwd:"+portStr,
				locales.PortsInspectorForwardLogsLive(),
				forwardInspectorLogEntries(f.logs),
				func() { f.logs = nil },
			)
		}
		if innerScroll {
			ui.Scroll(c.Key("ports-inspector-scroll")).Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).Children(body)
			})
		} else {
			body()
		}
	})
}

func inspectorKV(c *ui.Context, key, val string, mono bool) {
	pal := Colors(c.Theme())
	ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
		ui.Text(c, key).Width(92).Shrink(0).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
		txt := ui.Text(c, cmp.Or(val, "—")).Grow(1).MinWidth(0).FontSize(11.5).TextColor(c.Theme().Text).Wrap().Selectable()
		if mono {
			txt.Font(FontMono)
		}
	})
}

func formatListeningDetail(addrs []string, port string, network bool) string {
	var formatted []string
	for _, a := range addrs {
		if a == "" {
			continue
		}
		if strings.Contains(a, ":") && !strings.HasPrefix(a, "[") {
			formatted = append(formatted, "["+a+"]:"+port)
		} else {
			formatted = append(formatted, a+":"+port)
		}
	}
	if len(formatted) == 0 {
		formatted = []string{":" + port}
	}
	scope := locales.PortsInspectorLocalOnly()
	if network {
		scope = locales.PortsInspectorNetworkReachable()
	}
	return strings.Join(formatted, ", ") + " · " + scope
}

type inspectorLogEntry struct {
	at    time.Time
	text  string
	level containerlog.Level
}

func scriptInspectorLogEntries(lines []containerlog.LogLine) []inspectorLogEntry {
	const maxShown = 200
	if len(lines) > maxShown {
		lines = lines[len(lines)-maxShown:]
	}
	out := make([]inspectorLogEntry, 0, len(lines))
	for _, ln := range lines {
		out = append(out, inspectorLogEntry{
			at:    ln.At,
			text:  inventory.RedactLogLine(ln.Text),
			level: ln.Level,
		})
	}
	return out
}

func forwardInspectorLogEntries(lines []string) []inspectorLogEntry {
	const maxShown = 200
	if len(lines) > maxShown {
		lines = lines[len(lines)-maxShown:]
	}
	out := make([]inspectorLogEntry, 0, len(lines))
	for _, raw := range lines {
		level := containerlog.LevelInfo
		lower := strings.ToLower(raw)
		if strings.Contains(lower, "error") || strings.Contains(lower, "failed") || strings.Contains(lower, "refused") {
			level = containerlog.LevelError
		} else if strings.Contains(lower, "warn") {
			level = containerlog.LevelWarn
		}
		out = append(out, inspectorLogEntry{
			text:  inventory.RedactLogLine(raw),
			level: level,
		})
	}
	return out
}

func (a *App) inspectorLogsSection(c *ui.Context, key, title string, entries []inspectorLogEntry, onClear func()) {
	pal := Colors(c.Theme())
	ui.Column(c.Key("inspector-logs:"+key)).Gap(8).Padding(12, 16, 16, 16).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, strings.ToUpper(title)).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
			ui.Box(c).Grow(1).Height(1)
			iconButton(c.Key("inspector-logs-copy"), "copy", locales.PortsInspectorLogsCopy()).
				Disabled(len(entries) == 0).OnClick(func() {
				var sb strings.Builder
				for i, e := range entries {
					if i > 0 {
						sb.WriteByte('\n')
					}
					if !e.at.IsZero() {
						sb.WriteString(e.at.Format("15:04:05"))
						sb.WriteByte(' ')
					}
					sb.WriteString(e.text)
				}
				c.WriteClipboard(sb.String())
				c.Toast(locales.PortsInspectorLogsCopied())
			})
			iconButton(c.Key("inspector-logs-clear"), "trash-2", locales.PortsInspectorLogsClear()).
				Disabled(len(entries) == 0).OnClick(onClear)
		})

		termBg := ui.RGB(22, 21, 19)
		termFg := ui.RGB(216, 214, 208)
		termMuted := ui.RGB(130, 126, 118)
		termErr := ui.RGB(240, 113, 120)
		termWarn := ui.RGB(229, 181, 103)
		termGreen := ui.RGB(163, 190, 140)
		termBlue := ui.RGB(130, 170, 255)

		a.containScroll("inspector-logs:"+key, ui.Scroll(c.Key("inspector-logs-scroll:"+key))).Height(220).Radius(8).Clip().Background(termBg).Children(func() {
			ui.Column(c).Gap(3).Padding(10, 12).Children(func() {
				if len(entries) == 0 {
					ui.Text(c, locales.PortsInspectorLogsEmpty()).Font(FontMono).FontSize(11.5).TextColor(termMuted)
					return
				}
				for i, e := range entries {
					color := termFg
					lower := strings.ToLower(e.text)
					switch {
					case e.level == containerlog.LevelError:
						color = termErr
					case e.level == containerlog.LevelWarn:
						color = termWarn
					case strings.Contains(lower, "http://") || strings.Contains(lower, "https://"):
						color = termBlue
					case strings.Contains(lower, "ready") || strings.Contains(lower, "listening"):
						color = termGreen
					}
					ui.Row(c.Key("log-" + strconv.Itoa(i))).Gap(8).AlignItems(ui.Start).Children(func() {
						if !e.at.IsZero() {
							ui.Text(c, e.at.Format("15:04:05")).Font(FontMono).FontSize(11).TextColor(termMuted).Shrink(0).SingleLine()
						}
						ui.Text(c, e.text).Font(FontMono).FontSize(11).TextColor(color).Grow(1).MinWidth(0).Wrap().Selectable()
					})
				}
			})
		})
	})
}

// portTableItem holds precomputed view metadata for a single listening process row.
type portTableItem struct {
	row           portRow
	ct            inventory.DockerPortContainer
	hasContainer  bool
	managedRun    *scriptRun
	restartScript *projects.Script
	about         string
	plan          ops.Plan
	stoppable     bool
	directStop    bool
	canDocker     bool
	canStopDocker bool
	canOpenHTTP   bool
	httpOpenable  bool
	canOpenProj   bool
	addrsFull     string
	tagText       string
	tagBg, tagFg  ui.Color
	title         string
	sub           string
	httpURL       string
}
