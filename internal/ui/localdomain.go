package ui

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/localproxy"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/tunnel"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) proposeAfter(p ops.Plan, after func()) {
	a.Propose(p)
	if a.op != nil && !a.op.started && after != nil {
		a.op.after = after
	}
}

// ProjectDomainRoute returns the persisted local domain route for dir, or a
// disabled default route with a slug derived from the folder name.
func (a *App) ProjectDomainRoute(dir string) (store.LocalDomainRoute, bool) {
	key := store.ProjectPathKey(dir)
	for _, r := range a.LocalDomainRoutes {
		if store.ProjectPathKey(r.ProjectPath) == key {
			if r.Slug == "" {
				r.Slug = localproxy.Slugify(filepath.Base(dir))
			}
			return r, true
		}
	}
	return store.LocalDomainRoute{
		ProjectPath: dir,
		Slug:        localproxy.Slugify(filepath.Base(dir)),
	}, false
}

func (a *App) setProjectDomainRoute(route store.LocalDomainRoute) {
	route.Slug = localproxy.Slugify(route.Slug)
	key := store.ProjectPathKey(route.ProjectPath)
	next := slices.Clone(a.LocalDomainRoutes)
	idx := slices.IndexFunc(next, func(r store.LocalDomainRoute) bool {
		return store.ProjectPathKey(r.ProjectPath) == key
	})
	if idx >= 0 {
		next[idx] = route
	} else {
		next = append(next, route)
	}
	a.LocalDomainRoutes = next
	a.savePreferences()
	if a.ReconcileLocalProxy != nil {
		a.ReconcileLocalProxy()
	}
	a.Notify()
}

// effectiveProxyDisplay returns the HTTPS port and whether the port suffix
// should be omitted in user-facing URLs.
func (a *App) effectiveProxyDisplay() (httpsPort int, displayStandard bool) {
	if a.LocalProxyStatus.Running {
		return a.LocalProxyStatus.HTTPSPort, a.LocalProxyStatus.DisplayStandard
	}
	if a.LocalProxyStandard && ((a.LocalDomainSystem.StandardPortsReady && !a.LocalDomainSystem.StandardPortsNeedRestart) || !a.LocalDomainSystem.StandardPortsNeedElevation) {
		return localproxy.StandardHTTPSPort, true
	}
	return localproxy.DefaultHTTPSPort, false
}

// LocalDomainURLForRoute formats the user-facing HTTPS URL for route.
func (a *App) LocalDomainURLForRoute(route store.LocalDomainRoute) string {
	httpsPort, standard := a.effectiveProxyDisplay()
	return localproxy.FormatURL(route.Slug, a.LocalDomainZone, httpsPort, standard)
}

// ResolveProjectRoute computes the live localproxy.Route (including current
// target port) for one project.
func (a *App) ResolveProjectRoute(p projects.Project, cfg store.LocalDomainRoute) localproxy.Route {
	name := filepath.Base(p.Dir)
	slug := cfg.Slug
	if slug == "" {
		slug = localproxy.Slugify(name)
	}
	r := localproxy.Route{
		Slug:        localproxy.Slugify(slug),
		Zone:        localproxy.NormalizeZone(a.LocalDomainZone),
		ProjectPath: p.Dir,
		ProjectName: name,
	}
	allPorts := a.portRows()

	switch cfg.TargetKind {
	case "port":
		if cfg.TargetPort > 0 && cfg.TargetPort <= 65535 {
			r.TargetPort = cfg.TargetPort
			r.TargetLabel = locales.LocalDomainTargetFixed(strconv.Itoa(cfg.TargetPort))
		}
		return r
	case "script":
		if port, label := a.resolveScriptPort(p.Dir, cfg.TargetName, allPorts); port > 0 {
			r.TargetPort = port
			r.TargetLabel = label
		} else if cfg.TargetName != "" {
			r.TargetLabel = cfg.TargetName + " · " + locales.LocalDomainTargetStopped()
		}
		return r
	case "compose":
		if port, label := a.resolveComposePort(p, cfg.TargetName); port > 0 {
			r.TargetPort = port
			r.TargetLabel = label
		} else if cfg.TargetName != "" {
			r.TargetLabel = cfg.TargetName + " · " + locales.LocalDomainTargetStopped()
		}
		return r
	}

	// Auto resolution: managed script -> project dev-server listener -> Compose -> K8s forward.
	if port, label := a.resolveScriptPort(p.Dir, "", allPorts); port > 0 {
		r.TargetPort = port
		r.TargetLabel = label
		return r
	}
	var extEntries []devServerEntry
	for _, row := range allPorts {
		if row.Project != p.Dir || a.isManagedForwardListener(row.DatabaseListener) {
			continue
		}
		cls := a.classifyPortRow(row)
		if !a.portHTTPOpenable(p.Dir, row.Port, cls) {
			continue
		}
		extEntries = append(extEntries, devServerEntry{row: row, cls: cls})
	}
	if len(extEntries) > 0 {
		primary, _, _, _, _, _, _ := summarizeDevServerEntries(extEntries)
		if port, err := strconv.Atoi(primary.Port); err == nil && port > 0 {
			r.TargetPort = port
			r.TargetLabel = primary.Process + " (:" + primary.Port + ")"
			return r
		}
	}
	if port, label := a.resolveComposePort(p, ""); port > 0 {
		r.TargetPort = port
		r.TargetLabel = label
		return r
	}
	if link, ok := a.KubeLinks[p.Dir]; ok {
		for _, f := range a.forwards {
			if f.ended || f.target.Context != link.Context || f.target.Local <= 0 {
				continue
			}
			ps := strconv.Itoa(f.target.Local)
			if inventory.IsNonHTTPPort(ps) {
				continue
			}
			r.TargetPort = f.target.Local
			r.TargetLabel = f.target.Name + " (:" + ps + ")"
			return r
		}
	}
	return r
}

func (a *App) resolveScriptPort(dir, wantName string, allPorts []portRow) (int, string) {
	for _, run := range a.scriptRuns {
		if !run.running || run.dir != dir {
			continue
		}
		if wantName != "" && run.script.Name != wantName {
			continue
		}
		sum := a.summarizeScriptListeners(a.scriptListeners(run, allPorts))
		if sum.suppressedCompanion {
			continue
		}
		portStr := sum.firstHTTPPort
		if portStr == "" {
			portStr = sum.firstPort
		}
		if port, err := strconv.Atoi(portStr); err == nil && port > 0 {
			return port, run.script.Name + " (:" + portStr + ")"
		}
	}
	return 0, ""
}

func (a *App) resolveComposePort(p projects.Project, wantService string) (int, string) {
	for _, ct := range a.projectComposeContainers(p) {
		svc := ct.ComposeService
		if svc == "" {
			svc = ct.Name
		}
		if wantService != "" && svc != wantService && ct.Name != wantService {
			continue
		}
		for _, hp := range ct.Ports {
			if hp == "" || inventory.IsNonHTTPPort(hp) {
				continue
			}
			if port, err := strconv.Atoi(hp); err == nil && port > 0 {
				return port, svc + " (:" + hp + ")"
			}
		}
	}
	return 0, ""
}

// ResolvedLocalProxyRoutes builds the current active routing table from enabled
// project routes so host reconciliation and UI always stay in sync.
func (a *App) ResolvedLocalProxyRoutes() []localproxy.Route {
	if len(a.LocalDomainRoutes) == 0 {
		return nil
	}
	byKey := make(map[string]projects.Project, len(a.Projects))
	for _, p := range a.Projects {
		byKey[store.ProjectPathKey(p.Dir)] = p
	}
	var out []localproxy.Route
	for _, cfg := range a.LocalDomainRoutes {
		if !cfg.Enabled {
			continue
		}
		p, ok := byKey[store.ProjectPathKey(cfg.ProjectPath)]
		if !ok {
			p = projects.Project{
				Dir: cfg.ProjectPath,
			}
		}
		out = append(out, a.ResolveProjectRoute(p, cfg))
	}
	return out
}

// EnabledTestHosts returns the list of active *.test hostnames for hosts-file syncing.
func (a *App) EnabledTestHosts() []string {
	var hosts []string
	for _, cfg := range a.LocalDomainRoutes {
		if !cfg.Enabled {
			continue
		}
		hosts = append(hosts, localproxy.Host(cfg.Slug, localproxy.ZoneTest))
	}
	return hosts
}

// LocalDomainForPort finds an enabled local domain route targeting port
// (preferring routes belonging to projectDir when provided).
func (a *App) LocalDomainForPort(port int, projectDir string) (fullURL, host string, ok bool) {
	if port <= 0 {
		return "", "", false
	}
	routes := a.ResolvedLocalProxyRoutes()
	httpsPort, standard := a.effectiveProxyDisplay()
	var fallback *localproxy.Route
	wantKey := store.ProjectPathKey(projectDir)
	for i := range routes {
		r := &routes[i]
		if r.TargetPort != port {
			continue
		}
		if wantKey != "" && store.ProjectPathKey(r.ProjectPath) == wantKey {
			return localproxy.FormatURL(r.Slug, r.Zone, httpsPort, standard), r.Host(), true
		}
		if fallback == nil {
			fallback = r
		}
	}
	if fallback != nil {
		return localproxy.FormatURL(fallback.Slug, fallback.Zone, httpsPort, standard), fallback.Host(), true
	}
	return "", "", false
}

// TunnelForPort returns the active preview tunnel targeting port, if any.
func (a *App) TunnelForPort(port int) *tunnel.Tunnel {
	if port <= 0 {
		return nil
	}
	for i := range a.ActiveTunnels {
		if a.ActiveTunnels[i].LocalPort == port {
			t := a.ActiveTunnels[i]
			return &t
		}
	}
	return nil
}

// TunnelForProject returns the first active preview tunnel associated with projectDir.
func (a *App) TunnelForProject(projectDir string) *tunnel.Tunnel {
	if projectDir == "" {
		return nil
	}
	wantKey := store.ProjectPathKey(projectDir)
	for i := range a.ActiveTunnels {
		if a.ActiveTunnels[i].ProjectPath != "" && store.ProjectPathKey(a.ActiveTunnels[i].ProjectPath) == wantKey {
			t := a.ActiveTunnels[i]
			return &t
		}
	}
	return nil
}

func (a *App) openTunnelDialog(port int, projectPath, projectName, targetLabel string) {
	if port <= 0 {
		return
	}
	a.tunnelDialogPort = port
	a.tunnelDialogProjectPath = projectPath
	a.tunnelDialogProjectName = projectName
	a.tunnelDialogTargetLabel = targetLabel
	a.tunnelDialogErr = ""
	a.tunnelDialogProvider = ""
	for _, p := range a.TunnelProviders {
		if p.Installed {
			a.tunnelDialogProvider = p.ID
			break
		}
	}
	if a.tunnelDialogProvider == "" {
		a.tunnelDialogProvider = tunnel.ProviderCloudflared
	}
	a.tunnelDialogOpen = true
	a.Notify()
}

// projectLocalDomainCard renders the compact Local Domain & Preview Tunnel card
// on the Project Run tab (Sketch Frame 218).
func (a *App) projectLocalDomainCard(p projects.Project) {
	c := ui.Current()
	enabledSig := boundSignal(func() bool {
		a.readGeneral()
		cfg, _ := a.ProjectDomainRoute(p.Dir)
		return cfg.Enabled
	}, func(v bool) {
		cfg, _ := a.ProjectDomainRoute(p.Dir)
		cfg.Enabled = v
		if cfg.Slug == "" {
			cfg.Slug = localproxy.Slugify(filepath.Base(p.Dir))
		}
		a.setProjectDomainRoute(cfg)
	})

	ui.Column().Key("project-local-domain:"+p.Dir).Style(s.Radius(12), s.Overflow(s.Clip), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Divider)).Children(func() {
		// Top row: globe icon, title/URL, TLS badge, actions, toggle.
		ui.Row().Style(s.Gap(10), s.Padding(12, 14), s.MinHeight(50), s.Align(s.Center), s.Wrap(true)).Children(func() {
			entityTile("lucide/globe", 28)
			ui.Column().Style(s.Grow(1), s.MinWidth(160), s.Gap(2)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Text(locales.LocalDomainTitle()).Style(s.FontSize(13.5), s.FontWeight(600), s.SingleLine(true))
					ui.Dynamic(func() {
						a.readGeneral()
						if !enabledSig.Get() {
							return
						}
						if a.LocalCATrust.Trusted {
							chip(s.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.LocalDomainTLSTrusted()).Style(s.NoShrink(true))
						} else if a.CertsDir != "" {
							btn := ui.ButtonBase().Key("domain-trust-ca-pill").Style(s.Direction(s.Horizontal), s.Gap(5), s.Height(22), s.Padding(0, 8), s.Radius(99), s.Align(s.Center), s.Background(pal.WarningSoft)).Label(locales.LocalDomainCATrustBtn()).
								OnClick(func() { a.proposeTrustCA() })
							btn.Children(func() {
								ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Warning), s.NoShrink(true))
								ui.Text(locales.LocalDomainTLSUntrusted()).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(pal.WarningText), s.SingleLine(true))
							})
						} else {
							chip(s.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.LocalDomainTLSUntrusted()).Style(s.NoShrink(true))
						}
					})
				})
				ui.Dynamic(func() {
					a.readGeneral()
					a.readSnap()
					a.readDocker()
					if !enabledSig.Get() {
						ui.Text(locales.LocalDomainEnableHint()).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint))
						return
					}
					cfg, _ := a.ProjectDomainRoute(p.Dir)
					resolved := a.ResolveProjectRoute(p, cfg)
					domainURL := a.LocalDomainURLForRoute(cfg)
					subText := domainURL
					if resolved.TargetPort > 0 && resolved.TargetLabel != "" {
						subText += "  →  " + resolved.TargetLabel
					} else if resolved.TargetPort == 0 {
						subText += "  ·  " + locales.LocalDomainTargetStopped()
					}
					httpsPort, displayStandard := a.effectiveProxyDisplay()
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						clippedTip(subText, FontMono, 11.5, 0).Style(s.TextColor(s.Palette.TextMuted), s.MinWidth(0))
						if !displayStandard {
							tip := locales.LocalDomainRemovePortHint(strconv.Itoa(httpsPort))
							btn := ui.ButtonBase().Key("domain-remove-port-settings").Style(
								s.Width(20), s.Height(20), s.Radius(5), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
								s.TextColor(pal.TextFaint),
								s.Hover(s.Background(pal.Muted), s.TextColor(s.Palette.Text)),
								colorFade,
							).Label(tip).Tooltip(tip).OnClick(func() { a.openLocalDomainSettings() })
							btn.Children(func() {
								ui.Icon(Icon("settings")).Style(s.Width(12), s.Height(12))
							})
						}
					})
				})
			})

			ui.Dynamic(func() {
				a.readGeneral()
				a.readSnap()
				a.readDocker()
				if !enabledSig.Get() {
					return
				}
				cfg, _ := a.ProjectDomainRoute(p.Dir)
				resolved := a.ResolveProjectRoute(p, cfg)
				domainURL := a.LocalDomainURLForRoute(cfg)
				activeTun := a.TunnelForPort(resolved.TargetPort)
				if activeTun == nil {
					activeTun = a.TunnelForProject(p.Dir)
				}
				ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					subtleSquareIconButton("domain-copy", "copy", locales.LocalDomainCopy(), rowControlHeight, func() {
						c.WriteClipboard(domainURL)
						c.Toast(locales.LocalDomainCopied())
					})
					subtleSquareIconButton("domain-open", "external-link", locales.LocalDomainOpen(), rowControlHeight, func() {
						c.OpenURL(domainURL)
					})
					if resolved.TargetPort > 0 && activeTun == nil && a.StartTunnel != nil {
						subtleSquareIconButton("domain-share", "arrow-up-right", locales.TunnelShareBtn(), rowControlHeight, func() {
							a.openTunnelDialog(resolved.TargetPort, p.Dir, filepath.Base(p.Dir), resolved.TargetLabel)
						})
					}
				})
			})

			toggle("project-domain-toggle", enabledSig).Label(locales.LocalDomainTitle())
		})

		ui.Show(enabledSig.Get, func() {
			// Target selector row when domain is enabled.
			a.projectDomainTargetRow(p)

			// Proxy bind error banner if any.
			ui.Show(func() bool {
				a.readGeneral()
				return a.LocalProxyStatus.Error != ""
			}, func() {
				ui.Row().Style(s.Padding(8, 14), s.Gap(8), s.Align(s.Center), s.Background(pal.WarningSoft), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
					ui.Icon(Icon("triangle-alert")).Style(s.Width(13), s.Height(13), s.TextColor(pal.WarningText), s.NoShrink(true))
					ui.Text(func() string {
						a.readGeneral()
						return locales.LocalDomainProxyError(a.LocalProxyStatus.Error)
					}).Style(s.FontSize(11.5), s.TextColor(pal.WarningText))
				})
			})

			// Active public preview tunnel strip (amber highlight) if running for this project.
			ui.Dynamic(func() {
				a.readGeneral()
				a.readSnap()
				a.readDocker()
				cfg, _ := a.ProjectDomainRoute(p.Dir)
				resolved := a.ResolveProjectRoute(p, cfg)
				activeTun := a.TunnelForPort(resolved.TargetPort)
				if activeTun == nil {
					activeTun = a.TunnelForProject(p.Dir)
				}
				if activeTun != nil {
					a.activeTunnelStrip("proj-tun:"+p.Dir, *activeTun, true)
				}
			})
		})
	})
}

func (a *App) projectDomainTargetRow(p projects.Project) {
	type targetOpt struct {
		kind  string
		name  string
		label string
	}

	buildOpts := func() ([]targetOpt, []string, string) {
		cfg, _ := a.ProjectDomainRoute(p.Dir)
		resolved := a.ResolveProjectRoute(p, cfg)
		autoLabel := locales.LocalDomainTargetAutoEmpty()
		if cfg.TargetKind == "" && resolved.TargetLabel != "" {
			autoLabel = locales.LocalDomainTargetAuto(resolved.TargetLabel)
		}
		opts := []targetOpt{{kind: "", name: "", label: autoLabel}}
		seenScript := map[string]bool{}
		for _, sc := range p.Scripts {
			if sc.Name == "" || seenScript[sc.Name] {
				continue
			}
			seenScript[sc.Name] = true
			opts = append(opts, targetOpt{kind: "script", name: sc.Name, label: sc.Name})
		}
		seenCompose := map[string]bool{}
		for _, ct := range a.projectAllComposeContainers(p) {
			svc := ct.ComposeService
			if svc == "" {
				svc = ct.Name
			}
			if svc == "" || seenCompose[svc] {
				continue
			}
			seenCompose[svc] = true
			opts = append(opts, targetOpt{kind: "compose", name: svc, label: "Compose · " + svc})
		}
		fixedOptLabel := locales.LocalDomainTargetFixed("…")
		if cfg.TargetKind == "port" && cfg.TargetPort > 0 {
			fixedOptLabel = locales.LocalDomainTargetFixed(strconv.Itoa(cfg.TargetPort))
		}
		opts = append(opts, targetOpt{kind: "port", name: "", label: fixedOptLabel})

		labels := make([]string, len(opts))
		current := opts[0].label
		for i, o := range opts {
			labels[i] = o.label
			if o.kind == cfg.TargetKind && (o.kind == "" || o.kind == "port" || o.name == cfg.TargetName) {
				current = o.label
			}
		}
		return opts, labels, current
	}

	currentSig := boundSignal(func() string {
		a.readGeneral()
		a.readSnap()
		a.readDocker()
		_, _, cur := buildOpts()
		return cur
	}, func(chosenLabel string) {
		opts, labels, _ := buildOpts()
		idx := slices.Index(labels, chosenLabel)
		if idx < 0 || idx >= len(opts) {
			return
		}
		chosen := opts[idx]
		cfg, _ := a.ProjectDomainRoute(p.Dir)
		resolved := a.ResolveProjectRoute(p, cfg)
		next := cfg
		next.TargetKind = chosen.kind
		next.TargetName = chosen.name
		if chosen.kind == "port" && next.TargetPort <= 0 {
			if resolved.TargetPort > 0 {
				next.TargetPort = resolved.TargetPort
			} else {
				next.TargetPort = 3000
			}
		}
		a.setProjectDomainRoute(next)
	})

	isPortKind := func() bool {
		a.readGeneral()
		cfg, _ := a.ProjectDomainRoute(p.Dir)
		return cfg.TargetKind == "port"
	}

	ui.Row().Style(s.Gap(10), s.Padding(8, 14), s.Align(s.Center), s.Wrap(true), s.BorderColor(pal.Line), s.Background(s.Palette.Background), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Text(locales.LocalDomainTargetLabel()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
		styledSelect(currentSig, func() []string {
			a.readGeneral()
			a.readSnap()
			a.readDocker()
			_, labels, _ := buildOpts()
			return labels
		}).Label(locales.LocalDomainTargetLabel()).Style(s.Width(210), s.Height(28))

		ui.Show(isPortKind, func() {
			if a.domainFixedPortInputs == nil {
				a.domainFixedPortInputs = map[string]string{}
			}
			if _, ok := a.domainFixedPortInputs[p.Dir]; !ok {
				cfg, _ := a.ProjectDomainRoute(p.Dir)
				if cfg.TargetPort > 0 {
					a.domainFixedPortInputs[p.Dir] = strconv.Itoa(cfg.TargetPort)
				} else {
					a.domainFixedPortInputs[p.Dir] = "3000"
				}
			}
			portSig := boundSignal(func() string {
				a.readGeneral()
				return a.domainFixedPortInputs[p.Dir]
			}, func(v string) {
				if a.domainFixedPortInputs == nil {
					a.domainFixedPortInputs = map[string]string{}
				}
				a.domainFixedPortInputs[p.Dir] = v
			})
			applyPort := func() {
				raw := strings.TrimSpace(portSig.Peek())
				cfg, _ := a.ProjectDomainRoute(p.Dir)
				if port, err := strconv.Atoi(raw); err == nil && port > 0 && port <= 65535 && port != cfg.TargetPort {
					next := cfg
					next.TargetPort = port
					a.setProjectDomainRoute(next)
				}
			}
			ui.TextInput(portSig).
				Placeholder("3000").
				OnChange(applyPort).
				OnSubmit(applyPort).
				Key("domain-port-in:"+p.Dir).
				Style(s.Width(84), s.Height(28)).
				Label("Port")
		})

		ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(1))
		ui.Show(func() bool {
			a.readGeneral()
			return a.LocalProxyStatus.Running
		}, func() {
			ui.Text(func() string {
				a.readGeneral()
				addr := a.LocalProxyStatus.HTTPSAddr
				if addr == "" && a.LocalProxyStatus.HTTPSPort > 0 {
					addr = "127.0.0.1:" + strconv.Itoa(a.LocalProxyStatus.HTTPSPort)
				}
				return locales.LocalDomainProxyRunning(addr)
			}).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
		})
	})
}

// activeTunnelStrip renders a high-visibility amber strip for a running or
// starting public preview tunnel with 1-click copy, open, and stop controls.
func (a *App) activeTunnelStrip(key string, tun tunnel.Tunnel, topBorder bool) {
	c := ui.Current()
	row := ui.Row().Key(key).Style(s.Gap(8), s.Padding(9, 14), s.Align(s.Center), s.Background(pal.WarningSoft))
	if topBorder {
		row.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.Line))
	} else {
		row.Style(s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Warning.Alpha(0.35)))
	}
	row.Children(func() {
		chip(s.Palette.Warning, s.Palette.Background, pal.WarningText, locales.TunnelPublicBadge()).Style(s.NoShrink(true))
		ui.Text(string(tun.Provider)).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.WarningText), s.SingleLine(true), s.NoShrink(true))
		switch tun.State {
		case tunnel.StateRunning:
			clippedTip(tun.PublicURL, FontMono, 11.5, 0).Style(s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.Text))
		case tunnel.StateError:
			clippedTip(tun.Error, "", 11.5, 0).Style(s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.Danger))
		default:
			clipped(locales.TunnelStarting()).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11.5), s.TextColor(pal.WarningText))
		}
		if tun.PublicURL != "" {
			u := tun.PublicURL
			subtleSquareIconButton(key+"-copy", "copy", locales.LocalDomainCopy(), 26, func() {
				c.WriteClipboard(u)
				c.Toast(locales.LocalDomainCopied())
			})
			subtleSquareIconButton(key+"-open", "external-link", locales.LocalDomainOpen(), 26, func() {
				c.OpenURL(u)
			})
		}
		if a.StopTunnel != nil {
			id := tun.ID
			ui.Button(locales.TunnelStopBtn()).Key(key+"-stop").Style(s.Height(26), s.Padding(0, 10)).OnClick(func() {
				a.StopTunnel(id)
			})
		}
	})
}

// tunnelShareDialog renders the confirmation dialog shown before opening a
// public internet tunnel (Sketch Frame 219).
func (a *App) tunnelShareDialog() {
	c := ui.Current()
	openSig := boundSignal(func() bool {
		a.readGeneral()
		return a.tunnelDialogOpen
	}, func(v bool) {
		a.tunnelDialogOpen = v
		a.Notify()
	})

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		closeDlg := func() {
			a.tunnelDialogOpen = false
			a.Notify()
		}

		resolveProviders := func() ([]tunnel.ProviderInfo, *tunnel.ProviderInfo) {
			providers := a.TunnelProviders
			if len(providers) == 0 {
				for _, id := range tunnel.AllProviders {
					providers = append(providers, tunnel.ProviderInfo{ID: id})
				}
			}
			var selectedInfo *tunnel.ProviderInfo
			for i := range providers {
				if providers[i].ID == a.tunnelDialogProvider && providers[i].Installed {
					selectedInfo = &providers[i]
					break
				}
			}
			if selectedInfo == nil {
				for i := range providers {
					if providers[i].Installed {
						a.tunnelDialogProvider = providers[i].ID
						selectedInfo = &providers[i]
						break
					}
				}
			}
			return providers, selectedInfo
		}

		styleDialogPanel(backdrop, panel, 452)

		ui.Column().Children(func() {
			ui.Row().Style(s.Padding(16, dialogPadX, 14, dialogPadX), s.Gap(10), s.Align(s.Center), s.Width(s.Fill), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text(locales.TunnelDialogTitle()).Style(s.FontSize(dialogTitlePx), s.FontWeight(600))
					chip(s.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.TunnelPublicBadge()).Style(s.NoShrink(true))
				})
				dialogCloseButton("tunnel-x", locales.OpClose(), closeDlg)
			})
			ui.Column().Style(s.Gap(12), s.Padding(16, dialogPadX)).Children(func() {
				// Explicit public exposure warning showing the exact local port.
				ui.Row().Style(s.Gap(10), s.Padding(10, 12), s.Radius(8), s.Background(pal.WarningSoft), s.BorderWidth(1), s.BorderColor(s.Palette.Warning.Alpha(0.3)), s.Align(s.Start)).Children(func() {
					ui.Icon(Icon("triangle-alert")).Style(s.Width(15), s.Height(15), s.TextColor(pal.WarningText), s.NoShrink(true))
					ui.Text(locales.TunnelDialogWarning(strconv.Itoa(a.tunnelDialogPort))).
						Style(s.FontSize(12), s.TextColor(pal.WarningText), s.Grow(1), s.MinWidth(0))
				})

				ui.Text(locales.TunnelDialogProvider()).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))

				ui.Dynamic(func() {
					a.readGeneral()
					a.readSnap()
					providers, selectedInfo := resolveProviders()

					ui.Column().Style(s.Gap(6)).Children(func() {
						for _, p := range providers {
							prov := p
							if prov.Installed {
								active := a.tunnelDialogProvider == prov.ID
								row := ui.ButtonBase().Key("tun-prov:"+string(prov.ID)).Style(
									s.Direction(s.Horizontal), s.Gap(10), s.Padding(9, 12), s.Radius(8),
									s.Align(s.Center), s.BorderWidth(1), colorFade,
								).Label(string(prov.ID)).
									OnClick(func() {
										a.tunnelDialogProvider = prov.ID
										a.Notify()
									})
								if active {
									row.Style(s.Background(pal.AccentSoft), s.BorderColor(Accent))
								} else {
									row.Style(s.Background(pal.Subtle), s.BorderColor(pal.Line), s.Hover(s.Background(pal.Muted)))
								}
								row.Children(func() {
									ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
										ui.Text(string(prov.ID)).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true))
										ui.Text(tunnelProviderDesc(prov.ID)).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
									})
									aiTag(locales.TunnelProviderInstalled(), pal.SuccessSoft, pal.SuccessText).Style(s.NoShrink(true))
								})
								continue
							}
							plan, canInstall := a.tunnelProviderInstallPlan(prov.ID)
							dlURL := ops.TunnelProviderDownloadURL(prov.ID)
							ui.Row().Key("tun-prov:"+string(prov.ID)).Style(s.Gap(10), s.Padding(9, 12), s.Radius(8), s.Align(s.Center), s.BorderWidth(1), s.Background(pal.Subtle), s.BorderColor(pal.Line)).Children(func() {
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
									ui.Text(string(prov.ID)).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
									ui.Text(tunnelProviderDesc(prov.ID)).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint))
								})
								ui.Text(locales.TunnelProviderMissing()).Style(s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true), s.NoShrink(true))
								switch {
								case canInstall:
									installPlan := plan
									iconButton("download", installPlan.Title).OnClick(func() {
										closeDlg()
										a.proposeAfter(installPlan, func() {
											if a.RefreshLocalDomainStatus != nil {
												a.RefreshLocalDomainStatus()
											}
										})
									})
								case dlURL != "":
									u := dlURL
									iconButton("external-link", locales.TunnelProviderDownload()).OnClick(func() {
										c.OpenURL(u)
									})
								}
							})
						}
					})

					if selectedInfo == nil {
						ui.Text(locales.TunnelDialogNoProvider()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					}
				})

				ui.Show(func() bool {
					a.readGeneral()
					return a.tunnelDialogErr != ""
				}, func() {
					ui.Text(func() string {
						a.readGeneral()
						return a.tunnelDialogErr
					}).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
				})
			})

			dialogFooter(func() {
				ui.Button(locales.Cancel()).Key("tunnel-cancel").Style(s.Height(controlHeight)).OnClick(closeDlg)
				ui.PrimaryButton(locales.TunnelDialogOpenBtn()).Key("tunnel-open-confirm").Style(s.Height(controlHeight)).
					Disabled(func() bool {
						a.readGeneral()
						_, selectedInfo := resolveProviders()
						return selectedInfo == nil || a.StartTunnel == nil
					}).OnClick(func() {
					_, selectedInfo := resolveProviders()
					if selectedInfo == nil || a.StartTunnel == nil {
						return
					}
					err := a.StartTunnel(tunnel.StartRequest{
						Provider:    selectedInfo.ID,
						Binary:      selectedInfo.Binary,
						LocalPort:   a.tunnelDialogPort,
						ProjectPath: a.tunnelDialogProjectPath,
						ProjectName: a.tunnelDialogProjectName,
						TargetLabel: a.tunnelDialogTargetLabel,
					})
					if err != nil {
						a.tunnelDialogErr = err.Error()
						a.Notify()
						return
					}
					closeDlg()
				})
			})
		})
	})
}

func tunnelProviderDesc(id tunnel.Provider) string {
	switch id {
	case tunnel.ProviderCloudflared:
		return locales.TunnelProviderCloudflaredDesc()
	case tunnel.ProviderNgrok:
		return locales.TunnelProviderNgrokDesc()
	case tunnel.ProviderTailscale:
		return locales.TunnelProviderTailscaleDesc()
	default:
		return ""
	}
}

func (a *App) tunnelProviderInstallPlan(provider tunnel.Provider) (ops.Plan, bool) {
	if a.Snapshot == nil {
		return ops.Plan{}, false
	}
	st, ok := a.Snapshot.Tool("packages")
	if !ok {
		return ops.Plan{}, false
	}
	for _, m := range st.PackageManagers {
		if p, ok := ops.TunnelProviderInstallPlan(provider, m, a.reread(m)); ok {
			return p, true
		}
	}
	return ops.Plan{}, false
}

func (a *App) openLocalDomainSettings() {
	a.settingsTab = settingsTabDomains
	a.Notify()
	a.Go(settings.path)
}

func (a *App) settingsDomainsTab() {
	ui.Column().Key("settings-tab-domains").Style(s.Gap(20)).Children(func() {
		a.settingsLocalDomainsCard()
	})
}

// settingsLocalDomainsCard renders the "Local domains & HTTPS" card in
// Settings -> Domains.
func (a *App) settingsLocalDomainsCard() {
	ui.Dynamic(func() {
		a.readGeneral()

		settingsSection("settings-sec-localdomains", locales.LocalDomainSettingsTitle(), "", nil, func(b *settingsCardBuilder) {
			// Row 1: Reverse proxy status.
			proxyHint := locales.LocalDomainProxyIdle()
			if a.LocalProxyStatus.Error != "" {
				proxyHint = locales.LocalDomainProxyError(a.LocalProxyStatus.Error)
			} else if a.LocalProxyStatus.Running {
				addr := a.LocalProxyStatus.HTTPSAddr
				if a.LocalProxyStatus.DisplayStandard {
					addr = "127.0.0.1:443"
				} else if addr == "" && a.LocalProxyStatus.HTTPSPort > 0 {
					addr = "127.0.0.1:" + strconv.Itoa(a.LocalProxyStatus.HTTPSPort)
				}
				proxyHint = locales.LocalDomainProxyRunning(addr)
			}
			b.row("settings-ld-proxy", locales.LocalDomainProxyLabel(), proxyHint, func() {
				if a.LocalProxyStatus.Running {
					chip(s.Palette.Success, pal.SuccessSoft, pal.SuccessText, strconv.Itoa(a.LocalProxyStatus.RouteCount)).Style(s.NoShrink(true))
				} else if a.LocalProxyStatus.Error != "" {
					chip(s.Palette.Warning, pal.WarningSoft, pal.WarningText, "!").Style(s.NoShrink(true))
				}
			})

			// Row 2: Root CA trust status + Trust/Remove button.
			caHint := locales.LocalDomainCAUntrusted()
			if a.LocalCATrust.Trusted {
				caHint = locales.LocalDomainCATrusted()
			}
			b.row("settings-ld-ca", locales.LocalDomainCALabel(), caHint, func() {
				if a.CertsDir == "" {
					return
				}
				if a.LocalCATrust.Trusted {
					ui.Button(locales.LocalDomainCARemoveBtn()).Key("settings-ca-remove").Style(s.Height(controlHeight), s.TextColor(pal.DangerText), s.NoShrink(true)).OnClick(func() {
						a.proposeUntrustCA()
					})
				} else {
					ui.Button(locales.LocalDomainCATrustBtn()).Key("settings-ca-trust").Style(s.Height(controlHeight), s.NoShrink(true)).OnClick(func() {
						a.proposeTrustCA()
					})
				}
			})

			// Row 3: Standard ports 80 / 443.
			portsActive := a.LocalProxyStandard && ((a.LocalDomainSystem.StandardPortsReady && !a.LocalDomainSystem.StandardPortsNeedRestart) || !a.LocalDomainSystem.StandardPortsNeedElevation)
			portsHint := locales.LocalDomainPortsHighHint(strconv.Itoa(localproxy.DefaultHTTPPort), strconv.Itoa(localproxy.DefaultHTTPSPort))
			if portsActive {
				portsHint = locales.LocalDomainPortsStandardHint()
			} else if a.LocalProxyStandard && a.LocalDomainSystem.StandardPortsReady && a.LocalDomainSystem.StandardPortsNeedRestart {
				portsHint = locales.LocalDomainPortsRestartHint()
			}
			b.row("settings-ld-ports", locales.LocalDomainPortsLabel(), portsHint, func() {
				if !a.LocalDomainSystem.StandardPortsNeedElevation {
					toggleAction("settings-ld-ports-toggle", func() bool {
						a.readGeneral()
						return a.LocalProxyStandard
					}, func(val bool) {
						a.LocalProxyStandard = val
						a.savePreferences()
						if a.ReconcileLocalProxy != nil {
							a.ReconcileLocalProxy()
						}
						a.Notify()
					}).Label(locales.LocalDomainPortsLabel())
					return
				}
				if a.LocalDomainSystem.StandardPortsReady && a.LocalProxyStandard {
					ui.Button(locales.LocalDomainPortsResetBtn()).Key("settings-ports-reset").Style(s.Height(controlHeight), s.NoShrink(true)).OnClick(func() {
						plan := ops.RemoveStandardPortsPlan(a.Runner, a.HearthExecutable)
						a.proposeAfter(plan, func() {
							a.LocalProxyStandard = false
							a.savePreferences()
							if a.RefreshLocalDomainStatus != nil {
								a.RefreshLocalDomainStatus()
							}
							if a.ReconcileLocalProxy != nil {
								a.ReconcileLocalProxy()
							}
							a.Notify()
						})
					})
				} else {
					ui.Button(locales.LocalDomainPortsSetupBtn()).Key("settings-ports-setup").Style(s.Height(controlHeight), s.NoShrink(true)).OnClick(func() {
						if a.LocalDomainSystem.StandardPortsReady {
							a.LocalProxyStandard = true
							a.savePreferences()
							if a.ReconcileLocalProxy != nil {
								a.ReconcileLocalProxy()
							}
							a.Notify()
							return
						}
						plan := ops.SetupStandardPortsPlan(a.Runner, a.HearthExecutable, localproxy.DefaultHTTPPort, localproxy.DefaultHTTPSPort)
						a.proposeAfter(plan, func() {
							a.LocalProxyStandard = true
							a.savePreferences()
							if a.RefreshLocalDomainStatus != nil {
								a.RefreshLocalDomainStatus()
							}
							if a.ReconcileLocalProxy != nil {
								a.ReconcileLocalProxy()
							}
							a.Notify()
						})
					})
				}
			})

			// Row 4: Domain zone (.localhost vs .test).
			zone := localproxy.NormalizeZone(a.LocalDomainZone)
			zoneHint := locales.LocalDomainZoneLocalhostHint()
			if zone == localproxy.ZoneTest {
				if a.LocalDomainSystem.TestZoneReady {
					zoneHint = locales.LocalDomainZoneTestReady()
				} else {
					zoneHint = locales.LocalDomainZoneTestNeedsSetup()
				}
			}
			b.row("settings-ld-zone", locales.LocalDomainZoneLabel(), zoneHint, func() {
				zoneChoices := []string{".localhost", ".test"}
				zoneSig := boundSignal(func() string {
					a.readGeneral()
					if localproxy.NormalizeZone(a.LocalDomainZone) == localproxy.ZoneTest {
						return ".test"
					}
					return ".localhost"
				}, func(chosen string) {
					if chosen == ".test" {
						a.LocalDomainZone = localproxy.ZoneTest
					} else {
						a.LocalDomainZone = localproxy.ZoneLocalhost
					}
					a.savePreferences()
					if a.RefreshLocalDomainStatus != nil {
						a.RefreshLocalDomainStatus()
					}
					if a.ReconcileLocalProxy != nil {
						a.ReconcileLocalProxy()
					}
					a.Notify()
				})
				styledSelect(zoneSig, zoneChoices).Label(locales.LocalDomainZoneLabel()).
					Style(s.Width(settingsSelectWidth))
			})

			// Row 5 (only when .test zone is selected): dedicated setup / sync / remove action row.
			if zone == localproxy.ZoneTest {
				testSubTitle := locales.LocalDomainTestSetupTitle()
				testSubHint := locales.LocalDomainZoneTestNeedsSetup()
				if a.LocalDomainSystem.TestZoneReady {
					testSubHint = locales.LocalDomainZoneTestReady()
				}
				b.row("settings-ld-test-action", testSubTitle, testSubHint, func() {
					if !a.LocalDomainSystem.TestZoneReady {
						btnLabel := locales.LocalDomainZoneSetupBtn()
						if a.LocalDomainSystem.TestZoneUsesHosts {
							btnLabel = locales.LocalDomainZoneSyncBtn()
						}
						ui.Button(btnLabel).Key("settings-test-setup").Style(s.Height(controlHeight), s.Width(settingsSelectWidth), s.NoShrink(true)).OnClick(func() {
							plan := ops.SetupTestZonePlan(a.Runner, localproxy.DefaultDNSPort, a.EnabledTestHosts())
							a.proposeAfter(plan, func() {
								if a.RefreshLocalDomainStatus != nil {
									a.RefreshLocalDomainStatus()
								}
								if a.ReconcileLocalProxy != nil {
									a.ReconcileLocalProxy()
								}
								a.Notify()
							})
						})
					} else {
						ui.Button(locales.LocalDomainZoneResetBtn()).Key("settings-test-reset").Style(s.Height(controlHeight), s.Width(settingsSelectWidth), s.NoShrink(true)).OnClick(func() {
							plan := ops.RemoveTestZonePlan(a.Runner)
							a.proposeAfter(plan, func() {
								a.LocalDomainZone = localproxy.ZoneLocalhost
								a.savePreferences()
								if a.RefreshLocalDomainStatus != nil {
									a.RefreshLocalDomainStatus()
								}
								if a.ReconcileLocalProxy != nil {
									a.ReconcileLocalProxy()
								}
								a.Notify()
							})
						})
					}
				})
			}
		})
	})
}

func (a *App) proposeTrustCA() {
	if a.CertsDir == "" {
		return
	}
	plan := ops.TrustCAPlan(a.Runner, a.CertsDir)
	a.proposeAfter(plan, func() {
		if a.RefreshLocalDomainStatus != nil {
			a.RefreshLocalDomainStatus()
		}
		if a.ReconcileLocalProxy != nil {
			a.ReconcileLocalProxy()
		}
		a.Notify()
	})
}

func (a *App) proposeUntrustCA() {
	if a.CertsDir == "" {
		return
	}
	plan := ops.UntrustCAPlan(a.Runner, a.CertsDir)
	a.proposeAfter(plan, func() {
		if a.RefreshLocalDomainStatus != nil {
			a.RefreshLocalDomainStatus()
		}
		a.Notify()
	})
}
