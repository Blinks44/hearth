package blueprint

import (
	"maps"
	neturl "net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/catalog"
	"github.com/Blinks44/hearth/internal/inventory"
)

var (
	extIDRe      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*\.[A-Za-z0-9][A-Za-z0-9._-]*$`)
	emailRe      = regexp.MustCompile(`(?i)\b[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}\b`)
	secretTokRe  = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(sk-[a-z0-9_\-]{12,}|sk_live_[a-z0-9]{10,}|sk_test_[a-z0-9]{10,}|ghp_[a-z0-9]{20,}|gho_[a-z0-9]{20,}|ghu_[a-z0-9]{20,}|ghs_[a-z0-9]{20,}|github_pat_[a-z0-9_]{20,}|glpat-[a-z0-9_\-]{12,}|xox[baprs]-[a-z0-9\-]{10,}|akia[0-9a-z]{16}|aiza[0-9a-z_\-]{20,}|eyj[a-z0-9_\-]{10,}\.eyj[a-z0-9_\-]{10,}|bearer\s+\S{8,})`)
	winAbsPathRe = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
	unixHomeRe   = regexp.MustCompile(`^/(Users|home|root|var/folders|var/tmp|tmp|private/tmp|Volumes|mnt)(/|$)`)
	unixAbsRe    = regexp.MustCompile(`^/(opt|usr|etc|Library|Applications|System)/`)
	semverPartRe = regexp.MustCompile(`(\d+)(?:\.(\d+))?(?:\.(\d+))?`)
)

// portableManagers are managers meaningful as a cross-machine preference hint.
var portableManagers = map[string]bool{
	"mise": true, "fnm": true, "nvm": true, "uv": true, "pyenv": true,
	"rbenv": true, "rustup": true, "sdkman": true, "asdf": true,
	"brew": true, "winget": true, "scoop": true, "choco": true,
	"apt": true, "dnf": true, "zypper": true, "pacman": true, "apk": true,
}

// knownEngines are canonical Docker/container engine names safe to export.
var knownEngines = map[string]bool{
	"Colima": true, "OrbStack": true, "Docker Desktop": true,
	"Podman": true, "Podman Desktop": true, "Rancher Desktop": true,
	"Docker Engine": true, "Kiri": true,
}

// codeEditorIDs are VS Code-family editors whose extensions install via CLI.
var codeEditorIDs = []string{"vscode", "cursor", "windsurf", "devin-desktop"}

// catalogCLIToolIDs are catalog utilities detected by detect.Cli.
var catalogCLIToolIDs = map[string]bool{
	"deno": true, "zig": true, "elixir": true,
	"vercel": true, "flyctl": true, "wrangler": true, "pulumi": true,
	"vault": true, "sops": true, "ansible": true, "kubectx": true, "kubens": true,
	"jq": true, "ripgrep": true, "fzf": true, "fd": true, "bat": true,
	"just": true, "direnv": true, "k9s": true,
}

// Export builds a portable, secret-free Blueprint from snap according to opts.
// It guarantees that secrets, tokens, emails, and machine-specific absolute
// paths never appear in the returned Blueprint.
func Export(snap *inventory.Snapshot, opts ExportOptions) (Blueprint, ExportStats) {
	bp := Blueprint{Version: CurrentVersion}
	var stats ExportStats
	if snap == nil {
		return bp, stats
	}

	if opts.Runtimes {
		bp.Runtimes = exportRuntimes(snap)
		stats.Runtimes = len(bp.Runtimes)
	}
	if opts.CLI {
		bp.CLI = exportCLI(snap)
		stats.CLI = len(bp.CLI)
	}
	if opts.Docker {
		if d := exportDocker(snap); d != nil {
			bp.Docker = d
			stats.Docker = 1
		}
	}
	if opts.Editors {
		bp.Editors = exportEditors(snap)
		for _, exts := range bp.Editors {
			stats.Editors += len(exts)
		}
	}

	var aiSpec AISpec
	if opts.Skills {
		aiSpec.Skills = exportSkills(snap)
		stats.Skills = len(aiSpec.Skills)
	}
	if opts.MCP {
		aiSpec.MCP = exportMCP(snap, &stats)
		stats.MCP = len(aiSpec.MCP)
	}
	if opts.Instructions {
		if instr := exportInstructions(snap); instr != nil {
			aiSpec.Instructions = instr
			stats.Instructions = 1
		}
	}
	if len(aiSpec.Skills) > 0 || len(aiSpec.MCP) > 0 || aiSpec.Instructions != nil {
		bp.AI = &aiSpec
	}

	return bp, stats
}

func exportRuntimes(snap *inventory.Snapshot) []RuntimeSpec {
	var out []RuntimeSpec
	for _, e := range catalog.Tools {
		if e.Group != catalog.Language {
			continue
		}
		ver, mgr, ok := runtimeInfo(snap, e.ID)
		if !ok {
			continue
		}
		spec := RuntimeSpec{
			ID:      e.ID,
			Version: runtimeVersionShort(e.ID, ver),
		}
		if portableManagers[mgr] {
			spec.Manager = mgr
		}
		out = append(out, spec)
	}
	return out
}

func runtimeInfo(snap *inventory.Snapshot, id string) (version, manager string, ok bool) {
	if catalogCLIToolIDs[id] {
		if c, found := findCLICopy(snap, id); found {
			return c.Version, strings.ToLower(c.Source.Manager), true
		}
		return "", "", false
	}
	st, found := snap.Tool(id)
	if !found {
		return "", "", false
	}
	// Prefer active non-system installation on PATH.
	if i := inventory.TerminalCopy(st.Installations); i >= 0 {
		in := st.Installations[i]
		if !in.Stub && in.Source.Kind != inventory.KindSystem && in.Version != "" {
			return in.Version, strings.ToLower(in.Source.Manager), true
		}
	}
	for _, in := range st.Installations {
		if !in.Stub && in.Source.Kind != inventory.KindSystem && in.Version != "" {
			return in.Version, strings.ToLower(in.Source.Manager), true
		}
	}
	// Fall back to system copy only if it is the sole copy and not a stub
	// (for example system package manager installs on Linux).
	if i := inventory.TerminalCopy(st.Installations); i >= 0 {
		in := st.Installations[i]
		if !in.Stub && in.Version != "" {
			return in.Version, strings.ToLower(in.Source.Manager), true
		}
	}
	return "", "", false
}

func exportCLI(snap *inventory.Snapshot) []string {
	var out []string
	for _, e := range catalog.Tools {
		if e.Group == catalog.Base || e.Group == catalog.Language || e.ID == "docker" {
			continue
		}
		if HasCatalogTool(snap, e.ID, "") {
			out = append(out, e.ID)
		}
	}
	return out
}

func exportDocker(snap *inventory.Snapshot) *DockerSpec {
	st, ok := snap.Tool("docker")
	if !ok || st.Docker == nil {
		return nil
	}
	// Prefer the engine of an active/available local context.
	for _, ctx := range st.Docker.Contexts {
		if ctx.Local && ctx.Status == "available" && knownEngines[ctx.Engine] {
			return &DockerSpec{Engine: ctx.Engine}
		}
	}
	// Otherwise take the first installed known engine (non-empty Path).
	for _, eng := range st.Docker.Engines {
		if eng.Path != "" && knownEngines[eng.Name] {
			return &DockerSpec{Engine: eng.Name}
		}
	}
	if st.Docker.Colima != nil && st.Docker.Colima.Path != "" {
		return &DockerSpec{Engine: "Colima"}
	}
	if st.Docker.Service != nil && st.Docker.Service.Unit != "" {
		return &DockerSpec{Engine: "Docker Engine"}
	}
	return nil
}

func exportEditors(snap *inventory.Snapshot) map[string][]string {
	st, ok := snap.Tool("editors")
	if !ok || st.Editors == nil {
		return nil
	}
	out := map[string][]string{}
	for _, ed := range st.Editors.Editors {
		if !slices.Contains(codeEditorIDs, ed.ID) {
			continue
		}
		var exts []string
		for _, ext := range ed.Installed {
			ext = strings.TrimSpace(ext)
			if validExtensionID(ext) && !slices.Contains(exts, ext) {
				exts = append(exts, ext)
			}
		}
		if len(exts) > 0 {
			slices.Sort(exts)
			out[ed.ID] = exts
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func exportSkills(snap *inventory.Snapshot) []SkillSpec {
	byName := map[string]*SkillSpec{}
	for _, sk := range snap.Skills {
		if sk.Project != "" || sk.Synced || sk.Broken {
			continue
		}
		name := strings.TrimSpace(sk.Name)
		if name == "" || strings.ContainsAny(name, `/\`) || looksSecret(name) || looksEmail(name) {
			continue
		}
		var agents []string
		for _, p := range sk.Paths {
			for _, ag := range p.Agents {
				if ag != "" && !slices.Contains(agents, ag) {
					agents = append(agents, ag)
				}
			}
		}
		if existing, ok := byName[name]; ok {
			for _, ag := range agents {
				if !slices.Contains(existing.Agents, ag) {
					existing.Agents = append(existing.Agents, ag)
				}
			}
			slices.Sort(existing.Agents)
			continue
		}
		slices.Sort(agents)
		byName[name] = &SkillSpec{Name: name, Agents: agents}
	}
	if len(byName) == 0 {
		return nil
	}
	names := slices.Sorted(maps.Keys(byName))
	out := make([]SkillSpec, 0, len(names))
	for _, n := range names {
		out = append(out, *byName[n])
	}
	return out
}

func exportMCP(snap *inventory.Snapshot, stats *ExportStats) []MCPSpec {
	byName := map[string]*MCPSpec{}
	for _, srv := range snap.MCP {
		if srv.Project != "" || srv.Disabled {
			continue
		}
		name := strings.TrimSpace(srv.Name)
		if name == "" || looksSecret(name) || looksEmail(name) {
			if stats != nil {
				stats.SanitizedSecrets++
			}
			continue
		}
		if srv.PlainSecret() && stats != nil {
			stats.SanitizedSecrets += len(srv.PlainEnv) + len(srv.PlainHeaders)
			if srv.PlainArgs {
				stats.SanitizedSecrets++
			}
		}

		reqEnv := mergeNames(srv.Env, srv.PlainEnv, srv.KeychainSecrets)
		reqHdr := mergeNames(srv.Headers, srv.PlainHeaders)

		if existing, ok := byName[name]; ok {
			if srv.Agent != "" && !slices.Contains(existing.Agents, srv.Agent) {
				existing.Agents = append(existing.Agents, srv.Agent)
				slices.Sort(existing.Agents)
			}
			existing.RequiredEnv = mergeNames(existing.RequiredEnv, reqEnv)
			existing.RequiredHeaders = mergeNames(existing.RequiredHeaders, reqHdr)
			continue
		}

		spec := &MCPSpec{
			Name:            name,
			Transport:       srv.Transport,
			RequiredEnv:     reqEnv,
			RequiredHeaders: reqHdr,
		}
		if spec.Transport == "" {
			if srv.URL != "" {
				spec.Transport = "http"
			} else {
				spec.Transport = "stdio"
			}
		}
		if srv.Agent != "" {
			spec.Agents = []string{srv.Agent}
		}
		if spec.Transport == "stdio" {
			spec.Command = sanitizeMCPCommand(srv.Command, stats)
			spec.Args = sanitizeMCPArgs(srv.Args, stats)
		} else {
			spec.URL = sanitizeURL(srv.URL, stats)
		}
		byName[name] = spec
	}
	if len(byName) == 0 {
		return nil
	}
	names := slices.Sorted(maps.Keys(byName))
	out := make([]MCPSpec, 0, len(names))
	for _, n := range names {
		out = append(out, *byName[n])
	}
	return out
}

func exportInstructions(snap *inventory.Snapshot) *InstructionsSpec {
	shared := false
	var agents []string
	for _, ag := range snap.Agents {
		if ag.Instructions != nil && ag.Instructions.Shared.Exists {
			shared = true
			if ag.Instructions.State == "linked" || ag.Instructions.State == "shared" || ag.Instructions.Native.Link {
				if ag.ID != "" && !slices.Contains(agents, ag.ID) {
					agents = append(agents, ag.ID)
				}
			}
		}
	}
	if !shared {
		return nil
	}
	slices.Sort(agents)
	return &InstructionsSpec{SharedAgentsMD: true, Agents: agents}
}

func sanitizeMCPCommand(cmd string, stats *ExportStats) string {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return ""
	}
	if looksSecret(cmd) || looksEmail(cmd) || strings.Contains(cmd, inventory.Hidden) {
		if stats != nil {
			stats.SanitizedSecrets++
		}
		return ""
	}
	if looksMachinePath(cmd) || strings.HasPrefix(cmd, "/") || winAbsPathRe.MatchString(cmd) || strings.HasPrefix(cmd, `\\`) {
		if stats != nil {
			stats.SanitizedPaths++
		}
		norm := strings.ReplaceAll(cmd, `\`, `/`)
		base := path.Base(norm)
		if base == "." || base == "/" {
			return ""
		}
		return base
	}
	return cmd
}

func sanitizeMCPArgs(args []string, stats *ExportStats) []string {
	if len(args) == 0 {
		return nil
	}
	var out []string
	skipNextSecret := false
	for _, raw := range args {
		a := strings.TrimSpace(raw)
		if a == "" {
			continue
		}
		if skipNextSecret {
			skipNextSecret = false
			if stats != nil {
				stats.SanitizedSecrets++
			}
			continue
		}
		if isSecretFlag(a) {
			skipNextSecret = true
			continue
		}
		if strings.Contains(a, inventory.Hidden) || looksSecret(a) || looksEmail(a) {
			if stats != nil {
				stats.SanitizedSecrets++
			}
			continue
		}
		if k, v, hasEq := strings.Cut(a, "="); hasEq {
			cleanKey := strings.TrimLeft(k, "-")
			if ai.PlainSecret(cleanKey, v) || looksSecret(v) || looksEmail(v) {
				if stats != nil {
					stats.SanitizedSecrets++
				}
				continue
			}
			if looksMachinePath(v) {
				if stats != nil {
					stats.SanitizedPaths++
				}
				continue
			}
			if strings.Contains(v, "://") {
				out = append(out, k+"="+sanitizeURL(v, stats))
				continue
			}
		}
		if strings.Contains(a, "://") {
			if u := sanitizeURL(a, stats); u != "" {
				out = append(out, u)
			}
			continue
		}
		if looksMachinePath(a) {
			if stats != nil {
				stats.SanitizedPaths++
			}
			continue
		}
		out = append(out, a)
	}
	return out
}

func sanitizeURL(raw string, stats *ExportStats) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.Contains(raw, inventory.Hidden) {
		if raw != "" && stats != nil {
			stats.SanitizedSecrets++
		}
		return ""
	}
	u, err := neturl.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		if looksSecret(raw) || looksEmail(raw) {
			if stats != nil {
				stats.SanitizedSecrets++
			}
			return ""
		}
		if looksMachinePath(raw) {
			if stats != nil {
				stats.SanitizedPaths++
			}
			return ""
		}
		return raw
	}
	if u.User != nil {
		u.User = nil
		if stats != nil {
			stats.SanitizedSecrets++
		}
	}
	q := u.Query()
	changed := false
	for k, vals := range q {
		drop := false
		for _, v := range vals {
			if ai.PlainSecret(k, v) || looksSecret(v) || looksEmail(v) || strings.Contains(v, inventory.Hidden) {
				drop = true
				break
			}
		}
		if drop {
			q.Del(k)
			changed = true
			if stats != nil {
				stats.SanitizedSecrets++
			}
		}
	}
	if changed {
		u.RawQuery = q.Encode()
	}
	if looksEmail(u.Path) || looksSecret(u.Path) {
		if stats != nil {
			stats.SanitizedSecrets++
		}
		return ""
	}
	return u.String()
}

func isSecretFlag(arg string) bool {
	if !strings.HasPrefix(arg, "-") || strings.Contains(arg, "=") {
		return false
	}
	low := strings.ToLower(strings.TrimLeft(arg, "-"))
	for _, kw := range []string{"token", "secret", "password", "passwd", "api-key", "apikey", "auth-key", "bearer"} {
		if low == kw || strings.HasSuffix(low, "-"+kw) {
			return true
		}
	}
	return false
}

func looksSecret(s string) bool {
	if s == "" {
		return false
	}
	_, cred := ai.AuthScheme(strings.TrimSpace(s))
	if cred != strings.TrimSpace(s) && len(cred) >= 6 {
		return true
	}
	return secretTokRe.MatchString(s)
}

func looksEmail(s string) bool {
	return emailRe.MatchString(s)
}

func looksMachinePath(s string) bool {
	if s == "" {
		return false
	}
	if winAbsPathRe.MatchString(s) || strings.HasPrefix(s, `\\`) {
		return true
	}
	if unixHomeRe.MatchString(s) || unixAbsRe.MatchString(s) {
		return true
	}
	if strings.HasPrefix(s, "~/") || strings.HasPrefix(s, `~\`) {
		return true
	}
	return false
}

func validExtensionID(s string) bool {
	return extIDRe.MatchString(s)
}

func mergeNames(lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		for _, item := range l {
			item = strings.TrimSpace(item)
			if item != "" && !slices.Contains(out, item) {
				out = append(out, item)
			}
		}
	}
	slices.Sort(out)
	return out
}

func runtimeVersionShort(id, raw string) string {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "v")
	m := semverPartRe.FindStringSubmatch(raw)
	if len(m) == 0 {
		return raw
	}
	major, minor := m[1], m[2]
	if id == "java" {
		return major
	}
	if minor != "" {
		return major + "." + minor
	}
	return major
}

// HasCatalogTool reports whether catalog tool id is installed in snap.
// When goos is non-empty, system-only language copies are excluded on OSes
// where the default install method is not the OS package manager (matching
// the Install screen's semantics).
func HasCatalogTool(snap *inventory.Snapshot, id, goos string) bool {
	if snap == nil {
		return false
	}
	switch id {
	case "homebrew":
		st, _ := snap.Tool("packages")
		return slices.ContainsFunc(st.PackageManagers, func(m inventory.PackageManager) bool { return m.ID == "brew" })
	case "mise":
		for _, st := range snap.Tools {
			for _, m := range st.Managers {
				if m.Name == "mise" && m.Version != "" && (m.Activated || m.Shims) {
					return true
				}
			}
		}
		return false
	case "kubectl", "helm", "kind", "aws", "gcloud", "az", "terraform", "tofu":
		_, found := findCLICopy(snap, id)
		return found
	case "uv":
		st, _ := snap.Tool("python")
		return slices.ContainsFunc(st.Managers, func(m inventory.Manager) bool { return m.Name == "uv" && m.Version != "" })
	case "gh":
		st, _ := snap.Tool("git")
		return st.Git != nil && st.Git.GitHub != nil
	case "pipx":
		st, _ := snap.Tool("python")
		return st.Vars["pipx"] != ""
	case "bundler":
		st, _ := snap.Tool("ruby")
		return st.Vars["bundle"] != ""
	case "maven":
		st, _ := snap.Tool("java")
		return st.Vars["mvn"] != ""
	case "gradle":
		st, _ := snap.Tool("java")
		return st.Vars["gradle"] != ""
	case "docker":
		st, ok := snap.Tool("docker")
		if !ok || st.Docker == nil {
			return false
		}
		if slices.ContainsFunc(st.Docker.Engines, func(e inventory.DockerEngine) bool { return e.Path != "" }) {
			return true
		}
		return (st.Docker.Colima != nil && st.Docker.Colima.Path != "") ||
			(st.Docker.Service != nil && st.Docker.Service.Unit != "")
	}
	if catalogCLIToolIDs[id] {
		_, found := findCLICopy(snap, id)
		return found
	}
	if kind, ok := catalog.DatabaseKinds[id]; ok {
		st, _ := snap.Tool("databases")
		return st.Databases != nil && slices.ContainsFunc(st.Databases.Servers, func(d inventory.Database) bool { return d.Kind == kind })
	}
	e, ok := catalog.Find(id)
	if !ok {
		return false
	}
	if e.Group == catalog.Agent {
		return slices.ContainsFunc(snap.Agents, func(a inventory.Agent) bool { return a.ID == id })
	}
	st, ok := snap.Tool(id)
	if !ok {
		return false
	}
	hasAny := slices.ContainsFunc(st.Installations, func(in inventory.Installation) bool {
		return !in.Stub && in.Version != ""
	})
	if !hasAny {
		return false
	}
	if goos != "" && e.Group == catalog.Language {
		if ms := e.On(goos); len(ms) > 0 && !isLinuxSysManager(ms[0].Manager) {
			return slices.ContainsFunc(st.Installations, func(in inventory.Installation) bool {
				return !in.Stub && in.Source.Kind != inventory.KindSystem && in.Version != ""
			})
		}
	}
	return true
}

func findCLICopy(snap *inventory.Snapshot, id string) (inventory.Installation, bool) {
	st, ok := snap.Tool("cli")
	if !ok || st.Cli == nil {
		return inventory.Installation{}, false
	}
	for _, t := range st.Cli.Tools {
		if t.Tool == id && !t.Stub && t.Version != "" {
			return t, true
		}
	}
	return inventory.Installation{}, false
}

func isLinuxSysManager(mgr string) bool {
	switch mgr {
	case "apt", "dnf", "zypper", "pacman", "apk":
		return true
	}
	return false
}
