//go:build darwin

package tunnel

import "os"

func extraTailscaleBinary() string {
	const appCLI = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"
	if info, err := os.Stat(appCLI); err == nil && !info.IsDir() {
		return appCLI
	}
	return ""
}
