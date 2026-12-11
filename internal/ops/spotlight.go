package ops

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type spotlightBackend struct {
	set  func(dir string, excluded bool) error
	list func() ([]string, error)
}

var defaultSpotlightBackend = spotlightBackend{
	set:  sysenv.SetSpotlightExclusion,
	list: sysenv.SpotlightExclusions,
}

// SpotlightExcludePlan builds a reversible Plan that adds dir (or parentDir
// when excludeParent is toggled on) to macOS Spotlight Search Privacy.
func SpotlightExcludePlan(dir, parentDir, home string, excludeParent bool) Plan {
	return spotlightExcludePlan(dir, parentDir, home, excludeParent, defaultSpotlightBackend)
}

func spotlightExcludePlan(dir, parentDir, home string, excludeParent bool, backend spotlightBackend) Plan {
	dir = filepath.Clean(dir)
	if parentDir != "" {
		parentDir = filepath.Clean(parentDir)
	}
	target := dir
	if excludeParent && parentDir != "" {
		target = parentDir
	}
	display := spotlightTilde(target, home)

	plan := Plan{
		Title:  locales.SpotlightPlanTitle(display),
		Why:    locales.SpotlightPlanWhy(),
		Action: locales.SpotlightPlanAction(),
		Steps: []Step{{
			Note: locales.SpotlightPlanStep(display),
			Action: func(_ context.Context, logf func(string, ...any)) error {
				logf("spotlight: excluding %s", target)
				return backend.set(target, true)
			},
			Undo: &Step{
				Note: locales.SpotlightPlanUndo(display),
				Action: func(_ context.Context, logf func(string, ...any)) error {
					logf("spotlight: restoring %s", target)
					return backend.set(target, false)
				},
			},
		}},
		Notes: []Note{{
			Title: locales.SpotlightPlanNoteTitle(),
			Text:  locales.SpotlightPlanNoteText(display),
		}},
		Changes: []string{locales.SpotlightPlanChanged(display)},
		Verify: func(_ context.Context) (string, error) {
			exclusions, err := backend.list()
			if err != nil {
				return "", fmt.Errorf("verify spotlight exclusion: %w", err)
			}
			if !sysenv.SpotlightPathExcluded(target, exclusions) {
				return "", fmt.Errorf("%s is not in Spotlight Search Privacy", display)
			}
			return locales.SpotlightPlanVerified(display), nil
		},
	}

	if parentDir != "" && !strings.EqualFold(parentDir, dir) {
		parentDisplay := spotlightTilde(parentDir, home)
		plan.Toggle = &PlanToggle{
			Label:   locales.SpotlightPlanToggleLabel(parentDisplay),
			Caption: locales.SpotlightPlanToggleCaption(parentDisplay),
			Active:  excludeParent,
			Build: func(active bool) Plan {
				return spotlightExcludePlan(dir, parentDir, home, active, backend)
			},
		}
	}
	return plan
}

func spotlightTilde(path, home string) string {
	path = filepath.Clean(path)
	if home == "" {
		return path
	}
	home = filepath.Clean(home)
	if strings.EqualFold(path, home) {
		return "~"
	}
	prefix := home + string(filepath.Separator)
	if len(path) > len(prefix) && strings.EqualFold(path[:len(prefix)], prefix) {
		return "~" + string(filepath.Separator) + path[len(prefix):]
	}
	return path
}
