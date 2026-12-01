package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/locales"
)

func findHeaderOnRow(tt *ui.Tester, text string, minX, rowY float32) (ui.Rect, bool) {
	for _, info := range tt.AccessAll() {
		if info.Name != text || info.Bounds.W == 0 || info.Bounds.X < minX {
			continue
		}
		if rowY >= 0 {
			dy := info.Bounds.Y - rowY
			if dy < -8 || dy > 8 {
				continue
			}
		}
		return info.Bounds, true
	}
	return ui.Rect{}, false
}

func assertColumnOrder(t *testing.T, tt *ui.Tester, screen string, cols []string) {
	t.Helper()
	var prev float32 = 200 // skip sidebar labels
	var rowY float32 = -1
	for _, col := range cols {
		r, ok := findHeaderOnRow(tt, col, prev, rowY)
		if !ok {
			t.Fatalf("%s: missing column header %q to the right of X=%v on row Y=%v (texts=%q)", screen, col, prev, rowY, tt.Texts())
		}
		if rowY < 0 {
			rowY = r.Y
		}
		prev = r.X + 1
	}
}

func TestCanonicalTableColumnOrder(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	a := NewApp()
	a.Home = home
	a.Shell = &fakeShell{}
	a.Projects = []projects.Project{{
		Dir: home + "/dev/shop",
		Requirements: []projects.Requirement{
			{Tool: "node", Want: "22", File: ".nvmrc"},
		},
	}}
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{
		{
			Tool: "go",
			Installations: []inventory.Installation{{
				Tool:     "go",
				Version:  "1.27.3",
				Path:     "/opt/homebrew/bin/go",
				RealPath: "/opt/homebrew/Cellar/go/1.27.3/bin/go",
				Source:   inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew"},
				OnPath:   1,
			}},
		},
		{
			Tool: "cpp",
			Cpp: &inventory.CppState{
				Command:  "cc",
				Compiler: "clang",
				Tools: []inventory.Installation{{
					Tool:     "clang",
					Version:  "21.0.0",
					Path:     "/usr/bin/clang",
					RealPath: "/usr/bin/clang",
					Source:   inventory.Source{Kind: inventory.KindSystem},
					OnPath:   1,
				}},
			},
			Installations: []inventory.Installation{{
				Tool:     "cc",
				Version:  "21.0.0",
				Path:     "/usr/bin/cc",
				RealPath: "/usr/bin/clang",
				Source:   inventory.Source{Kind: inventory.KindSystem},
				OnPath:   1,
			}},
		},
		{
			Tool: "packages",
			PackageManagers: []inventory.PackageManager{{
				ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew",
				UpdatesKnown: true, ReasonsKnown: true,
				Packages: []inventory.SystemPackage{
					{Name: "ripgrep", Version: "14.1.0", Available: "14.1.1", Kind: "formula", Size: 6 << 20},
				},
			}},
		},
	}}

	for _, loc := range []string{"en", "ru"} {
		i18n.SetLocaleFunc(func() string { return loc })
		cases := []struct {
			name  string
			route string
			tab   int
			cols  []string
		}{
			{
				name:  loc + "/projects",
				route: projectsPage.path,
				cols:  []string{locales.ColumnProject(), locales.ProjectsColumnGit(), locales.ColumnProjectTools(), locales.ColumnState()},
			},
			{
				name:  loc + "/project-requirements",
				route: projectPath(home + "/dev/shop"),
				tab:   1,
				cols:  []string{locales.ColumnTool(), locales.KubeClusterStatus(), locales.ColumnNeeded(), locales.ColumnInstalled(), locales.ColumnRunsHere()},
			},
			{
				name:  loc + "/go-versions",
				route: "/tools/go",
				cols:  []string{locales.ColumnVersion(), locales.KubeClusterStatus(), locales.ColumnSource(), locales.ColumnFilePath()},
			},
			{
				name:  loc + "/cpp-versions",
				route: "/tools/cpp",
				cols:  []string{locales.ColumnVersion(), locales.KubeClusterStatus(), locales.ColumnSource(), locales.ColumnFilePath()},
			},
			{
				name:  loc + "/packages-with-updates",
				route: packagesManagerPath("/opt/homebrew/bin/brew"),
				cols:  []string{locales.PkgPackage(), locales.KubeClusterStatus(), locales.PkgKind(), locales.PkgUsage(), locales.PkgSize()},
			},
		}

		for _, tc := range cases {
			for _, dims := range [][2]int{{1280, 820}, {1000, 680}} {
				a.router.Push(tc.route)
				if tc.tab != 0 {
					a.projectTabDir = home + "/dev/shop"
					a.projectTab = tc.tab
				}
				tt := ui.NewTester(a.View, dims[0], dims[1])
				tt.Advance(time.Second)
				assertColumnOrder(t, tt, tc.name, tc.cols)
			}
		}
	}
}
