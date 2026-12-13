package ui

import "github.com/Blinks44/hearth/locales"

var tourManagerPills = []string{"APT", "DNF", "Pacman", "Flatpak", "Homebrew", "Nix"}

const (
	tourCmdKShortcut  = "Ctrl+K"
	tourKubeShortcut  = "Ctrl+Shift+K"
	tourPrimaryMgrDoc = "apt check"
)

func tourTrayTitle() string { return locales.TourQuickTrayOther() }
