//go:build !darwin

package scan

import "github.com/Blinks44/hearth/internal/inventory"

func detectSpotlight(string) *inventory.SpotlightState {
	return nil
}

func markMissingSessionDirs(*inventory.SpotlightState, []inventory.AgentSession) {}
