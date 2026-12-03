package pkgmgr

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/run"
)

// BrewDoctorIssue represents one structured warning parsed from `brew doctor`.
type BrewDoctorIssue struct {
	Kind         string // "unlinked", "cleanup", "warning"
	Title        string
	Detail       string
	ActionKind   string // "link", "cleanup", ""
	ActionTarget string // formula name for ActionKind == "link"
}

// BrewDoctorReport holds the parsed result of an on-demand `brew doctor` run.
type BrewDoctorReport struct {
	OK        bool
	Raw       string
	Issues    []BrewDoctorIssue
	CheckedAt time.Time
	Err       string
}

var brewLinkFormulaRe = regexp.MustCompile(`brew\s+link(?:\s+--[a-z-]+)*\s+([a-zA-Z0-9@._+/-]+)`)

// RunBrewDoctor executes `brew doctor` read-only and parses any warnings.
func RunBrewDoctor(ctx context.Context, r run.Runner, bin string, env []string) BrewDoctorReport {
	now := time.Now()
	if r == nil || bin == "" {
		return BrewDoctorReport{CheckedAt: now, Err: "brew binary not available"}
	}
	timeout := max(run.PackageTimeout(), 30*time.Second)
	res, err := r.Run(ctx, run.Cmd{
		Args:      []string{bin, "doctor"},
		Env:       env,
		Timeout:   timeout,
		MaxOutput: 1 << 20,
	})
	raw := strings.TrimSpace(combineOutput(res.Stdout, res.Stderr))
	if err != nil && raw == "" {
		return BrewDoctorReport{CheckedAt: now, Err: err.Error()}
	}
	report := ParseBrewDoctor(raw, res.ExitCode)
	report.CheckedAt = now
	return report
}

func combineOutput(stdout, stderr []byte) string {
	out := strings.TrimSpace(string(stdout))
	errOut := strings.TrimSpace(string(stderr))
	switch {
	case out == "":
		return errOut
	case errOut == "":
		return out
	default:
		return out + "\n" + errOut
	}
}

// ParseBrewDoctor parses `brew doctor` text output into structured issues.
func ParseBrewDoctor(raw string, exitCode int) BrewDoctorReport {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	report := BrewDoctorReport{Raw: raw}
	if raw == "" {
		report.OK = exitCode == 0
		return report
	}

	if exitCode == 0 && strings.Contains(raw, "Your system is ready to brew") && !strings.Contains(raw, "Warning:") {
		report.OK = true
		return report
	}

	// Split output into "Warning: ..." sections.
	lines := strings.Split(raw, "\n")
	var sections [][]string
	var cur []string
	for _, line := range lines {
		if strings.HasPrefix(line, "Warning:") {
			if len(cur) > 0 {
				sections = append(sections, cur)
			}
			cur = []string{strings.TrimSpace(strings.TrimPrefix(line, "Warning:"))}
			continue
		}
		if strings.HasPrefix(line, "Please note that these warnings are just used to help") {
			continue
		}
		if len(cur) > 0 {
			cur = append(cur, line)
		}
	}
	if len(cur) > 0 {
		sections = append(sections, cur)
	}

	if len(sections) == 0 {
		if exitCode == 0 {
			report.OK = true
			return report
		}
		first, rest, _ := strings.Cut(raw, "\n")
		report.Issues = []BrewDoctorIssue{{
			Kind:   "warning",
			Title:  strings.TrimSpace(first),
			Detail: strings.TrimSpace(rest),
		}}
		return report
	}

	for _, sec := range sections {
		title := strings.TrimSpace(sec[0])
		bodyLines := make([]string, 0, len(sec)-1)
		for _, l := range sec[1:] {
			trimmed := strings.TrimSpace(l)
			if trimmed == "" {
				continue
			}
			if strings.HasPrefix(trimmed, "Everything you need to know") {
				continue
			}
			bodyLines = append(bodyLines, trimmed)
		}
		detail := strings.Join(bodyLines, "\n")
		lower := strings.ToLower(title + "\n" + detail)

		issue := BrewDoctorIssue{
			Kind:   "warning",
			Title:  title,
			Detail: detail,
		}

		switch {
		case strings.Contains(lower, "unlinked kegs"):
			issue.Kind = "unlinked"
			if target := extractUnlinkedFormula(bodyLines, detail); target != "" {
				issue.ActionKind = "link"
				issue.ActionTarget = target
			}
		case strings.Contains(lower, "brew cleanup"):
			issue.Kind = "cleanup"
			issue.ActionKind = "cleanup"
		}
		report.Issues = append(report.Issues, issue)
	}
	report.OK = len(report.Issues) == 0 && exitCode == 0
	return report
}

func extractUnlinkedFormula(bodyLines []string, full string) string {
	if m := brewLinkFormulaRe.FindStringSubmatch(full); len(m) == 2 {
		target := strings.Trim(m[1], "\"'`.,;")
		if target != "" && target != "<formula>" && !strings.HasPrefix(target, "-") {
			return target
		}
	}
	// Fallback: Homebrew lists formula names as indented single tokens at the end of the warning.
	for _, rawLine := range slices.Backward(bodyLines) {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.Contains(line, " ") || strings.HasSuffix(line, ".") || strings.HasSuffix(line, ":") {
			continue
		}
		if validFormulaToken(line) {
			return line
		}
	}
	return ""
}

func validFormulaToken(s string) bool {
	if s == "" || strings.HasPrefix(s, "-") {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '@' || r == '.' || r == '_' || r == '-' || r == '+' {
			continue
		}
		return false
	}
	return true
}
