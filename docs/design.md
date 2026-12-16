# Hearth Design System

Hearth uses a warm neutral palette with a single burnt-orange accent (`#E5582B`), native window chrome per OS, and MyGo v1.0 retained UI widgets (`internal/ui/`). Every screen builds on shared primitives and tokens in `internal/ui/` rather than hand-rolling per-screen colors, radii, or heights.

---

## 1. Colors & Surface Hierarchy

Hearth separates UI depth into three calm, warm layers (never cold zinc or harsh pure black/white):
1. **Sidebar (`Sidebar` / macOS vibrancy):** Warm stone backdrop behind left navigation (`#EAE7E0` light / `#12100E` dark, with OS vibrancy + translucent `SidebarTint` on macOS).
2. **Canvas (`Canvas`):** Recessed content tray behind islands (`#F3F1EC` light / `#141210` dark).
3. **Islands (`Background`):** Flat elevated content surfaces (`#FFFFFF` light / `#1F1D1A` dark) with a `1 px` `Divider` outline and zero drop shadows.

### Core Palette (`internal/ui/theme.go`)

| Role | Token | Light | Dark | Usage |
| --- | --- | --- | --- | --- |
| Brand accent | `Accent` | `#E5582B` | `#E5582B` | Primary CTAs, active icons, Hearth mark |
| Accent text on accent | `Palette.AccentText` | `#FFFFFF` | `#FFFFFF` | Text and icons inside `PrimaryButton` / danger fills (never use `Palette.Background`) |
| Accent soft / ink | `pal.AccentSoft` / `pal.AccentInk` | `#FDEEE7` / `#B9441F` | `#3A241B` / `#FF8A62` | Project badges, pinned highlights, active accents |
| Canvas | `pal.Canvas` | `#F3F1EC` | `#141210` | Main content tray behind islands |
| Sidebar | `pal.Sidebar` | `#EAE7E0` | `#12100E` | Left navigation rail (fallback when vibrancy is unavailable) |
| Sidebar active / hover | `pal.SidebarChosen` / `pal.SidebarHover` | `#FFFFFF` / `#E1DDD5` | `#292622` / `#1F1C19` | Active raised pill and rest hover inside sidebar |
| Island background | `Palette.Background` | `#FFFFFF` | `#1F1D1A` | Flat islands (tables, cards, KPI strips, inspectors) |
| Interactive control surface | `Palette.Surface` | `#FFFFFF` | `#2B2824` | Buttons, inputs, `styledSelect`, `kubeIconAction` |
| Control surface hover / pressed | `Palette.SurfaceHover` / `SurfacePressed` | `#F4F2ED` / `#EAE7E0` | `#34312C` / `#47433D` | Hover and pressed states for bordered controls |
| Subtle / Muted | `pal.Subtle` / `pal.Muted` | `#F4F2ED` / `#E5E1D9` | `#25221E` / `#282521` | Secondary wells, icon tiles, neutral pills, ghost button hover |
| Row hover / Active row | `pal.RowHover` / `pal.ActiveRow` | `#FAF8F5` / `#FFF8F3` | `#26231F` / `#2D221C` | Clickable rows inside islands; active/selected row tint |
| Segmented track / pill | `colorSegmentTrack` / `colorSegmentPill` | `#E5E1D9` / `#FFFFFF` | `#1C1A17` / `#302C28` | Recessed segmented track with elevated active pill |
| Island border / Inner line | `pal.Divider` / `pal.Line` | `#E1DDD6` / `#EAE6DF` | `#322E29` / `#2B2824` | `Divider` for island outlines; `Line` for inner row hairlines |
| Control border | `pal.ControlBorder` | `#DCD8D0` | `#3E3A34` | Inputs, selects, bordered buttons, source badges |
| Text hierarchy | `Palette.Text` / `TextMuted` / `pal.TextFaint` | `#1D1B18` / `#59554E` / `#757068` | `#F2EFEA` / `#B4AEA5` / `#918B81` | Primary copy, secondary copy / empty states, tertiary captions / table headers (AA contrast) |
| Monospace text | `pal.MonoText` | `#47433D` | `#D4CFC7` | Versions, file paths, commands, ports, sizes |
| Dark secondary action | `colorDarkActionBg` / `colorDarkActionText` | `#1D1B18` / `#FFFFFF` | `#EDE9E3` / `#1C1A18` | `darkActionButton` ("Fix...", "Resolve...") |
| Success | `Palette.Success` / `SuccessSoft` / `SuccessText` | `#2E9A5C` / `#E7F5EC` / `#23794A` | `#3DBA72` / `#1A2E21` / `#5FD08E` | Running, healthy, on PATH, current context, `Local`/`Personal` env |
| Warning | `Palette.Warning` / `WarningSoft` / `WarningText` | `#C98208` / `#FBF2DE` / `#9A6300` | `#E0A23A` / `#33291A` / `#E3AE4A` | Duplicates, stopped engine, warnings, `Staging` env |
| Info | `pal.Info` / `InfoSoft` / `InfoText` | `#3A73DA` / `#E8EFFC` / `#244A8F` | `#5B8EF0` / `#1C2639` / `#8DB4F5` | Scanning, informational banners, `Work` env, `MCP · RO` |
| Danger | `Palette.Danger` / `DangerSoft` / `DangerText` | `#D2453A` / `#FBEAE8` / `#8C2A22` | `#EF5B4F` / `#3B1F1C` / `#FF8A80` | Errors, crashes, destructive actions, `Prod` env |

### Console & Drawer Palette (`internal/ui/log_drawer.go`)

Terminal and log drawers share a fixed warm-charcoal console theme across both light and dark modes (`logSurfaceBg: #1C1A18`, `logBarBg: #24211E`, `logInputBg: #151311`, `logBorderColor: #34302C`, `logGripColor: #4A443E`, `logHoverBg: #2F2B27`, `logTextFg: #F3EFEA`, `logTextMuted: #A59E96`, `logTextFaint: #756F68`, `logStatusGreen`/`Amber`/`Red`/`RedSoft`/`Blue`/`Gray`). Reuse these tokens everywhere dark console output renders (including `ports_inspector.go`, `project_scripts.go`, and `kube_logs.go`).

---

## 2. Typography & Iconography

- **UI Font:** `Inter` (`FontSans`, SIL OFL 1.1), embedded via `ui.RegisterFont`. Standard controls (`28 px` buttons, selects, segments, inputs) normalize to `12 px` across macOS, Windows, and Linux while scaling with OS accessibility `TextScale`.
- **Monospace Font:** `JetBrains Mono` (`FontMono`, SIL OFL 1.1) for versions, file paths, commands, ports, byte sizes, counts in section headers, and diffs.
- **Type Scale:**
  - Page title: `15 px` semibold (`600`), `Palette.Text` (tool hero pages: `22 px` semibold)
  - Page subtitle: `11.5 px` regular (`400`), `pal.TextFaint`
  - Island section title (`groupSectionHeader`): `13.5 px` semibold (`600`), `Palette.Text`
  - Dialog title (`dialogTitlePx`): `16 px` semibold (`600`), `Palette.Text`
  - Primary row title: `13 px` regular/medium (`400`/`500`), `Palette.Text`
  - Secondary row caption / empty state: `11.5-12.5 px`, `Palette.TextMuted` or `pal.TextFaint`
  - Table column header: `11.5 px` semibold (`600`), `pal.TextFaint`, **sentence case**
  - Sub-section divider inside dialogs/inspectors (`subSectionHeader`): `10.5 px` semibold (`600`), `pal.TextFaint`, **UPPERCASE**
- **Stable selection weight:** Segmented tabs and filter/list rows keep constant font weight between inactive and active states so glyphs never shift during transitions; distinguish state via pill elevation, accent icon, and text contrast.
- **Icons (`resources/icons/`):**
  - `lucide/` - UI icons (Lucide, ISC): `14 px` in buttons/rows, `16 px` in sidebar items and brand menus.
  - `brand/` - monochrome brand marks for sidebar navigation (Simple Icons, CC0).
  - `logo/` - full-color brand tiles (`<slug>-dark.svg` variants for dark mode), resolved via shared `entityTile` / `toolLogo` / `iconOrLogo` helpers (`internal/ui/entity_icons.go`).

---

## 3. Spacing, Layout Rhythm & Window Chrome

- **Window sizes:** Default `1280x820`, minimum `1000x680` (verified in `ui.NewTester` layout tests). Narrow breakpoint: `< 1180 px` (two-column screens collapse to vertical stacking).
- **Sidebar island:** `240 px` width, `8 px` outer margin (top/left/bottom), `12 px` radius, `1 px` `Divider` outline (or `SidebarGlassBorder` + `SidebarSheen` over macOS vibrancy), right scrollbar clearance.
- **Platform chrome (`c.TitleBar()`):**
  - **macOS:** `TitleBarHidden`, traffic lights at `(20, 20)` inset in top-left of sidebar island (`44 px` top clearance).
  - **Windows 11:** Logo starts at `12 px` top clearance; page header reserves `c.TitleBar().Right + 12` on the right for caption buttons.
  - **Linux:** `TitleBarHeight: 56`, respects `gtk-decoration-layout`.
- **Standard Spacing Constants (`internal/ui/scroll_layout.go`):**
  - Horizontal page padding: `pagePadX = 28 px`
  - Bottom page margin: `pagePadBottom = 24 px`
  - Top padding below `56 px` header: `20-22 px` (`16-20 px` above a pinned toolbar + `4 px` at the top of `canvasScroll` below it)
  - Vertical gap between islands: `14 px` (working-island / dense views) or `16-18 px` (multi-island dashboards)
  - Gap between `groupSectionHeader` and its island: `6 px`
  - Two-column side widths: `sideColStandard = 342 px` (secondary side cards in `columns()`), `sideColDetail = 422 px` (master-detail inspector column in `detailColumn()`).
- **Two Explicit Scroll Models (`internal/ui/scroll_layout.go`):**
  1. **Working Island (`scrollIsland` / `scrollIslandSized`):** Flat tables and ungrouped master-detail screens (`Databases`, `Package Managers`, `Docker Engine`, `Kubernetes` live workloads, `Services & Ports`, `PATH & Environment`, `MCP`, `Projects`). Header, tabs, filters, and search stay pinned (`NoShrink(true)`); the island below stretches (`Grow(1).MinHeight(0)`) to the `24 px` bottom margin while only inner rows scroll.
  2. **Multi-Island Canvas (`canvasScroll` + `titledGroupIsland`):** Dashboards, hubs, and grouped lists (`Overview`, `Resources`, `Quotas`, `Usage`, `Updates`, `Cleanup`, `Problems`, `Skills`, `Instructions`, `API`, `Servers`, `Settings`, `Git`, `AI Agents`, language runtimes). Mode tabs and filter bars stay pinned above `canvasScroll`, which renders a `1 px` `pal.Line` top hairline and `glass.ScrollEdge` fade once `scrollY > 0`.

---

## 4. Page Headers & Breadcrumbs

- **Geometry:** `56 px` height (`headerWith` and `liveHeader` in `internal/ui/app.go`), floating directly on `Canvas` with no full-width background bar.
- **Left side (strictly navigation, never status badges):**
  - Browser-like Back / Forward (`< >`) history buttons (`historyNav`) separated by a `1x16` divider.
  - Top-level screens: `15 px` semibold title + `11.5 px` `TextFaint` subtitle (unique summary facts like disk totals or live load append to the subtitle).
  - Nested / live views: clickable `breadcrumbRoot` + `pathSlash()` (`chevron-right`) + active switcher trigger (`dbPathButton` / `pathButton`).
- **Right side (strict left-to-right hierarchy, `Gap(8)` / `actionButtonGap`):**
  `[Status / Env pill] [Polling toggle] [(i) Help] [Utility icon buttons / Refresh] [Secondary text button] [Primary CTA]`
  - **Status pill:** `headerStatusPill` (`28 px` height, `8 px` radius) for connection/Prod/auth state; omit safe default `Local` / `Personal` noise when nothing special applies.
  - **Live polling toggle:** `headerPollingToggle` (`● Auto · 3 s` / `Paused`) on every live-polled screen (`Services & Ports`, `Resources`, `Servers` live).
  - **Contextual help:** `helpInfoButton` (`28x28` `(i)` button) opening a `menuPanelStyle` popover that auto-closes on navigation.
  - **Utility & refresh icon buttons:** `headerIconButton` (`28x28`, `TextMuted` -> `Text` or `DangerText`) and `headerRefreshButton` (`28x28` spinning `refresh-cw`).
  - **Primary CTA:** Always anchored on the **far right**.

---

## 5. Buttons

- **Two Standard Heights:**
  - `controlHeight = 28 px`, `8 px` radius: headers, toolbars, dialogs, inputs, selects.
  - `rowControlHeight = 24 px`, `6 px` radius: inline actions inside table and list rows.
- **Button Hierarchy:**
  1. **Primary CTA (`ui.PrimaryButton`):** One burnt-orange primary action per screen/dialog (never duplicate the header's primary CTA as a second orange button inside an empty state on the same screen). Custom children inside `ui.PrimaryButton("")` MUST use `Palette.AccentText` (never `Palette.Background`).
  2. **High-contrast secondary action (`darkActionButton`):** Used for prominent corrective actions ("Fix...", "Resolve...", "Move to Keychain") without competing with the page's accent CTA. Backed by `colorDarkActionBg` / `colorDarkActionHov` / `colorDarkActionText`.
  3. **Standard secondary (`ui.Button`):** `Palette.Surface` fill, `pal.ControlBorder` outline, `Palette.SurfaceHover` on hover.
  4. **Bordered toolbar icon buttons (`headerIconButton`, `kubeIconAction`, `kubeDangerIconAction`):** `28x28`, `8 px` radius, `Palette.Surface` fill, `pal.ControlBorder` outline, `colorFade`. Spaced by `iconActionGap = 4 px` in toolstrips (`8 px` in page headers).
  5. **Ghost row icon buttons (`iconButton`, `hoverDangerIconButton`, `disabledIconButton`):** Borderless `24x24`, `6 px` radius, `TextMuted` -> `Text` on `pal.Muted` hover (`hoverDangerIconButton` turns `Danger` on `DangerSoft`). Spaced by `2 px` inside row action clusters.
  6. **Toggles (`toggle()` / `ui.Switch`):** Reserved for dedicated binary on/off states (`Settings`, MCP servers, Skills, CronJobs, engines, deployments).

---

## 6. Tabs, Filters & Inputs

- **Segmented Tabs (`segments` / `segmentsWithWarn` in `internal/ui/projects.go`):**
  - Default tab control across tool pages, settings, dialogs, and sub-views (`controlHeight = 28 px`, `8 px` radius track).
  - Track uses `colorSegmentTrack` (recessed); active pill uses `colorSegmentPill` (elevated in BOTH light and dark themes) + `colorSegmentPillShadow` (zero layout-shifting borders on active pills).
  - Must stay pinned above `canvasScroll` / `scrollIsland` so switching tabs never requires scrolling back up.
- **Live View Navigation Pills (`pillTabRestStyle` / `pillTabActiveStyle` in `internal/ui/projects.go`):** High-density live clusters (`Docker Engine`, `Kubernetes`, `Package Managers`, `Database Viewer`, `GitHub & GitLab`) and agent/API filter chips use `Height(controlHeight)` (`28 px`), `Radius(999)`, `Palette.Surface` rest, `Palette.SurfaceHover` hover, `colorFade`, and solid active pills (`Palette.Text` / `Palette.Background`).
- **Dynamic segments rule:** Never wrap `segments(...)` in bare `ui.Dynamic(...)` that subscribes to the active tab's notification channel, or the element rebuilds on click and skips animation. Use `ui.DynamicOn` keyed strictly on tab counts (or reactive count functions in `toolSegments`).
- **Filter Bars:** `Gap(8)`, `Align(Center)`, `NoShrink(true)`, `Wrap(isNarrow)` on narrow windows. Search fields default to `Width(200)` and `Height(controlHeight)`.
- **Inputs & Selects:**
  - Always use `ui.SearchField` (never raw `ui.TextInput`) for search/filter boxes so magnifying glass and clear controls stay uniform.
  - Always use `styledSelect` / `styledSelectPrefixed` (never raw `ui.Select`). `selectTriggerStyle` uses `Palette.Surface` (`#FFFFFF` / `#2B2824`) + `pal.ControlBorder` + `Height(controlHeight)` so selects match buttons and text inputs in both themes.
  - Single-line form inputs default to `Height(controlHeight)` (`28 px`).

---

## 7. Tables & Lists

- **Column Headers (inside `12 px` white/dark islands):**
  - `Palette.Background` fill (never tinted gray that blends with `Canvas`), `Padding(9, 16)`, `11.5 px` semibold (`600`) `pal.TextFaint` in **sentence case**, `1 px` `pal.Line` bottom border.
- **Left-to-Right Column Order:**
  1. `[Checkbox]` (optional bulk selection)
  2. **Entity / Name** (`Grow(1)` + at most one short mono subline)
  3. **Status / State** (dedicated column + optional `20x20` row issue badge from `row_issue.go`)
  4. **Domain attributes** (`Source`, `Kind`, `Env`, `Address`, `Usage`, ...)
  5. **Metrics / Size / Time** (right-aligned `FontMono`)
  6. **Actions** (fixed right-aligned icon cluster)
- **Row Geometry & Dividers:**
  - Data tables: `44 px` minimum height (`MinHeight(44)`), `Padding(6, 16)`.
  - Rich 2-line icon-tile rows (`projectRow`, profile/host rows, `settings` nav rows): `50 px` minimum height (`MinHeight(50)`).
  - Inner row dividers ALWAYS use `pal.Line` (reserve `pal.Divider` strictly for outer island borders).
- **Canonical Row Action Order (left-to-right, `Gap(2)`):**
  - Contextual actions on left edge (omitted when irrelevant, no blank holes): `Upgrade`, `Open in browser`, `Open project`, `Open CLI`, `SSO login`.
  - Persistent columns on right edge (`disabledIconButton` when unavailable):
    1. Utility (`Open source`, `Copy`, `Reveal`, `Ping`, `Pull`)
    2. Observe / Interact (`Terminal`, `Logs`)
    3. Lifecycle / Power (single `▶/■` toggle, `Restart`, `Hide`)
    4. Overflow (`⋯`)
    5. Destructive (`🗑` far right via `hoverDangerIconButton`)
  - Inline `24 px` text buttons separate from trailing icon clusters with `rowActionDivider()` (`1x16`). Multi-row selection opens `floatingBulkBar`.

---

## 8. Badges, Chips & Environment Profiles

- **Badge Primitives:**
  - **Status chip (`chip(dot, bg, fg, label)`):** `6 px` radius, `Padding(2, 6)`, `11 px`, `5x5` status dot. Use for live/stateful statuses (`in PATH`, `Running`, `Connected`, environment chips) - never fake dots with `"● "` string prefixes inside `aiTag`.
  - **Compact tag (`aiTag(label, bg, fg)`):** `5 px` radius, `Padding(1, 6)`, `10.5 px` medium (`500`), no dot. Use for short metadata tags (`Recommended`, `Shadowed`, `MCP · RO`, `Current`).
  - **Monospace source/file badge (`sourceBadge`):** `5 px` radius, `Padding(2, 7)`, `11 px` `FontMono`, `pal.MonoText`, `1 px` `pal.ControlBorder`.
- **Canonical Environment Semantics (`envSemanticColors` in `internal/ui/tool.go`):**
  Shared identically across **Databases**, **Remote Servers (SSH)**, and **API Client**:
  - `Local` / `Personal` -> **Success** (green: `Palette.Success` / `SuccessSoft` / `SuccessText`)
  - `Staging` -> **Warning** (amber: `Palette.Warning` / `WarningSoft` / `WarningText`)
  - `Work` -> **Info** (blue: `pal.Info` / `InfoSoft` / `InfoText`)
  - `Prod` -> **Danger** (red: `Palette.Danger` / `DangerSoft` / `DangerText`)
- **Read-Only & Prod-Guard Conventions:**
  - Read-Only (`· RO`) suffix is honored across **all** environments whenever read-only protection is active.
  - Active `Prod` connections render a `3 px` `Palette.Danger` top accent stripe above the live header and expose a clickable `headerStatusPill` for session unlock/lock.
  - `MCP · RO` access badges use `pal.InfoSoft` / `pal.InfoText` consistently across Kubernetes and Databases.

---

## 9. Hovers, Popovers, Switchers & Modals

- **Strict Hover Token Mapping:**
  - Clickable rows inside white/dark islands (`navListRow`, `projectRow`, `settings` nav rows, table/list rows, tray rows): `pal.RowHover` (active/selected row: `pal.ActiveRow`).
  - Items inside floating menus, selects, and popovers: `colorMenuHoverBg` (`pal.Subtle` light / `pal.Muted` dark).
  - Borderless ghost icon buttons (`iconButton`): `pal.Muted` + icon brightens to `Palette.Text`.
  - Bordered controls (`ui.Button`, `styledSelect`, `kubeIconAction`): `Palette.SurfaceHover`.
  - Sidebar items: `pal.SidebarHover` (or `pal.SidebarGlassHover` over vibrancy).
- **Menus & Popovers (`internal/ui/menu.go`):**
  - All menus (`rowMenu`, `dropdownMenu`, `contextMenu`), selects (`styledSelect`), and custom popovers (`styledPopover`, `helpInfoButton`, `forwardPopover`, `shellPopover`) share `menuPanelStyle` chrome: `12 px` radius, `colorMenuBg`, `1 px` `colorMenuBorder`, dual warm shadow (`colorMenuShadowFar` + `colorMenuShadowNear`), and `menuMotion` (150 ms enter / 95 ms exit, `Flip: true`).
  - `styledPopover` already applies `6 px` outer padding; callers MUST NOT nest a second `Padding(6)` inside.
  - Context/profile/server switchers use `switcherPopoverItem`: `Padding(7, 10)`, `8 px` radius, `pal.ActiveRow` when active, `colorMenuHoverBg` hover, trailing `13 px` `Accent` check.
  - Canonical menu order (top-to-bottom): View/Open -> Utilities -> Observe/Interact -> *(separator)* Lifecycle/Edit -> *(separator)* Destructive (`dangerItem(...)` at bottom).
- **Modal Dialogs (`internal/ui/dialog.go`):**
  - Built with `dialogBase` + `styleDialogPanel` + `dialogHeader` + `dialogFooter`.
  - `14 px` radius, `Palette.Background`, `1 px` `pal.Divider`, layered shadow (`colorDialogShadFar` + `colorDialogShadNear`), adaptive backdrop (`colorDialogBackdrop`: `0.25` light / `0.48` dark).
  - `20 px` horizontal padding (`dialogPadX`), `28x28` `Subtle` close button, `controlHeight` footer buttons spaced by `8 px`.

---

## 10. Drawers, Splitters & Side Inspectors

- **Shared Bottom Drawers (`internal/ui/terminal_drawer.go`, `internal/ui/log_drawer.go`):**
  - Used by Projects, Docker Engine, Kubernetes, and Remote Servers (SSH).
  - Fixed warm-charcoal console palette, `10 px` top resize grip via shared `drawerResizeGrip` (`36x3` `logGripColor` pill turning `Accent` on hover/drag), double-click grip resets to default height, expand toggle stretches up to **80% of window height**, mutual collapse when both terminal and log drawers are open.
  - Mount drawers conditionally with `ui.Show(...)` inside the page's outer flex column so drag height persists across updates. Hide local shell selectors (`sh / bash / zsh`) on SSH tabs.
  - Nested scroll regions inside scrollable pages wrap in `containScroll` so trackpad overscroll does not jump the outer canvas.
- **Resizable Splitters & Side Inspectors:**
  - Prefer MyGo's native `ui.Split` / `ui.SplitVerticalPercent` for user-adjustable workspaces (Database Data/SQL panes) and `islandChromeStyle` (`Palette.Background` + `pal.Divider`) on every split pane in both light and dark modes (never `Palette.Surface` for islands).
  - Side inspectors (`detailFrame`, `ports_inspector`, `agents`, `db_data`) use `subSectionHeader` (`10.5 px` uppercase `TextFaint`) for internal section dividers.

---

## 11. Islands, Section Headers, KPI Strips & Empty States

- **Islands & Section Titles (`internal/ui/scroll_layout.go`):**
  - Section and group titles sit **outside above the island** (`Gap(6)` on `Canvas`) via `titledGroupIsland` / `groupSectionHeader` (`13.5 px` semibold `Palette.Text` + optional right-aligned `11 px` `FontMono` count/action) - never inside the card.
  - `subSectionHeader` (`10.5 px` semibold uppercase `pal.TextFaint`) is reserved strictly for internal dividers inside dialogs, popovers, and side inspector panels.
- **Disclosure & Collapsible Lists (`internal/ui/motion.go`, `internal/ui/scroll_layout.go`):**
  - **Unified motion (`disclosureMotion`):** Animate the entire children container as one unit (`180 ms` enter, `130 ms` exit, `Opacity(0)` + `Collapse(true)`). Never attach per-row `rowMotion` (`ui.Smooth`) to collapsible children (reserve `rowMotion` strictly for physical item removals/insertions).
  - **Unified chevron (`disclosureChevron`):** Always use one `chevron-right` icon (`13-14 px` `pal.TextFaint`, `GroupHover` -> `Palette.Text`) rotating `0 deg -> 90 deg` over `150 ms` (`Pose: true`) instead of swapping two icons.
  - **Section-level disclosure (`collapsibleSection`):** Clickable `groupSectionHeader`-styled row directly on `Canvas` (`Radius(8)`, `Padding(4, 6)`, hover `pal.Muted.Alpha(0.55)`) above an island wrapped in `ui.Show(..., disclosureMotion)` (CLI `Available to install`, Skills groups, Sidebar sections).
  - **In-table row groups:** Parent row with `disclosureChevron` + `ui.Show` children column styled with `disclosureMotion` (Docker Compose stacks, Kubernetes Pod owner groups, Cleanup projects).
- **KPI Strips (`kpiStrip` in `internal/ui/tool.go`):**
  - Single `12 px`-radius island with `1 px` `pal.Line` vertical dividers and compact 2-line cells (dot + label above; `14.5 px` semibold value + inline muted caption on baseline). Reserved for dedicated metrics/dashboard screens (`Resources`, `Usage`, `Quotas & limits`, `Servers` live).
- **Empty States:**
  - Inside list cards: use `cardNote(text)` (`12 px` `Palette.TextMuted`, `Padding(12, 14)`).
  - Full-card empty states: use `emptyStateCard(key, icon, title, hint, actions)` (`internal/ui/scroll_layout.go`: centered `40x40` `pal.Subtle` icon tile, `14 px` semibold title, `12 px` `Palette.TextMuted` guidance `MaxWidth(440)`, and secondary buttons when the page header already holds the primary CTA).
- **Automated Enforcement (`internal/ui/design_guard_test.go`, `internal/ui/tooltip_guard_test.go`):** CI guards prevent raw `ui.Select`, hardcoded console/action hex literals outside `theme.go`/`log_drawer.go`, `pal.Divider` on inner row hairlines, and redundant duplicate tooltips.

---

## 12. Motion, Tooltips & Localization

- **Tooltips (`tipIfTruncated` / `clippedTip`, enforced by `internal/ui/tooltip_guard_test.go`):**
  - Never attach unconditional `.Tooltip(x)` repeating visible text.
  - Single-line labels, captions, breadcrumbs, and `aiTag`s show tooltips only when truncated (`e.Truncated()`).
  - Text buttons/rows use `.Label(...)` for accessibility/tests and add `.Tooltip(...)` only for extra context (full path, URL, command, shortcut). Icon-only buttons and textless switches always keep a tooltip. Console drawer buttons use `consoleTooltip(...)` for high-contrast dark tooltips.
- **Motion (`internal/ui/motion.go`):** Short state-driven transitions (`colorFade`, `menuMotion`, `numericTransition`, `drawerEnter`) that automatically degrade to opacity/color only when OS "Reduce Motion" is enabled.
- **Localization & Platform Copy (`locales/`):** All 6 catalogs (`en`, `de`, `es`, `fr`, `ru`, `zh-Hans`) use locale-aware decimals (`formatDecimal`) and localized units. OS terminology splits via build-suffix files (`Menu Bar` on macOS vs `Tray` on Windows/Linux).
