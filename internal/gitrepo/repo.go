// Package gitrepo reads local Git metadata without invoking Git.
package gitrepo

import (
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/ini.v1"
)

// Dirs resolves a checkout's Git and common directories. Use zero parents
// for package repositories, which must never inherit an enclosing origin.
func Dirs(dir string, parents int) (gitDir, commonDir string, ok bool) {
	dir = filepath.Clean(dir)
	for range parents + 1 {
		dot := filepath.Join(dir, ".git")
		if st, err := os.Stat(dot); err == nil {
			if st.IsDir() {
				return dot, dot, true
			}
			return linkedDirs(dot)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", "", false
}

func linkedDirs(dot string) (string, string, bool) {
	data, err := os.ReadFile(dot)
	if err != nil {
		return "", "", false
	}
	line := strings.TrimSpace(string(data))
	rest, has := strings.CutPrefix(line, "gitdir:")
	if !has {
		return "", "", false
	}
	target := strings.TrimSpace(rest)
	if target == "" {
		return "", "", false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(dot), target)
	}
	target = filepath.Clean(target)
	common := target
	if cdata, cerr := os.ReadFile(filepath.Join(target, "commondir")); cerr == nil {
		c := strings.TrimSpace(string(cdata))
		if c != "" {
			if !filepath.IsAbs(c) {
				c = filepath.Join(target, c)
			}
			common = filepath.Clean(c)
		}
	}
	return target, common, true
}

// OriginURL returns the configured origin. It may contain credentials.
func OriginURL(commonDir string) string {
	cfg, err := ini.LoadSources(ini.LoadOptions{
		AllowBooleanKeys:       true,
		AllowShadows:           true,
		AllowNonUniqueSections: true,
		Insensitive:            true,
		IgnoreInlineComment:    true,
	}, filepath.Join(commonDir, "config"))
	if err != nil {
		return ""
	}
	sec, err := cfg.GetSection(`remote "origin"`)
	if err != nil {
		return ""
	}
	key, err := sec.GetKey("url")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(key.Value())
}
