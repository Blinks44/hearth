package ai

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// appVersion is the version an Electron app's product.json (windsurfVersion
// for Devin Desktop / Windsurf) or package.json at path says; "" when neither does.
func appVersion(path string) string {
	if data, err := os.ReadFile(filepath.Join(filepath.Dir(path), "product.json")); err == nil {
		var prod struct {
			WindsurfVersion string `json:"windsurfVersion"`
		}
		if json.Unmarshal(data, &prod) == nil && prod.WindsurfVersion != "" {
			return prod.WindsurfVersion
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var pkg struct{ Version string }
	if json.Unmarshal(data, &pkg) != nil {
		return ""
	}
	return pkg.Version
}

// firstApp is the first of the app paths that is there, with the version
// its package.json, at the path pkg gives, says.
func firstApp(paths []string, pkg func(app string) string) (path, version string) {
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p, appVersion(pkg(p))
		}
	}
	return "", ""
}

func join(dir string, elem ...string) string {
	if dir == "" {
		return ""
	}
	return filepath.Join(append([]string{dir}, elem...)...)
}
