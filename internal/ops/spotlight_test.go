package ops

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/run"
)

func TestSpotlightExcludePlanAndToggle(t *testing.T) {
	home := "/Users/alex"
	var excluded []string
	backend := spotlightBackend{
		set: func(dir string, on bool) error {
			if on {
				if !slices.Contains(excluded, dir) {
					excluded = append(excluded, dir)
				}
				return nil
			}
			excluded = slices.DeleteFunc(excluded, func(s string) bool { return s == dir })
			return nil
		},
		list: func() ([]string, error) {
			return slices.Clone(excluded), nil
		},
	}

	plan := spotlightExcludePlan("/Users/alex/Code/hearth", "/Users/alex/Code", home, false, backend)
	if plan.Toggle == nil {
		t.Fatal("expected parent-folder Toggle for single project inside ~/Code")
	}
	if plan.Toggle.Active {
		t.Fatal("Toggle.Active should default to false")
	}
	if !strings.Contains(plan.Title, "~/Code/hearth") {
		t.Fatalf("plan.Title = %q, want ~/Code/hearth", plan.Title)
	}

	// Toggle on to exclude ~/Code instead.
	parentPlan := plan.Toggle.Build(true)
	if parentPlan.Toggle == nil || !parentPlan.Toggle.Active {
		t.Fatal("rebuilt parentPlan should keep Toggle active")
	}
	if !strings.Contains(parentPlan.Title, "~/Code") || strings.Contains(parentPlan.Title, "hearth") {
		t.Fatalf("parentPlan.Title = %q, want ~/Code", parentPlan.Title)
	}

	st := Execute(context.Background(), &run.Fake{}, parentPlan, io.Discard, func(State) {})
	if st.Phase != Succeeded {
		t.Fatalf("Execute phase = %v (err=%q), want Succeeded", st.Phase, st.Err)
	}
	if !slices.Contains(excluded, "/Users/alex/Code") {
		t.Fatalf("excluded = %v, want /Users/alex/Code", excluded)
	}
	if st.Verified == "" {
		t.Fatal("expected non-empty Verified message")
	}
}

func TestSpotlightExcludePlanRollbackOnVerifyFail(t *testing.T) {
	var calls []string
	backend := spotlightBackend{
		set: func(dir string, on bool) error {
			if on {
				calls = append(calls, "add:"+dir)
			} else {
				calls = append(calls, "remove:"+dir)
			}
			return nil
		},
		list: func() ([]string, error) {
			// Simulate readback missing the folder so Verify fails and triggers Undo.
			return nil, nil
		},
	}

	plan := spotlightExcludePlan("/Users/alex/Code", "", "/Users/alex", false, backend)
	if plan.Toggle != nil {
		t.Fatal("expected no Toggle when parentDir is empty")
	}
	st := Execute(context.Background(), &run.Fake{}, plan, io.Discard, func(State) {})
	if st.Phase != NotVerified {
		t.Fatalf("Execute phase = %v, want NotVerified", st.Phase)
	}
	wantCalls := []string{"add:/Users/alex/Code", "remove:/Users/alex/Code"}
	if !slices.Equal(calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", calls, wantCalls)
	}
}
