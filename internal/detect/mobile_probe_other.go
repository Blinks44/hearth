//go:build !darwin

package detect

import (
	"context"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func probeIOSSimulators(_ context.Context, _ run.Runner, _ sysenv.Env, _ inventory.MobileState) ([]MobileDevice, string) {
	return nil, ""
}
