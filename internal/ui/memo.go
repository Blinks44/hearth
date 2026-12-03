package ui

import (
	"github.com/Blinks44/hearth/internal/cleanup"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/issues"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/updates"
	"github.com/Blinks44/hearth/internal/versions"
)

// fnv64 is a zero-allocation FNV-1a 64-bit hasher for UI memoization keys.
type fnv64 uint64

const (
	fnv64Offset fnv64 = 14695981039346656037
	fnv64Prime  fnv64 = 1099511628211
)

func newFNV64() fnv64 { return fnv64Offset }

func (h *fnv64) writeByte(b byte) {
	*h ^= fnv64(b)
	*h *= fnv64Prime
}

func (h *fnv64) writeString(s string) {
	for i := 0; i < len(s); i++ {
		*h ^= fnv64(s[i])
		*h *= fnv64Prime
	}
	h.writeByte(0xff)
}

func (h *fnv64) writeInt64(v int64) {
	u := uint64(v)
	for range 8 {
		*h ^= fnv64(byte(u))
		*h *= fnv64Prime
		u >>= 8
	}
}

func (h *fnv64) writeBool(b bool) {
	if b {
		h.writeByte(1)
	} else {
		h.writeByte(0)
	}
}

func hashStrings(ss []string) uint64 {
	if len(ss) == 0 {
		return 0
	}
	h := newFNV64()
	h.writeInt64(int64(len(ss)))
	for _, s := range ss {
		h.writeString(s)
	}
	return uint64(h)
}

func hashInstructionFile(h *fnv64, f projects.InstructionFile) {
	h.writeString(f.Path)
	h.writeBool(f.Exists)
	h.writeBool(f.Link)
	h.writeInt64(int64(len(f.Text)))
	if len(f.Text) > 0 {
		h.writeString(f.Text)
	}
}

func hashProjects(ps []projects.Project) uint64 {
	if len(ps) == 0 {
		return 0
	}
	h := newFNV64()
	h.writeInt64(int64(len(ps)))
	for i := range ps {
		p := &ps[i]
		h.writeString(p.Dir)
		h.writeInt64(p.Changed.UnixNano())
		h.writeInt64(int64(len(p.Installs)))
		for _, dir := range p.Installs {
			h.writeString(dir)
		}
		h.writeInt64(int64(len(p.Requirements)))
		for _, r := range p.Requirements {
			h.writeString(r.Tool)
			h.writeString(r.Want)
			h.writeString(r.File)
		}
		h.writeInt64(int64(len(p.Skills)))
		for _, sk := range p.Skills {
			h.writeString(sk.Name)
			h.writeString(sk.Dir)
			h.writeString(sk.Sum)
		}
		h.writeInt64(int64(len(p.MCP)))
		for _, sv := range p.MCP {
			h.writeString(sv.Name)
			h.writeString(sv.Agent)
			h.writeString(sv.Command)
			h.writeString(sv.File)
			h.writeBool(sv.Missing)
			h.writeBool(sv.PlainArgs)
			h.writeInt64(int64(len(sv.PlainEnv)))
			h.writeInt64(int64(len(sv.PlainHeaders)))
		}
		h.writeInt64(int64(len(p.Rules)))
		for _, r := range p.Rules {
			h.writeString(r.Agent)
			h.writeString(r.File)
			h.writeString(r.Rule)
			h.writeInt64(int64(r.Kind))
		}
		h.writeInt64(int64(len(p.Databases)))
		for _, db := range p.Databases {
			h.writeString(db.Kind)
			h.writeString(db.Service)
			h.writeString(db.File)
			h.writeInt64(int64(len(db.Ports)))
			for _, port := range db.Ports {
				h.writeString(port)
			}
		}
		hashInstructionFile(&h, p.Instructions.Agents)
		hashInstructionFile(&h, p.Instructions.Claude)
		hashInstructionFile(&h, p.Instructions.Gemini)
		hashInstructionFile(&h, p.Instructions.Copilot)
		hashInstructionFile(&h, p.Instructions.CursorLegacy)
		hashInstructionFile(&h, p.Instructions.Windsurf)
		h.writeInt64(int64(len(p.Instructions.CursorRules)))
		for _, r := range p.Instructions.CursorRules {
			hashInstructionFile(&h, r)
		}
	}
	return uint64(h)
}

func hashPackageUpdates(m map[string]inventory.PackageManager) uint64 {
	if len(m) == 0 {
		return 0
	}
	var acc uint64
	for path, pm := range m {
		h := newFNV64()
		h.writeString(path)
		h.writeString(pm.ID)
		h.writeString(pm.Name)
		h.writeInt64(int64(len(pm.Packages)))
		h.writeInt64(pm.UpdatesFetched.UnixNano())
		h.writeBool(pm.UpdatesKnown)
		h.writeBool(pm.ReasonsKnown)
		avail := 0
		for _, pkg := range pm.Packages {
			if pkg.Available != "" {
				avail++
			}
		}
		h.writeInt64(int64(avail))
		acc ^= uint64(h)
	}
	return acc ^ uint64(len(m))*uint64(fnv64Prime)
}

type snapshotSig struct {
	ptr          *inventory.Snapshot
	taken        int64
	tools        int
	agents       int
	skills       int
	mcp          int
	mcpErrs      int
	variables    int
	sessions     int
	terminalPath int
	guiPath      int
	appsAgent    string
	startup      *inventory.ShellStartup
}

func sigSnapshot(s *inventory.Snapshot) snapshotSig {
	if s == nil {
		return snapshotSig{}
	}
	return snapshotSig{
		ptr:          s,
		taken:        s.Taken.UnixNano(),
		tools:        len(s.Tools),
		agents:       len(s.Agents),
		skills:       len(s.Skills),
		mcp:          len(s.MCP),
		mcpErrs:      len(s.MCPErrs),
		variables:    len(s.Variables),
		sessions:     len(s.Sessions),
		terminalPath: len(s.TerminalPath),
		guiPath:      len(s.GUIPath),
		appsAgent:    s.AppsAgent,
		startup:      s.Startup,
	}
}

type issuesMemoKey struct {
	snapshot     snapshotSig
	projectsHash uint64
	projectsLen  int
	lists        issues.Lists
	minute       int64
}

type issuesMemo struct {
	valid bool
	key   issuesMemoKey
	items []issues.Issue
}

type updatesMemoKey struct {
	snapshot       snapshotSig
	projectsHash   uint64
	projectsLen    int
	lists          updates.Lists
	pkgUpdatesHash uint64
	pinnedHash     uint64
	ignoredHash    uint64
	miseChecking   bool
	appUpdate      bool
	hasBuildPlan   bool
	hasRunner      bool
	locale         string
	minute         int64
}

type updatesMemo struct {
	valid  bool
	key    updatesMemoKey
	groups []updateGroup
}

type candidatesMemoKey struct {
	snapshot     snapshotSig
	sizes        *inventory.Sizes
	node         *versions.Node
	projectsHash uint64
	projectsLen  int
	staleDays    int
	minMB        int
	excludeHash  uint64
	home         string
	minute       int64
}

type candidatesMemo struct {
	valid bool
	key   candidatesMemoKey
	items []cleanup.Candidate
}

type pkgTableMemoKey struct {
	snapshot       snapshotSig
	sizes          *inventory.Sizes
	pkgUpdatesHash uint64
	mgrPath        string
	mgrID          string
	pkgCount       int
	updatesFetched int64
	reasonsKnown   bool
	updatesKnown   bool
	scopeKey       string
	updatesOnly    bool
	view           int
	packageTab     int
	tapFilter      string
	depsFilter     int
	packageSort    int
	filter         string
	hasShell       bool
	hasBuildPlan   bool
}

type pkgTableMemo struct {
	valid          bool
	key            pkgTableMemoKey
	dependents     map[string][]string
	matched        []int
	selectableKeys []string
	hasPath        bool
	hasSize        bool
	hasUpgrade     bool
	hasRemove      bool
	hasStatus      bool
}
