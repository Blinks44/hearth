package blueprint

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Blinks44/hearth/internal/catalog"
	"github.com/Blinks44/hearth/internal/inventory"
)

// DiffStatus classifies a Blueprint item against the current machine Snapshot.
type DiffStatus int

const (
	StatusMatch DiffStatus = iota
	StatusMissing
	StatusVersionDiff
	StatusUnsupported
)

// DiffInput supplies host-platform context for pure blueprint diffing.
type DiffInput struct {
	GOOS     string
	Managers []inventory.PackageManager
}

// DiffItem describes one compared item from a Blueprint.
type DiffItem struct {
	Key               string
	Section           Section
	ID                string
	Title             string
	Detail            string
	Status            DiffStatus
	CurrentVersion    string
	WantVersion       string
	PreferredManager  string
	AvailableManagers []string
	MissingExtensions []string
	MCP               *MCPSpec
	Skill             *SkillSpec
	Instructions      *InstructionsSpec
	RequiredEnv       []string
	Reason            string
}

// DiffCounts summarizes items per DiffStatus.
type DiffCounts struct {
	Total       int
	Match       int
	Missing     int
	VersionDiff int
	Unsupported int
}

// DiffResult is the complete pure comparison between a Blueprint and a Snapshot.
type DiffResult struct {
	Items  []DiffItem
	Counts DiffCounts
}

// DefaultSelection returns a map of item keys pre-checked for import: Missing
// and VersionDiff items are selected, while Match and Unsupported items are not.
func (r DiffResult) DefaultSelection() map[string]bool {
	sel := make(map[string]bool, len(r.Items))
	for _, it := range r.Items {
		if it.Status == StatusMissing || it.Status == StatusVersionDiff {
			sel[it.Key] = true
		}
	}
	return sel
}

// DefaultManagers returns the default install manager choice for each item key
// that has at least one available manager.
func (r DiffResult) DefaultManagers() map[string]string {
	out := map[string]string{}
	for _, it := range r.Items {
		if it.PreferredManager != "" {
			out[it.Key] = it.PreferredManager
		}
	}
	return out
}

// Diff compares bp against snap without performing any I/O.
func Diff(bp Blueprint, snap *inventory.Snapshot, in DiffInput) DiffResult {
	var res DiffResult
	add := func(it DiffItem) {
		res.Items = append(res.Items, it)
		res.Counts.Total++
		switch it.Status {
		case StatusMatch:
			res.Counts.Match++
		case StatusMissing:
			res.Counts.Missing++
		case StatusVersionDiff:
			res.Counts.VersionDiff++
		case StatusUnsupported:
			res.Counts.Unsupported++
		}
	}

	for _, rt := range bp.Runtimes {
		add(diffRuntime(rt, snap, in))
	}
	for _, id := range bp.CLI {
		add(diffCLI(id, snap, in))
	}
	if bp.Docker != nil && bp.Docker.Engine != "" {
		add(diffDocker(*bp.Docker, snap, in))
	}
	if len(bp.Editors) > 0 {
		for _, edID := range slices.Sorted(maps.Keys(bp.Editors)) {
			add(diffEditor(edID, bp.Editors[edID], snap))
		}
	}
	if bp.AI != nil {
		for _, sk := range bp.AI.Skills {
			add(diffSkill(sk, snap))
		}
		for _, m := range bp.AI.MCP {
			add(diffMCP(m, snap))
		}
		if bp.AI.Instructions != nil && bp.AI.Instructions.SharedAgentsMD {
			add(diffInstructions(*bp.AI.Instructions, snap))
		}
	}

	return res
}

func diffRuntime(rt RuntimeSpec, snap *inventory.Snapshot, in DiffInput) DiffItem {
	it := DiffItem{
		Key:         "runtime:" + rt.ID,
		Section:     SectionRuntimes,
		ID:          rt.ID,
		Title:       catalogTitle(rt.ID),
		WantVersion: rt.Version,
	}
	e, ok := catalog.Find(rt.ID)
	if !ok {
		it.Status = StatusUnsupported
		it.Reason = "unknown_tool"
		return it
	}
	avail := availableManagers(e, in)
	it.AvailableManagers = avail
	it.PreferredManager = pickManager(rt.Manager, avail)

	have := HasCatalogTool(snap, rt.ID, in.GOOS)
	curVer, _, _ := runtimeInfo(snap, rt.ID)
	it.CurrentVersion = curVer

	if have {
		if rt.Version == "" || versionMatches(curVer, rt.Version) {
			it.Status = StatusMatch
			it.Detail = curVer
			return it
		}
		if matchedVer, ok := matchingInstalledVersion(snap, rt.ID, rt.Version); ok {
			it.Status = StatusMatch
			it.CurrentVersion = matchedVer
			it.Detail = matchedVer
			return it
		}
		if len(avail) == 0 {
			it.Status = StatusUnsupported
			it.Reason = "unsupported_os"
			return it
		}
		it.Status = StatusVersionDiff
		it.Detail = fmt.Sprintf("%s -> %s", curVer, rt.Version)
		return it
	}

	if len(avail) == 0 {
		it.Status = StatusUnsupported
		it.Reason = "unsupported_os"
		return it
	}
	it.Status = StatusMissing
	it.Detail = rt.Version
	return it
}

func diffCLI(id string, snap *inventory.Snapshot, in DiffInput) DiffItem {
	it := DiffItem{
		Key:     "cli:" + id,
		Section: SectionCLI,
		ID:      id,
		Title:   catalogTitle(id),
	}
	e, ok := catalog.Find(id)
	if !ok {
		it.Status = StatusUnsupported
		it.Reason = "unknown_tool"
		return it
	}
	avail := availableManagers(e, in)
	it.AvailableManagers = avail
	it.PreferredManager = pickManager("", avail)

	if HasCatalogTool(snap, id, in.GOOS) {
		it.Status = StatusMatch
		return it
	}
	if len(avail) == 0 {
		it.Status = StatusUnsupported
		it.Reason = "unsupported_os"
		return it
	}
	it.Status = StatusMissing
	return it
}

func diffDocker(spec DockerSpec, snap *inventory.Snapshot, in DiffInput) DiffItem {
	it := DiffItem{
		Key:     "docker:" + strings.ToLower(spec.Engine),
		Section: SectionDocker,
		ID:      "docker",
		Title:   spec.Engine,
	}
	if strings.EqualFold(spec.Engine, "docker") {
		it.Title = "Docker"
	}

	var installedEngines []string
	if snap != nil {
		if st, ok := snap.Tool("docker"); ok && st.Docker != nil {
			for _, ctx := range st.Docker.Contexts {
				if ctx.Local && ctx.Status == "available" && ctx.Engine != "" && !slices.Contains(installedEngines, ctx.Engine) {
					installedEngines = append(installedEngines, ctx.Engine)
				}
			}
			for _, eng := range st.Docker.Engines {
				if eng.Path != "" && eng.Name != "" && !slices.Contains(installedEngines, eng.Name) {
					installedEngines = append(installedEngines, eng.Name)
				}
			}
			if st.Docker.Colima != nil && st.Docker.Colima.Path != "" && !slices.Contains(installedEngines, "Colima") {
				installedEngines = append(installedEngines, "Colima")
			}
			if st.Docker.Service != nil && st.Docker.Service.Unit != "" && !slices.Contains(installedEngines, "Docker Engine") {
				installedEngines = append(installedEngines, "Docker Engine")
			}
		}
	}

	// Check available managers for the requested engine on this OS.
	avail := availableEngineManagers(spec.Engine, in)
	it.AvailableManagers = avail
	it.PreferredManager = pickManager("", avail)

	for _, cur := range installedEngines {
		if strings.EqualFold(cur, spec.Engine) || strings.EqualFold(spec.Engine, "docker") {
			it.Status = StatusMatch
			it.CurrentVersion = cur
			it.Detail = cur
			return it
		}
	}

	if len(avail) == 0 {
		it.Status = StatusUnsupported
		it.Reason = "unsupported_os"
		return it
	}
	if len(installedEngines) > 0 {
		it.Status = StatusVersionDiff
		it.CurrentVersion = installedEngines[0]
		it.WantVersion = spec.Engine
		it.Detail = fmt.Sprintf("%s -> %s", installedEngines[0], spec.Engine)
		return it
	}
	it.Status = StatusMissing
	it.Detail = "Docker Engine"
	return it
}

func diffEditor(edID string, wantExts []string, snap *inventory.Snapshot) DiffItem {
	it := DiffItem{
		Key:     "editor:" + edID,
		Section: SectionEditors,
		ID:      edID,
		Title:   editorTitle(edID),
	}
	var ed *inventory.Editor
	if snap != nil {
		if st, ok := snap.Tool("editors"); ok && st.Editors != nil {
			for i := range st.Editors.Editors {
				if st.Editors.Editors[i].ID == edID {
					ed = &st.Editors.Editors[i]
					break
				}
			}
		}
	}
	if ed == nil || (ed.App == "" && ed.CommandPath == "" && ed.CommandSource == "") {
		it.Status = StatusUnsupported
		it.Reason = "editor_not_installed"
		it.MissingExtensions = slices.Clone(wantExts)
		return it
	}
	installedSet := make(map[string]bool, len(ed.Installed))
	for _, ext := range ed.Installed {
		installedSet[strings.ToLower(strings.TrimSpace(ext))] = true
	}
	var missing []string
	for _, ext := range wantExts {
		if !installedSet[strings.ToLower(ext)] {
			missing = append(missing, ext)
		}
	}
	if len(missing) == 0 {
		it.Status = StatusMatch
		return it
	}
	if ed.CommandPath == "" && ed.CommandSource == "" {
		it.Status = StatusUnsupported
		it.Reason = "editor_cli_missing"
		it.MissingExtensions = missing
		return it
	}
	it.Status = StatusMissing
	it.MissingExtensions = missing
	it.Detail = previewList(missing, 2)
	return it
}

func diffSkill(sk SkillSpec, snap *inventory.Snapshot) DiffItem {
	cp := sk
	it := DiffItem{
		Key:     "skill:" + sk.Name,
		Section: SectionSkills,
		ID:      sk.Name,
		Title:   sk.Name,
		Skill:   &cp,
	}
	if snap != nil {
		for _, cur := range snap.Skills {
			if cur.Project == "" && !cur.Broken && strings.EqualFold(cur.Name, sk.Name) {
				it.Status = StatusMatch
				return it
			}
		}
	}
	if snap == nil || len(snap.Agents) == 0 {
		it.Status = StatusUnsupported
		it.Reason = "no_agents"
		return it
	}
	it.Status = StatusMissing
	if sk.Source != "" {
		it.Detail = sk.Source
	} else if len(sk.Agents) > 0 {
		it.Detail = strings.Join(sk.Agents, ", ")
	}
	return it
}

func diffMCP(m MCPSpec, snap *inventory.Snapshot) DiffItem {
	cp := m
	it := DiffItem{
		Key:         "mcp:" + m.Name,
		Section:     SectionMCP,
		ID:          m.Name,
		Title:       m.Name,
		MCP:         &cp,
		RequiredEnv: slices.Clone(m.RequiredEnv),
	}
	if snap != nil {
		for _, cur := range snap.MCP {
			if cur.Project == "" && !cur.Disabled && strings.EqualFold(cur.Name, m.Name) {
				it.Status = StatusMatch
				return it
			}
		}
	}
	if snap == nil || !hasMCPCapableAgent(snap, m.Agents) {
		it.Status = StatusUnsupported
		it.Reason = "no_agents"
		return it
	}
	it.Status = StatusMissing
	it.Detail = m.Transport
	return it
}

func diffInstructions(spec InstructionsSpec, snap *inventory.Snapshot) DiffItem {
	cp := spec
	it := DiffItem{
		Key:          "instructions:shared",
		Section:      SectionInstructions,
		ID:           "shared_agents_md",
		Title:        "~/.agents/AGENTS.md",
		Instructions: &cp,
	}
	if snap != nil {
		for _, ag := range snap.Agents {
			if ag.Instructions != nil && ag.Instructions.Shared.Exists {
				it.Status = StatusMatch
				return it
			}
		}
	}
	if snap == nil || len(snap.Agents) == 0 {
		it.Status = StatusUnsupported
		it.Reason = "no_agents"
		return it
	}
	it.Status = StatusMissing
	return it
}

func hasMCPCapableAgent(snap *inventory.Snapshot, preferred []string) bool {
	if snap == nil {
		return false
	}
	for _, ag := range snap.Agents {
		if ag.ID == "" || ag.ID == "aider" {
			continue
		}
		if len(preferred) == 0 || slices.Contains(preferred, ag.ID) {
			return true
		}
	}
	// Fall back to any installed MCP-capable agent even if preferred ones are absent.
	for _, ag := range snap.Agents {
		if ag.ID != "" && ag.ID != "aider" {
			return true
		}
	}
	return false
}

func availableManagers(e catalog.Entry, in DiffInput) []string {
	var out []string
	for _, m := range e.On(in.GOOS) {
		if !methodUsable(m, in) {
			continue
		}
		if !slices.Contains(out, m.Manager) {
			out = append(out, m.Manager)
		}
	}
	return out
}

func availableEngineManagers(engine string, in DiffInput) []string {
	var out []string
	dockerEntry, ok := catalog.Find("docker")
	if !ok {
		return nil
	}
	for _, m := range dockerEntry.On(in.GOOS) {
		if !methodUsable(m, in) {
			continue
		}
		if strings.EqualFold(engine, "docker") || strings.EqualFold(m.Engine, engine) {
			if !slices.Contains(out, m.Manager) {
				out = append(out, m.Manager)
			}
		}
	}
	// Also check full catalog.Engines in case an engine (e.g. Podman Desktop) is
	// supported on this OS even if not listed in the default wizard subset.
	if len(out) == 0 && !strings.EqualFold(engine, "docker") {
		for _, m := range catalog.Engines {
			if !strings.EqualFold(m.Engine, engine) || !slices.Contains(m.Systems(), in.GOOS) {
				continue
			}
			if m.Manager == "installer" || !methodUsable(m, in) {
				continue
			}
			if !slices.Contains(out, m.Manager) {
				out = append(out, m.Manager)
			}
		}
	}
	return out
}

func methodUsable(m catalog.Method, in DiffInput) bool {
	switch m.Manager {
	case "installer", "mise", "npm", "corepack", "xcode-select":
		return true
	case "brew":
		return in.GOOS == "darwin"
	}
	return slices.ContainsFunc(in.Managers, func(pm inventory.PackageManager) bool {
		return pm.ID == m.Manager
	})
}

func pickManager(preferred string, avail []string) string {
	if len(avail) == 0 {
		return ""
	}
	if preferred != "" && slices.Contains(avail, preferred) {
		return preferred
	}
	return avail[0]
}

func versionMatches(current, want string) bool {
	wantParts := versionParts(want)
	if len(wantParts) == 0 {
		return true
	}
	curParts := versionParts(current)
	if len(curParts) < len(wantParts) {
		return false
	}
	for i, w := range wantParts {
		if curParts[i] != w {
			return false
		}
	}
	return true
}

func versionParts(raw string) []string {
	m := semverPartRe.FindStringSubmatch(strings.TrimPrefix(strings.TrimSpace(raw), "v"))
	if len(m) == 0 {
		return nil
	}
	var parts []string
	for _, seg := range m[1:] {
		if seg != "" {
			parts = append(parts, seg)
		}
	}
	return parts
}

func matchingInstalledVersion(snap *inventory.Snapshot, id, want string) (string, bool) {
	if snap == nil || want == "" {
		return "", false
	}
	st, ok := snap.Tool(id)
	if !ok {
		return "", false
	}
	for _, in := range st.Installations {
		if !in.Stub && in.Source.Kind != inventory.KindSystem && versionMatches(in.Version, want) {
			return in.Version, true
		}
	}
	return "", false
}

func catalogTitle(id string) string {
	switch id {
	case "node":
		return "Node.js"
	case "python":
		return "Python"
	case "go":
		return "Go"
	case "rust":
		return "Rust"
	case "php":
		return "PHP"
	case "ruby":
		return "Ruby"
	case "java":
		return "Java"
	case "dotnet":
		return ".NET"
	case "bun":
		return "Bun"
	case "deno":
		return "Deno"
	case "zig":
		return "Zig"
	case "elixir":
		return "Elixir"
	case "git":
		return "Git"
	case "gh":
		return "GitHub CLI"
	case "pnpm":
		return "pnpm"
	case "yarn":
		return "Yarn"
	case "uv":
		return "uv"
	case "ripgrep":
		return "ripgrep"
	case "kubectl":
		return "kubectl"
	case "helm":
		return "Helm"
	case "kind":
		return "kind"
	case "postgres":
		return "PostgreSQL"
	case "mysql":
		return "MySQL"
	case "redis":
		return "Redis"
	case "claude":
		return "Claude Code"
	case "codex":
		return "Codex"
	case "cursor":
		return "Cursor"
	case "vscode":
		return "VS Code"
	}
	return id
}

func editorTitle(id string) string {
	switch id {
	case "vscode":
		return "VS Code"
	case "cursor":
		return "Cursor"
	case "windsurf":
		return "Windsurf"
	case "devin-desktop":
		return "Devin Desktop"
	default:
		return id
	}
}

func previewList(items []string, maxShow int) string {
	if len(items) == 0 {
		return ""
	}
	if len(items) <= maxShow {
		return strings.Join(items, ", ")
	}
	return fmt.Sprintf("%s, +%d", strings.Join(items[:maxShow], ", "), len(items)-maxShow)
}
