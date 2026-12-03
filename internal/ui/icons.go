package ui

import (
	"fmt"
	"strings"
	"sync"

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
func iconOrLogo(c *ui.Context, key string, size float32, color ui.Color) {
	iconOrLogoOn(c, key, size, color, c.Theme().Dark)
}

// iconOrLogoOn is iconOrLogo for surfaces whose brightness can differ from the
// current theme (such as inverted active filter chips).
func iconOrLogoOn(c *ui.Context, key string, size float32, color ui.Color, darkBg bool) {
	if slug, ok := strings.CutPrefix(key, "brand/"); ok {
		if darkBg {
			if dark, has := loadIcon("logo/" + slug + "-dark"); has {
				ui.Image(c, dark).Size(size, size)
				return
			}
		}
		if logo, has := loadIcon("logo/" + slug); has {
			ui.Image(c, logo).Size(size, size)
			return
		}
	}
	ui.Icon(c, mustIcon(key)).Size(size, size).TextColor(color)
}

func mustIcon(key string) *ui.SVG {
	svg, ok := loadIcon(key)
	if !ok {
		panic("unknown icon " + key)
	}
	return svg
}
