package ui

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestDesignSystemGuards enforces key Hearth design-system invariants across
// all non-test UI source files so visual tokens, controls, and dark-mode
// surfaces do not drift over time (see docs/design.md).
func TestDesignSystemGuards(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}

	var violations []string
	tokenFiles := map[string]bool{
		"theme.go":       true,
		"log_drawer.go":  true,
		"welcome_art.go": true,
	}
	forbiddenHex := []string{
		`Hex("#1D1B18")`,
		`Hex("#F3EFEA")`,
		`Hex("#4A443E")`,
		`Hex("#2F2B27")`,
		`Hex("#1C1A18")`,
	}

	for _, ent := range entries {
		name := ent.Name()
		if ent.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)

		// 1. Shared console / dark-action hex colors must come from theme.go / log_drawer.go tokens.
		if !tokenFiles[name] {
			for _, hex := range forbiddenHex {
				if strings.Contains(src, hex) {
					violations = append(violations, name+": hardcoded "+hex+" (use theme.go / log_drawer.go token)")
				}
			}
		}

		// 2. Inner row hairlines (top/bottom 1px borders) must use pal.Line, not pal.Divider.
		for lineNo, line := range strings.Split(src, "\n") {
			if strings.Contains(line, "BorderColor(pal.Divider)") &&
				(strings.Contains(line, "BorderWidth(1, 0, 0, 0)") || strings.Contains(line, "BorderWidth(0, 0, 1, 0)")) {
				violations = append(violations, name+":"+strconv.Itoa(lineNo+1)+": inner row divider must use pal.Line instead of pal.Divider")
			}
		}
	}

	if len(violations) > 0 {
		t.Fatalf("design system violations:\n  %s", strings.Join(violations, "\n  "))
	}
}
