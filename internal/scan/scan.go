// Package scan runs the detectors and puts what they find together in a
// snapshot, in the background, a newer scan replacing the one under way.
package scan

import (
	"context"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/pkgmgr"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// Detector finds the copies of one tool.
type Detector struct {
	Tool   string
	Detect func(ctx context.Context, r run.Runner, term, gui sysenv.Env) (inventory.ToolState, error)
}

// Detectors are the ones Hearth runs.
var Detectors = []Detector{
	{"node", detect.Node},
	{"bun", detect.Bun},
	{"npm", detect.Npm},
	{"pnpm", detect.Pnpm},
	{"yarn", detect.Yarn},
	{"corepack", detect.Corepack},
	{"go", detect.Go},
	{"python", detect.Python},
	{"php", detect.PHP},
	{"composer", detect.Composer},
	{"rust", detect.Rust},
	{"java", detect.Java},
	{"ruby", detect.Ruby},
	{"dotnet", detect.Dotnet},
	{"git", detect.Git},
	{"cpp", detect.Cpp},
	{"models", detect.Models},
	{"mise", detect.MiseTools},
	{"cli", detect.Cli},
	{"mobile", detect.Mobile},
	{"editors", detect.Editors},
	{"docker", detect.Docker},
	{"databases", detect.Databases},
	{"packages", pkgmgr.Detect},
}

// parallel is how many detectors run at once: each may start commands.
const parallel = 8

// Scanner scans the computer in the background.
type Scanner struct {
	Runner    run.Runner
	Detectors []Detector
	// Env returns the terminal's and the GUI's environment; nil reads this
	// computer's.
	Env func(ctx context.Context, r run.Runner) (term, gui sysenv.Env)
	// UsageCache is the disk path for persisting parsed AI agent session
	// transcripts across app restarts; empty disables disk persistence.
	UsageCache string

	mu              sync.Mutex
	gen             int // counts the scans started, so that an older one is dropped
	cancel          context.CancelFunc
	refreshGens     map[string]int // counts refreshes per tool-set so disjoint refreshes do not cancel each other
	term, gui       sysenv.Env     // of the last scan, for refreshes
	usageCacheUsers int            // active scans holding the in-memory AI usage cache
}

// Start cancels the scan under way, if any, and scans again. done gets the
// snapshot on the scan's goroutine, unless a later Start overtook the scan;
// it must not block, as Window.Update does not.
func (s *Scanner) Start(done func(inventory.Snapshot)) {
	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.gen++
	gen := s.gen
	s.cancel = cancel
	if s.UsageCache != "" {
		s.usageCacheUsers++
	}
	s.mu.Unlock()

	go func() {
		defer cancel()
		if s.UsageCache != "" {
			defer func() {
				s.mu.Lock()
				s.usageCacheUsers--
				idle := s.usageCacheUsers == 0
				s.mu.Unlock()
				if idle {
					ai.ReleaseUsageCacheMemory()
				}
			}()
			if err := ai.LoadUsageCache(s.UsageCache); err != nil {
				log.Printf("scan: load usage cache: %v", err)
			}
		}
		env := s.Env
		if env == nil {
			env = systemEnv
		}
		term, gui := env(ctx, s.Runner)
		s.mu.Lock()
		if gen == s.gen {
			s.term, s.gui = term, gui
		}
		s.mu.Unlock()
		snap := Run(ctx, s.Runner, term, gui, s.Detectors)
		if s.UsageCache != "" {
			if err := ai.SaveUsageCache(s.UsageCache); err != nil {
				log.Printf("scan: save usage cache: %v", err)
			}
		}
		// Under the lock, so that a Start meanwhile cannot let this older
		// snapshot arrive after the newer one.
		s.mu.Lock()
		defer s.mu.Unlock()
		if gen == s.gen {
			done(snap)
		}
	}()
}

// Terminal returns the terminal's environment the last scan read, nil
// before one did.
func (s *Scanner) Terminal() sysenv.Env {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term
}

// Refresh runs again only the detectors of tools, in the environment of
// the last scan, and gives done what they found, in the detectors' order:
// it is for a change one part of the computer reported. done runs on the
// refresh's goroutine, unless a later Refresh for the same tool set overtook it.
func (s *Scanner) Refresh(tools []string, done func([]inventory.ToolState)) {
	sorted := slices.Clone(tools)
	slices.Sort(sorted)
	key := strings.Join(sorted, "\x00")

	s.mu.Lock()
	if s.refreshGens == nil {
		s.refreshGens = map[string]int{}
	}
	s.refreshGens[key]++
	gen, term, gui := s.refreshGens[key], s.term, s.gui
	s.mu.Unlock()
	go func() {
		ctx := context.Background()
		if term == nil {
			env := s.Env
			if env == nil {
				env = systemEnv
			}
			term, gui = env(ctx, s.Runner)
		}
		var ds []Detector
		for _, d := range s.Detectors {
			if slices.Contains(tools, d.Tool) {
				ds = append(ds, d)
			}
		}
		states := detectTools(ctx, run.NewDedup(s.Runner), term, gui, ds)
		s.mu.Lock()
		defer s.mu.Unlock()
		if gen == s.refreshGens[key] {
			done(states)
		}
	}()
}

// Detect runs the detector of tool alone, in a new terminal's
// environment, and returns what it found: an operation checks its result
// so, and the operation may have changed the shell's startup files, as
// installing mise does.
func (s *Scanner) Detect(ctx context.Context, tool string) (inventory.ToolState, error) {
	term, gui := s.freshEnv(ctx)
	for _, d := range s.Detectors {
		if d.Tool == tool {
			st, err := d.Detect(ctx, s.Runner, term, gui)
			st.Tool = tool
			return st, err
		}
	}
	return inventory.ToolState{}, fmt.Errorf("detect %s: no detector", tool)
}

// Agent finds the agent id alone, in a new terminal's environment, as
// Detect finds a tool.
func (s *Scanner) Agent(ctx context.Context, id string) (inventory.Agent, error) {
	term, gui := s.freshEnv(ctx)
	for _, ag := range ai.Detect(ctx, s.Runner, term, gui) {
		if ag.ID == id {
			return ag, ctx.Err()
		}
	}
	return inventory.Agent{}, fmt.Errorf("detect agent %s: unknown", id)
}

// freshEnv reads the terminal's and the apps' environments anew.
func (s *Scanner) freshEnv(ctx context.Context) (term, gui sysenv.Env) {
	env := s.Env
	if env == nil {
		env = systemEnv
	}
	return env(ctx, s.Runner)
}

// Replace returns snap with the tools' states replaced by those of
// states. snap itself is left alone, as another goroutine may read it.
func Replace(snap inventory.Snapshot, states []inventory.ToolState) inventory.Snapshot {
	snap.Tools = slices.Clone(snap.Tools)
	for _, st := range states {
		if i := slices.IndexFunc(snap.Tools, func(t inventory.ToolState) bool { return t.Tool == st.Tool }); i >= 0 {
			snap.Tools[i] = st
		}
	}
	return snap
}

// Run runs the detectors, a few at once, and returns what they found in
// their order, with the AI agents, the user's skills and MCP servers, the
// agents' sessions and the time the terminal's shell takes to start,
// found beside them. A detector's error
// leaves the others alone: its tool gets the error and whatever it found
// before it.
func Run(ctx context.Context, r run.Runner, term, gui sysenv.Env, ds []Detector) inventory.Snapshot {
	r = run.NewDedup(r)
	var wg sync.WaitGroup
	var agents []inventory.Agent
	var skills []inventory.Skill
	var mcp []inventory.MCPServer
	var mcpErrs []string
	var startup *inventory.ShellStartup
	var sessions []inventory.AgentSession
	var spotlight *inventory.SpotlightState
	home := term.Get("HOME")
	wg.Go(func() { agents = ai.Detect(ctx, r, term, gui) })
	wg.Go(func() { startup = sysenv.Startup(ctx, r, term, gui) })
	wg.Go(func() { skills = ai.Skills(term) })
	wg.Go(func() { mcp, mcpErrs = ai.MCP(term) })
	wg.Go(func() { sessions = ai.Sessions(term) })
	wg.Go(func() { spotlight = detectSpotlight(home) })
	tools := detectTools(ctx, r, term, gui, ds)
	wg.Wait()
	markMissingSessionDirs(spotlight, sessions)
	return inventory.Snapshot{Taken: time.Now(), Tools: tools, Agents: agents, Skills: skills, MCP: mcp, MCPErrs: mcpErrs,
		TerminalPath: sysenv.Paths(term), GUIPath: sysenv.Paths(gui), Variables: sysenv.Variables(term, gui),
		AppsAgent: appsAgent(home), Startup: startup, Sessions: sessions, Spotlight: spotlight}
}

// appsAgent is the file of Hearth's launch agent for the user of home,
// "" when it is not there.
func appsAgent(home string) string {
	file := sysenv.AppsAgent(home)
	if file == "" || home == "" {
		return ""
	}
	if _, err := os.Stat(file); err != nil {
		return ""
	}
	return file
}

// detectTools runs the detectors, a few at once, and returns their states
// in their order.
func detectTools(ctx context.Context, r run.Runner, term, gui sysenv.Env, ds []Detector) []inventory.ToolState {
	tools := make([]inventory.ToolState, len(ds))
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for i, d := range ds {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			st, err := d.Detect(ctx, r, term, gui)
			st.Tool = d.Tool
			if err != nil {
				st.Err = err.Error()
			}
			tools[i] = st
		})
	}
	wg.Wait()
	return tools
}

// systemEnv reads the terminal's environment from the user's shell, and
// falls back to the app's own when the shell fails.
func systemEnv(ctx context.Context, r run.Runner) (term, gui sysenv.Env) {
	gui = sysenv.Apps(ctx, r, sysenv.GUI())
	term, err := sysenv.Terminal(ctx, r)
	if err != nil {
		log.Printf("scan: terminal environment: %v", err)
		term = gui
	}
	return term, gui
}
