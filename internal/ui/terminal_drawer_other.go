//go:build !darwin

package ui

import "github.com/Blinks44/hearth/locales"

func termOpenLinkHint(url string) string {
	return locales.KubeTermOpenLinkCtrl(url)
}
