package ui

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/cleanup"
	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

// modelsPage is the local AI models' page.
const modelsPage = "/ai/models"

// modelDetailState caches on-demand `ollama show` metadata for one model.
type modelDetailState struct {
	loading bool
	info    detect.OllamaModelInfo
	err     string
}

// modelApp is a local model runtime by name, nil when not found.
type modelApp struct {
	name string
	app  *inventory.ModelApp
}

// modelApps are the runtimes found, Ollama first.
func (a *App) modelApps() []modelApp {
	st, _ := a.Snapshot.Tool("models")
	if st.Models == nil {
		return nil
	}
	var out []modelApp
	for _, m := range []modelApp{
		{"Ollama", st.Models.Ollama},
		{"LM Studio", st.Models.LMStudio},
		{"llama.cpp", st.Models.LlamaCpp},
		{"MLX", st.Models.MLX},
		{"Docker Model Runner", st.Models.DockerModels},
	} {
		if m.app != nil {
			out = append(out, m)
		}
	}
	return out
}

// ollama is Ollama when its command is on the terminal's PATH: Hearth
// downloads and removes models through it.
func (a *App) ollama() *inventory.ModelApp {
	st, _ := a.Snapshot.Tool("models")
	if st.Models == nil || st.Models.Ollama == nil || st.Models.Ollama.Path == "" {
		return nil
	}
	return st.Models.Ollama
}

func modelChatArgv(m modelApp, md inventory.Model) []string {
	switch m.name {
	case "Ollama":
		if m.app.Path != "" {
			return []string{m.app.Path, "run", md.Name}
		}
	case "Docker Model Runner":
		if m.app.Path != "" {
			return []string{m.app.Path, "model", "run", md.Name}
		}
	case "llama.cpp":
		if md.Path != "" && m.app.Path != "" {
			bin := "llama-cli"
			if strings.HasPrefix(strings.ToLower(filepath.Base(m.app.Path)), "llama-cli") {
				bin = m.app.Path
			}
			return []string{bin, "-m", md.Path}
		}
	}
	return nil
}

func (a *App) openModelChat(m modelApp, md inventory.Model) {
	if a.RunInTerminal == nil {
		return
	}
	argv := modelChatArgv(m, md)
	if len(argv) == 0 {
		return
	}
	a.RunInTerminal(argv, func(err error) {
		if err != nil {
			a.planErr = err.Error()
		}
	})
}

func (a *App) ensureOllamaModelInspected(ollamaPath, key, name string) *modelDetailState {
	if a.InspectOllamaModel == nil {
		return nil
	}
	if a.modelDetails == nil {
		a.modelDetails = map[string]*modelDetailState{}
	}
	if st, ok := a.modelDetails[key]; ok {
		return st
	}
	st := &modelDetailState{loading: true}
	a.modelDetails[key] = st
	a.InspectOllamaModel(ollamaPath, name, func(info detect.OllamaModelInfo, err error) {
		if a.modelDetails[key] != st {
			return
		}
		st.loading = false
		st.info = info
		if err != nil {
			st.err = err.Error()
		}
	})
	return st
}

// modelPullDialog asks for the name of the Ollama model to download,
// with a link to Ollama's library, then proposes the download.
func (a *App) modelPullDialog(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	dialogBase(c.Key("model-pull"), &a.modelPullOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.25))
		panel.Width(460).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.18))
		plan, ok := ops.OllamaPullPlan(a.modelPull, a.detect("models"))
		name, _ := ops.OllamaModelName(a.modelPull)
		has := false
		if app := a.ollama(); app != nil {
			has = slices.ContainsFunc(app.Models, func(m inventory.Model) bool { return strings.EqualFold(m.Name, name) })
		}
		next := func() {
			if ok && !has {
				a.modelPullOpen = false
				a.Propose(plan)
			}
		}
		ui.Column(c).Children(func() {
			ui.Column(c).Gap(4).Padding(20, 20, 16, 20).Children(func() {
				ui.Text(c, locales.ModelsPullTitle()).FontSize(18).FontWeight(600)
				ui.Text(c, locales.ModelsPullLead()).FontSize(12).TextColor(t.TextMuted)
				in := ui.TextInput(c.Key("model-pull-name"), &a.modelPull).Placeholder("llama3.2:3b").Label(locales.ModelsPullTitle()).Margin(10, 0, 0, 0).AutoFocus()
				if in.Submitted() {
					next()
				}
				if has {
					ui.Text(c, locales.ModelsPullHas(name)).FontSize(12).TextColor(pal.WarningText)
				}
			})
			ui.Row(c).Gap(8).Padding(12, 20).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				ui.Link(c, locales.ModelsPullLibrary()+" ↗", "https://ollama.com/library").FontSize(12.5)
				ui.Box(c).Grow(1).Height(1)
				ui.Button(c, locales.Cancel()).Height(controlHeight).OnClick(func() { a.modelPullOpen = false })
				ui.PrimaryButton(c, locales.Next()).Height(controlHeight).Disabled(!ok || has).OnClick(next)
			})
		})
	})
}

// modelCount is how many models the apps found downloaded.
func (a *App) modelCount() int {
	n := 0
	for _, m := range a.modelApps() {
		n += len(m.app.Models)
	}
	return n
}

// mcpServers are the MCP servers of the user's and the projects' files.
func (a *App) mcpServers() []inventory.MCPServer {
	if a.Snapshot == nil {
		return nil
	}
	servers := slices.Clone(a.Snapshot.MCP)
	for _, p := range a.Projects {
		servers = append(servers, p.MCP...)
	}
	return servers
}

// listening reports that the last scan saw a TCP listener on port.
func (a *App) listening(port string) bool {
	if port == "" {
		return false
	}
	st, _ := a.Snapshot.Tool("databases")
	return st.Databases != nil && slices.ContainsFunc(st.Databases.Listeners, func(l inventory.DatabaseListener) bool { return l.Port == port })
}

func (a *App) modelsView(c *ui.Context, p page) {
	ui.Column(c).Fill().Children(func() {
		a.headerWith(c, p.title(), p.subtitle(), headerExtras{after: func() {
			a.refreshScanButton(c, "models-refresh")
			if a.ollama() != nil {
				ui.PrimaryButton(c.Key("models-pull"), locales.ModelsPull()).Height(controlHeight).OnClick(func() {
					a.modelPull, a.modelPullOpen = "", true
				})
			}
		}})
		a.modelPullDialog(c)
		t := c.Theme()
		pal := Colors(t)
		apps := a.modelApps()
		servers := a.mcpServers()
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Gap(18).Padding(22, 28, 24, 28).Children(func() {
				a.modelsHeader(c, apps)
				segs := []segment{{locales.TabAll(), strconv.Itoa(a.modelCount())}}
				for _, m := range apps {
					segs = append(segs, segment{m.name, strconv.Itoa(len(m.app.Models))})
				}
				a.modelsTab = min(a.modelsTab, len(segs)-1)
				toolbar := ui.Row(c).Gap(10).AlignItems(ui.Center)
				if narrow(c) {
					toolbar.Wrap()
				}
				toolbar.Children(func() {
					segments(c, "models-tabs", &a.modelsTab, segs)
					ui.Box(c).Grow(1).Height(1)
					ui.SearchField(c.Key("models-filter"), &a.modelsFilter).Bind(&a.filterField).Placeholder(locales.CleanupFilter()).Height(controlHeight).Width(200)
				})
				columns(c, 12, func() {
					if a.Snapshot == nil {
						toolNote(c, locales.CleanupWaiting())
						return
					}
					if len(apps) == 0 {
						a.modelsEmptyCard(c)
						return
					}
					a.modelsLoadedCard(c, apps)
					filter := strings.ToLower(a.modelsFilter)
					reserveMenu := false
					for i, m := range apps {
						if a.modelsTab > 0 && a.modelsTab-1 != i {
							continue
						}
						if m.name == "Ollama" && m.app.Path != "" ||
							m.name == "LM Studio" && slices.ContainsFunc(m.app.Models, func(md inventory.Model) bool { return md.Path != "" }) {
							reserveMenu = true
							break
						}
					}
					ui.Column(c).Radius(12).Clip().BorderWidth(1).BorderColor(pal.Divider).Children(func() {
						for i, m := range apps {
							if a.modelsTab > 0 && a.modelsTab-1 != i {
								continue
							}
							a.modelGroup(c, m, filter, servers, reserveMenu)
						}
					})
				}, func() {
					a.modelServers(c, apps)
					a.modelLinks(c, apps, servers)
				})
			})
		})
	})
}

func (a *App) modelsLoadedCard(c *ui.Context, apps []modelApp) {
	type loadedItem struct {
		app modelApp
		md  inventory.Model
	}
	var loaded []loadedItem
	for _, m := range apps {
		for _, md := range m.app.Models {
			if md.Loaded {
				loaded = append(loaded, loadedItem{app: m, md: md})
			}
		}
	}
	if len(loaded) == 0 {
		return
	}
	pal := Colors(c.Theme())
	listCard(c, locales.ModelsLoadedSection(), locales.ModelsLoadedCount(len(loaded)), func() {
		for _, item := range loaded {
			var meta []string
			meta = append(meta, item.app.name)
			if item.md.VRAM > 0 {
				meta = append(meta, locales.ModelsMetaVram()+": "+formatBytes(item.md.VRAM))
			}
			if item.md.Processor != "" {
				meta = append(meta, item.md.Processor)
			}
			if item.md.Context > 0 {
				meta = append(meta, locales.ModelsMetaContext()+": "+usageCompactTokens(int64(item.md.Context)))
			}
			if item.md.Until != "" {
				meta = append(meta, item.md.Until)
			}
			m, md := item.app, item.md
			listRow(c, md.Name, false, strings.Join(meta, " · "), func() {
				if a.RunInTerminal != nil && len(modelChatArgv(m, md)) > 0 {
					ui.Button(c.Key("loaded-chat:"+m.name+":"+md.Name), locales.ModelsChatButton()).
						Height(rowControlHeight).Padding(0, 10).Tooltip(locales.ModelsChatTooltip()).OnClick(func() {
						a.openModelChat(m, md)
					})
				}
				if m.name == "Ollama" && m.app.Path != "" {
					ui.Button(c.Key("loaded-unload:"+md.Name), locales.ModelsUnloadEllipsis()).
						Height(rowControlHeight).Padding(0, 10).OnClick(func() {
						a.Propose(ops.OllamaStopPlan(md, a.detect("models")))
					})
				} else if md.VRAM > 0 {
					aiTag(c, formatBytes(md.VRAM), pal.SuccessSoft, pal.SuccessText)
				}
			})
		}
	})
}

func (a *App) refreshScanButton(c *ui.Context, key string) {
	t := c.Theme()
	label := locales.PortsRefresh()
	if a.Scanning {
		label = locales.PortsRefreshing()
	}
	ui.Button(c.Key(key), "").Height(controlHeight).Label(label).
		Disabled(a.OnScan == nil || a.Scanning).
		OnClick(a.Scan).Children(func() {
		spinIcon(c, "refresh-cw", 14, t.Text, a.Scanning)
		ui.Text(c, label).FontSize(12.5).SingleLine()
	})
}

func (a *App) modelsEmptyCard(c *ui.Context) {
	pal := Colors(c.Theme())
	ui.Column(c).Gap(12).Padding(18, 20).Radius(12).BorderWidth(1).BorderColor(pal.Divider).AlignItems(ui.Start).Children(func() {
		ui.Text(c, locales.ModelsNone()).FontSize(13).TextColor(c.Theme().TextMuted)
		var mgrs []string
		for _, m := range a.packageManagers() {
			mgrs = append(mgrs, m.ID)
		}
		if plan, ok := ops.OllamaInstallPlan(mgrs, a.detect("models")); ok {
			ui.PrimaryButton(c.Key("models-install-ollama"), locales.ModelsInstallOllama()).Height(controlHeight).OnClick(func() {
				a.Propose(plan)
			})
		} else {
			ui.Button(c.Key("models-download-ollama"), locales.ModelsDownloadOllama()+" ↗").Height(controlHeight).OnClick(func() {
				c.OpenURL("https://ollama.com/download")
			})
		}
	})
}

// modelsHeader is the page's tile and lead, and the cards: how many
// models, the space they take and whether Ollama runs.
func (a *App) modelsHeader(c *ui.Context, apps []modelApp) {
	t := c.Theme()
	pal := Colors(t)
	headRow(c, func() {
		ui.Box(c).Size(48, 48).Radius(12).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Center().Children(func() {
			ui.Icon(c, Icon("brain")).Size(24, 24).TextColor(t.TextMuted)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, locales.ModelsTitle()).FontSize(22).FontWeight(600)
			ui.Text(c, locales.ModelsLead()).FontSize(12).TextColor(t.TextMuted)
		})
	}, func() {
		var size int64
		for _, m := range apps {
			for _, md := range m.app.Models {
				size += md.Size
			}
		}
		stateCard(c, pal.TextFaint, locales.ModelsCount(), strconv.Itoa(a.modelCount()), locales.ModelsInApps(len(apps)))
		stateCard(c, t.Warning, locales.ModelsTake(), formatBytes(size), locales.ModelsOnDisk())
		var ollama *inventory.ModelApp
		if len(apps) > 0 && apps[0].name == "Ollama" {
			ollama = apps[0].app
		}
		switch {
		case ollama == nil:
			stateCard(c, pal.TextFaint, "Ollama", locales.ModelsNotFound(), "")
		case a.listening(ollama.Port):
			stateCard(c, t.Success, "Ollama", locales.ModelsRunning(), "localhost:"+ollama.Port)
		default:
			stateCard(c, pal.TextFaint, "Ollama", locales.ModelsStopped(), "localhost:"+ollama.Port)
		}
	})
}

// modelGroup is an app's models under a row of its name, version and
// source, and the space they take.
func (a *App) modelGroup(c *ui.Context, m modelApp, filter string, servers []inventory.MCPServer, reserveMenu bool) {
	pal := Colors(c.Theme())
	var total int64
	for _, md := range m.app.Models {
		total += md.Size
	}
	head := strings.TrimSpace(m.name + " " + m.app.Version)
	if m.app.Source.Kind != inventory.KindUnknown {
		head += " · " + sourceName(m.app.Source)
	}
	ui.Row(c).Gap(12).Padding(6, 16).Background(pal.Subtle).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
		ui.Text(c, strings.ToUpper(head)).Grow(1).FontSize(10.5).FontWeight(500).TextColor(pal.TextFaint).SingleLine()
		ui.Text(c, formatBytes(total)).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint)
	})
	if m.app.Err != "" {
		cardNote(c, locales.ModelsReadFailed(m.app.Err))
	}
	shown := 0
	for _, md := range m.app.Models {
		if !strings.Contains(strings.ToLower(md.Name), filter) {
			continue
		}
		shown++
		key := m.name + ":" + md.Name
		selected := a.modelSelected == key
		var parts []string
		if md.Loaded {
			parts = append(parts, locales.ModelsLoaded())
		} else if !md.Downloaded.IsZero() {
			parts = append(parts, locales.ModelsDownloaded(ago(c, md.Downloaded)))
		}
		if md.Parameters != "" {
			parts = append(parts, md.Parameters)
		}
		switch {
		case md.Quant != "":
			parts = append(parts, md.Quant)
		case md.Format != "":
			parts = append(parts, md.Format)
		}
		for _, s := range inventory.ModelMentions(servers, md) {
			parts = append(parts, locales.ModelsAskedBy(s.Name, agentTitle(s.Agent)))
		}
		row := ui.Row(c.Key(key)).Gap(12).Padding(6, 16).MinHeight(44).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
		if selected {
			row.Background(pal.ActiveRow)
		}
		row.Children(func() {
			selBtn := ui.ButtonBase(c.Key("model-select:" + key)).Row().Grow(1).MinWidth(0).Gap(8).AlignItems(ui.Center).Label(md.Name)
			selBtn.Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					clipped(c, md.Name).FontSize(13)
					clipped(c, strings.Join(parts, " · ")).FontSize(10.5).TextColor(pal.TextFaint)
				})
			})
			if selBtn.Clicked() {
				if selected {
					a.modelSelected = ""
				} else {
					a.modelSelected = key
					if m.name == "Ollama" {
						a.ensureOllamaModelInspected(m.app.Path, key, md.Name)
					}
				}
			}
			ui.Text(c, formatBytes(md.Size)).Font(FontMono).FontSize(12).Shrink(0).SingleLine()
			name := md.Name
			curModel := md
			askedBy := func() []string {
				var out []string
				for _, s := range inventory.ModelMentions(servers, curModel) {
					out = append(out, s.Name+" · "+agentTitle(s.Agent))
				}
				return out
			}
			ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
				if a.RunInTerminal != nil && len(modelChatArgv(m, curModel)) > 0 {
					iconButton(c.Key("model-chat:"+key), "terminal", locales.ModelsChatTooltip()).OnClick(func() {
						a.openModelChat(m, curModel)
					})
				}
				iconButton(c, "copy", locales.ModelsCopyName()).OnClick(func() {
					c.WriteClipboard(name)
					c.Toast(locales.ModelsNameCopied())
				})
				if reserveMenu {
					switch {
					case m.name == "Ollama" && m.app.Path != "":
						rowMenu(c, iconButton(c, "ellipsis", locales.MoreActions()), func(menu *ui.Menu) {
							if curModel.Loaded {
								if menu.Item(locales.ModelsUnloadEllipsis()).Icon(menuIcon("square")).Chosen() {
									a.Propose(ops.OllamaStopPlan(curModel, a.detect("models")))
								}
								menu.Separator()
							}
							if dangerItem(menu.Item(locales.RemoveEllipsis()).Icon(menuIcon("trash-2"))).Chosen() {
								a.Propose(ops.OllamaRemovePlan(curModel, askedBy(), a.detect("models")))
							}
						})
					case m.name == "LM Studio" && curModel.Path != "":
						rowMenu(c, iconButton(c, "ellipsis", locales.MoreActions()), func(menu *ui.Menu) {
							if dangerItem(menu.Item(locales.RemoveEllipsis()).Icon(menuIcon("trash-2"))).Chosen() {
								plan, err := ops.LMStudioRemovePlan(m.app.Dir, curModel, askedBy(), a.detect("models"))
								a.proposeOrSay(plan, err)
							}
						})
					default:
						disabledIconButton(c, "ellipsis", locales.MoreActions())
					}
				}
			})
		})
		if selected {
			a.modelMetaPanel(c, m, md, key)
		}
	}
	if shown == 0 && m.app.Err == "" {
		if strings.TrimSpace(filter) != "" && len(m.app.Models) > 0 {
			cardNote(c, locales.NothingMatches())
		} else {
			cardNote(c, locales.ModelsNoModels())
		}
	}
}

func (a *App) modelMetaPanel(c *ui.Context, m modelApp, md inventory.Model, key string) {
	t, pal := c.Theme(), Colors(c.Theme())
	var detail *modelDetailState
	if m.name == "Ollama" && a.InspectOllamaModel != nil {
		detail = a.ensureOllamaModelInspected(m.app.Path, key, md.Name)
	}
	family := md.Family
	params := md.Parameters
	ctxLen := md.Context
	quant := cmp.Or(md.Quant, md.Format)
	caps := md.Capabilities
	license := ""
	if detail != nil && !detail.loading && detail.err == "" {
		family = cmp.Or(detail.info.Family, family)
		params = cmp.Or(detail.info.Parameters, params)
		if detail.info.Context > 0 {
			ctxLen = detail.info.Context
		}
		quant = cmp.Or(detail.info.Quant, quant)
		if len(detail.info.Capabilities) > 0 {
			caps = detail.info.Capabilities
		}
		license = detail.info.License
	}
	type kv struct{ k, v string }
	var rows []kv
	if family != "" {
		rows = append(rows, kv{locales.ModelsMetaFamily(), family})
	}
	if params != "" {
		rows = append(rows, kv{locales.ModelsMetaParameters(), params})
	}
	if ctxLen > 0 {
		rows = append(rows, kv{locales.ModelsMetaContext(), usageCompactTokens(int64(ctxLen))})
	}
	if quant != "" {
		rows = append(rows, kv{locales.ModelsMetaQuant(), quant})
	}
	if len(caps) > 0 {
		rows = append(rows, kv{locales.ModelsMetaCapabilities(), strings.Join(caps, ", ")})
	}
	if license != "" {
		rows = append(rows, kv{locales.ModelsMetaLicense(), license})
	}
	if md.Loaded && md.VRAM > 0 {
		rows = append(rows, kv{locales.ModelsMetaVram(), formatBytes(md.VRAM)})
	}
	if md.Loaded && md.Processor != "" {
		rows = append(rows, kv{locales.ModelsMetaProcessor(), md.Processor})
	}
	if md.Loaded && md.Until != "" {
		rows = append(rows, kv{locales.ModelsMetaUntil(), md.Until})
	}
	ui.Column(c.Key("model-meta:"+key)).Gap(6).Padding(10, 16).Background(pal.Subtle).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
		if detail != nil && detail.loading {
			ui.Text(c, locales.ModelsMetaLoading()).FontSize(11.5).TextColor(pal.TextFaint)
			return
		}
		if detail != nil && detail.err != "" && len(rows) == 0 {
			ui.Text(c, detail.err).FontSize(11.5).TextColor(pal.WarningText)
			return
		}
		if len(rows) == 0 {
			ui.Text(c, locales.ModelsMetaEmpty()).FontSize(11.5).TextColor(pal.TextFaint)
			return
		}
		ui.Row(c).Gap(16).Wrap().Children(func() {
			for _, r := range rows {
				ui.Column(c).Gap(1).Children(func() {
					ui.Text(c, r.k).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
					ui.Text(c, r.v).Font(FontMono).FontSize(11.5).TextColor(t.Text).SingleLine()
				})
			}
		})
	})
}

// modelServers are the apps' servers, whether the last scan saw them
// listen, and the folder Ollama keeps its models in.
func (a *App) modelServers(c *ui.Context, apps []modelApp) {
	listCard(c, locales.ModelsServers(), "", func() {
		for _, m := range apps {
			var caption []string
			if m.app.Source.Kind != inventory.KindUnknown {
				caption = append(caption, sourceName(m.app.Source))
			}
			running := a.listening(m.app.Port)
			if m.app.Port != "" {
				switch {
				case running:
					caption = append(caption, locales.ModelsRunning())
				case m.name == "Ollama":
					caption = append(caption, locales.ModelsStopped())
				default:
					caption = append(caption, locales.ModelsServerOff())
				}
			} else if m.app.Dir != "" {
				caption = append(caption, tilde(m.app.Dir, a.Home))
			}
			title := m.name
			if m.app.Port != "" {
				title = m.name + " · localhost:" + m.app.Port
			}
			listRow(c, title, false, strings.Join(caption, " · "), func() {
				if m.name != "Ollama" {
					return
				}
				action, label := ops.ServiceStart, locales.SetupStart()
				if running {
					action, label = ops.ServiceStop, locales.PortsStop()
				}
				if plan, ok := ops.OllamaServerPlan(action, *m.app, a.detect("databases")); ok {
					on := running
					if toggle(c, "ollama-server-toggle", &on).Label(label).Tooltip(label).Disabled(a.op.running()).Changed() {
						a.Propose(plan)
					}
				}
			})
		}
		for _, m := range apps {
			if m.name != "Ollama" {
				continue
			}
			caption := locales.ModelsNotSet(tilde(m.app.Dir, a.Home))
			if m.app.DirVar != "" {
				caption = tilde(m.app.Dir, a.Home)
			}
			listRow(c, "OLLAMA_MODELS", true, caption, func() {})
		}
		if len(apps) == 0 {
			cardNote(c, locales.ModelsNone())
		}
	})
}

// modelLinks are the MCP servers that ask for a model, and the way to
// Cleanup for the rest.
func (a *App) modelLinks(c *ui.Context, apps []modelApp, servers []inventory.MCPServer) {
	listCard(c, locales.ModelsLinks(), "", func() {
		for _, m := range apps {
			for _, md := range m.app.Models {
				for _, s := range inventory.ModelMentions(servers, md) {
					listRow(c, "MCP "+s.Name+" · "+agentTitle(s.Agent), false, locales.ModelsAsks(md.Name), func() {})
				}
			}
		}
		listRow(c, locales.ModelsRest(), false, locales.ModelsRestCaption(), func() {})
		navListRow(c, "models-cleanup", locales.ModelsOpenCleanup(), locales.ModelsOpenCleanupCaption(), locales.ModelsOpenCleanup(), func() {
			a.cleanupTab = slices.Index(cleanupGroups, cleanup.Models) + 1
			a.router.Push(cleanupPage)
		})
	})
}
