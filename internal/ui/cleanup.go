package ui

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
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
func (a *App) candidates() []cleanup.Candidate {
	now := a.now()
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
	a.Notify()
}

func (a *App) restoreCleanupExcludedPath(path string) {
	a.CleanupExclude = slices.DeleteFunc(slices.Clone(a.CleanupExclude), func(v string) bool {
		return v == path
	})
	if len(a.CleanupExclude) == 0 {
		a.cleanupExcludedOpen = false
	}
	a.savePreferences()
	a.Notify()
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

type cleanupTabCounts struct {
	all, caches, copies, docker, projects, models, history, wsl int
}

type cleanupAgeCounts struct {
	hasCands       bool
	d30, d90, d180 int
}

type cleanupViewMode int

const (
	cleanupModeWaiting cleanupViewMode = iota
	cleanupModeEmpty
	cleanupModeList
)

type cleanupProjectItem struct {
	key      string
	isHeader bool
	bucket   cleanupProjectBucket
	cand     cleanup.Candidate
}

var (
	cleanupProtectedBg     = s.LightDark(s.Hex("#F6F9FE"), darkPalette.InfoSoft)
	cleanupProtectedBorder = s.LightDark(s.Hex("#D7E3F8"), darkPalette.Info.Alpha(0.35))
	cleanupProtectedTileBg = s.LightDark(lightPalette.InfoSoft, darkPalette.Info.Alpha(0.18))
)

func (a *App) cleanupView(p page) {
	tabSig := boundSignal(func() int {
		a.readGeneral()
		return a.cleanupTab
	}, func(v int) {
		a.cleanupTab = v
		a.Notify()
	})
	ageSig := boundSignal(func() int {
		a.readGeneral()
		return a.cleanupAge
	}, func(v int) {
		a.cleanupAge = v
		a.Notify()
	})
	sortSig := boundSignal(func() int {
		a.readGeneral()
		return a.cleanupSort
	}, func(v int) {
		a.cleanupSort = v
		a.Notify()
	})
	filterSig := boundSignal(func() string {
		a.readGeneral()
		return a.cleanupFilter
	}, func(v string) {
		a.cleanupFilter = v
		a.Notify()
	})
	isNarrow := narrowReader()

	hasExcludeMemo := ui.NewMemo(func() bool {
		a.readSnap()
		a.readGeneral()
		visibleGroups, _ := a.visibleCleanupGroups(a.candidates(), windowNow())
		for _, g := range visibleGroups {
			if g.group == cleanup.Projects {
				return true
			}
			for _, cand := range g.rows {
				if cand.Kind == cleanup.ProjectInstalls && len(cand.Paths) > 0 {
					return true
				}
			}
		}
		return false
	})

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{
			before: func() {
				headerFreshness(
					func() bool { a.readGeneral(); return a.Counting },
					func() string {
						a.readSnap()
						a.readGeneral()
						if a.Counting {
							return locales.CleanupCounting()
						}
						if a.Sizes != nil && !a.Sizes.Taken.IsZero() {
							return locales.CleanupCounted() + " " + ago(a.Sizes.Taken)
						}
						return ""
					},
				)
			},
			after: func() {
				a.recountSizesButton()
				a.cleanupButton()
			},
			help: func() {
				cands := a.candidates()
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
				helpSection(locales.CleanupAtOnce(), atOnceAside, true, func() {
					size := "—"
					if a.Sizes != nil {
						size = cleanupAmount(restorable)
					}
					helpRow(locales.CleanupAtOnceRow(), locales.CleanupAtOnceCaption(size), true)
					if len(staleProjects) > 0 {
						helpRow(locales.CleanupAtOnceProjectsRow(), locales.CleanupAtOnceProjectsCaption(cleanupAmount(staleProjects)), false)
					}
				})
				helpSection(locales.CleanupYourChoice(), "", false, func() {
					helpRow(locales.CleanupCopiesRow(), locales.CleanupCopiesCaption(), true)
					helpRow(locales.CleanupDockerRow(), locales.CleanupDockerCaption(), false)
					helpRow(locales.CleanupGroupProjects(), locales.CleanupProjectsCaption(), false)
					helpRow(locales.CleanupModelsRow(), locales.CleanupModelsCaption(), false)
					helpRow(locales.CleanupHistoryRow(), locales.ReasonForgotten(), false)
				})
				helpSection(locales.CleanupNotOffered(), "", false, func() {
					helpRow(locales.CleanupVolumes(), locales.CleanupVolumesCaption(), true)
					helpRow(locales.CleanupSystem(), locales.CleanupSystemCaption(), false)
					helpRow(locales.CleanupProjectVersions(), locales.CleanupProjectVersionsCaption(), false)
				})
			},
		})
		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Gap(14), s.Padding(20, 28, 20, 28)).Children(func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.readGeneral()
				cands := a.candidates()
				if a.Sizes != nil && freeable(cands) > 0 {
					ui.Box().Style(s.NoShrink(true)).Children(func() {
						a.cleanupBreakdownBar(cands)
					})
				}
			})
			ui.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true), s.Wrap(isNarrow)).Children(func() {
				tabCounts := ui.NewMemo(func() cleanupTabCounts {
					a.readSnap()
					a.readGeneral()
					cands := a.candidates()
					var tc cleanupTabCounts
					tc.all = len(cands)
					for _, cand := range cands {
						switch cand.Kind.Group() {
						case cleanup.Caches:
							tc.caches++
						case cleanup.Copies:
							tc.copies++
						case cleanup.Docker:
							tc.docker++
						case cleanup.Projects:
							tc.projects++
						case cleanup.Models:
							tc.models++
						case cleanup.History:
							tc.history++
						case cleanup.WSL:
							tc.wsl++
						}
					}
					return tc
				})
				ui.Watch(tabCounts.Get, func(tc, _ cleanupTabCounts) {
					if tc.wsl == 0 && a.cleanupTab == len(cleanupGroups) {
						a.cleanupTab = 0
						tabSig.Set(0)
					}
				})
				ui.DynamicOn(tabCounts.Get, func(tc cleanupTabCounts) {
					tabs := []segment{
						{locales.TabAll(), strconv.Itoa(tc.all)},
						{locales.CleanupCaches(), strconv.Itoa(tc.caches)},
						{locales.CleanupCopies(), strconv.Itoa(tc.copies)},
						{"Docker", strconv.Itoa(tc.docker)},
						{locales.ProjectsTitle(), strconv.Itoa(tc.projects)},
						{locales.CleanupModels(), strconv.Itoa(tc.models)},
						{locales.CleanupGroupHistory(), strconv.Itoa(tc.history)},
					}
					if tc.wsl > 0 {
						tabs = append(tabs, segment{locales.CleanupGroupWSL(), strconv.Itoa(tc.wsl)})
					}
					segments("cleanup-tabs", tabSig, tabs)
				})
				ui.Box().Style(s.Grow(1), s.Height(1))
				ui.SearchField(filterSig).Placeholder(locales.CleanupFilter()).Key("cleanup-filter").Ref(&a.filterField).Style(s.Height(controlHeight), s.Width(200))
			})
			showFilters := ui.NewMemo(func() bool {
				a.readSnap()
				a.readGeneral()
				return a.Sizes != nil && (len(a.candidates()) > 0 || len(a.CleanupExclude) > 0)
			})
			hasCands := ui.NewMemo(func() bool {
				a.readSnap()
				a.readGeneral()
				return len(a.candidates()) > 0
			})
			hasExcluded := ui.NewMemo(func() bool {
				a.readGeneral()
				return len(a.CleanupExclude) > 0
			})
			ui.Show(showFilters.Get, func() {
				ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true), s.NoShrink(true)).Children(func() {
					ui.DynamicOn(func() cleanupAgeCounts {
						a.readSnap()
						a.readGeneral()
						cands := a.candidates()
						now := windowNow()
						ac := cleanupAgeCounts{hasCands: len(cands) > 0}
						for _, cand := range cands {
							if cand.Changed.IsZero() {
								continue
							}
							age := now.Sub(cand.Changed)
							if age >= 30*24*time.Hour {
								ac.d30++
							}
							if age >= 90*24*time.Hour {
								ac.d90++
							}
							if age >= 180*24*time.Hour {
								ac.d180++
							}
						}
						return ac
					}, func(ac cleanupAgeCounts) {
						if !ac.hasCands {
							return
						}
						segments("cleanup-age", ageSig, []segment{
							{locales.CleanupAgeAll(), ""},
							{locales.CleanupAge30(), strconv.Itoa(ac.d30)},
							{locales.CleanupAge90(), strconv.Itoa(ac.d90)},
							{locales.CleanupAge180(), strconv.Itoa(ac.d180)},
						})
					})
					ui.Show(hasExcluded.Get, func() {
						a.cleanupExcludedChip()
					})
					ui.Show(hasCands.Get, func() {
						ui.Box().Style(s.Grow(1), s.Height(1))
						segments("cleanup-sort", sortSig, []segment{
							{locales.CleanupSortLargest(), ""},
							{locales.CleanupSortOldest(), ""},
						})
					})
				})
			})
			ui.Show(func() bool {
				a.readGeneral()
				return cleanupHasProtectedFolders && !a.IncludeProtectedFolders
			}, func() {
				ui.Box().Style(s.NoShrink(true)).Children(func() {
					a.cleanupProtectedBanner()
				})
			})
			ui.DynamicOn(func() string {
				a.readSnap()
				a.readGeneral()
				if a.Sizes != nil {
					return a.Sizes.DockerErr
				}
				return ""
			}, func(dockerErr string) {
				if dockerErr != "" {
					ui.Box().Style(s.NoShrink(true)).Children(func() {
						warningRow(locales.CleanupDockerErr(dockerErr))
					})
				}
			})
			ui.DynamicOn(func() cleanupViewMode {
				a.readSnap()
				a.readGeneral()
				cands := a.candidates()
				switch {
				case a.Snapshot == nil || a.Sizes == nil || a.Counting && len(cands) == 0:
					return cleanupModeWaiting
				case len(cands) == 0:
					return cleanupModeEmpty
				default:
					return cleanupModeList
				}
			}, func(mode cleanupViewMode) {
				switch mode {
				case cleanupModeWaiting:
					toolNote(locales.CleanupWaiting())
					return
				case cleanupModeEmpty:
					toolNote(locales.CleanupEmpty())
					return
				}
				a.canvasScroll("cleanup-list-scroll", func() {
					ui.Column().Style(s.Gap(12)).Children(func() {
						ui.For(func() []cleanup.Group {
							a.readSnap()
							a.readGeneral()
							visibleGroups, _ := a.visibleCleanupGroups(a.candidates(), windowNow())
							out := make([]cleanup.Group, len(visibleGroups))
							for i, g := range visibleGroups {
								out[i] = g.group
							}
							return out
						}, func(g cleanup.Group) cleanup.Group { return g }, func(g cleanup.Group) {
							title := cleanupGroupTitle(g)
							getGroupRows := func() []cleanup.Candidate {
								a.readSnap()
								a.readGeneral()
								visibleGroups, _ := a.visibleCleanupGroups(a.candidates(), windowNow())
								for _, vg := range visibleGroups {
									if vg.group == g {
										return vg.rows
									}
								}
								return nil
							}
							getMaxBytes := func() int64 {
								a.readSnap()
								a.readGeneral()
								_, visibleCands := a.visibleCleanupGroups(a.candidates(), windowNow())
								return maxCandidateFrees(visibleCands)
							}
							titledCheckGroupIsland(title, func() {
								a.groupCheckbox(title, getGroupRows)
							}, title, func() {
								ui.Text(func() string {
									return cleanupAmount(getGroupRows())
								}).Style(s.Width(cleanupSizeW), s.NoShrink(true), s.TextAlign(s.End), s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true)).ContentTransition(numericTransition)
								ui.Show(func() bool { return hasExcludeMemo.Get() || a.Shell != nil }, func() {
									ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
										ui.Show(hasExcludeMemo.Get, func() {
											iconSpacer()
										})
										if a.Shell != nil {
											iconSpacer()
										}
									})
								})
							}, func() {
								if g == cleanup.WSL {
									ui.Row().Key("cleanup-wsl-warn").Style(s.Gap(10), s.Padding(10, 16), s.Align(s.Start), s.Background(pal.WarningSoft), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
										ui.Icon(Icon("triangle-alert")).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(pal.WarningText), s.Padding(2, 0, 0, 0))
										ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
											ui.Text(locales.CleanupWSLWarningTitle()).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(pal.WarningText))
											ui.Text(locales.CleanupWSLWarningText()).Style(s.FontSize(11), s.TextColor(pal.WarningText))
										})
									})
								}
								if g == cleanup.Projects {
									ui.For(func() []cleanupProjectItem {
										rows := getGroupRows()
										buckets := groupProjectCandidates(rows, a.cleanupSort == 1)
										var items []cleanupProjectItem
										for _, bucket := range buckets {
											items = append(items, cleanupProjectItem{
												key:      "proj:" + bucket.project,
												isHeader: true,
												bucket:   bucket,
											})
											if a.cleanupProjectExpanded(bucket) {
												for _, cand := range bucket.rows {
													items = append(items, cleanupProjectItem{
														key:  candidateKey(cand),
														cand: cand,
													})
												}
											}
										}
										return items
									}, func(it cleanupProjectItem) string { return it.key }, func(it cleanupProjectItem) {
										if it.isHeader {
											proj := it.bucket.project
											getBucket := func() cleanupProjectBucket {
												rows := getGroupRows()
												for _, b := range groupProjectCandidates(rows, a.cleanupSort == 1) {
													if b.project == proj {
														return b
													}
												}
												return it.bucket
											}
											a.projectGroupHeader(it.bucket, getBucket, hasExcludeMemo.Get)
											return
										}
										candKey := it.key
										getCand := func() (cleanup.Candidate, int64) {
											for _, c := range getGroupRows() {
												if candidateKey(c) == candKey {
													return c, getMaxBytes()
												}
											}
											return it.cand, getMaxBytes()
										}
										a.candidateRow(it.cand, getCand, true, hasExcludeMemo.Get)
									})
									return
								}
								ui.For(getGroupRows, candidateKey, func(cand cleanup.Candidate) {
									candKey := candidateKey(cand)
									getCand := func() (cleanup.Candidate, int64) {
										for _, c := range getGroupRows() {
											if candidateKey(c) == candKey {
												return c, getMaxBytes()
											}
										}
										return cand, getMaxBytes()
									}
									a.candidateRow(cand, getCand, false, hasExcludeMemo.Get)
								})
							})
						})
						ui.Show(func() bool {
							a.readSnap()
							a.readGeneral()
							_, visibleCands := a.visibleCleanupGroups(a.candidates(), windowNow())
							return len(visibleCands) == 0
						}, func() {
							groupIsland("cleanup-none", func() {
								cardNote(locales.CleanupNone())
							})
						})
					})
				})
				ui.Box().Style(s.NoShrink(true)).Children(func() {
					toolNote(locales.CleanupReadOnly())
				})
			})
		})
	})
}

// cleanupExcludedChip renders a compact chip showing how many paths are
// excluded from Cleanup scanning and opens a popover to restore them or jump
// to Settings.
func (a *App) cleanupExcludedChip() {
	openSig := boundSignal(func() bool {
		a.readGeneral()
		return a.cleanupExcludedOpen
	}, func(v bool) {
		a.cleanupExcludedOpen = v
		a.Notify()
	})
	label := func() string {
		a.readGeneral()
		return locales.CleanupExcludedChip(len(a.CleanupExclude))
	}
	chipBtn := ui.ButtonBase().Key("cleanup-excluded-chip").Style(
		s.Direction(s.Horizontal), s.Gap(6), s.Padding(5, 10), s.Radius(8), s.Align(s.Center),
		s.BorderWidth(1), s.BorderColor(pal.ControlBorder),
		s.Background(func() s.Color {
			if openSig.Get() {
				return pal.Subtle
			}
			return s.Palette.Background
		}),
		s.Hover(s.Background(pal.Subtle)),
	).Label(label).OnClick(func() {
		openSig.Set(!openSig.Peek())
	})
	chipBtn.Children(func() {
		ui.Icon(Icon("eye-off")).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.SingleLine(true))
		ui.Icon(Icon("chevron-down")).Style(s.Width(12), s.Height(12), s.TextColor(pal.TextFaint), s.NoShrink(true))
	})
	styledPopover(chipBtn, openSig, func() {
		ui.Column().Style(s.Width(320), s.Gap(8)).Children(func() {
			ui.Text(locales.CleanupExcludedTitle()).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(s.Palette.Text))
			ui.For(func() []string {
				a.readGeneral()
				return slices.Clone(a.CleanupExclude)
			}, func(entry string) string { return entry }, func(entry string) {
				ui.Row().Key("excl:"+entry).Style(s.Gap(8), s.Align(s.Center), s.Padding(4, 0), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
					clipped(tilde(entry, a.Home)).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0))
					ui.Button(locales.CleanupExcludedRestore()).Key("restore").Style(s.Height(24)).OnClick(func() {
						a.restoreCleanupExcludedPath(entry)
					})
				})
			})
			ui.Row().Style(s.Justify(s.End), s.Padding(2, 0, 0, 0)).Children(func() {
				ui.Button(locales.CleanupExcludedSettings()).Key("cleanup-excluded-settings").Style(s.Height(26)).OnClick(func() {
					openSig.Set(false)
					a.router.Push(settings.path)
				})
			})
		})
	})
}

// cleanupProtectedBanner invites the user on macOS to opt in to scanning
// Desktop, Documents, and Downloads without triggering TCC prompts at startup.
func (a *App) cleanupProtectedBanner() {
	ui.Row().Key("cleanup-protected-banner").Style(s.Radius(10), s.Background(cleanupProtectedBg), s.BorderWidth(1), s.BorderColor(cleanupProtectedBorder), s.Padding(10, 12), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(28), s.Height(28), s.Radius(8), s.Background(cleanupProtectedTileBg), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			ui.Icon(Icon("shield")).Style(s.Width(15), s.Height(15), s.TextColor(pal.Info))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(locales.CleanupProtectedTitle()).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(s.Palette.Text))
			ui.Text(locales.CleanupProtectedHint()).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		})
		ui.Button(locales.CleanupProtectedAction()).Key("cleanup-scan-protected").Style(s.Height(controlHeight), s.NoShrink(true)).OnClick(func() {
			a.IncludeProtectedFolders = true
			a.savePreferences()
			a.Notify()
		})
	})
}

// cleanupBreakdownBar renders a stacked horizontal breakdown of reclaimable
// disk space across Caches, Dependencies, Build artifacts, Docker, and Other.
func (a *App) cleanupBreakdownBar(cands []cleanup.Candidate) {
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
		color s.Color
	}
	all := []segmentBar{
		{"caches", locales.CleanupCaches(), cachesBytes, Accent},
		{"deps", locales.CleanupRoleDeps(), depsBytes, pal.Info},
		{"build", locales.CleanupRoleBuild(), buildBytes, s.Palette.Warning},
		{"docker", "Docker", dockerBytes, s.Palette.Success},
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
	ui.Column().Key("cleanup-breakdown").Style(s.Gap(8), s.Padding(10, 14), s.Radius(10), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
		ui.Row().Style(s.Gap(2), s.Height(8), s.Radius(4), s.Overflow(s.Clip), s.Background(pal.Muted)).Children(func() {
			for _, seg := range active {
				ui.Box().Key(seg.key).Style(s.Height(8), s.Grow(float32(seg.bytes)), s.MinWidth(6), s.Background(seg.color))
			}
		})
		ui.Row().Style(s.Gap(14), s.Wrap(true), s.Align(s.Center)).Children(func() {
			for _, seg := range active {
				ui.Row().Key("legend-"+seg.key).Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(7), s.Height(7), s.Radius(3.5), s.Background(seg.color), s.NoShrink(true))
					ui.Text(seg.label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					ui.Text(formatBytes(seg.bytes)).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true)).ContentTransition(numericTransition)
				})
			}
		})
	})
}

// cleanupProjectExpanded reports whether a project bucket in Cleanup shows its
// child dependency/build rows: matches during search always expand, explicit
// user toggles win, and otherwise all projects start collapsed for scannability.
func (a *App) cleanupProjectExpanded(bucket cleanupProjectBucket) bool {
	if strings.TrimSpace(a.cleanupFilter) != "" {
		return true
	}
	if a.cleanupProjectOpen != nil {
		if open, ok := a.cleanupProjectOpen[bucket.project]; ok {
			return open
		}
	}
	return false
}

func (a *App) toggleCleanupProject(project string, open bool) {
	if a.cleanupProjectOpen == nil {
		a.cleanupProjectOpen = map[string]bool{}
	}
	a.cleanupProjectOpen[project] = !open
	a.Notify()
}

const (
	cleanupSizeW     = float32(78)
	cleanupCheckSize = float32(16)
)

// projectGroupHeader renders a collapsible project sub-header in Cleanup.
func (a *App) projectGroupHeader(initBucket cleanupProjectBucket, getBucket func() cleanupProjectBucket, hasExclude func() bool) {
	proj := initBucket.project
	name := filepath.Base(proj)
	isOpen := func() bool {
		a.readGeneral()
		return a.cleanupProjectExpanded(getBucket())
	}
	ui.Row().Key("proj-"+proj).Style(rowMotion, s.Gap(12), s.Padding(6, 16), s.MinHeight(40), s.Align(s.Center), s.Background(s.Palette.Background), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		a.groupCheckbox(name, func() []cleanup.Candidate { return getBucket().rows })
		ui.ButtonBase().Key("toggle").Style(s.Direction(s.Horizontal), s.Grow(1), s.MinWidth(0), s.Gap(8), s.Justify(s.Start), s.Align(s.Center)).Label(name).OnClick(func() {
			a.toggleCleanupProject(proj, a.cleanupProjectExpanded(getBucket()))
		}).Children(func() {
			ui.Box().Style(s.Width(cleanupCheckSize), s.Height(cleanupCheckSize), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
				ui.Show(isOpen, func() {
					ui.Icon(Icon("chevron-down")).Style(s.Width(13), s.Height(13), s.TextColor(pal.TextFaint))
				}, func() {
					ui.Icon(Icon("chevron-right")).Style(s.Width(13), s.Height(13), s.TextColor(pal.TextFaint))
				})
			})
			ui.Icon(Icon("folder-git-2")).Style(s.Width(15), s.Height(15), s.TextColor(pal.TextFaint), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					clipped(name).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(s.Palette.Text))
					ui.Show(func() bool { return len(getBucket().rows) > 1 }, func() {
						ui.Text(func() string {
							return locales.EditorsFolders(len(getBucket().rows))
						}).Style(s.FontSize(10), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true), s.Padding(1, 6), s.Radius(4), s.Background(pal.Muted))
					})
				})
				clipped(func() string {
					b := getBucket()
					caption := tilde(b.project, a.Home)
					if !b.changed.IsZero() {
						caption += " · " + locales.CleanupLastActive(b.changed)
					}
					return caption
				}).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint))
			})
		})
		ui.Text(func() string {
			return cleanupAmount(getBucket().rows)
		}).Style(s.Width(cleanupSizeW), s.NoShrink(true), s.TextAlign(s.End), s.Font(FontMono), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).ContentTransition(numericTransition)
		ui.Show(func() bool { return hasExclude() || a.Shell != nil }, func() {
			ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Show(hasExclude, func() {
					iconButton("eye-off", locales.CleanupExcludeFolder()).OnClick(func() { a.excludeCleanupPath(proj) })
				})
				if a.Shell != nil {
					iconButton("folder-open", showInFolder()).OnClick(func() { a.Shell.ShowItemInFolder(proj) })
				}
			})
		})
	})
}

// recountSizesButton triggers a fresh disk-usage count right now.
func (a *App) recountSizesButton() {
	headerRefreshButton("cleanup-recount", locales.CleanupRecount(),
		func() bool { a.readGeneral(); return a.Counting },
		func() bool { a.readSnap(); a.readGeneral(); return a.RecountSizes == nil || a.Snapshot == nil },
		func() {
			if a.RecountSizes != nil {
				a.RecountSizes()
			}
		},
	)
}

// cleanupButton is the header's button that proposes removing the
// selected candidates the plan removes; nothing when there are none.
func (a *App) cleanupButton() {
	hasSelected := ui.NewMemo(func() bool {
		a.readSnap()
		a.readGeneral()
		if a.BuildPlan == nil || a.Sizes == nil {
			return false
		}
		_, visibleCands := a.visibleCleanupGroups(a.candidates(), windowNow())
		for _, cand := range visibleCands {
			if a.chosen(cand) && ops.Cleans(cand, a.Snapshot) {
				return true
			}
		}
		return false
	})
	ui.Show(hasSelected.Get, func() {
		ui.PrimaryButton(func() string {
			a.readSnap()
			a.readGeneral()
			_, visibleCands := a.visibleCleanupGroups(a.candidates(), windowNow())
			var cands []cleanup.Candidate
			for _, cand := range visibleCands {
				if a.chosen(cand) && ops.Cleans(cand, a.Snapshot) {
					cands = append(cands, cand)
				}
			}
			return locales.CleanupRemoveSelected(cleanupAmount(cands))
		}).Key("cleanup-run").
			Style(s.Height(controlHeight)).
			ContentTransition(numericTransition).
			Disabled(func() bool { a.readGeneral(); return a.Counting }).
			OnClick(func() {
				_, visibleCands := a.visibleCleanupGroups(a.candidates(), windowNow())
				var cands []cleanup.Candidate
				var titles []string
				for _, cand := range visibleCands {
					if a.chosen(cand) && ops.Cleans(cand, a.Snapshot) {
						cands, titles = append(cands, cand), append(titles, a.candidateTitle(cand))
					}
				}
				if len(cands) == 0 {
					return
				}
				target, snap, count := a.dockerTarget(), a.Snapshot, a.CountDocker
				a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
					var docker ops.CountDocker
					if count != nil {
						docker = func(ctx context.Context) ([]inventory.DockerUsage, error) { return count(ctx, env, snap) }
					}
					return ops.CleanupPlan(cands, titles, snap, env, target, docker)
				}, a.proposeOrSay)
			})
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
func (a *App) groupCheckbox(title string, getRows func() []cleanup.Candidate) {
	compute := func() (ui.CheckState, []string) {
		rows := getRows()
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
		return all, keys
	}
	state := ui.NewSignal(ui.Untrack(func() ui.CheckState {
		st, _ := compute()
		return st
	}))
	ui.Watch(func() ui.CheckState {
		a.readSnap()
		a.readGeneral()
		st, _ := compute()
		return st
	}, func(st, _ ui.CheckState) {
		if state.Peek() != st {
			state.Set(st)
		}
	})
	ui.CheckboxState(state, "").Key("all").Label(locales.CleanupSelectGroup(title)).
		Disabled(func() bool {
			a.readSnap()
			a.readGeneral()
			_, keys := compute()
			return len(keys) == 0
		}).
		OnChange(func() {
			_, keys := compute()
			if a.cleanupChoice == nil {
				a.cleanupChoice = map[string]bool{}
			}
			want := state.Peek() == ui.CheckOn
			for _, key := range keys {
				a.cleanupChoice[key] = want
			}
			a.Notify()
		})
}

func candidateBarColor(cand cleanup.Candidate) s.Color {
	switch cand.Kind.Group() {
	case cleanup.Caches:
		return Accent
	case cleanup.Docker:
		return s.Palette.Success
	case cleanup.WSL:
		return pal.AccentInk
	case cleanup.Projects:
		if candidateRole(cand) == inventory.InstallRoleBuild {
			return s.Palette.Warning
		}
		return pal.Info
	}
	return pal.TextFaint
}

// candidateRow is a candidate in the table: its check box, what it is and
// why Hearth offers it, and the space it frees with a relative bar.
func (a *App) candidateRow(initCand cleanup.Candidate, getCand func() (cleanup.Candidate, int64), grouped bool, hasExclude func() bool) {
	key := candidateKey(initCand)
	leftPad := float32(16)
	if grouped {
		leftPad = 16 + cleanupCheckSize + 12
	}
	title := a.candidateTitle(initCand)
	displayTitle := title
	if grouped && initCand.Kind == cleanup.ProjectInstalls {
		displayTitle = initCand.ID
	}
	onSig := ui.NewSignal(a.chosen(initCand))
	ui.Watch(func() bool {
		a.readSnap()
		a.readGeneral()
		c, _ := getCand()
		return a.chosen(c)
	}, func(v, _ bool) {
		if onSig.Peek() != v {
			onSig.Set(v)
		}
	})
	ui.Row().Key(key).Style(rowMotion, s.Gap(12), s.Padding(6, 16, 6, leftPad), s.MinHeight(44), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Checkbox(onSig, "").Key("check").Label(title).
			Disabled(func() bool {
				a.readSnap()
				c, _ := getCand()
				return !ops.Cleans(c, a.Snapshot)
			}).
			OnChange(func() {
				if a.cleanupChoice == nil {
					a.cleanupChoice = map[string]bool{}
				}
				a.cleanupChoice[key] = onSig.Peek()
				a.Notify()
			})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			if role := candidateRole(initCand); role != "" {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					clipped(displayTitle).Style(s.FontSize(13))
					bg, fg := pal.InfoSoft, pal.InfoText
					label := locales.CleanupRoleDeps()
					if role == inventory.InstallRoleBuild {
						bg, fg, label = pal.WarningSoft, pal.WarningText, locales.CleanupRoleBuild()
					}
					ui.Text(label).Style(s.FontSize(10), s.FontWeight(500), s.TextColor(fg), s.SingleLine(true), s.NoShrink(true), s.Padding(1, 6), s.Radius(4), s.Background(bg))
				})
			} else if initCand.Kind == cleanup.WSLDisk {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					clipped(displayTitle).Style(s.FontSize(13))
					ui.Text(locales.CleanupWSLStopsBadge()).Style(s.FontSize(10), s.FontWeight(500), s.TextColor(pal.WarningText), s.SingleLine(true), s.NoShrink(true), s.Padding(1, 6), s.Radius(4), s.Background(pal.WarningSoft))
				})
			} else {
				clipped(displayTitle).Style(s.FontSize(13))
			}
			caption := a.candidateCaption(initCand)
			if grouped && initCand.Kind == cleanup.ProjectInstalls {
				caption = a.groupedInstallCaption(initCand)
			}
			if caption != "" {
				clipped(caption).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint))
			}
		})
		ui.Column().Style(s.Width(cleanupSizeW), s.Align(s.End), s.Gap(4), s.NoShrink(true)).Children(func() {
			ui.Text(func() string {
				c, _ := getCand()
				if !c.Known {
					return "—"
				}
				return formatUsage(inventory.Usage{Bytes: c.Frees(), Partial: c.Usage.Partial})
			}).Style(s.Font(FontMono), s.FontSize(12), s.SingleLine(true)).ContentTransition(numericTransition)
			ui.Show(func() bool {
				c, maxB := getCand()
				return c.Known && c.Frees() > 0 && maxB > 0
			}, func() {
				const barW = float32(56)
				ui.Box().Style(s.Width(barW), s.Height(4), s.Radius(2), s.Overflow(s.Clip), s.Background(pal.Muted)).Children(func() {
					ui.Box().Style(
						barMotion,
						s.Width(func() float32 {
							c, maxB := getCand()
							if maxB <= 0 {
								return 3
							}
							return max(3, float32(c.Frees())/float32(maxB)*barW)
						}),
						s.Height(4), s.Radius(2),
						s.Background(candidateBarColor(initCand)),
					)
				})
			})
		})
		ui.Show(func() bool { return hasExclude() || a.Shell != nil }, func() {
			ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Show(hasExclude, func() {
					if initCand.Kind == cleanup.ProjectInstalls && len(initCand.Paths) > 0 {
						exclPath := initCand.Paths[0]
						iconButton("eye-off", locales.CleanupExcludeFolder()).OnClick(func() { a.excludeCleanupPath(exclPath) })
					} else {
						iconSpacer()
					}
				})
				if a.Shell != nil {
					switch len(initCand.Paths) {
					case 0:
						iconSpacer()
					case 1:
						path := initCand.Paths[0]
						iconButton("folder-open", showInFolder()).OnClick(func() { a.Shell.ShowItemInFolder(path) })
					default:
						paths := initCand.Paths
						rowMenu(iconButton("folder-open", showInFolder()), func(m *ui.Menu) {
							limit := min(len(paths), 12)
							for _, p := range paths[:limit] {
								path := p
								m.Item(tilde(path, a.Home)).Icon(menuIcon("folder-open")).OnClick(func() {
									a.Shell.ShowItemInFolder(path)
								})
							}
							if len(paths) > limit {
								m.Separator()
								parent := filepath.Dir(paths[0])
								m.Item(locales.CleanupRevealMore(len(paths)-limit, tilde(parent, a.Home))).Icon(menuIcon("folder-open")).OnClick(func() {
									a.Shell.ShowItemInFolder(parent)
								})
							}
						})
					}
				}
			})
		})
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
func ago(t time.Time) string {
	since := windowNow().Sub(t)
	switch {
	case since < time.Minute:
		return locales.AgoJustNow()
	case since < time.Hour:
		return locales.AgoMinutes(int(since / time.Minute))
	case since < 24*time.Hour:
		return locales.AgoHours(int(since / time.Hour))
	}
	return locales.AgoOn(t)
}
