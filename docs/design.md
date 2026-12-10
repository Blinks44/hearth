# Hearth Design System

Hearth uses a warm neutral palette with a single burnt-orange accent (`#E5582B`), native window chrome per OS, and mygo immediate-mode widgets (`internal/ui/`).

## Color Tokens

The dark theme uses warm charcoal grays rather than cool neutral zinc. Accent and brand logo colors stay consistent across both themes.

| Role | Light | Dark | Usage |
| --- | --- | --- | --- |
| Accent | `#E5582B` | `#E5582B` | Primary actions, active highlights, Hearth mark |
| Accent soft / text | `#FDEEE7` / `#B9441F` | `#3A241B` / `#FF8A62` | Project badge, active version row |
| Canvas | `#F5F3EF` | `#141210` | Main window and tray popover canvas behind flat islands |
| Sidebar (island) | `#FFFFFF` | `#1E1C19` | Floating left navigation island (`8 px` outer margin, `12 px` radius) |
| Background (island) | `#FFFFFF` | `#1E1C19` | Flat islands (tables, cards, KPI strips, inline inspectors, popover sections) |
| Surface (controls) | `#FFFFFF` | `#2B2824` | Inputs, buttons, interactive controls |
| Subtle / muted | `#FAF9F7` / `#ECEAE4` | `#24211E` / `#2C2925` | Table headers, zebra stripes, segmented tracks, neutral pills |
| Border / strong | `#E5E2DC` / `#D9D5CE` | `#34312C` / `#45413B` | Dividers, island outlines, control borders |
| Text / secondary / muted | `#1D1B18` / `#69655E` / `#9D988F` | `#F2EFEA` / `#A8A299` / `#7D776E` | Hierarchy copy |
| Mono text | `#4A4640` | `#CFCAC2` | Versions, paths, commands |
| Success / soft / text | `#2E9A5C` / `#E7F5EC` / `#23794A` | `#3DBA72` / `#1A2E21` / `#5FD08E` | On PATH, running, healthy |
| Warning / soft / text | `#C98208` / `#FBF2DE` / `#9A6300` | `#E0A23A` / `#33291A` / `#E3AE4A` | Duplicates, stopped engine, mismatches |
| Info / soft / text | `#3A73DA` / `#E8EFFC` / `#244A8F` | `#5B8EF0` / `#1C2639` / `#8DB4F5` | Scanning, informational banners |
| Danger / soft / text | `#D2453A` / `#FBEAE8` / `#8C2A22` | `#EF5B4F` / `#3B1F1C` / `#FF8A80` | Failed checks, crashed containers, errors |
| Sidebar item: active / hover | `#FDEEE7` (flat) / `#F5F3EF` | `#3A241B` (flat) / `#282522` | Custom `ui.ButtonBase` items inside Sidebar Island |
| Dark action button ("Fix...") | `#1D1B18` (white text) | `#EDE9E3` (`#1C1A18` text) | High-contrast secondary action |

## Typography & Icons

- **UI font:** Inter (SIL OFL 1.1), embedded via `ui.RegisterFont`. Standard interactive controls (`28 px` buttons, selects, segments, inputs) are normalized to `12 px` across macOS, Windows, and Linux (scaling proportionally with OS accessibility `TextScale`), with `8 px` border radius; compact table row controls (`24 px`) use `12 px` text and `6 px` radius.
- **Stable selection weight:** Navigation items (`App.item`, `FontWeight(500)`), segmented tabs, and selectable filter/list rows keep constant font weight between inactive and active states so glyphs never shift during selection animations; distinguish active/hovered state via sliding pill, accent icon, and text contrast (`t.Text.Alpha(0.78)` at rest -> `t.Text` on active/hover).
- **Monospace font:** JetBrains Mono (SIL OFL 1.1) for versions, file paths, commands, ports, and diffs.
- **Icons (`resources/icons/`):**
  - `lucide/` - UI icons from Lucide (ISC).
  - `brand/` - monochrome brand marks for the sidebar (Simple Icons, CC0).
  - `logo/` - full-color brand tiles (with `<slug>-dark.svg` variants for dark mode) from theSVG (MIT) and Simple Icons.
  - Full attribution and licenses are maintained in [resources/icons/LICENSES.md](../resources/icons/LICENSES.md) and [resources/NOTICE.txt](../resources/NOTICE.txt).

## Window Chrome & Layout

- Default window size: `1280x820`, minimum supported layout: `1000x680` (verified in UI tests).
- Sidebar width: `240 px` floating island (`8 px` outer margin on top/left/bottom, `12 px` radius, `1 px` `Divider` outline) with right scrollbar clearance so counters, version numbers, and status dots never overlap scrollbars. Content padding: `28 px`.
- **Unified Islands surface hierarchy:**
  - The entire window and tray popover sit on a warm tinted `Canvas` (`#F5F3EF` light / `#141210` dark).
  - The left sidebar, tables, cards, KPI strips, side-by-side detail/inspector panes, and tray popover sections render as flat islands (`Background` fill + `1 px` `Divider` outline, `12 px` radius in the main window and `10 px` in the compact tray popover, zero drop shadows).
  - Page `56 px` headers float directly on `Canvas` with no full-width background bar so their top rhythm matches the floating sidebar island.
  - Drop shadows are reserved strictly for floating layers (popovers, menus, dialogs, floating bulk bar) and compact segmented control active pills.
- **Page scroll & viewport rhythm (`internal/ui/scroll_layout.go`):** Every page follows one of two explicit scroll models:
  - **Working Island (`scrollIsland` / `scrollIslandSized` / `workloadPanes`):** Used on primary table, list, and master-detail screens (`Databases`, `Package Managers`, `Docker Engine`, `Kubernetes`, `Services & Ports`, `Cleanup`, `PATH & Environment`, `Setup`, `Skills`, `MCP`, `Instructions`, `Updates`, `Problems`, `Projects`, `CLI & Clouds`, `Changes`). The `56 px` page header, tabs, filters, and search stay pinned (`Shrink(0)`); the island below stretches (`Grow(1).MinHeight(0)`) to the `24 px` bottom margin so all four `12 px` corners and table headers stay anchored while only inner rows scroll. Two-column screens fall back to a single canvas scroll in narrow windows (`< 1180 px`).
  - **Dashboard / Multi-island Canvas (`canvasScroll`):** Used on multi-card dashboards and reference pages (`Overview`, `Resources`, `Quotas`, `Usage`, language runtimes, `Settings`, `Project` detail, `Git`, `Editors`, `Mobile`, `AI Agents`, `Local Models`, landing screens). Mode tabs stay above the scroll when present, and `canvasScroll` draws a `1 px` `Line` hairline along the top scroll edge once `scrollY > 0` without shifting layout.
- **Platform chrome (`c.TitleBar()`):**
  - **macOS:** `TitleBarHidden`, traffic lights (`X: 20, Y: 20`) inset inside the top-left corner of the floating sidebar island (`44 px` top clearance inside the island).
  - **Windows 11:** Logo starts near top of the sidebar island (`12 px` clearance); system caption buttons sit on the top right (`c.TitleBar().Right + 12` header clearance).
  - **Linux:** `TitleBarHeight: 56`, respects `gtk-decoration-layout`, same warm `Canvas` + floating sidebar island.

## Recurring UI Patterns

- **Three distinct status pills:** `installed`, `in PATH` / `in terminal`, and `in project` are always separate visual badges.
- **Operation dialog ("What will change"):** Shows exact commands, file diffs (`ui.DiffViewer`), administrator or third-party license notes, and explicit confirmation before running. Long operations show live streaming output and can be minimized to a background progress toast.
- **Table columns & left-to-right order:** Every data table gives each meaningful attribute its own column rather than stacking unrelated pills, sizes, and addresses inside one cell. The primary column holds only the entity name and at most one short mono identifier subline (image, path, service, version). Each table includes only the slots relevant to its domain, always in this left-to-right order:
  1. `[Checkbox]` (optional bulk selection)
  2. **Entity / Name** (`Fr(1)` or primary lookup key such as `:port` on Ports)
  3. **Status / State** (dedicated column immediately after Name whenever the entity has a state: status pill + optional row issue badge)
  4. **Domain context & attributes** (separate columns per fact: `Source`, `Type`/`Kind`, `Tools`, `AI`, `Schedule`, `Runs`, `Ready`, `Address`/`Ports`/`Path`, `Usage`/`Used by`)
  5. **Metrics, size & time** (right-aligned monospace: `Size`, `Uptime`/`Age`/`Created`, `CPU`, `RAM`)
  6. **Actions** (fixed right-aligned icon cluster following the canonical row-action order below; headers reserve the matching width)
- **Table row issue indicators (`internal/ui/row_issue.go`):** Docker and Kubernetes tables keep uniform `44 px` row height. Row-level warnings render as a `20x20` icon badge next to the status pill; hover shows a tooltip, click opens a popover with copyable text and contextual actions.
- **Control hierarchy:** Keep controls compact and consistent across cards and screens so labels do not truncate in narrow columns or long translations (`ru`, `de`):
  - **Toggles (`toggle()` / `ui.Switch`, green when on):** Use for every dedicated binary on/off state the eye should scan immediately (preferences, autostart, MCP servers, Skills, CronJob schedule, Colima / Linux Docker Engine / Ollama server running state, Kubernetes Deployment rollout active/paused), even when flipping proposes a confirmation plan (cancelling leaves the switch at its actual state). Dense multi-action table rows that already have a separate autostart column or power cluster (Docker containers, Databases table) keep `24x24` `play`/`square` icon buttons to avoid ambiguity.
  - **Icon buttons (`24x24` `iconButton` with tooltip and accessible label):** Use for universal, unmistakable actions in tight side cards, settings rows, and tables: `refresh-cw` (refresh index / check updates), `circle-arrow-up` (package update), `sliders-horizontal` (edit limits/resources), `folder-open` (open folder), `external-link` (website/docs), `download` (install from catalog rows), `trash-2` (clear cache / remove item or propose package uninstall via plan), `copy`, `terminal`, `ellipsis`.
  - **Clickable navigation rows (`navListRow`, `projectRow`, and context rows, full-row hover fill + right `chevron-right`):** Use `navListRow` for cross-section jumps inside narrow cards (`Open in Cleanup`, `Databases`, `Details`, `Review`, `Licenses`), `projectRow` (`internal/ui/entity_icons.go`) for project lists across Docker, Kubernetes, JS package managers, Databases, and Settings (28x28 stack/brand tile on the left, semibold name + optional inline pills, mono/plain subtitle, trailing status/actions slot, optional `chevron-right`, using split `interactiveEnd` when trailing controls are buttons so nested `ButtonBase` elements are avoided), and openable context rows for Docker/Kubernetes clusters.
  - **Entity icon tiles (`internal/ui/entity_icons.go`):** Tables and rows (Compose services, Project Scripts, Updates, CLI & clouds, Kubernetes tools/files, Databases, Editors group headers, Settings Cleanup/Hidden) resolve icons through shared helpers over `resources/icons/logo/` with typed Lucide fallbacks (`lucide/terminal`, `lucide/package`, `lucide/layout-dashboard`, `lucide/database`, `lucide/code-xml`, `lucide/container`, `lucide/folder-git-2`).
  - **Text buttons (`ui.Button` / `ui.PrimaryButton`):** Reserve for primary header CTAs, dialog confirmations, explicit upgrade/install CTAs with room, and non-obvious or destructive actions (`Fix…`, `Remove unused…`) where an icon alone could be misread.
- **Page header, history navigation, and contextual help (`internal/ui/app.go`):**
  - Every page header starts with browser-like Back / Forward (`‹ ›`) history buttons (`historyNav`) wired to `ui.Router.Back()` / `Forward()` (preserving query parameters such as Docker/Kubernetes contexts), showing destination titles in tooltips and separated from breadcrumbs by a `1x16` vertical divider.
  - Nested sub-routes show a clickable section root breadcrumb pill (`breadcrumbRoot`, `Subtle` fill at rest, `Muted` on hover, `14 px` section icon, `chevron-right` `12 px` separator) rather than a separate up-arrow button or slash; clicking an active sidebar item from a nested sub-route also returns to the section root.
  - Top-level screens place their title and concise subtitle in the header. Reserve the unified full-width `kpiStrip` (single rounded container with `1 px` hairline cell dividers and compact 2-line cells: dot + label above, semibold `Inter` value + inline muted caption on the baseline) strictly for dedicated dashboard/metrics screens (`Resources`, `Usage`, `Quotas & limits`) whose metrics do not duplicate sidebar or tab counters. List and inventory screens start directly with their filters, banners, and tables; unique summary facts (such as disk totals on Editors, Mobile, and Local Models, or live CPU/RAM load on Services & Ports) append to the header subtitle, and async freshness states (`Updates`, `Cleanup`) render via `headerFreshness` ahead of the toolbar controls.
  - Secondary explanatory reference content (e.g. Projects / PATH / Instructions / Updates / Cleanup / Services / Editors / Packages / Docker / Kubernetes / Changes guides) lives in a toolbar `(i)` button (`helpInfoButton`, styled to match sibling secondary buttons) opening a structured popover that auto-closes on navigation, giving tables full width. Secondary header refresh/recount/recheck actions use the matching `28x28` `headerRefreshButton` icon button (with spinning `refresh-cw`, tooltip, and accessible label) so page titles and subtitles never get crushed in narrow windows or verbose translations. Header bars strictly keep the left side for navigation (`‹ ›` + title or breadcrumbs, never dangling status badges) and align all status and actions on the right in a single left-to-right hierarchy: at most one status element (`headerFreshness`, `headerPollingToggle`, or a single clickable `headerStatusPill` whose popover reveals secondary connection/security attributes such as `MCP · RO`, `SSH`, `TLS`, host, and live read-only toggle while omitting default safe `Local` noise), utility icon buttons (`(i)`, `⬇`, `↻`), secondary text buttons, and the primary accent CTA anchored on the far right (`[1 Status] [(i)] [↻] [Primary CTA]`).
- **Quick row actions & bulk bar:** Row icon actions sit in a compact right-aligned group (`Gap(2)`, borderless `24x24` ghost `iconButton`s) split into two zones:
  - **Contextual / rare actions (left edge, omitted when irrelevant, no empty spacers):** `Upgrade`, `Open in browser`, `Open in Docker`, `Open project`, `Open DB CLI`, `SSO login`. Because the cluster is right-aligned, omitting irrelevant contextual icons never shifts persistent columns and avoids walls of greyed-out icons (e.g. 150 up-to-date packages or a browser icon on Redis).
  - **Persistent entity actions (fixed right-hand columns, ALWAYS rendered; disabled via `disabledIconButton` when unavailable by state, never blank holes):** Always ordered left-to-right by semantic role:
    1. **Utility:** `Open source`, `Copy`, `Show in folder`, `Ping`, `Pull`
    2. **Observe / Interact:** `Terminal`, `Logs`
    3. **Lifecycle / Power:** single `Power (▶/■)` toggle (never two separate Play and Stop slots), `Restart`, `Hide/Show`
    4. **Overflow menu:** `More (⋯)`
    5. **Destructive (ALWAYS far right when present):** `Remove / Delete (🗑)` — quiet muted at rest (`hoverDangerIconButton`), red on hover in tables (red `dangerIconButton` in single-item detail headers), placed on the far right to prevent accidental clicks.
  - Inline text buttons in table rows use `rowControlHeight` (`24 px`) and are separated from trailing icon clusters by a `1x16` `rowActionDivider`. Reserve `iconSpacer` only for non-action header alignment (such as aligning a group header byte total above child rows). Multi-row selection in Docker, Kubernetes, and Package Managers opens a centered floating dark bulk bar (`floatingBulkBar`) at the bottom.
- **Action button cluster spacing (`internal/ui/tool.go`):** Three fixed spacing tiers keep button density uniform across screens:
  - `2 px`: borderless `24x24` ghost `iconButton` clusters inside table/list rows (where the `14 px` glyph already has `5 px` padding on each side).
  - `4 px` (`iconActionGap`): bordered `28x28` icon-only action toolstrips (`kubeIconAction` / `kubeDangerIconAction`) in Kubernetes detail headers, Docker detail headers, Database Row Inspector (top `< > ×` and bottom action strip), and Redis key detail.
  - `8 px` (`actionButtonGap`): text buttons and mixed toolbar groups in page headers (`headerWith`), toolbars, and modal footers.
- **Modal dialogs (`internal/ui/dialog.go`):** Every in-window dialog uses `dialogBase` together with `styleDialogPanel`, `dialogHeader` (or `dialogHeaderColored`), `dialogCloseButton`, and `dialogFooter`:
  - **Surface:** `14 px` radius (`dialogRadius`), `Background` fill, `1 px` `Divider` outline, warm layered shadow (`0 18 48 -4` + `0 4 12 0`), and theme-scaled backdrop dim (`0.25` light / `0.48` dark).
  - **Header & footer:** `16 px` semibold title (`dialogTitlePx`) with optional `12 px` muted subtitle, right-aligned `28x28` `Subtle` close button (`Muted` on hover, `13 px` `x` icon), `20 px` horizontal padding (`dialogPadX`), `1 px` `Line` bottom/top hairlines, and `controlHeight` (`28 px`) footer buttons spaced by `actionButtonGap` (`8 px`).
- **Floating menus, selects & popovers (`internal/ui/menu.go`):** All in-window menus (`rowMenu`, `dropdownMenu`, `contextMenu`), select dropdowns (`styledSelect`, and `styledSelectPrefixed` when a muted trigger prefix like `Project:` / `Bind:` should stay out of dropdown items; never call raw `ui.Select`), and custom popovers (`styledPopover`, context/schema/branch/manager pickers, tray pickers) use in-window `ui.PopoverMenus` rather than native OS popup chrome (OS menu bar and tray menus stay native):
  - **Chrome & motion:** Airy floating card (`12 px` radius, `6 px` outer padding, `1 px` subtle divider border, soft layered shadow) animated via `menuMotion` (150 ms enter / 95 ms exit with `Flip: true` when opening upward).
  - **Item styling & hover:** Generous `7x10 px` item padding, `8 px` item radius, `9 px` icon-to-label gap, `13 px` text, and the single unified quiet neutral hover fill `menuHoverBg` (`Subtle` on light, `Muted` on dark) across every menu, select dropdown, and custom popover. Destructive items wrapped in `dangerItem(...)` keep red text/icon at rest and switch to a soft red hover fill (`DangerSoft`) with WCAG-contrast red text and icon on highlight. Install/catalog menus (`databaseInstallMenu`, `cliInstallMenu`) render lightweight `16 px` brand logos directly inside the row without heavy bordered icon tiles.
  - **Lucide iconography & canonical top-to-bottom order:** Mirror the table row semantic flow from safe inspection down to destructive actions, separated by dividers:
    1. **View / Open:** `info`, `external-link`, `arrow-up-right`, `container`, `folder-open`, `file-text`
    2. **Utilities:** `copy`, `folder-open` (reveal), `activity`, `download`, `circle-arrow-up`, `star`, `check`
    3. **Observe / Interact:** `scroll-text`, `square-terminal`, `terminal`, `ethernet-port`
    4. *(separator)* **Lifecycle / Edit:** `play`, `square`, `pause`, `refresh-cw`, `code-xml`, `sliders-horizontal`
    5. *(separator)* **Destructive (always bottom, `dangerItem(...)`):** `trash-2` (or `square` for process stop in Ports), rendered in red text/icon with `DangerSoft` hover tint.
- **Live cluster & engine views:** Open with `‹ ›` history buttons, clickable root breadcrumb + context/namespace selectors, and freshness indicator; view switching uses the tab/pill bar below the header (no duplicate view dropdown in the breadcrumb; Kubernetes keeps `Cmd+J` / `Ctrl+J` for all resources). When the selected Docker engine responds or a Kubernetes cluster is active, clicking the sidebar item resumes the last view directly, and clicking it a second time returns to the section root.
- **Compact alert banners (`warningRow` / `warningWith` / `infoBanner`):** Inline warnings and informational notices at the top of pages and cards use soft tinted alert containers (`WarningSoft` / `InfoSoft` with matching icon, 8 px radius, and optional trailing action button) rather than bare colored text lines.
- **Shared bottom drawers (`internal/ui/terminal_drawer.go`, `internal/ui/log_drawer.go`):** Projects, Docker Engine, and Kubernetes share the same warm-charcoal bottom resizable drawers (drag grip, double-click reset, expand up to 80% window height, mutual collapse when both are open). The terminal drawer hosts multi-tab sessions backed by `internal/termbuf` (`charmbracelet/x/vt`); the log drawer streams project scripts, Compose services, Docker containers, and Kubernetes pods/workloads without leaving the current screen. Nested `ui.Scroll` regions inside scrollable pages use `containScroll` so trackpad overscroll stays inside the nested region instead of jumping the outer page.
- **Localization & platform copy (`locales/`):** All 6 catalogs (`en`, `de`, `es`, `fr`, `ru`, `zh-Hans`) use locale-aware decimals (`formatDecimal` via `i18n.FormatNumber`) and localized units (`locales.UnitMb()`, `locales.SizeGb()`, etc.). Platform terminology is split via Go build-suffix helpers (`_darwin.go` / `_other.go` / `_windows.go`): macOS uses Menu Bar copy (`Menu Bar & Startup`, `In menu bar`), Windows and Linux use System Tray copy (`Tray & Startup`, `In tray`), and PATH origin copy matches Unix shell rc files vs Windows Registry.
- **Motion (`internal/ui/motion.go`):** Short state-driven transitions (tool card reveal over skeletons, hover fills, cleanup row collapse, stepper slides, progress bar transitions) that automatically degrade to opacity/color only when the OS "Reduce Motion" preference is enabled.
