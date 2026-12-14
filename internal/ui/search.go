package ui

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/forge"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/issues"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/versions"
	"github.com/Blinks44/hearth/locales"
)

// searchResult keeps data and a deferred action, never a build's elements.
type searchResult struct {
	id, group, title, detail, icon, words, badge string
	open                                         func()
}

type searchCacheKey struct {
	snap               *inventory.Snapshot
	projectsN          int
	project0           *projects.Project
	hiddenN            int
	pkgUpdN            int
	containersN        int
	podsN              int
	servicesN          int
	forwardsN          int
	workspacesSig      string
	mcpProfilesSig     string
	forgeSig           string
	hasBrewDoctor      bool
	hasBlueprintExport bool
	hasBlueprintImport bool
	home               string
	langMarker         string
	hasChoose          bool
	day                int
	nodeV              *versions.Node
	goV                *versions.Go
	pyV                *versions.Cycles
	phpV               *versions.Cycles
	rustV              *versions.Cycles
	rubyV              *versions.Cycles
	javaV              *versions.Cycles
	dotnetV            *versions.Dotnet
	bunV               *versions.Latest
}

type searchState struct {
	open       bool
	available  bool // the lists of versions to install are searched
	query      string
	selected   int
	scroll     bool // the keyboard moved the selection: bring it into view
	recent     []string
	recentInit bool

	indexKey    searchCacheKey
	indexCached []searchResult
	indexValid  bool
	availKey    searchCacheKey
	availCached []searchResult
	availValid  bool
	indexBuilds int
}

func (a *App) syncSearchRecent() {
	if !a.search.recentInit {
		a.search.recentInit = true
		if len(a.search.recent) == 0 && len(a.RecentSearches) > 0 {
			a.search.recent = slices.Clone(a.RecentSearches)
			if len(a.search.recent) > 8 {
				a.search.recent = a.search.recent[:8]
			}
		}
	}
}

func (a *App) clearSearchRecent() {
	a.search.recent = nil
	a.search.recentInit = true
	a.RecentSearches = nil
	a.search.selected = 0
	a.savePreferences()
}

func (a *App) toggleSearch() {
	a.syncSearchRecent()
	a.search.open = !a.search.open
	a.search.available = false
	a.search.query = ""
	a.search.selected = 0
	a.search.scroll = false
}

// searchAvailable switches between the local results and the versions to
// install, from the first result.
func (a *App) searchAvailable(on bool) {
	a.search.available, a.search.selected = on, 0
}

func (a *App) clusterSearchCounts() (podsN, servicesN int) {
	if a.cluster.data != nil {
		podsN += len(a.cluster.data.Pods)
		servicesN += len(a.cluster.data.Services)
	}
	for _, cached := range a.cluster.cache {
		podsN += len(cached.Pods)
		servicesN += len(cached.Services)
	}
	return podsN, servicesN
}

func (a *App) searchKey(now time.Time) searchCacheKey {
	var p0 *projects.Project
	if len(a.Projects) > 0 {
		p0 = &a.Projects[0]
	}
	podsN, servicesN := a.clusterSearchCounts()
	return searchCacheKey{
		snap:               a.Snapshot,
		projectsN:          len(a.Projects),
		project0:           p0,
		hiddenN:            len(a.Hidden),
		pkgUpdN:            len(a.PackageUpdates),
		containersN:        len(a.engine.containers.items),
		podsN:              podsN,
		servicesN:          servicesN,
		forwardsN:          len(a.activeForwards()),
		workspacesSig:      a.workspaceSearchSig(),
		mcpProfilesSig:     a.mcpProfilesSearchSig(),
		forgeSig:           a.forgeSearchSig(),
		hasBrewDoctor:      a.RunBrewDoctor != nil,
		hasBlueprintExport: a.SaveBlueprint != nil && a.Snapshot != nil,
		hasBlueprintImport: a.OpenBlueprint != nil,
		home:               a.Home,
		langMarker:         locales.SearchTools(),
		hasChoose:          a.ChooseFolder != nil,
		day:                now.Year()*1000 + now.YearDay(),
		nodeV:              a.NodeVersions,
		goV:                a.GoVersions,
		pyV:                a.PythonVersions,
		phpV:               a.PHPVersions,
		rustV:              a.RustVersions,
		rubyV:              a.RubyVersions,
		javaV:              a.JavaVersions,
		dotnetV:            a.DotnetVersions,
		bunV:               a.BunLatest,
	}
}

func (a *App) mcpProfilesSearchSig() string {
	if len(a.MCPProfiles) == 0 && a.ActiveMCPProfile == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString(a.ActiveMCPProfile)
	for _, p := range a.MCPProfiles {
		b.WriteByte('|')
		b.WriteString(p.ID)
		b.WriteByte(':')
		b.WriteString(p.Name)
	}
	return b.String()
}

func (a *App) forgeSearchSig() string {
	if len(a.ForgeHosts) == 0 && len(a.forge.inbox.Authored) == 0 && len(a.forge.inbox.ReviewRequested) == 0 && len(a.forge.repo.prs) == 0 {
		return ""
	}
	var b strings.Builder
	for _, h := range a.ForgeHosts {
		b.WriteString(h.ID)
		b.WriteByte(':')
		b.WriteString(h.Name)
		b.WriteByte(':')
		b.WriteString(h.Username)
		b.WriteByte('|')
	}
	b.WriteString(strconv.Itoa(len(a.forge.inbox.Authored)))
	b.WriteByte('/')
	b.WriteString(strconv.Itoa(len(a.forge.inbox.ReviewRequested)))
	b.WriteByte('/')
	b.WriteString(strconv.Itoa(len(a.forge.repo.prs)))
	return b.String()
}

func (a *App) workspaceSearchSig() string {
	if len(a.ProjectWorkspaces) == 0 {
		return ""
	}
	var b strings.Builder
	for _, ws := range a.ProjectWorkspaces {
		if ws.Empty() {
			continue
		}
		b.WriteString(ws.ProjectPath)
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(ws.StepCount()))
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(int(a.workspaceRunState(ws.ProjectPath).Phase)))
		if proj, ok := a.projectByDir(ws.ProjectPath); ok && a.workspaceActive(proj) {
			b.WriteString(":1;")
		} else {
			b.WriteString(":0;")
		}
	}
	return b.String()
}

func (a *App) resetPageTab(path string) {
	switch path {
	case "/tools/node":
		a.nodeTab = 0
	case "/tools/go":
		a.goTab = 0
	case "/tools/python":
		a.pythonTab = 0
	case "/tools/php":
		a.phpTab = 0
	case "/tools/rust":
		a.rustTab = 0
	case "/tools/ruby":
		a.rubyTab = 0
	case "/tools/java":
		a.javaTab = 0
	case "/tools/dotnet":
		a.dotnetTab = 0
	case "/tools/bun":
		a.bunTab = 0
	case "/tools/jspm":
		a.jspmTab = 0
	case "/system/packages":
		a.packageTab = 0
	case pathPage:
		a.pathTab = 0
	case problemsPage:
		a.problemsTab = 0
	case cliPage:
		a.cliTab = 0
	case kubePage:
		a.kubeTab = 0
	case mobilePage:
		a.mobileTab = 0
	case editorsPage:
		a.editorsTab = 0
	}
}

func (a *App) searchIndex() []searchResult {
	return a.searchIndexAt(time.Now())
}

func (a *App) searchIndexAt(now time.Time) []searchResult {
	key := a.searchKey(now)
	if a.search.indexValid && a.search.indexKey == key {
		return a.search.indexCached
	}
	var out []searchResult
	add := func(r searchResult) { out = append(out, r) }
	all := pages()
	for _, p := range all {
		path := p.path
		add(searchResult{id: path, group: locales.SearchTools(), title: p.title(), detail: p.subtitle(), icon: p.icon, open: func() {
			a.resetPageTab(path)
			a.router.Push(path)
		}})
	}
	add(searchResult{
		id: changesPage.path, group: locales.SearchTools(),
		title: changesPage.title(), detail: changesPage.subtitle(),
		words: "changes history diff scan log", icon: changesPage.icon,
		open: func() { a.router.Push(changesPage.path) },
	})
	add(searchResult{
		id: apiInspectorPage, group: locales.SearchTools(),
		title: locales.ApiInspectorTitle(), detail: locales.ApiInspectorSubtitle(),
		words: "http https webhook proxy proxyman traffic inspector", icon: "lucide/activity",
		open: func() { a.router.Push(apiInspectorPage) },
	})
	for _, src := range a.apiSources() {
		item := src
		add(searchResult{
			id:     "api:" + item.id,
			group:  locales.ApiTitle(),
			title:  item.name,
			detail: item.subtitle,
			words:  "api http rest openapi swagger postman collection",
			icon:   "lucide/globe",
			open:   func() { a.openAPISource(item) },
		})
	}
	if a.Snapshot != nil {
		for _, tool := range a.Snapshot.Tools {
			target := "/tools/" + tool.Tool
			switch tool.Tool {
			case "npm", "pnpm", "yarn", "corepack":
				target = "/tools/jspm"
			case "packages":
				target = "/system/packages"
			}
			if !slices.ContainsFunc(all, func(p page) bool { return p.path == target }) {
				continue
			}
			for _, in := range searchCopies(tool) {
				name := tool.Tool
				if in.Tool != "" {
					name = in.Tool
				}
				detail := strings.Trim(in.Source.Manager+" · "+tilde(in.Path, a.Home), " ·")
				to := target
				if tool.Cli != nil && slices.Contains(kubeCommands, in.Tool) {
					to = kubePage
				}
				add(searchResult{id: "version:" + tool.Tool + ":" + in.Path, group: locales.SearchVersions(), title: strings.TrimSpace(name + " " + in.Version), detail: detail, icon: "lucide/box", open: func() {
					a.resetPageTab(to)
					a.router.Push(to)
				}})
			}
		}
		for _, k := range a.cliState().KubeContexts {
			if !k.Shadowed {
				add(searchResult{id: "kube:" + k.Name, group: locales.KubeContextsCard(), title: k.Name, detail: strings.Trim(k.Cluster+" · "+tilde(k.File, a.Home), " ·"), icon: "brand/kubernetes", open: func() {
					a.kubeTab, a.kubeFilter = 0, k.Name
					a.router.Push(kubePage)
				}})
			}
		}
	}

	// Live Docker containers (active engine watch + last scan's port/compose containers).
	a.indexDockerContainers(add)
	// Live Kubernetes pods & services (when a cluster has been read).
	a.indexKubeWorkloads(add)
	// Active listening ports and kubectl port-forwards.
	a.indexPortsAndForwards(add)

	for _, p := range a.Projects {
		proj := p
		var reqs []string
		for _, r := range proj.Requirements {
			reqs = append(reqs, r.Tool+" "+r.Want+" "+r.File)
		}
		add(searchResult{
			id:     projectPath(proj.Dir),
			group:  locales.SearchProjectsAndScripts(),
			title:  filepath.Base(proj.Dir),
			detail: cmp.Or(strings.Join(reqs, " · "), tilde(proj.Dir, a.Home)),
			words:  proj.Dir + " project",
			badge:  locales.SearchBadgeProject(),
			icon:   "lucide/folder-git-2",
			open:   func() { a.router.Push(projectPath(proj.Dir)) },
		})
		for _, sc := range proj.Scripts {
			script := sc
			detail := filepath.Base(proj.Dir)
			if script.Command != "" {
				detail += " · " + script.Command
			} else if script.Source != "" {
				detail += " · " + script.Source
			}
			add(searchResult{
				id:     "script:" + proj.Dir + ":" + script.Name,
				group:  locales.SearchProjectsAndScripts(),
				title:  script.Name,
				detail: detail,
				words:  filepath.Base(proj.Dir) + " " + script.Source + " " + script.Command + " " + script.Description + " script",
				badge:  locales.SearchBadgeScript(),
				icon:   "lucide/play",
				open: func() {
					a.projectTab = 1
					a.projectTabDir = proj.Dir
					a.scriptFilter = script.Name
					a.scriptFilterDir = proj.Dir
					a.router.Push(projectPath(proj.Dir))
				},
			})
		}
		if ws, ok := a.ProjectWorkspace(proj.Dir); ok && !ws.Empty() {
			name := filepath.Base(proj.Dir)
			active := a.workspaceActive(proj)
			title := locales.WorkspaceSearchStart(name)
			icon := "lucide/play"
			if active {
				title = locales.WorkspaceSearchStop(name)
				icon = "lucide/square"
			}
			add(searchResult{
				id:     "workspace:" + proj.Dir,
				group:  locales.SearchProjectsAndScripts(),
				title:  title,
				detail: tilde(proj.Dir, a.Home),
				words:  name + " workspace preset start stop launch " + proj.Dir,
				badge:  locales.WorkspaceTitle(),
				icon:   icon,
				open: func() {
					a.triggerWorkspaceToggle(proj)
				},
			})
		}
	}
	for _, h := range a.ForgeHosts {
		host := h
		detail := store.ForgeHostname(host.BaseURL)
		if host.Username != "" {
			detail += " · @" + host.Username
		}
		add(searchResult{
			id:     "forge-host:" + host.ID,
			group:  locales.ForgePaletteGroup(),
			title:  host.DisplayName(),
			detail: detail,
			words:  host.Kind + " " + host.BaseURL + " " + host.Username + " github gitlab pr mr pipeline",
			badge:  forgeProviderTitle(host.Kind),
			icon:   "brand/git",
			open: func() {
				a.openForgeHost(host.ID)
			},
		})
	}
	addForgePR := func(hostID string, pr forge.PullRequest) {
		if hostID == "" || pr.RepoFullName == "" || pr.Number <= 0 {
			return
		}
		h, ok := store.FindForgeHost(a.ForgeHosts, hostID)
		kind := store.ForgeKindGitHub
		if ok {
			kind = h.Kind
		}
		pfx := forgePRPrefix(kind)
		add(searchResult{
			id:     "forge-pr:" + hostID + ":" + pr.RepoFullName + ":" + strconv.Itoa(pr.Number),
			group:  locales.ForgePaletteGroup(),
			title:  pfx + strconv.Itoa(pr.Number) + " " + pr.Title,
			detail: pr.RepoFullName + " · " + pr.SourceBranch,
			words:  pr.RepoFullName + " " + pr.SourceBranch + " " + pr.Author + " pr mr pull merge request",
			badge:  forgeProviderTitle(kind),
			icon:   "lucide/git-branch",
			open: func() {
				a.openForgeRepo(hostID, pr.RepoFullName, "prs", pr.Number)
			},
		})
	}
	for _, pr := range a.forge.inbox.ReviewRequested {
		addForgePR(a.forge.hostID, pr)
	}
	for _, pr := range a.forge.inbox.Authored {
		addForgePR(a.forge.hostID, pr)
	}
	for _, pr := range a.forge.repo.prs {
		addForgePR(a.forge.repo.hostID, pr)
	}
	for _, ag := range a.agents() {
		id := ag.ID
		detail := locales.AgentNotFound()
		words := id
		if ag.Found() {
			path := ag.App
			if active := inventory.TerminalCopy(ag.Installations); active >= 0 {
				path = ag.Installations[active].Path
				words += " " + ag.Installations[active].Source.Manager
			} else if len(ag.Installations) > 0 {
				path = ag.Installations[0].Path
				words += " " + ag.Installations[0].Source.Manager
			}
			detail = strings.Trim(agentVersion(ag)+" · "+tilde(path, a.Home), " ·")
		}
		add(searchResult{id: "agent:" + id, group: locales.AiAgentsTitle(), title: agentTitle(id), detail: detail, words: words, icon: agentIcon(id), open: func() {
			a.router.Push(agentPath(id))
		}})
	}
	for _, app := range a.modelApps() {
		for _, m := range app.app.Models {
			detail := strings.Trim(app.name+" · "+formatBytes(m.Size)+" · "+m.Format, " ·")
			add(searchResult{id: "model:" + app.name + ":" + m.Name, group: locales.ModelsTitle(), title: m.Name, detail: detail, words: app.name + " " + m.Format + " " + m.Quant, icon: "lucide/cpu", open: func() {
				a.router.Push(modelsPage)
			}})
		}
	}
	for _, sk := range a.allSkills() {
		if len(sk.Paths) == 0 {
			continue
		}
		add(searchResult{id: "skill:" + skillKey(sk), group: locales.SkillsTitle(), title: sk.Name, detail: sk.Description, words: sk.Project, icon: "lucide/puzzle", open: func() {
			a.skillAgent, a.skillQuery, a.skillScope, a.skillProject = "", "", 0, ""
			a.skillChosen = skillKey(sk)
			a.loadSkill(sk)
			a.router.Push(skillsPage)
		}})
	}
	for _, m := range a.mcpItems() {
		add(searchResult{id: "mcp:" + m.key(), group: "MCP", title: m.name, detail: strings.Join(m.agents(), " · "), words: m.project, icon: "lucide/plug", open: func() {
			a.mcpAgent, a.mcpQuery, a.mcpScope = "", "", 0
			a.mcpChosen = m.key()
			a.router.Push(mcpPage)
		}})
	}
	if len(a.MCPProfiles) > 0 {
		add(searchResult{
			id:     "mcp-profile:all",
			group:  "MCP",
			title:  locales.CmdSwitchMCPProfile(locales.McpProfileAll()),
			detail: locales.McpProfileAll(),
			words:  "mcp profile switch all servers",
			icon:   "lucide/sliders-horizontal",
			open: func() {
				a.SwitchMCPProfile("")
			},
		})
		for _, prof := range a.MCPProfiles {
			p := prof
			add(searchResult{
				id:     "mcp-profile:" + p.ID,
				group:  "MCP",
				title:  locales.CmdSwitchMCPProfile(p.Name),
				detail: strings.Join(p.Servers, ", "),
				words:  "mcp profile switch " + p.Name + " " + strings.Join(p.Servers, " "),
				icon:   "lucide/sliders-horizontal",
				open: func() {
					a.SwitchMCPProfile(p.ID)
				},
			})
		}
	}
	if a.Snapshot != nil {
		found := issues.FindWithLists(a.Snapshot, a.Projects, a.issueLists(), now)
		visible, _ := a.visibleIssues(found)
		for _, it := range visible {
			icon := "lucide/triangle-alert"
			if it.severity == issues.Info {
				icon = "lucide/info"
			}
			title := it.title
			add(searchResult{id: "issue:" + it.key, group: locales.ProblemsTitle(), title: it.title, detail: it.explain, icon: icon, open: func() {
				a.problemsTab = 0
				a.problemsFilter = title
				a.router.Push(problemsPage)
			}})
		}
		seenPath := map[string]bool{}
		for _, entry := range a.Snapshot.TerminalPath {
			if entry.Dir == "" || seenPath[entry.Dir] {
				continue
			}
			seenPath[entry.Dir] = true
			dir := entry.Dir
			detail := "PATH"
			if len(entry.Sources) > 0 {
				detail = "PATH · " + tilde(entry.Sources[0].File, a.Home)
			}
			add(searchResult{id: "path:" + dir, group: locales.PathTitle(), title: tilde(dir, a.Home), detail: detail, words: dir + " path", icon: "lucide/terminal", open: func() {
				a.pathTab = 0
				a.pathFilter = dir
				a.router.Push(pathPage)
			}})
		}
		for _, v := range a.Snapshot.Variables {
			name := v.Name
			raw := v.Terminal
			if raw == "" {
				raw = v.GUI
			}
			val := tilde(raw, a.Home)
			if val == "" {
				val = "—"
			}
			add(searchResult{id: "var:" + name, group: locales.PathTitle(), title: name, detail: val, words: name + " " + raw + " env", icon: "lucide/terminal", open: func() {
				a.pathTab = 2
				a.pathFilter = name
				a.router.Push(pathPage)
			}})
		}
		for _, m := range a.packageManagers() {
			mgr := m
			if checked, ok := a.PackageUpdates[m.Path]; ok {
				mgr = checked
			}
			mgrPath := mgr.Path
			for _, pkg := range mgr.Packages {
				pkgName := pkg.Name
				detail := strings.Trim(mgr.Name+" · "+pkg.Version, " ·")
				if pkg.Available != "" {
					detail += " → " + pkg.Available
				}
				add(searchResult{id: "pkg:" + mgrPath + ":" + packageKey(pkg), group: locales.PackageManagersTitle(), title: pkgName, detail: detail, words: mgr.ID + " " + pkg.Kind, icon: "lucide/package", open: func() {
					a.openPackageSearch(mgrPath, pkgName)
				}})
			}
		}
	}
	for _, e := range a.setupEntries() {
		entry := e
		title := setupTitle(entry.ID)
		detail := locales.InstallTitle()
		if ms := entry.On(goos); len(ms) > 0 {
			detail = locales.InstallTitle() + " · " + managerTitle(ms[0])
		}
		add(searchResult{id: "install:" + entry.ID, group: locales.InstallTitle(), title: title, detail: detail, words: entry.ID + " install", icon: setupToolIcon(entry.ID), open: func() {
			a.setup.wizard = false
			a.setup.step = 0
			a.setup.query = ""
			a.setup.filter = 0
			a.setup.cat = catAll
			cat := setupCategory(entry)
			if cat != catAll {
				if a.setup.more == nil {
					a.setup.more = map[installCat]bool{}
				}
				a.setup.more[cat] = true
				if a.setupHave(entry.ID) {
					if a.setup.showHave == nil {
						a.setup.showHave = map[installCat]bool{}
					}
					a.setup.showHave[cat] = true
				}
			}
			a.router.Push(setupPage)
		}})
	}
	add(searchResult{
		id: "action:scan", group: locales.SearchActions(),
		title: locales.Scan(), detail: locales.SearchActionScanSub(),
		badge: locales.SearchBadgeAction(), icon: "lucide/refresh-cw", open: a.Scan,
	})
	if a.RunBrewDoctor != nil {
		for _, m := range a.packageManagers() {
			if m.ID == "brew" {
				brewMgr := m
				add(searchResult{
					id: "action:brew-doctor", group: locales.SearchActions(),
					title: locales.SearchActionBrewDoctor(), detail: locales.SearchActionBrewDoctorSub(),
					words: "brew doctor homebrew health check",
					badge: locales.SearchBadgeAction(), icon: "lucide/activity",
					open: func() {
						a.packageManager = brewMgr.Path
						a.pkg.view = pkgViewOverview
						a.router.Push(packagesManagerPath(brewMgr.Path))
						a.triggerBrewDoctor(brewMgr)
					},
				})
				break
			}
		}
	}
	if a.ChooseFolder != nil {
		add(searchResult{
			id: "action:project", group: locales.SearchActions(),
			title: locales.AddProjectTitle(), detail: locales.SearchActionProjectSub(),
			badge: locales.SearchBadgeAction(), icon: "lucide/folder-open", open: a.ChooseFolder,
		})
	}
	if a.BuildPlan != nil {
		add(searchResult{
			id: "action:new-project", group: locales.SearchActions(),
			title: locales.ProjectCreateTitle(), detail: locales.ProjectCreateNote(),
			words: "new create project scaffold laravel php go rust next nuxt rsbuild sveltekit astro tanstack adonis vite hono expo",
			badge: locales.SearchBadgeAction(), icon: "lucide/sparkles", open: a.openCreateProjectDialog,
		})
		add(searchResult{
			id: "action:clone-project", group: locales.SearchActions(),
			title: locales.GitCloneTitle(), detail: locales.GitCloneNote(),
			words: "git clone repo project",
			badge: locales.SearchBadgeAction(), icon: "lucide/git-branch", open: a.openCloneDialog,
		})
	}
	if a.SaveBlueprint != nil && a.Snapshot != nil {
		add(searchResult{
			id: "action:blueprint-export", group: locales.SearchActions(),
			title: locales.BlueprintExport(), detail: locales.BlueprintExportSub(),
			words: "export blueprint yaml backup share environment setup",
			badge: locales.SearchBadgeAction(), icon: "lucide/download", open: a.openBlueprintExport,
		})
	}
	if a.OpenBlueprint != nil {
		add(searchResult{
			id: "action:blueprint-import", group: locales.SearchActions(),
			title: locales.BlueprintImport(), detail: locales.BlueprintCardCaption(),
			words: "import blueprint yaml restore environment setup",
			badge: locales.SearchBadgeAction(), icon: "lucide/folder-open", open: a.openBlueprintImport,
		})
	}
	add(searchResult{
		id: "action:tour", group: locales.SearchActions(),
		title: locales.TourName(), detail: locales.TourHint(),
		words: "tour welcome onboarding guide replay",
		badge: locales.SearchBadgeAction(), icon: "lucide/sparkles", open: a.StartWelcome,
	})
	add(searchResult{
		id: "action:versions", group: locales.SearchActions(),
		title: locales.SearchAvailable(), detail: locales.SearchVersions(),
		words: "version", badge: locales.SearchBadgeAction(), icon: "lucide/download",
		open: func() {
			a.search.open, a.search.query = true, ""
			a.searchAvailable(true)
		},
	})
	a.search.indexKey = key
	a.search.indexCached = out
	a.search.indexValid = true
	a.search.indexBuilds++
	return out
}

func (a *App) indexDockerContainers(add func(searchResult)) {
	var selectedCtx string
	var portContainers, composeContainers []inventory.DockerPortContainer
	if a.Snapshot != nil {
		if st, ok := a.Snapshot.Tool("docker"); ok && st.Docker != nil {
			selectedCtx = st.Docker.Selected
			portContainers = st.Docker.PortContainers
			composeContainers = st.Docker.ComposeContainers
		}
	}
	openContainer := func(name string) func() {
		return func() {
			if selectedCtx != "" && a.dockerOpenable(selectedCtx) {
				a.engine.view = dockerContainers
				a.engine.containers.query = name
				a.router.Push(dockerEnginePath(selectedCtx))
				return
			}
			a.router.Push(dockerPage)
		}
	}
	seen := map[string]bool{}
	for _, ct := range a.engine.containers.items {
		name := strings.TrimPrefix(ct.Name, "/")
		if name == "" {
			name = ct.ID
		}
		key := cmp.Or(ct.ID, name)
		if key == "" || seen[key] || seen[name] {
			continue
		}
		seen[key], seen[name] = true, true
		detail := strings.Trim(ct.Image+" · "+ct.State.Status, " ·")
		words := strings.Join([]string{"docker container", ct.ID, ct.Image, ct.Compose.Name, ct.State.Status}, " ")
		add(searchResult{
			id:     "container:" + name,
			group:  locales.SearchContainersAndPods(),
			title:  name,
			detail: detail,
			words:  words,
			badge:  locales.SearchBadgeContainer(),
			icon:   "lucide/container",
			open:   openContainer(name),
		})
	}
	for _, list := range [][]inventory.DockerPortContainer{portContainers, composeContainers} {
		for _, ct := range list {
			name := strings.TrimPrefix(ct.Name, "/")
			if name == "" {
				name = ct.ID
			}
			key := cmp.Or(ct.ID, name)
			if key == "" || seen[key] || seen[name] {
				continue
			}
			seen[key], seen[name] = true, true
			detail := strings.Trim(ct.Image+" · "+cmp.Or(ct.Status, ct.StatusText), " ·")
			if len(ct.Ports) > 0 {
				detail = strings.Trim(detail+" · :"+strings.Join(ct.Ports, ", :"), " ·")
			}
			words := strings.Join([]string{"docker container", ct.ID, ct.Image, ct.ComposeProject, ct.ComposeService, strings.Join(ct.Ports, " ")}, " ")
			add(searchResult{
				id:     "container:" + name,
				group:  locales.SearchContainersAndPods(),
				title:  name,
				detail: detail,
				words:  words,
				badge:  locales.SearchBadgeContainer(),
				icon:   "lucide/container",
				open:   openContainer(name),
			})
		}
	}
}

func (a *App) indexKubeWorkloads(add func(searchResult)) {
	ctxName := a.cluster.entry.context.Name
	if ctxName == "" {
		for _, ctx := range a.cliState().Contexts {
			if ctx.Tool == "kubectl" && ctx.Name != "" {
				ctxName = ctx.Name
				break
			}
		}
	}
	if ctxName == "" {
		for _, k := range a.cliState().KubeContexts {
			if !k.Shadowed {
				ctxName = k.Name
				break
			}
		}
	}
	openKube := func(kind int, query string) func() {
		return func() {
			a.cluster.kind = kind
			a.cluster.query = query
			if ctxName != "" {
				a.router.Push(kubeClusterPath(ctxName))
				return
			}
			a.router.Push(kubePage)
		}
	}
	var clusters []*kube.Cluster
	if a.cluster.data != nil {
		clusters = append(clusters, a.cluster.data)
	}
	for _, c := range a.cluster.cache {
		cc := c
		clusters = append(clusters, &cc)
	}
	seenPod := map[string]bool{}
	seenSvc := map[string]bool{}
	for _, cl := range clusters {
		for _, pod := range cl.Pods {
			key := pod.Namespace + "/" + pod.Name
			if pod.Name == "" || seenPod[key] {
				continue
			}
			seenPod[key] = true
			detail := strings.Trim(pod.Namespace+" · "+cmp.Or(pod.Reason, pod.Phase), " ·")
			add(searchResult{
				id:     "pod:" + key,
				group:  locales.SearchContainersAndPods(),
				title:  pod.Name,
				detail: detail,
				words:  "k8s kubernetes pod " + pod.Namespace + " " + pod.Phase + " " + pod.Reason,
				badge:  locales.SearchBadgePod(),
				icon:   "brand/kubernetes",
				open:   openKube(kindPods, pod.Name),
			})
		}
		for _, svc := range cl.Services {
			key := svc.Namespace + "/" + svc.Name
			if svc.Name == "" || seenSvc[key] {
				continue
			}
			seenSvc[key] = true
			detail := strings.Trim(svc.Namespace+" · "+svc.Type+" · "+svc.ClusterIP, " ·")
			add(searchResult{
				id:     "k8s-svc:" + key,
				group:  locales.SearchContainersAndPods(),
				title:  svc.Name,
				detail: detail,
				words:  "k8s kubernetes service " + svc.Namespace + " " + svc.Type + " " + svc.ClusterIP,
				badge:  locales.SearchBadgePort(),
				icon:   "brand/kubernetes",
				open:   openKube(kindServices, svc.Name),
			})
		}
	}
}

func (a *App) indexPortsAndForwards(add func(searchResult)) {
	for _, r := range a.portRows() {
		port := r.Port
		proc := cmp.Or(r.Process, locales.PortsOther())
		title := ":" + port + " " + proc
		detail := portBindAddress(r.Addresses)
		if r.Project != "" {
			detail = filepath.Base(r.Project) + " · " + detail
		}
		if r.PID != "" {
			detail = strings.Trim(detail+" · PID "+r.PID, " ·")
		}
		add(searchResult{
			id:     "port:" + port + ":" + r.PID,
			group:  locales.SearchPortsAndServices(),
			title:  title,
			detail: detail,
			words:  "port listen localhost " + port + " " + proc + " " + r.Project,
			badge:  locales.SearchBadgePort(),
			icon:   "lucide/network",
			open: func() {
				a.router.Push(portsPathWithFilter(port))
			},
		})
	}
	for _, f := range a.activeForwards() {
		localStr := strconv.Itoa(f.target.Local)
		title := ":" + localStr + " → " + f.target.Name
		detail := strings.Trim(f.target.Namespace+" · :"+strconv.Itoa(f.target.Remote)+" · "+f.target.Context, " ·")
		add(searchResult{
			id:     "forward:" + localStr + ":" + f.target.Namespace + ":" + f.target.Name,
			group:  locales.SearchPortsAndServices(),
			title:  title,
			detail: detail,
			words:  "port-forward kubectl k8s port " + localStr + " " + f.target.Namespace + " " + f.target.Name,
			badge:  locales.SearchBadgePort(),
			icon:   "lucide/network",
			open: func() {
				a.router.Push(portsPathWithFilter(localStr))
			},
		})
	}
}

func (a *App) searchResults() []searchResult {
	return a.searchResultsAt(time.Now())
}

func (a *App) searchResultsAt(now time.Time) []searchResult {
	a.syncSearchRecent()
	all := a.searchIndexAt(now)
	if a.search.available {
		all = a.availableSearchIndex(now)
	}
	query := strings.TrimSpace(strings.ToLower(a.search.query))
	q := strings.Fields(query)
	var out []searchResult
	if len(q) == 0 && a.search.available {
		return all[:min(len(all), 60)]
	}
	if len(q) == 0 {
		for _, id := range a.search.recent {
			if i := slices.IndexFunc(all, func(r searchResult) bool { return r.id == id }); i >= 0 {
				r := all[i]
				r.group = locales.SearchRecent()
				r.badge = locales.SearchBadgeRecent()
				out = append(out, r)
			}
		}
		for _, r := range all {
			if r.group == locales.SearchActions() {
				out = append(out, r)
			}
		}
		return out
	}
	type scored struct {
		result searchResult
		rank   int
	}
	var matched []scored
	for _, r := range all {
		title := strings.ToLower(r.title)
		text := title + " " + strings.ToLower(r.detail+" "+r.words)
		if slices.ContainsFunc(q, func(word string) bool { return !strings.Contains(text, word) }) {
			continue
		}
		rank := 4
		switch {
		case title == query:
			rank = 0
		case strings.HasPrefix(title, query):
			rank = 1
		case strings.Contains(title, query):
			rank = 2
		case !slices.ContainsFunc(q, func(word string) bool { return !strings.Contains(title, word) }):
			rank = 3
		}
		matched = append(matched, scored{result: r, rank: rank})
	}
	slices.SortStableFunc(matched, func(a, b scored) int {
		return cmp.Compare(a.rank, b.rank)
	})
	limit := min(len(matched), 60)
	out = make([]searchResult, limit)
	for i := range limit {
		out[i] = matched[i].result
	}
	return out
}

func (a *App) openSearchResult(r searchResult) {
	a.search.open = false
	if strings.HasPrefix(r.id, "action:") {
		r.open()
		return
	}
	a.syncSearchRecent()
	a.search.recent = slices.DeleteFunc(a.search.recent, func(id string) bool { return id == r.id })
	a.search.recent = append([]string{r.id}, a.search.recent...)
	if len(a.search.recent) > 8 {
		a.search.recent = a.search.recent[:8]
	}
	a.RecentSearches = slices.Clone(a.search.recent)
	a.savePreferences()
	r.open()
}

func (a *App) searchButton(c *ui.Context) {
	pal := Colors(c.Theme())
	vibrant := c.Vibrancy()
	bg := pal.Subtle
	hoverBg := pal.Muted
	if vibrant {
		bg = pal.Subtle.Alpha(0.55)
		hoverBg = pal.SidebarGlassHover
	}
	btn := ui.ButtonBase(c.Key("open-search")).Height(30).Shrink(0).Margin(0, 0, 10, 0).Padding(0, 9).Gap(7).AlignItems(ui.Center).
		Radius(8).Background(bg).BorderWidth(1).BorderColor(pal.ControlBorder).Label(locales.SearchPlaceholder()).OnClick(a.toggleSearch)
	if btn.Hovered() {
		btn.Background(hoverBg)
	}
	btn.Children(func() {
		ui.Icon(c, Icon("search")).Size(14, 14).TextColor(pal.TextFaint)
		ui.Text(c, locales.SearchPlaceholder()).FontSize(12.5).TextColor(pal.TextFaint).Grow(1).SingleLine()
		ui.Text(c, ui.ShortcutText(ui.Cmd, ui.KeyK)).FontSize(11).TextColor(pal.TextFaint)
	})
}

func searchKbdHint(c *ui.Context, keyLabel, desc string) {
	t := c.Theme()
	pal := Colors(t)
	ui.Row(c).Gap(5).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Box(c).Padding(1, 5).Radius(4).Background(t.Background).BorderWidth(1).BorderColor(pal.ControlBorder).Shrink(0).Children(func() {
			ui.Text(c, keyLabel).Font(FontMono).FontSize(10).FontWeight(500).TextColor(t.TextMuted).SingleLine()
		})
		ui.Text(c, desc).FontSize(11).TextColor(pal.TextFaint).SingleLine()
	})
}

func (a *App) searchDialog(c *ui.Context) {
	if !a.search.open {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	width, height := c.Size()
	dialogBase(c.Key("global-search"), &a.search.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 640)
		backdrop.Background(ui.RGBA(0, 0, 0, 0.18)).Justify(ui.Start).Padding(min(float32(80), height/10), 0, 0, 0)
		panel.MaxWidth(width - 32)
		ui.Column(c).Children(func() {
			now := c.Now()
			ui.Row(c).Padding(14, 16, 12, 16).Children(func() {
				ui.SearchField(c.Key("global-query"), &a.search.query).Label(locales.SearchPlaceholder()).Placeholder(locales.SearchEmptyPlaceholder()).AutoFocus().Grow(1).Height(37).
					OnChange(func() { a.search.selected = 0 }).OnSubmit(func() { a.submitSearchAt(now) })
			})
			if a.search.available {
				ui.Button(c, locales.SearchLocal()).Margin(0, 16, 8, 16).OnClick(func() { a.searchAvailable(false) })
			}
			results := a.searchResultsAt(now)
			selected := min(a.search.selected, max(len(results)-1, 0))
			scroll := a.search.scroll
			a.search.scroll = false
			move := func(by int) {
				if n := len(results); n > 0 {
					a.search.selected = (selected + by + n) % n
					a.search.scroll = true
				}
			}
			c.OnShortcut(ui.Cmd, ui.KeyK, a.toggleSearch)
			c.OnShortcut(0, ui.KeyDown, func() { move(1) })
			c.OnShortcut(0, ui.KeyUp, func() { move(-1) })
			c.OnShortcut(0, ui.KeyTab, func() { a.searchAvailable(!a.search.available) })
			ui.Scroll(c.Key("search-results")).MaxHeight(min(float32(472), height-220)).Children(func() {
				ui.Column(c).Children(func() {
					if len(results) == 0 {
						ui.Column(c).Padding(32, 20).Gap(12).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, Icon("search")).Size(24, 24).TextColor(pal.TextFaint)
							ui.Text(c, locales.SearchNoResults(a.search.query)).FontSize(14)
							ui.Button(c, locales.SearchAvailable()).Disabled(a.search.available).OnClick(func() { a.searchAvailable(true) })
						})
					}
					group := ""
					for i, r := range results {
						if r.group != group {
							group = r.group
							ui.Row(c).Padding(9, 20, 6, 20).Gap(8).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.Divider).Children(func() {
								ui.Text(c, strings.ToUpper(group)).FontSize(11).FontWeight(600).TextColor(pal.TextFaint).Grow(1).SingleLine()
								if group == locales.SearchRecent() && len(a.search.recent) > 0 {
									clr := ui.ButtonBase(c.Key("search-clear-recent")).Padding(2, 6).Radius(4).Shrink(0).
										Label(locales.SearchClearRecent()).OnClick(a.clearSearchRecent)
									if clr.Hovered() {
										clr.Background(pal.Subtle)
									}
									clr.Children(func() {
										ui.Text(c, locales.SearchClearRecent()).FontSize(11).FontWeight(500).TextColor(pal.TextFaint).SingleLine()
									})
								}
							})
						}
						row := ui.ButtonBase(c.Key(r.id)).Height(44).Shrink(0).Padding(7, 20).Gap(12).AlignItems(ui.Center).Label(r.title).OnClick(func() { a.openSearchResult(r) })
						if i == selected {
							row.Background(pal.AccentSoft)
							if scroll {
								row.ScrollIntoView()
							}
						} else if row.Hovered() {
							row.Background(pal.RowHover)
						}
						row.Children(func() {
							iconOrLogo(c, r.icon, 16, t.TextMuted)
							ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
								clipped(c, r.title).FontSize(13)
								if r.detail != "" {
									clipped(c, r.detail).FontSize(11).TextColor(pal.TextFaint)
								}
							})
							if i == selected {
								ui.Text(c, locales.SearchOpen()).FontSize(11).FontWeight(500).TextColor(t.Accent).Shrink(0).SingleLine()
							} else if r.badge != "" {
								ui.Box(c).Padding(2, 6).Radius(5).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Shrink(0).Children(func() {
									ui.Text(c, r.badge).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
								})
							}
						})
					}
				})
			})
			ui.Row(c).MinHeight(44).Shrink(0).Padding(8, 16).Gap(12).AlignItems(ui.Center).Background(t.Background).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Grow(1).MinWidth(0).Wrap().Children(func() {
					searchKbdHint(c, "↑↓", locales.SearchKeySelect())
					searchKbdHint(c, "↵", locales.SearchKeyOpen())
					searchKbdHint(c, "Tab", locales.SearchKeyVersions())
					searchKbdHint(c, "Esc", locales.SearchKeyClose())
				})
				ui.Text(c, locales.SearchCount(len(results))).FontSize(11).TextColor(pal.TextFaint).Shrink(0).SingleLine()
			})
		})
	})
}

// availableSearchIndex uses lists already fetched or read from cache.
func (a *App) availableSearchIndex(now time.Time) []searchResult {
	key := a.searchKey(now)
	if a.search.availValid && a.search.availKey == key {
		return a.search.availCached
	}
	var out []searchResult
	add := func(tool, v string, tab *int) {
		if v == "" {
			return
		}
		out = append(out, searchResult{id: "available:" + tool + ":" + v, group: locales.SearchVersions(), title: tool + " " + v, detail: locales.AvailableTitle(), icon: "lucide/download", open: func() { *tab = 1; a.router.Push("/tools/" + tool) }})
	}
	if a.NodeVersions != nil {
		for _, r := range a.NodeVersions.Releases {
			if before, _, _ := strings.Cut(r.Version, "."); before != "" {
				if major, err := strconv.Atoi(before); err == nil {
					if line, ok := a.NodeVersions.Lines[major]; ok && line.Ended(now) {
						continue
					}
				}
			}
			add("node", r.Version, &a.nodeTab)
		}
	}
	if a.GoVersions != nil {
		for _, v := range a.GoVersions.Releases {
			add("go", v, &a.goTab)
		}
	}
	if a.BunLatest != nil {
		add("bun", a.BunLatest.Version, &a.bunTab)
	}
	for _, t := range []struct {
		id   string
		list *versions.Cycles
		tab  *int
	}{
		{"python", a.PythonVersions, &a.pythonTab}, {"php", a.PHPVersions, &a.phpTab}, {"rust", a.RustVersions, &a.rustTab}, {"ruby", a.RubyVersions, &a.rubyTab}, {"java", a.JavaVersions, &a.javaTab},
	} {
		if t.list != nil {
			for _, l := range t.list.Lines {
				if l.Ended(now) || (!l.Release.IsZero() && now.Before(l.Release)) {
					continue
				}
				add(t.id, l.Latest, t.tab)
			}
		}
	}
	if a.DotnetVersions != nil {
		for _, l := range a.DotnetVersions.Lines {
			if l.Ended(now) {
				continue
			}
			add("dotnet", l.Version, &a.dotnetTab)
		}
	}
	a.search.availKey = key
	a.search.availCached = out
	a.search.availValid = true
	return out
}

func (a *App) submitSearchAt(now time.Time) {
	results := a.searchResultsAt(now)
	if len(results) > 0 {
		a.openSearchResult(results[min(a.search.selected, len(results)-1)])
	}
}

// searchCopies are the tool's copies and, for a page of several tools,
// the tools it lists: kubectl on CLI & clouds, Xcode on Mobile
// development, the editors.
func searchCopies(tool inventory.ToolState) []inventory.Installation {
	out := slices.Clone(tool.Installations)
	if tool.Cpp != nil {
		out = append(out, tool.Cpp.Tools...)
	}
	if tool.Cli != nil {
		out = append(out, tool.Cli.Tools...)
	}
	if m := tool.Mobile; m != nil {
		for _, x := range m.Xcodes {
			out = append(out, inventory.Installation{Tool: "Xcode", Version: x.Version, Path: x.Path})
		}
		if m.CocoaPods != nil {
			out = append(out, *m.CocoaPods)
		}
		if m.Flutter != nil {
			out = append(out, m.Flutter.Installation)
		}
		if m.Android != nil && !m.Android.Missing {
			out = append(out, inventory.Installation{Tool: "Android SDK", Path: m.Android.Root})
		}
	}
	if ed := tool.Editors; ed != nil {
		for _, e := range ed.Editors {
			if e.App != "" {
				out = append(out, inventory.Installation{Tool: e.Name, Version: e.Version, Path: e.App})
			}
		}
	}
	if d := tool.Databases; d != nil {
		for _, db := range d.Servers {
			if db.Path == "" { // a service alone: its server is the row with a path
				continue
			}
			out = append(out, inventory.Installation{Tool: db.Kind, Version: db.Version, Path: db.Path, Source: inventory.Source{Manager: db.Source}})
		}
		out = append(out, d.Clients...)
	}
	return out
}
