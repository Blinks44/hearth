package sysenv

import (
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"

	"github.com/Blinks44/hearth/internal/inventory"
)

func pathKey(dir string) string { return strings.ToLower(filepath.Clean(dir)) }

// pathEntryUsed reports that commands are looked up in dir: cmd, PowerShell
// and Go's exec.LookPath skip empty entries, as the trailing ";" of a fresh
// Windows user Path makes, so they do not mean the working directory.
func pathEntryUsed(dir string) bool { return dir != "" }

func pathSources(Env) map[string][]inventory.PathSource {
	out := map[string][]inventory.PathSource{}
	addSource := func(dir, label string) {
		if !pathEntryUsed(dir) {
			return
		}
		key := pathKey(dir)
		for _, existing := range out[key] {
			if existing.File == label {
				return
			}
		}
		out[key] = append(out[key], inventory.PathSource{File: label})
	}
	for _, src := range []struct {
		root       registry.Key
		key, label string
	}{
		{registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`, `HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Environment\Path`},
		{registry.CURRENT_USER, `Environment`, `HKCU\Environment\Path`},
	} {
		expanded, raw, err := registryPathValues(src.root, src.key)
		if err != nil {
			continue
		}
		for _, dir := range filepath.SplitList(expanded) {
			addSource(dir, src.label)
		}
		if raw != "" && raw != expanded {
			for _, dir := range filepath.SplitList(raw) {
				addSource(dir, src.label)
			}
		}
	}
	return out
}

// registryPath reads the Path value of a key, expanding %VAR% references.
func registryPath(root registry.Key, key string) (string, error) {
	expanded, _, err := registryPathValues(root, key)
	return expanded, err
}

// registryPathValues reads the Path value of a key, returning both the
// %VAR%-expanded value and the raw value so unexpanded placeholders still
// resolve their registry source.
func registryPathValues(root registry.Key, key string) (expanded, raw string, err error) {
	k, err := registry.OpenKey(root, key, registry.QUERY_VALUE)
	if err != nil {
		return "", "", fmt.Errorf("open %s: %w", key, err)
	}
	defer k.Close() //nolint:errcheck // a read-only key: nothing to lose on close
	v, typ, err := k.GetStringValue("Path")
	if err != nil {
		return "", "", fmt.Errorf("read %s\\Path: %w", key, err)
	}
	raw = v
	expanded = raw
	if typ == registry.EXPAND_SZ {
		if expanded, err = registry.ExpandString(raw); err != nil {
			return "", "", fmt.Errorf("expand %s\\Path: %w", key, err)
		}
	}
	return expanded, raw, nil
}
