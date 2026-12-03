package projects

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Instructions describes the instruction files found in a project.
// State compares root AGENTS.md and CLAUDE.md, not the effective context of an agent session.
type Instructions struct {
	Agents, Claude  InstructionFile
	Gemini, Copilot InstructionFile
	CursorLegacy    InstructionFile
	Windsurf        InstructionFile
	CursorRules     []InstructionFile
}

// InstructionFile is a bounded, UTF-8 instruction file read during discovery.
type InstructionFile struct {
	Path         string
	Text         string
	Exists, Link bool
	Err          string
}

const maxCursorRuleFiles = 50

// ReadInstructions reads root and agent-specific project instruction files; failures stay on their file.
func ReadInstructions(dir string) Instructions {
	return Instructions{
		Agents:       readInstruction(filepath.Join(dir, "AGENTS.md")),
		Claude:       readInstruction(filepath.Join(dir, "CLAUDE.md")),
		Gemini:       readInstruction(filepath.Join(dir, "GEMINI.md")),
		Copilot:      readInstruction(filepath.Join(dir, ".github", "copilot-instructions.md")),
		CursorLegacy: readInstruction(filepath.Join(dir, ".cursorrules")),
		Windsurf:     readInstruction(filepath.Join(dir, ".windsurfrules")),
		CursorRules:  readCursorRules(dir),
	}
}

func readCursorRules(dir string) []InstructionFile {
	rulesDir := filepath.Join(dir, ".cursor", "rules")
	entries, err := os.ReadDir(rulesDir)
	if err != nil {
		return nil
	}
	var out []InstructionFile
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".mdc" && ext != ".md" {
			continue
		}
		f := readInstruction(filepath.Join(rulesDir, name))
		if !f.Exists {
			continue
		}
		f.Path = ".cursor/rules/" + name
		out = append(out, f)
		if len(out) >= maxCursorRuleFiles {
			break
		}
	}
	return out
}

// ExtraFiles returns non-AGENTS/CLAUDE project instruction files that exist,
// each with its project-relative Path populated.
func (in Instructions) ExtraFiles() []InstructionFile {
	var out []InstructionFile
	if in.Gemini.Exists {
		f := in.Gemini
		f.Path = "GEMINI.md"
		out = append(out, f)
	}
	if in.Copilot.Exists {
		f := in.Copilot
		f.Path = ".github/copilot-instructions.md"
		out = append(out, f)
	}
	if in.CursorLegacy.Exists {
		f := in.CursorLegacy
		f.Path = ".cursorrules"
		out = append(out, f)
	}
	if in.Windsurf.Exists {
		f := in.Windsurf
		f.Path = ".windsurfrules"
		out = append(out, f)
	}
	for _, f := range in.CursorRules {
		if f.Exists {
			out = append(out, f)
		}
	}
	return out
}

// HasAny reports whether the project has any recognized instruction file.
func (in Instructions) HasAny() bool {
	return in.Agents.Exists || in.Claude.Exists || in.Gemini.Exists || in.Copilot.Exists ||
		in.CursorLegacy.Exists || in.Windsurf.Exists || len(in.CursorRules) > 0
}

// EstimateTokens returns a rough LLM token estimate (~4 characters per token)
// for displaying instruction context footprint.
func EstimateTokens(text string) int {
	n := utf8.RuneCountInString(strings.TrimSpace(text))
	if n == 0 {
		return 0
	}
	return (n + 3) / 4
}

func readInstruction(path string) InstructionFile {
	var out InstructionFile
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return out
	}
	out.Exists = true
	if err != nil {
		out.Err = err.Error()
		return out
	}
	out.Link = info.Mode()&os.ModeSymlink != 0
	target, err := os.Stat(path)
	if err != nil {
		out.Err = err.Error()
		return out
	}
	if !target.Mode().IsRegular() {
		out.Err = fmt.Sprintf("not a regular file: %s", path)
		return out
	}
	f, err := os.Open(path)
	if err != nil {
		out.Err = err.Error()
		return out
	}
	defer func() { _ = f.Close() }()
	info, err = f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		out.Err = fmt.Sprintf("not a regular file: %s", path)
		return out
	}
	data, err := io.ReadAll(io.LimitReader(f, 256*1024+1))
	if err != nil {
		out.Err = err.Error()
		return out
	}
	if len(data) > 256*1024 {
		out.Err = fmt.Sprintf("instruction file exceeds 256 KiB: %s", path)
		return out
	}
	if !utf8.Valid(data) {
		out.Err = fmt.Sprintf("instruction file is not UTF-8: %s", path)
		return out
	}
	out.Text = string(data)
	return out
}

// State is missing, agents, claude, same, linked, different, or unreadable.
func (in Instructions) State() string {
	if in.Agents.Err != "" || in.Claude.Err != "" {
		return "unreadable"
	}
	a, c := instructionText(in.Agents.Text), instructionText(in.Claude.Text)
	switch {
	case a == "" && c == "":
		return "missing"
	case a == "":
		return "claude"
	case c == "":
		return "agents"
	case ImportsAgents(in.Claude.Text):
		return "linked"
	case a == c:
		return "same"
	default:
		return "different"
	}
}

func instructionText(text string) string {
	return strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
}

// ImportsAgents recognizes the standalone import Hearth writes, outside
// fenced code and HTML comments. Other import forms are left for manual review.
func ImportsAgents(text string) bool {
	fence := ""
	comment := false
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t") {
			continue
		}
		line = strings.TrimSpace(line)
		if comment {
			if strings.Contains(line, "-->") {
				comment = false
			}
			continue
		}
		if strings.HasPrefix(line, "<!--") {
			comment = !strings.Contains(line, "-->")
			continue
		}
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			mark := line[:3]
			switch fence {
			case "":
				fence = mark
			case mark:
				fence = ""
			}
			continue
		}
		if fence == "" && (line == "@AGENTS.md" || line == "@./AGENTS.md") {
			return true
		}
	}
	return false
}
