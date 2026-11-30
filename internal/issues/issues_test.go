package issues

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/versions"
)

// abs makes a Unix path absolute on this OS too: on Windows it has no
// volume and would count as relative.
func abs(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return `C:` + filepath.FromSlash(p)
}

var now = time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)

func brew(v string, term, gui inventory.PathRank) inventory.Installation {
	return inventory.Installation{Tool: "node", Version: v, Path: "/opt/homebrew/bin/node", OnPath: term, InGUI: gui,
		Source: inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew"}}
}

func fnm(v string, term, gui inventory.PathRank) inventory.Installation {
	return inventory.Installation{Tool: "node", Version: v, Path: "/fnm/v" + v + "/bin/node", OnPath: term, InGUI: gui,
		Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "fnm"}}
}

// rooted is in with the folder its manager keeps it in.
func rooted(in inventory.Installation) inventory.Installation {
	in.Source.Root = "/fnm/v" + in.Version
	return in
}

func installer(v string, term inventory.PathRank) inventory.Installation {
	return inventory.Installation{Tool: "node", Version: v, Path: `C:\Program Files\nodejs\node.exe`, OnPath: term, InGUI: term,
		Source: inventory.Source{Kind: inventory.KindInstaller}}
}

func miseShim(term inventory.PathRank) inventory.Installation {
	return inventory.Installation{Tool: "node", Path: "/mise/shims/node", OnPath: term, InGUI: term,
		Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "mise", Shim: true}}
}

func mise(v string, def bool) inventory.Installation {
	return inventory.Installation{Tool: "node", Version: v, Path: "/mise/installs/node/" + v + "/bin/node", Default: def,
		Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "mise"}}
}

func withVersion(in inventory.Installation, v string) inventory.Installation {
	in.Version = v
	return in
}

func nodeSnap(ins ...inventory.Installation) *inventory.Snapshot {
	return &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "node", Installations: ins}}}
}

// nodeLines has Node 18 out of support at now, and 22 supported.
var slowStart = &inventory.ShellStartup{Shell: "zsh", Took: 1400 * time.Millisecond}

var nodeLines = &versions.Node{Lines: map[int]versions.Line{
	18: {LTS: time.Date(2022, 10, 25, 0, 0, 0, 0, time.UTC), End: time.Date(2025, 4, 30, 0, 0, 0, 0, time.UTC), Codename: "Hydrogen"},
	22: {LTS: time.Date(2024, 10, 29, 0, 0, 0, 0, time.UTC), End: time.Date(2027, 4, 30, 0, 0, 0, 0, time.UTC), Codename: "Jod"},
}}

// A refused Docker socket says what to do: join the group, or only sign
// in again when the user joined it already.
func TestDockerDenied(t *testing.T) {
	snap := func(c inventory.DockerContext) *inventory.Snapshot {
		c.Name, c.Status = "default", "unavailable"
		return &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "docker", Docker: &inventory.DockerState{Selected: "default", Contexts: []inventory.DockerContext{c}}}}}
	}
	for c, want := range map[inventory.DockerContext]Kind{
		{}:                           DockerUnavailable,
		{Denied: true}:               DockerDenied,
		{Denied: true, Joined: true}: DockerSignIn,
	} {
		got := Find(snap(c), nil, nil, time.Now())
		if len(got) != 1 || got[0].Kind != want {
			t.Errorf("%+v: %+v, want %s", c, got, want)
		}
	}
}

func TestFind(t *testing.T) {
	project := func(want string) []projects.Project {
		return []projects.Project{{Dir: "/src/app", Requirements: []projects.Requirement{{Tool: "node", Want: want, File: ".nvmrc"}}}}
	}
	tests := []struct {
		name     string
		snap     *inventory.Snapshot
		projects []projects.Project
		node     *versions.Node
		want     []Issue
	}{
		{name: "no scan yet"},
		{name: "one copy everywhere", snap: nodeSnap(brew("22.12.0", 1, 1)), node: nodeLines},

		{name: "duplicate on PATH", snap: nodeSnap(fnm("22.12.0", 2, 0), brew("23.6.0", 1, 1)),
			want: []Issue{{Kind: Duplicate, Severity: Warning, Tool: "node",
				Copies: []inventory.Installation{brew("23.6.0", 1, 1), fnm("22.12.0", 2, 0)}}}},
		{name: "manager's shim behind another copy runs its default",
			snap: nodeSnap(installer("26.13.0", 1), miseShim(2), mise("24.22.2", true)),
			want: []Issue{{Kind: Duplicate, Severity: Warning, Tool: "node",
				Copies: []inventory.Installation{installer("26.13.0", 1), withVersion(miseShim(2), "24.22.2")}}}},
		{name: "other copy only in a manager's directory", snap: nodeSnap(brew("22.12.0", 1, 1), fnm("20.18.1", 0, 0))},
		// With its folder known, a copy nothing runs or asks for is extra.
		{name: "extra version in a manager's directory", snap: nodeSnap(brew("22.12.0", 1, 1), rooted(fnm("20.18.1", 0, 0))),
			want: []Issue{{Kind: ExtraVersion, Severity: Info, Tool: "node", Copies: []inventory.Installation{rooted(fnm("20.18.1", 0, 0))}}}},
		{name: "npm in an extra Node's folder is Node's", snap: &inventory.Snapshot{Tools: []inventory.ToolState{
			{Tool: "node", Installations: []inventory.Installation{brew("22.12.0", 1, 1), rooted(fnm("20.18.1", 0, 0))}},
			{Tool: "npm", Installations: []inventory.Installation{func() inventory.Installation {
				in := rooted(fnm("20.18.1", 0, 0))
				in.Tool = "npm"
				return in
			}()}},
		}},
			want: []Issue{{Kind: ExtraVersion, Severity: Info, Tool: "node", Copies: []inventory.Installation{rooted(fnm("20.18.1", 0, 0))}}}},
		{name: "a project's version is no extra one", snap: nodeSnap(brew("22.12.0", 1, 1), rooted(fnm("20.18.1", 0, 0))), projects: project("20"),
			want: []Issue{{Kind: ProjectTerminal, Severity: Warning, Tool: "node", Project: "/src/app",
				Check: func() projects.Check {
					in := rooted(fnm("20.18.1", 0, 0))
					return projects.Check{Tool: "node", Want: "20", File: ".nvmrc", Installed: &in}
				}(),
				Copies: []inventory.Installation{brew("22.12.0", 1, 1)}}}},

		{name: "apps run another version", snap: nodeSnap(fnm("22.12.0", 1, 0), brew("23.6.0", 0, 1)),
			want: []Issue{{Kind: GUIDiffers, Severity: Warning, Tool: "node",
				Copies: []inventory.Installation{fnm("22.12.0", 1, 0), brew("23.6.0", 0, 1)}}}},
		// The system's own copy is on every computer.
		{name: "apps run the system's copy", snap: nodeSnap(fnm("22.12.0", 1, 0), func() inventory.Installation {
			in := brew("18.19.1", 0, 1)
			in.Source = inventory.Source{Kind: inventory.KindSystem}
			return in
		}()),
			want: []Issue{{Kind: GUIDiffers, Severity: Info, Tool: "node",
				Copies: []inventory.Installation{fnm("22.12.0", 1, 0), func() inventory.Installation {
					in := brew("18.19.1", 0, 1)
					in.Source = inventory.Source{Kind: inventory.KindSystem}
					return in
				}()}}}},
		// VS Code and JetBrains IDEs take the terminal's PATH themselves.
		{name: "apps do not find it", snap: nodeSnap(fnm("22.12.0", 1, 0)),
			want: []Issue{{Kind: GUIDiffers, Severity: Info, Tool: "node",
				Copies: []inventory.Installation{fnm("22.12.0", 1, 0)}}}},
		{name: "apps run the same version elsewhere", snap: nodeSnap(fnm("22.12.0", 1, 0), brew("22.12.0", 0, 1))},
		{name: "not in the terminal", snap: nodeSnap(brew("22.12.0", 0, 1))},

		{name: "project needs a version not installed", snap: nodeSnap(brew("22.12.0", 1, 1)), projects: project("20"),
			want: []Issue{{Kind: ProjectMissing, Severity: Warning, Tool: "node", Project: "/src/app",
				Check:  projects.Check{Tool: "node", Want: "20", File: ".nvmrc"},
				Copies: []inventory.Installation{brew("22.12.0", 1, 1)}}}},
		{name: "project's version installed, terminal runs another",
			snap: nodeSnap(brew("22.12.0", 1, 1), fnm("20.18.1", 0, 0)), projects: project("20"),
			want: []Issue{{Kind: ProjectTerminal, Severity: Warning, Tool: "node", Project: "/src/app",
				Check: func() projects.Check {
					in := fnm("20.18.1", 0, 0)
					return projects.Check{Tool: "node", Want: "20", File: ".nvmrc", Installed: &in}
				}(),
				Copies: []inventory.Installation{brew("22.12.0", 1, 1)}}}},
		{name: "project's version runs", snap: nodeSnap(brew("22.12.0", 1, 1)), projects: project("22")},
		{name: "project's tool not checked", snap: &inventory.Snapshot{}, projects: project("20")},

		{name: "terminal runs a version out of support", snap: nodeSnap(brew("18.20.4", 1, 1)), node: nodeLines,
			want: []Issue{{Kind: Unsupported, Severity: Warning, Tool: "node",
				Copies: []inventory.Installation{brew("18.20.4", 1, 1)}}}},
		{name: "a version out of support is only installed",
			snap: nodeSnap(brew("22.12.0", 1, 1), fnm("18.20.4", 0, 0)), node: nodeLines,
			want: []Issue{{Kind: Unsupported, Severity: Info, Tool: "node",
				Copies: []inventory.Installation{fnm("18.20.4", 0, 0)}}}},
		{name: "support not known", snap: nodeSnap(brew("18.20.4", 1, 1))},

		{name: "current folder on PATH",
			snap: &inventory.Snapshot{TerminalPath: []inventory.PathEntry{{Dir: abs("/usr/bin")}, {Dir: "."}, {Dir: ""}}, GUIPath: []inventory.PathEntry{{Dir: "."}}},
			want: []Issue{{Kind: PathCurrentDir, Severity: Warning, Dirs: []string{".", ""}}}},
		{name: "missing directory on PATH",
			snap: &inventory.Snapshot{TerminalPath: []inventory.PathEntry{{Dir: abs("/usr/bin")}, {Dir: abs("/opt/gone"), Missing: true}}, GUIPath: []inventory.PathEntry{{Dir: abs("/opt/gone"), Missing: true}}},
			want: []Issue{{Kind: PathMissing, Severity: Info, Dirs: []string{abs("/opt/gone")}}}},
		{name: "duplicate directory on PATH",
			snap: &inventory.Snapshot{TerminalPath: []inventory.PathEntry{
				{Dir: abs("/opt/homebrew/bin"), Sources: []inventory.PathSource{{File: "/h/.zprofile", Line: 1}}},
				{Dir: abs("/usr/bin")},
				{Dir: abs("/opt/homebrew/bin"), Sources: []inventory.PathSource{{File: "/h/.zshrc", Line: 4}}},
			}},
			want: []Issue{{Kind: PathDuplicate, Severity: Info, Dirs: []string{abs("/opt/homebrew/bin")}}}},
		{name: "system repeat on PATH ignored",
			snap: &inventory.Snapshot{TerminalPath: []inventory.PathEntry{
				{Dir: abs("/opt/homebrew/bin"), Sources: []inventory.PathSource{{File: "/h/.zprofile", Line: 1}}},
				{Dir: abs("/opt/homebrew/bin"), Sources: []inventory.PathSource{{File: "/etc/paths.d/homebrew", Line: 1}}},
			}}},
		{name: "npm's global prefix before the first global install", snap: &inventory.Snapshot{TerminalPath: []inventory.PathEntry{
			{Dir: `C:\Users\Ann\AppData\Roaming\npm`, Missing: true}}}},
		{name: "dotnet's tools before the first tool install", snap: &inventory.Snapshot{TerminalPath: []inventory.PathEntry{
			{Dir: "/home/ann/.dotnet/tools", Missing: true},
			{Dir: `C:\Users\Ann\.dotnet\tools`, Missing: true}}}},
		{name: "slow shell start", snap: &inventory.Snapshot{Startup: slowStart},
			want: []Issue{{Kind: SlowStartup, Severity: Warning, Startup: slowStart}}},
		{name: "shell starts in under a second", snap: &inventory.Snapshot{Startup: &inventory.ShellStartup{Shell: "zsh", Took: 900 * time.Millisecond}}},
		{name: "PATH in order", snap: &inventory.Snapshot{TerminalPath: []inventory.PathEntry{{Dir: abs("/usr/bin")}}, GUIPath: []inventory.PathEntry{{Dir: abs("/usr/bin")}}}},
		{name: "unexpanded Windows PATH placeholders are missing, not current dir",
			snap: &inventory.Snapshot{TerminalPath: []inventory.PathEntry{
				{Dir: "%NVM_HOME%", Missing: true},
				{Dir: "%NVM_SYMLINK%", Missing: true},
			}},
			want: []Issue{{Kind: PathMissing, Severity: Info, Dirs: []string{"%NVM_HOME%", "%NVM_SYMLINK%"}}}},

		{name: "tool that failed to check",
			snap: &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "node", Err: "timeout",
				Installations: []inventory.Installation{fnm("22.12.0", 1, 0), brew("23.6.0", 2, 0)}}}}},
	}
	for _, tt := range tests {
		got := Find(tt.snap, tt.projects, tt.node, now)
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", tt.name, got, tt.want)
		}
	}
}

func TestSkillIssues(t *testing.T) {
	path := func(p string, agents ...string) inventory.SkillPath {
		return inventory.SkillPath{Path: p, Agents: agents}
	}
	skill := func(name, dir, sum string, paths ...inventory.SkillPath) inventory.Skill {
		return inventory.Skill{Name: name, Dir: dir, Sum: sum, Paths: paths}
	}
	claudePDF := skill("pdf", "/h/.claude/skills/pdf", "a", path("/h/.claude/skills/pdf", "claude"))
	sharedPDF := skill("pdf", "/h/.agents/skills/pdf", "a", path("/h/.agents/skills/pdf", "codex"))
	otherPDF := skill("pdf", "/h/.agents/skills/pdf", "b", path("/h/.agents/skills/pdf", "codex"))
	linked := skill("plan", "/h/.agents/skills/plan", "c",
		path("/h/.claude/skills/plan", "claude", "cursor"), path("/h/.agents/skills/plan", "codex", "cursor"))
	broken := inventory.Skill{Name: "pdf", Dir: "/gone", Broken: true, Paths: []inventory.SkillPath{path("/h/.claude/skills/pdf", "claude")}}
	tests := []struct {
		name   string
		skills []inventory.Skill
		want   []Issue
	}{
		{name: "one copy", skills: []inventory.Skill{claudePDF}},
		{name: "same copies", skills: []inventory.Skill{claudePDF, sharedPDF},
			want: []Issue{{Kind: SkillCopies, Severity: Info, Skills: []inventory.Skill{claudePDF, sharedPDF}}}},
		{name: "copies differ", skills: []inventory.Skill{claudePDF, otherPDF},
			want: []Issue{{Kind: SkillDiffers, Severity: Warning, Skills: []inventory.Skill{claudePDF, otherPDF}}}},
		{name: "broken link is no copy", skills: []inventory.Skill{claudePDF, broken}},
		{name: "one folder by two paths", skills: []inventory.Skill{linked}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Find(&inventory.Snapshot{Skills: tt.skills}, nil, nil, now); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// A project's skills are compared among themselves, not with the user's.
func TestProjectSkillIssues(t *testing.T) {
	user := inventory.Skill{Name: "pdf", Dir: "/h/.agents/skills/pdf", Sum: "a"}
	mine := inventory.Skill{Name: "pdf", Dir: "/src/app/.agents/skills/pdf", Sum: "b", Project: "/src/app"}
	mine2 := inventory.Skill{Name: "pdf", Dir: "/src/app/.claude/skills/pdf", Sum: "b", Project: "/src/app"}
	snap := &inventory.Snapshot{Skills: []inventory.Skill{user}}
	if got := Find(snap, []projects.Project{{Dir: "/src/app", Skills: []inventory.Skill{mine}}}, nil, now); len(got) != 0 {
		t.Errorf("user and project: %+v", got)
	}
	got := Find(snap, []projects.Project{{Dir: "/src/app", Skills: []inventory.Skill{mine, mine2}}}, nil, now)
	want := []Issue{{Kind: SkillCopies, Severity: Info, Project: "/src/app", Skills: []inventory.Skill{mine, mine2}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestMCPMissing(t *testing.T) {
	server := func(name, agent, command, project string, missing, disabled bool) inventory.MCPServer {
		return inventory.MCPServer{Name: name, Agent: agent, Transport: "stdio", Command: command,
			Project: project, Missing: missing, Disabled: disabled}
	}
	found := server("github", "claude", "docker", "", false, false)
	gone := server("github", "claude", "docker", "", true, false)
	goneCursor := server("github", "cursor", "docker", "", true, false)
	goneUvx := server("fs", "codex", "uvx", "", true, false)
	off := server("pg", "codex", "pg-mcp", "", true, true)
	inProject := server("tool", "claude", "./bin/tool", "/src/app", true, false)
	tests := []struct {
		name    string
		user    []inventory.MCPServer
		project []inventory.MCPServer
		want    []Issue
	}{
		{name: "command found", user: []inventory.MCPServer{found}},
		{name: "turned off", user: []inventory.MCPServer{off}},
		{name: "one issue a command", user: []inventory.MCPServer{gone, goneUvx, goneCursor},
			want: []Issue{
				{Kind: MCPMissing, Severity: Warning, MCP: []inventory.MCPServer{gone, goneCursor}},
				{Kind: MCPMissing, Severity: Warning, MCP: []inventory.MCPServer{goneUvx}},
			}},
		{name: "project", project: []inventory.MCPServer{inProject},
			want: []Issue{{Kind: MCPMissing, Severity: Warning, Project: "/src/app", MCP: []inventory.MCPServer{inProject}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ps := []projects.Project{{Dir: "/src/app", MCP: tt.project}}
			if got := Find(&inventory.Snapshot{MCP: tt.user}, ps, nil, now); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// A secret written out is an issue a server, of the user's or a
// project's, turned off too; an agent's settings with one are another.
func TestPlainSecrets(t *testing.T) {
	plain := inventory.MCPServer{Name: "github", Agent: "claude", PlainEnv: []string{"GITHUB_TOKEN"}}
	off := inventory.MCPServer{Name: "linear", Agent: "codex", PlainArgs: true, Disabled: true}
	clean := inventory.MCPServer{Name: "fs", Agent: "codex", Env: []string{"GITHUB_TOKEN"}}
	inProject := inventory.MCPServer{Name: "db", Agent: "claude", Project: "/src/app", PlainHeaders: []string{"Authorization"}}
	snap := &inventory.Snapshot{
		MCP:    []inventory.MCPServer{plain, clean, off},
		Agents: []inventory.Agent{{ID: "claude", PlainEnv: []string{"ANTHROPIC_API_KEY"}}, {ID: "codex"}},
	}
	got := Find(snap, []projects.Project{{Dir: "/src/app", MCP: []inventory.MCPServer{inProject}}}, nil, now)
	want := []Issue{
		{Kind: PlainSecret, Severity: Warning, MCP: []inventory.MCPServer{plain}},
		{Kind: PlainSecret, Severity: Warning, MCP: []inventory.MCPServer{off}},
		{Kind: SettingsSecret, Severity: Warning, Agent: &snap.Agents[0]},
		{Kind: PlainSecret, Severity: Warning, Project: "/src/app", MCP: []inventory.MCPServer{inProject}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// A risky rule of an agent found is worth knowing, the user's and a
// project's; others, and those of an agent not found, are no issue.
func TestAgentUnasked(t *testing.T) {
	bypass := inventory.AgentRule{Agent: "claude", Kind: inventory.RuleMode, Rule: "defaultMode: bypassPermissions", Risky: true}
	safe := inventory.AgentRule{Agent: "claude", Kind: inventory.RuleAllow, Rule: "Bash(npm run *)"}
	gone := inventory.AgentRule{Agent: "cursor", Kind: inventory.RuleMode, Rule: "approvalMode: unrestricted", Risky: true}
	shell := inventory.AgentRule{Agent: "claude", Kind: inventory.RuleAllow, Rule: "Bash", Risky: true, Project: "/src/app"}
	snap := &inventory.Snapshot{Agents: []inventory.Agent{
		{ID: "claude", Installations: []inventory.Installation{{Path: "/bin/claude"}}, Rules: []inventory.AgentRule{bypass, safe}},
		{ID: "cursor", Rules: []inventory.AgentRule{gone}},
	}}
	got := Find(snap, []projects.Project{{Dir: "/src/app", Rules: []inventory.AgentRule{shell}}}, nil, now)
	want := []Issue{
		{Kind: AgentUnasked, Severity: Info, Rule: &snap.Agents[0].Rules[0]},
		{Kind: AgentUnasked, Severity: Info, Project: "/src/app", Rule: &shell},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// A Store stub on PATH is no duplicate: it is its own issue, a warning
// when it comes first and something needs the tool.
func TestStubOnPath(t *testing.T) {
	stub := func(rank inventory.PathRank) inventory.Installation {
		return inventory.Installation{Tool: "python", Path: `C:\Users\Ann\AppData\Local\Microsoft\WindowsApps\python.exe`, OnPath: rank, Stub: true}
	}
	real := inventory.Installation{Tool: "python", Version: "3.13.1", Path: `C:\Python313\python.exe`, OnPath: 1, InGUI: 1}
	for _, tt := range []struct {
		name string
		ins  []inventory.Installation
		ps   []projects.Project
		want Severity
	}{
		{"behind a Python", []inventory.Installation{real, stub(2)}, nil, Info},
		{"first, nothing needs it", []inventory.Installation{stub(1)}, nil, Info},
		{"first, a project needs it", []inventory.Installation{stub(1)}, []projects.Project{{Dir: "/p", Requirements: []projects.Requirement{{Tool: "python", Want: "3.13"}}}}, Warning},
		{"first, hiding a Python", []inventory.Installation{stub(1), func() inventory.Installation { r := real; r.OnPath = 2; return r }()}, nil, Warning},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "python", Installations: tt.ins}}}
			var got []Issue
			for _, is := range Find(s, tt.ps, nil, now) {
				if is.Kind == Duplicate {
					t.Errorf("the stub counts as a duplicate: %+v", is)
				}
				if is.Kind == StubOnPath {
					got = append(got, is)
				}
			}
			if len(got) != 1 || got[0].Severity != tt.want || !got[0].Copies[0].Stub {
				t.Errorf("got %+v", got)
			}
		})
	}
}

// Under mise activate the terminal finds mise's install folder, then its
// shims: one copy. npm in the folder of that node has Node's issues only.
func TestMiseActivateCopies(t *testing.T) {
	mise := func(tool, path string, term inventory.PathRank, shim bool) inventory.Installation {
		return inventory.Installation{Tool: tool, Version: "22.23.4", Path: path, OnPath: term,
			Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "mise", Shim: shim}}
	}
	bin := "/mise/installs/node/22/bin/"
	snap := &inventory.Snapshot{Tools: []inventory.ToolState{
		{Tool: "node", Installations: []inventory.Installation{mise("node", bin+"node", 1, false), mise("node", "/mise/shims/node", 2, true)}},
		{Tool: "npm", Installations: []inventory.Installation{mise("npm", bin+"npm", 1, false), mise("npm", "/mise/shims/npm", 2, true)}},
	}}
	got := Find(snap, nil, nil, now)
	if len(got) != 1 || got[0].Kind != GUIDiffers || got[0].Tool != "node" {
		t.Fatalf("issues %+v", got)
	}
}

func TestInstructionDiffers(t *testing.T) {
	ps := []projects.Project{
		{Dir: "/projects/different", Instructions: projects.Instructions{Agents: projects.InstructionFile{Text: "Build"}, Claude: projects.InstructionFile{Text: "Test"}}},
		{Dir: "/projects/missing"},
		{Dir: "/projects/linked", Instructions: projects.Instructions{Agents: projects.InstructionFile{Text: "Build"}, Claude: projects.InstructionFile{Text: "@AGENTS.md"}}},
	}
	got := Find(&inventory.Snapshot{}, ps, nil, time.Now())
	if len(got) != 1 || got[0].Kind != InstructionDiffers || got[0].Severity != Info || got[0].Project != ps[0].Dir {
		t.Fatalf("issues: %+v", got)
	}
}

func TestUnsupportedLanguages(t *testing.T) {
	now := time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)
	lists := Lists{
		Python: &versions.Python{Lines: []versions.Cycle{
			{Cycle: "3.13", Latest: "3.13.9", End: time.Date(2029, 10, 31, 0, 0, 0, 0, time.UTC)},
			{Cycle: "3.8", Latest: "3.8.20", EOL: true},
		}},
		PHP: &versions.PHP{Lines: []versions.Cycle{
			{Cycle: "8.4", Latest: "8.4.14", End: time.Date(2028, 12, 31, 0, 0, 0, 0, time.UTC)},
			{Cycle: "8.0", Latest: "8.0.30", End: time.Date(2023, 11, 26, 0, 0, 0, 0, time.UTC)},
		}},
		Ruby: &versions.Ruby{Lines: []versions.Cycle{
			{Cycle: "3.4", Latest: "3.4.5", End: time.Date(2028, 3, 31, 0, 0, 0, 0, time.UTC)},
			{Cycle: "2.6", Latest: "2.6.10", End: time.Date(2022, 3, 31, 0, 0, 0, 0, time.UTC)},
		}},
		Java: &versions.Java{Lines: []versions.Cycle{
			{Cycle: "21", Latest: "21.0.9", End: time.Date(2029, 9, 30, 0, 0, 0, 0, time.UTC)},
			{Cycle: "8", Latest: "8.0.432", End: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		}},
		Rust: &versions.Rust{Lines: []versions.Cycle{
			{Cycle: "1.90", Latest: "1.90.0", End: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)},
			{Cycle: "1.89", Latest: "1.89.1", End: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)},
			{Cycle: "1.75", Latest: "1.75.0", EOL: true},
		}},
		Dotnet: &versions.Dotnet{Lines: []versions.DotnetLine{
			{Version: "8.0.404", Support: "lts", Phase: "active", End: "2026-11-10"},
			{Version: "6.0.428", Support: "lts", Phase: "eol", End: "2024-11-12"},
		}},
	}
	vm := func(tool, version, path string) inventory.Installation {
		return inventory.Installation{
			Tool: tool, Version: version, Path: path, OnPath: 1, InGUI: 1,
			Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "mise"},
		}
	}
	for _, tc := range []struct {
		name string
		tool string
		in   inventory.Installation
		want bool
	}{
		{"python eol", "python", vm("python", "3.8.20", "/mise/py/3.8/bin/python"), true},
		{"python supported", "python", vm("python", "3.13.5", "/mise/py/3.13/bin/python"), false},
		{"php eol", "php", vm("php", "8.0.30", "/mise/php/8.0/bin/php"), true},
		{"ruby eol mise", "ruby", vm("ruby", "2.6.10", "/mise/ruby/2.6/bin/ruby"), true},
		{"ruby system macOS skipped", "ruby", inventory.Installation{
			Tool: "ruby", Version: "2.6.10", Path: "/usr/bin/ruby", OnPath: 1, InGUI: 1,
			Source: inventory.Source{Kind: inventory.KindSystem},
		}, false},
		{"java 1.8 eol", "java", vm("java", "1.8.0_392", "/mise/java/8/bin/java"), true},
		{"java 21 supported", "java", vm("java", "21.0.9", "/mise/java/21/bin/java"), false},
		{"rust previous minor skipped", "rust", vm("rust", "1.89.1", "/rustup/1.89/bin/rustc"), false},
		{"rust stable eol", "rust", vm("rust", "1.75.0", "/rustup/1.75/bin/rustc"), true},
		{"rust nightly skipped", "rust", inventory.Installation{
			Tool: "rust", Version: "1.75.0-nightly", Path: "/rustup/nightly/bin/rustc", OnPath: 1, InGUI: 1,
			Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "rustup"},
			Rust:   &inventory.RustToolchain{Name: "nightly-aarch64-apple-darwin"},
		}, false},
		{"dotnet eol", "dotnet", vm("dotnet", "6.0.400", "/dotnet/6/dotnet"), true},
		{"dotnet active", "dotnet", vm("dotnet", "8.0.100", "/dotnet/8/dotnet"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap := &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: tc.tool, Installations: []inventory.Installation{tc.in}}}}
			var found bool
			for _, is := range FindWithLists(snap, nil, lists, now) {
				if is.Kind == Unsupported {
					found = true
				}
			}
			if found != tc.want {
				t.Errorf("Unsupported found=%v, want %v", found, tc.want)
			}
		})
	}
}

func TestDuplicateFallsToSystem(t *testing.T) {
	// pyenv shim in system mode delegates to Homebrew's python3: not a duplicate.
	snap := &inventory.Snapshot{Tools: []inventory.ToolState{{
		Tool: "python",
		Installations: []inventory.Installation{
			{Tool: "python", Path: "/Users/dev/.pyenv/shims/python3", OnPath: 1, Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "pyenv", Shim: true}},
			{Tool: "python", Version: "3.14.2", Path: "/opt/homebrew/bin/python3", OnPath: 2, InGUI: 1, Source: inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew"}},
		},
	}}}
	for _, is := range Find(snap, nil, nil, time.Now()) {
		if is.Kind == Duplicate {
			t.Fatalf("unexpected Duplicate issue for pyenv system shim: %+v", is)
		}
	}
	// When pyenv has a global default set, the shim shadows Homebrew's copy: still a duplicate.
	snap.Tools[0].Installations = append(snap.Tools[0].Installations, inventory.Installation{
		Tool: "python", Version: "3.12.9", Path: "/Users/dev/.pyenv/versions/3.12.9/bin/python3", Default: true,
		Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "pyenv"},
	})
	var dup bool
	for _, is := range Find(snap, nil, nil, time.Now()) {
		if is.Kind == Duplicate {
			dup = true
		}
	}
	if !dup {
		t.Fatal("expected Duplicate issue when pyenv has a default version shadowing brew")
	}
}
