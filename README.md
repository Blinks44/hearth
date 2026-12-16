<p align="center">
  <img src="resources/icon.png" width="76" height="76" alt="Hearth logo" />
</p>

<h1 align="center">Hearth</h1>

<p align="center">
  <strong>Free, open-source native Go alternative to Docker Desktop, Lens, TablePlus, Postman, and Termius.</strong><br />
  Manage Docker/Colima, Kubernetes, local & remote databases (Postgres, MySQL, SQLite, Redis, MongoDB, MSSQL, ClickHouse, Elasticsearch), HTTP/GraphQL/WS APIs, zero-agent SSH servers, GitHub & GitLab PRs/CI, runtimes, dev servers, system resources, and AI coding agents (MCP, skills, 18-provider quotas) in one ~70 MB RAM desktop app - no Electron, no WebView, zero telemetry.
</p>

<p align="center">
  <a href="https://github.com/Blinks44/hearth/actions/workflows/check.yml"><img src="https://github.com/Blinks44/hearth/actions/workflows/check.yml/badge.svg" alt="CI" /></a>
  <a href="https://github.com/Blinks44/hearth/releases"><img src="https://img.shields.io/github/v/release/Blinks44/hearth?color=E5582B" alt="Release" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="MIT License" /></a>
  <img src="https://img.shields.io/badge/platforms-macOS%20%7C%20Windows%20%7C%20Linux-2C2926" alt="macOS, Windows, Linux" />
  <a href="https://hearth.moduix.dev"><img src="https://img.shields.io/badge/website-hearth.moduix.dev-1D1B18" alt="Website" /></a>
</p>

<p align="center">
  <a href="https://hearth.moduix.dev">Website</a> ·
  <a href="https://github.com/Blinks44/hearth/releases/latest">Download</a> ·
  <a href="#why-hearth">Comparison</a> ·
  <a href="#installation">Install</a> ·
  <a href="#hearth-as-an-mcp-server">MCP Server</a> ·
  <a href="docs/ROADMAP.md">Roadmap</a> ·
  <a href="SECURITY.md">Security</a>
</p>

```sh
# macOS (Homebrew) - Windows (install.ps1 / .exe) and Linux (install.sh / .deb / .rpm) in Installation below
brew install --cask blinks44/tap/hearth
```

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/overview-dark.webp" />
    <source media="(prefers-color-scheme: light)" srcset="docs/screenshots/overview-light.webp" />
    <img src="docs/screenshots/overview-light.webp" alt="Hearth Overview screenshot" width="960" />
  </picture>
</p>

---

## Why Hearth?

Most local dev setups end up juggling 4-5 separate Electron apps plus a tangle of shell scripts and menu-bar utilities just to check containers, Kubernetes pods, local databases, CPU/RAM load, `PATH` conflicts, and AI agent configs.

Hearth puts that daily workflow into a single native Go desktop app built with [mygo](https://mygo.egoist.dev). It does not reinvent container engines or version managers - it detects the CLIs you already use (`mise`, Colima, Docker, `kubectl`, `brew`, `winget`, `fnm`, `pyenv`, `uv`, `rustup`) and works through them.

| | Typical multi-app setup | Hearth |
| --- | --- | --- |
| **Stack** | Docker Desktop + Lens/Headlamp + TablePlus/DBngin + Postman/Bruno + Termius + menu-bar monitors | One native Go binary (`mygo`, zero Electron, zero WebView) |
| **Memory** | ~1.5-2.5 GB RAM across multiple Electron windows | ~70 MB idle / ~150 MB active |
| **Download / Disk** | 1+ GB across separate installers | ~13-19 MB download (~44-48 MB installed) |
| **Safety** | Silent edits or manual copy-paste into `~/.zshrc` | Read-only scans; every fix shows a plan, diff, and `.bak` backup first |
| **License & Privacy** | Mixed commercial tiers, accounts, telemetry | Free & MIT, 100% local, no account, zero telemetry |

---

## Screenshots

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/db-viewer-dark.webp" />
    <source media="(prefers-color-scheme: light)" srcset="docs/screenshots/db-viewer-light.webp" />
    <img src="docs/screenshots/db-viewer-light.webp" alt="Hearth built-in Database Viewer screenshot" width="960" />
  </picture>
</p>

| API Client (REST, GraphQL, WS, SSE) | Live HTTP & Webhook Inspector |
| --- | --- |
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/api-dark.webp" /><img src="docs/screenshots/api-light.webp" alt="Hearth API Client workspace" /></picture> | <picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/api-traffic-dark.webp" /><img src="docs/screenshots/api-traffic-light.webp" alt="Hearth Live HTTP Traffic Inspector" /></picture> |

| Remote Servers (Zero-Agent SSH) | GitHub & GitLab Hub |
| --- | --- |
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/servers-dark.webp" /><img src="docs/screenshots/servers-light.webp" alt="Hearth Remote Servers SSH live inspector" /></picture> | <picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/forge-repo-dark.webp" /><img src="docs/screenshots/forge-repo-light.webp" alt="Hearth GitHub and GitLab Hub" /></picture> |

| Project Starters (13 Frameworks) | Disk Cleanup |
| --- | --- |
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/new-project-dark.webp" /><img src="docs/screenshots/new-project-light.webp" alt="Hearth New Project starters modal" /></picture> | <picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/cleanup-dark.webp" /><img src="docs/screenshots/cleanup-light.webp" alt="Hearth Cleanup view" /></picture> |

| Docker & Colima | Kubernetes |
| --- | --- |
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/docker-dark.webp" /><img src="docs/screenshots/docker-light.webp" alt="Hearth Docker view" /></picture> | <picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/kubernetes-dark.webp" /><img src="docs/screenshots/kubernetes-light.webp" alt="Hearth Kubernetes view" /></picture> |

| AI Quotas (18 Providers) | AI & MCP |
| --- | --- |
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/ai-quotas-dark.webp" /><img src="docs/screenshots/ai-quotas-light.webp" alt="Hearth AI Quotas view" /></picture> | <picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/ai-mcp-dark.webp" /><img src="docs/screenshots/ai-mcp-light.webp" alt="Hearth AI MCP view" /></picture> |

| System Resources | Safe Plan & Diff |
| --- | --- |
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/resources-dark.webp" /><img src="docs/screenshots/resources-light.webp" alt="Hearth System Resources view" /></picture> | <picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/plan-diff-dark.webp" /><img src="docs/screenshots/plan-diff-light.webp" alt="Hearth operation diff preview" /></picture> |

---

## What Hearth Does

### 1. Docker, Kubernetes, Databases, API Client, SSH Servers & Ports
- **Docker & WSL2:** Manage local engines (first-class open-source **Colima** setup and VM resource controls on macOS, native Docker Engine on Linux, and WSL2 distributions + Docker Engine setup on Windows), Compose-grouped containers, streaming logs, interactive terminal shell, images, volumes, networks, and disk cleanup.
- **Kubernetes:** Browse merged `KUBECONFIG` contexts without background cluster polling, create local clusters, inspect and manage Pods/Deployments/Jobs/Services/ConfigMaps/Secrets/PVCs/Nodes/Helm/CRDs (with inline KV editing, multi-kind bulk cleanup, scale/restart/rollback/drain, embedded terminal, and `127.0.0.1` port-forwards), stream pod or owner logs, and apply manifests with server-side dry-run.
- **Built-in Database Client & Local Servers:** Connect to local, SSH-tunneled, K8s port-forwarded, or remote/prod PostgreSQL (including TimescaleDB/CockroachDB), MySQL/MariaDB, SQLite, SQL Server (MSSQL), ClickHouse, Redis/Valkey/Dragonfly, MongoDB, and Elasticsearch/OpenSearch/Meilisearch instances (row inspector, inline edits via transactional staged SQL diff, SQL runner with toggleable Read-Only guard for remote/prod, Redis/MongoDB/Search browsers, and backup/restore plans), manage local database services and Docker containers, catch Compose port conflicts, and inspect listening TCP ports with CPU/RAM usage and framework detection.
- **API Client & Live HTTP Inspector:** Native HTTP/HTTPS (REST & GraphQL), WebSocket, and SSE client with `.http`/`.rest` file editing, `curl`/OpenAPI/Postman imports, OS Keychain secret variables, `Local`/`Staging`/`Prod` environments (with a `Prod` guard and session unlock), JSONPath extraction, structural response diff, and an opt-in Live HTTP & Webhook Inspector with 1-click replay.
- **Zero-Agent Remote Servers (SSH):** Pure-Go SSH catalog and live Linux inspector reading `~/.ssh/config` (with recursive `Include`), strict `known_hosts` verification, OS Keychain password storage, and `ProxyJump`. Monitor CPU/RAM/disk/processes without installing remote agents, inspect `systemd` units and `journalctl -f` logs, forward ports, preview/download/upload files (`.env` masked), open embedded SSH terminal tabs, and bridge directly to Database Viewer and Docker over SSH.
- **GitHub & GitLab Hub:** Connect GitHub (`gh`) and GitLab (`glab` or self-hosted with custom CA `.pem`) hosts to review PR/MR inboxes, browse diffs and comments, stream CI job logs, and run confirmed Merge, Approve, Retry, and manual job actions.

### 2. AI Coding Agents: Quotas, MCP, Skills & Agent Radar
- **AI Quotas & Limits:** Read-only subscription and rate-limit tracking across 18 providers (Claude Code, Codex, Cursor, GitHub Copilot, Gemini CLI, Windsurf, JetBrains AI, Antigravity, Grok, Cline, Kimi, OpenCode Go, Kiro, Kilo, Amp, Augment, CodeRabbit, HuggingFace) with burn-pace markers, reset times, and optional low-quota desktop notifications.
- **Unified MCP, Profiles & Permissions:** View MCP servers across Claude Code, Codex, Cursor, Copilot CLI, Gemini CLI, OpenCode, and more; switch between MCP profiles, manage per-agent MCP tool permissions, catch config conflicts, and migrate plaintext tokens to env vars or OS keychain.
- **Skills, Instructions & Local Models:** Canonical `~/.agents/skills` storage with symlinks, public and private Git skill catalogs, global `~/.agents/AGENTS.md` sync, local **Ollama / LM Studio** models, and local session token/cost analytics.
- **AI Agent Radar:** Live passive detection of running coding agents and active sessions plus opt-in lifecycle hooks (`hearth notify`) that alert you when an agent finishes or waits for input.

### 3. Runtimes, PATH, Projects & Local Domains
- **Three-way runtime clarity:** See what is **installed on disk**, what a **new terminal resolves on `PATH`** (`which -a` + GUI vs terminal `PATH` drift), and what **each project expects** (`.nvmrc`, `mise.toml`, `.tool-versions`, `pyproject.toml`, `go.mod`, `rust-toolchain.toml`, `global.json`, `composer.json`, `*.tf`, Compose, and K8s manifests).
- **Workspaces, Local HTTPS & Tunnels:** Combine a project's database, Compose stack, managed scripts (`package.json`, `Makefile`, `Taskfile.yml`, `justfile`, `mise.toml`, `composer.json`), and local `https://<project>.localhost` reverse-proxy domain into a Launch Preset, manage Git worktrees, and share previews via `cloudflared` or `ngrok`.
- **Project Prep, Git & Shell Startup:** Scaffold from 13 official framework CLIs, clone repos with guided post-clone onboarding, inspect Git SSH/credential setup, prepare a project with a single confirmed plan, and profile slow `zsh`/`bash`/`fish`/PowerShell startup lines (`nvm`, `pyenv`, `conda`, `compinit`).

### 4. System Resources, Live Tray Control Center & Cleanup
- **System Resources:** Live cross-platform CPU history (`1m`/`1h`/`12h`), adaptive per-core utilization (including Apple Silicon P-core / E-core breakdown and macOS thermal state), Memory & Swap pressure donut, primary disk throughput with inline Cleanup shortcut, Dev stack RAM attribution (local AI models, Docker/VMs, editors/LSP, dev servers & DBs), and top processes with secret-redacted details and confirmed stop plans.
- **Live Tray Control Center:** Scrollable native menu bar / system tray popover configured in Settings: compact CPU/cores, memory, and disk strip; 1-click stop/restart for running dev servers, Docker containers, local databases, and Colima; Kubernetes port-forwards; compact AI quotas; and 1-click Docker/K8s context switching.
- **Cleanup, Spotlight & Updates:** Reclaim gigabytes across unused language versions, package/build caches, Docker disk usage, old editor extensions, Xcode simulators / Android AVDs, stale AI history, and unused local models; review suggested macOS Spotlight exclusions for dev folders; and track updates online across Homebrew, WinGet, Scoop, Chocolatey, APT, DNF, Pacman, Zypper, APK, Snap, Flatpak, and Nix.
- **Environment Blueprint & New Machine Setup:** Guided setup catalog (defaulting to `mise` and Colima/Docker Engine) plus portable Environment Blueprint export, cross-machine diff, and confirmed apply.

---

## Hearth as an MCP Server

Hearth ships a built-in headless stdio MCP server (`hearth mcp`) so your AI coding agents can inspect your local machine safely without reading secrets or running arbitrary commands.

**Connect in one click:** Open **AI -> MCP** inside Hearth, select `hearth`, and click **Connect** next to any installed agent.

Or configure any MCP client manually:

```json
{
  "mcpServers": {
    "hearth": {
      "command": "/Applications/Hearth.app/Contents/MacOS/Hearth",
      "args": ["mcp"]
    }
  }
}
```

- **Read-only tools:** `get_environment_diagnostics`, `get_ai_overview`, `get_runtime_logs`, `get_recent_http_traffic`, `docker_inspect`, `kube_list_contexts`, `kube_inspect`, `db_list_profiles`, `db_schema`, `db_query` (only on databases you explicitly allow for read-only MCP access), and `get_proposal_status`. Env var values, auth/cookie headers, MCP commands/args/URLs, instruction/hook bodies, and raw detector errors are strictly excluded.
- **Resources & prompts:** `hearth://summary`, `hearth://issues`, and prompt `diagnose-project`.
- **Human-in-the-loop proposals:** `propose_fix`, `propose_docker_action`, `propose_kube_action`, `propose_workspace_action`, and `propose_db_query` ask the open Hearth window to prepare a standard plan with diff preview (or an editable SQL draft tab); no MCP tool can confirm or execute a change.

Browse Hearth's MCP tools, quality score, and online inspection on [Glama](https://glama.ai/mcp/servers/Blinks44/hearth).

---

## Installation

Prebuilt binaries are available for **macOS (Apple Silicon & Intel)**, **Windows (x64 & ARM64)**, and **Linux (x64 & ARM64)** on the [Releases page](https://github.com/Blinks44/hearth/releases/latest). Release filenames use the bare version number without the `v` prefix (for example, `1.6.0` for tag `v1.6.0`). All releases include `SHA256SUMS.txt` and signed auto-updates.

### macOS

Install via Homebrew:

```sh
brew install --cask blinks44/tap/hearth
```

Or via the install script (verifies the Ed25519 signature and skips Gatekeeper quarantine):

```sh
curl -fsSL https://github.com/Blinks44/hearth/releases/latest/download/install.sh | sh
```

Or download `hearth-<X.Y.Z>-arm64.dmg` (Apple Silicon) or `hearth-<X.Y.Z>-amd64.dmg` (Intel) from [Releases](https://github.com/Blinks44/hearth/releases/latest) (e.g. `hearth-1.6.0-arm64.dmg`) and drag Hearth to **Applications**.

> **First-launch note:** Hearth is free open-source software and currently ad-hoc signed (not yet notarized with a paid Apple Developer ID). Installing via Homebrew or `install.sh` avoids the macOS quarantine prompt automatically. If you install manually from the `.dmg` and macOS Gatekeeper warns about an unverified developer, open **System Settings -> Privacy & Security**, scroll to the Hearth notice, and click **Open Anyway** (or run `xattr -dr com.apple.quarantine /Applications/Hearth.app`).

### Windows

Install via PowerShell (verifies SHA-256 against `SHA256SUMS` and installs per-user to `%LOCALAPPDATA%\Programs\Hearth`, no UAC required):

```powershell
irm https://github.com/Blinks44/hearth/releases/latest/download/install.ps1 | iex
```

Or download `hearth-setup-<X.Y.Z>-amd64.exe` (or `arm64.exe`, e.g. `hearth-setup-1.6.0-amd64.exe`) from [Releases](https://github.com/Blinks44/hearth/releases/latest) and run the installer.

> **First-launch note:** Because releases do not yet carry a paid Authenticode certificate, Windows SmartScreen may show "Windows protected your PC". Click **More info -> Run anyway**.

### Linux

- **Quick user install (any distro, no `sudo`, supports auto-updates):**
  ```sh
  curl -fsSL https://github.com/Blinks44/hearth/releases/latest/download/install.sh | sh
  ```
  Installs to `~/.local/hearth.app` with a desktop entry and verifies the Ed25519 signature (requires OpenSSL 3.0+).
  To install offline from a downloaded archive instead: `sh install.sh ./hearth-1.6.0-linux-amd64.tar.gz` (or `arm64`).
  To uninstall while keeping settings: `curl -fsSL https://github.com/Blinks44/hearth/releases/latest/download/install.sh | sh -s -- --uninstall`.

- **Debian / Ubuntu (`.deb`):** Download `hearth_<X.Y.Z>_amd64.deb` (or `arm64`) from [Releases](https://github.com/Blinks44/hearth/releases/latest), then install (version without the `v` prefix, e.g. `1.6.0`):
  ```sh
  sudo apt install ./hearth_1.6.0_amd64.deb   # replace 1.6.0 (and amd64/arm64) with the downloaded file
  ```

- **Fedora / RHEL / openSUSE (`.rpm`):** Download `hearth-<X.Y.Z>-1.x86_64.rpm` (or `aarch64`) from [Releases](https://github.com/Blinks44/hearth/releases/latest), then install:
  ```sh
  sudo dnf install ./hearth-1.6.0-1.x86_64.rpm   # replace 1.6.0 (and x86_64/aarch64) with the downloaded file
  ```

Runtime requirement on Linux: **GTK 3** only (no WebKitGTK needed). `.deb` and `.rpm` install system-wide under `/opt/hearth` (update by installing a newer package); use `install.sh` if you want built-in auto-updates.

---

## Building from Source

### Prerequisites

- **Go 1.27.3+** (`mygo` CLI and `golangci-lint` are managed automatically as Go tools).
- macOS, Windows 10+, or Linux with a desktop session. No cgo or C compiler required for normal builds (only `go test -race` requires gcc on Windows).

### Commands

```sh
git clone https://github.com/Blinks44/hearth.git
cd hearth
go mod download
go -C tools mod download

make dev      # run with live reload (or: go tool mygo dev)
make check    # format check, golangci-lint, mygo vet, i18n check, race + UI tests
make build    # build native bundle for the current OS into build/
make e2e      # end-to-end test driving the built app (requires desktop session)
```

On Windows without `make`, run the equivalent `go tool` commands directly (in PowerShell, quote `"-modfile=tools/go.mod"`):

```powershell
go tool mygo dev
go tool "-modfile=tools/go.mod" golangci-lint run
go tool mygo vet .
go tool mygo i18n check
go test ./...
```

See [CONTRIBUTING.md](CONTRIBUTING.md) and [docs/architecture.md](docs/architecture.md) for codebase guidelines and UI localization (`en`, `de`, `es`, `fr`, `ru`, `zh-Hans`).

---

## License

Hearth is released under the [MIT License](LICENSE).

Third-party fonts, icons, and Go modules bundled in releases keep their respective licenses; see [resources/NOTICE.txt](resources/NOTICE.txt) (also viewable in the app under **Settings -> About -> Licenses**).

## Acknowledgements

Hearth builds on great open-source tools and libraries:

- [mygo](https://mygo.egoist.dev): native cross-platform Go UI framework
- [Go](https://go.dev) and the Go ecosystem (`modelcontextprotocol/go-sdk`, `k8s.io/client-go`, `BurntSushi/toml`, `Masterminds/semver`, `go.yaml.in/yaml`, `modernc.org/sqlite`)
- [Colima](https://github.com/abiosoft/colima) and [mise](https://mise.jdx.dev): open-source foundations for local containers and version management
- [Inter](https://rsms.me/inter/) and [JetBrains Mono](https://www.jetbrains.com/lp/mono/): embedded UI and monospace typefaces (SIL OFL 1.1)
- [Lucide](https://lucide.dev), [Simple Icons](https://simpleicons.org), and [theSVG](https://thesvg.org): UI icons and tool logos

---

## Also by Sergey V.

- [**Monny**](https://monny.moduix.dev): Native macOS menu bar system monitor, battery charge limit, port finder, and AI quota tracker.
- [**Rebind**](https://rebind.moduix.dev): Native macOS input remapper for keyboards, multi-button and Logitech HID++ mice, smooth scrolling, and trackpad gestures.

<p>
  <a href="https://www.opensourcealternatives.to"><img src="https://www.opensourcealternatives.to/badge-osa.svg" alt="As seen on Open Source Alternatives" height="28"></a>
</p>
