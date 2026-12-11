package ops

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/blueprint"
	"github.com/Blinks44/hearth/internal/catalog"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/skillcatalog"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

var blueprintExtRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*\.[A-Za-z0-9][A-Za-z0-9._-]*$`)

// BlueprintEnvHint lists the environment variables a newly added MCP server
// expects the user to configure in Keychain after applying the blueprint.
type BlueprintEnvHint struct {
	Server string
	Vars   []string
}

// BlueprintApplyInput collects everything needed to build a single reviewed
// confirmation Plan from the user's selected Blueprint diff items.
type BlueprintApplyInput struct {
	Diff           blueprint.DiffResult
	Selected       map[string]bool
	ManagerChoices map[string]string
	Setup          Setup
	Env            sysenv.Env
	Editors        []inventory.Editor
	Agents         []inventory.Agent
	CatalogSkills  []skillcatalog.Skill
	AgentName      func(string) string
}

// BlueprintPlanSummary describes what the built plan installs and what manual
// follow-up remains (such as MCP required_env secrets or uncached skills).
type BlueprintPlanSummary struct {
	PlannedItems []string
	RequiredEnv  []BlueprintEnvHint
	ManualSkills []string
	ManualNotes  []string
}

// BlueprintPlan builds a single composite ops.Plan from the user's selected
// diff items. Each step preserves its own backup/undo rollback behavior, and
// secrets are never written into config files.
func BlueprintPlan(in BlueprintApplyInput) (Plan, BlueprintPlanSummary, error) {
	var summary BlueprintPlanSummary
	if len(in.Selected) == 0 {
		return Plan{}, summary, errors.New(locales.BlueprintNothingSelected())
	}
	agentName := in.AgentName
	if agentName == nil {
		agentName = func(id string) string { return id }
	}

	var (
		setupTools    []string
		setupEngine   string
		setupVersions = map[string]string{}
		setupManagers = map[string]string{}
		versionItems  []blueprint.DiffItem
		editorItems   []blueprint.DiffItem
		skillItems    []blueprint.DiffItem
		mcpItems      []blueprint.DiffItem
		instrItem     *blueprint.DiffItem
	)

	for _, it := range in.Diff.Items {
		if !in.Selected[it.Key] {
			continue
		}
		if it.Status == blueprint.StatusMatch || it.Status == blueprint.StatusUnsupported {
			continue
		}
		mgr := strings.TrimSpace(in.ManagerChoices[it.Key])
		if mgr == "" {
			mgr = it.PreferredManager
		}

		switch it.Section {
		case blueprint.SectionRuntimes:
			if it.Status == blueprint.StatusVersionDiff {
				versionItems = append(versionItems, it)
				continue
			}
			setupTools = append(setupTools, it.ID)
			if mgr != "" {
				setupManagers[it.ID] = mgr
			}
			if mgr == "mise" && ValidVersionSpec(it.WantVersion) {
				setupVersions[it.ID] = it.WantVersion
			}
		case blueprint.SectionCLI:
			setupTools = append(setupTools, it.ID)
			if mgr != "" {
				setupManagers[it.ID] = mgr
			}
		case blueprint.SectionDocker:
			setupTools = append(setupTools, "docker")
			if pkg := resolveEnginePackage(it.Title, mgr, in.Setup.GOOS); pkg != "" {
				setupEngine = pkg
			}
		case blueprint.SectionEditors:
			editorItems = append(editorItems, it)
		case blueprint.SectionSkills:
			skillItems = append(skillItems, it)
		case blueprint.SectionMCP:
			mcpItems = append(mcpItems, it)
		case blueprint.SectionInstructions:
			cp := it
			instrItem = &cp
		}
	}

	var (
		steps   []Step
		notes   []Note
		changes []string
		restart bool
	)
	addNotes := func(src []Note) {
		for _, n := range src {
			dup := slices.ContainsFunc(notes, func(x Note) bool {
				return x.Title == n.Title && x.Text == n.Text
			})
			if !dup {
				notes = append(notes, n)
			}
		}
	}

	// 1. Catalog tools (missing runtimes, CLI, Docker engine) via SetupPlan.
	if len(setupTools) > 0 {
		sc := in.Setup
		sc.Tools = setupTools
		sc.Have = maps.Clone(in.Setup.Have)
		if sc.Have == nil {
			sc.Have = map[string]bool{}
		}
		// If the user explicitly selected a different Docker engine, allow
		// SetupPlan to plan it even when another engine is already present.
		if setupEngine != "" {
			sc.Have["docker"] = false
			sc.Engine = setupEngine
		}
		sc.Versions = setupVersions
		sc.ManagerChoices = setupManagers
		sp, parts, err := SetupPlan(sc, in.Env)
		if err != nil {
			return Plan{}, summary, fmt.Errorf("blueprint setup plan: %w", err)
		}
		steps = append(steps, sp.Steps...)
		addNotes(sp.Notes)
		changes = append(changes, sp.Changes...)
		if sp.RestartTerminal {
			restart = true
		}
		for _, part := range parts {
			title := part.Tool
			if sc.Title != nil {
				title = sc.Title(part.Tool)
			}
			summary.PlannedItems = append(summary.PlannedItems, title)
		}
	}

	// 2. Version-diff runtimes: install requested version alongside existing.
	for _, it := range versionItems {
		mgr := strings.TrimSpace(in.ManagerChoices[it.Key])
		if mgr == "" {
			mgr = it.PreferredManager
		}
		if mgr == "" {
			mgr = "mise"
		}
		if vp, ok := VersionPlan(VersionInstall, VersionTarget{
			Tool:    it.ID,
			Title:   it.Title,
			Manager: mgr,
			Version: it.WantVersion,
		}, nil); ok {
			steps = append(steps, vp.Steps...)
			addNotes(vp.Notes)
			changes = append(changes, vp.Changes...)
			summary.PlannedItems = append(summary.PlannedItems, fmt.Sprintf("%s %s", it.Title, it.WantVersion))
			continue
		}
		// Fall back to SetupPlan with the chosen manager when VersionPlan does
		// not manage this manager (e.g. brew/winget).
		sc := in.Setup
		sc.Tools = []string{it.ID}
		sc.Have = maps.Clone(in.Setup.Have)
		if sc.Have == nil {
			sc.Have = map[string]bool{}
		}
		sc.Have[it.ID] = false
		if mgr != "" {
			sc.ManagerChoices = map[string]string{it.ID: mgr}
		}
		if mgr == "mise" && ValidVersionSpec(it.WantVersion) {
			sc.Versions = map[string]string{it.ID: it.WantVersion}
		}
		if sp, _, err := SetupPlan(sc, in.Env); err == nil {
			steps = append(steps, sp.Steps...)
			addNotes(sp.Notes)
			changes = append(changes, sp.Changes...)
			if sp.RestartTerminal {
				restart = true
			}
			summary.PlannedItems = append(summary.PlannedItems, fmt.Sprintf("%s %s", it.Title, it.WantVersion))
		}
	}

	// 3. Editor extensions via editor CLI (--install-extension).
	for _, it := range editorItems {
		ed, ok := findEditor(in.Editors, it.ID)
		if !ok {
			continue
		}
		cli := ed.CommandPath
		if cli == "" {
			cli = ed.CommandSource
		}
		if cli == "" {
			continue
		}
		installedCount := 0
		for _, ext := range it.MissingExtensions {
			if !blueprintExtRe.MatchString(ext) {
				continue
			}
			steps = append(steps, Step{
				Argv: []string{cli, "--install-extension", ext},
				Note: locales.BlueprintInstallExtNote(ed.Name, ext),
				Undo: &Step{
					Argv: []string{cli, "--uninstall-extension", ext},
					Note: locales.BlueprintRemoveExtNote(ed.Name, ext),
				},
			})
			changes = append(changes, fmt.Sprintf("+ %s · %s", ed.Name, ext))
			installedCount++
		}
		if installedCount > 0 {
			summary.PlannedItems = append(summary.PlannedItems, locales.BlueprintExtensionsCount(ed.Name, installedCount))
		}
	}

	// 4. AI Skills (from locally cached catalog skills when available).
	agentIDs := installedAgentIDs(in.Agents)
	for _, it := range skillItems {
		if it.Skill == nil {
			continue
		}
		catSkill, found := findCatalogSkill(in.CatalogSkills, it.Skill.Name)
		if !found {
			summary.ManualSkills = append(summary.ManualSkills, it.Skill.Name)
			summary.ManualNotes = append(summary.ManualNotes, locales.BlueprintManualSkillNote(it.Skill.Name))
			continue
		}
		targets := filterAgents(it.Skill.Agents, agentIDs)
		if len(targets) == 0 {
			targets = agentIDs
		}
		if len(targets) == 0 {
			continue
		}
		sp, err := SkillInstallAllPlanFor(catSkill, targets, "", in.Env, agentName)
		if err != nil {
			summary.ManualSkills = append(summary.ManualSkills, it.Skill.Name)
			summary.ManualNotes = append(summary.ManualNotes, locales.BlueprintManualSkillNote(it.Skill.Name))
			continue
		}
		steps = append(steps, sp.Steps...)
		addNotes(sp.Notes)
		changes = append(changes, sp.Changes...)
		summary.PlannedItems = append(summary.PlannedItems, "Skill · "+it.Skill.Name)
	}

	// 5. MCP servers (with ${VAR} env references only, never secret values).
	mcpFileAfter := map[string]string{}
	for _, it := range mcpItems {
		if it.MCP == nil {
			continue
		}
		targets := filterMCPAgents(it.MCP.Agents, agentIDs)
		if len(targets) == 0 {
			continue
		}
		def := mcpSpecToDef(*it.MCP)
		addedAny := false
		for _, agID := range targets {
			step, change, err := buildBlueprintMCPStep(it.MCP.Name, agID, def, in.Env, agentName, mcpFileAfter)
			if err != nil {
				continue
			}
			steps = append(steps, step)
			changes = append(changes, change)
			addedAny = true
		}
		if addedAny {
			summary.PlannedItems = append(summary.PlannedItems, "MCP · "+it.MCP.Name)
			if len(it.MCP.RequiredEnv) > 0 {
				summary.RequiredEnv = append(summary.RequiredEnv, BlueprintEnvHint{
					Server: it.MCP.Name,
					Vars:   slices.Clone(it.MCP.RequiredEnv),
				})
			}
		}
	}

	// 6. Global shared AI instructions (~/.agents/AGENTS.md).
	if instrItem != nil && instrItem.Instructions != nil && instrItem.Instructions.SharedAgentsMD {
		candidates := filterAgents(instrItem.Instructions.Agents, agentIDs)
		if len(candidates) == 0 {
			candidates = agentIDs
		}
		var linkable []string
		for _, id := range candidates {
			obs, ok := ai.AgentInstructions(id, in.Env)
			if ok && !obs.Native.Exists && !obs.Override.Exists {
				linkable = append(linkable, id)
			}
		}
		if ip, err := SharedInstructionsPlan(SharedInstructionsRequest{
			Text:       defaultBlueprintInstructionsText,
			LinkAgents: linkable,
		}, in.Env); err == nil {
			steps = append(steps, ip.Steps...)
			addNotes(ip.Notes)
			changes = append(changes, ip.Changes...)
			summary.PlannedItems = append(summary.PlannedItems, "~/.agents/AGENTS.md")
		}
	}

	if len(steps) == 0 {
		if len(summary.ManualNotes) > 0 {
			return Plan{}, summary, errors.New(strings.Join(summary.ManualNotes, "\n"))
		}
		return Plan{}, summary, errors.New(locales.BlueprintPlanEmpty())
	}

	if len(summary.RequiredEnv) > 0 {
		var parts []string
		for _, h := range summary.RequiredEnv {
			parts = append(parts, fmt.Sprintf("%s (%s)", h.Server, strings.Join(h.Vars, ", ")))
		}
		addNotes([]Note{{
			Title: locales.BlueprintEnvNoteTitle(),
			Text:  locales.BlueprintEnvNoteText(strings.Join(parts, "; ")),
			Tag:   "Keychain",
		}})
	}

	p := Plan{
		Title:           locales.BlueprintPlanTitle(len(summary.PlannedItems)),
		Why:             locales.BlueprintPlanWhy(),
		Action:          locales.BlueprintPlanAction(),
		Steps:           steps,
		Notes:           notes,
		Changes:         changes,
		RestartTerminal: restart,
	}
	return p, summary, nil
}

const defaultBlueprintInstructionsText = "# Global Agent Instructions\n\nShared workspace instructions managed by Hearth.\n"

func resolveEnginePackage(engineName, manager, goos string) string {
	if strings.EqualFold(engineName, "docker") {
		return ""
	}
	for _, m := range catalog.Engines {
		if !strings.EqualFold(m.Engine, engineName) {
			continue
		}
		if goos != "" && !slices.Contains(m.Systems(), goos) {
			continue
		}
		if manager != "" && m.Manager != manager {
			continue
		}
		if m.Package != "" && m.Manager != "installer" {
			return m.Package
		}
	}
	return ""
}

func findEditor(editors []inventory.Editor, id string) (inventory.Editor, bool) {
	for _, e := range editors {
		if e.ID == id {
			return e, true
		}
	}
	return inventory.Editor{}, false
}

func findCatalogSkill(skills []skillcatalog.Skill, name string) (skillcatalog.Skill, bool) {
	for _, sk := range skills {
		if strings.EqualFold(sk.Name, name) || strings.EqualFold(sk.Dir, name) {
			return sk, true
		}
	}
	return skillcatalog.Skill{}, false
}

func installedAgentIDs(agents []inventory.Agent) []string {
	var out []string
	for _, ag := range agents {
		if ag.ID != "" && !slices.Contains(out, ag.ID) {
			out = append(out, ag.ID)
		}
	}
	return out
}

func filterAgents(preferred, installed []string) []string {
	var out []string
	for _, id := range preferred {
		if slices.Contains(installed, id) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func filterMCPAgents(preferred, installed []string) []string {
	var capable []string
	for _, id := range installed {
		if id != "" && id != "aider" {
			capable = append(capable, id)
		}
	}
	if len(capable) == 0 {
		return nil
	}
	matched := filterAgents(preferred, capable)
	if len(matched) > 0 {
		return matched
	}
	return capable
}

func mcpSpecToDef(spec blueprint.MCPSpec) ai.MCPDef {
	def := ai.MCPDef{
		Transport: spec.Transport,
		Command:   spec.Command,
		Args:      slices.Clone(spec.Args),
		URL:       spec.URL,
	}
	if len(spec.RequiredEnv) > 0 {
		def.Env = make(map[string]string, len(spec.RequiredEnv))
		for _, k := range spec.RequiredEnv {
			def.Env[k] = "${" + k + "}"
		}
	}
	if len(spec.RequiredHeaders) > 0 {
		def.Headers = make(map[string]string, len(spec.RequiredHeaders))
		for _, h := range spec.RequiredHeaders {
			envName := strings.ToUpper(strings.NewReplacer("-", "_", " ", "_").Replace(h))
			def.Headers[h] = "${" + envName + "}"
		}
	}
	return def
}

func buildBlueprintMCPStep(name, agentID string, def ai.MCPDef, env sysenv.Env, names func(string) string, fileAfter map[string]string) (Step, string, error) {
	name, def, err := validateMCPDef(name, def)
	if err != nil {
		return Step{}, "", err
	}
	if agentID == "antigravity" && def.Transport == "sse" {
		return Step{}, "", errors.New(locales.AntigravityMcpSse())
	}
	title := names(agentID)
	path := ai.MCPFile(agentID, env, "")
	if path == "" {
		return Step{}, "", errors.New(locales.McpNoFile(title))
	}
	if _, ok := findServer(readServers(env, ""), agentID, name, ""); ok {
		return Step{}, "", errors.New(locales.McpAlready(name, title))
	}
	change := "+ " + name + " · " + title
	format := formatOf(agentID, path)
	switch format {
	case mcpClaude:
		raw := object("type", def.Transport, "command", def.Command, "args", def.Args, "env", def.Env, "url", def.URL, "headers", def.Headers)
		return Step{
			Argv: []string{"claude", "mcp", "add-json", "--scope", "user", name, string(raw)},
			Undo: &Step{
				Argv: []string{"claude", "mcp", "remove", "--scope", "user", name},
			},
		}, change, nil
	case mcpTOML:
		before, isNew, err := readChainedText(path, fileAfter)
		if err != nil {
			return Step{}, "", err
		}
		table, err := tomlDef(name, def)
		if err != nil {
			return Step{}, "", err
		}
		after := strings.TrimRight(before, "\n")
		if after != "" {
			after += "\n\n"
		}
		after += table
		fileAfter[path] = after
		return Step{Edit: &FileEdit{Path: path, Before: before, After: after, New: isNew}}, change, nil
	default:
		before, isNew, err := readChainedText(path, fileAfter)
		if err != nil {
			return Step{}, "", err
		}
		text := before
		if strings.TrimSpace(text) == "" {
			text = "{}\n"
		}
		key := "mcpServers"
		if format == mcpOpenCode {
			key = "mcp"
		}
		after, err := JSONSet(text, []string{key, name}, jsonDef(def, agentID, format))
		if err != nil {
			return Step{}, "", fmt.Errorf("%s: %w", path, err)
		}
		fileAfter[path] = after
		return Step{Edit: &FileEdit{Path: path, Before: before, After: after, New: isNew}}, change, nil
	}
}

func readChainedText(path string, fileAfter map[string]string) (text string, isNew bool, err error) {
	if prev, ok := fileAfter[path]; ok {
		return prev, false, nil
	}
	return readText(path)
}
