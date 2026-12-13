//go:build windows

package localtls

import (
	"context"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/run"
)

func checkOSTrust(ctx context.Context, runner run.Runner, ca *CA) (bool, string) {
	if runner == nil {
		runner = run.Exec{}
	}
	res, err := runner.Run(ctx, run.Cmd{
		Args:    []string{"certutil.exe", "-user", "-verifystore", "Root", ca.SHA1Fingerprint},
		Timeout: 5 * time.Second,
	})
	if err != nil || res.ExitCode != 0 {
		return false, ""
	}
	out := strings.ToUpper(strings.ReplaceAll(string(res.Stdout), " ", ""))
	return strings.Contains(out, ca.SHA1Fingerprint), ""
}
