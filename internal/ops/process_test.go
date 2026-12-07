package ops

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
)

func TestProcessPlan(t *testing.T) {
	node := inventory.DatabaseListener{Address: "*", Port: "5173", Process: "node", PID: "4312", Path: filepath.FromSlash("/opt/node/bin/node"), Own: true}
	listening := true
	detect := func(context.Context) (inventory.ToolState, error) {
		d := &inventory.DatabaseState{}
		if listening {
			d.Listeners = []inventory.DatabaseListener{node}
		}
		return inventory.ToolState{Databases: d}, nil
	}
	p, ok := ProcessPlan(node, detect)
	if !ok || len(p.Steps) != 1 {
		t.Fatalf("plan %+v, %v", p, ok)
	}
	if !slices.Contains(p.Steps[0].Argv, "4312") {
		t.Errorf("step %q does not name the PID", p.Steps[0].Argv)
	}
	listening = false
	if _, err := p.Verify(t.Context()); err != nil {
		t.Errorf("Verify: %v", err)
	}

	system := systemDirs()[0] + "ControlCenter"
	for _, l := range []inventory.DatabaseListener{
		{Port: "5432", Process: "postgres", PID: "812", Path: "/opt/pg/bin/postgres"}, // another user's
		{Port: "5000", Process: "ControlCenter", PID: "90", Path: system, Own: true},  // the system's
		{Port: "6379"}, // not known whose
		{Port: "3000", Process: "node", PID: "1; rm -rf ~", Path: "/opt/node/bin/node", Own: true},                             // not a PID
		{Port: "49154", Process: "Hearth", PID: strconv.Itoa(os.Getpid()), Path: "/Applications/Hearth.app/Hearth", Own: true}, // Hearth itself
	} {
		if _, ok := ProcessPlan(l, nil); ok {
			t.Errorf("plan for %+v", l)
		}
	}
}

func TestSystemProcessPlan(t *testing.T) {
	running := true
	p, ok := SystemProcessPlan(4312, "gopls", filepath.FromSlash("/opt/go/bin/gopls"), true, func(context.Context) bool {
		return running
	})
	if !ok || len(p.Steps) != 1 {
		t.Fatalf("plan %+v, %v", p, ok)
	}
	if !slices.Contains(p.Steps[0].Argv, "4312") {
		t.Errorf("step %q does not name the PID", p.Steps[0].Argv)
	}
	running = false
	if _, err := p.Verify(t.Context()); err != nil {
		t.Errorf("Verify: %v", err)
	}

	if !ProcessAlive(os.Getpid()) {
		t.Errorf("expected current process PID %d to be alive", os.Getpid())
	}
	if ProcessAlive(0) || ProcessAlive(-1) {
		t.Errorf("expected invalid PIDs not to be alive")
	}

	system := systemDirs()[0] + "ControlCenter"
	for _, tc := range []struct {
		name string
		pid  int
		path string
		own  bool
	}{
		{name: "other user", pid: 812, path: "/opt/pg/bin/postgres", own: false},
		{name: "system", pid: 90, path: system, own: true},
		{name: "empty path", pid: 99, path: "", own: true},
		{name: "zero pid", pid: 0, path: "/opt/node/bin/node", own: true},
		{name: "pid 1", pid: 1, path: "/opt/node/bin/node", own: true},
		{name: "negative pid", pid: -5, path: "/opt/node/bin/node", own: true},
		{name: "self", pid: os.Getpid(), path: "/Applications/Hearth.app/Hearth", own: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := SystemProcessPlan(tc.pid, tc.name, tc.path, tc.own, nil); ok {
				t.Errorf("unexpected plan for %+v", tc)
			}
			if _, ok := ForceStopProcessPlan(tc.pid, tc.name, tc.path, tc.own, nil); ok {
				t.Errorf("unexpected force plan for %+v", tc)
			}
		})
	}
}

func TestForceStopProcessPlan(t *testing.T) {
	running := true
	p, ok := ForceStopProcessPlan(4312, "hung-app", filepath.FromSlash("/opt/bin/hung-app"), true, func(context.Context) bool {
		return running
	})
	if !ok || len(p.Steps) != 1 {
		t.Fatalf("force plan %+v, %v", p, ok)
	}
	if !slices.Contains(p.Steps[0].Argv, "4312") {
		t.Errorf("step %q does not name the PID", p.Steps[0].Argv)
	}
	running = false
	if _, err := p.Verify(t.Context()); err != nil {
		t.Errorf("Verify: %v", err)
	}
}
