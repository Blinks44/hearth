// Package cleanup finds what could go to free disk space: candidates, each
// with the reasons Hearth offers it, never a claim that it is unused.
// Plain rules over the snapshot, the sizes and the projects, with no I/O.
package cleanup

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/versions"
)

// Kind is the rule a candidate comes from.
type Kind string

const (
	// Cache is a tool's cache: the tool downloads what it needs again.
	Cache Kind = "cache"
	// ExtraCopy is a copy of a tool nothing runs: neither the terminal
	// nor apps, its manager does not pick it by default, and no project
	// asks for it.
	ExtraCopy Kind = "extra-copy"
	// Leftover is the copies of a version manager the shell does not set
	// up, so none of them runs: what remains of a manager left for another.
	Leftover Kind = "leftover"
	// UnneededPackage is a package another pulled in that no installed
	// package needs any more.
	UnneededPackage Kind = "unneeded-package"
	// BuildCache is Docker's build cache: builds make it again.
	BuildCache Kind = "docker-build-cache"
	// UnusedImages are Docker images no container uses: pulled again when
	// needed.
	UnusedImages Kind = "docker-images"
	// StoppedContainers are Docker containers not running.
	StoppedContainers Kind = "docker-containers"
	// ProjectInstalls is the dependencies of a project not changed for long,
	// as its node_modules: installed again from its files.
	ProjectInstalls Kind = "project-installs"
	// GitWorktree is a prunable or stale non-main Git worktree belonging to a tracked project.
	GitWorktree Kind = "git-worktree"
	// Model is a local AI model: Ollama or LM Studio downloads it again.
	Model Kind = "model"
	// OldExtensions are the older versions of an editor's extensions an
	// update left behind.
	OldExtensions Kind = "old-extensions"
	// AgentHistory is an AI agent's sessions not written to for long.
	AgentHistory Kind = "agent-history"
	// WSLDisk is a WSL2 distribution virtual disk (.vhdx) that can be compacted
	// to reclaim freed space on the Windows host.
	WSLDisk Kind = "wsl-disk"
)

// Group is a section candidates come in, in this order.
type Group int

const (
	Caches Group = iota
	Copies
	Docker
	Projects
	Models
	History
	WSL
)

// Group returns the section of the kind.
func (k Kind) Group() Group {
	switch k {
	case Cache:
		return Caches
	case BuildCache, UnusedImages, StoppedContainers:
		return Docker
	case ProjectInstalls, GitWorktree:
		return Projects
	case Model:
		return Models
	case AgentHistory:
		return History
	case WSLDisk:
		return WSL
	}
	return Copies
}

// Reason is why Hearth offers a candidate.
type Reason string

const (
	// Restorable: the tool fetches it again when it needs it.
	Restorable Reason = "restorable"
	// NotDefault: its manager picks another version by default.
	NotDefault Reason = "not-default"
	// Shadowed: on the terminal's PATH, after the copy that runs.
	Shadowed Reason = "shadowed"
	// NotOnPath: on neither the terminal's PATH nor the apps'.
	NotOnPath Reason = "not-on-path"
	// NoProject: no project Hearth knows asks for it.
	NoProject Reason = "no-project"
	// NotSetUp: the shell does not load its manager.
	NotSetUp Reason = "not-set-up"
	// NothingNeeds: no installed package depends on it.
	NothingNeeds Reason = "nothing-needs"
	// Rebuilt: builds make it again.
	Rebuilt Reason = "rebuilt"
	// Pulled: pulled again when a container needs it.
	Pulled Reason = "pulled"
	// Stopped: not running.
	Stopped Reason = "stopped"
	// Unchanged: the project has not changed since Candidate.Changed.
	Unchanged Reason = "unchanged"
	// Reinstalled: installed again from the project's files.
	Reinstalled Reason = "reinstalled"
	// NoAgent: no MCP server of the agents' names it.
	NoAgent Reason = "no-agent"
	// Downloaded: its app downloads it again.
	Downloaded Reason = "downloaded"
	// Superseded: a newer version of it is installed.
	Superseded Reason = "superseded"
	// Forgotten: the sessions leave the usage page, and the agent can no
	// longer resume them.
	Forgotten Reason = "forgotten"
	// AbandonedWorktrees: temporary git worktrees left behind by an agent;
	// unchecked by default in case one still holds work in progress.
	AbandonedWorktrees Reason = "abandoned-worktrees"
	// ManualArchive: exported app archives and dSYMs that cannot be rebuilt
	// automatically; unchecked by default.
	ManualArchive Reason = "manual-archive"
	// OptInCache: large or slow-to-rebuild cache left unchecked by default.
	OptInCache Reason = "opt-in-cache"
	// WSLCompact: virtual disk (.vhdx) compaction requires stopping WSL
	// temporarily and is always unchecked by default.
	WSLCompact Reason = "wsl-compact"
)

// Candidate is something the user may remove to free space.
type Candidate struct {
	Kind Kind
	// ID names it in its kind: a cache's ID, as "npm"; a tool's, as
	// "node"; a version manager's, as "nvm"; a package's name.
	ID string
	// Manager is the package manager of an UnneededPackage, as "brew";
	// the app of a Model, "Ollama" or "LM Studio".
	Manager string `json:",omitempty"`
	// Paths are the folders that would go; none for Docker's.
	Paths []string
	// Copies are the copies of a tool that would go, for ExtraCopy and
	// Leftover.
	Copies []inventory.Installation
	// Project is the folder of the project, for ProjectInstalls; Role classifies
	// it as "deps" or "build"; Changed is when it last changed.
	Project string
	Role    string `json:",omitempty"`
	Changed time.Time
	// Count is how many of Docker's images or containers, of the folders
	// of OldExtensions, or of the sessions of AgentHistory.
	Count int
	// Usage is the space it takes, when Known; Docker's is what pruning
	// frees.
	Usage inventory.Usage
	Known bool
	// Selected reports that it is chosen at once: what comes back by
	// itself, the caches and Docker's build cache, and the installs of a
	// project not changed for long.
	Selected bool
	Reasons  []Reason
}

// Frees is the maximum space removing it frees: what files linked from elsewhere
// keep aside.
func (c Candidate) Frees() int64 { return c.Usage.Bytes - c.Usage.Shared }

// minFrees is the least a cache or Docker's data must free to be offered:
// less is not worth a look.
const minFrees = 1_000_000

// minModel is the least a model must take to be offered: a small one, as
// an embedding model, is not worth downloading again.
const minModel = 1_000_000_000

// Options configures Cleanup thresholds; zero fields keep the defaults.
type Options struct {
	// StaleAfter overrides projects.StaleAfter for stale project dependencies.
	StaleAfter time.Duration
	// HistoryAfter overrides HistoryAfter for agent session history.
	HistoryAfter time.Duration
	// MinFrees overrides the minimum reclaimable bytes for caches, Docker data,
	// history, and measured project installs when greater than the default.
	MinFrees int64
	// Exclude lists directory paths (absolute or relative to Home) skipped
	// when offering project dependency candidates.
	Exclude []string
	// Home is the user home directory used to resolve relative Exclude entries.
	Home string
}

func (o Options) withDefaults() Options {
	if o.StaleAfter <= 0 {
		o.StaleAfter = projects.StaleAfter
	}
	if o.HistoryAfter <= 0 {
		o.HistoryAfter = HistoryAfter
	}
	if o.MinFrees <= 0 {
		o.MinFrees = minFrees
	}
	return o
}

// Find returns the candidates in s, sizes and the projects ps, by group
// and then the biggest first. Volumes, the system's copies and what
// projects ask for are never candidates. lines are Node's release lines,
// nil when not known, which projects' "lts/*" needs; now is the time a
// project's age is judged at.
func Find(s *inventory.Snapshot, sizes *inventory.Sizes, ps []projects.Project, lines map[int]versions.Line, now time.Time) []Candidate {
	return FindWithOptions(s, sizes, ps, lines, now, Options{})
}

// FindWithOptions is Find with custom age and size thresholds.
func FindWithOptions(s *inventory.Snapshot, sizes *inventory.Sizes, ps []projects.Project, lines map[int]versions.Line, now time.Time, opts Options) []Candidate {
	if s == nil {
		return nil
	}
	opts = opts.withDefaults()
	var out []Candidate
	usage := func(paths ...string) (inventory.Usage, bool) {
		var total inventory.Usage
		if sizes == nil || len(paths) == 0 {
			return total, false
		}
		for _, p := range paths {
			u, ok := sizes.Paths[p]
			if !ok {
				return inventory.Usage{}, false
			}
			total.Bytes += u.Bytes
			total.Shared += u.Shared
			total.Partial = total.Partial || u.Partial
		}
		return total, true
	}
	if sizes != nil {
		for _, c := range sizes.Caches {
			paths := c.AllPaths()
			u, ok := usage(paths...)
			if ok && u.Bytes-u.Shared >= opts.MinFrees {
				out = append(out, Candidate{
					Kind: Cache, ID: c.ID, Paths: slices.Clone(paths),
					Usage: u, Known: true, Selected: !c.OptIn, Reasons: cacheReasons(c),
				})
			}
		}
		out = append(out, docker(sizes.Docker, opts.MinFrees)...)
	}
	out = append(out, copies(s, ps, lines, usage)...)
	out = append(out, models(s, ps)...)
	out = append(out, oldExtensions(s, usage)...)
	out = append(out, installs(sizes, ps, usage, now, opts)...)
	out = append(out, worktrees(sizes, opts)...)
	out = append(out, history(s.Sessions, now, opts)...)
	out = append(out, wslDisks(s, opts.MinFrees)...)
	slices.SortStableFunc(out, func(a, b Candidate) int {
		return cmp.Or(cmp.Compare(a.Kind.Group(), b.Kind.Group()), cmp.Compare(b.Frees(), a.Frees()))
	})
	return out
}

func wslDisks(s *inventory.Snapshot, minBytes int64) []Candidate {
	st, ok := s.Tool("docker")
	if !ok || st.Docker == nil || st.Docker.WSL == nil {
		return nil
	}
	var out []Candidate
	for _, d := range st.Docker.WSL.Distros {
		// System distros (docker-desktop, docker-desktop-data, rancher-desktop, etc.)
		// are owned by their container apps and must not be compacted here.
		if d.System || d.VHDXPath == "" || d.VHDXBytes < minBytes {
			continue
		}
		role := "sparse-off"
		if d.Sparse {
			role = "sparse-on"
		}
		out = append(out, Candidate{
			Kind:     WSLDisk,
			ID:       d.Name,
			Paths:    []string{d.VHDXPath},
			Role:     role,
			Usage:    inventory.Usage{Bytes: d.VHDXBytes},
			Known:    true,
			Selected: false, // always unchecked by default
			Reasons:  []Reason{WSLCompact},
		})
	}
	return out
}

func worktrees(sizes *inventory.Sizes, opts Options) []Candidate {
	if sizes == nil || len(sizes.Worktrees) == 0 {
		return nil
	}
	excluded := normalizeExcludePaths(opts.Exclude, opts.Home)
	var out []Candidate
	for _, wt := range sizes.Worktrees {
		if wt.RepoDir == "" || wt.Path == "" {
			continue
		}
		if isExcludedPath(wt.Path, excluded) || isExcludedPath(wt.RepoDir, excluded) {
			continue
		}
		id := strings.TrimSpace(wt.Branch)
		if id == "" {
			id = filepath.Base(wt.Path)
		}
		role := "stale"
		reasons := []Reason{AbandonedWorktrees}
		if wt.Prunable {
			role = "prunable"
		} else if !wt.Changed.IsZero() {
			reasons = []Reason{Unchanged, AbandonedWorktrees}
		}
		out = append(out, Candidate{
			Kind:     GitWorktree,
			ID:       id,
			Paths:    []string{wt.Path},
			Project:  wt.RepoDir,
			Role:     role,
			Changed:  wt.Changed,
			Usage:    inventory.Usage{Bytes: wt.Bytes},
			Known:    wt.Bytes > 0 || wt.Prunable,
			Selected: false, // always unchecked by default
			Reasons:  reasons,
		})
	}
	return out
}

func cacheReasons(c inventory.Cache) []Reason {
	if !c.OptIn {
		return []Reason{Restorable}
	}
	switch c.ID {
	case "codex-worktrees", "cursor-worktrees":
		return []Reason{AbandonedWorktrees}
	case "jetbrains-old":
		return []Reason{Superseded}
	case "xcode-archives":
		return []Reason{ManualArchive}
	default:
		return []Reason{OptInCache}
	}
}

// installs offers projects' folders of dependencies: those of the known
// projects not changed for long, and every node_modules found under home,
// chosen at once only when its project has not changed for long.
func installs(sizes *inventory.Sizes, ps []projects.Project, usage func(...string) (inventory.Usage, bool), now time.Time, opts Options) []Candidate {
	var out []Candidate
	excluded := normalizeExcludePaths(opts.Exclude, opts.Home)
	add := func(project, root, name, role string, changed time.Time) {
		path := filepath.Join(project, name)
		if isExcludedPath(path, excluded) || isExcludedPath(project, excluded) || (root != "" && isExcludedPath(root, excluded)) {
			return
		}
		if slices.ContainsFunc(out, func(c Candidate) bool { return c.Paths[0] == path }) {
			return
		}
		u, ok := usage(path)
		if ok && u.Bytes-u.Shared < opts.MinFrees {
			return
		}
		if role == "" {
			role = projects.InstallRole(name)
		}
		groupDir := project
		id := name
		if root != "" && root != project {
			if rel, err := filepath.Rel(root, path); err == nil && rel != "" && rel != "." && rel != ".." && !hasParentPrefix(rel) {
				groupDir = root
				id = filepath.ToSlash(rel)
			}
		}
		stale := !changed.IsZero() && now.Sub(changed) >= opts.StaleAfter
		reasons := []Reason{Reinstalled}
		if stale {
			reasons = []Reason{Unchanged, Reinstalled}
		}
		out = append(out, Candidate{Kind: ProjectInstalls, ID: id, Paths: []string{path}, Project: groupDir, Role: role, Changed: changed,
			Usage: u, Known: ok, Selected: stale, Reasons: reasons})
	}
	rootsByPath := map[string]string{}
	if sizes != nil {
		for _, in := range sizes.Installs {
			if in.Root != "" {
				rootsByPath[filepath.Join(in.Project, in.Name)] = in.Root
			}
		}
	}
	for _, p := range ps {
		if p.Changed.IsZero() || now.Sub(p.Changed) < opts.StaleAfter {
			continue
		}
		for _, name := range p.Installs {
			root := rootsByPath[filepath.Join(p.Dir, name)]
			add(p.Dir, root, name, projects.InstallRole(name), p.Changed)
		}
	}
	if sizes != nil {
		for _, in := range sizes.Installs {
			add(in.Project, in.Root, in.Name, in.Role, in.Changed)
		}
	}
	return out
}

func hasParentPrefix(rel string) bool {
	return len(rel) >= 3 && rel[0] == '.' && rel[1] == '.' && (rel[2] == '/' || rel[2] == filepath.Separator)
}

// docker offers what pruning frees: the build cache, images without
// containers, stopped containers. Volumes hold data, so never.
func docker(rows []inventory.DockerUsage, minBytes int64) []Candidate {
	var out []Candidate
	for _, r := range rows {
		c := Candidate{Count: r.Count - r.Active, Usage: inventory.Usage{Bytes: r.Reclaimable}, Known: true}
		switch r.Type {
		case "Build Cache":
			c.Kind, c.Selected, c.Reasons = BuildCache, true, []Reason{Rebuilt}
		case "Images":
			c.Kind, c.Reasons = UnusedImages, []Reason{Pulled}
		case "Containers":
			c.Kind, c.Reasons = StoppedContainers, []Reason{Stopped}
		default:
			continue
		}
		// Docker counts an image a stopped container uses as reclaimable,
		// though it goes only with the container: none without a container
		// is nothing to offer.
		if c.Kind != BuildCache && c.Count <= 0 {
			continue
		}
		if r.Reclaimable >= minBytes {
			out = append(out, c)
		}
	}
	return out
}

// copies offers the copies of tools nothing runs, by their root: a root
// goes only when no copy in it runs, as npm in Node's folder. A version
// manager none of whose copies runs, and the shell does not set up, is a
// Leftover; its copies come together. Then the packages another pulled
// in that nothing needs, of those that are no such copy.
func copies(s *inventory.Snapshot, ps []projects.Project, lines map[int]versions.Line, usage func(...string) (inventory.Usage, bool)) []Candidate {
	// kept are the roots that stay: a copy in them runs, or a project or
	// a package needs it.
	kept := map[string]bool{}
	for _, p := range ps {
		for _, st := range projects.Resolve(p, s, lines) {
			if st.Terminal != nil {
				kept[st.Terminal.Source.Root] = true
			}
			for _, ch := range st.Checks {
				if ch.Installed != nil {
					kept[ch.Installed.Source.Root] = true
				}
			}
		}
	}
	type root struct {
		path   string
		tool   string
		copies []inventory.Installation
	}
	var roots []*root
	// set are the version managers the shell sets up or whose copies run.
	set := map[string]bool{}
	markActive := func(ins []inventory.Installation) {
		for _, in := range ins {
			if (in.OnPath > 0 || in.InGUI > 0) && in.Source.Manager != "" {
				set[in.Source.Manager] = true
			}
		}
	}
	for _, ts := range s.Tools {
		for _, m := range ts.Managers {
			if m.Activated || m.Shims || m.ShimsInGUI {
				set[m.Name] = true
			}
		}
		for _, m := range ts.PackageManagers {
			deps := dependents(m)
			for _, p := range m.Packages {
				if deps[p.Name] > 0 {
					kept[p.Path] = true
				}
			}
		}
		markActive(ts.Installations)
		for _, mt := range ts.MiseTools {
			markActive(mt.Installations)
		}
	}
	// add takes a tool's copies by their roots, keeping the ones that run.
	add := func(tool string, ins []inventory.Installation) {
		term, gui := inventory.TerminalCopy(ins), inventory.GUICopy(ins)
		for i, in := range ins {
			r := in.Source.Root
			// The system's and installer bundles (e.g. Docker Desktop, official
			// pkg/msi installs) are not removable copies. uv's Pythons are never
			// on PATH: virtual environments and uv run use them by path.
			if r == "" || in.Source.Kind == inventory.KindSystem || in.Source.Kind == inventory.KindInstaller ||
				in.Source.Manager == "uv" {
				continue
			}
			keepDefault := in.Default && (in.Source.Manager == "" || set[in.Source.Manager])
			if i == term || i == gui || keepDefault || in.Source.Shim || in.Stub || inventory.NeededBySystem(in) {
				kept[r] = true
			}
			j := slices.IndexFunc(roots, func(x *root) bool { return x.path == r })
			if j < 0 {
				roots = append(roots, &root{path: r, tool: tool})
				j = len(roots) - 1
			}
			roots[j].copies = append(roots[j].copies, in)
		}
	}
	for _, ts := range s.Tools {
		add(ts.Tool, ts.Installations)
		// mise's tools without a page are tools of their own.
		for _, mt := range ts.MiseTools {
			add(mt.Name, mt.Installations)
		}
	}
	var out []Candidate
	offered := map[string]bool{}
	leftovers := map[string]int{}
	for _, r := range roots {
		if kept[r.path] {
			continue
		}
		offered[r.path] = true
		in := r.copies[0]
		u, ok := usage(r.path)
		if in.Source.Kind == inventory.KindVersionManager && !set[in.Source.Manager] {
			if i, ok := leftovers[in.Source.Manager]; ok {
				c := &out[i]
				c.Paths, c.Copies = append(c.Paths, r.path), append(c.Copies, r.copies...)
				c.Usage, c.Known = usage(c.Paths...)
				continue
			}
			leftovers[in.Source.Manager] = len(out)
			out = append(out, Candidate{Kind: Leftover, ID: in.Source.Manager, Paths: []string{r.path}, Copies: r.copies, Usage: u, Known: ok,
				Reasons: []Reason{NotSetUp, NoProject}})
			continue
		}
		var reasons []Reason
		if in.Source.Kind == inventory.KindVersionManager {
			reasons = append(reasons, NotDefault)
		}
		if slices.ContainsFunc(r.copies, func(c inventory.Installation) bool { return c.OnPath > 0 }) {
			reasons = append(reasons, Shadowed)
		} else {
			reasons = append(reasons, NotOnPath)
		}
		out = append(out, Candidate{Kind: ExtraCopy, ID: r.tool, Paths: []string{r.path}, Copies: r.copies, Usage: u, Known: ok,
			Reasons: append(reasons, NoProject)})
	}
	for _, ts := range s.Tools {
		for _, m := range ts.PackageManagers {
			switch m.ID {
			case "brew":
				// Only a manager listing every package's dependencies knows
				// that nothing needs one.
				if !m.ReasonsKnown {
					continue
				}
				for _, p := range m.Packages {
					if !p.Dependency || p.Path == "" || kept[p.Path] || offered[p.Path] {
						continue
					}
					u, ok := usage(append([]string{p.Path}, p.Artifacts...)...)
					out = append(out, Candidate{Kind: UnneededPackage, ID: p.Name, Manager: m.ID, Paths: append([]string{p.Path}, p.Artifacts...),
						Usage: u, Known: ok, Reasons: []Reason{NothingNeeds}})
				}
			case "apt", "pacman":
				nameCounts := map[string]int{}
				if m.ID == "apt" {
					for _, p := range m.Packages {
						nameCounts[p.Name]++
					}
				}
				seen := map[string]bool{}
				for _, p := range m.Packages {
					if !p.Orphan {
						continue
					}
					id := p.Name
					if m.ID == "apt" && nameCounts[p.Name] > 1 && p.Architecture != "" {
						id = p.Name + ":" + p.Architecture
					}
					if seen[id] {
						continue
					}
					seen[id] = true
					out = append(out, Candidate{Kind: UnneededPackage, ID: id, Manager: m.ID,
						Usage: inventory.Usage{Bytes: p.Size}, Known: p.Size > 0, Reasons: []Reason{NothingNeeds}})
				}
			}
		}
	}
	return out
}

// dependents counts, by name, the installed packages of m that depend on
// each.
func dependents(m inventory.PackageManager) map[string]int {
	out := map[string]int{}
	for _, p := range m.Packages {
		for _, d := range p.Dependencies {
			out[d]++
		}
	}
	return out
}

// models are the local models of a gigabyte or more that are not in
// memory and no MCP server names, never chosen at once: what to keep is
// the user's call.
func models(s *inventory.Snapshot, ps []projects.Project) []Candidate {
	st, _ := s.Tool("models")
	if st.Models == nil {
		return nil
	}
	servers := slices.Clone(s.MCP)
	for _, p := range ps {
		servers = append(servers, p.MCP...)
	}
	var out []Candidate
	for _, app := range []struct {
		name string
		app  *inventory.ModelApp
	}{{"Ollama", st.Models.Ollama}, {"LM Studio", st.Models.LMStudio}} {
		if app.app == nil {
			continue
		}
		for _, m := range app.app.Models {
			if m.Frees < minModel || m.Loaded || len(inventory.ModelMentions(servers, m)) > 0 {
				continue
			}
			out = append(out, Candidate{Kind: Model, ID: m.Name, Manager: app.name, Paths: []string{m.Path}, Changed: m.Downloaded,
				Usage: inventory.Usage{Bytes: m.Size, Shared: m.Size - m.Frees}, Known: true, Reasons: []Reason{NoAgent, Downloaded}})
		}
	}
	return out
}

// HistoryAfter is how long an agent's session goes unwritten before
// Cleanup offers it.
const HistoryAfter = 30 * 24 * time.Hour

// history offers the sessions of each agent not written to for
// opts.HistoryAfter, never chosen at once: the user may want to resume one.
func history(sessions []inventory.AgentSession, now time.Time, opts Options) []Candidate {
	var out []Candidate
	at := map[string]int{}
	for _, s := range sessions {
		if len(s.Files) == 0 || now.Sub(s.Modified) < opts.HistoryAfter {
			continue
		}
		i, ok := at[s.Agent]
		if !ok {
			at[s.Agent] = len(out)
			out = append(out, Candidate{Kind: AgentHistory, ID: s.Agent, Known: true, Reasons: []Reason{Forgotten}})
			i = len(out) - 1
		}
		c := &out[i]
		c.Paths = append(c.Paths, s.Files...)
		c.Count++
		c.Usage.Bytes += s.Size
		if s.Modified.After(c.Changed) {
			c.Changed = s.Modified
		}
	}
	return slices.DeleteFunc(out, func(c Candidate) bool { return c.Usage.Bytes < opts.MinFrees })
}

// oldExtensions are the folders of extensions' older versions, an
// editor each.
func oldExtensions(s *inventory.Snapshot, usage func(...string) (inventory.Usage, bool)) []Candidate {
	st, _ := s.Tool("editors")
	if st.Editors == nil {
		return nil
	}
	var out []Candidate
	for _, e := range st.Editors.Editors {
		if len(e.Superseded) == 0 {
			continue
		}
		u, ok := usage(e.Superseded...)
		out = append(out, Candidate{Kind: OldExtensions, ID: e.Name, Paths: e.Superseded, Count: len(e.Superseded), Usage: u, Known: ok, Reasons: []Reason{Superseded}})
	}
	return out
}

func normalizeExcludePaths(raw []string, home string) []string {
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		p := strings.TrimSpace(entry)
		if p == "" {
			continue
		}
		if home != "" {
			if p == "~" {
				p = home
			} else if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
				p = filepath.Join(home, p[2:])
			} else if !filepath.IsAbs(p) {
				p = filepath.Join(home, p)
			}
		}
		out = append(out, normalizeMatchPath(p))
	}
	return out
}

func isExcludedPath(target string, excluded []string) bool {
	if target == "" || len(excluded) == 0 {
		return false
	}
	clean := normalizeMatchPath(target)
	for _, ex := range excluded {
		if clean == ex {
			return true
		}
		rel, err := filepath.Rel(ex, clean)
		if err == nil && rel != "" && rel != "." && rel != ".." && !hasParentPrefix(rel) {
			return true
		}
	}
	return false
}
