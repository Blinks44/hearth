# Changelog

All notable changes to Hearth are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.6.0] - 2026-12-16

### Added

- **API Client & Live HTTP/HTTPS Traffic Inspector:** Native local client for HTTP/HTTPS (REST & GraphQL), WebSocket, and SSE with standard `.http`/`.rest` file discovery and editing (saved via confirmed diff plans), personal collections, and `curl` / OpenAPI / Postman importers. Includes `Local` / `Staging` / `Prod` environments with OS Keychain secret variables, a `Prod` mutation guard with temporary session unlock, `httptrace` timings, JSONPath extraction, structural response diff, and an opt-in Live HTTP & Webhook Inspector (over local domains, preview tunnels, and an opt-in loopback forward proxy with allowlisted TLS decryption) plus read-only `get_recent_http_traffic` in Hearth MCP.
- **Zero-Agent Remote Servers (SSH):** Pure-Go SSH catalog and live Linux inspector with `~/.ssh/config` discovery (recursive `Include` and source badges), strict `known_hosts` fingerprint confirmation, OS Keychain password storage, `ProxyJump` / `ProxyCommand`, and Quick Connect. Live single-session view adds 3-second CPU history charts, memory/swap, disk usage, top processes, `systemd` units with `journalctl -f` streaming, listening ports with 1-click local port-forwards, single-file preview/download/upload (`.env` masked), an embedded multi-tab SSH terminal drawer, and 1-click bridges to Database Viewer and Docker over SSH.
- **GitHub & GitLab Hub:** Connect GitHub (`gh`) and GitLab (`glab` or self-hosted with custom CA `.pem`) hosts from the Git page to browse your PR/MR inbox, groups and repositories, diffs, comments, and CI pipeline jobs with ANSI log streaming, plus confirmed Create/Edit/Approve/Merge/Close/Retry/Cancel actions and a contextual GitHub/GitLab tab inside matching projects.
- **MongoDB, SQL Server (MSSQL), ClickHouse & Search Engines in Database Viewer:** Pure-Go adapters and detection for SQL Server, ClickHouse (read-only OLAP over HTTP), MongoDB (collection browser, `Find`, read-only `Aggregate`, JSON diff edits), and Elasticsearch / OpenSearch / Meilisearch (indices, mappings, query DSL search, diff-confirmed document edits), plus improved detection for TimescaleDB, CockroachDB, Valkey, and Dragonfly, and read-only Hearth MCP support (`db_schema`/`db_query`) for MSSQL, ClickHouse, and MongoDB.
- **Kubernetes multi-kind cleanup & expanded project starters:** Added secret-safe deletion for Kubernetes Secrets, Policies (HPA/PDB/Quota/LimitRange), NetworkPolicies, and CRDs, mixed-kind bulk deletion in dependency order, namespace cleanup by name/label, workload "Delete with related", stale Hearth binary path detection in agent MCP configs with 1-click update, and expanded framework starters and scaffold add-ons.

### Changed

- **MyGo 1.0 & Unified Design System:** Migrated the UI and host runtime to `mygo` v1.0 (`v1.0.0-beta.13`) with domain-scoped reactive signals, native split views, syntax-highlighted code editors (SQL, Redis, instructions, kubeconfig), and `editor.DiffView` for API response diffs. Refreshed light/dark surface and contrast tokens, moved the sidebar flush to the window edge on warm stone chrome beside a rounded content island with OS vibrancy and scroll edge fade, unified collapsible sections and disclosure motion, and switched the macOS menu bar flyout to a native `NSPopover`.
- **Faster Package Managers & live reactivity:** Decoupled package icon notifications from scan invalidation, checked package actions lazily per row, and stabilized Services & Ports rows during 3-second live polling.

### Fixed

- Fixed dark-mode contrast regressions across buttons, popovers, selects, and MongoDB/Search database views, submenu highlight contrast in brand menu items, Servers live auto-refresh wakeup, and Agents layout void when the inspector is open.
- Added `glab` (GitLab CLI) to the install catalog and CLI detector, enabled `Cmd+W` window close on macOS, and localized shortcut recorder prompts across `ru`, `de`, `es`, and `fr`.

## [1.5.1] - 2026-12-13

### Changed

- Lower steady-state and peak memory usage by setting a 96 MiB soft Go memory limit (unless `GOMEMLIMIT` is set), releasing OS memory after skill catalog fetches and database session closes, and unloading the in-memory AI usage cache between scans.
- Evict per-page UI caches (decoded package icons, skill file previews, markdown previews, idle database view buffers, model details, and cached Kubernetes cluster views) when navigating away from those screens instead of waiting until the window is hidden.
- Slow Resources polling from 2s to 5s while the window is unfocused so the renderer can enter idle and release transient frame and text buffers.

## [1.5.0] - 2026-12-13

> **macOS note (Universal build retiring soon):** Earlier versions of Hearth shipped as a single Universal build (~94 MB). Hearth now ships separate Apple Silicon (`arm64`) and Intel (`amd64`) builds (~45 MB). Auto-updates for the older Universal build will keep working for only 1-2 more releases before being retired. If you originally installed the Universal build and have only been auto-updating, reinstall with the latest DMG for your Mac (or run `brew reinstall --cask blinks44/tap/hearth`) to switch to the smaller native build.

### Added

- First-run 6-step onboarding tour (replayable from Settings) introducing Hearth's main workspaces.
- Configure a local HTTPS domain for a project, route it to a development server, and share a preview through a tunnel.
- Save workspace launch presets, manage Git worktrees, and review setup steps after cloning a project.
- Browse database tables, filter rows, run SQL, explore Redis keys, and preview backup commands.
- Export an Environment Blueprint, compare it with another machine, and review the changes before applying them.
- Manage WSL2 distributions and set up Docker Engine from the Windows Docker page.
- Switch between MCP profiles, manage per-agent MCP tool permissions, and inspect live agent sessions. Hearth MCP can now inspect running services and query databases you explicitly allow for read-only access.
- Review suggested Spotlight exclusions for development folders on macOS.

### Changed

- Standardized grouped tables as separate islands with unified headers, normalized control heights and typography, and tightened header switchers and truncated-only tooltips.
- Check Homebrew and Scoop manifests online without updating local repositories. APT and DNF use separate caches. Pacman uses `checkupdates` when available. The Updates page indicates when a local index needs refreshing.
- Reduce idle wakeups and tray file descriptor usage. Package rows now open their details when clicked.

### Fixed

- Exclude background ACP and MCP servers from the tray session list. Show activity times only when an agent reports them or a session file changes.
- Respect Scoop holds and bucket changes, including buckets installed from archives. Detect updates to packages with numeric revisions.
- Open SQLite files on Windows through the read-only MCP connection, including paths with spaces and `#`.
- Detect Homebrew cask versions for coding agents without launching their executables.

## [1.4.0] - 2026-12-07

> **macOS note (smaller app size):** Earlier versions of Hearth shipped as a single Universal build (~94 MB). Hearth now provides separate Apple Silicon (`arm64`) and Intel (`amd64`) builds (~45 MB). If you installed Hearth before that split and have only been auto-updating, reinstalling with the latest DMG for your Mac (or via `brew reinstall --cask blinks44/tap/hearth`) cuts the app size roughly in half. Auto-updates for the older Universal build will keep working for a few more releases and will then be retired.

### Added

- **New Project wizard (13 frameworks):** Start new projects right from Hearth using official starter templates for Next.js, Nuxt, Vite, SvelteKit, Astro, TanStack Start, Rsbuild, AdonisJS, Hono, Expo, Laravel, Go, and Rust. Pick templates, databases, linters, and package managers, install missing runtimes in one click, preview the exact command first, and add the finished project to Hearth automatically.
- **Redesigned System Resources & live Network monitor:** Upgraded Resources into a practical day-to-day system and task monitor alongside your dev stack. Added a live Network card (download/upload speeds, 1-minute chart, and session totals), clickable column sorting (`Process`, `CPU`, `Memory`), app icons next to processes, Group-by-app mode for multi-process apps, memory share bars, clickable Dev stack filtering, and an expandable process inspector with working folder, app path, parent process jump, listening ports, command line, and safe Stop / Force quit actions.
- **Much broader Disk Cleanup:** Finds and safely cleans many more developer, IDE, mobile, ML, and AI-agent caches (including Playwright, Cypress, Electron, Poetry, pre-commit, Gradle, Maven, NuGet, Composer, Bundler, SwiftPM, CocoaPods, Xcode archives and device support, Android SDK, Hugging Face, PyTorch, and old JetBrains IDE data folders), plus extra project build folders (`.next`, `.output`, `.tanstack`, `.astro`, `.wrangler`, `.mypy_cache`, `.ruff_cache`, `.dart_tool`, `.zig-cache`, `_build`, `.terraform`, and more). Heavy or caution items stay unchecked by default.
- **1-click restart for external dev servers:** Restart running dev servers for your tracked projects directly from Services & Ports or the menu bar / tray popover, even if they were originally started in an external terminal.

### Changed

- **Smarter dev server grouping and clean shutdown:** Multi-process framework servers (Next.js, Nuxt, Vite, Laravel, Expo, and others) now group cleanly into a single row with accurate clickable local URLs, and stopping them shuts down the whole process chain cleanly instead of leaving stray background processes behind.
- **Consistent, snappier Kubernetes workspace:** Unified tables, detail panels, close buttons, and action bars across Pods, Deployments, Services, Secrets, Helm Releases, Nodes, Storage, Access, Events, and Custom Resources so layouts stay steady as you switch tabs. Helm Releases and Access now reuse the cluster cache instead of reloading every time you switch back.
- **Old JetBrains versions in Editors:** Superseded JetBrains IDE folders now also appear directly on the Editors screen so you can inspect and clear old IDE versions in one place.
- **Visual polish and smoother navigation:** Added animated tab and sidebar indicators, clearer command previews, a steadier Databases layout, refreshed screenshots, and updated translations across all 6 languages.

### Fixed

- **Better process and disk metrics on Windows and Linux:** Switched Linux and Windows system monitoring to a more reliable cross-platform metrics backend, bringing command lines, working folders, and thread counts to the Windows process inspector and fixing Linux filesystem labels.
- **Kubernetes cache freshness and table polish:** Fixed stale cache resets when switching clusters or namespaces and smoothed out column alignment across Kubernetes tabs.

## [1.3.2] - 2026-12-04

### Added

- **Kubernetes Pods `Age` column & sorting:** Added a sortable `Age` column to Kubernetes Pods. Owner groups display the newest pod's age (with the full age range in the tooltip when pods differ) and sort by their newest pod, while individual pod rows sort by creation time. Also added sortable `Age` columns to Services, Secrets, Nodes, Namespaces, and Policies.

### Changed

- **Canonical Kubernetes & Docker tables:** Aligned Kubernetes and Docker tables to the canonical column order (moving `Pods` readiness directly after `Name` in Services and keeping `Status` aligned across Pods and Deployments) and right-aligned monospace numeric and time columns (`Age`, `Uptime`, `CPU`, `Memory`, `Size`, `Created`, `Revision`, `Count`) with left-side sort chevrons.
- **Upgraded `mygo` to v0.11.1 & packaging docs:** Upgraded `github.com/egoist/mygo` from v0.10.0 to v0.11.1, replaced custom truncation, shortcut formatting, and markdown frontmatter helpers with built-in `mygo` APIs (`Element.Truncated()`, `ui.ShortcutText`, `Markdown.EnableFrontmatter()`), and added Linux `.rpm` packages and `install.sh` / `install.ps1` instructions to `README.md` and the website.

### Fixed

- **macOS hidden window Space behavior:** Toggled `NSWindowCollectionBehaviorMoveToActiveSpace` while the main window is hidden so reopening Hearth from the menu bar or shortcut shows it on the active Space without pulling an already-visible window across Spaces.
- **Helm rollback tooltip guard:** Avoided attaching a disabled rollback tooltip when no previous Helm revision exists.

## [1.3.1] - 2026-12-03

### Added

- **Package catalog split-view inspector:** Clicking any search result on the Package Managers `Install` tab now opens a split detail pane with on-demand metadata from the manager (`brew info --json=v2`, `apt-cache show`, `dnf info`, `pacman -Si`, `zypper info`, `apk info`, `flatpak remote-info`, `snap info`, `winget show`, `scoop info`, `choco info`), showing version, description, repository/tap/bucket, license, size, website, dependencies, and install action.

### Changed

- **Cleaner Package Managers UI:** Replaced repeated `Install…` buttons in catalog search rows with compact download icon buttons, removed the redundant `Managed by Hearth` badge from Package Managers headers and cards (keeping `read only` for unmanaged managers like Nix), and matched icon button heights with primary buttons in package detail action bars.

### Fixed

- **Double and dark-console tooltips:** Removed remaining duplicate tooltips on Quotas provider actions, Kubernetes drawers, and embedded terminal controls, adjusted dark console tooltips so they stay readable against the dark terminal surface, and added a guard test (`tooltips_guard_test.go`) preventing nested or duplicate tooltip triggers.
- **Scoop, WinGet, Snap & Chocolatey catalog queries:** Fixed Scoop catalog search under Windows PowerShell 5.1 (preserving `PSCustomObject` table output via `Out-String` and treating `no matches found` exit code 1 as an empty result), supported localized `winget show` field labels and newer Scoop `Source` headers, handled ASCII `^` channel markers in `snap info` (parsed via `yaml/v3`), and stripped 1-space indentation in `choco info` output.

## [1.3.0] - 2026-12-03

### Added

- **Embedded Kubernetes & Docker terminals and log console:** Interactive multi-tab pod exec and Docker container shell drawer backed by `charmbracelet/x/vt` with ANSI colors, clickable URLs, search, text selection, blinking cursor, PTY resize, and drag-resizable drawer height. Unified log drawer adds severity highlights, lazy JSON pretty-printing for expanded entries, and multi-pod streaming.
- **Kubernetes observability, KV editor & local clusters:** Added cluster CPU/RAM trend charts, cluster events table, ConfigMap/Secret key-value editor, Helm revision diff and YAML edit, and local cluster discovery/lifecycle for `kind`, `minikube`, `k3d`, Colima, and OrbStack.
- **Docker Compose controls, Engine metrics & image pull:** Added historical container CPU/RAM charts (`15m` / `1h` / `6h`), Compose Up split-button options (`--build`, `--force-recreate`, `--remove-orphans`), Compose down/pull/volume plans, Docker Hub image pull dialog, and Colima `--mount-inotify` support on macOS.
- **Git workspace & SSH setup:** Added Git readiness checklist, global `user.name`/`user.email` inline editor, SSH config parsing with `Include` support, on-demand `ssh -T` host probes, SSH key creation and GitHub/GitLab publish dialogs, GPG/SSH commit signing setup, and interactive project Git branch switcher (`fetch --prune`, switch, `pull --ff-only`).
- **Databases, Services & Ports, and CLI & Clouds:** Added passwordless TCP/protocol database ping, 1-click DSN copy, data directory sizing, read-only SQLite 3 discovery in projects, live Services & Ports auto-refresh with Process Inspector split-pane, expanded cloud/DevOps CLI catalog with profile switching, and AWS SSO local cache expiry checks.
- **Packages, Mobile, Editors & JS managers:** Added native local app icons on macOS, Linux, and Windows, aligned package size column, opt-in full app data removal (`--zap`, `--purge`, `--delete-data`), grouped package dependencies on Updates, global/project `.npmrc` views (tokens hidden) and Corepack controls, Zed/Neovim/Sublime Text detection, and on-demand mobile simulator/AVD controls, `flutter doctor`, and Android SDK license checks.
- **AI workspace & System tools:** Expanded Agents, Skills, MCP, Instructions, Local Models, Usage, and Quotas views; added Environment Variables inspector with secret/URL masking, on-demand reveal, and 30-second clipboard auto-clear; added `--no-rehash` fix for slow `pyenv`/`rbenv` startup lines, global show/hide hotkey, auto-scan interval and timeout settings, and live entities in Command Palette (`Cmd+K` / `Ctrl+K`).
- **Custom macOS DMG packaging:** Switched macOS DMG builds to `dmgbuild` with Finder layout and HiDPI background assets.

### Changed

- **Redesigned Overview, Projects & unified navigation:** Added compact Overview status strip, pinned Overview tools, tabbed/filterable Projects list, browser-like back/forward history, clickable breadcrumbs, toolbar `(i)` help popovers, unified row action buttons, animated popover menus, and version pinning / release ignoring on Updates.
- **Faster scans & lower idle CPU/RAM:** Added targeted post-operation UI updates without waiting for full rescans, per-scan command deduplication, mtime/size-keyed caches, direct Docker Unix socket HTTP transport, lazy on-demand SVG icon parsing, precomputed theme palettes, per-frame UI memoization (`issues`, `updates`, `cleanup`, package tables), shared read-only SQLite opener with bounded page cache (`cache_size(-512)` + `shrink_memory`), LRU-bounded Kubernetes API client cache, zero idle main-thread wakeups while hidden in tray, and automatic pausing of watchers/streams and eviction of reloadable UI caches on window hide.
- **Library migrations & code cleanup:** Replaced custom JSON, plist, Kubernetes quantity, `.env`, INI/gitconfig, shell-argument, and Starlark parsers with pure-Go libraries (`godotenv`, `gopkg.in/ini.v1`, `google/shlex`, `starlark-go`, etc.), split `main.go` into focused host wiring files, localized remaining hardcoded UI strings, pruned unused locale keys, and edited all 6 catalogs (`en`, `de`, `es`, `fr`, `ru`, `zh-Hans`) for natural technical copy.

### Fixed

- **Scan reliability & live status sync:** Skipped macOS Desktop, Documents, and Downloads during automatic scans (with opt-in check in Cleanup), hardened Homebrew timeouts with stale-cache fallback, transitioned local databases to stopped when live listener probes stop seeing their ports, coalesced mid-flight port refreshes, guarded tray container refreshes with sequence numbers, and fixed Antigravity quota parsing for Gemini and exhausted buckets.
- **Packaging & E2E checks:** Fixed stale `/system/path` and `/overview` expectations in `e2e/e2e_test.go` and updated `resources/NOTICE.txt` with all added dependency licenses.

## [1.2.0] - 2026-11-28

### Added

- **System Resources view & tray strip:** Cross-platform, zero-cgo monitoring of CPU, per-core utilization (including Apple Silicon P-core / E-core breakdown and adaptive core capsules for any core count), macOS thermal state, Memory & Swap with pressure status, primary disk usage and I/O throughput with inline Cleanup shortcut, Dev stack RAM attribution (local AI models, editors/LSP, Docker/VMs, dev servers & databases), and top processes with secret-redacted details and confirmed stop plans.
- **Multi-range CPU history (`1m` / `1h` / `12h`):** Switch between 1-minute live history (2-second sampling while open) and 1-hour / 12-hour history fed by lightweight 10-second background CPU counter reads (no subprocesses), with interactive hover tooltips and clean handling of sleep/pause gaps.
- **Reorganized Settings & unified tray configuration:** Grouped Settings into four aligned tabs (`General`, `Tray & Startup`, `Projects & Cleanup`, `Data & About`) and consolidated all menu bar / tray controls (section visibility and order, System resources toggle, AI quota provider visibility and order, and low-quota notifications) under `Tray & Startup`.

### Changed

- **1-click local service controls:** Routine reversible actions (stopping running dev servers, starting/stopping/restarting/pausing Docker containers, starting/stopping/restarting non-elevated local databases, and toggling Colima) now run directly in 1 click without opening a confirmation modal or raising the main window from the tray. File edits, deletions, package installs, elevated commands, container removals, Compose actions, arbitrary non-dev process stops, and MCP agent proposals continue to require an explicit confirmed plan and diff.
- **Scrollable tray control-center popover:** Pinned the header and footer inside the tray popover and made the middle body scrollable so long lists of running services, AI quotas, resources, and contexts stay reachable on any screen height.
- **Grouped multi-port dev servers:** Deduplicated listeners belonging to the same dev server PID (such as Vite spawning HMR or inspector sockets alongside the main port) into a single row showing all listening ports.

### Fixed

- **Resources chart & card polish:** Fixed CPU hover tooltip sizing and clipping, prevented KPI and disk cards from jittering horizontally as values update, eliminated hover-border layout shifts on toolbar buttons, and aligned card corner radii across the app and tray popover.
- **CPU history continuity:** Fixed gap rendering and left-edge clipping when switching between `1m`, `1h`, and `12h` history windows.

## [1.1.1] - 2026-11-27

### Fixed

- **Self-updated Homebrew casks:** Read the installed `.app`'s `bundle_short_version` from `brew info --json=v2 --installed` so casks that updated themselves in place show their actual on-disk version and never surface stale-tap downgrades or already-installed versions as available updates.
- **Hearth self-update deduplication:** Hide Hearth's own Homebrew cask row from the Updates page (and its badges) while the built-in app updater is enabled, preventing duplicate update prompts and accidental `brew upgrade --cask hearth` runs against a running app.
- **Homebrew cask template:** Added `auto_updates true`, migrated deprecated `postflight` to `postflight_steps` for Homebrew 7+, and placed `caveats` in canonical stanza order after `zap`.

## [1.1.0] - 2026-11-27

### Added

- **AI Quotas & Limits:** Read-only subscription and rate-limit tracking across 18 AI coding providers (Claude Code, Codex, Antigravity, Gemini CLI, Cursor, GitHub Copilot, JetBrains AI, Grok, Windsurf, Cline, Kimi, OpenCode Go, Kiro, Kilo, Amp, Augment, CodeRabbit, HuggingFace) with canonical window ordering (`5h` before `Weekly`), burn-pace markers, inline reset times, adaptive polling, per-provider tray toggles and ordering, and optional low-quota (`<10%`) / reset desktop notifications.
- **Live tray control-center popover:** Native menu bar / system tray popover showing running dev servers, Docker containers, local databases, Kubernetes port-forwards, compact AI subscription quotas, Colima toggle, and 1-click Docker/Kubernetes context switching, with configurable section visibility and order.
- **Managed project script runner & dev-server inspector:** Launch and stop scripts from `package.json`, `Makefile`, `Taskfile.yml`, `justfile`, `mise.toml`, and `composer.json` directly inside Hearth with live streaming logs and clean process-group teardown; inspect listening ports with CPU/RAM metrics, framework classification, and browser-open checks.
- **AI Agent Radar:** Live passive detection of running coding agents plus opt-in lifecycle hooks (`hearth notify`) with desktop notifications when an agent finishes or waits for input.
- **Git clone, private Git skill catalogs & Cleanup 2.0:** Clone repositories directly from Hearth, connect private Git repositories as custom skill catalogs, and reclaim additional disk caches with clearer grouping and explanations.
- **Expanded MCP server (`hearth mcp`) & environment tools:** Added new read tools (`get_ai_quotas`, `get_instructions`, `get_models`, `get_usage`, etc.), MCP resources (`hearth://summary`, `hearth://projects`, `hearth://issues`, `hearth://ports`), diagnostic prompts, human-in-the-loop proposal tools (`propose_*`), plus global package management, allowlisted environment variable plans (`ANDROID_HOME`, `JAVA_HOME`), and Git credential/SSH helpers.

### Changed

- **Split macOS builds & smaller installed footprint:** Switched macOS releases from a universal DMG (~94 MB installed) to separate Apple Silicon (`arm64`) and Intel (`amd64`) DMGs (~44-48 MB installed), compressed embedded fonts, dropped duplicated resources, and kept a signed universal updater payload so existing installations auto-update smoothly.
- **Cleaner Project Overview & aligned tables:** Arranged secondary project cards (`Docker Compose`, `Databases`, `Kubernetes`, `Disk space`, `AI`, `Files`) into a height-balanced 2-column grid with unified card headers, removed the duplicate `Prepare environment` button from the warning banner, aligned Services & Ports into dedicated `CPU`, `RAM`, and fixed-slot action columns, moved Databases project links into inline chips to prevent URL truncation, synced inline button heights, and softened the Quotas sidebar badge.
- **Broader `Prepare environment` plans:** Added automatic installation of versioned PHP lines (`brew`/`winget`) together with Composer and local `mise.toml` installation for unversioned `mise`-backed project tools without altering global defaults.

### Fixed

- **Colima, Docker & runtime detection:** Improved Colima/Docker detection and setup reliability, fixed Windows SQLite file URI formatting in `aiquota`, stopped flagging pass-through `pyenv`/`rbenv` shims as duplicate installations, and stopped marking the immediately previous Rust stable minor as end-of-life.
- **Website release downloads:** Resolved `/releases/latest` via redirect header before falling back to the GitHub API to avoid unauthenticated rate limits on Cloudflare Workers, and added Apple Silicon / Intel macOS DMG download links.

## [1.0.5] - 2026-11-26

### Added

- **Redesigned Project detail view:** Added tabbed layout (`Overview`, `Services`, `AI`, `Files`), quick header buttons (`Editor`, `Terminal`, `README`), a read-only Git summary strip (branch, modified count, remote link, last commit), reinstallable dependency sizing with a jump to Cleanup, and dedicated project AI cards (skills with per-agent toggles, MCP servers, instructions, permissions, and hooks).
- **Create local skills & project filtering:** Create new `SKILL.md` skills directly from Hearth into shared storage and link them to installed agents, filter skills by project, and distinguish native agent skill folders from symlinks.
- **Bulk issue fixes & severity filtering:** Filter Issues by severity (`All`, `Important only`, `For information`) and apply multiple automatic fixes together in one confirmed plan (`Fix all`).
- **Cleanup settings & reset controls:** Configure inactive project age, minimum cache size, and excluded `$HOME` folders in Settings, clear stale hidden issues, and restore dismissed Overview tips.
- **Broader version pinning:** Added confirmed version-pinning support for `.sdkmanrc`, `global.json`, `.tool-versions`, and additional runtime version files.

### Changed

- **Lower memory usage & faster startup:** Reduced idle RAM usage and scan memory spikes by compacting AI usage caches in memory and on disk, pooling scan buffers, caching usage summaries between frames, sharing one file watcher per startup folder, and returning unused memory to the OS after background scans.
- **Clearer Overview & Updates status:** Split Databases and Ports into separate Overview summary tiles, included Hearth app updates in the Updates badge and counter, and grouped repeated project requirement checks per file.

### Fixed

- **macOS memory attribution for Colima & Podman VMs:** Starting a Colima or Podman VM from Hearth now disclaims macOS process responsibility so Activity Monitor and memory tools attribute the VM's RAM to the VM itself instead of Hearth.
- **Shell startup timing threshold:** Aligned the Startup tab warning threshold with the Issues page so fast shells are no longer flagged inconsistently.

## [1.0.4] - 2026-11-25

### Added

- **Expanded brand icons & context tiles:** Added official brand/logo SVG icons (including dark-theme variants) for container engines (`Colima`, `Podman`, `Rancher Desktop`, `Kiri`), package managers (`Nix`, `Flatpak`, `Snap`, `DNF`, `Pacman`, `Zypper`, `Chocolatey`, `MacPorts`, `WinGet`), and `k3s`, plus `28x28` entity icon tiles in Docker context rows/popovers and Kubernetes context popovers.

### Changed

- **Unified inspector detail cards:** Standardized detail and metadata cards across Docker, Package Managers (metadata, installed apps, related tools), Kubernetes resources (workloads, storage, policies, RBAC access), and Helm Overview onto one bordered key-value card layout with muted labels, selectable values, and inline icon actions.

### Fixed

- **UI icon & tooltip test stability:** Added static verification that all UI icon literals exist in `resources/icons/` and fixed `TestPackageNameTooltip` hover coordinates on Linux.

## [1.0.3] - 2026-11-25

### Added

- **Redesigned Package Managers workspace:** Two-level Docker/Kubernetes-style layout with direct entry into the active manager, breadcrumb manager/view switchers (`Cmd+J` / `Ctrl+J`), Overview, Packages, Updates, Dependencies (with safe confirmed autoremove), and Install views, split-view package inspector with metadata and dependency/dependent navigation, full-row hover/click selection, and a floating bulk action bar.
- **Explicit package catalog search:** On-demand search (`Search` / Enter, never on every keystroke) across Homebrew (name + description search with `brew desc` enrichment), APT, DNF, Pacman, Zypper, APK, Flatpak, Snap, WinGet, Scoop, and Chocolatey with exact/prefix prioritization, installed-state matching, and confirmed install plans.
- **Per-OS Available package managers catalog:** Curated safe package managers per OS (macOS: Homebrew, Nix, MacPorts; Windows: WinGet, Scoop, Chocolatey; Linux: Flatpak, Homebrew, Nix) with official install plans where supported.
- **Entity icon tiles across lists:** Added `28x28` brand/category icon tiles across Package Managers, Kubernetes contexts, Docker engines, and npm/pnpm/Yarn rows.

### Changed

- **Unified UI control hierarchy:** Replaced verbose status buttons with green toggles for binary running/active states (Colima, Linux Docker Engine, Ollama, Kubernetes Deployment rollout pause/resume), compact `24x24` icon buttons for universal actions (refresh index, edit Colima resources, open folder, external links, clear cache, download), and full-row clickable navigation rows with right chevrons for cross-section jumps (`Open in Cleanup`, `Databases`, `Details`, `Review`, `Licenses`).

### Fixed

- **macOS Docker socket persistence across reboots:** Persist the `/var/run/docker.sock` symlink created for Colima via a `/Library/LaunchDaemons/dev.hearth.docker-socket.plist` LaunchDaemon so Testcontainers and Docker SDK clients keep working after a macOS restart.

## [1.0.2] - 2026-11-25

### Added

- **Linux Docker Engine service controls:** Manage native `docker.service` on Linux from the Docker page with confirmed `systemd` plans (`pkexec`), including a boot autostart toggle (`systemctl enable/disable` without changing the running state) and Start/Stop controls (stopping `docker.socket` alongside `docker.service` so socket activation does not immediately restart it).
- **Confirmed Docker cleanup actions:** Remove inactive non-`default` Docker contexts (`docker context rm`), delete dangling CLI plugin symlinks in `~/.docker/cli-plugins`, and install `docker-credential-helper` through Homebrew on macOS when `docker-credential-osxkeychain` is missing.

### Fixed

- **Homebrew multi-keg update detection and verification:** Attach formula updates to the linked keg (or the latest installed keg for keg-only formulae) and check upgrades against the latest matching Cellar entry so older uncleaned kegs do not mask newly upgraded versions.

## [1.0.1] - 2026-11-25

### Fixed

- **Aligned row action icons across tables:** Action buttons (Copy, Show in folder, Open source, and the `...` menu) now stay in consistent right-aligned columns in PATH, Packages, Ports, Databases, and Models instead of shifting horizontally when a row has no menu or path.

## [1.0.0] - 2026-11-24

First public release of Hearth for macOS (Universal), Windows (x64 & ARM64), and Linux (x64 & ARM64).

### Added

- **Native cross-platform desktop UI:** Single ~18 MB Go binary built on `mygo` v0.10 (no Electron, no WebView, no cgo), light/dark/system themes, 6 languages (`en`, `de`, `es`, `fr`, `ru`, `zh-Hans`), native menu bar / system tray with quick container/Colima/context actions, and Ed25519-signed auto-updates.
- **Languages, runtimes & project setup:** Detection, `which -a` resolution, version management, and project pin verification for Node.js, Bun, Python, Go, Rust, PHP, Java, Ruby, .NET, C/C++, npm/pnpm/Yarn/Corepack, Composer, Git, Editors (VS Code, Cursor, Devin Desktop/Windsurf, JetBrains), and Mobile (Xcode, Android SDK, Flutter).
- **Safe operation engine ("What will change"):** Preview exact `argv` commands, file diffs, administrator notes, and third-party terms before confirming; marker-scoped shell rc edits (`# >>> hearth >>>`) with timestamped backups, automatic rollback on failed verification, and fresh-terminal verification.
- **Docker management:** Contexts, engines, projects, plugins, first-class Colima setup/VM resource management on macOS, native Docker Engine support on Linux, live socket-pinned engine viewer (Overview, Containers grouped by Compose, Images, Volumes, Networks, streaming logs, shell, masked Env reveal), and `docker events` real-time updates.
- **Kubernetes management:** Merged `KUBECONFIG` inspection without background cluster calls, local `kind` cluster management, project-to-context links, live cluster viewer (Overview, Pods, Deployments, Jobs/CronJobs, Services, ConfigMaps, masked Secrets, PVC/StorageClasses, Nodes cordon/drain, HPA/PDB/Quotas, Namespaces, CRDs, Helm releases, RBAC `can-i`), streaming pod/owner logs, `127.0.0.1` port-forwarding, and server-side dry-run manifest apply.
- **Local databases & ports:** PostgreSQL, MySQL/MariaDB, Redis, MongoDB, SQL Server, and SQLite servers/services/containers, Compose port-conflict detection, OS service install/autostart/start/stop, terminal CLI launch, and TCP port inspector.
- **CLI & clouds:** `aws`, `gcloud`, `az`, `terraform`, `tofu`, and `mise` utilities with active profile/project/subscription inspection, on-demand identity checks, native login launch, and project Terraform/OpenTofu version checks.
- **AI coding agents ecosystem:** Unified inspection for Claude Code, Codex, Cursor, GitHub Copilot CLI, Gemini CLI, OpenCode, Antigravity CLI, Devin, Grok Build, and Kimi Code; shared `~/.agents/skills` canonical storage and public skills catalog (Anthropic, OpenAI, Vercel, `skills.sh`); unified MCP servers with plaintext-secret detection and "Move to env var" migration; `~/.agents/AGENTS.md` sync; Ollama & LM Studio model management; local session token/cost usage analytics.
- **Built-in MCP server (`hearth mcp`):** Headless stdio server with secret-free read tools (`get_tools`, `get_projects`, `get_issues`, `get_agents`) and human-confirmed `propose_fix` via local token-authenticated bridge.
- **Maintenance & New Computer setup:** Actionable "Needs attention" diagnostics, OS package manager management (Homebrew, WinGet, Scoop, Chocolatey, APT, DNF, Pacman, Zypper, APK, Snap, Flatpak, Nix), disk cleanup, shell startup profiler (with `nvm` -> `mise` migration), and guided New Computer setup with exportable bundles.
