//go:build !darwin

package sysenv

// SpotlightAvailable reports false on non-macOS systems.
func SpotlightAvailable() bool { return false }

// SpotlightExclusions returns ErrSpotlightUnavailable on non-macOS systems.
func SpotlightExclusions() ([]string, error) { return nil, ErrSpotlightUnavailable }

// SetSpotlightExclusion returns ErrSpotlightUnavailable on non-macOS systems.
func SetSpotlightExclusion(string, bool) error { return ErrSpotlightUnavailable }
