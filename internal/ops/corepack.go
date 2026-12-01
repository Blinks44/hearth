package ops

import (
	"context"
	"errors"
	"slices"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/locales"
)

// CorepackPlan returns a plan that enables or disables Corepack shims via
// `corepack enable` / `corepack disable`.
func CorepackPlan(enable bool, corepackBin string, detect Detect) (Plan, error) {
	if corepackBin == "" {
		return Plan{}, ErrNoFix
	}
	sub := "disable"
	title := locales.JsCorepackDisableTitle()
	why := locales.JsCorepackDisableWhy()
	change := locales.JsCorepackDisableChange()
	if enable {
		sub = "enable"
		title = locales.JsCorepackEnableTitle()
		why = locales.JsCorepackEnableWhy()
		change = locales.JsCorepackEnableChange()
	}
	p := Plan{
		Title:   title,
		Why:     why,
		Steps:   []Step{{Argv: []string{corepackBin, sub}}},
		Changes: []string{change},
	}
	if detect != nil {
		p.Verify = func(ctx context.Context) (string, error) {
			st, err := detect(ctx)
			if err != nil {
				return "", err
			}
			active := corepackShimsPresent(st)
			if enable {
				if active {
					return locales.JsCorepackEnableCheckOk(), nil
				}
				return "", errors.New(locales.JsCorepackEnableCheckFail())
			}
			if !active {
				return locales.JsCorepackDisableCheckOk(), nil
			}
			return "", errors.New(locales.JsCorepackDisableCheckFail())
		}
	}
	return p, nil
}

func corepackShimsPresent(st inventory.ToolState) bool {
	return slices.ContainsFunc(st.Installations, func(in inventory.Installation) bool {
		return in.Source.Manager == "corepack" && in.Source.Shim && in.OnPath > 0
	})
}
