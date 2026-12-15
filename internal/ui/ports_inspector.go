package ui

import (
	"cmp"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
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

func (a *App) portInspectorPanel(item *portTableItem, fwd *portForward, target docker.Target, innerScroll bool) {
	if item != nil {
		a.portRowInspector(*item, target, innerScroll)
		return
	}
	if fwd != nil {
		a.portForwardInspector(fwd, innerScroll)
	}
}

func (a *App) portRowInspector(it portTableItem, target docker.Target, innerScroll bool) {
	c := ui.Current()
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

	outer := ui.Column().Key("port-inspector:"+portItemKey(r)).Style(s.Radius(12), s.Overflow(s.Clip), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Divider))
	if innerScroll {
		outer.Style(s.Grow(1), s.MinHeight(0))
	}
	outer.Children(func() {
		// Header block: port, title, kind tag, bind scope chip, close button, meta line, context bar.
		ui.Column().Style(s.NoShrink(true), s.Gap(8), s.Padding(14, 16), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(":"+port).Style(s.Font(FontMono), s.FontSize(15), s.FontWeight(600), s.NoShrink(true), s.SingleLine(true))
				clipped(it.title).Style(s.Grow(1), s.MinWidth(0), s.FontSize(14), s.FontWeight(600))
				if it.tagText != "" {
					aiTag(it.tagText, it.tagBg, it.tagFg).Style(s.NoShrink(true))
				}
				if r.Network {
					chip(pal.Info, pal.InfoSoft, pal.InfoText, locales.PortsNetworkChip()).Style(s.NoShrink(true))
				} else {
					chip(s.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.PortsBindLocal()).Style(s.NoShrink(true))
				}
				iconButton("x", locales.PortsInspectorClose()).OnClick(func() {
					a.portsSelectedKey = ""
					a.Notify()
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
				meta = append(meta, locales.PortsInspectorStartedAgo(ago(startedAt), startedAt.Format("15:04")))
			}
			if r.CPUPercent >= 0.05 || r.MemoryBytes > 0 {
				meta = append(meta, locales.PortsCpuPercent(formatDecimal(r.CPUPercent, 1)))
			}
			if r.MemoryBytes > 0 {
				meta = append(meta, formatBytes(r.MemoryBytes))
			}
			if len(meta) > 0 {
				ui.Text(strings.Join(meta, " · ")).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint))
			}

			canHTTP := !inventory.IsNonHTTPPort(port) && it.httpOpenable && (r.Own || it.hasContainer || it.managedRun != nil)
			hasActions := canHTTP || it.managedRun != nil || it.canDocker || it.canStopDocker || it.stoppable
			if projDir != "" || hasActions {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					if projDir != "" {
						pLabel := filepath.Base(projDir) + " · " + tilde(projDir, a.Home)
						btn := ui.ButtonBase().Key("inspector-open-project").Style(s.Height(podActionHeight), s.Padding(0, 10), s.Radius(8), s.Gap(6), s.Align(s.Center), s.MinWidth(0), s.Shrink(1), s.BorderWidth(1), s.BorderColor(pal.ControlBorder), s.Background(pal.Subtle)).
							Label(locales.OpenProject()).Tooltip(projDir).
							OnClick(func() { a.router.Push(projectPath(projDir)) })
						btn.Style(s.Hover(s.Background(s.Palette.Background)))
						btn.Children(func() {
							ui.Icon(Icon("folder-git-2")).Style(s.Width(13), s.Height(13), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
							clipped(pLabel).Style(s.MinWidth(0), s.FontSize(11.5), s.TextColor(s.Palette.Text))
							ui.Text("›").Style(s.FontSize(12), s.TextColor(pal.TextFaint), s.NoShrink(true), s.SingleLine(true))
						})
					}
					ui.Box().Style(s.Grow(1), s.Height(1))
					if canHTTP {
						kubeIconAction("external-link", locales.PortsOpenBrowser()).
							OnClick(func() { c.OpenURL(openURL) })
						kubeIconAction("activity", locales.ApiInspectorTitle()).
							OnClick(func() {
								a.apiState.inspector.filterTab = 0
								if activeTun != nil && activeTun.PublicURL != "" {
									a.apiState.inspector.filterTab = 2
								}
								a.router.Push(apiInspectorPage)
							})
						if activeTun == nil && portNum > 0 && a.StartTunnel != nil {
							kubeIconAction("arrow-up-right", locales.TunnelShareBtn()).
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
						kubeIconAction("refresh-cw", locales.ProjectScriptsRestart()).
							OnClick(func() { a.restartScript(runCopy) })
					} else if it.restartScript != nil {
						sc := *it.restartScript
						l := r.DatabaseListener
						dir := r.Project
						kubeIconAction("refresh-cw", locales.ProjectScriptsRestart()).
							OnClick(func() { a.RestartProcessFromTray(l, dir, sc, a.RefreshPortsNow) })
					}
					if it.canDocker {
						kubeIconAction("container", locales.OpenInDocker()).
							OnClick(func() { a.openDockerContainer(it.ct.ID, it.ct.Name) })
					}
					switch {
					case it.managedRun != nil:
						runCopy := it.managedRun
						kubeDangerIconAction("square", locales.ProjectScriptsStop()).
							OnClick(func() { a.stopScript(runCopy) })
					case it.canStopDocker:
						ctCopy := it.ct
						kubeDangerIconAction("square", locales.DatabaseStopContainer()).
							OnClick(func() { a.planDockerPortStop(target, ctCopy) })
					case it.stoppable:
						kubeDangerIconAction("square", locales.PortsStop()).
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
			ui.Column().Style(s.Gap(10), s.Padding(14, 16)).Children(func() {
				if activeTun != nil {
					a.activeTunnelStrip("inspector-tun:"+port, *activeTun, false)
				}

				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(strings.ToUpper(locales.PortsInspectorTitle())).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.SingleLine(true))
					ui.Box().Style(s.Grow(1), s.Height(1))
					ui.Box().Style(s.Padding(2, 7), s.Radius(99), s.Background(pal.Subtle)).Children(func() {
						ui.Text(locales.PortsSecretsHidden()).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
					})
				})

				cmdArgv := r.Args
				if len(cmdArgv) == 0 && r.Path != "" {
					cmdArgv = []string{r.Path}
				}
				if len(cmdArgv) > 0 {
					a.inspectorCommandBox("port:"+port+":"+r.PID, redactArgv(cmdArgv), pal.Subtle, 11.5, true)
				}

				ui.Column().Style(s.Gap(6)).Children(func() {
					if hasDom {
						inspectorKV(locales.PortsInspectorDomain(), domURL, true)
					}
					cwd := ""
					if len(r.Dirs) > 0 {
						cwd = r.Dirs[0]
					} else if it.managedRun != nil {
						cwd = it.managedRun.dir
					}
					if cwd != "" {
						inspectorKV(locales.PortsInspectorCwd(), tilde(cwd, a.Home), true)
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
						inspectorKV(locales.PortsInspectorParent(), parentVal, false)
					}

					listenVal := formatListeningDetail(r.Addresses, port, r.Network)
					inspectorKV(locales.PortsInspectorListening(), listenVal, true)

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
						inspectorKV(locales.PortsInspectorLaunch(), launchVal, false)
					}
				})
			})

			// Inline live logs for Hearth-managed scripts.
			if it.managedRun != nil {
				runCopy := it.managedRun
				a.inspectorLogsSection(
					"script:"+runCopy.key,
					locales.PortsInspectorLogsLive(),
					scriptInspectorLogEntries(runCopy.logs.lines),
					func() {
						runCopy.logs.lines = nil
						runCopy.logs.revision++
						a.Notify()
					},
				)
			}
		}
		if innerScroll {
			ui.ScrollView().Key("ports-inspector-scroll").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.Column().Children(body)
			})
		} else {
			body()
		}
	})
}

func (a *App) portForwardInspector(f *portForward, innerScroll bool) {
	c := ui.Current()
	portStr := strconv.Itoa(f.target.Local)
	title := f.target.Name
	if f.target.Context != "" {
		title = f.target.Context + " · " + f.target.Name
	}
	httpURL := listenerURL(portStr)
	canHTTP := !f.stopping && !inventory.IsNonHTTPPort(portStr) && !inventory.IsNonHTTPPort(strconv.Itoa(f.target.Remote))

	outer := ui.Column().Key("port-inspector:"+forwardItemKey(f)).Style(s.Radius(12), s.Overflow(s.Clip), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Divider))
	if innerScroll {
		outer.Style(s.Grow(1), s.MinHeight(0))
	}
	outer.Children(func() {
		ui.Column().Style(s.NoShrink(true), s.Gap(8), s.Padding(14, 16), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(":"+portStr).Style(s.Font(FontMono), s.FontSize(15), s.FontWeight(600), s.NoShrink(true), s.SingleLine(true))
				clipped(title).Style(s.Grow(1), s.MinWidth(0), s.FontSize(14), s.FontWeight(600))
				aiTag("k8s", pal.WarningSoft, pal.WarningText).Style(s.NoShrink(true))
				chip(s.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.PortsBindLocal()).Style(s.NoShrink(true))
				iconButton("x", locales.PortsInspectorClose()).OnClick(func() {
					a.portsSelectedKey = ""
					a.Notify()
				})
			})

			var meta []string
			if f.pod.PID > 0 {
				meta = append(meta, locales.PortsPID(strconv.Itoa(f.pod.PID)))
			}
			if !f.startedAt.IsZero() {
				meta = append(meta, locales.PortsInspectorStartedAgo(ago(f.startedAt), f.startedAt.Format("15:04")))
			}
			if len(meta) > 0 {
				ui.Text(strings.Join(meta, " · ")).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint))
			}

			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				if f.target.Context != "" {
					btn := ui.ButtonBase().Key("inspector-open-cluster").Style(s.Height(podActionHeight), s.Padding(0, 10), s.Radius(8), s.Gap(6), s.Align(s.Center), s.MinWidth(0), s.Shrink(1), s.BorderWidth(1), s.BorderColor(pal.ControlBorder), s.Background(pal.Subtle)).
						Label(f.target.Context).
						OnClick(func() { a.openCluster(f.target.Context) })
					btn.Style(s.Hover(s.Background(s.Palette.Background)))
					btn.Children(func() {
						ui.Icon(Icon("cable")).Style(s.Width(13), s.Height(13), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
						tipIfTruncated(clipped(f.target.Context).Style(s.MinWidth(0), s.FontSize(11.5), s.TextColor(s.Palette.Text)), f.target.Context)
						ui.Text("›").Style(s.FontSize(12), s.TextColor(pal.TextFaint), s.NoShrink(true), s.SingleLine(true))
					})
				}
				ui.Box().Style(s.Grow(1), s.Height(1))
				if canHTTP {
					kubeIconAction("external-link", locales.PortsOpenBrowser()).
						OnClick(func() { c.OpenURL(httpURL) })
				}
				if f.stop != nil && !f.stopping {
					kubeDangerIconAction("square", locales.ProjectScriptsStop()).
						OnClick(func() {
							f.stopping = true
							a.NotifyKube()
							f.stop()
						})
				}
			})
		})

		body := func() {
			ui.Column().Style(s.Gap(10), s.Padding(14, 16)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(strings.ToUpper(locales.PortsInspectorTitle())).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.SingleLine(true))
					ui.Box().Style(s.Grow(1), s.Height(1))
					ui.Box().Style(s.Padding(2, 7), s.Radius(99), s.Background(pal.Subtle)).Children(func() {
						ui.Text(locales.PortsSecretsHidden()).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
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
				a.inspectorCommandBox("fwd:"+portStr, redactArgv(cmdArgs), pal.Subtle, 11.5, true)

				ui.Column().Style(s.Gap(6)).Children(func() {
					inspectorKV(locales.PortsInspectorListening(), formatListeningDetail([]string{"127.0.0.1"}, portStr, false), true)
					dest := f.target.Namespace + "/" + f.target.Kind + "/" + f.target.Name + ":" + strconv.Itoa(f.target.Remote)
					if f.target.Kind == "service" && f.pod.Name != "" {
						dest += " → pod/" + f.pod.Name + ":" + strconv.Itoa(f.pod.Port)
					}
					inspectorKV(locales.PortsInspectorLaunch(), "kubectl port-forward → "+dest, false)
				})
			})

			a.inspectorLogsSection(
				"fwd:"+portStr,
				locales.PortsInspectorForwardLogsLive(),
				forwardInspectorLogEntries(f.logs),
				func() {
					f.logs = nil
					a.NotifyKube()
				},
			)
		}
		if innerScroll {
			ui.ScrollView().Key("ports-inspector-scroll").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.Column().Children(body)
			})
		} else {
			body()
		}
	})
}

func inspectorKV(key, val string, mono bool) {
	ui.Row().Style(s.Gap(10), s.Align(s.Start)).Children(func() {
		ui.Text(key).Style(s.Width(92), s.NoShrink(true), s.FontSize(11.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
		txt := ui.Text(cmp.Or(val, "—")).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11.5), s.TextColor(s.Palette.Text)).Selectable()
		if mono {
			txt.Style(s.Font(FontMono))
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

func (a *App) inspectorLogsSection(key, title string, entries []inspectorLogEntry, onClear func()) {
	c := ui.Current()
	ui.Column().Key("inspector-logs:"+key).Style(s.Gap(8), s.Padding(12, 16, 16, 16), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(strings.ToUpper(title)).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.SingleLine(true))
			ui.Box().Style(s.Grow(1), s.Height(1))
			iconButton("copy", locales.PortsInspectorLogsCopy()).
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
			iconButton("trash-2", locales.PortsInspectorLogsClear()).
				Disabled(len(entries) == 0).OnClick(onClear)
		})

		termBg := s.RGB(22, 21, 19)
		termFg := s.RGB(216, 214, 208)
		termMuted := s.RGB(130, 126, 118)
		termErr := s.RGB(240, 113, 120)
		termWarn := s.RGB(229, 181, 103)
		termGreen := s.RGB(163, 190, 140)
		termBlue := s.RGB(130, 170, 255)

		a.containScroll("inspector-logs:"+key, ui.ScrollView().Key("inspector-logs-scroll:"+key)).Style(s.Height(220), s.Radius(8), s.Overflow(s.Clip), s.Background(termBg)).Children(func() {
			ui.Column().Style(s.Gap(3), s.Padding(10, 12)).Children(func() {
				if len(entries) == 0 {
					ui.Text(locales.PortsInspectorLogsEmpty()).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(termMuted))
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
					ui.Row().Key("log-"+strconv.Itoa(i)).Style(s.Gap(8), s.Align(s.Start)).Children(func() {
						if !e.at.IsZero() {
							ui.Text(e.at.Format("15:04:05")).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(termMuted), s.NoShrink(true), s.SingleLine(true))
						}
						ui.Text(e.text).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(color), s.Grow(1), s.MinWidth(0)).Selectable()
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
	tagBg, tagFg  s.Color
	title         string
	sub           string
	httpURL       string
}
