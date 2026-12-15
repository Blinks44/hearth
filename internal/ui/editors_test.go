package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// VS Code with its command, Cursor without one and extensions shared
// with VS Code, IntelliJ IDEA from Toolbox with its plugins and caches;
// old extensions and the caches lead to Cleanup.
func TestEditorsPage(t *testing.T) {
	a := NewApp()
	a.Home = home
	const gb = 1_000_000_000
	ids := func(prefix string, n int) []string {
		var out []string
		for i := range n {
			out = append(out, fmt.Sprintf("%s.ext%d", prefix, i))
		}
		return out
	}
	vscodeExt := ids("x", 48)
	cursorExt := append(ids("x", 12), ids("c", 19)...)
	var old []string
	for i := range 14 {
		old = append(old, fmt.Sprintf("%s/.vscode/extensions/x.ext%d-0.%d.0", home, i, i))
	}
	idea := home + "/Applications/IntelliJ IDEA Ultimate.app"
	caches := home + "/Library/Caches/JetBrains/IntelliJIdea2024.3"
	a.Snapshot = &inventory.Snapshot{Taken: time.Unix(1_000_000, 0), Tools: []inventory.ToolState{{Tool: "editors", Editors: &inventory.EditorsState{Editors: []inventory.Editor{
		{ID: "vscode", Name: "VS Code", Version: "1.96.2", App: "/Applications/Visual Studio Code.app", Command: "code", CommandPath: "/usr/local/bin/code",
			CommandReal: "/Applications/Visual Studio Code.app/Contents/Resources/app/bin/code", Extensions: home + "/.vscode/extensions", Installed: vscodeExt, Superseded: old},
		{ID: "cursor", Name: "Cursor", Version: "0.44.11", App: "/Applications/Cursor.app", Command: "cursor", Extensions: home + "/.cursor/extensions", Installed: cursorExt},
		{ID: "IU", Name: "IntelliJ IDEA", Version: "2024.3", App: idea, Toolbox: true, Command: "idea", CommandPath: home + "/Library/Application Support/JetBrains/Toolbox/scripts/idea",
			Extensions: home + "/Library/Application Support/JetBrains/IntelliJIdea2024.3/plugins", Installed: ids("p", 13), Config: "IntelliJIdea2024.3", Caches: caches},
	}}}}}
	paths := map[string]inventory.Usage{
		home + "/.vscode/extensions": {Bytes: 1.4 * gb},
		home + "/.cursor/extensions": {Bytes: 1.1 * gb},
		home + "/Library/Application Support/JetBrains/IntelliJIdea2024.3/plugins": {Bytes: 0.4 * gb},
		caches: {Bytes: 1.0 * gb},
	}
	for _, p := range old {
		paths[p] = inventory.Usage{Bytes: 15_000_000}
	}
	a.Sizes = &inventory.Sizes{Taken: time.Unix(1_000_000, 0), Caches: []inventory.Cache{{ID: "jetbrains", Path: caches}}, Paths: paths}
	a.router.Push(editorsPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	screenshot(t, tt, "editors")
	hasTexts(t, tt, "Editors", "Tools · editors and IDEs · 4.1 GB", "VS Code 1.96.2", "Command code", "on PATH",
		"48 extensions", "~/.vscode/extensions", "1.4 GB", "Old versions of extensions", "left after updates · 14 folders", "210 MB", "210 MB · can be removed",
		"Cursor 0.44.11", "Command cursor", "not on the PATH · installed from Cursor itself", "no", "31 extensions", "~/.cursor/extensions · 12 also in VS Code",
		"IntelliJ IDEA 2024.3 · Toolbox", "Command idea", "Toolbox script · on the PATH", "13 plugins", "settings IntelliJIdea2024.3",
		"Index cache", "92",
		"Hints", "Cursor without a command on the PATH", "cursor won't work in the terminal", "Open in Cleanup")
	if tt.HasText("WHAT HEARTH LEAVES ALONE") {
		t.Error("Editors static help should stay collapsed inside the toolbar help popover")
	}
	if err := tt.Click(locales.HelpInfoLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	hasTexts(t, tt, "WHAT HEARTH LEAVES ALONE")
	if err := tt.Click(locales.HelpInfoLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// The fixture's paths are macOS ones: on Windows they show as they are.
	if filepath.Separator == '/' {
		hasTexts(t, tt, "/usr/local/bin/code → Visual Studio Code.app", "~/Library/Caches/JetBrains · rebuilt by itself")
	}
	a.editorsTab = 2 // commands
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	if tt.HasText("48 extensions") || !tt.HasText("Command cursor") {
		t.Errorf("commands tab: %q", tt.Texts())
	}
	if err := tt.Click("Open in Cleanup"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.router.Path() != cleanupPage {
		t.Fatal(a.router.Path())
	}
	for _, text := range []string{"Old extensions · VS Code", "JetBrains cache"} {
		if !tt.HasText(text) {
			t.Errorf("no %q in Cleanup: %q", text, tt.Texts())
		}
	}
}

// Russian names fit the narrow window.
func TestEditorsPageRussian(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ru" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{Taken: time.Unix(1_000_000, 0), Tools: []inventory.ToolState{{Tool: "editors", Editors: &inventory.EditorsState{Editors: []inventory.Editor{
		{ID: "cursor", Name: "Cursor", Version: "0.44.11", App: "/Applications/Cursor.app", Command: "cursor", Extensions: home + "/.cursor/extensions", Installed: []string{"a", "b", "c"}},
	}}}}}
	a.router.Push(editorsPage)
	tt := ui.NewTester(a.View, 1000, 680)
	a.NotifyAll()
	tt.Advance(time.Second)
	screenshot(t, tt, "editors-ru")
	hasTexts(t, tt, "Редакторы", "Команда cursor", "не в PATH · ставится из самого Cursor", "3 расширения", "Cursor без команды в PATH")
	if tt.HasText("0 КБ") {
		t.Error("a size before the count")
	}
}

func TestEditorsPathActionsAndAddToPath(t *testing.T) {
	tmpHome := t.TempDir()
	cmdDir := filepath.Join(tmpHome, "Cursor.app", "Contents", "Resources", "app", "bin")
	if err := os.MkdirAll(cmdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cmdFile := filepath.Join(cmdDir, "cursor")
	if err := os.WriteFile(cmdFile, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	extDir := filepath.Join(tmpHome, ".cursor", "extensions")

	sh := &fakeShell{}
	a := NewApp()
	a.Home = tmpHome
	a.Shell = sh
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		env := sysenv.Env{"HOME=" + tmpHome, "SHELL=/bin/zsh", "PATH=/usr/bin:/bin"}
		done(build(env, nil))
	}
	a.Snapshot = &inventory.Snapshot{Taken: time.Unix(1_000_000, 0), Tools: []inventory.ToolState{{Tool: "editors", Editors: &inventory.EditorsState{Editors: []inventory.Editor{
		{ID: "cursor", Name: "Cursor", Version: "0.44.11", App: filepath.Join(tmpHome, "Cursor.app"), Command: "cursor", CommandSource: cmdFile, Extensions: extDir, Installed: []string{"a"}},
	}}}}}
	a.router.Push(editorsPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	screenshot(t, tt, "editors-actions")
	ttNarrow := ui.NewTester(a.View, 1000, 680)
	ttNarrow.Advance(time.Second)
	screenshot(t, ttNarrow, "editors-actions-narrow")

	if err := tt.Click("Copy path"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != extDir {
		t.Errorf("clipboard = %q, want %q", got, extDir)
	}

	if err := tt.Click("Install CLI…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "Add cursor to PATH")
	if runtime.GOOS != "windows" && !tt.HasText(cmdDir) {
		t.Errorf("expected %q in EditorPathPlan dialog: %q", cmdDir, tt.Texts())
	}
}

func TestEditorsJetBrainsOldVersions(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(nil, nil))
	}
	psOldSupport := home + "/Library/Application Support/JetBrains/PhpStorm2025.3"
	psOldCache := home + "/Library/Caches/JetBrains/PhpStorm2025.3"
	wsOldCache := home + "/Library/Caches/JetBrains/WebStorm2025.2"
	a.Snapshot = &inventory.Snapshot{Taken: time.Unix(1_000_000, 0), Tools: []inventory.ToolState{{Tool: "editors", Editors: &inventory.EditorsState{Editors: []inventory.Editor{
		{ID: "PS", Name: "PhpStorm", Version: "2026.3", App: "/Applications/PhpStorm.app", Command: "phpstorm", CommandPath: "/opt/homebrew/bin/phpstorm", Config: "PhpStorm2026.3"},
		{ID: "WS", Name: "WebStorm", Version: "2026.3", App: "/Applications/WebStorm.app", Command: "webstorm", CommandPath: "/opt/homebrew/bin/webstorm", Config: "WebStorm2026.3"},
	}}}}}
	a.Sizes = &inventory.Sizes{
		Taken: time.Unix(1_000_000, 0),
		Caches: []inventory.Cache{{
			ID:    "jetbrains-old",
			Path:  psOldSupport,
			Paths: []string{psOldSupport, psOldCache, wsOldCache},
			OptIn: true,
		}},
		Paths: map[string]inventory.Usage{
			psOldSupport: {Bytes: 600_000_000},
			psOldCache:   {Bytes: 400_000_000},
			wsOldCache:   {Bytes: 500_000_000},
		},
	}
	a.router.Push(editorsPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	hasTexts(t, tt,
		"Tools · editors and IDEs · 1.5 GB",
		locales.EditorsOldVersions(),
		"left after updates · 2 folders · PhpStorm2025.3",
		"1.0 GB",
		"left after updates · 1 folder · WebStorm2025.2",
		"500 MB",
		"1.5 GB · can be removed",
	)

	// Expanding PhpStorm's old versions shows full tilde paths and per-folder sizes.
	if err := tt.Click(locales.EditorsOldVersions() + " · " + locales.EditorsShowList()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt,
		"~/Library/Application Support/JetBrains/PhpStorm2025.3",
		"~/Library/Caches/JetBrains/PhpStorm2025.3",
		"600 MB",
		"400 MB",
	)

	// Clicking Remove… on PhpStorm's row proposes a plan containing only PhpStorm's folders.
	if err := tt.Click(locales.RemoveEllipsis()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil || !a.op.open || len(a.op.plan.Steps) != 2 {
		t.Fatalf("expected 2-step PhpStorm cleanup plan, got %+v", a.op)
	}
	for _, st := range a.op.plan.Steps {
		if st.Remove != psOldSupport && st.Remove != psOldCache {
			t.Errorf("unexpected step %+v in PhpStorm old-versions plan", st)
		}
	}
}

func TestEditorOldJetBrainsVersionComparison(t *testing.T) {
	oldPath := "/Users/dev/Library/Caches/JetBrains/PhpStorm2025.3"
	a := &App{
		Sizes: &inventory.Sizes{
			Caches: []inventory.Cache{{ID: "jetbrains-old", Paths: []string{oldPath}}},
		},
	}
	v2 := inventory.Editor{ID: "phpstorm-2", Config: "PhpStorm2026.2", App: "/Applications/PhpStorm2.app"}
	v10 := inventory.Editor{ID: "phpstorm-10", Config: "phpstorm2026.10", App: "/Applications/PhpStorm10.app"}
	dup := inventory.Editor{ID: "phpstorm-10-dup", Config: "PhpStorm2026.10", App: "/Applications/PhpStorm10Dup.app"}
	all := []inventory.Editor{v2, v10, dup}

	if got := a.editorOldJetBrainsPaths(v2, all); len(got) != 0 {
		t.Fatalf("older 2026.2 should not claim old caches over 2026.10: %v", got)
	}
	if got := a.editorOldJetBrainsPaths(v10, all); len(got) != 1 || got[0] != oldPath {
		t.Fatalf("newest 2026.10 (first on tie) should claim old caches, got %v", got)
	}
	if got := a.editorOldJetBrainsPaths(dup, all); len(got) != 0 {
		t.Fatalf("duplicate 2026.10 should not double-count old caches: %v", got)
	}
}

func TestEditorsRowAlignmentAndExpandedChips(t *testing.T) {
	a := NewApp()
	a.Home = home
	plugins := make([]string, 74)
	for i := range plugins {
		plugins[i] = fmt.Sprintf("plugin-%02d", i)
	}
	caches := home + "/Library/Caches/JetBrains/PhpStorm2026.3"
	a.Snapshot = &inventory.Snapshot{Taken: time.Unix(1_000_000, 0), Tools: []inventory.ToolState{{Tool: "editors", Editors: &inventory.EditorsState{Editors: []inventory.Editor{{
		ID:          "PS",
		Name:        "PhpStorm",
		Version:     "2026.3",
		App:         "/Applications/PhpStorm.app",
		Command:     "phpstorm",
		CommandPath: "/opt/homebrew/bin/phpstorm",
		Config:      "PhpStorm2026.3",
		Extensions:  home + "/Library/Application Support/JetBrains/PhpStorm2026.3/plugins",
		Installed:   plugins,
		Caches:      caches,
	}}}}}}
	a.Sizes = &inventory.Sizes{
		Taken:  time.Unix(1_000_000, 0),
		Caches: []inventory.Cache{{ID: "jetbrains", Path: caches}},
		Paths: map[string]inventory.Usage{
			home + "/Library/Application Support/JetBrains/PhpStorm2026.3/plugins": {Bytes: 1_600_000_000},
			caches: {Bytes: 357_000_000},
		},
	}
	a.router.Push(editorsPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	// All row titles inside an editor group must share the same left edge (no chevron shift).
	rCmd, ok1 := tt.Find("Command phpstorm")
	rPlug, ok2 := tt.Find("74 plugins")
	rCache, ok3 := tt.Find("Index cache")
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("missing rows: cmd=%v plug=%v cache=%v", ok1, ok2, ok3)
	}
	if diff := rPlug.X - rCmd.X; diff < -1 || diff > 1 {
		t.Errorf("expandable row title shifted horizontally: cmd=%+v plug=%+v", rCmd, rPlug)
	}
	if diff := rCache.X - rCmd.X; diff < -1 || diff > 1 {
		t.Errorf("cache row title shifted horizontally: cmd=%+v cache=%+v", rCmd, rCache)
	}

	// Expanding a large plugin list wraps chips horizontally and bounds vertical height.
	if err := tt.Click("74 plugins · " + locales.EditorsShowList()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)

	rP0, ok0 := tt.Find("plugin-00")
	rP1, okP1 := tt.Find("plugin-01")
	if !ok0 || !okP1 {
		t.Fatalf("missing expanded plugin chips: p0=%v p1=%v", ok0, okP1)
	}
	if diff := rP1.Y - rP0.Y; diff < -2 || diff > 2 || rP1.X <= rP0.X {
		t.Errorf("expanded plugin chips should wrap on the same row: p0=%+v p1=%+v", rP0, rP1)
	}
	rCacheAfter, okCacheAfter := tt.Find("Index cache")
	if !okCacheAfter {
		t.Fatalf("Index cache row missing after expanding 74 plugins")
	}
	if gap := rCacheAfter.Y - rPlug.Y; gap > 340 {
		t.Errorf("expanded 74-plugin panel is unbounded (gap=%.1f px, want <= 340 px)", gap)
	}

	if err := tt.Click(locales.EditorsCopyList()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got == "" || got[:9] != "plugin-00" {
		t.Errorf("clipboard = %q, want plugin list starting with plugin-00", got)
	}
}
