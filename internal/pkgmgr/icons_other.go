//go:build !darwin && !linux && !windows

package pkgmgr

import "github.com/Blinks44/hearth/internal/inventory"

func nativePackageIconKey(inventory.PackageManager, inventory.SystemPackage) string { return "" }

func readNativePackageIcon(inventory.PackageManager, inventory.SystemPackage) ([]byte, bool, bool) {
	return nil, false, false
}
