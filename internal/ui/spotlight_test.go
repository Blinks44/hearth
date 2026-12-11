package ui

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/issues"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/locales"
)

func TestBlueprintCardButtonsSingleRow(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	for _, lang := range []string{"en", "ru"} {
		loc := lang
		i18n.SetLocaleFunc(func() string { return loc })
		for _, sz := range [][2]int{{1280, 820}, {1000, 680}} {
			a := blueprintTestApp(t)
			a.SaveBlueprint = func([]byte, func(string, error)) {}
			a.OpenBlueprint = func(func(string, []byte, error)) {}

			tt := ui.NewTester(a.View, sz[0], sz[1])
			tt.Advance(time.Second)

			expRect, okExp := tt.Find(locales.BlueprintCardExport())
			impRect, okImp := tt.Find(locales.BlueprintCardImport())
			if !okExp || !okImp {
				t.Fatalf("%s %dx%d: expected both card buttons (export=%v import=%v)", lang, sz[0], sz[1], okExp, okImp)
			}
			if math.Abs(float64(expRect.Y-impRect.Y)) > 2 {
				t.Errorf("%s %dx%d: blueprint card buttons wrapped onto two rows: export.Y=%v import.Y=%v", lang, sz[0], sz[1], expRect.Y, impRect.Y)
			}
			if expRect.X+expRect.W > impRect.X+1 {
				t.Errorf("%s %dx%d: blueprint card buttons overlap: export=%+v import=%+v", lang, sz[0], sz[1], expRect, impRect)
			}
		}
	}
}

func TestSpotlightIssueAndPlanDialog(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Now(),
		Tools: []inventory.ToolState{
			{Tool: "go", Installations: []inventory.Installation{{Tool: "go", Version: "1.24.0", Path: "/opt/homebrew/bin/go", OnPath: 1, InGUI: 1}}},
		},
		Spotlight: &inventory.SpotlightState{
			Home: home,
		},
	}
	a.Projects = []projects.Project{
		{Dir: home + "/Code/hearth"},
	}

	// Overview should stay clean ("Ready to work") because Spotlight exclusion
	// is an optional trade-off, not a broken environment.
	ttOverview := newTester(a)
	hasTexts(t, ttOverview, locales.HeroAllGood())

	// Problems page surfaces the issue under "Worth knowing" with Exclude…
	// and never sweeps it into Bulk Fix.
	a.router.Push(problemsPage)
	tt := newTester(a)
	hasTexts(t, tt,
		strings.ToUpper(locales.ProblemsGroupInfo()),
		locales.IssueSpotlightTitle("~/Code/hearth"),
		locales.IssueSpotlightAction(),
	)

	// Verify attention item metadata: fix present, fixPlan nil (no bulk fix), areaProjects.
	items := a.attentionItems(a.issues(nil))
	if len(items) != 1 {
		t.Fatalf("expected 1 attention item, got %d", len(items))
	}
	if items[0].kind != issues.SpotlightIndexed || items[0].area != areaProjects || items[0].fix == nil || items[0].fixPlan != nil {
		t.Fatalf("unexpected spotlight attention item: %+v", items[0])
	}

	// Clicking Exclude… opens the Plan confirmation dialog with the trade-off note
	// and parent-folder toggle.
	if err := tt.Click(locales.IssueSpotlightAction()); err != nil {
		t.Fatalf("click exclude: %v", err)
	}
	tt.Advance(time.Second)
	if a.op == nil || !a.op.open {
		t.Fatal("expected Spotlight exclusion plan dialog to open")
	}
	hasTexts(t, tt,
		locales.SpotlightPlanTitle("~/Code/hearth"),
		locales.SpotlightPlanNoteTitle(),
		locales.SpotlightPlanToggleLabel("~/Code"),
		locales.SpotlightPlanAction(),
	)

	// Toggle parent folder checkbox and confirm the plan title updates to ~/Code.
	if err := tt.Click(locales.SpotlightPlanToggleLabel("~/Code")); err != nil {
		t.Fatalf("click parent toggle: %v", err)
	}
	tt.Frame()
	hasTexts(t, tt, locales.SpotlightPlanTitle("~/Code"))

	// Narrow window check on the dialog.
	ttNarrow := ui.NewTester(a.View, 1000, 680)
	ttNarrow.Advance(time.Second)
	hasTexts(t, ttNarrow, locales.SpotlightPlanTitle("~/Code"), locales.SpotlightPlanAction())
}
