//go:build !windows

package detect

import (
	"context"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func detectWSL(context.Context, run.Runner, sysenv.Env, string) *inventory.WSLState {
	return nil
}
