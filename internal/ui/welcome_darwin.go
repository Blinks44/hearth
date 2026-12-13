package ui

import "github.com/Blinks44/hearth/locales"

var tourManagerPills = []string{"Homebrew", "WinGet", "Scoop", "APT", "DNF", "Nix"}

const (
	tourCmdKShortcut  = "⌘K"
	tourKubeShortcut  = "⌘⇧K"
	tourPrimaryMgrDoc = "brew doctor"
)

func tourTrayTitle() string { return locales.TourQuickTrayMac() }
