package sysmon

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
)

const classifyMaxProcesses = 1000

// ClassifyProcesses attributes running processes to Hearth dev-stack categories,
// listening ports, and tracked projects, returning the classified list (capped
// to the top entries) and the aggregated DevStackSummary.
func ClassifyProcesses(raw []ProcessInfo, inv *inventory.Snapshot, projs []projects.Project) ([]ProcessInfo, DevStackSummary) {
	if len(raw) == 0 {
		return nil, DevStackSummary{}
	}

	listenersByPID := map[int][]inventory.DatabaseListener{}
	if inv != nil {
		if st, ok := inv.Tool("databases"); ok && st.Databases != nil {
			for _, l := range st.Databases.Listeners {
				pid, err := strconv.Atoi(l.PID)
				if err != nil || pid <= 0 {
					continue
				}
				listenersByPID[pid] = append(listenersByPID[pid], l)
			}
		}
	}

	out := make([]ProcessInfo, len(raw))
	copy(out, raw)

	totals := map[DevCategory]*DevCategoryUsage{}
	var summary DevStackSummary

	for i := range out {
		p := &out[i]
		p.Args = inventory.RedactArgs(p.Args)
		classifyOne(p, listenersByPID[p.PID], projs)
		if p.Category == CatOther {
			continue
		}
		summary.MemBytes += p.MemBytes
		summary.CPUPercent += p.CPU
		summary.ProcessCount++

		// Group DevServer and Database together into the CatDevServer bucket for the summary card,
		// while preserving exact per-row categories on each ProcessInfo.
		bucket := p.Category
		if bucket == CatDatabase {
			bucket = CatDevServer
		}
		u := totals[bucket]
		if u == nil {
			u = &DevCategoryUsage{Category: bucket}
			totals[bucket] = u
		}
		u.MemBytes += p.MemBytes
		u.CPUPercent += p.CPU
		u.Count++
	}

	if summary.CPUPercent > 100 {
		summary.CPUPercent = 100
	}

	for _, u := range totals {
		if u.MemBytes > 0 || u.CPUPercent > 0 {
			summary.Categories = append(summary.Categories, *u)
		}
	}
	slices.SortFunc(summary.Categories, func(a, b DevCategoryUsage) int {
		if c := cmp.Compare(b.MemBytes, a.MemBytes); c != 0 {
			return c
		}
		return cmp.Compare(a.Category, b.Category)
	})

	slices.SortFunc(out, func(a, b ProcessInfo) int {
		if c := cmp.Compare(b.CPU, a.CPU); c != 0 {
			return c
		}
		if c := cmp.Compare(b.MemBytes, a.MemBytes); c != 0 {
			return c
		}
		return cmp.Compare(a.PID, b.PID)
	})

	if len(out) > classifyMaxProcesses {
		// Always keep all classified dev-stack processes so the Dev-stack tab
		// and table match DevStack.ProcessCount, then fill remaining slots
		// with top CPU and top Memory non-dev processes.
		keep := make([]ProcessInfo, 0, classifyMaxProcesses)
		seen := make(map[int]bool, len(out))
		for _, p := range out {
			if p.Category != CatOther {
				keep = append(keep, p)
				seen[p.PID] = true
			}
		}
		cpuCap := max(len(keep)+16, 24)
		for _, p := range out {
			if len(keep) >= classifyMaxProcesses || len(keep) >= cpuCap {
				break
			}
			if seen[p.PID] {
				continue
			}
			keep = append(keep, p)
			seen[p.PID] = true
		}
		if len(keep) < classifyMaxProcesses {
			byMem := slices.Clone(out)
			slices.SortFunc(byMem, func(a, b ProcessInfo) int {
				if c := cmp.Compare(b.MemBytes, a.MemBytes); c != 0 {
					return c
				}
				return cmp.Compare(b.CPU, a.CPU)
			})
			for _, p := range byMem {
				if len(keep) >= classifyMaxProcesses {
					break
				}
				if seen[p.PID] {
					continue
				}
				keep = append(keep, p)
				seen[p.PID] = true
			}
		}
		slices.SortFunc(keep, func(a, b ProcessInfo) int {
			if c := cmp.Compare(b.CPU, a.CPU); c != 0 {
				return c
			}
			if c := cmp.Compare(b.MemBytes, a.MemBytes); c != 0 {
				return c
			}
			return cmp.Compare(a.PID, b.PID)
		})
		out = keep
	}

	return out, summary
}

func classifyOne(p *ProcessInfo, listeners []inventory.DatabaseListener, projs []projects.Project) {
	proc := strings.ToLower(strings.TrimSuffix(p.Name, ".exe"))
	pathLower := strings.ToLower(filepath.ToSlash(p.Path))
	joined := strings.ToLower(strings.Join(p.Args, " "))

	// Attach listening ports, fallback CWD, and project directory from Hearth's live listeners if present.
	seenPorts := map[string]bool{}
	for _, l := range listeners {
		if l.Port != "" && !seenPorts[l.Port] {
			seenPorts[l.Port] = true
			p.Ports = append(p.Ports, l.Port)
		}
		if p.CWD == "" && len(l.Dirs) > 0 && l.Dirs[0] != "" {
			p.CWD = l.Dirs[0]
		}
		if p.Project == "" {
			p.Project = matchProjectFromDirs(l.Dirs, projs)
		}
	}
	if len(p.Ports) > 0 {
		slices.Sort(p.Ports)
		p.Port = p.Ports[0]
	}
	if p.Project == "" {
		p.Project = matchProjectFromArgs(p.Args, projs)
	}

	// 1. Local AI models.
	if detail, ok := matchLocalModel(proc, pathLower, joined, p.Args); ok {
		p.Category = CatModels
		p.Badge = "Models"
		p.Detail = detail
		return
	}

	// 2. Docker & container VMs.
	if badge, detail, ok := matchDockerVM(proc, pathLower, joined); ok {
		p.Category = CatDocker
		p.Badge = badge
		p.Detail = detail
		return
	}

	// 3. Language servers (LSP).
	if isLSP(proc, joined) {
		p.Category = CatEditorLSP
		p.Badge = "LSP"
		p.Detail = "language server"
		return
	}

	// 4. Databases.
	if dbKind, ok := matchDatabase(proc); ok {
		p.Category = CatDatabase
		p.Badge = "DB"
		if p.Port != "" {
			p.Detail = dbKind + " :" + p.Port
		} else {
			p.Detail = dbKind
		}
		return
	}

	// 5. Editors & IDEs (check before dev-server so IDE node/electron helpers stay in Editor).
	if detail, ok := matchEditor(proc, pathLower, joined); ok {
		p.Category = CatEditorLSP
		p.Badge = "Editor"
		p.Detail = detail
		return
	}

	// 6. Active listeners classified by Hearth's dev-server classifier.
	if len(listeners) > 0 {
		l := listeners[0]
		if len(l.Args) == 0 && len(p.Args) > 0 {
			l.Args = p.Args
		}
		info := inventory.ClassifyDevServer(l)
		switch info.Role {
		case inventory.RoleDatabase:
			p.Category = CatDatabase
			p.Badge = "DB"
			p.Detail = cmp.Or(info.Kind, p.Name)
			if p.Port != "" {
				p.Detail += " :" + p.Port
			}
			return
		case inventory.RoleDevServer, inventory.RoleKubeForward:
			p.Category = CatDevServer
			p.Badge = cmp.Or(info.Kind, "Dev")
			if p.Port != "" {
				p.Detail = ":" + p.Port
			}
			return
		case inventory.RoleIDE:
			p.Category = CatEditorLSP
			p.Badge = "Editor"
			return
		}
	}

	// 7. Dev frameworks / compilers / build watchers without an open port.
	if badge, detail, ok := matchDevWorkload(proc, pathLower, joined); ok {
		p.Category = CatDevServer
		p.Badge = badge
		if p.Port != "" {
			p.Detail = ":" + p.Port
		} else {
			p.Detail = detail
		}
		return
	}

	// Fallback detail for general processes.
	if p.Port != "" {
		p.Detail = ":" + p.Port
	} else if p.Detail == "" && p.Path != "" {
		base := filepath.Base(p.Path)
		if !strings.EqualFold(base, p.Name) {
			p.Detail = base
		}
	}
}

func matchLocalModel(proc, pathLower, joined string, args []string) (string, bool) {
	switch {
	case proc == "ollama" || strings.HasPrefix(proc, "ollama") || strings.Contains(pathLower, "/ollama"):
		for i, a := range args {
			if a == "--model" && i+1 < len(args) {
				return filepath.Base(args[i+1]), true
			}
		}
		if strings.Contains(joined, "runner") {
			return "Ollama runner", true
		}
		return "Ollama", true
	case strings.Contains(proc, "llama-server") || strings.Contains(proc, "llama-cli") || strings.Contains(proc, "llamafile"):
		return "llama.cpp", true
	case strings.Contains(pathLower, "lm studio") || proc == "lms" || strings.Contains(pathLower, "/.lmstudio/"):
		return "LM Studio", true
	case strings.Contains(joined, "mlx_lm") || strings.Contains(joined, "vllm"):
		return "Local LLM", true
	}
	return "", false
}

func matchDockerVM(proc, pathLower, joined string) (badge, detail string, ok bool) {
	switch {
	case proc == "limactl" || proc == "colima" || strings.Contains(joined, "colima"):
		return "Docker", "Colima", true
	case strings.Contains(proc, "orbstack") || strings.Contains(pathLower, "orbstack.app"):
		return "Docker", "OrbStack", true
	case proc == "com.docker.backend" || proc == "com.docker.virtualization" || proc == "com.docker.vpnkit" ||
		proc == "dockerd" || proc == "containerd" || proc == "docker-proxy" || strings.Contains(pathLower, "docker.app"):
		return "Docker", "Docker", true
	case proc == "podman" || proc == "gvproxy" || proc == "krunkit" || proc == "vfkit" || strings.HasPrefix(proc, "qemu-system"):
		if strings.Contains(joined, "colima") {
			return "Docker", "Colima VM", true
		}
		if strings.Contains(joined, "podman") {
			return "Docker", "Podman VM", true
		}
		return "Docker", "Container VM", true
	case proc == "wslrelay" || proc == "vmmem" || proc == "vmmemwsl":
		return "Docker", "WSL2 VM", true
	case proc == "kiri":
		return "Docker", "Kiri", true
	}
	return "", "", false
}

func isLSP(proc, joined string) bool {
	switch proc {
	case "gopls", "rust-analyzer", "clangd", "zls", "pyright-langserver", "basedpyright-langserver",
		"typescript-language-server", "tsserver", "solargraph", "ruby-lsp", "intelephense",
		"phpactor", "lua-language-server", "yaml-language-server", "svelte-language-server",
		"vue-language-server", "tailwindcss-language-server", "jdtls", "omnisharp", "pylsp",
		"marksman", "taplo", "nil", "nixd", "haskell-language-server":
		return true
	}
	return strings.Contains(joined, "tsserver.js") ||
		strings.Contains(joined, "language-server") ||
		strings.Contains(joined, "langserver") ||
		strings.Contains(joined, "pyright") ||
		strings.Contains(joined, "eslint_d")
}

var knownDatabases = map[string]string{
	"postgres":          "PostgreSQL",
	"mysqld":            "MySQL",
	"mariadbd":          "MariaDB",
	"redis-server":      "Redis",
	"valkey-server":     "Valkey",
	"mongod":            "MongoDB",
	"memcached":         "Memcached",
	"sqlservr":          "SQL Server",
	"clickhouse-server": "ClickHouse",
	"surreal":           "SurrealDB",
}

func matchDatabase(proc string) (string, bool) {
	v, ok := knownDatabases[proc]
	return v, ok
}

func matchEditor(proc, pathLower, joined string) (string, bool) {
	editors := []struct {
		needle string
		label  string
	}{
		{"cursor.app", "Cursor"},
		{"/cursor/", "Cursor"},
		{"visual studio code", "VS Code"},
		{"code helper", "VS Code"},
		{"windsurf.app", "Windsurf"},
		{"zed.app", "Zed"},
		{"goland", "GoLand"},
		{"phpstorm", "PhpStorm"},
		{"webstorm", "WebStorm"},
		{"intellij", "IntelliJ"},
		{"pycharm", "PyCharm"},
		{"clion", "CLion"},
		{"rider", "Rider"},
		{"rubymine", "RubyMine"},
		{"datagrip", "DataGrip"},
		{"jetbrains", "JetBrains"},
		{"antigravity", "Antigravity"},
		{"xcode.app", "Xcode"},
	}
	for _, ed := range editors {
		if strings.Contains(pathLower, ed.needle) || strings.Contains(proc, ed.needle) {
			if strings.Contains(joined, "extensionhost") || strings.Contains(proc, "plugin") {
				return "extensions host", true
			}
			return ed.label, true
		}
	}
	switch proc {
	case "code", "cursor", "windsurf", "zed", "nvim", "neovim", "hx", "helix", "emacs":
		return "editor", true
	}
	return "", false
}

func matchDevWorkload(proc, pathLower, joined string) (badge, detail string, ok bool) {
	frameworks := []struct {
		needle string
		badge  string
	}{
		{"storybook", "Storybook"},
		{"next-server", "Next.js"},
		{"next dev", "Next.js"},
		{"vite", "Vite"},
		{"nuxt", "Nuxt"},
		{"astro", "Astro"},
		{"webpack", "Webpack"},
		{"turbopack", "Turbopack"},
		{"esbuild", "esbuild"},
		{"uvicorn", "Uvicorn"},
		{"gunicorn", "Gunicorn"},
		{"flask", "Flask"},
		{"django", "Django"},
		{"rails", "Rails"},
		{"pytest", "pytest"},
		{"vitest", "Vitest"},
		{"jest", "Jest"},
		{"playwright", "Playwright"},
	}
	for _, fw := range frameworks {
		if strings.Contains(joined, fw.needle) || strings.Contains(proc, fw.needle) {
			return fw.badge, "", true
		}
	}
	switch proc {
	case "air":
		return "Air", "", true
	case "go", "compile", "link", "rustc", "cargo", "javac", "gradle", "mvn", "dotnet", "swiftc", "clang", "gcc":
		return "Build", "compiler", true
	case "claude", "codex", "gemini", "opencode", "aider":
		return "AI CLI", "agent", true
	}
	if strings.Contains(pathLower, "/go-build") {
		return "Go", "go run", true
	}
	return "", "", false
}

func matchProjectFromDirs(dirs []string, projs []projects.Project) string {
	bestLen := 0
	bestName := ""
	for _, p := range projs {
		cleanProj := filepath.ToSlash(filepath.Clean(p.Dir))
		for _, d := range dirs {
			cleanDir := filepath.ToSlash(filepath.Clean(d))
			if (cleanDir == cleanProj || strings.HasPrefix(cleanDir, cleanProj+"/")) && len(cleanProj) > bestLen {
				bestLen = len(cleanProj)
				bestName = filepath.Base(p.Dir)
			}
		}
	}
	return bestName
}

func matchProjectFromArgs(args []string, projs []projects.Project) string {
	if len(args) == 0 || len(projs) == 0 {
		return ""
	}
	bestLen := 0
	bestName := ""
	for _, p := range projs {
		cleanProj := filepath.ToSlash(filepath.Clean(p.Dir))
		if len(cleanProj) < 3 {
			continue
		}
		for _, arg := range args {
			cleanArg := filepath.ToSlash(arg)
			if strings.Contains(cleanArg, cleanProj) && len(cleanProj) > bestLen {
				bestLen = len(cleanProj)
				bestName = filepath.Base(p.Dir)
			}
		}
	}
	return bestName
}
