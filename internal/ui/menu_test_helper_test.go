package ui

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

// drawnMenuItems returns the labels of all menu items currently visible in an
// open in-window PopoverMenu (since Hearth uses ui.PopoverMenus rather than
// native system menus, ui.Tester.Menu only inspects system menus).
func drawnMenuItems(tt *ui.Tester) []string {
	if sys := tt.Menu(); len(sys) > 0 {
		return sys
	}
	all := tt.AccessAll()
	firstItem, lastItem := -1, -1
	for i, n := range all {
		if n.Role == ui.RoleMenuItem || n.Role == ui.RoleMenuItemCheckBox || n.Role == ui.RoleMenuItemRadio {
			if firstItem < 0 {
				firstItem = i
			}
			lastItem = i
		}
	}
	if firstItem < 0 {
		return nil
	}
	var out []string
	for i := firstItem; i <= lastItem; i++ {
		n := all[i]
		switch n.Role {
		case ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio:
			if n.Name != "" {
				out = append(out, n.Name)
			}
		case ui.RoleSeparator:
			out = append(out, "-")
		}
	}
	return out
}

// chooseDrawnMenuItem clicks a menu item (or hovers a submenu then clicks its
// child) in an open in-window PopoverMenu.
func chooseDrawnMenuItem(tt *ui.Tester, path ...string) error {
	if len(tt.Menu()) > 0 {
		return tt.ChooseMenuItem(path...)
	}
	if len(path) == 0 {
		return fmt.Errorf("empty menu path")
	}
	if len(drawnMenuItems(tt)) == 0 {
		return fmt.Errorf("ui: no menu shows")
	}
	for i := 0; i < len(path)-1; i++ {
		if err := tt.Hover(path[i]); err != nil {
			return err
		}
		tt.Advance(300 * time.Millisecond)
	}
	target := path[len(path)-1]
	// Check if target is disabled in the access tree (disabled items cannot be chosen).
	var disabled, found bool
	for _, n := range tt.AccessAll() {
		if (n.Role == ui.RoleMenuItem || n.Role == ui.RoleMenuItemCheckBox || n.Role == ui.RoleMenuItemRadio) && n.Name == target {
			found = true
			if n.Disabled {
				disabled = true
			}
			break
		}
	}
	if !found {
		return fmt.Errorf("ui: no menu item %q", target)
	}
	if disabled {
		return fmt.Errorf("ui: menu item %q is disabled", target)
	}
	return tt.Click(target)
}
