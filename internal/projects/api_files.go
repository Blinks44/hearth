package projects

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	maxAPIScanDepth = 2
	maxAPIFiles     = 40
)

var apiSkipDirs = map[string]bool{
	".git":         true,
	".hg":          true,
	".svn":         true,
	"node_modules": true,
	"vendor":       true,
	"dist":         true,
	"build":        true,
	"out":          true,
	"target":       true,
	".venv":        true,
	"venv":         true,
	".next":        true,
	".nuxt":        true,
	".svelte-kit":  true,
	".cache":       true,
	"coverage":     true,
	"__pycache__":  true,
	"testdata":     true,
}

var openAPINames = map[string]bool{
	"openapi.yaml": true,
	"openapi.yml":  true,
	"openapi.json": true,
	"swagger.yaml": true,
	"swagger.yml":  true,
	"swagger.json": true,
}

// readAPIFiles performs a bounded, strictly read-only walk of p.Dir (depth <= 2)
// to discover standard .http/.rest request files and OpenAPI/Swagger specs.
// It never performs network I/O or reads file contents.
func readAPIFiles(p *Project) {
	if p == nil || p.Dir == "" {
		return
	}
	var httpFiles []string
	var openAPIFiles []string

	var walk func(dir, relPrefix string, depth int)
	walk = func(dir, relPrefix string, depth int) {
		if len(httpFiles)+len(openAPIFiles) >= maxAPIFiles {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if len(httpFiles)+len(openAPIFiles) >= maxAPIFiles {
				return
			}
			name := entry.Name()
			rel := name
			if relPrefix != "" {
				rel = relPrefix + "/" + name
			}
			if entry.IsDir() {
				if depth >= maxAPIScanDepth {
					continue
				}
				lower := strings.ToLower(name)
				if apiSkipDirs[lower] || (strings.HasPrefix(name, ".") && lower != ".http" && lower != ".requests") {
					continue
				}
				walk(filepath.Join(dir, name), rel, depth+1)
				continue
			}
			lower := strings.ToLower(name)
			ext := filepath.Ext(lower)
			switch {
			case ext == ".http" || ext == ".rest":
				httpFiles = append(httpFiles, rel)
			case openAPINames[lower]:
				openAPIFiles = append(openAPIFiles, rel)
			}
		}
	}

	walk(p.Dir, "", 0)
	slices.Sort(httpFiles)
	slices.Sort(openAPIFiles)
	p.HTTPFiles = httpFiles
	p.OpenAPIFiles = openAPIFiles
}
