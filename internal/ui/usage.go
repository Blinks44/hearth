package ui

import (
	"cmp"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/cleanup"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/locales"
)

// usagePage is "Usage": the tokens the AI agents' sessions used and what
// they would cost at the API's prices.
const usagePage = "/ai/usage"

// usageProjectOutside is the filter sentinel for sessions outside known projects.
const usageProjectOutside = "__outside__"

// usagePeriods are the Usage page's periods, in days, a tab each; 0 is
// all time.
var usagePeriods = []int{7, 30, 90, 0}

// usageAgents are the agents whose local token history Hearth reads, with
// the color of their chart bars and chips.
var usageAgents = []usageAgent{
	{"claude", style.Hex("#D97757")},
	{"codex", style.Hex("#A8A296")},
	{"gemini", style.Hex("#4E8DF5")},
	{"copilot", style.Hex("#8B6CE8")},
	{"kimi", style.Hex("#2F9E84")},
	{"grok", style.Hex("#D99B38")},
	{"opencode", style.Hex("#E06C9F")},
	{"devin", style.Hex("#57A8C9")},
	{"antigravity", style.Hex("#73A950")},
}

type usageAgent struct {
	id    string
	color style.Color
}

func isSQLiteUsageAgent(id string) bool {
	switch id {
	case "opencode", "devin", "antigravity":
		return true
	}
	return false
}

// usageTotal is tokens and their cost; unpriced reports that some are of
// a model Hearth has no price of, left out of the cost.
type usageTotal struct {
	cost       float64
	tokens     int64
	input      int64
	output     int64
	cacheRead  int64
	cacheWrite int64
	unpriced   bool
}

func (t *usageTotal) add(u inventory.TokenUsage) {
	t.tokens += u.Tokens()
	t.input += u.Input
	t.output += u.Output
	t.cacheRead += u.CacheRead
	t.cacheWrite += u.CacheWrite + u.CacheWrite1h
	if c, ok := ai.Cost(u); ok {
		t.cost += c
	} else {
		t.unpriced = true
	}
}

// usageGroup is the usage of a project, or of a model: its sessions, the
// agents they are of and the last day of one.
type usageGroup struct {
	// key is the project's folder, "" for sessions outside projects; or
	// the model.
	key      string
	agents   []string
	sessions int
	last     string
	usageTotal
}

// usageBar is a bar of the chart: a day, or a month for all time, and the
// cost and tokens of each of usageAgents.
type usageBar struct {
	at     time.Time
	cost   []float64
	tokens []int64
}

// usageStore is an agent's history on disk.
type usageStore struct {
	agent    string
	dir      string
	sessions int
	size     int64
}

// usageSummary is the agents' usage in a period.
type usageSummary struct {
	today, total       usageTotal
	sessions, projects int
	bars               []usageBar
	monthly            bool
	byProject, byModel []usageGroup
	stores             []usageStore
	// old is what the sessions Cleanup offers take.
	old int64
	// availableAgents, availableProjects, and availableModels list all values
	// present in the snapshot so filters stay populated and stale filters reset.
	availableAgents   []string
	availableProjects []string
	availableModels   []string
}

type usageSummaryKey struct {
	snapshot      *inventory.Snapshot
	sessions      int
	home          string
	year          int
	month         time.Month
	day           int
	loc           *time.Location
	minute        int64
	days          int
	agentFilter   string
	projectFilter string
	modelFilter   string
	byTokens      bool
}

type usageSummaryCacheEntry struct {
	key         usageSummaryKey
	projectDirs []string
	summary     usageSummary
}

const maxUsageSummaryCache = 8

func (a *App) sameProjectDirs(dirs []string) bool {
	if len(dirs) != len(a.Projects) {
		return false
	}
	for i, d := range dirs {
		if a.Projects[i].Dir != d {
			return false
		}
	}
	return true
}

func (a *App) snapshotProjectDirs() []string {
	if len(a.Projects) == 0 {
		return nil
	}
	dirs := make([]string, len(a.Projects))
	for i, p := range a.Projects {
		dirs[i] = p.Dir
	}
	return dirs
}

// usageSummary sums the sessions' usage of the last days to now, all of
// it for 0 days, without agent or project filters.
func (a *App) usageSummary(now time.Time, days int) usageSummary {
	return a.usageSummaryFor(now, days, "", "", "", false)
}

// usageSummaryFiltered sums usage with optional agent and project filters.
// When byTokens is true, project and model rows are sorted by tokens first.
func (a *App) usageSummaryFiltered(now time.Time, days int, agentFilter, projectFilter string, byTokens bool) usageSummary {
	return a.usageSummaryFor(now, days, agentFilter, projectFilter, "", byTokens)
}

// usageSummaryFor sums usage with optional agent, project, and model filters.
func (a *App) usageSummaryFor(now time.Time, days int, agentFilter, projectFilter, modelFilter string, byTokens bool) usageSummary {
	var sessions []inventory.AgentSession
	if a.Snapshot != nil {
		sessions = a.Snapshot.Sessions
	}
	if len(a.usageCache) > 0 && a.usageCache[0].key.snapshot != a.Snapshot {
		a.usageCache = nil
	}
	y, m, d := now.Date()
	key := usageSummaryKey{
		snapshot:      a.Snapshot,
		sessions:      len(sessions),
		home:          a.Home,
		year:          y,
		month:         m,
		day:           d,
		loc:           now.Location(),
		minute:        now.Truncate(time.Minute).Unix(),
		days:          days,
		agentFilter:   agentFilter,
		projectFilter: projectFilter,
		modelFilter:   modelFilter,
		byTokens:      byTokens,
	}
	for i := range a.usageCache {
		if a.usageCache[i].key == key && a.sameProjectDirs(a.usageCache[i].projectDirs) {
			return a.usageCache[i].summary
		}
	}
	s := a.computeUsageSummary(now, sessions, days, agentFilter, projectFilter, modelFilter, byTokens)
	if len(a.usageCache) >= maxUsageSummaryCache {
		copy(a.usageCache, a.usageCache[1:])
		a.usageCache[len(a.usageCache)-1] = usageSummaryCacheEntry{
			key:         key,
			projectDirs: a.snapshotProjectDirs(),
			summary:     s,
		}
	} else {
		a.usageCache = append(a.usageCache, usageSummaryCacheEntry{
			key:         key,
			projectDirs: a.snapshotProjectDirs(),
			summary:     s,
		})
	}
	return s
}

func (a *App) computeUsageSummary(now time.Time, sessions []inventory.AgentSession, days int, agentFilter, projectFilter, modelFilter string, byTokens bool) usageSummary {
	var s usageSummary
	today := now.Format(time.DateOnly)
	from := ""
	if days > 0 {
		from = now.AddDate(0, 0, 1-days).Format(time.DateOnly)
	}
	first := today
	costBars := map[string][]float64{}
	tokenBars := map[string][]int64{}
	group := func(gs *[]usageGroup, key string) *usageGroup {
		i := slices.IndexFunc(*gs, func(g usageGroup) bool { return g.key == key })
		if i < 0 {
			*gs = append(*gs, usageGroup{key: key})
			i = len(*gs) - 1
		}
		return &(*gs)[i]
	}
	seenAgents := map[string]bool{}
	seenProjects := map[string]bool{}
	seenModels := map[string]bool{}
	hasOutside := false

	for _, ss := range sessions {
		storeDir := ss.StoreDir
		if storeDir == "" && isSQLiteUsageAgent(ss.Agent) && len(ss.Files) > 0 {
			storeDir = filepath.Dir(ss.Files[0])
		}
		if i := slices.IndexFunc(s.stores, func(x usageStore) bool { return x.agent == ss.Agent }); i >= 0 {
			s.stores[i].sessions++
			s.stores[i].size += ss.Size
			if s.stores[i].dir == "" && storeDir != "" {
				s.stores[i].dir = storeDir
			}
		} else {
			s.stores = append(s.stores, usageStore{agent: ss.Agent, dir: storeDir, sessions: 1, size: ss.Size})
		}
		if now.Sub(ss.Modified) >= cleanup.HistoryAfter && (len(ss.Files) > 0 || !isSQLiteUsageAgent(ss.Agent)) {
			s.old += ss.Size
		}
		if !seenAgents[ss.Agent] {
			seenAgents[ss.Agent] = true
			s.availableAgents = append(s.availableAgents, ss.Agent)
		}
		project := a.usageProjectDir(ss.Dir)
		if project == "" {
			hasOutside = true
		} else if !seenProjects[project] {
			seenProjects[project] = true
			s.availableProjects = append(s.availableProjects, project)
		}
		for _, u := range ss.Usage {
			if u.Model != "" && !seenModels[u.Model] {
				seenModels[u.Model] = true
				s.availableModels = append(s.availableModels, u.Model)
			}
		}

		if agentFilter != "" && ss.Agent != agentFilter {
			continue
		}
		if projectFilter != "" {
			if projectFilter == usageProjectOutside {
				if project != "" {
					continue
				}
			} else if project != projectFilter {
				continue
			}
		}

		agentIdx := slices.IndexFunc(usageAgents, func(x usageAgent) bool { return x.id == ss.Agent })
		counted := map[string]bool{}
		for _, u := range ss.Usage {
			if u.Day < from {
				continue
			}
			if modelFilter != "" && u.Model != modelFilter {
				continue
			}
			first = min(first, u.Day)
			if u.Day == today {
				s.today.add(u)
			}
			s.total.add(u)
			key := u.Day
			if days == 0 && len(u.Day) >= 7 {
				key = u.Day[:7]
			}
			if costBars[key] == nil {
				costBars[key] = make([]float64, len(usageAgents))
				tokenBars[key] = make([]int64, len(usageAgents))
			}
			if agentIdx >= 0 {
				tokenBars[key][agentIdx] += u.Tokens()
				if c, ok := ai.Cost(u); ok {
					costBars[key][agentIdx] += c
				}
			}
			p := group(&s.byProject, project)
			p.add(u)
			p.last = max(p.last, u.Day)
			m := group(&s.byModel, u.Model)
			m.add(u)
			if !counted[project] {
				counted[project] = true
				p.sessions++
				if !slices.Contains(p.agents, ss.Agent) {
					p.agents = append(p.agents, ss.Agent)
				}
			}
			if !counted["model:"+u.Model] {
				counted["model:"+u.Model] = true
				m.sessions++
				if !slices.Contains(m.agents, ss.Agent) {
					m.agents = append(m.agents, ss.Agent)
				}
			}
		}
		if len(counted) > 0 {
			s.sessions++
		}
	}

	// Keep availableAgents in Hearth's canonical order.
	slices.SortFunc(s.availableAgents, func(x, y string) int {
		ix := slices.IndexFunc(usageAgents, func(u usageAgent) bool { return u.id == x })
		iy := slices.IndexFunc(usageAgents, func(u usageAgent) bool { return u.id == y })
		if ix < 0 {
			ix = len(usageAgents)
		}
		if iy < 0 {
			iy = len(usageAgents)
		}
		return cmp.Or(cmp.Compare(ix, iy), cmp.Compare(x, y))
	})
	slices.SortFunc(s.availableProjects, func(x, y string) int {
		return cmp.Or(cmp.Compare(strings.ToLower(filepath.Base(x)), strings.ToLower(filepath.Base(y))), cmp.Compare(x, y))
	})
	if hasOutside {
		s.availableProjects = append(s.availableProjects, usageProjectOutside)
	}

	s.projects = len(s.byProject)
	sortGroup := func(x, y usageGroup) int {
		if byTokens {
			return cmp.Or(cmp.Compare(y.tokens, x.tokens), cmp.Compare(y.cost, x.cost), cmp.Compare(x.key, y.key))
		}
		return cmp.Or(cmp.Compare(y.cost, x.cost), cmp.Compare(y.tokens, x.tokens), cmp.Compare(x.key, y.key))
	}
	slices.SortFunc(s.byProject, sortGroup)
	slices.SortFunc(s.byModel, sortGroup)
	// A bar each day of the period, or each month since the first use.
	if days > 0 {
		for d := range days {
			at := now.AddDate(0, 0, d+1-days)
			k := at.Format(time.DateOnly)
			s.bars = append(s.bars, usageBar{at: at, cost: costBars[k], tokens: tokenBars[k]})
		}
		return s
	}
	s.monthly = true
	start, _ := time.ParseInLocation(time.DateOnly, first, now.Location())
	// A year at least, so that a few months do not make wide bars.
	thisMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	start = time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, now.Location())
	if yearAgo := thisMonth.AddDate(0, -11, 0); yearAgo.Before(start) {
		start = yearAgo
	}
	for m := start; !m.After(now); m = m.AddDate(0, 1, 0) {
		k := m.Format("2006-01")
		s.bars = append(s.bars, usageBar{at: m, cost: costBars[k], tokens: tokenBars[k]})
	}
	return s
}

// usageProjectDir is the project a session in dir ran in: the innermost
// known project dir is in, else dir itself; "" for none or the home.
func (a *App) usageProjectDir(dir string) string {
	if dir == "" || dir == a.Home {
		return ""
	}
	found := ""
	for _, p := range a.Projects {
		if within(filepath.ToSlash(dir), filepath.ToSlash(p.Dir)) && len(p.Dir) > len(found) {
			found = p.Dir
		}
	}
	return cmp.Or(found, dir)
}

// unsupportedUsageAgents returns display names of installed agents that do
// not save local token counts (such as Cursor and Aider).
func (a *App) unsupportedUsageAgents() []string {
	var out []string
	for _, ag := range a.agents() {
		installed := len(ag.Installations) > 0 || ag.App != ""
		if installed && !ai.UsageSupport(ag.ID) {
			out = append(out, agentTitle(ag.ID))
		}
	}
	return out
}

// usageCost says what a total costs, about: "≈ $4.80", "< $0.01", or "—"
// without a price.
func usageCost(t usageTotal) string {
	switch {
	case t.cost == 0 && t.unpriced:
		return "—"
	case t.cost > 0 && t.cost < 0.005:
		return locales.UsageCostSmall()
	}
	return locales.UsageCost(t.cost)
}

// usageTokens says a count of tokens briefly: "1.2M tokens".
func usageTokens(n int64) string {
	switch {
	case n >= 1e9:
		return locales.UsageTokensB(float64(n) / 1e9)
	case n >= 1e6:
		return locales.UsageTokensM(float64(n) / 1e6)
	case n >= 1e3:
		return locales.UsageTokensK(float64(n) / 1e3)
	}
	return locales.UsageTokens(int(n))
}

// usageCompactTokens formats a token count compactly without the "tokens" word:
// "0", "450", "12.5K", "2M".
func usageCompactTokens(n int64) string {
	format := func(v float64, unit string) string {
		s := fmt.Sprintf("%.1f", v)
		s = strings.TrimSuffix(s, ".0")
		return s + unit
	}
	switch {
	case n >= 1e9:
		return format(float64(n)/1e9, "B")
	case n >= 1e6:
		return format(float64(n)/1e6, "M")
	case n >= 1e3:
		return format(float64(n)/1e3, "K")
	}
	return strconv.FormatInt(n, 10)
}

// usageAxisCost formats a Y-axis cost tick compactly: "$0", "$2.50", "$10".
func usageAxisCost(v float64) string {
	switch {
	case v <= 0:
		return "$0"
	case v < 0.01:
		return "<$0.01"
	case math.Abs(v-math.Round(v)) <= 1e-6:
		return fmt.Sprintf("$%.0f", v)
	}
	return fmt.Sprintf("$%.2f", v)
}

func (a *App) openUsageBudgetDialog() {
	a.usageBudgetErr = ""
	if a.UsageBudgetDailyUSD > 0 {
		a.usageBudgetDailyInput = strconv.FormatFloat(a.UsageBudgetDailyUSD, 'f', -1, 64)
	} else {
		a.usageBudgetDailyInput = ""
	}
	if a.UsageBudgetMonthlyUSD > 0 {
		a.usageBudgetMonthlyInput = strconv.FormatFloat(a.UsageBudgetMonthlyUSD, 'f', -1, 64)
	} else {
		a.usageBudgetMonthlyInput = ""
	}
	a.usageBudgetOpen = true
	a.NotifyAI()
}

func parseBudgetInput(raw string) (float64, bool) {
	raw = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "$"))
	if raw == "" {
		return 0, true
	}
	raw = strings.ReplaceAll(raw, ",", ".")
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, false
	}
	return v, true
}

func (a *App) usageBudgetDialog() {
	openSig := ui.NewSignal(a.usageBudgetOpen)
	ui.Watch(func() bool {
		a.readAI()
		a.readGeneral()
		return a.usageBudgetOpen
	}, func(v, _ bool) { openSig.Set(v) })
	hasBudget := func() bool {
		a.readAI()
		a.readGeneral()
		return a.UsageBudgetDailyUSD > 0 || a.UsageBudgetMonthlyUSD > 0
	}
	errText := func() string {
		a.readAI()
		return a.usageBudgetErr
	}

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		ui.OnCleanup(func() { a.usageBudgetOpen = false })
		closeDlg := func() {
			a.usageBudgetOpen = false
			a.NotifyAI()
		}
		dailySig := ui.NewSignal(a.usageBudgetDailyInput)
		monthlySig := ui.NewSignal(a.usageBudgetMonthlyInput)
		styleDialogPanel(backdrop, panel, 440)
		save := func() {
			daily, okD := parseBudgetInput(dailySig.Peek())
			monthly, okM := parseBudgetInput(monthlySig.Peek())
			if !okD || !okM {
				a.usageBudgetErr = locales.UsageBudgetPlaceholder()
				a.NotifyAI()
				return
			}
			a.usageBudgetErr = ""
			a.UsageBudgetDailyUSD = daily
			a.UsageBudgetMonthlyUSD = monthly
			a.usageBudgetOpen = false
			a.savePreferences()
			a.NotifyAI()
		}
		ui.Column().Children(func() {
			dialogHeader(locales.UsageBudgetTitle(), locales.UsageBudgetLead(), "usage-budget-x", closeDlg)
			ui.Column().Style(style.Gap(12), style.Padding(16, dialogPadX)).Children(func() {
				ui.Row().Style(style.Gap(12)).Children(func() {
					ui.Column().Style(style.Grow(1), style.Basis(0), style.Gap(4)).Children(func() {
						ui.Text(locales.UsageBudgetDailyLabel()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
						ui.TextInput(dailySig).
							Placeholder(locales.UsageBudgetPlaceholder()).
							OnSubmit(save).
							AutoFocus().
							Key("usage-budget-daily").
							Label(locales.UsageBudgetDailyLabel()).
							OnChange(func() { a.usageBudgetDailyInput = dailySig.Peek() })
					})
					ui.Column().Style(style.Grow(1), style.Basis(0), style.Gap(4)).Children(func() {
						ui.Text(locales.UsageBudgetMonthlyLabel()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
						ui.TextInput(monthlySig).
							Placeholder(locales.UsageBudgetPlaceholder()).
							OnSubmit(save).
							Key("usage-budget-monthly").
							Label(locales.UsageBudgetMonthlyLabel()).
							OnChange(func() { a.usageBudgetMonthlyInput = monthlySig.Peek() })
					})
				})
				ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
					ui.Text(locales.UsageBudgetNotifyLabel()).Style(style.FontSize(12.5), style.Grow(1), style.MinWidth(0))
					toggleAction("usage-budget-notify", func() bool {
						a.readAI()
						a.readGeneral()
						return a.UsageBudgetNotify
					}, func(v bool) {
						a.UsageBudgetNotify = v
						a.NotifyAI()
					}).Label(locales.UsageBudgetNotifyLabel())
				})
				ui.Show(func() bool { return errText() != "" }, func() {
					ui.Text(errText).Style(style.FontSize(12), style.TextColor(pal.WarningText))
				})
			})
			ui.Row().Style(style.Gap(actionButtonGap), style.Padding(12, dialogPadX), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Show(hasBudget, func() {
					ui.Button(locales.UsageBudgetClear()).Key("usage-budget-clear").Style(style.Height(controlHeight)).OnClick(func() {
						a.UsageBudgetDailyUSD = 0
						a.UsageBudgetMonthlyUSD = 0
						a.usageBudgetDailyInput = ""
						a.usageBudgetMonthlyInput = ""
						a.usageBudgetOpen = false
						a.savePreferences()
						a.NotifyAI()
					})
				})
				ui.Box().Style(style.Grow(1), style.Height(1))
				ui.Button(locales.Cancel()).Style(style.Height(controlHeight)).OnClick(closeDlg)
				ui.PrimaryButton(locales.UsageBudgetSave()).Style(style.Height(controlHeight)).OnClick(save)
			})
		})
	})
}

func (a *App) usageBudgetBanner() {
	c := ui.Current()
	if a.UsageBudgetDailyUSD <= 0 && a.UsageBudgetMonthlyUSD <= 0 {
		return
	}
	daily, monthly := a.UsageBudgetSpend(c.Now())
	var parts []string
	exceeded := false
	if a.UsageBudgetDailyUSD > 0 {
		spentStr, limitStr := fmt.Sprintf("$%.2f", daily), fmt.Sprintf("$%.2f", a.UsageBudgetDailyUSD)
		if daily >= a.UsageBudgetDailyUSD {
			exceeded = true
			parts = append(parts, locales.UsageBudgetDailyExceeded(spentStr, limitStr))
		} else {
			parts = append(parts, locales.UsageBudgetDailyProgress(spentStr, limitStr))
		}
	}
	if a.UsageBudgetMonthlyUSD > 0 {
		spentStr, limitStr := fmt.Sprintf("$%.2f", monthly), fmt.Sprintf("$%.2f", a.UsageBudgetMonthlyUSD)
		if monthly >= a.UsageBudgetMonthlyUSD {
			exceeded = true
			parts = append(parts, locales.UsageBudgetMonthlyExceeded(spentStr, limitStr))
		} else {
			parts = append(parts, locales.UsageBudgetMonthlyProgress(spentStr, limitStr))
		}
	}
	bg, fg, icon, iconCol := pal.Subtle, style.Palette.TextMuted, "gauge", pal.TextFaint
	if exceeded {
		bg, fg, icon, iconCol = pal.WarningSoft, pal.WarningText, "triangle-alert", style.Palette.Warning
	}
	ui.Row().Key("usage-budget-banner").Style(style.Gap(10), style.Padding(10, 14), style.Radius(10), style.Align(style.Center), style.Background(bg), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
		ui.Icon(Icon(icon)).Style(style.Width(15), style.Height(15), style.NoShrink(true), style.TextColor(iconCol))
		ui.Text(strings.Join(parts, " · ")).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(fg), style.Grow(1), style.MinWidth(0))
		ui.Button(locales.UsageBudgetButton()).Key("usage-budget-edit").Style(style.Height(26), style.Padding(0, 10), style.NoShrink(true)).OnClick(a.openUsageBudgetDialog)
	})
}

func (a *App) usageView(p page) {
	c := ui.Current()
	tabSig := ui.NewSignal(a.usageTab)
	metricSig := ui.NewSignal(a.usageMetric)
	ui.Watch(func() [2]int {
		a.readAI()
		a.readGeneral()
		return [2]int{a.usageTab, a.usageMetric}
	}, func(v, _ [2]int) {
		tabSig.Set(v[0])
		metricSig.Set(v[1])
	})

	currentSummary := func() (usageSummary, int, bool) {
		a.readSnap()
		a.readAI()
		a.readGeneral()
		tab := a.usageTab
		if tab < 0 || tab >= len(usagePeriods) {
			tab = 0
		}
		days := usagePeriods[tab]
		byTokens := a.usageMetric == 1
		s := a.usageSummaryFor(c.Now(), days, a.usageAgent, a.usageProject, a.usageModel, byTokens)
		if a.usageAgent != "" && !slices.Contains(s.availableAgents, a.usageAgent) {
			a.usageAgent = ""
			s = a.usageSummaryFor(c.Now(), days, a.usageAgent, a.usageProject, a.usageModel, byTokens)
		}
		if a.usageProject != "" && !slices.Contains(s.availableProjects, a.usageProject) {
			a.usageProject = ""
			s = a.usageSummaryFor(c.Now(), days, a.usageAgent, a.usageProject, a.usageModel, byTokens)
		}
		if a.usageModel != "" && !slices.Contains(s.availableModels, a.usageModel) {
			a.usageModel = ""
			s = a.usageSummaryFor(c.Now(), days, a.usageAgent, a.usageProject, a.usageModel, byTokens)
		}
		return s, days, byTokens
	}
	hasStores := ui.NewMemo(func() bool {
		s, _, _ := currentSummary()
		return len(s.stores) > 0
	})

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{after: func() {
			ui.Button(locales.UsageBudgetButton()).Key("usage-budget-open").Style(style.Height(controlHeight)).OnClick(a.openUsageBudgetDialog)
		}})

		ui.Column().Style(style.NoShrink(true), style.Padding(18, 28, 12, 28)).Children(func() {
			ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
				segs := make([]segment, len(usagePeriods))
				for i, d := range usagePeriods {
					segs[i] = segment{locales.UsageDays(d), ""}
					if d == 0 {
						segs[i].label = locales.UsageAllTime()
					}
				}
				segments("usage-period", tabSig, segs).OnChange(func() {
					a.usageTab = tabSig.Peek()
					a.NotifyAI()
				})
				segments("usage-metric", metricSig, []segment{
					{locales.UsageMetricCost(), ""},
					{locales.UsageMetricTokens(), ""},
				}).OnChange(func() {
					a.usageMetric = metricSig.Peek()
					a.NotifyAI()
				})
				ui.Show(hasStores.Get, func() {
					a.usageFilterSelects(currentSummary)
				})
			})
		})
		a.canvasScroll("usage-scroll", func() {
			ui.Column().Style(style.Gap(16), style.Padding(10, 28, 24, 28)).Children(func() {
				ui.Dynamic(func() {
					s, days, byTokens := currentSummary()
					unsupported := a.unsupportedUsageAgents()

					ui.Column().Style(style.Gap(8)).Children(func() {
						kpiStrip(func() {
							period := locales.UsageAllTime()
							if days > 0 {
								period = locales.UsagePeriod(days)
							}
							todayMain, todaySub := usageCost(s.today), usageTokens(s.today.tokens)
							totalMain, totalSub := usageCost(s.total), usageTokens(s.total.tokens)
							if byTokens {
								todayMain, todaySub = todaySub, todayMain
								totalMain, totalSub = totalSub, totalMain
							}
							kpiCard(pal.TextFaint, locales.UsageToday(), todayMain, todaySub)
							kpiCard(style.Palette.Success, period, totalMain, totalSub)
							kpiCard(pal.Info, locales.UsageSessions(), strconv.Itoa(s.sessions), locales.UsageFolders(s.projects))
							var size int64
							for _, st := range s.stores {
								size += st.size
							}
							kpiCard(style.Palette.Warning, locales.UsageOnDisk(), formatBytes(size), locales.UsageOld(formatBytes(s.old)))
						})
						month, _ := time.Parse("2006-01", ai.PricesAsOf)
						ui.Text(locales.UsageNote(month)).Style(style.FontSize(12), style.TextColor(pal.TextFaint))
					})
					a.usageBudgetBanner()
					columns(12, func() {
						switch {
						case a.Snapshot == nil:
							toolNote(locales.Checking())
							return
						case len(s.stores) == 0:
							supportedIDs := make([]string, len(usageAgents))
							for i, ag := range usageAgents {
								supportedIDs[i] = ag.id
							}
							listCard(locales.UsageByProject(), "", func() {
								cardNote(locales.UsageEmpty())
								ui.Column().Style(style.Gap(4), style.Padding(10, 16, 14, 16), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
									ui.Text(locales.UsageEmptySupportedTitle()).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
									ui.Text(locales.UsageEmptySupportedBody(usageAgentNames(supportedIDs))).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
								})
							})
							return
						}
						a.usageChart(s, byTokens)
						listCard(locales.UsageByProject(), "", func() {
							for _, g := range s.byProject {
								a.usageProjectRow(g, byTokens)
							}
							if len(s.byProject) == 0 {
								cardNote(locales.UsageNone())
							}
						})
					}, func() {
						if len(s.byModel) > 0 {
							listCard(locales.UsageByModel(), "", func() {
								for _, m := range s.byModel {
									a.usageModelRow(m, byTokens)
								}
							})
						}
						if len(s.stores) > 0 || len(unsupported) > 0 {
							a.usageStores(s, unsupported)
						}
					})
				})
			})
		})
	})
}

// usageFilterSelects renders the Agent and Project filter dropdowns and the
// active model filter chip when a model is selected.
func (a *App) usageFilterSelects(currentSummary func() (usageSummary, int, bool)) {
	agentOptions := func() (values, labels []string) {
		s, _, _ := currentSummary()
		values = make([]string, 0, len(s.availableAgents)+1)
		labels = make([]string, 0, len(s.availableAgents)+1)
		values = append(values, "")
		labels = append(labels, locales.UsageAllAgents())
		for _, id := range s.availableAgents {
			values = append(values, id)
			labels = append(labels, agentTitle(id))
		}
		return values, labels
	}
	resolveAgentLabel := func() string {
		values, labels := agentOptions()
		if i := slices.Index(values, a.usageAgent); i >= 0 {
			a.usageAgentLabel = labels[i]
		} else {
			a.usageAgent = ""
			a.usageAgentLabel = labels[0]
		}
		return a.usageAgentLabel
	}

	projOptions := func() (values, labels []string) {
		s, _, _ := currentSummary()
		baseCount := map[string]int{}
		for _, p := range s.availableProjects {
			if p != usageProjectOutside {
				baseCount[filepath.Base(p)]++
			}
		}
		values = make([]string, 0, len(s.availableProjects)+1)
		labels = make([]string, 0, len(s.availableProjects)+1)
		values = append(values, "")
		labels = append(labels, locales.UsageAllProjects())
		for _, p := range s.availableProjects {
			values = append(values, p)
			if p == usageProjectOutside {
				labels = append(labels, locales.UsageOutside())
			} else if baseCount[filepath.Base(p)] > 1 {
				labels = append(labels, tilde(p, a.Home))
			} else {
				labels = append(labels, filepath.Base(p))
			}
		}
		return values, labels
	}
	resolveProjLabel := func() string {
		values, labels := projOptions()
		if i := slices.Index(values, a.usageProject); i >= 0 {
			a.usageProjectLabel = labels[i]
		} else {
			a.usageProject = ""
			a.usageProjectLabel = labels[0]
		}
		return a.usageProjectLabel
	}

	agentLabelSig := ui.NewSignal(ui.Untrack(resolveAgentLabel))
	projLabelSig := ui.NewSignal(ui.Untrack(resolveProjLabel))
	ui.Watch(func() [2]string {
		return [2]string{resolveAgentLabel(), resolveProjLabel()}
	}, func(v, _ [2]string) {
		agentLabelSig.Set(v[0])
		projLabelSig.Set(v[1])
	})

	styledSelect(agentLabelSig, func() []string {
		_, labels := agentOptions()
		return labels
	}).Label(locales.UsageFilterAgent()).Style(style.Width(156)).OnChange(func() {
		v := agentLabelSig.Peek()
		a.usageAgentLabel = v
		values, labels := agentOptions()
		if i := slices.Index(labels, v); i >= 0 {
			a.usageAgent = values[i]
		}
		a.NotifyAI()
	})

	styledSelect(projLabelSig, func() []string {
		_, labels := projOptions()
		return labels
	}).Label(locales.UsageFilterProject()).Style(style.Width(176)).OnChange(func() {
		v := projLabelSig.Peek()
		a.usageProjectLabel = v
		values, labels := projOptions()
		if i := slices.Index(labels, v); i >= 0 {
			a.usageProject = values[i]
		}
		a.NotifyAI()
	})

	modelFilter := func() string {
		a.readAI()
		a.readGeneral()
		return a.usageModel
	}
	ui.Show(func() bool { return modelFilter() != "" }, func() {
		clearBtn := ui.ButtonBase().Key("usage-filter-model-clear").Style(
			style.Height(controlHeight), style.Padding(0, 10), style.Radius(8), style.Gap(6),
			style.Align(style.Center), style.Background(pal.ActiveRow),
			style.BorderWidth(1), style.BorderColor(pal.Line),
			style.Hover(style.Background(pal.Muted)),
			colorFade,
		).Label(locales.UsageClearModel()).Tooltip(locales.UsageClearModel()).OnClick(func() {
			a.usageModel = ""
			a.NotifyAI()
		})
		clearBtn.Children(func() {
			ui.Text(modelFilter).Style(style.Font(FontMono), style.FontSize(11.5), style.SingleLine(true))
			ui.Icon(Icon("x")).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.TextMuted))
		})
	})
}

// usageAgentNames names agents: "Claude Code, Codex".
func usageAgentNames(ids []string) string {
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = agentTitle(id)
	}
	return strings.Join(names, ", ")
}

// usageChart is the period's cost or tokens by day, or by month, a bar of
// each agent's contribution stacked on another's, with a Y-axis scale and
// token breakdown strip underneath.
func (a *App) usageChart(s usageSummary, byTokens bool) {
	title := locales.UsageByDay()
	if s.monthly {
		title = locales.UsageByMonth()
	}
	labels := make([]string, len(s.bars))
	series := make([][]float64, len(usageAgents))
	active := make([]bool, len(usageAgents))
	hi := 0.0
	for i, b := range s.bars {
		labels[i] = locales.AgoOn(b.at)
		if s.monthly {
			labels[i] = locales.UsageMonth(b.at)
		}
		sum := 0.0
		for j := range usageAgents {
			v := 0.0
			if byTokens {
				if b.tokens != nil {
					v = float64(b.tokens[j])
				}
			} else if b.cost != nil {
				v = b.cost[j]
			}
			if v > 0 {
				active[j] = true
			}
			series[j] = append(series[j], v)
			sum += v
		}
		hi = max(hi, sum)
	}

	ui.Column().Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		ui.Row().Style(style.Gap(12), style.Padding(12, 14, 10, 14), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Text(title).Style(style.FontSize(13.5), style.FontWeight(600), style.Grow(1), style.SingleLine(true))
			for j, ag := range usageAgents {
				if !active[j] {
					continue
				}
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Box().Style(style.Width(7), style.Height(7), style.Radius(3.5), style.Background(ag.color))
					ui.Text(agentTitle(ag.id)).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				})
			}
		})
		x := chart.NewBand(labels...).Padding(0.3, 0.1)
		y := chart.NewLinear(0, max(hi, 1)).Nice(4)
		yTicks := y.Ticks(4)
		// Five dates along the bottom, the last day's among them.
		var ticks []chart.Tick
		all := x.Ticks()
		step := max((len(all)+3)/5, 1)
		for i := len(all) - 1; i >= 0; i -= step {
			ticks = append(ticks, all[i])
		}
		label := func(side chart.Side, tick chart.Tick) {
			if side == chart.Left {
				text := usageAxisCost(tick.Value)
				if byTokens {
					text = usageCompactTokens(int64(math.Round(tick.Value)))
				}
				ui.Text(text).Style(style.NoWrap(true), style.Font(FontMono), style.FontSize(10), style.TextColor(pal.TextFaint))
				return
			}
			ui.Text(tick.Label).Style(style.NoWrap(true), style.FontSize(10.5), style.TextColor(pal.TextFaint))
		}
		stacked := chart.Stack(series, chart.StackStandard)
		chart.Plot(chart.Axes{Left: yTicks, Bottom: ticks, Label: label, Gap: 6}, func(area ui.Element) {
			area.Draw(func(p *ui.Painter, r ui.Rect) {
				for _, tick := range yTicks {
					yy := chart.Y(r, tick.At)
					p.Line(r.X, yy, r.X+r.W, yy, 1, pal.Line)
				}
			})
			for j, seg := range stacked {
				for i, v := range seg {
					if v.Hi <= v.Lo {
						continue
					}
					val := locales.UsageCost(v.Hi - v.Lo)
					if byTokens {
						val = usageTokens(int64(v.Hi - v.Lo))
					}
					tip := labels[i] + " · " + agentTitle(usageAgents[j].id) + " · " + val
					chart.Rect(x.Band(i), y.Span(v.Lo, v.Hi)).Style(style.Background(usageAgents[j].color)).Tooltip(tip).Label(tip)
				}
			}
		}).Label(title).Style(style.Height(160), style.Margin(4, 16, 10, 12))
		ui.Row().Style(style.Gap(16), style.Padding(8, 14), style.Align(style.Center), style.Wrap(true), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			for _, item := range []struct {
				label string
				count int64
			}{
				{locales.UsageTokenInput(), s.total.input},
				{locales.UsageTokenOutput(), s.total.output},
				{locales.UsageTokenCacheRead(), s.total.cacheRead},
				{locales.UsageTokenCacheWrite(), s.total.cacheWrite},
			} {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Text(item.label).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
					ui.Text(usageCompactTokens(item.count)).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true)).ContentTransition(numericTransition)
				})
			}
		})
	})
}

// usageProjectRow is a clickable project row: clicking filters the page by
// that project, clicking again clears the filter.
func (a *App) usageProjectRow(g usageGroup, byTokens bool) {
	name, caption := locales.UsageOutside(), locales.UsageOutsideCaption()
	filterVal := usageProjectOutside
	if g.key != "" {
		name, caption = filepath.Base(g.key), tilde(g.key, a.Home)
		filterVal = g.key
	}
	primary := usageCost(g.usageTotal)
	secondary := usageTokens(g.tokens)
	if byTokens {
		primary, secondary = secondary, primary
	}
	last, _ := time.ParseInLocation(time.DateOnly, g.last, time.Local)
	caption += " · " + locales.UsageSessionCount(g.sessions) + " · " + secondary + " · " + locales.AgoOn(last)
	selected := a.usageProject == filterVal
	bgAttr := style.Hover(style.Background(pal.Muted))
	if selected {
		bgAttr = style.Background(pal.ActiveRow)
	}
	row := ui.ButtonBase().Key("usage:"+g.key).Style(
		style.Gap(12), style.Padding(6, 16), style.MinHeight(44), style.Align(style.Center),
		style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
		bgAttr, colorFade,
	).Label(name).OnClick(func() {
		if selected {
			a.usageProject = ""
		} else {
			a.usageProject = filterVal
		}
		a.NotifyAI()
	})
	row.Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			clipped(name).Style(style.FontSize(13))
			clipped(caption).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint))
		})
		for _, ag := range usageAgents {
			if slices.Contains(g.agents, ag.id) {
				chip(ag.color, pal.Muted, style.Palette.TextMuted, agentTitle(ag.id))
			}
		}
		ui.Text(primary).Style(style.Font(FontMono), style.FontSize(12), style.MinWidth(76), style.NoShrink(true), style.TextAlign(style.End), style.SingleLine(true))
	})
}

// usageModelRow is a clickable model row: clicking filters the page by that
// model, clicking again clears the filter.
func (a *App) usageModelRow(m usageGroup, byTokens bool) {
	primary := usageCost(m.usageTotal)
	secondary := usageTokens(m.tokens)
	if byTokens {
		primary, secondary = secondary, primary
	}
	caption := secondary + " · " + usageAgentNames(m.agents)
	if m.unpriced {
		caption += " · " + locales.UsagePriceUnknown()
	}
	selected := a.usageModel == m.key
	bgAttr := style.Hover(style.Background(pal.Muted))
	if selected {
		bgAttr = style.Background(pal.ActiveRow)
	}
	row := ui.ButtonBase().Key("usage-model:"+m.key).Style(
		style.Gap(12), style.Padding(8, 16), style.MinHeight(44), style.Align(style.Center),
		style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
		bgAttr, colorFade,
	).Label(m.key).OnClick(func() {
		if selected {
			a.usageModel = ""
		} else {
			a.usageModel = m.key
		}
		a.NotifyAI()
	})
	row.Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				clipped(m.key).Style(style.FontSize(12.5), style.Grow(1), style.MinWidth(0))
				ui.Text(primary).Style(style.Font(FontMono), style.FontSize(12), style.NoShrink(true), style.SingleLine(true))
			})
			clipped(caption).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint))
			if m.input > 0 || m.output > 0 || m.cacheRead > 0 || m.cacheWrite > 0 {
				breakdown := locales.UsageTokenBreakdownCompact(
					usageCompactTokens(m.input),
					usageCompactTokens(m.output),
					usageCompactTokens(m.cacheRead),
					usageCompactTokens(m.cacheWrite),
				)
				clipped(breakdown).Style(style.Font(FontMono), style.FontSize(10), style.TextColor(pal.TextFaint))
			}
		})
	})
}

// usageStores says where each agent keeps its history and what it takes,
// what of it Cleanup offers, and which installed agents do not save local
// token logs.
func (a *App) usageStores(s usageSummary, unsupported []string) {
	listCard(locales.UsageWhere(), "", func() {
		for _, st := range s.stores {
			caption := locales.UsageSessionCount(st.sessions)
			dir := st.dir
			if dir == "" {
				if ag, ok := a.agent(st.agent); ok {
					dir = ag.Dir
				}
			}
			if dir != "" {
				caption = tilde(dir, a.Home) + " · " + caption
			}
			listRow(agentTitle(st.agent), false, caption, func() {
				ui.Text(formatBytes(st.size)).Style(style.Font(FontMono), style.FontSize(12), style.NoShrink(true), style.SingleLine(true))
			})
		}
		if s.old > 0 {
			days := int(cleanup.HistoryAfter.Hours() / 24)
			listRow(locales.UsageOldRow(days), false, locales.UsageOldCaption(), func() {
				ui.Text(formatBytes(s.old)).Style(style.Font(FontMono), style.FontSize(12), style.NoShrink(true), style.SingleLine(true))
				iconButton("arrow-right", locales.UsageOpenCleanup()).OnClick(func() {
					a.cleanupTab = slices.Index(cleanupGroups, cleanup.History) + 1
					a.Notify()
					a.router.Push(cleanupPage)
				})
			})
		}
		if len(unsupported) > 0 {
			text := locales.UsageUnsupportedText(strings.Join(unsupported, ", "))
			if len(unsupported) == 1 {
				text = locales.UsageUnsupportedTextOne(unsupported[0])
			}
			ui.Column().Style(style.Gap(3), style.Padding(10, 16), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(locales.UsageUnsupportedTitle()).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
				ui.Text(text).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
			})
		}
	})
}

// agent is the agent id the last scan found, or knows of.
func (a *App) agent(id string) (inventory.Agent, bool) {
	for _, ag := range a.agents() {
		if ag.ID == id {
			return ag, true
		}
	}
	return inventory.Agent{}, false
}
