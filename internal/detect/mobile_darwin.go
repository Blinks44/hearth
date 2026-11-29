package detect

import (
	"os"
	"path/filepath"
	"strings"

	"howett.net/plist"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// applications is where Xcode is looked for; simulators where Xcode keeps
// the simulators' runtimes: mounted disk images under Volumes since Xcode
// 15, bundles in Profiles before.
var (
	applications = "/Applications"
	simulators   = "/Library/Developer/CoreSimulator"
)

// mobileDeveloperDir returns the active developer directory xcode-select uses,
// or "" when neither Xcode nor Command Line Tools is configured.
func mobileDeveloperDir() string {
	dir, _ := developerDir()
	return dir
}

// xcodes are the Xcode apps in /Applications, by their version.plist.
func xcodes() []inventory.XcodeApp {
	apps, _ := filepath.Glob(filepath.Join(applications, "Xcode*.app"))
	selected := mobileDeveloperDir()
	var out []inventory.XcodeApp
	for _, app := range apps {
		plist := plistStrings(filepath.Join(app, "Contents", "version.plist"))
		if plist["CFBundleShortVersionString"] == "" {
			continue
		}
		out = append(out, inventory.XcodeApp{Path: app, Version: plist["CFBundleShortVersionString"], Build: plist["ProductBuildVersion"],
			Selected: within(selected, app), AppStore: exists(filepath.Join(app, "Contents", "_MASReceipt"))})
	}
	return out
}

// simRuntimes are the simulators' runtimes, by their bundles' names:
// "iOS 18.2.simruntime".
func simRuntimes() []inventory.SimRuntime {
	mounted, _ := filepath.Glob(filepath.Join(simulators, "Volumes", "*", "Library", "Developer", "CoreSimulator", "Profiles", "Runtimes", "*.simruntime"))
	bundled, _ := filepath.Glob(filepath.Join(simulators, "Profiles", "Runtimes", "*.simruntime"))
	ids := simRuntimeIDs()
	var out []inventory.SimRuntime
	for _, p := range append(mounted, bundled...) {
		name := strings.TrimSuffix(filepath.Base(p), ".simruntime")
		platform, version, ok := strings.CutLast(name, " ")
		if !ok {
			continue
		}
		rt := inventory.SimRuntime{Platform: platform, Version: version, Path: p}
		if build := simVolumeBuild(p); build != "" {
			rt.ID = ids[build]
		}
		if rt.ID == "" {
			rt.ID = ids[platform+"\x00"+version]
		}
		out = append(out, rt)
	}
	return out
}

// simVolumeBuild extracts the build tag from a mounted runtime volume path
// such as ".../Volumes/iOS_22C150/...".
func simVolumeBuild(path string) string {
	rel, err := filepath.Rel(filepath.Join(simulators, "Volumes"), path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return ""
	}
	vol, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
	_, build, ok := strings.CutLast(vol, "_")
	if !ok {
		return ""
	}
	return build
}

// simRuntimeIDs reads CoreSimulator's images.plist (XML or binary) when present
// and maps build tags (and platform+version) to runtime image UUIDs.
func simRuntimeIDs() map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile(filepath.Join(simulators, "Images", "images.plist"))
	if err != nil {
		return out
	}
	var root struct {
		Images []struct {
			UUID        string `plist:"uuid"`
			RuntimeInfo struct {
				Build      string `plist:"build"`
				Version    string `plist:"version"`
				Identifier string `plist:"identifier"`
			} `plist:"runtimeInfo"`
		} `plist:"images"`
	}
	if _, err := plist.Unmarshal(data, &root); err != nil {
		return out
	}
	for _, img := range root.Images {
		uuid := strings.TrimSpace(img.UUID)
		if uuid == "" {
			continue
		}
		if build := strings.TrimSpace(img.RuntimeInfo.Build); build != "" {
			out[build] = uuid
		}
		if version := strings.TrimSpace(img.RuntimeInfo.Version); version != "" {
			runtimeID := strings.TrimSpace(img.RuntimeInfo.Identifier)
			for _, plat := range []string{"iOS", "watchOS", "tvOS", "xrOS", "visionOS"} {
				if strings.Contains(runtimeID, "."+plat+"-") {
					out[plat+"\x00"+version] = uuid
					if plat == "xrOS" {
						out["visionOS\x00"+version] = uuid
					}
				}
			}
		}
	}
	return out
}

// plistStrings reads the string values of a property list's top dictionary
// (XML or binary), as Xcode's version.plist.
func plistStrings(path string) map[string]string {
	values := map[string]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		return values
	}
	var raw map[string]any
	if _, err := plist.Unmarshal(data, &raw); err != nil {
		return values
	}
	for k, v := range raw {
		if s, ok := v.(string); ok {
			values[k] = s
		}
	}
	return values
}

// androidDefault is where Android Studio puts the SDK.
func androidDefault(_ sysenv.Env, home string) string {
	return filepath.Join(home, "Library", "Android", "sdk")
}

func androidStudios(_ sysenv.Env, home string) []string {
	return []string{filepath.Join(applications, "Android Studio.app"), filepath.Join(home, "Applications", "Android Studio.app")}
}
