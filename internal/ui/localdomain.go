package ui

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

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
}

// projectLocalDomainCard renders the compact Local Domain & Preview Tunnel card
// on the Project Run tab (Sketch Frame 218).
func (a *App) projectLocalDomainCard(c *ui.Context, p projects.Project) {
	t := c.Theme()
	pal := Colors(t)
	cfg, _ := a.ProjectDomainRoute(p.Dir)
	resolved := a.ResolveProjectRoute(p, cfg)
	domainURL := a.LocalDomainURLForRoute(cfg)
	enabled := cfg.Enabled

	// Match active tunnel either by resolved port or project path.
	activeTun := a.TunnelForPort(resolved.TargetPort)
	if activeTun == nil {
		activeTun = a.TunnelForProject(p.Dir)
	}

	ui.Column(c.Key("project-local-domain:" + p.Dir)).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		// Top row: globe icon, title/URL, TLS badge, actions, toggle.
		ui.Row(c).Gap(10).Padding(12, 14).MinHeight(50).AlignItems(ui.Center).Wrap().Children(func() {
			entityTile(c, "lucide/globe", 28)
			ui.Column(c).Grow(1).MinWidth(160).Gap(2).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
					ui.Text(c, locales.LocalDomainTitle()).FontSize(13.5).FontWeight(600).SingleLine()
					if enabled {
						if a.LocalCATrust.Trusted {
							chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.LocalDomainTLSTrusted()).Shrink(0)
						} else if a.CertsDir != "" {
							btn := ui.ButtonBase(c.Key("domain-trust-ca-pill")).Row().Gap(5).Height(22).Padding(0, 8).Radius(99).
								AlignItems(ui.Center).Background(pal.WarningSoft).Label(locales.LocalDomainCATrustBtn()).
								OnClick(func() { a.proposeTrustCA() })
							btn.Children(func() {
								ui.Box(c).Size(6, 6).Radius(3).Background(t.Warning).Shrink(0)
								ui.Text(c, locales.LocalDomainTLSUntrusted()).FontSize(11).FontWeight(500).TextColor(pal.WarningText).SingleLine()
							})
						} else {
							chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.LocalDomainTLSUntrusted()).Shrink(0)
						}
					}
				})
				if enabled {
					subText := domainURL
					if resolved.TargetPort > 0 && resolved.TargetLabel != "" {
						subText += "  →  " + resolved.TargetLabel
					} else if resolved.TargetPort == 0 {
						subText += "  ·  " + locales.LocalDomainTargetStopped()
					}
					httpsPort, displayStandard := a.effectiveProxyDisplay()
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						clippedTip(c, subText, FontMono, 11.5, 0).TextColor(t.TextMuted).MinWidth(0)
						if !displayStandard {
							tip := locales.LocalDomainRemovePortHint(strconv.Itoa(httpsPort))
							btn := ui.ButtonBase(c.Key("domain-remove-port-settings")).Size(20, 20).Radius(5).Center().Shrink(0).
								Label(tip).Tooltip(tip).OnClick(func() { a.openLocalDomainSettings() })
							ic := pal.TextFaint
							if btn.Hovered() {
								btn.Background(pal.Muted)
								ic = t.Text
							}
							btn.Children(func() {
								ui.Icon(c, Icon("settings")).Size(12, 12).TextColor(ic)
							})
						}
					})
				} else {
					ui.Text(c, locales.LocalDomainEnableHint()).FontSize(11.5).TextColor(pal.TextFaint).Wrap()
				}
			})

			if enabled {
				ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
					subtleSquareIconButton(c, "domain-copy", "copy", locales.LocalDomainCopy(), rowControlHeight, func() {
						c.WriteClipboard(domainURL)
						c.Toast(locales.LocalDomainCopied())
					})
					subtleSquareIconButton(c, "domain-open", "external-link", locales.LocalDomainOpen(), rowControlHeight, func() {
						c.OpenURL(domainURL)
					})
					if resolved.TargetPort > 0 && activeTun == nil && a.StartTunnel != nil {
						subtleSquareIconButton(c, "domain-share", "arrow-up-right", locales.TunnelShareBtn(), rowControlHeight, func() {
							a.openTunnelDialog(resolved.TargetPort, p.Dir, filepath.Base(p.Dir), resolved.TargetLabel)
						})
					}
				})
			}

			toggleVal := enabled
			toggle(c, "project-domain-toggle", &toggleVal).Label(locales.LocalDomainTitle()).OnChange(func() {
				next := cfg
				next.Enabled = toggleVal
				if next.Slug == "" {
					next.Slug = localproxy.Slugify(filepath.Base(p.Dir))
				}
				a.setProjectDomainRoute(next)
			})
		})

		if !enabled {
			return
		}

		// Target selector row when domain is enabled.
		a.projectDomainTargetRow(c, p, cfg, resolved)

		// Proxy bind error banner if any.
		if a.LocalProxyStatus.Error != "" {
			ui.Row(c).Padding(8, 14).Gap(8).AlignItems(ui.Center).Background(pal.WarningSoft).
				BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				ui.Icon(c, Icon("triangle-alert")).Size(13, 13).TextColor(pal.WarningText).Shrink(0)
				ui.Text(c, locales.LocalDomainProxyError(a.LocalProxyStatus.Error)).FontSize(11.5).TextColor(pal.WarningText).Wrap()
			})
		}

		// Active public preview tunnel strip (amber highlight) if running for this project.
		if activeTun != nil {
			a.activeTunnelStrip(c, "proj-tun:"+p.Dir, *activeTun, true)
		}
	})
}

func (a *App) projectDomainTargetRow(c *ui.Context, p projects.Project, cfg store.LocalDomainRoute, resolved localproxy.Route) {
	t := c.Theme()
	pal := Colors(t)

	type targetOpt struct {
		kind  string
		name  string
		label string
	}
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

	ui.Row(c).Gap(10).Padding(8, 14).AlignItems(ui.Center).Wrap().
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Background(t.Background).Children(func() {
		ui.Text(c, locales.LocalDomainTargetLabel()).FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(0)
		styledSelect(c.Key("domain-target:"+p.Dir), &current, labels).Label(locales.LocalDomainTargetLabel()).
			Width(210).Height(28).OnChange(func() {
			idx := slices.Index(labels, current)
			if idx < 0 || idx >= len(opts) {
				return
			}
			chosen := opts[idx]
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

		if cfg.TargetKind == "port" {
			if a.domainFixedPortInputs == nil {
				a.domainFixedPortInputs = map[string]string{}
			}
			inStr, ok := a.domainFixedPortInputs[p.Dir]
			if !ok {
				if cfg.TargetPort > 0 {
					inStr = strconv.Itoa(cfg.TargetPort)
				} else {
					inStr = "3000"
				}
				a.domainFixedPortInputs[p.Dir] = inStr
			}
			in := ui.TextInput(c.Key("domain-port-in:"+p.Dir), &inStr).Width(84).Height(28).Placeholder("3000").Label("Port")
			a.domainFixedPortInputs[p.Dir] = inStr
			if in.Submitted() || in.Changed() {
				if port, err := strconv.Atoi(strings.TrimSpace(inStr)); err == nil && port > 0 && port <= 65535 && port != cfg.TargetPort {
					next := cfg
					next.TargetPort = port
					a.setProjectDomainRoute(next)
				}
			}
		}

		ui.Box(c).Grow(1).MinWidth(0).Height(1)
		if a.LocalProxyStatus.Running {
			addr := a.LocalProxyStatus.HTTPSAddr
			if addr == "" && a.LocalProxyStatus.HTTPSPort > 0 {
				addr = "127.0.0.1:" + strconv.Itoa(a.LocalProxyStatus.HTTPSPort)
			}
			ui.Text(c, locales.LocalDomainProxyRunning(addr)).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
		}
	})
}

// activeTunnelStrip renders a high-visibility amber strip for a running or
// starting public preview tunnel with 1-click copy, open, and stop controls.
func (a *App) activeTunnelStrip(c *ui.Context, key string, tun tunnel.Tunnel, topBorder bool) {
	t := c.Theme()
	pal := Colors(t)
	row := ui.Row(c.Key(key)).Gap(8).Padding(9, 14).AlignItems(ui.Center).Background(pal.WarningSoft)
	if topBorder {
		row.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
	} else {
		row.Radius(8).BorderWidth(1).BorderColor(t.Warning.Alpha(0.35))
	}
	row.Children(func() {
		chip(c, t.Warning, t.Background, pal.WarningText, locales.TunnelPublicBadge()).Shrink(0)
		ui.Text(c, string(tun.Provider)).FontSize(11.5).FontWeight(600).TextColor(pal.WarningText).SingleLine().Shrink(0)
		switch tun.State {
		case tunnel.StateRunning:
			clippedTip(c, tun.PublicURL, FontMono, 11.5, 0).Grow(1).MinWidth(0).TextColor(t.Text)
		case tunnel.StateError:
			clippedTip(c, tun.Error, "", 11.5, 0).Grow(1).MinWidth(0).TextColor(t.Danger)
		default:
			clipped(c, locales.TunnelStarting()).Grow(1).MinWidth(0).FontSize(11.5).TextColor(pal.WarningText)
		}
		if tun.PublicURL != "" {
			u := tun.PublicURL
			subtleSquareIconButton(c, key+"-copy", "copy", locales.LocalDomainCopy(), 26, func() {
				c.WriteClipboard(u)
				c.Toast(locales.LocalDomainCopied())
			})
			subtleSquareIconButton(c, key+"-open", "external-link", locales.LocalDomainOpen(), 26, func() {
				c.OpenURL(u)
			})
		}
		if a.StopTunnel != nil {
			id := tun.ID
			ui.Button(c.Key(key+"-stop"), locales.TunnelStopBtn()).Height(26).Padding(0, 10).OnClick(func() {
				a.StopTunnel(id)
			})
		}
	})
}

// tunnelShareDialog renders the confirmation dialog shown before opening a
// public internet tunnel (Sketch Frame 219).
func (a *App) tunnelShareDialog(c *ui.Context) {
	if !a.tunnelDialogOpen {
		return
	}
	t := c.Theme()
	pal := Colors(t)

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

	dialogBase(c.Key("tunnel-share-dialog"), &a.tunnelDialogOpen, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 452)

		ui.Column(c).Children(func() {
			ui.Row(c).Padding(16, dialogPadX, 14, dialogPadX).Gap(10).AlignItems(ui.Center).FillWidth().
				BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, locales.TunnelDialogTitle()).FontSize(dialogTitlePx).FontWeight(600)
					chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.TunnelPublicBadge()).Shrink(0)
				})
				dialogCloseButton(c, "tunnel-x", locales.OpClose(), func() {
					a.tunnelDialogOpen = false
				})
			})
			ui.Column(c).Gap(12).Padding(16, dialogPadX).Children(func() {
				// Explicit public exposure warning showing the exact local port.
				ui.Row(c).Gap(10).Padding(10, 12).Radius(8).Background(pal.WarningSoft).
					BorderWidth(1).BorderColor(t.Warning.Alpha(0.3)).AlignItems(ui.Start).Children(func() {
					ui.Icon(c, Icon("triangle-alert")).Size(15, 15).TextColor(pal.WarningText).Shrink(0)
					ui.Text(c, locales.TunnelDialogWarning(strconv.Itoa(a.tunnelDialogPort))).
						FontSize(12).TextColor(pal.WarningText).Wrap().Grow(1).MinWidth(0)
				})

				ui.Text(c, locales.TunnelDialogProvider()).FontSize(12).FontWeight(600).TextColor(t.TextMuted)

				ui.Column(c).Gap(6).Children(func() {
					for _, p := range providers {
						prov := p
						if prov.Installed {
							active := a.tunnelDialogProvider == prov.ID
							row := ui.ButtonBase(c.Key("tun-prov:"+string(prov.ID))).Row().Gap(10).Padding(9, 12).Radius(8).
								AlignItems(ui.Center).BorderWidth(1).Label(string(prov.ID)).
								OnClick(func() { a.tunnelDialogProvider = prov.ID })
							if active {
								row.Background(pal.AccentSoft).BorderColor(Accent)
							} else {
								row.Background(pal.Subtle).BorderColor(pal.Line)
								if row.Hovered() {
									row.Background(pal.Muted)
								}
							}
							row.Children(func() {
								ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
									ui.Text(c, string(prov.ID)).FontSize(13).FontWeight(600).SingleLine()
									ui.Text(c, tunnelProviderDesc(prov.ID)).FontSize(11.5).TextColor(t.TextMuted).Wrap()
								})
								aiTag(c, locales.TunnelProviderInstalled(), pal.SuccessSoft, pal.SuccessText).Shrink(0)
							})
							continue
						}
						plan, canInstall := a.tunnelProviderInstallPlan(prov.ID)
						dlURL := ops.TunnelProviderDownloadURL(prov.ID)
						ui.Row(c.Key("tun-prov:"+string(prov.ID))).Gap(10).Padding(9, 12).Radius(8).
							AlignItems(ui.Center).BorderWidth(1).Background(pal.Subtle).BorderColor(pal.Line).Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Text(c, string(prov.ID)).FontSize(13).FontWeight(600).TextColor(t.TextMuted).SingleLine()
								ui.Text(c, tunnelProviderDesc(prov.ID)).FontSize(11.5).TextColor(pal.TextFaint).Wrap()
							})
							ui.Text(c, locales.TunnelProviderMissing()).FontSize(11).TextColor(pal.TextFaint).SingleLine().Shrink(0)
							switch {
							case canInstall:
								installPlan := plan
								iconButton(c.Key("tun-install:"+string(prov.ID)), "download", installPlan.Title).OnClick(func() {
									a.tunnelDialogOpen = false
									a.proposeAfter(installPlan, func() {
										if a.RefreshLocalDomainStatus != nil {
											a.RefreshLocalDomainStatus()
										}
									})
								})
							case dlURL != "":
								u := dlURL
								iconButton(c.Key("tun-dl:"+string(prov.ID)), "external-link", locales.TunnelProviderDownload()).OnClick(func() {
									c.OpenURL(u)
								})
							}
						})
					}
				})

				if selectedInfo == nil {
					ui.Text(c, locales.TunnelDialogNoProvider()).FontSize(12).TextColor(t.TextMuted).Wrap()
				}
				if a.tunnelDialogErr != "" {
					ui.Text(c, a.tunnelDialogErr).FontSize(12).TextColor(t.Danger).Wrap()
				}
			})

			dialogFooter(c, func() {
				ui.Button(c.Key("tunnel-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() {
					a.tunnelDialogOpen = false
				})
				openBtn := ui.PrimaryButton(c.Key("tunnel-open-confirm"), locales.TunnelDialogOpenBtn()).Height(controlHeight)
				if selectedInfo == nil || a.StartTunnel == nil {
					openBtn.Disabled(true)
				} else {
					prov := *selectedInfo
					openBtn.OnClick(func() {
						err := a.StartTunnel(tunnel.StartRequest{
							Provider:    prov.ID,
							Binary:      prov.Binary,
							LocalPort:   a.tunnelDialogPort,
							ProjectPath: a.tunnelDialogProjectPath,
							ProjectName: a.tunnelDialogProjectName,
							TargetLabel: a.tunnelDialogTargetLabel,
						})
						if err != nil {
							a.tunnelDialogErr = err.Error()
							return
						}
						a.tunnelDialogOpen = false
					})
				}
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
	a.router.Push(settings.path)
}

func (a *App) settingsDomainsTab(c *ui.Context) {
	ui.Column(c.Key("settings-tab-domains")).Gap(20).Children(func() {
		a.settingsLocalDomainsCard(c)
	})
}

// settingsLocalDomainsCard renders the "Local domains & HTTPS" card in
// Settings -> Domains.
func (a *App) settingsLocalDomainsCard(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)

	settingsSection(c, "settings-sec-localdomains", locales.LocalDomainSettingsTitle(), "", nil, func(b *settingsCardBuilder) {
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
		b.row(c, "settings-ld-proxy", locales.LocalDomainProxyLabel(), proxyHint, func() {
			if a.LocalProxyStatus.Running {
				chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, strconv.Itoa(a.LocalProxyStatus.RouteCount)).Shrink(0)
			} else if a.LocalProxyStatus.Error != "" {
				chip(c, t.Warning, pal.WarningSoft, pal.WarningText, "!").Shrink(0)
			}
		})

		// Row 2: Root CA trust status + Trust/Remove button.
		caHint := locales.LocalDomainCAUntrusted()
		if a.LocalCATrust.Trusted {
			caHint = locales.LocalDomainCATrusted()
		}
		b.row(c, "settings-ld-ca", locales.LocalDomainCALabel(), caHint, func() {
			if a.CertsDir == "" {
				return
			}
			if a.LocalCATrust.Trusted {
				ui.Button(c.Key("settings-ca-remove"), locales.LocalDomainCARemoveBtn()).Height(controlHeight).TextColor(pal.DangerText).Shrink(0).OnClick(func() {
					a.proposeUntrustCA()
				})
			} else {
				ui.Button(c.Key("settings-ca-trust"), locales.LocalDomainCATrustBtn()).Height(controlHeight).Shrink(0).OnClick(func() {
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
		b.row(c, "settings-ld-ports", locales.LocalDomainPortsLabel(), portsHint, func() {
			if !a.LocalDomainSystem.StandardPortsNeedElevation {
				val := a.LocalProxyStandard
				toggle(c, "settings-ld-ports-toggle", &val).Label(locales.LocalDomainPortsLabel()).OnChange(func() {
					a.LocalProxyStandard = val
					a.savePreferences()
					if a.ReconcileLocalProxy != nil {
						a.ReconcileLocalProxy()
					}
				})
				return
			}
			if a.LocalDomainSystem.StandardPortsReady && a.LocalProxyStandard {
				ui.Button(c.Key("settings-ports-reset"), locales.LocalDomainPortsResetBtn()).Height(controlHeight).Shrink(0).OnClick(func() {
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
					})
				})
			} else {
				ui.Button(c.Key("settings-ports-setup"), locales.LocalDomainPortsSetupBtn()).Height(controlHeight).Shrink(0).OnClick(func() {
					if a.LocalDomainSystem.StandardPortsReady {
						a.LocalProxyStandard = true
						a.savePreferences()
						if a.ReconcileLocalProxy != nil {
							a.ReconcileLocalProxy()
						}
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
		b.row(c, "settings-ld-zone", locales.LocalDomainZoneLabel(), zoneHint, func() {
			zoneChoices := []string{".localhost", ".test"}
			chosen := ".localhost"
			if zone == localproxy.ZoneTest {
				chosen = ".test"
			}
			styledSelect(c.Key("settings-ld-zone-select"), &chosen, zoneChoices).Label(locales.LocalDomainZoneLabel()).
				Width(settingsSelectWidth).OnChange(func() {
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
			})
		})

		// Row 5 (only when .test zone is selected): dedicated setup / sync / remove action row.
		if zone == localproxy.ZoneTest {
			testSubTitle := locales.LocalDomainTestSetupTitle()
			testSubHint := locales.LocalDomainZoneTestNeedsSetup()
			if a.LocalDomainSystem.TestZoneReady {
				testSubHint = locales.LocalDomainZoneTestReady()
			}
			b.row(c, "settings-ld-test-action", testSubTitle, testSubHint, func() {
				if !a.LocalDomainSystem.TestZoneReady {
					btnLabel := locales.LocalDomainZoneSetupBtn()
					if a.LocalDomainSystem.TestZoneUsesHosts {
						btnLabel = locales.LocalDomainZoneSyncBtn()
					}
					ui.Button(c.Key("settings-test-setup"), btnLabel).Height(controlHeight).Width(settingsSelectWidth).Shrink(0).OnClick(func() {
						plan := ops.SetupTestZonePlan(a.Runner, localproxy.DefaultDNSPort, a.EnabledTestHosts())
						a.proposeAfter(plan, func() {
							if a.RefreshLocalDomainStatus != nil {
								a.RefreshLocalDomainStatus()
							}
							if a.ReconcileLocalProxy != nil {
								a.ReconcileLocalProxy()
							}
						})
					})
				} else {
					ui.Button(c.Key("settings-test-reset"), locales.LocalDomainZoneResetBtn()).Height(controlHeight).Width(settingsSelectWidth).Shrink(0).OnClick(func() {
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
						})
					})
				}
			})
		}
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
	})
}
