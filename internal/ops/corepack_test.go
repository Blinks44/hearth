package ops

import (
	"context"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
)

func TestCorepackPlan(t *testing.T) {
	if _, err := CorepackPlan(true, "", nil); err == nil {
		t.Fatal("expected error for empty corepack binary")
	}
	r := &run.Fake{}
	r.Set(run.Result{}, nil, "/opt/homebrew/bin/corepack", "enable")
	p, err := CorepackPlan(true, "/opt/homebrew/bin/corepack", func(context.Context) (inventory.ToolState, error) {
		return inventory.ToolState{
			Tool: "pnpm",
			Installations: []inventory.Installation{
				{Path: "/opt/homebrew/bin/pnpm", OnPath: 1, Source: inventory.Source{Manager: "corepack", Shim: true}},
			},
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	st := Execute(t.Context(), r, p, &strings.Builder{}, func(State) {})
	if st.Phase != Succeeded {
		t.Fatalf("enable phase = %d, err = %q", st.Phase, st.Err)
	}

	r.Set(run.Result{}, nil, "/opt/homebrew/bin/corepack", "disable")
	p2, err := CorepackPlan(false, "/opt/homebrew/bin/corepack", func(context.Context) (inventory.ToolState, error) {
		return inventory.ToolState{Tool: "pnpm"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	st2 := Execute(t.Context(), r, p2, &strings.Builder{}, func(State) {})
	if st2.Phase != Succeeded {
		t.Fatalf("disable phase = %d, err = %q", st2.Phase, st2.Err)
	}
}
