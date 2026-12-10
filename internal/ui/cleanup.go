package ui

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/cleanup"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/versions"
	"github.com/Blinks44/hearth/locales"
)

// cleanupPage is the Cleanup page's path.
const cleanupPage = "/cleanup"

// cleanupAgeThresholds maps a.cleanupAge tab index to minimum age.
var cleanupAgeThresholds = []time.Duration{
	0,
	30 * 24 * time.Hour,
	90 * 24 * time.Hour,
	180 * 24 * time.Hour,
}

// caches name the tools' caches by ID.
var caches = map[string]string{
	"npm":                    "npm",
	"npm-npx":                "npm npx",
	"pnpm":                   "pnpm",
	"pnpm-cache":             "pnpm",
	"yarn":                   "Yarn",
	"yarn-berry":             "Yarn Berry",
	"corepack":               "Corepack",
	"bun":                    "Bun",
	"node-gyp":               "node-gyp",
	"typescript":             "TypeScript",
	"deno":                   "Deno",
	"cypress":                "Cypress",
	"puppeteer":              "Puppeteer",
	"electron":               "Electron",
	"uv":                     "uv",
	"pip":                    "pip",
	"poetry":                 "Poetry",
	"pre-commit":             "pre-commit",
	"brew":                   "Homebrew",
	"scoop":                  "Scoop",
	"mise":                   "mise",
	"golangci-lint":          "golangci-lint",
	"cargo":                  "Cargo",
	"rustup":                 "rustup",
	"gradle":                 "Gradle",
	"maven":                  "Maven",
	"coursier":               "Coursier",
	"nuget":                  "NuGet",
	"composer":               "Composer",
	"bundler":                "Bundler",
	"ccache":                 "ccache",
	"sccache":                "sccache",
	"xcode":                  "Xcode DerivedData",
	"xcode-simulators":       "Xcode Simulators",
	"xcode-device-support":   "Xcode DeviceSupport",
	"xcode-archives":         "Xcode Archives",
	"swiftpm":                "SwiftPM",
	"cocoapods":              "CocoaPods",
	"android-cache":          "Android SDK",
	"pub":                    "Flutter pub",
	"playwright":             "Playwright",
	"helm":                   "Helm",
	"lima":                   "Lima",
	"docker-buildx":          "Docker Buildx",
	"huggingface":            "Hugging Face",
	"torch":                  "PyTorch",
	"claude-cache":           "Claude Code",
	"codex-cache":            "Codex",
	"codex-runtimes":         "Codex",
	"codex-worktrees":        "Codex",
	"gemini-cache":           "Gemini CLI",
	"antigravity-cache":      "Antigravity",
	"antigravity-recordings": "Antigravity",
	"copilot-cache":          "Copilot CLI",
	"opencode-cache":         "OpenCode",
	"cursor-cache":           "Cursor",
	"cursor-worktrees":       "Cursor",
	"windsurf-cache":         "Windsurf",
	"devin-cache":            "Devin",
	"vscode-cache":           "VS Code",
	"zed-cache":              "Zed",
	"jetbrains":              "JetBrains",
	"jetbrains-logs":         "JetBrains",
	"jetbrains-old":          "JetBrains",
}

// cleanupGroups are the Cleanup page's groups, a tab each after All.
var cleanupGroups = []cleanup.Group{cleanup.Caches, cleanup.Copies, cleanup.Docker, cleanup.Projects, cleanup.Models, cleanup.History, cleanup.WSL}

// candidates are what the last scan and count offer to clean up; nil
// before the first scan.
func (a *App) candidates(c *ui.Context) []cleanup.Candidate {
	now := c.Now()
	key := candidatesMemoKey{
		snapshot:     sigSnapshot(a.Snapshot),
		sizes:        a.Sizes,
		node:         a.NodeVersions,
		projectsHash: hashProjects(a.Projects),
		projectsLen:  len(a.Projects),
		staleDays:    a.CleanupStaleDays,
		minMB:        a.CleanupMinMB,
		excludeHash:  hashStrings(a.CleanupExclude),
		home:         a.Home,
		minute:       now.Unix() / 60,
	}
	if a.candidatesCache.valid && a.candidatesCache.key == key {
		return a.candidatesCache.items
	}
	var lines map[int]versions.Line
	if a.NodeVersions != nil {
		lines = a.NodeVersions.Lines
	}
	var opts cleanup.Options
	if a.CleanupStaleDays > 0 {
		opts.StaleAfter = time.Duration(a.CleanupStaleDays) * 24 * time.Hour
	}
	if a.CleanupMinMB > 0 {
		opts.MinFrees = int64(a.CleanupMinMB) * 1_000_000
	}
	opts.Exclude = a.CleanupExclude
	opts.Home = a.Home
	out := cleanup.FindWithOptions(a.Snapshot, a.Sizes, a.Projects, lines, now, opts)
	a.candidatesCache = candidatesMemo{valid: true, key: key, items: out}
	return out
}

func (a *App) excludeCleanupPath(path string) {
	p := filepath.Clean(strings.TrimSpace(path))
	if p == "" {
		return
	}
	if !slices.Contains(a.CleanupExclude, p) {
		a.CleanupExclude = append(a.CleanupExclude, p)
	}
	a.savePreferences()
}

func (a *App) restoreCleanupExcludedPath(path string) {
	a.CleanupExclude = slices.DeleteFunc(slices.Clone(a.CleanupExclude), func(v string) bool {
		return v == path
	})
	if len(a.CleanupExclude) == 0 {
		a.cleanupExcludedOpen = false
	}
	a.savePreferences()
}

// candidateKey tells a candidate apart across scans, for the user's
// choice of it.
func candidateKey(cand cleanup.Candidate) string {
	return string(cand.Kind) + "\x00" + cand.ID + "\x00" + strings.Join(cand.Paths, "\x00")
}

// chosen reports whether the candidate is chosen: as the user set it, or
// as Hearth offers it. One the plan cannot remove, as a copy from winget,
// is never chosen.
func (a *App) chosen(cand cleanup.Candidate) bool {
	if !ops.Cleans(cand, a.Snapshot) {
		return false
	}
	if v, ok := a.cleanupChoice[candidateKey(cand)]; ok {
		return v
	}
	return cand.Selected
}

// freeable is what the candidates free, all of them.
func freeable(cands []cleanup.Candidate) int64 {
	var n int64
	for _, cand := range cands {
		n += cand.Frees()
	}
	return n
}

// cleanupAmount formats the total space candidates free.
func cleanupAmount(cands []cleanup.Candidate) string {
	return formatBytes(freeable(cands))
}

type cleanupGroupRows struct {
	group cleanup.Group
	rows  []cleanup.Candidate
}

func (a *App) visibleCleanupGroups(cands []cleanup.Candidate, now time.Time) (groups []cleanupGroupRows, visible []cleanup.Candidate) {
	filter := strings.ToLower(strings.TrimSpace(a.cleanupFilter))
	var minAge time.Duration
	if a.cleanupAge > 0 && a.cleanupAge < len(cleanupAgeThresholds) {
		minAge = cleanupAgeThresholds[a.cleanupAge]
	}
	for _, g := range cleanupGroups {
		if a.cleanupTab > 0 && cleanupGroups[a.cleanupTab-1] != g {
			continue
		}
		var rows []cleanup.Candidate
		for _, cand := range cands {
			if cand.Kind.Group() != g {
				continue
			}
			if minAge > 0 && (cand.Changed.IsZero() || now.Sub(cand.Changed) < minAge) {
				continue
			}
			if filter != "" {
				haystack := strings.ToLower(a.candidateTitle(cand) + " " + a.candidateCaption(cand) + " " + candidateRoleLabel(cand))
				if !strings.Contains(haystack, filter) {
					continue
				}
			}
			rows = append(rows, cand)
		}
		if len(rows) > 0 {
			sortCleanupRows(rows, a.cleanupSort == 1)
			groups = append(groups, cleanupGroupRows{group: g, rows: rows})
			visible = append(visible, rows...)
		}
	}
	return groups, visible
}

func sortCleanupRows(rows []cleanup.Candidate, oldestFirst bool) {
	if !oldestFirst {
		slices.SortStableFunc(rows, func(a, b cleanup.Candidate) int {
			return cmp.Compare(b.Frees(), a.Frees())
		})
		return
	}
	slices.SortStableFunc(rows, func(a, b cleanup.Candidate) int {
		aKnown, bKnown := !a.Changed.IsZero(), !b.Changed.IsZero()
		if aKnown != bKnown {
			if aKnown {
				return -1
			}
			return 1
		}
		if aKnown && bKnown {
			if c := a.Changed.Compare(b.Changed); c != 0 {
				return c
			}
		}
		return cmp.Compare(b.Frees(), a.Frees())
	})
}

type cleanupProjectBucket struct {
	project string
	rows    []cleanup.Candidate
	total   int64
	changed time.Time
}

func groupProjectCandidates(rows []cleanup.Candidate, oldestFirst bool) []cleanupProjectBucket {
	index := map[string]int{}
	var buckets []cleanupProjectBucket
	for _, cand := range rows {
		i, ok := index[cand.Project]
		if !ok {
			i = len(buckets)
			index[cand.Project] = i
			buckets = append(buckets, cleanupProjectBucket{project: cand.Project})
		}
		b := &buckets[i]
		b.rows = append(b.rows, cand)
		b.total += cand.Frees()
		if cand.Changed.After(b.changed) {
			b.changed = cand.Changed
		}
	}
	for i := range buckets {
		sortCleanupRows(buckets[i].rows, false)
	}
	slices.SortStableFunc(buckets, func(a, b cleanupProjectBucket) int {
		if oldestFirst {
			aKnown, bKnown := !a.changed.IsZero(), !b.changed.IsZero()
			if aKnown != bKnown {
				if aKnown {
					return -1
				}
				return 1
			}
			if aKnown && bKnown {
				if c := a.changed.Compare(b.changed); c != 0 {
					return c
				}
			}
		}
		return cmp.Compare(b.total, a.total)
	})
	return buckets
}

func maxCandidateFrees(cands []cleanup.Candidate) int64 {
	var best int64
	for _, cand := range cands {
		if cand.Known && cand.Frees() > best {
			best = cand.Frees()
		}
	}
	return best
}

func candidateRole(cand cleanup.Candidate) string {
	if cand.Kind != cleanup.ProjectInstalls {
		return ""
	}
	if cand.Role != "" {
		return cand.Role
	}
	return projects.InstallRole(filepath.Base(cand.ID))
}

func candidateRoleLabel(cand cleanup.Candidate) string {
	switch candidateRole(cand) {
	case inventory.InstallRoleDeps:
		return locales.CleanupRoleDeps()
	case inventory.InstallRoleBuild:
		return locales.CleanupRoleBuild()
	}
	return ""
}

func (a *App) cleanupView(c *ui.Context, p page) {
	ui.Column(c).Fill().Children(func() {
		t := c.Theme()
		pal := Colors(t)
		now := c.Now()
		cands := a.candidates(c)
		visibleGroups, visibleCands := a.visibleCleanupGroups(cands, now)
		maxBytes := maxCandidateFrees(visibleCands)
		var selected []cleanup.Candidate
		for _, cand := range visibleCands {
			if a.chosen(cand) {
				selected = append(selected, cand)
			}
		}
		freshness := ""
		if a.Counting {
			freshness = locales.CleanupCounting()
		} else if a.Sizes != nil && !a.Sizes.Taken.IsZero() {
			freshness = locales.CleanupCounted() + " " + ago(c, a.Sizes.Taken)
		}
		a.headerWith(c, p.title(), p.subtitle(), headerExtras{
			before: func() {
				headerFreshness(c, a.Counting, freshness)
			},
			after: func() {
				a.recountSizesButton(c)
				a.cleanupButton(c, selected)
			},
			help: func() {
				var restorable, staleProjects []cleanup.Candidate
				for _, cand := range cands {
					if !cand.Selected || !ops.Cleans(cand, a.Snapshot) {
						continue
					}
					if cand.Kind.Group() == cleanup.Projects {
						staleProjects = append(staleProjects, cand)
					} else {
						restorable = append(restorable, cand)
					}
				}
				atOnceAside := ""
				if a.Sizes != nil {
					atOnceAside = formatBytes(freeable(restorable) + freeable(staleProjects))
				}
				helpSection(c, locales.CleanupAtOnce(), atOnceAside, true, func() {
					size := "—"
					if a.Sizes != nil {
						size = cleanupAmount(restorable)
					}
					helpRow(c, locales.CleanupAtOnceRow(), locales.CleanupAtOnceCaption(size), true)
					if len(staleProjects) > 0 {
						helpRow(c, locales.CleanupAtOnceProjectsRow(), locales.CleanupAtOnceProjectsCaption(cleanupAmount(staleProjects)), false)
					}
				})
				helpSection(c, locales.CleanupYourChoice(), "", false, func() {
					helpRow(c, locales.CleanupCopiesRow(), locales.CleanupCopiesCaption(), true)
					helpRow(c, locales.CleanupDockerRow(), locales.CleanupDockerCaption(), false)
					helpRow(c, locales.CleanupGroupProjects(), locales.CleanupProjectsCaption(), false)
					helpRow(c, locales.CleanupModelsRow(), locales.CleanupModelsCaption(), false)
					helpRow(c, locales.CleanupHistoryRow(), locales.ReasonForgotten(), false)
				})
				helpSection(c, locales.CleanupNotOffered(), "", false, func() {
					helpRow(c, locales.CleanupVolumes(), locales.CleanupVolumesCaption(), true)
					helpRow(c, locales.CleanupSystem(), locales.CleanupSystemCaption(), false)
					helpRow(c, locales.CleanupProjectVersions(), locales.CleanupProjectVersionsCaption(), false)
				})
			},
		})
		ui.Column(c).Grow(1).MinHeight(0).Gap(14).Padding(20, 28, 20, 28).Children(func() {
			if a.Sizes != nil && freeable(cands) > 0 {
				ui.Box(c).Shrink(0).Children(func() {
					a.cleanupBreakdownBar(c, cands)
				})
			}
			countNum := func(g cleanup.Group) int {
				n := 0
				for _, cand := range cands {
					if cand.Kind.Group() == g {
						n++
					}
				}
				return n
			}
			count := func(g cleanup.Group) string { return strconv.Itoa(countNum(g)) }
			hasWSL := countNum(cleanup.WSL) > 0
			if !hasWSL && a.cleanupTab == len(cleanupGroups) {
				a.cleanupTab = 0
			}
			toolbar := ui.Row(c).Gap(10).AlignItems(ui.Center).Shrink(0)
			if narrow(c) {
				toolbar.Wrap()
			}
			toolbar.Children(func() {
				tabs := []segment{
					{locales.TabAll(), strconv.Itoa(len(cands))},
					{locales.CleanupCaches(), count(cleanup.Caches)},
					{locales.CleanupCopies(), count(cleanup.Copies)},
					{"Docker", count(cleanup.Docker)},
					{locales.ProjectsTitle(), count(cleanup.Projects)},
					{locales.CleanupModels(), count(cleanup.Models)},
					{locales.CleanupGroupHistory(), count(cleanup.History)},
				}
				if hasWSL {
					tabs = append(tabs, segment{locales.CleanupGroupWSL(), count(cleanup.WSL)})
				}
				segments(c, "cleanup-tabs", &a.cleanupTab, tabs)
				ui.Box(c).Grow(1).Height(1)
				ui.SearchField(c.Key("cleanup-filter"), &a.cleanupFilter).Bind(&a.filterField).Placeholder(locales.CleanupFilter()).Height(controlHeight).Width(200)
			})
			if a.Sizes != nil && (len(cands) > 0 || len(a.CleanupExclude) > 0) {
				ageCount := func(d time.Duration) string {
					n := 0
					for _, cand := range cands {
						if !cand.Changed.IsZero() && now.Sub(cand.Changed) >= d {
							n++
						}
					}
					return strconv.Itoa(n)
				}
				ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Shrink(0).Children(func() {
					if len(cands) > 0 {
						segments(c, "cleanup-age", &a.cleanupAge, []segment{
							{locales.CleanupAgeAll(), ""},
							{locales.CleanupAge30(), ageCount(30 * 24 * time.Hour)},
							{locales.CleanupAge90(), ageCount(90 * 24 * time.Hour)},
							{locales.CleanupAge180(), ageCount(180 * 24 * time.Hour)},
						})
					}
					if len(a.CleanupExclude) > 0 {
						a.cleanupExcludedChip(c)
					}
					if len(cands) > 0 {
						ui.Box(c).Grow(1).Height(1)
						segments(c, "cleanup-sort", &a.cleanupSort, []segment{
							{locales.CleanupSortLargest(), ""},
							{locales.CleanupSortOldest(), ""},
						})
					}
				})
			}
			if cleanupHasProtectedFolders && !a.IncludeProtectedFolders {
				ui.Box(c).Shrink(0).Children(func() {
					a.cleanupProtectedBanner(c)
				})
			}
			if a.Sizes != nil && a.Sizes.DockerErr != "" {
				ui.Box(c).Shrink(0).Children(func() {
					warningRow(c, locales.CleanupDockerErr(a.Sizes.DockerErr))
				})
			}
			switch {
			case a.Snapshot == nil || a.Sizes == nil || a.Counting && len(cands) == 0:
				toolNote(c, locales.CleanupWaiting())
				return
			case len(cands) == 0:
				toolNote(c, locales.CleanupEmpty())
				return
			}
			scrollIsland(c, "cleanup-list-scroll", nil, func() {
				hasExclude := false
				for _, g := range visibleGroups {
					if g.group == cleanup.Projects {
						hasExclude = true
						break
					}
					for _, cand := range g.rows {
						if cand.Kind == cleanup.ProjectInstalls && len(cand.Paths) > 0 {
							hasExclude = true
							break
						}
					}
					if hasExclude {
						break
					}
				}
				shown := 0
				for _, g := range visibleGroups {
					ui.Row(c.Key(cleanupGroupTitle(g.group))).Transition(rowMotion).Gap(12).Padding(8, 16).AlignItems(ui.Center).Background(c.Theme().Background).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
						a.groupCheckbox(c, cleanupGroupTitle(g.group), g.rows)
						ui.Text(c, strings.ToUpper(cleanupGroupTitle(g.group))).Grow(1).MinWidth(0).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
						ui.Text(c, cleanupAmount(g.rows)).Width(cleanupSizeW).Shrink(0).TextAlign(ui.End).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
						if hasExclude || a.Shell != nil {
							ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
								if hasExclude {
									iconSpacer(c)
								}
								if a.Shell != nil {
									iconSpacer(c)
								}
							})
						}
					})
					if g.group == cleanup.WSL {
						ui.Row(c.Key("cleanup-wsl-warn")).Gap(10).Padding(10, 16).AlignItems(ui.Start).
							Background(pal.WarningSoft).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
							ui.Icon(c, Icon("triangle-alert")).Size(14, 14).Shrink(0).TextColor(pal.WarningText).Padding(2, 0, 0, 0)
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Text(c, locales.CleanupWSLWarningTitle()).FontSize(12).FontWeight(600).TextColor(pal.WarningText).Wrap()
								ui.Text(c, locales.CleanupWSLWarningText()).FontSize(11).TextColor(pal.WarningText).Wrap()
							})
						})
					}
					if g.group == cleanup.Projects {
						for _, bucket := range groupProjectCandidates(g.rows, a.cleanupSort == 1) {
							open := a.cleanupProjectExpanded(bucket)
							a.projectGroupHeader(c, bucket, open, hasExclude)
							shown += len(bucket.rows)
							if !open {
								continue
							}
							for _, cand := range bucket.rows {
								a.candidateRow(c, cand, maxBytes, true, hasExclude)
							}
						}
						continue
					}
					for _, cand := range g.rows {
						shown++
						a.candidateRow(c, cand, maxBytes, false, hasExclude)
					}
				}
				if shown == 0 {
					cardNote(c, locales.CleanupNone())
				}
			}, func() {
				ui.Box(c).Padding(8, 12).Children(func() {
					toolNote(c, locales.CleanupReadOnly())
				})
			})
		})
	})
}

// cleanupExcludedChip renders a compact chip showing how many paths are
// excluded from Cleanup scanning and opens a popover to restore them or jump
// to Settings.
func (a *App) cleanupExcludedChip(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	label := locales.CleanupExcludedChip(len(a.CleanupExclude))
	chipBtn := ui.ButtonBase(c.Key("cleanup-excluded-chip")).Row().Gap(6).Padding(5, 10).Radius(8).
		AlignItems(ui.Center).BorderWidth(1).BorderColor(pal.ControlBorder).Background(t.Background).
		Label(label).OnClick(func() { a.cleanupExcludedOpen = !a.cleanupExcludedOpen })
	if chipBtn.Hovered() || a.cleanupExcludedOpen {
		chipBtn.Background(pal.Subtle)
	}
	chipBtn.Children(func() {
		ui.Icon(c, Icon("eye-off")).Size(13, 13).TextColor(t.TextMuted).Shrink(0)
		ui.Text(c, label).FontSize(12).TextColor(t.Text).SingleLine()
		ui.Icon(c, Icon("chevron-down")).Size(12, 12).TextColor(pal.TextFaint).Shrink(0)
	})
	styledPopover(c.Key("cleanup-excluded-popover"), chipBtn, &a.cleanupExcludedOpen, func() {
		ui.Column(c).Width(320).Gap(8).Children(func() {
			ui.Text(c, locales.CleanupExcludedTitle()).FontSize(12.5).FontWeight(600).TextColor(t.Text)
			for _, raw := range a.CleanupExclude {
				entry := raw
				ui.Row(c.Key("excl:"+entry)).Gap(8).AlignItems(ui.Center).Padding(4, 0).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
					clipped(c, tilde(entry, a.Home)).Font(FontMono).FontSize(11).TextColor(t.TextMuted).Grow(1).MinWidth(0)
					ui.Button(c.Key("restore"), locales.CleanupExcludedRestore()).Height(24).OnClick(func() {
						a.restoreCleanupExcludedPath(entry)
					})
				})
			}
			ui.Row(c).Justify(ui.End).Padding(2, 0, 0, 0).Children(func() {
				ui.Button(c.Key("cleanup-excluded-settings"), locales.CleanupExcludedSettings()).Height(26).OnClick(func() {
					a.cleanupExcludedOpen = false
					a.router.Push(settings.path)
				})
			})
		})
	})
}

// cleanupProtectedBanner invites the user on macOS to opt in to scanning
// Desktop, Documents, and Downloads without triggering TCC prompts at startup.
func (a *App) cleanupProtectedBanner(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	bg := ui.Hex("#F6F9FE")
	border := ui.Hex("#D7E3F8")
	tileBg := pal.InfoSoft
	if t.Dark {
		bg = pal.InfoSoft
		border = pal.Info.Alpha(0.35)
		tileBg = pal.Info.Alpha(0.18)
	}
	ui.Row(c.Key("cleanup-protected-banner")).Radius(10).Background(bg).BorderWidth(1).BorderColor(border).
		Padding(10, 12).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(28, 28).Radius(8).Background(tileBg).Center().Shrink(0).Children(func() {
			ui.Icon(c, Icon("shield")).Size(15, 15).TextColor(pal.Info)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, locales.CleanupProtectedTitle()).FontSize(12.5).FontWeight(500).TextColor(t.Text)
			ui.Text(c, locales.CleanupProtectedHint()).FontSize(11.5).TextColor(t.TextMuted)
		})
		ui.Button(c.Key("cleanup-scan-protected"), locales.CleanupProtectedAction()).Height(controlHeight).Shrink(0).OnClick(func() {
			a.IncludeProtectedFolders = true
			a.savePreferences()
		})
	})
}

// cleanupBreakdownBar renders a stacked horizontal breakdown of reclaimable
// disk space across Caches, Dependencies, Build artifacts, Docker, and Other.
func (a *App) cleanupBreakdownBar(c *ui.Context, cands []cleanup.Candidate) {
	t := c.Theme()
	pal := Colors(t)
	var cachesBytes, depsBytes, buildBytes, dockerBytes, wslBytes, otherBytes int64
	for _, cand := range cands {
		n := cand.Frees()
		if n <= 0 {
			continue
		}
		switch cand.Kind.Group() {
		case cleanup.Caches:
			cachesBytes += n
		case cleanup.Docker:
			dockerBytes += n
		case cleanup.WSL:
			wslBytes += n
		case cleanup.Projects:
			if candidateRole(cand) == inventory.InstallRoleBuild {
				buildBytes += n
			} else {
				depsBytes += n
			}
		default:
			otherBytes += n
		}
	}
	type segmentBar struct {
		key   string
		label string
		bytes int64
		color ui.Color
	}
	all := []segmentBar{
		{"caches", locales.CleanupCaches(), cachesBytes, Accent},
		{"deps", locales.CleanupRoleDeps(), depsBytes, pal.Info},
		{"build", locales.CleanupRoleBuild(), buildBytes, t.Warning},
		{"docker", "Docker", dockerBytes, t.Success},
		{"wsl", locales.CleanupGroupWSL(), wslBytes, pal.AccentInk},
		{"other", locales.CleanupBreakdownOther(), otherBytes, pal.TextFaint},
	}
	var active []segmentBar
	for _, seg := range all {
		if seg.bytes > 0 {
			active = append(active, seg)
		}
	}
	if len(active) == 0 {
		return
	}
	ui.Column(c.Key("cleanup-breakdown")).Gap(8).Padding(10, 14).Radius(10).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
		ui.Row(c).Gap(2).Height(8).Radius(4).Clip().Background(pal.Muted).Children(func() {
			for _, seg := range active {
				ui.Box(c.Key(seg.key)).Height(8).Grow(float32(seg.bytes)).MinWidth(6).Background(seg.color)
			}
		})
		ui.Row(c).Gap(14).Wrap().AlignItems(ui.Center).Children(func() {
			for _, seg := range active {
				ui.Row(c.Key("legend-" + seg.key)).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(7, 7).Radius(3.5).Background(seg.color).Shrink(0)
					ui.Text(c, seg.label).FontSize(11).TextColor(t.TextMuted).SingleLine()
					ui.Text(c, formatBytes(seg.bytes)).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
				})
			}
		})
	})
}

// cleanupProjectExpanded reports whether a project bucket in Cleanup shows its
// child dependency/build rows: matches during search always expand, explicit
// user toggles win, and otherwise 1-2 folders start open while 3+ start
// collapsed so large monorepos stay scannable.
func (a *App) cleanupProjectExpanded(bucket cleanupProjectBucket) bool {
	if strings.TrimSpace(a.cleanupFilter) != "" {
		return true
	}
	if a.cleanupProjectOpen != nil {
		if open, ok := a.cleanupProjectOpen[bucket.project]; ok {
			return open
		}
	}
	return len(bucket.rows) <= 2
}

func (a *App) toggleCleanupProject(project string, open bool) {
	if a.cleanupProjectOpen == nil {
		a.cleanupProjectOpen = map[string]bool{}
	}
	a.cleanupProjectOpen[project] = !open
}

const cleanupSizeW = float32(78)

// projectGroupHeader renders a collapsible project sub-header in Cleanup.
func (a *App) projectGroupHeader(c *ui.Context, bucket cleanupProjectBucket, open, hasExclude bool) {
	t := c.Theme()
	pal := Colors(t)
	name := filepath.Base(bucket.project)
	caption := tilde(bucket.project, a.Home)
	if !bucket.changed.IsZero() {
		caption += " · " + locales.CleanupLastActive(bucket.changed)
	}
	chev := "chevron-down"
	if !open {
		chev = "chevron-right"
	}
	ui.Row(c.Key("proj-"+bucket.project)).Transition(rowMotion).Gap(12).Padding(6, 16).MinHeight(40).AlignItems(ui.Center).Background(t.Background).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
		a.groupCheckbox(c, name, bucket.rows)
		ui.ButtonBase(c.Key("toggle")).Row().Grow(1).MinWidth(0).Gap(8).Justify(ui.Start).AlignItems(ui.Center).Label(name).OnClick(func() {
			a.toggleCleanupProject(bucket.project, open)
		}).Children(func() {
			checkSize := t.Space(4)
			ui.Box(c).Size(checkSize, checkSize).Center().Shrink(0).Children(func() {
				ui.Icon(c, Icon(chev)).Size(13, 13).TextColor(pal.TextFaint)
			})
			ui.Icon(c, Icon("folder-git-2")).Size(15, 15).TextColor(pal.TextFaint).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					clipped(c, name).FontSize(12.5).FontWeight(600).TextColor(t.Text)
					if len(bucket.rows) > 1 {
						ui.Text(c, locales.EditorsFolders(len(bucket.rows))).FontSize(10).FontWeight(500).TextColor(t.TextMuted).SingleLine().Shrink(0).Padding(1, 6).Radius(4).Background(pal.Muted)
					}
				})
				clipped(c, caption).FontSize(10.5).TextColor(pal.TextFaint)
			})
		})
		ui.Text(c, cleanupAmount(bucket.rows)).Width(cleanupSizeW).Shrink(0).TextAlign(ui.End).Font(FontMono).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		if hasExclude || a.Shell != nil {
			proj := bucket.project
			ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
				if hasExclude {
					iconButton(c.Key("exclude"), "eye-off", locales.CleanupExcludeFolder()).OnClick(func() { a.excludeCleanupPath(proj) })
				}
				if a.Shell != nil {
					iconButton(c, "folder-open", showInFolder()).OnClick(func() { a.Shell.ShowItemInFolder(proj) })
				}
			})
		}
	})
}

// recountSizesButton triggers a fresh disk-usage count right now.
func (a *App) recountSizesButton(c *ui.Context) {
	headerRefreshButton(c, "cleanup-recount", locales.CleanupRecount(), a.Counting, a.RecountSizes == nil || a.Snapshot == nil, func() {
		if a.RecountSizes != nil {
			a.RecountSizes()
		}
	})
}

// cleanupButton is the header's button that proposes removing the
// selected candidates the plan removes; nothing when there are none.
func (a *App) cleanupButton(c *ui.Context, selected []cleanup.Candidate) {
	if a.BuildPlan == nil || a.Sizes == nil {
		return
	}
	var cands []cleanup.Candidate
	var titles []string
	for _, cand := range selected {
		if ops.Cleans(cand, a.Snapshot) {
			cands, titles = append(cands, cand), append(titles, a.candidateTitle(cand))
		}
	}
	if len(cands) == 0 {
		return
	}
	ui.PrimaryButton(c.Key("cleanup-run"), locales.CleanupRemoveSelected(cleanupAmount(cands))).
		Height(controlHeight).
		Disabled(a.Counting).
		OnClick(func() {
			target, snap, count := a.dockerTarget(), a.Snapshot, a.CountDocker
			a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
				var docker ops.CountDocker
				if count != nil {
					docker = func(ctx context.Context) ([]inventory.DockerUsage, error) { return count(ctx, env, snap) }
				}
				return ops.CleanupPlan(cands, titles, snap, env, target, docker)
			}, a.proposeOrSay)
		})
}

// dockerTarget is the terminal's Docker CLI and its selected context,
// which Docker's candidates were counted in.
func (a *App) dockerTarget() ops.DockerTarget {
	st, _ := a.Snapshot.Tool("docker")
	i := inventory.TerminalCopy(st.Installations)
	if i < 0 || st.Docker == nil {
		return ops.DockerTarget{}
	}
	endpoint := ""
	for _, k := range st.Docker.Contexts {
		if k.Name == st.Docker.Selected {
			endpoint = k.Endpoint
			break
		}
	}
	return ops.DockerTarget{CLI: st.Installations[i].Path, Context: st.Docker.Selected, Endpoint: endpoint}
}

// groupCheckbox is a group's check box: checked when every row shown the
// plan removes is chosen, mixed when some are; a click chooses them all,
// or none when all were.
func (a *App) groupCheckbox(c *ui.Context, title string, rows []cleanup.Candidate) {
	var keys []string
	on := 0
	for _, cand := range rows {
		if ops.Cleans(cand, a.Snapshot) {
			keys = append(keys, candidateKey(cand))
			if a.chosen(cand) {
				on++
			}
		}
	}
	all := ui.CheckOff
	switch {
	case on > 0 && on == len(keys):
		all = ui.CheckOn
	case on > 0:
		all = ui.CheckMixed
	}
	if ui.CheckboxState(c.Key("all"), &all, "").Label(locales.CleanupSelectGroup(title)).Disabled(len(keys) == 0).Changed() {
		if a.cleanupChoice == nil {
			a.cleanupChoice = map[string]bool{}
		}
		for _, key := range keys {
			a.cleanupChoice[key] = all == ui.CheckOn
		}
	}
}

func candidateBarColor(t *ui.Theme, pal Palette, cand cleanup.Candidate) ui.Color {
	switch cand.Kind.Group() {
	case cleanup.Caches:
		return Accent
	case cleanup.Docker:
		return t.Success
	case cleanup.WSL:
		return pal.AccentInk
	case cleanup.Projects:
		if candidateRole(cand) == inventory.InstallRoleBuild {
			return t.Warning
		}
		return pal.Info
	}
	return pal.TextFaint
}

// candidateRow is a candidate in the table: its check box, what it is and
// why Hearth offers it, and the space it frees with a relative bar.
func (a *App) candidateRow(c *ui.Context, cand cleanup.Candidate, maxBytes int64, grouped, hasExclude bool) {
	t := c.Theme()
	pal := Colors(t)
	key := candidateKey(cand)
	leftPad := float32(16)
	if grouped {
		leftPad = 16 + t.Space(4) + 12
	}
	ui.Row(c.Key(key)).Transition(rowMotion).Gap(12).Padding(6, 16, 6, leftPad).MinHeight(44).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
		on := a.chosen(cand)
		title := a.candidateTitle(cand)
		displayTitle := title
		if grouped && cand.Kind == cleanup.ProjectInstalls {
			displayTitle = cand.ID
		}
		if ui.Checkbox(c.Key("check"), &on, "").Label(title).Disabled(!ops.Cleans(cand, a.Snapshot)).Changed() {
			if a.cleanupChoice == nil {
				a.cleanupChoice = map[string]bool{}
			}
			a.cleanupChoice[key] = on
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			if role := candidateRole(cand); role != "" {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					clipped(c, displayTitle).FontSize(13)
					bg, fg := pal.InfoSoft, pal.InfoText
					label := locales.CleanupRoleDeps()
					if role == inventory.InstallRoleBuild {
						bg, fg, label = pal.WarningSoft, pal.WarningText, locales.CleanupRoleBuild()
					}
					ui.Text(c, label).FontSize(10).FontWeight(500).TextColor(fg).SingleLine().Shrink(0).Padding(1, 6).Radius(4).Background(bg)
				})
			} else if cand.Kind == cleanup.WSLDisk {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					clipped(c, displayTitle).FontSize(13)
					ui.Text(c, locales.CleanupWSLStopsBadge()).FontSize(10).FontWeight(500).TextColor(pal.WarningText).SingleLine().Shrink(0).Padding(1, 6).Radius(4).Background(pal.WarningSoft)
				})
			} else {
				clipped(c, displayTitle).FontSize(13)
			}
			caption := a.candidateCaption(cand)
			if grouped && cand.Kind == cleanup.ProjectInstalls {
				caption = a.groupedInstallCaption(cand)
			}
			if caption != "" {
				clipped(c, caption).FontSize(10.5).TextColor(pal.TextFaint)
			}
		})
		size := "—"
		if cand.Known {
			size = formatUsage(inventory.Usage{Bytes: cand.Frees(), Partial: cand.Usage.Partial})
		}
		ui.Column(c).Width(cleanupSizeW).AlignItems(ui.End).Gap(4).Shrink(0).Children(func() {
			ui.Text(c, size).Font(FontMono).FontSize(12).SingleLine()
			if cand.Known && cand.Frees() > 0 && maxBytes > 0 {
				const barW = float32(56)
				fill := max(3, float32(cand.Frees())/float32(maxBytes)*barW)
				ui.Box(c).Size(barW, 4).Radius(2).Clip().Background(pal.Muted).Children(func() {
					ui.Box(c).Size(fill, 4).Radius(2).Background(candidateBarColor(t, pal, cand))
				})
			}
		})
		if hasExclude || a.Shell != nil {
			ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
				if hasExclude {
					if cand.Kind == cleanup.ProjectInstalls && len(cand.Paths) > 0 {
						exclPath := cand.Paths[0]
						iconButton(c.Key("exclude"), "eye-off", locales.CleanupExcludeFolder()).OnClick(func() { a.excludeCleanupPath(exclPath) })
					} else {
						iconSpacer(c)
					}
				}
				if a.Shell != nil {
					switch len(cand.Paths) {
					case 0:
						iconSpacer(c)
					case 1:
						path := cand.Paths[0]
						iconButton(c, "folder-open", showInFolder()).OnClick(func() { a.Shell.ShowItemInFolder(path) })
					default:
						paths := cand.Paths
						rowMenu(c, iconButton(c, "folder-open", showInFolder()), func(m *ui.Menu) {
							limit := min(len(paths), 12)
							for _, p := range paths[:limit] {
								path := p
								if m.Item(tilde(path, a.Home)).Icon(menuIcon("folder-open")).Chosen() {
									a.Shell.ShowItemInFolder(path)
								}
							}
							if len(paths) > limit {
								m.Separator()
								parent := filepath.Dir(paths[0])
								if m.Item(locales.CleanupRevealMore(len(paths)-limit, tilde(parent, a.Home))).Icon(menuIcon("folder-open")).Chosen() {
									a.Shell.ShowItemInFolder(parent)
								}
							}
						})
					}
				}
			})
		}
	})
}

func (a *App) groupedInstallCaption(cand cleanup.Candidate) string {
	var parts []string
	for _, r := range cand.Reasons {
		switch r {
		case cleanup.Unchanged:
			parts = append(parts, locales.ReasonUnchanged(cand.Changed))
		case cleanup.Reinstalled:
			parts = append(parts, locales.ReasonReinstalled())
		}
	}
	return strings.Join(parts, " · ")
}

// candidateTitle says what a candidate is: "Bun cache", "Node.js 23.6.0 ·
// brew", "old-landing: node_modules".
func (a *App) candidateTitle(cand cleanup.Candidate) string {
	switch cand.Kind {
	case cleanup.Cache:
		switch cand.ID {
		case "pnpm-cache":
			return locales.CleanupPnpmMetadata()
		case "xcode-simulators":
			return locales.CleanupXcodeSimulators()
		case "xcode-device-support":
			return locales.CleanupXcodeDeviceSupport()
		case "xcode-archives":
			return locales.CleanupXcodeArchives()
		case "codex-runtimes":
			return locales.CleanupCodexRuntimes()
		case "codex-worktrees":
			return locales.CleanupCodexWorktrees()
		case "cursor-worktrees":
			return locales.CleanupCursorWorktrees()
		case "antigravity-recordings":
			return locales.CleanupAntigravityRecordings()
		case "jetbrains-logs":
			return locales.CleanupJetbrainsLogs()
		case "jetbrains-old":
			return locales.CleanupJetbrainsOld()
		}
		return locales.CleanupCache(cacheName(cand.ID))
	case cleanup.ExtraCopy:
		in := cand.Copies[0]
		return strings.TrimSpace(toolName(cand.ID)+" "+in.Version) + " · " + sourceName(in.Source)
	case cleanup.Leftover:
		return cand.ID
	case cleanup.UnneededPackage:
		return cand.ID + " · " + cand.Manager
	case cleanup.BuildCache:
		return locales.DockerImageBuildCache()
	case cleanup.UnusedImages:
		return locales.CleanupImages()
	case cleanup.StoppedContainers:
		return locales.CleanupContainers()
	case cleanup.ProjectInstalls:
		return filepath.Base(cand.Project) + ": " + cand.ID
	case cleanup.GitWorktree:
		return filepath.Base(cand.Project) + ": " + locales.WorktreeCleanupCandidate(cand.ID)
	case cleanup.Model:
		return cand.ID + " · " + cand.Manager
	case cleanup.OldExtensions:
		return locales.EditorsOldTitle(cand.ID)
	case cleanup.AgentHistory:
		return locales.CleanupHistoryTitle(agentTitle(cand.ID))
	case cleanup.WSLDisk:
		return locales.CleanupWSLTitle(cand.ID)
	}
	return cand.ID
}

// candidateCaption says why Hearth offers a candidate, or for a cache the
// command its tool clears it with.
func (a *App) candidateCaption(cand cleanup.Candidate) string {
	var parts []string
	switch cand.Kind {
	case cleanup.Cache:
		if argv := ops.CacheCommand(cand.ID); argv != nil {
			return ops.Command(argv)
		}
		if len(cand.Paths) > 0 {
			parts = append(parts, tilde(cand.Paths[0], a.Home))
			if len(cand.Paths) > 1 {
				parts = append(parts, locales.CleanupMorePaths(len(cand.Paths)-1))
			}
		}
	case cleanup.BuildCache:
		parts = append(parts, "docker builder prune")
	case cleanup.UnusedImages:
		parts = append(parts, locales.CleanupImageCount(cand.Count))
	case cleanup.StoppedContainers:
		parts = append(parts, locales.CleanupContainerCount(cand.Count))
	case cleanup.ProjectInstalls:
		parts = append(parts, tilde(cand.Project, a.Home))
		if !cand.Changed.IsZero() && !slices.Contains(cand.Reasons, cleanup.Unchanged) {
			parts = append(parts, locales.CleanupLastActive(cand.Changed))
		}
	case cleanup.GitWorktree:
		if len(cand.Paths) > 0 {
			parts = append(parts, tilde(cand.Paths[0], a.Home))
		}
		if cand.Role == "prunable" {
			parts = append(parts, locales.WorktreeCleanupPrunable())
		}
	case cleanup.OldExtensions:
		parts = append(parts, locales.EditorsFolders(cand.Count))
	case cleanup.AgentHistory:
		parts = append(parts, locales.UsageSessionCount(cand.Count), locales.CleanupHistoryOld(int(cleanup.HistoryAfter.Hours()/24)))
	case cleanup.Model:
		if !cand.Changed.IsZero() {
			parts = append(parts, locales.ModelsDownloaded(locales.AgoOn(cand.Changed)))
		}
	case cleanup.WSLDisk:
		if cand.Role == "sparse-on" {
			parts = append(parts, locales.WslSparseOn())
		} else {
			parts = append(parts, locales.WslSparseOff())
		}
		if len(cand.Paths) > 0 {
			parts = append(parts, tilde(cand.Paths[0], a.Home))
		}
	}
	for _, r := range cand.Reasons {
		switch r {
		case cleanup.NotDefault:
			parts = append(parts, locales.ReasonNotDefault())
		case cleanup.Shadowed:
			parts = append(parts, locales.ReasonShadowed(a.runsInstead(cand.ID)))
		case cleanup.NotOnPath:
			parts = append(parts, locales.ReasonNotOnPath())
		case cleanup.NoProject:
			parts = append(parts, locales.ReasonNoProject())
		case cleanup.NotSetUp:
			parts = append(parts, locales.ReasonNotSetUp(cand.ID), locales.CleanupVersions(len(cand.Paths), toolName(cand.Copies[0].Tool)))
		case cleanup.NothingNeeds:
			parts = append(parts, locales.PkgNotNeeded())
		case cleanup.Rebuilt:
			parts = append(parts, locales.ReasonRebuilt())
		case cleanup.Pulled:
			parts = append(parts, locales.ReasonPulled())
		case cleanup.Stopped:
			parts = append(parts, locales.ReasonStopped())
		case cleanup.Unchanged:
			parts = append(parts, locales.ReasonUnchanged(cand.Changed))
		case cleanup.Reinstalled:
			parts = append(parts, locales.ReasonReinstalled())
		case cleanup.NoAgent:
			parts = append(parts, locales.ReasonNoAgent())
		case cleanup.Downloaded:
			parts = append(parts, locales.ReasonDownloaded())
		case cleanup.Superseded:
			parts = append(parts, locales.ReasonSuperseded())
		case cleanup.Forgotten:
			parts = append(parts, locales.ReasonForgotten())
		case cleanup.AbandonedWorktrees:
			parts = append(parts, locales.ReasonAbandonedWorktrees())
		case cleanup.ManualArchive:
			parts = append(parts, locales.ReasonManualArchive())
		case cleanup.OptInCache:
			parts = append(parts, locales.ReasonOptInCache())
		case cleanup.WSLCompact:
			parts = append(parts, locales.CleanupReasonWSLCompact())
		}
	}
	return strings.Join(parts, " · ")
}

// runsInstead names the source of the tool's copy the terminal runs, as
// "fnm".
func (a *App) runsInstead(tool string) string {
	ts, _ := a.Snapshot.Tool(tool)
	if i := inventory.TerminalCopy(ts.Installations); i >= 0 {
		return sourceName(ts.Installations[i].Source)
	}
	return "PATH"
}

// toolName is a tool's name as the sidebar says it: "Node.js".
func toolName(id string) string {
	for _, l := range languages {
		if l.id == id {
			return l.title()
		}
	}
	return toolTitle(id)
}

func cacheName(id string) string {
	switch id {
	case "go-mod":
		return locales.CleanupGoModules()
	case "go-build":
		return locales.CleanupGoBuild()
	}
	if name, ok := caches[id]; ok {
		return name
	}
	return id
}

func cleanupGroupTitle(g cleanup.Group) string {
	switch g {
	case cleanup.Caches:
		return locales.CleanupGroupCaches()
	case cleanup.Copies:
		return locales.CleanupGroupCopies()
	case cleanup.Docker:
		return "Docker"
	case cleanup.Models:
		return locales.CleanupGroupModels()
	case cleanup.History:
		return locales.CleanupGroupHistory()
	case cleanup.WSL:
		return locales.CleanupGroupWSL()
	}
	return locales.CleanupGroupProjects()
}

// formatBytes is formatUsage of a whole count.
func formatBytes(n int64) string { return formatUsage(inventory.Usage{Bytes: n}) }

// ago says how long ago t was: "just now", "5 min ago", or the date.
func ago(c *ui.Context, t time.Time) string {
	since := c.Now().Sub(t)
	switch {
	case since < time.Minute:
		c.After(time.Minute - since)
		return locales.AgoJustNow()
	case since < time.Hour:
		c.After(time.Minute - since%time.Minute)
		return locales.AgoMinutes(int(since / time.Minute))
	case since < 24*time.Hour:
		c.After(time.Hour - since%time.Hour)
		return locales.AgoHours(int(since / time.Hour))
	}
	return locales.AgoOn(t)
}

// cleanupEnd is the Cleanup item's end in the sidebar: what can be freed.
func (a *App) cleanupEnd(c *ui.Context) func() {
	if a.Sizes == nil {
		return nil
	}
	cands := a.candidates(c)
	if freeable(cands) == 0 {
		return nil
	}
	return func() {
		ui.Text(c, cleanupAmount(cands)).Font(FontMono).FontSize(11).TextColor(Colors(c.Theme()).TextFaint).SingleLine()
	}
}
