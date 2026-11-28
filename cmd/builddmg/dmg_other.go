//go:build !darwin

package main

import "errors"

func buildDMG(_ options) error {
	return errors.New("building macOS DMG requires darwin")
}
