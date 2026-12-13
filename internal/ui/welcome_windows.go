package ui

import "github.com/Blinks44/hearth/locales"

var tourManagerPills = []string{"WinGet", "Scoop", "Chocolatey", "Homebrew", "APT", "Nix"}

const (
	tourCmdKShortcut  = "Ctrl+K"
	tourKubeShortcut  = "Ctrl+Shift+K"
	tourPrimaryMgrDoc = "winget source"
)

func tourTrayTitle() string { return locales.TourQuickTrayOther() }
