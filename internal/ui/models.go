package ui

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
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
			a.NotifyOps()
			a.Notify()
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
		a.Notify()
	})
	return st
}

// modelPullDialog asks for the name of the Ollama model to download,
// with a link to Ollama's library, then proposes the download.
func (a *App) modelPullDialog() {
	openSig := boundSignal(
		func() bool { a.readGeneral(); return a.modelPullOpen },
		func(v bool) { a.modelPullOpen = v; a.Notify() },
	)
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, 460)
		closeDlg := func() {
			a.modelPullOpen = false
			a.Notify()
		}
		pullSig := boundSignal(
			func() string { a.readGeneral(); return a.modelPull },
			func(v string) { a.modelPull = v; a.Notify() },
		)
		evalPull := func() (ops.Plan, bool, string, bool) {
			a.readSnap()
			a.readGeneral()
			plan, ok := ops.OllamaPullPlan(a.modelPull, a.detect("models"))
			name, _ := ops.OllamaModelName(a.modelPull)
			has := false
			if app := a.ollama(); app != nil {
				has = slices.ContainsFunc(app.Models, func(m inventory.Model) bool { return strings.EqualFold(m.Name, name) })
			}
			return plan, ok, name, has
		}
		next := func() {
			plan, ok, _, has := evalPull()
			if ok && !has {
				closeDlg()
				a.Propose(plan)
			}
		}
		ui.Column().Children(func() {
			dialogHeader(locales.ModelsPullTitle(), locales.ModelsPullLead(), "model-pull-x", closeDlg)
			ui.Column().Style(style.Gap(8), style.Padding(16, dialogPadX)).Children(func() {
				ui.TextInput(pullSig).Placeholder("llama3.2:3b").OnSubmit(next).
					Key("model-pull-name").Label(locales.ModelsPullTitle()).AutoFocus()
				ui.Show(func() bool {
					_, _, _, has := evalPull()
					return has
				}, func() {
					ui.Text(func() string {
						_, _, name, _ := evalPull()
						return locales.ModelsPullHas(name)
					}).Style(style.FontSize(12), style.TextColor(pal.WarningText))
				})
			})
			ui.Row().Style(style.Gap(actionButtonGap), style.Padding(12, dialogPadX), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Link(locales.ModelsPullLibrary()+" ↗", "https://ollama.com/library").Style(style.FontSize(12.5))
				ui.Box().Style(style.Grow(1), style.Height(1))
				ui.Button(locales.Cancel()).Style(style.Height(controlHeight)).OnClick(closeDlg)
				ui.PrimaryButton(locales.Next()).Style(style.Height(controlHeight)).
					Disabled(func() bool {
						_, ok, _, has := evalPull()
						return !ok || has
					}).OnClick(next)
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

func (a *App) modelsView(p page) {
	tabSig := boundSignal(
		func() int { a.readGeneral(); return a.modelsTab },
		func(v int) { a.modelsTab = v; a.Notify() },
	)
	filterSig := boundSignal(
		func() string { a.readGeneral(); return a.modelsFilter },
		func(v string) { a.modelsFilter = v; a.Notify() },
	)
	isNarrow := narrowReader()

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.DynamicOn(func() string {
			a.readSnap()
			a.readGeneral()
			var totalSize int64
			for _, m := range a.modelApps() {
				for _, md := range m.app.Models {
					totalSize += md.Size
				}
			}
			subtitle := p.subtitle()
			if totalSize > 0 {
				subtitle = subtitle + " · " + formatBytes(totalSize)
			}
			return subtitle
		}, func(subtitle string) {
			a.headerWith(p.title(), subtitle, headerExtras{after: func() {
				a.refreshScanButton("models-refresh")
				ui.Show(func() bool {
					a.readSnap()
					return a.ollama() != nil
				}, func() {
					ui.PrimaryButton(locales.ModelsPull()).Key("models-pull").Style(style.Height(controlHeight)).OnClick(func() {
						a.modelPull, a.modelPullOpen = "", true
						a.Notify()
					})
				})
			}})
		})
		a.modelPullDialog()
		ui.Column().Style(style.NoShrink(true), style.Padding(20, 28, 10, 28)).Children(func() {
			ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(isNarrow)).Children(func() {
				ui.Watch(func() [2]int {
					a.readSnap()
					a.readGeneral()
					return [2]int{1 + len(a.modelApps()), a.modelsTab}
				}, func(v, _ [2]int) {
					if v[1] >= v[0] {
						a.modelsTab = v[0] - 1
						tabSig.Set(a.modelsTab)
					}
				})
				ui.DynamicOn(func() string {
					a.readSnap()
					apps := a.modelApps()
					var b strings.Builder
					b.WriteString(strconv.Itoa(a.modelCount()))
					for _, m := range apps {
						b.WriteByte('|')
						b.WriteString(m.name)
						b.WriteByte(':')
						b.WriteString(strconv.Itoa(len(m.app.Models)))
					}
					return b.String()
				}, func(_ string) {
					apps := a.modelApps()
					segs := []segment{{locales.TabAll(), strconv.Itoa(a.modelCount())}}
					for _, m := range apps {
						segs = append(segs, segment{m.name, strconv.Itoa(len(m.app.Models))})
					}
					segments("models-tabs", tabSig, segs)
				})
				ui.Box().Style(style.Grow(1), style.Height(1))
				ui.SearchField(filterSig).Placeholder(locales.CleanupFilter()).
					Key("models-filter").Ref(&a.filterField).Style(style.Height(controlHeight), style.Width(200))
			})
		})
		a.canvasScroll("models-scroll", func() {
			ui.Column().Style(style.Gap(18), style.Padding(4, 28, 24, 28)).Children(func() {
				ui.Dynamic(func() {
					a.readSnap()
					a.readGeneral()
					a.readOps()
					apps := a.modelApps()
					servers := a.mcpServers()
					columns(12, func() {
						if a.Snapshot == nil {
							toolNote(locales.CleanupWaiting())
							return
						}
						if len(apps) == 0 {
							a.modelsEmptyCard()
							return
						}
						a.modelsLoadedCard(apps)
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
						ui.Column().Style(style.Gap(12)).Children(func() {
							for i, m := range apps {
								if a.modelsTab > 0 && a.modelsTab-1 != i {
									continue
								}
								app := m
								a.modelGroup(app, filter, servers, reserveMenu)
							}
						})
					}, func() {
						a.modelServers(apps)
						a.modelLinks(apps, servers)
					})
				})
			})
		})
	})
}

func (a *App) modelsLoadedCard(apps []modelApp) {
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
	listCard(locales.ModelsLoadedSection(), locales.ModelsLoadedCount(len(loaded)), func() {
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
			listRow(md.Name, false, strings.Join(meta, " · "), func() {
				if a.RunInTerminal != nil && len(modelChatArgv(m, md)) > 0 {
					ui.Button(locales.ModelsChatButton()).Key("loaded-chat:"+m.name+":"+md.Name).
						Style(style.Height(rowControlHeight), style.Padding(0, 10)).Tooltip(locales.ModelsChatTooltip()).OnClick(func() {
						a.openModelChat(m, md)
					})
				}
				if m.name == "Ollama" && m.app.Path != "" {
					ui.Button(locales.ModelsUnloadEllipsis()).Key("loaded-unload:"+md.Name).
						Style(style.Height(rowControlHeight), style.Padding(0, 10)).OnClick(func() {
						a.Propose(ops.OllamaStopPlan(md, a.detect("models")))
					})
				} else if md.VRAM > 0 {
					aiTag(formatBytes(md.VRAM), pal.SuccessSoft, pal.SuccessText)
				}
			})
		}
	})
}

func (a *App) refreshScanButton(key string) {
	headerRefreshButton(
		key,
		func() string {
			a.readGeneral()
			if a.Scanning {
				return locales.PortsRefreshing()
			}
			return locales.PortsRefresh()
		},
		func() bool { a.readGeneral(); return a.Scanning },
		a.OnScan == nil,
		a.Scan,
	)
}

func (a *App) modelsEmptyCard() {
	c := ui.Current()
	ui.Column().Style(style.Gap(12), style.Padding(18, 20), style.Radius(12), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider), style.Align(style.Start)).Children(func() {
		ui.Text(locales.ModelsNone()).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
		var mgrs []string
		for _, m := range a.packageManagers() {
			mgrs = append(mgrs, m.ID)
		}
		if plan, ok := ops.OllamaInstallPlan(mgrs, a.detect("models")); ok {
			ui.PrimaryButton(locales.ModelsInstallOllama()).Key("models-install-ollama").Style(style.Height(controlHeight)).OnClick(func() {
				a.Propose(plan)
			})
		} else {
			ui.Button(locales.ModelsDownloadOllama() + " ↗").Key("models-download-ollama").Style(style.Height(controlHeight)).OnClick(func() {
				c.OpenURL("https://ollama.com/download")
			})
		}
	})
}

// modelGroup is an app's models under a row of its name, version and
// source, and the space they take.
func (a *App) modelGroup(m modelApp, filter string, servers []inventory.MCPServer, reserveMenu bool) {
	c := ui.Current()
	var total int64
	for _, md := range m.app.Models {
		total += md.Size
	}
	head := strings.TrimSpace(m.name + " " + m.app.Version)
	if m.app.Source.Kind != inventory.KindUnknown {
		head += " · " + sourceName(m.app.Source)
	}
	titledGroupIsland("model-app:"+m.name, nil, head, func() {
		ui.Text(formatBytes(total)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
	}, func() {
		if m.app.Err != "" {
			cardNote(locales.ModelsReadFailed(m.app.Err))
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
				parts = append(parts, locales.ModelsDownloaded(ago(md.Downloaded)))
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
			row := ui.Row().Key(key).Style(
				style.Gap(12), style.Padding(6, 16), style.MinHeight(44),
				style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0),
				style.Hover(style.Background(pal.RowHover)), colorFade,
			)
			if selected {
				row.Style(style.Background(pal.ActiveRow))
			}
			row.Children(func() {
				selBtn := ui.ButtonBase().Key("model-select:"+key).Style(style.Direction(style.Horizontal), style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Label(md.Name)
				selBtn.Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						clipped(md.Name).Style(style.FontSize(13))
						clipped(strings.Join(parts, " · ")).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint))
					})
				})
				selBtn.OnClick(func() {
					if selected {
						a.modelSelected = ""
					} else {
						a.modelSelected = key
						if m.name == "Ollama" {
							a.ensureOllamaModelInspected(m.app.Path, key, md.Name)
						}
					}
					a.Notify()
				})
				ui.Text(formatBytes(md.Size)).Style(style.Font(FontMono), style.FontSize(12), style.NoShrink(true), style.SingleLine(true))
				name := md.Name
				curModel := md
				askedBy := func() []string {
					var out []string
					for _, s := range inventory.ModelMentions(servers, curModel) {
						out = append(out, s.Name+" · "+agentTitle(s.Agent))
					}
					return out
				}
				ui.Row().Style(style.Gap(2), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					if a.RunInTerminal != nil && len(modelChatArgv(m, curModel)) > 0 {
						iconButton("terminal", locales.ModelsChatTooltip()).OnClick(func() {
							a.openModelChat(m, curModel)
						})
					}
					iconButton("copy", locales.ModelsCopyName()).OnClick(func() {
						c.WriteClipboard(name)
						c.Toast(locales.ModelsNameCopied())
					})
					if reserveMenu {
						switch {
						case m.name == "Ollama" && m.app.Path != "":
							rowMenu(iconButton("ellipsis", locales.MoreActions()), func(menu *ui.Menu) {
								if curModel.Loaded {
									menu.Item(locales.ModelsUnloadEllipsis()).Icon(menuIcon("square")).OnClick(func() {
										a.Propose(ops.OllamaStopPlan(curModel, a.detect("models")))
									})
									menu.Separator()
								}
								dangerItem(menu.Item(locales.RemoveEllipsis()).Icon(menuIcon("trash-2"))).OnClick(func() {
									a.Propose(ops.OllamaRemovePlan(curModel, askedBy(), a.detect("models")))
								})
							})
						case m.name == "LM Studio" && curModel.Path != "":
							rowMenu(iconButton("ellipsis", locales.MoreActions()), func(menu *ui.Menu) {
								dangerItem(menu.Item(locales.RemoveEllipsis()).Icon(menuIcon("trash-2"))).OnClick(func() {
									plan, err := ops.LMStudioRemovePlan(m.app.Dir, curModel, askedBy(), a.detect("models"))
									a.proposeOrSay(plan, err)
								})
							})
						default:
							disabledIconButton("ellipsis", locales.MoreActions())
						}
					}
				})
			})
			if selected {
				a.modelMetaPanel(m, md, key)
			}
		}
		if shown == 0 && m.app.Err == "" {
			if strings.TrimSpace(filter) != "" && len(m.app.Models) > 0 {
				cardNote(locales.NothingMatches())
			} else {
				cardNote(locales.ModelsNoModels())
			}
		}
	})
}

func (a *App) modelMetaPanel(m modelApp, md inventory.Model, key string) {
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
	ui.Column().Key("model-meta:"+key).Style(style.Gap(6), style.Padding(10, 16), style.Background(pal.Subtle), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		if detail != nil && detail.loading {
			ui.Text(locales.ModelsMetaLoading()).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
			return
		}
		if detail != nil && detail.err != "" && len(rows) == 0 {
			ui.Text(detail.err).Style(style.FontSize(11.5), style.TextColor(pal.WarningText))
			return
		}
		if len(rows) == 0 {
			ui.Text(locales.ModelsMetaEmpty()).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
			return
		}
		ui.Row().Style(style.Gap(16), style.Wrap(true)).Children(func() {
			for _, r := range rows {
				ui.Column().Style(style.Gap(1)).Children(func() {
					ui.Text(r.k).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
					ui.Text(r.v).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.Text), style.SingleLine(true))
				})
			}
		})
	})
}

// modelServers are the apps' servers, whether the last scan saw them
// listen, and the folder Ollama keeps its models in.
func (a *App) modelServers(apps []modelApp) {
	listCard(locales.ModelsServers(), "", func() {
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
			listRow(title, false, strings.Join(caption, " · "), func() {
				if m.name != "Ollama" {
					return
				}
				action, label := ops.ServiceStart, locales.SetupStart()
				if running {
					action, label = ops.ServiceStop, locales.PortsStop()
				}
				if plan, ok := ops.OllamaServerPlan(action, *m.app, a.detect("databases")); ok {
					isRunning := running
					p := plan
					toggleAction("ollama-server-toggle", func() bool { return isRunning }, func(bool) {
						a.Propose(p)
					}).Label(label).Tooltip(label).Disabled(a.op.running())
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
			listRow("OLLAMA_MODELS", true, caption, func() {})
		}
		if len(apps) == 0 {
			cardNote(locales.ModelsNone())
		}
	})
}

// modelLinks are the MCP servers that ask for a model, and the way to
// Cleanup for the rest.
func (a *App) modelLinks(apps []modelApp, servers []inventory.MCPServer) {
	listCard(locales.ModelsLinks(), "", func() {
		for _, m := range apps {
			for _, md := range m.app.Models {
				for _, s := range inventory.ModelMentions(servers, md) {
					listRow("MCP "+s.Name+" · "+agentTitle(s.Agent), false, locales.ModelsAsks(md.Name), func() {})
				}
			}
		}
		listRow(locales.ModelsRest(), false, locales.ModelsRestCaption(), func() {})
		navListRow("models-cleanup", locales.ModelsOpenCleanup(), locales.ModelsOpenCleanupCaption(), locales.ModelsOpenCleanup(), func() {
			a.cleanupTab = slices.Index(cleanupGroups, cleanup.Models) + 1
			a.Notify()
			a.router.Push(cleanupPage)
		})
	})
}
