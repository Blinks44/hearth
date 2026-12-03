//go:build !windows

package ui

import "github.com/Blinks44/hearth/locales"

func envPathOriginsTitle() string {
	return locales.EnvPathOriginsUnix()
}
