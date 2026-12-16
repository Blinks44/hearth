package ui

import (
	"fmt"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/resources"
)

var (
	iconCacheMu sync.RWMutex
	iconCache   = map[string]*ui.SVG{}
)

// loadIcon parses "icons/<key>.svg" from the embedded icon catalog on first
// request and caches both hits and misses so unused icons stay unparsed.
func loadIcon(key string) (*ui.SVG, bool) {
	iconCacheMu.RLock()
	svg, cached := iconCache[key]
	iconCacheMu.RUnlock()
	if cached {
		return svg, svg != nil
	}
	data, err := resources.Icons.ReadFile("icons/" + key + ".svg")
	if err != nil {
		iconCacheMu.Lock()
		iconCache[key] = nil
		iconCacheMu.Unlock()
		return nil, false
	}
	parsed, err := ui.ParseSVG(data)
	if err != nil {
		panic(fmt.Errorf("parse icon %s: %w", key, err))
	}
	iconCacheMu.Lock()
	iconCache[key] = parsed
	iconCacheMu.Unlock()
	return parsed, true
}

// Icon returns the Lucide icon of that name, as in the Sketch document's
// icon/<name>. ui.Icon draws it in the color of the text.
func Icon(name string) *ui.SVG { return mustIcon("lucide/" + name) }

// iconOrLogo draws the icon of key ("lucide/<name>" or "brand/<slug>") size
// wide: a brand with a logo in colors, logo/<slug>, shows in them, in its
// logo/<slug>-dark variant on a dark theme when it has one; anything else is
// an icon in color.
func iconOrLogo(key string, size float32, color s.Color) {
	if slug, ok := strings.CutPrefix(key, "brand/"); ok {
		light, hasLight := loadIcon("logo/" + slug)
		dark, hasDark := loadIcon("logo/" + slug + "-dark")
		if hasDark && hasLight {
			c := ui.Current()
			ui.Image(func() ui.ImageSource {
				if c.Theme().Dark {
					return dark
				}
				return light
			}).Style(s.Width(size), s.Height(size))
			return
		}
		if hasDark {
			c := ui.Current()
			fallback := mustIcon(key)
			ui.Show(func() bool { return c.Theme().Dark }, func() {
				ui.Image(dark).Style(s.Width(size), s.Height(size))
			}, func() {
				ui.Icon(fallback).Style(s.Width(size), s.Height(size), s.TextColor(color))
			})
			return
		}
		if hasLight {
			ui.Image(light).Style(s.Width(size), s.Height(size))
			return
		}
	}
	ui.Icon(mustIcon(key)).Style(s.Width(size), s.Height(size), s.TextColor(color))
}

func mustIcon(key string) *ui.SVG {
	svg, ok := loadIcon(key)
	if !ok {
		panic("unknown icon " + key)
	}
	return svg
}
