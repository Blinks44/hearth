package ai

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/proposals"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// LiveAgentProcess is a currently running AI coding agent process detected
// passively from the OS process table (PID + working directory only).
type LiveAgentProcess struct {
	Agent string
	PID   string
	Cwd   string
}

// ScanLiveAgentProcesses finds running AI coding agent CLI processes owned by
// the current user. Discovery is strictly read-only and never reads prompts.
func ScanLiveAgentProcesses(ctx context.Context, r run.Runner, env sysenv.Env) []LiveAgentProcess {
	return scanLiveAgentProcesses(ctx, r, env)
}

// Match only the executable or interpreter entry point. Later arguments can
// contain project names or prompt text and are not evidence of an agent.
func matchAgentProcess(comm string, args []string) string {
	if len(args) == 0 || strings.HasSuffix(strings.ToLower(filepath.ToSlash(filepath.Dir(comm))), ".app/contents/macos") {
		return ""
	}
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(comm)), ".exe")
	id := exactAgentBinary(base)
	args = args[1:]
	if id == "" {
		if !agentInterpreter(base) {
			return ""
		}
		// Python -m, Bun run and Deno run precede the module or script.
		if len(args) > 0 && ((strings.HasPrefix(base, "python") && args[0] == "-m") || ((base == "bun" || base == "deno") && args[0] == "run")) {
			args = args[1:]
		}
		if len(args) == 0 {
			return ""
		}
		id = agentScript(args[0])
		if id == "" {
			return ""
		}
		args = args[1:]
	}
	// Ignore IDE servers, desktop helpers and Hearth's own version probes.
	for _, arg := range args {
		flag, _, _ := strings.Cut(arg, "=")
		switch strings.ToLower(flag) {
		case "acp", "acp-server", "--acp", "--experimental-acp", "app-server", "mcp", "mcp-server", "language-server", "lsp", "serve", "daemon", "--type", "--version", "--help", "-h":
			return ""
		case "-p", "--prompt", "--print", "--":
			return id
		}
		if !strings.HasPrefix(arg, "-") {
			break
		}
	}
	return id
}

func agentInterpreter(base string) bool {
	switch base {
	case "node", "nodejs", "bun", "deno", "python", "python3":
		return true
	}
	return strings.HasPrefix(base, "python3.")
}

func agentScript(script string) string {
	script = strings.ToLower(filepath.ToSlash(script))
	switch {
	case strings.Contains(script, "@anthropic-ai/claude-code/"):
		return "claude"
	case strings.Contains(script, "@openai/codex/"):
		return "codex"
	case strings.Contains(script, "@google/gemini-cli/"):
		return "gemini"
	}
	name := filepath.Base(script)
	switch filepath.Ext(name) {
	case ".js", ".mjs", ".cjs":
		name = strings.TrimSuffix(name, filepath.Ext(name))
	}
	return exactAgentBinary(name)
}

func exactAgentBinary(name string) string {
	switch name {
	case "claude", "claude-code":
		return "claude"
	case "codex":
		return "codex"
	case "gemini":
		return "gemini"
	case "copilot", "github-copilot-cli":
		return "copilot"
	case "cursor-agent":
		return "cursor"
	case "opencode":
		return "opencode"
	case "aider":
		return "aider"
	case "kimi":
		return "kimi"
	case "grok":
		return "grok"
	case "devin":
		return "devin"
	case "antigravity", "agy":
		return "antigravity"
	}
	return ""
}

// MergeRadar combines opt-in hook events, live passive processes, and recent
// token/cost session metadata into a sorted list of active agent sessions.
// Hook events take precedence over passive heuristics when they refer to the
// same agent + directory.
func MergeRadar(now time.Time, hookEvents map[string]proposals.AgentEvent, live []LiveAgentProcess, recent []inventory.AgentSession) []inventory.ActiveAgentSession {
	const (
		hookFinishTTL  = 15 * time.Minute
		hookActiveTTL  = 2 * time.Hour
		passiveQuiet   = 30 * time.Second
		usageRecentTTL = 6 * time.Hour
	)

	// Index the freshest recent token/cost session per (agent, non-empty cleaned dir).
	type usageSnap struct {
		model   string
		tokens  int64
		costUSD float64
		updated time.Time
	}
	latestUsage := map[string]usageSnap{}
	for _, s := range recent {
		if s.Agent == "" {
			continue
		}
		dir := cleanRadarPath(s.Dir)
		if dir == "" {
			continue
		}
		if !s.Modified.IsZero() && now.Sub(s.Modified) > usageRecentTTL {
			continue
		}
		k := s.Agent + "\x00" + dir
		var tokens int64
		var cost float64
		model := ""
		for _, u := range s.Usage {
			tokens += u.Tokens()
			if c, ok := Cost(u); ok {
				cost += c
			}
			if u.Model != "" {
				model = u.Model
			}
		}
		ts := s.Modified
		if prev, ok := latestUsage[k]; !ok || ts.After(prev.updated) {
			latestUsage[k] = usageSnap{model: model, tokens: tokens, costUSD: cost, updated: ts}
		}
	}

	var out []inventory.ActiveAgentSession
	coveredAgentDir := map[string]bool{}
	usedPIDs := map[string]bool{}

	hookKeys := make([]string, 0, len(hookEvents))
	for k := range hookEvents {
		hookKeys = append(hookKeys, k)
	}
	slices.SortStableFunc(hookKeys, func(a, b string) int {
		if ta, tb := hookEvents[a].Timestamp, hookEvents[b].Timestamp; ta != tb {
			return cmp.Compare(tb, ta)
		}
		return cmp.Compare(a, b)
	})

	// 1. Exact opt-in hook events.
	for _, key := range hookKeys {
		ev := hookEvents[key]
		ts := time.Unix(ev.Timestamp, 0)
		age := now.Sub(ts)
		if ev.Event == "finished" && age > hookFinishTTL {
			continue
		}
		if age > hookActiveTTL {
			continue
		}
		status := inventory.AgentStatusWorking
		switch ev.Event {
		case "waiting":
			status = inventory.AgentStatusWaiting
		case "finished":
			status = inventory.AgentStatusFinished
		}
		dir := cleanRadarPath(ev.Cwd)
		sess := inventory.ActiveAgentSession{
			Key:       "hook:" + key,
			Agent:     ev.Agent,
			Status:    status,
			Exact:     true,
			Cwd:       ev.Cwd,
			SessionID: ev.SessionID,
			UpdatedAt: ts,
		}
		// Attach matching live PID if present: prefer exact directory match,
		// then fall back to live processes without cwd (e.g. Windows) or events without cwd.
		matchedIdx := -1
		if dir != "" {
			for i, p := range live {
				if p.Agent == ev.Agent && !usedPIDs[p.PID] && cleanRadarPath(p.Cwd) == dir {
					matchedIdx = i
					break
				}
			}
		}
		if matchedIdx < 0 {
			for i, p := range live {
				if p.Agent == ev.Agent && !usedPIDs[p.PID] && (dir == "" || cleanRadarPath(p.Cwd) == "") {
					matchedIdx = i
					break
				}
			}
		}
		if matchedIdx >= 0 {
			p := live[matchedIdx]
			sess.PID = p.PID
			usedPIDs[p.PID] = true
			if sess.Cwd == "" && p.Cwd != "" {
				sess.Cwd = p.Cwd
				dir = cleanRadarPath(sess.Cwd)
			}
		}
		if dir != "" {
			if u, ok := latestUsage[ev.Agent+"\x00"+dir]; ok {
				sess.Model = u.model
				sess.Tokens = u.tokens
				sess.CostUSD = u.costUSD
			}
		}
		coveredAgentDir[ev.Agent+"\x00"+dir] = true
		out = append(out, sess)
	}

	// 2. Passive live processes not already covered by an exact hook event or sibling worker.
	for _, p := range live {
		if usedPIDs[p.PID] {
			continue
		}
		dir := cleanRadarPath(p.Cwd)
		if coveredAgentDir[p.Agent+"\x00"+dir] {
			continue
		}
		coveredAgentDir[p.Agent+"\x00"+dir] = true
		sess := inventory.ActiveAgentSession{
			Key:    "pid:" + p.PID,
			Agent:  p.Agent,
			Status: inventory.AgentStatusQuiet,
			Exact:  false,
			PID:    p.PID,
			Cwd:    p.Cwd,
		}
		if dir != "" {
			if u, ok := latestUsage[p.Agent+"\x00"+dir]; ok {
				sess.Model = u.model
				sess.Tokens = u.tokens
				sess.CostUSD = u.costUSD
				sess.UpdatedAt = u.updated
				if !u.updated.IsZero() && now.Sub(u.updated) <= passiveQuiet {
					sess.Status = inventory.AgentStatusWorking
				}
			}
		}
		out = append(out, sess)
	}

	slices.SortStableFunc(out, func(a, b inventory.ActiveAgentSession) int {
		if pa, pb := radarRank(a.Status), radarRank(b.Status); pa != pb {
			return cmp.Compare(pa, pb)
		}
		if !a.UpdatedAt.Equal(b.UpdatedAt) {
			if a.UpdatedAt.After(b.UpdatedAt) {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Key, b.Key)
	})
	return out
}

func radarRank(s inventory.AgentSessionStatus) int {
	switch s {
	case inventory.AgentStatusWaiting:
		return 0
	case inventory.AgentStatusWorking:
		return 1
	case inventory.AgentStatusQuiet:
		return 2
	case inventory.AgentStatusFinished:
		return 3
	default:
		return 4
	}
}

func cleanRadarPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	return normalizeRadarPath(filepath.ToSlash(filepath.Clean(p)))
}

// RadarWorktreeRef is a lightweight project worktree path + branch descriptor
// passed into EnrichRadarSessions without introducing a cycle on internal/projects.
type RadarWorktreeRef struct {
	Path   string
	Branch string
}

// RadarProjectRef describes one registered project and its known worktrees.
type RadarProjectRef struct {
	Dir       string
	Name      string
	Branch    string
	Worktrees []RadarWorktreeRef
}

// EnrichRadarSessions annotates each active session with its matching project,
// worktree, and git branch (falling back to reading .git/HEAD directly on disk
// without spawning subprocesses).
func EnrichRadarSessions(sessions []inventory.ActiveAgentSession, projectRefs []RadarProjectRef) []inventory.ActiveAgentSession {
	if len(sessions) == 0 {
		return sessions
	}
	out := slices.Clone(sessions)
	for i := range out {
		cwdClean := cleanRadarPath(out[i].Cwd)
		if cwdClean == "" {
			continue
		}
		bestLen := 0
		for _, proj := range projectRefs {
			projClean := cleanRadarPath(proj.Dir)
			if projClean != "" && pathMatchesPrefix(cwdClean, projClean) && len(projClean) > bestLen {
				bestLen = len(projClean)
				out[i].ProjectDir = proj.Dir
				out[i].ProjectName = proj.Name
				if out[i].ProjectName == "" {
					out[i].ProjectName = filepath.Base(proj.Dir)
				}
				out[i].Branch = proj.Branch
				out[i].WorktreePath = ""
			}
			for _, wt := range proj.Worktrees {
				wtClean := cleanRadarPath(wt.Path)
				if wtClean != "" && pathMatchesPrefix(cwdClean, wtClean) && len(wtClean) >= bestLen {
					bestLen = len(wtClean)
					out[i].ProjectDir = proj.Dir
					out[i].ProjectName = proj.Name
					if out[i].ProjectName == "" {
						out[i].ProjectName = filepath.Base(proj.Dir)
					}
					out[i].WorktreePath = wt.Path
					if wt.Branch != "" {
						out[i].Branch = wt.Branch
					}
				}
			}
		}
		if out[i].Branch == "" {
			out[i].Branch = readGitBranchFromDisk(out[i].Cwd)
		}
	}
	return out
}

func pathMatchesPrefix(path, prefix string) bool {
	if path == prefix {
		return true
	}
	if strings.HasSuffix(prefix, "/") {
		return strings.HasPrefix(path, prefix)
	}
	return strings.HasPrefix(path, prefix+"/")
}

// readGitBranchFromDisk walks upward from dir looking for .git/HEAD (or a
// worktree .git file pointing to gitdir) and returns the branch name or short SHA.
// Strictly read-only, zero subprocesses.
func readGitBranchFromDisk(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	cur := filepath.Clean(dir)
	for range 8 {
		gitPath := filepath.Join(cur, ".git")
		if b := parseGitHeadAt(gitPath); b != "" {
			return b
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}
