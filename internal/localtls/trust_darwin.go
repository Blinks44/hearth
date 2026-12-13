//go:build darwin

package localtls

import (
	"context"
	"time"

	"github.com/Blinks44/hearth/internal/run"
)

func checkOSTrust(ctx context.Context, runner run.Runner, ca *CA) (bool, string) {
	if runner == nil {
		runner = run.Exec{}
	}
	res, err := runner.Run(ctx, run.Cmd{
		Args:    []string{"/usr/bin/security", "verify-cert", "-c", ca.CertPath, "-p", "ssl"},
		Timeout: 5 * time.Second,
	})
	if err == nil && res.ExitCode == 0 {
		return true, ""
	}
	// Self-signed root certificates sometimes pass basic verification without -p ssl.
	res, err = runner.Run(ctx, run.Cmd{
		Args:    []string{"/usr/bin/security", "verify-cert", "-c", ca.CertPath},
		Timeout: 5 * time.Second,
	})
	return err == nil && res.ExitCode == 0, ""
}
