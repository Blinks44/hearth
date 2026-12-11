// Package blueprint exports, parses, and diffs declarative Hearth machine/team
// blueprints (hearth-blueprint.yaml). It is strictly pure (no I/O) and
// guarantees that no secrets, tokens, emails, or machine-specific paths appear
// in exported YAML.
package blueprint

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Blinks44/hearth/internal/catalog"
)

const (
	// FileName is the default file name offered when exporting a blueprint.
	FileName = "hearth-blueprint.yaml"
	// CurrentVersion is the blueprint schema version Hearth writes and reads.
	CurrentVersion = 1
)

var (
	// ErrInvalidBlueprint reports that a file is neither a valid Hearth
	// blueprint YAML nor a legacy hearth-set.json file.
	ErrInvalidBlueprint = errors.New("not a Hearth blueprint")
	// ErrNewerVersion reports that a blueprint declares a schema version newer
	// than this version of Hearth supports.
	ErrNewerVersion = errors.New("blueprint from a newer Hearth")
)

// Section identifies a top-level blueprint section.
type Section string

const (
	SectionRuntimes     Section = "runtimes"
	SectionCLI          Section = "cli"
	SectionDocker       Section = "docker"
	SectionEditors      Section = "editors"
	SectionSkills       Section = "skills"
	SectionMCP          Section = "mcp"
	SectionInstructions Section = "instructions"
)

// Blueprint is the versioned declarative schema for hearth-blueprint.yaml.
type Blueprint struct {
	Version  int                 `yaml:"version"`
	Name     string              `yaml:"name,omitempty"`
	Runtimes []RuntimeSpec       `yaml:"runtimes,omitempty"`
	CLI      []string            `yaml:"cli,omitempty"`
	Docker   *DockerSpec         `yaml:"docker,omitempty"`
	Editors  map[string][]string `yaml:"editors,omitempty"`
	AI       *AISpec             `yaml:"ai,omitempty"`
}

// RuntimeSpec declares one language runtime and optional target version and
// preferred manager hint.
type RuntimeSpec struct {
	ID      string `yaml:"id"`
	Version string `yaml:"version,omitempty"`
	Manager string `yaml:"manager,omitempty"`
}

// DockerSpec declares the preferred local container engine (such as Colima,
// Docker Desktop, OrbStack, Podman, or Docker Engine).
type DockerSpec struct {
	Engine string `yaml:"engine,omitempty"`
}

// AISpec groups portable AI coding assistant setup (without secrets or
// machine-specific paths).
type AISpec struct {
	Skills       []SkillSpec       `yaml:"skills,omitempty"`
	MCP          []MCPSpec         `yaml:"mcp,omitempty"`
	Instructions *InstructionsSpec `yaml:"instructions,omitempty"`
}

// SkillSpec declares a portable user-level AI skill by name and optional
// catalog/repository source.
type SkillSpec struct {
	Name   string   `yaml:"name"`
	Source string   `yaml:"source,omitempty"`
	Agents []string `yaml:"agents,omitempty"`
}

// MCPSpec declares an MCP server structure. Secret values are never stored:
// RequiredEnv and RequiredHeaders hold variable/header names only.
type MCPSpec struct {
	Name            string   `yaml:"name"`
	Transport       string   `yaml:"transport"`
	Command         string   `yaml:"command,omitempty"`
	Args            []string `yaml:"args,omitempty"`
	URL             string   `yaml:"url,omitempty"`
	RequiredEnv     []string `yaml:"required_env,omitempty"`
	RequiredHeaders []string `yaml:"required_headers,omitempty"`
	Agents          []string `yaml:"agents,omitempty"`
}

// InstructionsSpec declares shared global AI instructions (~/.agents/AGENTS.md)
// without exporting private instruction prose.
type InstructionsSpec struct {
	SharedAgentsMD bool     `yaml:"shared_agents_md,omitempty"`
	Agents         []string `yaml:"agents,omitempty"`
}

// ExportOptions selects which sections to include in an exported blueprint.
type ExportOptions struct {
	Runtimes     bool
	CLI          bool
	Docker       bool
	Editors      bool
	Skills       bool
	MCP          bool
	Instructions bool
}

// AllOptions returns ExportOptions with every section enabled.
func AllOptions() ExportOptions {
	return ExportOptions{
		Runtimes:     true,
		CLI:          true,
		Docker:       true,
		Editors:      true,
		Skills:       true,
		MCP:          true,
		Instructions: true,
	}
}

// ExportStats summarizes what Export included and what it stripped for privacy.
type ExportStats struct {
	Runtimes         int
	CLI              int
	Docker           int
	Editors          int
	Skills           int
	MCP              int
	Instructions     int
	SanitizedSecrets int
	SanitizedPaths   int
}

// TotalItems returns the total count of exported entries across all sections.
func (s ExportStats) TotalItems() int {
	return s.Runtimes + s.CLI + s.Docker + s.Editors + s.Skills + s.MCP + s.Instructions
}

// SelectedSections returns the number of enabled sections that have at least
// one item.
func (bp Blueprint) SelectedSections() int {
	n := 0
	if len(bp.Runtimes) > 0 {
		n++
	}
	if len(bp.CLI) > 0 {
		n++
	}
	if bp.Docker != nil && bp.Docker.Engine != "" {
		n++
	}
	if len(bp.Editors) > 0 {
		n++
	}
	if bp.AI != nil {
		if len(bp.AI.Skills) > 0 {
			n++
		}
		if len(bp.AI.MCP) > 0 {
			n++
		}
		if bp.AI.Instructions != nil && bp.AI.Instructions.SharedAgentsMD {
			n++
		}
	}
	return n
}

// IsEmpty reports whether bp declares no items in any section.
func (bp Blueprint) IsEmpty() bool {
	return bp.SelectedSections() == 0
}

// Marshal encodes bp as clean 2-space-indented YAML.
func Marshal(bp Blueprint) ([]byte, error) {
	if bp.Version == 0 {
		bp.Version = CurrentVersion
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(bp); err != nil {
		return nil, fmt.Errorf("encode blueprint yaml: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("close blueprint yaml encoder: %w", err)
	}
	return buf.Bytes(), nil
}

// Parse reads a hearth-blueprint.yaml document or a legacy hearth-set.json
// file and returns a normalized Blueprint.
func Parse(data []byte) (Blueprint, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return Blueprint{}, ErrInvalidBlueprint
	}

	// Backward compatibility with legacy hearth-set.json files.
	if bytes.HasPrefix(trimmed, []byte("{")) {
		tools, err := catalog.ParseSet(trimmed)
		if err == nil {
			return fromLegacySet(tools), nil
		}
		if errors.Is(err, catalog.ErrNewerSet) {
			return Blueprint{}, fmt.Errorf("legacy set: %w", ErrNewerVersion)
		}
	}

	var bp Blueprint
	dec := yaml.NewDecoder(bytes.NewReader(trimmed))
	if err := dec.Decode(&bp); err != nil {
		return Blueprint{}, fmt.Errorf("%w: %w", ErrInvalidBlueprint, err)
	}
	if bp.Version == 0 {
		return Blueprint{}, ErrInvalidBlueprint
	}
	if bp.Version > CurrentVersion {
		return Blueprint{}, fmt.Errorf("blueprint version %d: %w", bp.Version, ErrNewerVersion)
	}
	return normalizeBlueprint(bp), nil
}

func fromLegacySet(tools []string) Blueprint {
	bp := Blueprint{Version: CurrentVersion}
	for _, id := range tools {
		e, ok := catalog.Find(id)
		if !ok {
			continue
		}
		switch {
		case e.Group == catalog.Base:
			// Base package managers are installed automatically as dependencies.
		case e.Group == catalog.Language:
			bp.Runtimes = append(bp.Runtimes, RuntimeSpec{ID: e.ID})
		case e.ID == "docker":
			bp.Docker = &DockerSpec{Engine: "Docker"}
		default:
			bp.CLI = append(bp.CLI, e.ID)
		}
	}
	return bp
}

func normalizeBlueprint(bp Blueprint) Blueprint {
	bp.Name = strings.TrimSpace(bp.Name)

	// Deduplicate runtimes by lowercase ID.
	if len(bp.Runtimes) > 0 {
		seen := make(map[string]bool, len(bp.Runtimes))
		out := make([]RuntimeSpec, 0, len(bp.Runtimes))
		for _, r := range bp.Runtimes {
			id := strings.ToLower(strings.TrimSpace(r.ID))
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, RuntimeSpec{
				ID:      id,
				Version: strings.TrimPrefix(strings.TrimSpace(r.Version), "v"),
				Manager: strings.ToLower(strings.TrimSpace(r.Manager)),
			})
		}
		bp.Runtimes = out
	}

	if len(bp.CLI) > 0 {
		seen := make(map[string]bool, len(bp.CLI))
		out := make([]string, 0, len(bp.CLI))
		for _, id := range bp.CLI {
			id = strings.ToLower(strings.TrimSpace(id))
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, id)
		}
		bp.CLI = out
	}

	if bp.Docker != nil {
		bp.Docker.Engine = strings.TrimSpace(bp.Docker.Engine)
		if bp.Docker.Engine == "" {
			bp.Docker = nil
		}
	}

	if len(bp.Editors) > 0 {
		clean := make(map[string][]string, len(bp.Editors))
		for ed, exts := range bp.Editors {
			ed = strings.ToLower(strings.TrimSpace(ed))
			if ed == "" {
				continue
			}
			var list []string
			for _, ext := range exts {
				ext = strings.TrimSpace(ext)
				if validExtensionID(ext) && !slices.Contains(list, ext) {
					list = append(list, ext)
				}
			}
			if len(list) > 0 {
				slices.Sort(list)
				clean[ed] = list
			}
		}
		if len(clean) == 0 {
			bp.Editors = nil
		} else {
			bp.Editors = clean
		}
	}

	if bp.AI != nil {
		var skills []SkillSpec
		seenSkill := map[string]bool{}
		for _, s := range bp.AI.Skills {
			name := strings.TrimSpace(s.Name)
			if name == "" || strings.ContainsAny(name, `/\`) || seenSkill[name] {
				continue
			}
			seenSkill[name] = true
			s.Name = name
			s.Source = strings.TrimSpace(s.Source)
			s.Agents = cleanStringList(s.Agents)
			skills = append(skills, s)
		}
		bp.AI.Skills = skills

		var mcps []MCPSpec
		seenMCP := map[string]bool{}
		for _, m := range bp.AI.MCP {
			name := strings.TrimSpace(m.Name)
			if name == "" || seenMCP[name] {
				continue
			}
			seenMCP[name] = true
			m.Name = name
			m.Transport = strings.ToLower(strings.TrimSpace(m.Transport))
			if m.Transport == "" {
				if m.URL != "" {
					m.Transport = "http"
				} else {
					m.Transport = "stdio"
				}
			}
			m.Command = strings.TrimSpace(m.Command)
			m.URL = strings.TrimSpace(m.URL)
			m.RequiredEnv = cleanStringList(m.RequiredEnv)
			m.RequiredHeaders = cleanStringList(m.RequiredHeaders)
			m.Agents = cleanStringList(m.Agents)
			mcps = append(mcps, m)
		}
		bp.AI.MCP = mcps

		if bp.AI.Instructions != nil {
			bp.AI.Instructions.Agents = cleanStringList(bp.AI.Instructions.Agents)
			if !bp.AI.Instructions.SharedAgentsMD {
				bp.AI.Instructions = nil
			}
		}
		if len(bp.AI.Skills) == 0 && len(bp.AI.MCP) == 0 && bp.AI.Instructions == nil {
			bp.AI = nil
		}
	}

	return bp
}

func cleanStringList(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	slices.Sort(out)
	return out
}
