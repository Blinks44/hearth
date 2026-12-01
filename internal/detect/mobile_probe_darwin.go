package detect

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func probeIOSSimulators(ctx context.Context, r run.Runner, env sysenv.Env, m inventory.MobileState) ([]MobileDevice, string) {
	if r == nil || len(m.Xcodes) == 0 {
		return nil, ""
	}
	res, err := r.Run(ctx, run.Cmd{
		Args:    []string{"xcrun", "simctl", "list", "devices", "available", "-j"},
		Env:     env,
		Timeout: 6 * time.Second,
	})
	if err != nil {
		return nil, err.Error()
	}
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(string(res.Stderr))
		if msg == "" {
			msg = "simctl exited with code " + strconv.Itoa(res.ExitCode)
		}
		return nil, msg
	}
	var payload struct {
		Devices map[string][]struct {
			UDID        string `json:"udid"`
			Name        string `json:"name"`
			State       string `json:"state"`
			IsAvailable bool   `json:"isAvailable"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(res.Stdout, &payload); err != nil {
		return nil, err.Error()
	}
	var out []MobileDevice
	for rtID, list := range payload.Devices {
		rt := formatSimRuntimeID(rtID)
		for _, d := range list {
			if !d.IsAvailable || d.UDID == "" || d.Name == "" {
				continue
			}
			state := "shutdown"
			if strings.EqualFold(d.State, "Booted") {
				state = "booted"
			}
			out = append(out, MobileDevice{
				ID:       d.UDID,
				Name:     d.Name,
				Platform: "iOS",
				Kind:     "ios-sim",
				Runtime:  rt,
				State:    state,
			})
		}
	}
	return out, ""
}
