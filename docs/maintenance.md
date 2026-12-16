# Periodic Maintenance Registry

Hearth integrates with fast-moving external CLIs, package catalogs, AI providers, and framework scaffolders. Rather than letting hardcoded tables drift silently, this file tracks time-sensitive data in the repository, how often to review each area, and how to verify it.

## How Agents Should Use This File

- When working on a feature touching one of the areas below, or during release prep, check `Last verified` against `Cadence`.
- If an item is past due, mention it briefly (1-2 lines) and offer to refresh it in a follow-up task or PR. Do not silently edit unrelated catalogs during an unrelated bug fix or feature unless the user asks.
- After verifying or updating an entry, update its `Last verified` date (`YYYY-MM-DD`) in the table below.

## Time-Sensitive Catalogs & Tables

| Area | Files | What Drifts | Cadence | How to Verify | Last verified |
| --- | --- | --- | --- | --- | --- |
| Framework scaffolders | `internal/ops/scaffold.go`, `internal/ops/scaffold_unix.go`, `internal/ops/scaffold_windows.go`, `internal/ui/project_create.go` | Official CLI flags (`--yes`, starter kits, templates, DB/linter/adapter/add-on flags), beta status of `laravel new --go` / `--rust`, official installer URLs | Monthly | Run `--help` for each official CLI (or smoke-test on a VM) and check release notes for AdonisJS, Astro, Expo, Hono, Laravel CLI, Next.js, Nuxt, Rsbuild, SvelteKit (`sv`), TanStack CLI, Vite | 2026-12-14 |
| AI model token pricing | `internal/ai/prices.go` | Per-1M token input/output/cache prices and newly released model IDs / aliases | Monthly | Cross-check official pricing pages for Anthropic, OpenAI, Google Gemini, xAI, Moonshot/Kimi, and DeepSeek | 2026-12-15 |
| AI quota & limit providers | `internal/aiquota/providers_p1.go`, `internal/aiquota/providers_p2.go`, `internal/aiquota/model.go` | Provider quota API endpoints, auth headers, local credential/SQLite paths, and new subscription providers | Monthly | Check failing provider tests/reports and verify local token/session schemas for active agents | 2026-12-15 |
| AI coding agents & paths | `internal/ai/ai.go`, `internal/ai/mcp.go`, `internal/ai/mcp_permissions.go`, `internal/ops/mcp_permissions.go`, `internal/ai/usage_agents.go`, `internal/ai/radar.go` | Config/MCP/permissions/skills/hooks paths, allow-rule formats, process names, and session transcript formats for supported agents | Quarterly | Verify config locations, MCP permission rule syntax, and CLI names for supported agents (Claude Code, Codex, Cursor, Copilot CLI, Gemini CLI, OpenCode, Antigravity, Devin, Grok, Kimi) | 2026-12-13 |
| Tool install catalog | `internal/catalog/catalog.go` | Package names across Homebrew, WinGet, Scoop, APT, DNF, Pacman, `mise`, and official download URLs | Quarterly | Spot-check newly deprecated formulas/package IDs and `catalog_test.go` | 2026-12-03 |
| Dev server & framework detection | `internal/inventory/devserver.go`, `internal/projects/read.go`, `internal/ui/ports.go` | Dev runner wrapper names (`vp`, `@laravel/multiplex`, etc.), internal HMR/devtools ports, and project framework markers | Quarterly | Run dev servers for major frameworks and verify 1-row tray grouping, browser URL selection, and zero-orphan stop | 2026-12-06 |
| Runtime EOL & version feeds | `internal/versions/eol.go`, `internal/versions/agents.go` | `endoflife.date` product slugs, LTS schedules, and agent release registry URLs | Quarterly | Run `go test ./internal/versions` and verify feed URLs return valid schemas | 2026-12-15 |
| Curated skills catalogs | `internal/skillcatalog/catalog.go`, `internal/skillcatalog/skillssh.go` | Upstream GitHub org/repo paths and `skills.sh` API fields | Quarterly | Check catalog repository URLs and run `go test ./internal/skillcatalog` | 2026-12-15 |
| Repo agent skills | `.agents/skills/SOURCES.md` | Upstream skill revisions (`mygo-maintenance`, `golang-*`, Sketch skills) | Quarterly | Compare pinned commits/versions in `.agents/skills/SOURCES.md` against upstream | 2026-11-23 |
