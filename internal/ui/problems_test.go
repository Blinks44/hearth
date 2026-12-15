package ui

import (
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/issues"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/locales"
)

func openProblems(t *testing.T, a *App) *ui.Tester {
	t.Helper()
	a.Home = home
	a.router.Push(problemsPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	return tt
}

// Before the first scan the page waits for it; without issues it says
// there are none.
func TestProblemsEmpty(t *testing.T) {
	a := NewApp()
	tt := openProblems(t, a)
	hasTexts(t, tt, "Hearth compares the projects' versions with what is installed and checks PATH.")
	a.Snapshot = calmSnapshot()
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, "No issues found. Hearth checks again when project files and shell settings change.")
	if tt.HasText("Important · worth fixing") {
		t.Errorf("a group without issues: %q", tt.Texts())
	}
}

// One issue shows whole, with its fix and the page it lives on; the
// sidebar counts it.
func TestProblemsOne(t *testing.T) {
	a := NewApp()
	a.Snapshot = calmSnapshot()
	a.Projects = []projects.Project{testProjects()[1]}
	tt := openProblems(t, a)
	hasTexts(t, tt, "Important · worth fixing", "legacy-admin needs Node 18",
		".nvmrc asks for Node 18, and no installed copy fits. Until it is installed, the project may not build or run.", "Open")
	if tt.HasText("For information · safe to leave") {
		t.Errorf("the info group without info: %q", tt.Texts())
	}
	if err := tt.Click("Open"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if want := projectPath(home + "/work/legacy-admin"); a.router.Location() != want {
		t.Errorf("Open went to %q, want %q", a.router.Location(), want)
	}
}

// Many issues show all, warnings first, by area in the tabs and by the
// filter.
func TestProblemsMany(t *testing.T) {
	a := NewApp()
	a.Snapshot = calmSnapshot()
	a.Snapshot.TerminalPath = []inventory.PathEntry{{Dir: filepath.Join(t.TempDir(), "gone"), Missing: true}}
	legacy := testProjects()[1]
	for i := range 10 {
		p := legacy
		p.Dir = fmt.Sprintf("%s/work/app-%d", home, i)
		a.Projects = append(a.Projects, p)
	}
	tt := openProblems(t, a)
	screenshot(t, tt, "problems")
	hasTexts(t, tt, "Important · worth fixing", "For information · safe to leave",
		"app-0 needs Node 18", "app-9 needs Node 18", "PATH lists folders that do not exist")
	warnings, _ := tt.Find("Important · worth fixing")
	info, _ := tt.Find("For information · safe to leave")
	if info.Y <= warnings.Y {
		t.Errorf("information at %v before warnings at %v", info.Y, warnings.Y)
	}
	// The sidebar's item counts them all.
	if !tt.HasText("11") {
		t.Errorf("no count of 11 issues: %q", tt.Texts())
	}

	if err := tt.Click("PATH"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("app-0 needs Node 18") || !tt.HasText("PATH lists folders that do not exist") {
		t.Errorf("the PATH tab: %q", tt.Texts())
	}
	a.problemsTab = 0
	a.problemsFilter = "app-3"
	a.NotifyAll()
	tt.Frame()
	if !tt.HasText("app-3 needs Node 18") || tt.HasText("app-4 needs Node 18") {
		t.Errorf("filtered by app-3: %q", tt.Texts())
	}
	a.problemsFilter = "nothing like it"
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, "No matching issues.")
}

// What is only worth knowing, as tools apps do not find, counts nowhere
// but its group, and hides for good: the choice is saved, and Show hidden
// brings it back.
func TestProblemsHide(t *testing.T) {
	a := NewApp()
	a.Snapshot = calmSnapshot()
	ts := &a.Snapshot.Tools[0]
	for i := range ts.Installations {
		ts.Installations[i].InGUI = 0
	}
	saved := 0
	a.OnSettings = func() { saved++ }
	tt := openProblems(t, a)
	hasTexts(t, tt, "For information · safe to leave", "Apps outside the terminal do not see Node")
	// The sidebar's Issues item comes with no count.
	if texts := tt.Texts(); !slices.Contains(texts, "Issues") || texts[slices.Index(texts, "Issues")+1] != "Updates" {
		t.Errorf("the sidebar counts an issue only worth knowing: %q", texts)
	}
	if err := tt.Click("Hide"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if saved != 1 || len(a.Hidden) != 1 || tt.HasText("Apps outside the terminal do not see Node") {
		t.Fatalf("saved %d, hidden %q: %q", saved, a.Hidden, tt.Texts())
	}
	hasTexts(t, tt, "1 hidden item")
	if err := tt.Click("Show hidden"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "Hidden", "Apps outside the terminal do not see Node", "Hide hidden", "Restore all")
	if err := tt.Click("Restore"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if saved != 2 || len(a.Hidden) != 0 || !tt.HasText("Apps outside the terminal do not see Node") {
		t.Errorf("saved %d, hidden %q: %q", saved, a.Hidden, tt.Texts())
	}
}

func TestProblemsHideWarningAndSelectiveRestore(t *testing.T) {
	a := NewApp()
	a.Snapshot = nodeSnapshot()
	a.Projects = []projects.Project{testProjects()[1]}
	a.Snapshot.TerminalPath = []inventory.PathEntry{{Dir: filepath.Join(t.TempDir(), "gone"), Missing: true, Sources: []inventory.PathSource{{File: filepath.Join(home, ".zshrc"), Line: 1}}}}
	saved := 0
	a.OnSettings = func() { saved++ }
	tt := openProblems(t, a)
	// Hide both the first Warning ("Node: 2 copies on PATH") and the next Warning ("Node differs outside the terminal").
	hasTexts(t, tt, "Node: 2 copies on PATH", "legacy-admin needs Node 18", "PATH lists folders that do not exist")
	if err := tt.Click("Hide"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if len(a.Hidden) != 1 || tt.HasText("Node: 2 copies on PATH") {
		t.Fatalf("warning not hidden: hidden=%q texts=%q", a.Hidden, tt.Texts())
	}
	if err := tt.Click("Hide"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if saved != 2 || len(a.Hidden) != 2 {
		t.Fatalf("expected 2 hidden issues, got saved=%d hidden=%q", saved, a.Hidden)
	}
	// Expand hidden list and restore only the first hidden item.
	if err := tt.Click("Show hidden"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "2 hidden items", "Hidden", "Restore all")
	screenshot(t, tt, "s13-04-problems-hidden-1280")
	ttNarrow := ui.NewTester(a.View, 1000, 680)
	ttNarrow.Advance(time.Second)
	screenshot(t, ttNarrow, "s13-04-problems-hidden-1000")
	if err := tt.Click("Restore"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if len(a.Hidden) != 1 {
		t.Fatalf("expected 1 remaining hidden item after selective restore, got %q", a.Hidden)
	}
	// Restore all brings the remaining hidden item back.
	if err := tt.Click("Restore all"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if len(a.Hidden) != 0 {
		t.Fatalf("expected 0 hidden items after Restore all, got %q", a.Hidden)
	}
	hasTexts(t, tt, "Node: 2 copies on PATH", "legacy-admin needs Node 18", "PATH lists folders that do not exist")
}

func TestHiddenInfoExcludedFromOverviewAndSidebar(t *testing.T) {
	a := NewApp()
	a.Snapshot = calmSnapshot()
	srcFile := filepath.Join(home, ".zshrc")
	if runtime.GOOS == "windows" {
		srcFile = ops.UserPathName
	}
	a.Snapshot.TerminalPath = []inventory.PathEntry{{Dir: filepath.Join(t.TempDir(), "gone"), Missing: true, Sources: []inventory.PathSource{{File: srcFile, Line: 1}}}}
	a.PlanPath = func([]inventory.PathEntry, []string, func(ops.Plan, error)) {}
	tt := openProblems(t, a)
	hasTexts(t, tt, "PATH lists folders that do not exist")
	// Before hiding, the fixable Info issue counts in the sidebar badge.
	if texts := tt.Texts(); slices.Index(texts, "Issues") < 0 || texts[slices.Index(texts, "Issues")+1] != "1" {
		t.Fatalf("expected sidebar badge 1 before hiding: %q", texts)
	}
	if err := tt.Click("Hide"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	// After hiding, the sidebar badge clears and Overview shows Everything is in order.
	a.router.Push(overview.path)
	a.NotifyAll()
	tt.Advance(time.Second)
	hasTexts(t, tt, "Everything is in order", "0", "worth fixing")
	if texts := tt.Texts(); slices.Index(texts, "Issues") < 0 || texts[slices.Index(texts, "Issues")+1] != "Updates" {
		t.Errorf("hidden issue still counted in sidebar: %q", texts)
	}
}

func TestProblemCountsMatchAcrossOverviewSidebarAndProblems(t *testing.T) {
	a := NewApp()
	a.Snapshot = calmSnapshot()
	// Non-fixable Info: apps outside terminal do not see Node (InGUI = 0).
	a.Snapshot.Tools[0].Installations[0].InGUI = 0
	// Fixable Info: missing PATH directory with a known source file.
	srcFile := filepath.Join(home, ".zshrc")
	if runtime.GOOS == "windows" {
		srcFile = ops.UserPathName
	}
	a.Snapshot.TerminalPath = []inventory.PathEntry{{
		Dir:     filepath.Join(t.TempDir(), "gone"),
		Missing: true,
		Sources: []inventory.PathSource{{File: srcFile, Line: 1}},
	}}
	// Warning: project requires missing Node 18.
	a.Projects = []projects.Project{testProjects()[1]}
	a.PlanPath = func([]inventory.PathEntry, []string, func(ops.Plan, error)) {}

	// 1. Overview & Sidebar must both report 2 actionable issues (Warning + fixable Info), not 1 or 3.
	tt := openOverview(t, a)
	if texts := tt.Texts(); slices.Index(texts, "Issues") < 0 || texts[slices.Index(texts, "Issues")+1] != "2" {
		t.Fatalf("sidebar badge on Overview != 2: %q", texts)
	}
	hasTexts(t, tt, "Almost ready", "2", "worth fixing")

	// 2. Problems page must place both actionable issues in Important (2) and the non-fixable Info in For information (1).
	a.router.Push(problemsPage)
	a.NotifyAll()
	tt.Advance(time.Second)
	hasTexts(t, tt, "Important · worth fixing", "For information · safe to leave",
		"legacy-admin needs Node 18", "PATH lists folders that do not exist", "Apps outside the terminal do not see Node")
	pathPos, okP := tt.Find("PATH lists folders that do not exist")
	infoHdr, okI := tt.Find("For information · safe to leave")
	guiPos, okG := tt.Find("Apps outside the terminal do not see Node")
	if !okP || !okI || !okG {
		t.Fatalf("missing expected issue positions: %v %v %v", okP, okI, okG)
	}
	if pathPos.Y >= infoHdr.Y {
		t.Errorf("fixable PATH issue (%v) appeared below For information header (%v)", pathPos.Y, infoHdr.Y)
	}
	if guiPos.Y <= infoHdr.Y {
		t.Errorf("non-fixable Info issue (%v) appeared above For information header (%v)", guiPos.Y, infoHdr.Y)
	}
	if texts := tt.Texts(); slices.Index(texts, "Important · worth fixing") < 0 || texts[slices.Index(texts, "Important · worth fixing")+1] != "2" {
		t.Fatalf("Problems Important section count != 2: %q", texts)
	}
	if texts := tt.Texts(); slices.Index(texts, "For information · safe to leave") < 0 || texts[slices.Index(texts, "For information · safe to leave")+1] != "1" {
		t.Fatalf("Problems For information section count != 1: %q", texts)
	}
}

func TestProblemsSeverityFilterBulkFixAndGroupRestore(t *testing.T) {
	a := NewApp()
	a.Snapshot = calmSnapshot()
	// Non-fixable Info issue.
	a.Snapshot.Tools[0].Installations[0].InGUI = 0
	// Two fixable issues: missing PATH dir + Docker engine unavailable.
	srcFile := filepath.Join(home, ".zshrc")
	if runtime.GOOS == "windows" {
		srcFile = ops.UserPathName
	}
	a.Snapshot.TerminalPath = []inventory.PathEntry{{
		Dir:     filepath.Join(t.TempDir(), "gone"),
		Missing: true,
		Sources: []inventory.PathSource{{File: srcFile, Line: 1}},
	}}
	a.Snapshot.Tools = append(a.Snapshot.Tools, inventory.ToolState{
		Tool: "docker",
		Installations: []inventory.Installation{{
			Tool: "docker", Version: "28.0.1", Path: "/usr/local/bin/docker", OnPath: 1, InGUI: 1,
		}},
		Docker: &inventory.DockerState{
			Selected: "desktop-linux",
			Contexts: []inventory.DockerContext{{Name: "desktop-linux", Engine: "Docker Desktop", Endpoint: "unix:///tmp/docker.sock", Local: true, Status: "unavailable"}},
			Engines:  []inventory.DockerEngine{{Name: "Docker Desktop", Path: "/Applications/Docker.app"}},
		},
	})
	// Two missing MCP commands -> grouped under "mcp-missing".
	a.Snapshot.MCP = []inventory.MCPServer{
		{Name: "a", Agent: "claude", Transport: "stdio", Command: "bin-a", Missing: true},
		{Name: "b", Agent: "codex", Transport: "stdio", Command: "bin-b", Missing: true},
	}
	a.PlanPath = func(_ []inventory.PathEntry, _ []string, done func(ops.Plan, error)) {
		done(ops.Plan{
			Title:   "Clean PATH",
			Steps:   []ops.Step{{Argv: []string{"echo", "path"}}},
			Changes: []string{"Removed stale PATH entry"},
		}, nil)
	}
	tt := openProblems(t, a)

	// Bulk Fix button clarifies that 2 of the 4 visible issues can be fixed automatically.
	if err := tt.Click(locales.ProblemsBulkFixOf(2, 4)); err != nil {
		t.Fatalf("click Bulk Fix: %v (texts=%q)", err, tt.Texts())
	}
	tt.Frame()
	if a.op == nil || len(a.op.plan.Steps) < 2 {
		t.Fatalf("expected merged bulk fix plan with >= 2 steps, got %+v", a.op)
	}
	a.op = nil
	a.NotifyAll()
	tt.Frame()

	// Severity filter: Info hides Important issues, Important hides Info issues.
	a.problemsSeverity = 2
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, "Apps outside the terminal do not see Node")
	if tt.HasText("PATH lists folders that do not exist") {
		t.Fatalf("Info severity filter still shows Important issue: %q", tt.Texts())
	}
	a.problemsSeverity = 1
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, "PATH lists folders that do not exist")
	if tt.HasText("Apps outside the terminal do not see Node") {
		t.Fatalf("Important severity filter still shows Info issue: %q", tt.Texts())
	}
	a.problemsSeverity = 0
	a.NotifyAll()
	tt.Frame()

	// Group-hidden key ("mcp-missing") hides even when only 1 MCP issue remains, and Restore removes "mcp-missing".
	a.Hidden = []string{string(issues.MCPMissing)}
	a.Snapshot.MCP = a.Snapshot.MCP[:1]
	a.problemsShowHidden = true
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, "Hidden", "MCP: bin-a not found")
	if err := tt.Click(locales.ProblemsRestore()); err != nil {
		t.Fatalf("click Restore on group-hidden issue: %v", err)
	}
	tt.Frame()
	if len(a.Hidden) != 0 {
		t.Fatalf("group-hidden key was not removed on Restore: Hidden=%q", a.Hidden)
	}
}
