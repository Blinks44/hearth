package issues

import (
	"reflect"
	"testing"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
)

func TestSpotlightIssues(t *testing.T) {
	home := "/Users/alex"

	tests := []struct {
		name     string
		snap     *inventory.Snapshot
		projects []projects.Project
		want     []Issue
	}{
		{
			name: "nil spotlight state (non-macOS) produces no issues",
			snap: &inventory.Snapshot{},
			projects: []projects.Project{
				{Dir: "/Users/alex/Code/app1"},
				{Dir: "/Users/alex/Code/app2"},
			},
		},
		{
			name: "two projects under ~/Code collapse to ~/Code with no $HOME toggle",
			snap: &inventory.Snapshot{
				Spotlight: &inventory.SpotlightState{Home: home},
			},
			projects: []projects.Project{
				{Dir: "/Users/alex/Code/app1"},
				{Dir: "/Users/alex/Code/app2"},
			},
			want: []Issue{{
				Kind:     SpotlightIndexed,
				Severity: Info,
				Dirs:     []string{"/Users/alex/Code"},
			}},
		},
		{
			name: "two nested projects under ~/Desktop/dev/my collapse to LCA and offer ~/Desktop/dev parent toggle",
			snap: &inventory.Snapshot{
				Spotlight: &inventory.SpotlightState{Home: home},
			},
			projects: []projects.Project{
				{Dir: "/Users/alex/Desktop/dev/my/hearth"},
				{Dir: "/Users/alex/Desktop/dev/my/moduix"},
			},
			want: []Issue{{
				Kind:     SpotlightIndexed,
				Severity: Info,
				Dirs:     []string{"/Users/alex/Desktop/dev/my", "/Users/alex/Desktop/dev"},
			}},
		},
		{
			name: "projects across ~/Desktop/dev/my and ~/Desktop/dev/work collapse to ~/Desktop/dev without ~/Desktop toggle",
			snap: &inventory.Snapshot{
				Spotlight: &inventory.SpotlightState{Home: home},
			},
			projects: []projects.Project{
				{Dir: "/Users/alex/Desktop/dev/my/hearth"},
				{Dir: "/Users/alex/Desktop/dev/work/api"},
			},
			want: []Issue{{
				Kind:     SpotlightIndexed,
				Severity: Info,
				Dirs:     []string{"/Users/alex/Desktop/dev"},
			}},
		},
		{
			name: "single project under ~/Code suggests project dir with ~/Code parent toggle",
			snap: &inventory.Snapshot{
				Spotlight: &inventory.SpotlightState{Home: home},
			},
			projects: []projects.Project{
				{Dir: "/Users/alex/Code/app1"},
			},
			want: []Issue{{
				Kind:     SpotlightIndexed,
				Severity: Info,
				Project:  "/Users/alex/Code/app1",
				Dirs:     []string{"/Users/alex/Code/app1", "/Users/alex/Code"},
			}},
		},
		{
			name: "two sibling folders ~/Code and ~/Work never merge into $HOME",
			snap: &inventory.Snapshot{
				Spotlight: &inventory.SpotlightState{Home: home},
			},
			projects: []projects.Project{
				{Dir: "/Users/alex/Code/app1"},
				{Dir: "/Users/alex/Work/app2"},
			},
			want: []Issue{
				{
					Kind:     SpotlightIndexed,
					Severity: Info,
					Project:  "/Users/alex/Code/app1",
					Dirs:     []string{"/Users/alex/Code/app1", "/Users/alex/Code"},
				},
				{
					Kind:     SpotlightIndexed,
					Severity: Info,
					Project:  "/Users/alex/Work/app2",
					Dirs:     []string{"/Users/alex/Work/app2", "/Users/alex/Work"},
				},
			},
		},
		{
			name: "projects directly on ~/Desktop never suggest ~/Desktop",
			snap: &inventory.Snapshot{
				Spotlight: &inventory.SpotlightState{Home: home},
			},
			projects: []projects.Project{
				{Dir: "/Users/alex/Desktop/app1"},
				{Dir: "/Users/alex/Desktop/app2"},
			},
			want: []Issue{
				{
					Kind:     SpotlightIndexed,
					Severity: Info,
					Project:  "/Users/alex/Desktop/app1",
					Dirs:     []string{"/Users/alex/Desktop/app1"},
				},
				{
					Kind:     SpotlightIndexed,
					Severity: Info,
					Project:  "/Users/alex/Desktop/app2",
					Dirs:     []string{"/Users/alex/Desktop/app2"},
				},
			},
		},
		{
			name: "already excluded parent produces no issues",
			snap: &inventory.Snapshot{
				Spotlight: &inventory.SpotlightState{
					Home:       home,
					Exclusions: []string{"/Users/alex/Code"},
				},
			},
			projects: []projects.Project{
				{Dir: "/Users/alex/Code/app1"},
				{Dir: "/Users/alex/Code/app2"},
			},
		},
		{
			name: "discovers from agent sessions and suggested dirs even with no registered projects",
			snap: &inventory.Snapshot{
				Sessions: []inventory.AgentSession{
					{Agent: "claude", Dir: "/Users/alex/Desktop/dev/my/api"},
					{Agent: "codex", Dir: "/Users/alex/Desktop/dev/my/web"},
					{Agent: "claude", Dir: "/Users/alex/.claude"},          // hidden dot-dir skipped
					{Agent: "claude", Dir: "/Users/alex"},                  // $HOME skipped
					{Agent: "claude", Dir: "/tmp/scratch"},                 // /tmp skipped
					{Agent: "claude", Dir: "/Users/alex/Deleted/old-repo"}, // missing dir skipped
				},
				Spotlight: &inventory.SpotlightState{
					Home:          home,
					SuggestedDirs: []string{"/Users/alex/dev/tool1", "/Users/alex/dev/tool2"},
					MissingDirs:   []string{"/Users/alex/Deleted/old-repo"},
				},
			},
			want: []Issue{
				{
					Kind:     SpotlightIndexed,
					Severity: Info,
					Dirs:     []string{"/Users/alex/Desktop/dev/my", "/Users/alex/Desktop/dev"},
				},
				{
					Kind:     SpotlightIndexed,
					Severity: Info,
					Dirs:     []string{"/Users/alex/dev"},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Find(tc.snap, tc.projects, nil, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))
			var sp []Issue
			for _, is := range got {
				if is.Kind == SpotlightIndexed {
					sp = append(sp, is)
				}
			}
			if !reflect.DeepEqual(sp, tc.want) {
				t.Fatalf("got %#v\nwant %#v", sp, tc.want)
			}
		})
	}
}
