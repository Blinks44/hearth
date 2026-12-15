package ui

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/locales"
)

const quotasPage = "/ai/quotas"

const (
	traySectionAgents    = "agents"
	traySectionResources = "resources"
	traySectionServices  = "services"
	traySectionQuotas    = "quotas"
	traySectionContexts  = "contexts"
)

var defaultTraySections = []string{traySectionAgents, traySectionServices, traySectionQuotas, traySectionResources, traySectionContexts}

// quotaProviderBrand maps an aiquota.ProviderID to a resources/icons/logo slug
// when available, or "" for lucide fallback.
func quotaProviderIcon(id aiquota.ProviderID) string {
	switch id {
	case aiquota.ProviderClaude:
		return "brand/claude"
	case aiquota.ProviderCodex:
		return "brand/openai"
	case aiquota.ProviderAntigravity:
		return "brand/antigravity"
	case aiquota.ProviderGemini:
		return "brand/googlegemini"
	case aiquota.ProviderCursor:
		return "brand/cursor"
	case aiquota.ProviderCopilot:
		return "brand/githubcopilot"
	case aiquota.ProviderGrok:
		return "brand/grok"
	case aiquota.ProviderKimi:
		return "brand/kimi"
	case aiquota.ProviderOpenCode:
		return "brand/opencode"
	case aiquota.ProviderJetBrains:
		return "lucide/code-xml"
	case aiquota.ProviderWindsurf, aiquota.ProviderCline, aiquota.ProviderKiro, aiquota.ProviderKilo:
		return "lucide/sparkles"
	case aiquota.ProviderAmp, aiquota.ProviderAugment, aiquota.ProviderCodeRabbit, aiquota.ProviderHuggingFace:
		return "lucide/bot"
	default:
		return "lucide/bot"
	}
}

func quotaProviderLogo(id aiquota.ProviderID, size float32) {
	iconOrLogo(quotaProviderIcon(id), size, style.Palette.Text)
}

func quotaProviderTile(id aiquota.ProviderID, size float32) {
	bg, border := pal.Subtle, pal.Line
	if size >= 40 {
		bg, border = style.Palette.Background, pal.Divider
	}
	ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Radius(size/4), style.Align(style.Center), style.Justify(style.Center), style.Background(bg), style.BorderWidth(1), style.BorderColor(border)).Children(func() { quotaProviderLogo(id, size*0.58) })
}

// --- Tray section & provider order preference helpers ---

func (a *App) traySectionOrder() []string {
	seen := make(map[string]bool, len(defaultTraySections))
	out := make([]string, 0, len(defaultTraySections))
	for _, s := range a.TraySections {
		if slices.Contains(defaultTraySections, s) && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, s := range defaultTraySections {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func (a *App) isTraySectionHidden(id string) bool {
	return slices.Contains(a.TrayHiddenSections, id)
}

func (a *App) setTraySectionVisible(id string, visible bool) {
	hidden := slices.DeleteFunc(slices.Clone(a.TrayHiddenSections), func(s string) bool { return s == id })
	if !visible {
		hidden = append(hidden, id)
	}
	a.TrayHiddenSections = hidden
	a.savePreferences()
	a.Notify()
}

func (a *App) moveTraySection(id string, delta int) {
	order := a.traySectionOrder()
	idx := slices.Index(order, id)
	next := idx + delta
	if idx < 0 || next < 0 || next >= len(order) {
		return
	}
	order[idx], order[next] = order[next], order[idx]
	a.TraySections = order
	a.savePreferences()
	a.Notify()
}

func (a *App) isQuotaTrayHidden(id aiquota.ProviderID) bool {
	return slices.Contains(a.QuotaTrayHidden, string(id))
}

func (a *App) setQuotaTrayVisible(id aiquota.ProviderID, visible bool) {
	sid := string(id)
	hidden := slices.DeleteFunc(slices.Clone(a.QuotaTrayHidden), func(s string) bool { return s == sid })
	if !visible {
		hidden = append(hidden, sid)
	}
	a.QuotaTrayHidden = hidden
	a.savePreferences()
	a.NotifyAI()
}

func (a *App) moveQuotaProvider(ordered []aiquota.ProviderQuota, id aiquota.ProviderID, delta int) {
	ids := make([]string, len(ordered))
	for i, p := range ordered {
		ids[i] = string(p.Provider)
	}
	idx := slices.Index(ids, string(id))
	next := idx + delta
	if idx < 0 || next < 0 || next >= len(ids) {
		return
	}
	ids[idx], ids[next] = ids[next], ids[idx]
	a.QuotaOrder = ids
	a.savePreferences()
	a.NotifyAI()
}

func (a *App) hideQuotaProvider(id aiquota.ProviderID) {
	sid := string(id)
	if !slices.Contains(a.QuotaHidden, sid) {
		a.QuotaHidden = append(slices.Clone(a.QuotaHidden), sid)
		a.savePreferences()
		a.NotifyAI()
	}
}

func (a *App) unhideQuotaProvider(id aiquota.ProviderID) {
	sid := string(id)
	a.QuotaHidden = slices.DeleteFunc(slices.Clone(a.QuotaHidden), func(s string) bool { return s == sid })
	if len(a.QuotaHidden) == 0 {
		a.quotasHiddenOpen = false
	}
	a.savePreferences()
	a.NotifyAI()
}

func (a *App) visibleOrderedQuotas(snap aiquota.Snapshot) []aiquota.ProviderQuota {
	ordered := snap.Ordered(a.QuotaOrder)
	out := make([]aiquota.ProviderQuota, 0, len(ordered))
	for _, p := range ordered {
		if !a.IsQuotaHidden(p.Provider) {
			out = append(out, p)
		}
	}
	return out
}

func (a *App) visibleInactiveQuotas(snap aiquota.Snapshot) []aiquota.ProviderQuota {
	inactive := snap.Inactive()
	out := make([]aiquota.ProviderQuota, 0, len(inactive))
	for _, p := range inactive {
		if !a.IsQuotaHidden(p.Provider) {
			out = append(out, p)
		}
	}
	return out
}

func (a *App) canQuotaAuth(id aiquota.ProviderID) bool {
	act := aiquota.ProviderAuthAction(id)
	return (len(act.Argv) > 0 && a.RunInTerminal != nil) || act.URL != ""
}

func (a *App) runQuotaAuth(id aiquota.ProviderID) {
	c := ui.Current()
	act := aiquota.ProviderAuthAction(id)
	if len(act.Argv) > 0 && a.RunInTerminal != nil {
		a.RunInTerminal(act.Argv, func(err error) {
			if err != nil {
				a.planErr = err.Error()
			}
		})
		return
	}
	if act.URL != "" {
		c.OpenURL(act.URL)
	}
}

func quotaProviderLabel(snap aiquota.Snapshot, id aiquota.ProviderID) string {
	for _, p := range snap.Providers {
		if p.Provider == id && p.Name != "" {
			return p.Name
		}
	}
	return string(id)
}

// trayVisibleQuotas returns connected providers that are neither globally hidden
// nor hidden from tray, in the user's configured order.
func (a *App) trayVisibleQuotas(snap *aiquota.Snapshot) []aiquota.ProviderQuota {
	if snap == nil {
		return nil
	}
	ordered := a.visibleOrderedQuotas(*snap)
	out := make([]aiquota.ProviderQuota, 0, len(ordered))
	for _, p := range ordered {
		if !a.isQuotaTrayHidden(p.Provider) {
			out = append(out, p)
		}
	}
	return out
}

// --- /ai/quotas page ---

func (a *App) quotasView(p page) {
	c := ui.Current()
	size := c.Size()

	tabSig := boundSignal(func() int {
		a.readAI()
		a.readGeneral()
		return a.quotasTab
	}, func(v int) {
		a.quotasTab = v
		a.NotifyAI()
	})
	sortOptions := []string{
		locales.QuotasSortCustom(),
		locales.QuotasSortLeastLeft(),
		locales.QuotasSortNextReset(),
	}
	sortLabelSig := boundSignal(func() string {
		a.readAI()
		a.readGeneral()
		if a.quotasSort < 0 || a.quotasSort >= len(sortOptions) {
			a.quotasSort = 0
		}
		a.quotasSortLabel = sortOptions[a.quotasSort]
		return a.quotasSortLabel
	}, func(v string) {
		a.quotasSortLabel = v
		if idx := slices.Index(sortOptions, v); idx >= 0 {
			a.quotasSort = idx
		}
		a.NotifyAI()
	})
	hiddenOpenSig := boundSignal(func() bool {
		a.readAI()
		a.readGeneral()
		return a.quotasHiddenOpen
	}, func(v bool) {
		a.quotasHiddenOpen = v
		a.NotifyAI()
	})
	hasHidden := ui.NewMemo(func() bool {
		a.readAI()
		a.readGeneral()
		return len(a.QuotaHidden) > 0
	})
	hasConnected := ui.NewMemo(func() bool {
		a.readAI()
		a.readGeneral()
		if a.Quotas == nil {
			return false
		}
		return len(a.visibleOrderedQuotas(*a.Quotas)) > 0
	})

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.DynamicOn(func() string {
			a.readAI()
			sub := p.subtitle()
			if a.Quotas != nil && !a.Quotas.CheckedAt.IsZero() {
				sub = sub + " · " + quotaUpdatedText(a.Quotas.CheckedAt)
			}
			return sub
		}, func(sub string) {
			a.headerWith(p.title(), sub, headerExtras{
				after: func() {
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Show(hasHidden.Get, func() {
							a.quotasHiddenChip(hiddenOpenSig)
						})
						headerRefreshButton("quotas-refresh", locales.QuotasRefresh(), func() bool {
							a.readAI()
							return a.QuotasRefreshing
						}, a.RefreshQuotas == nil, func() {
							if a.RefreshQuotas != nil {
								a.RefreshQuotas(true)
							}
						})
						trayLabel := quotasTraySettingsLabel()
						trayBtn := ui.Button("").Key("quotas-tray-settings").Label(trayLabel).
							Style(style.Height(controlHeight), style.Padding(0, 12)).OnClick(func() {
							a.settingsTab = settingsTabTray
							a.Notify()
							a.router.Push(settings.path)
						})
						trayBtn.Children(func() {
							ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								ui.Icon(Icon("sliders-horizontal")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
								ui.Text(trayLabel).Style(style.FontSize(12.5), style.FontWeight(500), style.SingleLine(true))
							})
						})
					})
				},
			})
		})

		a.canvasScroll("quotas-scroll", func() {
			ui.Column().Style(style.Padding(22, 28, 28, 28), style.Gap(16)).Children(func() {
				ui.Dynamic(func() {
					a.readAI()
					a.readGeneral()
					now := c.Now()
					snap := aiquota.Snapshot{}
					if a.Quotas != nil {
						snap = *a.Quotas
					}
					ordered := a.visibleOrderedQuotas(snap)
					var upcoming []aiquota.UpcomingReset
					for _, u := range snap.UpcomingResets(now) {
						if !a.IsQuotaHidden(u.Provider) {
							upcoming = append(upcoming, u)
						}
					}
					lowCount := 0
					shownCount := 0
					for _, pq := range ordered {
						if pq.HasRunningLow(now) {
							lowCount++
						}
						if !a.isQuotaTrayHidden(pq.Provider) {
							shownCount++
						}
					}
					a.quotasKPIStrip(snap, ordered, upcoming, shownCount, lowCount)
				})

				ui.Show(hasConnected.Get, func() {
					a.quotasControlsRow(tabSig, sortLabelSig, sortOptions)
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						ui.Box().Style(style.Width(2), style.Height(10), style.Radius(1), style.Background(style.Palette.TextMuted), style.NoShrink(true))
						ui.Text(locales.QuotasPaceLegend()).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
					})
				})

				ui.Dynamic(func() {
					a.readAI()
					a.readGeneral()
					now := c.Now()
					winW := size.Get().Width
					wide := winW == 0 || winW >= 1080

					snap := aiquota.Snapshot{}
					if a.Quotas != nil {
						snap = *a.Quotas
					}
					ordered := a.visibleOrderedQuotas(snap)
					inactive := a.visibleInactiveQuotas(snap)
					var upcoming []aiquota.UpcomingReset
					for _, u := range snap.UpcomingResets(now) {
						if !a.IsQuotaHidden(u.Provider) {
							upcoming = append(upcoming, u)
						}
					}

					if len(ordered) == 0 && len(inactive) == 0 {
						a.quotasEmptyState()
						return
					}

					if len(ordered) == 0 {
						var uninstalled []aiquota.ProviderQuota
						for _, pq := range inactive {
							if !pq.Installed {
								uninstalled = append(uninstalled, pq)
							}
						}
						if wide && len(uninstalled) > 0 {
							ui.Row().Style(style.Gap(16), style.Align(style.Start)).Children(func() {
								ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(12)).Children(func() {
									a.quotasNoConnectedCard(inactive)
								})
								ui.Column().Style(style.Width(332), style.NoShrink(true), style.Gap(12)).Children(func() {
									a.quotasInactiveCard(uninstalled)
								})
							})
						} else {
							ui.Column().Style(style.Gap(14)).Children(func() {
								a.quotasNoConnectedCard(inactive)
								if len(uninstalled) > 0 {
									a.quotasInactiveCard(uninstalled)
								}
							})
						}
						return
					}

					filtered := a.filterAndSortQuotas(ordered, now)
					if wide {
						ui.Row().Style(style.Gap(16), style.Align(style.Start)).Children(func() {
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(12)).Children(func() {
								a.quotasProviderGrid(filtered, now, winW == 0 || winW >= 1180)
							})
							ui.Column().Style(style.Width(332), style.NoShrink(true), style.Gap(12)).Children(func() {
								a.quotasRightSidebar(upcoming, inactive, now)
							})
						})
					} else {
						ui.Column().Style(style.Gap(14)).Children(func() {
							a.quotasProviderGrid(filtered, now, false)
							a.quotasRightSidebar(upcoming, inactive, now)
						})
					}
				})
			})
		})
	})
}

func (a *App) quotasHiddenChip(openSig *ui.Signal[bool]) {
	label := func() string {
		a.readAI()
		a.readGeneral()
		return locales.QuotasHiddenButton(len(a.QuotaHidden))
	}
	chipBtn := ui.ButtonBase().Key("quotas-hidden-chip").Style(
		style.Direction(style.Horizontal), style.Gap(6), style.Height(controlHeight), style.Padding(0, 10),
		style.Radius(8), style.Align(style.Center), style.BorderWidth(1), style.BorderColor(pal.ControlBorder),
		style.Background(style.Palette.Background),
		style.Hover(style.Background(pal.Subtle)),
		style.When(openSig.Get, style.Background(pal.Subtle)),
		colorFade,
	).Label(label).OnClick(func() { openSig.Set(!openSig.Peek()) })
	chipBtn.Children(func() {
		ui.Icon(Icon("eye-off")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		ui.Text(label).Style(style.FontSize(12), style.TextColor(style.Palette.Text), style.SingleLine(true))
		ui.Icon(Icon("chevron-down")).Style(style.Width(12), style.Height(12), style.TextColor(pal.TextFaint), style.NoShrink(true))
	})
	styledPopover(chipBtn, openSig, func() {
		ui.Column().Style(style.Width(280), style.Gap(6)).Children(func() {
			ui.Text(locales.QuotasHiddenTitle()).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(style.Palette.Text))
			ui.Dynamic(func() {
				a.readAI()
				a.readGeneral()
				snap := aiquota.Snapshot{}
				if a.Quotas != nil {
					snap = *a.Quotas
				}
				for _, raw := range a.QuotaHidden {
					pid := aiquota.ProviderID(raw)
					name := quotaProviderLabel(snap, pid)
					ui.Row().Key("qhidden:"+raw).Style(style.Gap(8), style.Align(style.Center), style.Padding(4, 0), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
						quotaProviderLogo(pid, 15)
						ui.Text(name).Style(style.FontSize(12.5), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
						ui.Button(locales.QuotasShowProvider()).Key("show").Style(style.Height(24)).OnClick(func() {
							a.unhideQuotaProvider(pid)
						})
					})
				}
			})
		})
	})
}

func (a *App) quotasKPIStrip(
	snap aiquota.Snapshot,
	ordered []aiquota.ProviderQuota,
	upcoming []aiquota.UpcomingReset,
	shownCount, lowCount int,
) {
	c := ui.Current()

	hasConnected := len(ordered) > 0
	connDot := pal.TextFaint
	if hasConnected {
		connDot = style.Palette.Success
	}
	trayDot := pal.TextFaint
	trayVal := "0"
	traySub := locales.QuotasStatAfterSignIn()
	if hasConnected {
		trayDot = Accent
		trayVal = locales.QuotasStatInTrayValue(shownCount, len(ordered))
		traySub = locales.QuotasStatVisibleInPopover()
	}

	nextDot := pal.TextFaint
	nextVal := "—"
	nextSub := locales.QuotasStatNoReset()
	if len(upcoming) > 0 {
		nextDot = pal.Info
		u := upcoming[0]
		nextVal = formatQuotaResetShort(u.Window.ResetsAt.Sub(c.Now()))
		if u.Window.Group != "" {
			nextSub = u.Name + " · " + u.Window.Group
		} else {
			nextSub = u.Name
		}
	}

	lowSub := locales.QuotasStatRunningLowSub()
	lowDot := pal.TextFaint
	if lowCount > 0 {
		lowDot = style.Palette.Danger
	} else if hasConnected {
		lowSub = locales.QuotasStatAllHealthy()
	}

	visibleFound := 0
	for _, pq := range snap.Providers {
		if !a.IsQuotaHidden(pq.Provider) && (pq.Installed || pq.Status == aiquota.StatusOK) {
			visibleFound++
		}
	}

	kpiStrip(func() {
		kpiCard(connDot, locales.QuotasStatConnected(), strconv.Itoa(len(ordered)), locales.QuotasStatOfFound(visibleFound))
		kpiCard(trayDot, quotasStatInTray(), trayVal, traySub)
		kpiCard(nextDot, locales.QuotasStatNextReset(), nextVal, nextSub)
		kpiCard(lowDot, locales.QuotasStatRunningLow(), strconv.Itoa(lowCount), lowSub)
	})
}

func (a *App) quotasControlsRow(tabSig *ui.Signal[int], sortLabelSig *ui.Signal[string], sortOptions []string) {
	c := ui.Current()
	counts := func() (total, inTray, low int) {
		a.readAI()
		a.readGeneral()
		if a.Quotas == nil {
			return 0, 0, 0
		}
		now := c.Now()
		ordered := a.visibleOrderedQuotas(*a.Quotas)
		total = len(ordered)
		for _, pq := range ordered {
			if pq.HasRunningLow(now) {
				low++
			}
			if !a.isQuotaTrayHidden(pq.Provider) {
				inTray++
			}
		}
		return total, inTray, low
	}
	tabs := []struct {
		label string
		count func() int
	}{
		{locales.QuotasFilterAll(), func() int { t, _, _ := counts(); return t }},
		{quotasFilterInTray(), func() int { _, inTray, _ := counts(); return inTray }},
		{locales.QuotasFilterLow(), func() int { _, _, low := counts(); return low }},
	}

	ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
		seg := ui.SegmentedBase(tabSig)
		seg.Group.Key("quotas-filter").Style(style.Gap(2), style.Padding(2), style.Radius(8), style.Background(pal.Muted)).Children(func() {
			for i, tab := range tabs {
				idx := i
				cntFn := tab.count
				active := func() bool { return tabSig.Get() == idx }
				seg.Segment().Style(
					toolTabSegmentStyle,
					style.When(active, toolTabPillStyle, style.TextColor(style.Palette.Text)),
				).Label(tab.label).Children(func() {
					ui.Text(tab.label).Style(style.FontSize(12.5), style.SingleLine(true))
					ui.Text(func() string { return strconv.Itoa(cntFn()) }).Style(
						style.FontSize(11.5),
						style.TextColor(func() style.Color {
							if idx == 2 && cntFn() > 0 {
								return pal.DangerText
							}
							return pal.TextFaint
						}),
					).ContentTransition(numericTransition)
				})
			}
		})
		ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
		styledSelect(sortLabelSig, sortOptions).Style(style.Width(176))
	})
}

func (a *App) filterAndSortQuotas(ordered []aiquota.ProviderQuota, now time.Time) []aiquota.ProviderQuota {
	var out []aiquota.ProviderQuota
	for _, p := range ordered {
		switch a.quotasTab {
		case 1:
			if a.isQuotaTrayHidden(p.Provider) {
				continue
			}
		case 2:
			if !p.HasRunningLow(now) {
				continue
			}
		}
		out = append(out, p)
	}
	switch a.quotasSort {
	case 1: // Least remaining
		slices.SortStableFunc(out, func(x, y aiquota.ProviderQuota) int {
			lx, _ := x.MinLeft(now)
			ly, _ := y.MinLeft(now)
			if c := cmp.Compare(lx, ly); c != 0 {
				return c
			}
			return cmp.Compare(x.Name, y.Name)
		})
	case 2: // Soonest reset
		slices.SortStableFunc(out, func(x, y aiquota.ProviderQuota) int {
			rx, okx := x.NearestReset(now)
			ry, oky := y.NearestReset(now)
			switch {
			case okx && !oky:
				return -1
			case !okx && oky:
				return 1
			case okx && oky:
				if c := rx.ResetsAt.Compare(ry.ResetsAt); c != 0 {
					return c
				}
			}
			return cmp.Compare(x.Name, y.Name)
		})
	}
	return out
}

func (a *App) quotasProviderGrid(providers []aiquota.ProviderQuota, now time.Time, twoCol bool) {
	if len(providers) == 0 {
		if a.quotasTab == 0 {
			a.quotasEmptyState()
			return
		}
		ui.Column().Key("quotas-filter-empty").Style(style.Padding(28, 20), style.Radius(12), style.Background(style.Palette.
			Background), style.BorderWidth(1), style.BorderColor(pal.Divider), style.Align(style.Center), style.Justify(style.Center), style.Gap(6)).Children(func() {
			ui.Icon(Icon("gauge")).Style(style.Width(22), style.Height(22), style.TextColor(pal.TextFaint))
			ui.Text(locales.QuotasFilterEmptyTitle()).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
		})
		return
	}
	if !twoCol {
		for _, p := range providers {
			a.quotaProviderCard(p, now)
		}
		return
	}
	for i := 0; i < len(providers); i += 2 {
		ui.Row().Key("qrow-"+strconv.Itoa(i)).Style(style.Gap(12), style.Align(style.Stretch)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				a.quotaProviderCard(providers[i], now)
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				if i+1 < len(providers) {
					a.quotaProviderCard(providers[i+1], now)
				}
			})
		})
	}
}

func (a *App) quotaProviderCard(p aiquota.ProviderQuota, now time.Time) {
	isLow := p.HasRunningLow(now)
	inTray := !a.isQuotaTrayHidden(p.Provider)

	borderColor := pal.Line
	if isLow {
		borderColor = style.Palette.Danger
	}

	ui.Column().Key("qcard-"+string(p.Provider)).Style(style.Grow(1), style.Padding(16), style.Gap(14), style.Radius(12), style.Background(style.Palette.
		Background), style.BorderWidth(1), style.BorderColor(borderColor)).Children(func() {
		// Card header: logo + Name + plan/updated + [In tray / Hidden] toggle badge.
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			quotaProviderTile(p.Provider, 30)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Text(p.Name).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true))
					if p.IsStale(now) {
						tag := aiTag(locales.QuotasStaleBadge(), pal.WarningSoft, pal.WarningText)
						if p.TokenExpired {
							tag.Tooltip(locales.QuotasStatusExpired())
						}
					}
				})
				metaParts := []string{}
				if p.Plan != "" {
					metaParts = append(metaParts, p.Plan)
				}
				if !p.UpdatedAt.IsZero() && !p.SourceDateUnknown {
					metaParts = append(metaParts, quotaUpdatedShortText(p.UpdatedAt))
				}
				if len(metaParts) > 0 {
					ui.Text(strings.Join(metaParts, " · ")).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
				}
			})
			pillBg, pillHover, pillFg := pal.Subtle, pal.Muted, style.Palette.TextMuted
			pillIcon, pillText := "eye-off", locales.QuotasBadgeHidden()
			if inTray {
				pillBg, pillHover, pillFg = pal.AccentSoft, pal.AccentSoft.Alpha(0.85), pal.AccentInk
				pillIcon, pillText = "eye", quotasBadgeInTray()
			}
			pid := p.Provider
			nextVis := !inTray
			badge := ui.ButtonBase().Key("tray-toggle-"+string(pid)).Style(
				style.Width(26), style.Height(26), style.NoShrink(true), style.Radius(7),
				style.Align(style.Center), style.Justify(style.Center),
				style.Background(pillBg),
				style.Hover(style.Background(pillHover)),
				colorFade,
			).Label(pillText + " " + p.Name).Tooltip(pillText + " · " + quotasToggleTrayTooltip()).
				OnClick(func() { a.setQuotaTrayVisible(pid, nextVis) })
			badge.Children(func() {
				ui.Icon(Icon(pillIcon)).Style(style.Width(13), style.Height(13), style.TextColor(pillFg))
			})
			rowMenu(iconButton("ellipsis", locales.MoreActions()+" "+p.Name).Key("qmenu-"+string(pid)), func(m *ui.Menu) {
				if p.TokenExpired && a.canQuotaAuth(pid) {
					m.Item(locales.QuotasReauth()).Icon(menuIcon("log-in")).OnClick(func() {
						a.runQuotaAuth(pid)
					})
				}
				m.Item(locales.QuotasHideProvider()).Icon(menuIcon("eye-off")).OnClick(func() {
					a.hideQuotaProvider(pid)
				})
			})
		})

		if p.TokenExpired && a.canQuotaAuth(p.Provider) {
			pid := p.Provider
			ui.Row().Key("qreauth-"+string(pid)).Style(style.Padding(8, 10), style.Radius(8), style.Background(pal.WarningSoft), style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Icon(Icon("circle-alert")).Style(style.Width(13), style.Height(13), style.TextColor(pal.WarningText), style.NoShrink(true))
				ui.Text(locales.QuotasStatusExpired()).Style(style.FontSize(11.5), style.TextColor(pal.WarningText), style.Grow(1), style.MinWidth(0))
				ui.Button(locales.QuotasReauth()).Key("reauth-btn").Style(style.Height(26), style.Padding(0, 10)).OnClick(func() {
					a.runQuotaAuth(pid)
				})
			})
		}

		// Windows list (always ordered shorter cadence first: 5h -> daily -> weekly -> monthly).
		windows := aiquota.NormalizeWindows(p.Windows)
		ui.Column().Style(style.Gap(12)).Children(func() {
			for i, w := range windows {
				quotaWindowBlock(w, now, "qwin-"+strconv.Itoa(i))
			}
		})

		// Optional projection / extra usage / review count footer.
		var soonestRunsOut time.Time
		for _, w := range windows {
			if ro := w.RunsOutAt(now); !ro.IsZero() {
				if soonestRunsOut.IsZero() || ro.Before(soonestRunsOut) {
					soonestRunsOut = ro
				}
			}
		}
		if !soonestRunsOut.IsZero() {
			ui.Row().Style(style.Padding(8, 10), style.Radius(8), style.Background(pal.Subtle), style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Text(locales.QuotasRunsOutAtPace()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
				ui.Text("~"+formatQuotaResetShort(soonestRunsOut.Sub(now))).Style(style.Font(FontMono), style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.WarningText), style.SingleLine(true))
			})
		}
		if p.Credits != nil {
			val := ""
			switch {
			case p.Credits.Unlimited:
				val = locales.QuotasCreditsUnlimited()
			case p.Credits.UsedUSD != nil && p.Credits.LimitUSD != nil:
				val = fmt.Sprintf("$%.2f / $%.0f", *p.Credits.UsedUSD, *p.Credits.LimitUSD)
			case p.Credits.RemainingUSD != nil:
				val = fmt.Sprintf("$%.2f", *p.Credits.RemainingUSD)
			case p.Credits.UsedUSD != nil:
				val = fmt.Sprintf("$%.2f", *p.Credits.UsedUSD)
			}
			if val != "" {
				ui.Row().Style(style.Padding(8, 10), style.Radius(8), style.Background(pal.Subtle), style.Align(style.Center), style.Gap(8)).Children(func() {
					ui.Text(locales.QuotasExtraUsage()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
					ui.Text(val).Style(style.Font(FontMono), style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true))
				})
			}
		}
		if p.ReviewCount != nil {
			ui.Row().Style(style.Padding(8, 10), style.Radius(8), style.Background(pal.Subtle), style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Text(locales.QuotasReviewsCount(*p.ReviewCount)).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
			})
		}
	})
}

func quotaWindowBlock(w aiquota.QuotaWindow, now time.Time, key string) {
	left := w.EffectiveLeft(now)
	pace := w.PaceStatus(now)
	barColor, pctColor := quotaBarColors(nil, pal, w, now)

	valText := fmt.Sprintf("%.0f%%", math.Round(left))
	if w.DollarsUsed != nil && w.DollarsLimit != nil && *w.DollarsLimit > 0 {
		valText = fmt.Sprintf("$%.2f / $%.0f", *w.DollarsUsed, *w.DollarsLimit)
	}

	ui.Column().Key(key).Style(style.Gap(5)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(quotaWindowLabel(w)).Style(style.FontSize(12.5), style.FontWeight(500), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			ui.Text(valText).Style(style.Font(FontMono), style.FontSize(12.5), style.FontWeight(600), style.TextColor(pctColor), style.SingleLine(true)).ContentTransition(numericTransition)
		})

		expectedLeft, hasTick := w.TimeLeft(now)
		quotaProgressBar(left, expectedLeft, hasTick, barColor, 7)

		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			resetLabel := ""
			switch {
			case w.HasReset(now):
				resetLabel = locales.QuotasResetDone()
			case !w.ResetsAt.IsZero():
				resetLabel = locales.QuotasResetIn(formatQuotaResetShort(w.ResetsAt.Sub(now)))
				if at := formatQuotaResetAt(w.ResetsAt, now); at != "" {
					resetLabel += " · " + at
				}
			}
			ui.Text(resetLabel).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			if paceText, paceFg := quotaPaceBadge(nil, pal, pace); paceText != "" {
				ui.Text(paceText).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(paceFg), style.SingleLine(true))
			}
		})
	})
}

func quotaProgressBar(leftPct, expectedLeftPct float64, showTick bool, fillColor style.Color, height float32) {
	radius := height / 2
	ui.Row().Style(style.Height(height), style.Radius(radius), style.Background(pal.Line)).Children(func() {
		if leftPct > 0 {
			ui.Box().Style(style.Width(style.Percent(float32(min(max(leftPct, 0), 100)))), style.Height(height), style.Radius(radius), style.Background(fillColor), barMotion)
		}
		if showTick && expectedLeftPct > 2 && expectedLeftPct < 98 {
			ui.Box().Style(style.Position(style.Absolute), style.Left(style.Percent(float32(expectedLeftPct))), style.Top(-2), style.Width(2), style.Height(height+4), style.Radius(1), style.Background(style.Palette.TextMuted))
		}
	})
}

func quotaBarColors(_ *ui.Theme, pal Palette, w aiquota.QuotaWindow, now time.Time) (bar, text style.Color) {
	pace := w.PaceStatus(now)
	switch {
	case w.IsRunningLow(now) || w.IsExhausted(now):
		return style.Palette.Danger, pal.DangerText
	case w.IsWarning(now) || pace == aiquota.PaceFast:
		return style.Palette.Warning, pal.WarningText
	default:
		return style.Palette.Success, style.Palette.Text
	}
}

func quotaPaceBadge(_ *ui.Theme, pal Palette, pace aiquota.PaceKind) (string, style.Color) {
	switch pace {
	case aiquota.PaceSpare:
		return locales.QuotasPaceSpare(), pal.SuccessText
	case aiquota.PaceNormal:
		return locales.QuotasPaceNormal(), pal.TextFaint
	case aiquota.PaceFast:
		return locales.QuotasPaceFast(), pal.WarningText
	case aiquota.PaceLow:
		return locales.QuotasPaceLow(), pal.DangerText
	case aiquota.PaceExhausted:
		return locales.QuotasPaceExhausted(), pal.DangerText
	default:
		return "", pal.TextFaint
	}
}

func (a *App) quotasRightSidebar(
	upcoming []aiquota.UpcomingReset,
	inactive []aiquota.ProviderQuota,
	now time.Time,
) {
	// 1. "Upcoming resets" card.
	card(locales.QuotasRightUpcomingTitle(), locales.QuotasRightUpcomingSub(), nil, func() {
		if len(upcoming) == 0 {
			settingRow(locales.QuotasRightUpcomingEmpty(), "", nil)
			return
		}
		limit := min(len(upcoming), 6)
		for i := range limit {
			u := upcoming[i]
			left := u.Window.EffectiveLeft(now)
			bg, fg := pal.SuccessSoft, pal.SuccessText
			switch {
			case u.Window.IsRunningLow(now):
				bg, fg = pal.DangerSoft, pal.DangerText
			case u.Window.IsWarning(now):
				bg, fg = pal.WarningSoft, pal.WarningText
			}
			title := u.Name
			if u.Window.Group != "" {
				title = title + " · " + u.Window.Group
			}
			meta := quotaShortWindowLabel(u.Window) + " · " + formatQuotaResetShort(u.Window.ResetsAt.Sub(now))
			ui.Row().Key("reset-"+strconv.Itoa(i)).Style(style.MinHeight(44), style.Padding(6, 14), style.Gap(8), style.Align(style.Center), style.BorderColor(pal.Divider), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				quotaProviderLogo(u.Provider, 15)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					ui.Text(title).Style(style.FontSize(12.5), style.FontWeight(500), style.SingleLine(true))
					ui.Text(meta).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
				})
				aiTag(fmt.Sprintf("%.0f%%", math.Round(left)), bg, fg)
			})
		}
	})

	// 2. "Without active quota" card.
	a.quotasInactiveCard(inactive)
}

func (a *App) quotasInactiveCard(inactive []aiquota.ProviderQuota) {
	if len(inactive) == 0 {
		return
	}
	card(locales.QuotasRightInactiveTitle(), strconv.Itoa(len(inactive)), nil, func() {
		for _, p := range inactive {
			pid := p.Provider
			canAuth := (p.Installed || p.Status == aiquota.StatusExpired || p.Status == aiquota.StatusSignedOut) && a.canQuotaAuth(pid)
			authLabel := locales.QuotasSignIn()
			if p.Status == aiquota.StatusExpired {
				authLabel = locales.QuotasReauth()
			}
			ui.Row().Key("inact-"+string(pid)).Style(style.MinHeight(44), style.Padding(6, 14), style.Gap(8), style.Align(style.Center), style.BorderColor(pal.Divider), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				quotaProviderLogo(pid, 15)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					ui.Text(p.Name).Style(style.FontSize(12.5), style.FontWeight(500), style.SingleLine(true))
					ui.Text(quotaInactiveReason(p.Status)).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
				})
				if canAuth {
					iconButtonTip("log-in", authLabel+" "+p.Name, authLabel).OnClick(func() {
						a.runQuotaAuth(pid)
					})
				}
				iconButtonTip("eye-off", locales.QuotasHideProvider()+" "+p.Name, locales.QuotasHideProvider()).
					OnClick(func() {
						a.hideQuotaProvider(pid)
					})
			})
		}
	})
}

func (a *App) quotasNoConnectedCard(inactive []aiquota.ProviderQuota) {
	var installed []aiquota.ProviderQuota
	for _, p := range inactive {
		if p.Installed {
			installed = append(installed, p)
		}
	}
	ui.Column().Key("quotas-no-connected").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		ui.Column().Style(style.Padding(24, 24, 18, 24), style.Gap(10)).Children(func() {
			ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Width(36), style.Height(36), style.Radius(10), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
					ui.Icon(Icon("gauge")).Style(style.Width(18), style.Height(18), style.TextColor(pal.TextFaint))
				})
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(locales.QuotasNoConnectedTitle()).Style(style.FontSize(15), style.FontWeight(600))
					ui.Text(locales.QuotasNoConnectedBody()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				})
			})
		})
		if len(installed) > 0 {
			ui.Row().Style(style.Padding(8, 20), style.Background(style.Palette.Background), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(strings.ToUpper(locales.QuotasDetectedSection())).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
			})
			for _, p := range installed {
				pid := p.Provider
				authLabel := locales.QuotasSignIn()
				if p.Status == aiquota.StatusExpired {
					authLabel = locales.QuotasReauth()
				}
				ui.Row().Key("detected-"+string(pid)).Style(style.MinHeight(48), style.Padding(8, 20), style.Gap(10), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
					quotaProviderTile(pid, 28)
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
						ui.Text(p.Name).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true))
						ui.Text(quotaInactiveReason(p.Status)).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
					})
					if a.canQuotaAuth(pid) {
						ui.Button(authLabel).Key("det-auth-"+string(pid)).Style(style.Height(28), style.Padding(0, 10), style.NoShrink(true)).OnClick(func() {
							a.runQuotaAuth(pid)
						})
					}
					iconButtonTip("eye-off", locales.QuotasHideProvider()+" "+p.Name, locales.QuotasHideProvider()).
						OnClick(func() {
							a.hideQuotaProvider(pid)
						})
				})
			}
		}
		ui.Row().Style(style.Padding(12, 20), style.Gap(8), style.Align(style.Center), style.Background(style.Palette.Background), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Icon(Icon("shield")).Style(style.Width(13), style.Height(13), style.TextColor(pal.TextFaint), style.NoShrink(true))
			ui.Text(locales.QuotasLocalOnlyNote()).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
		})
	})
}

func (a *App) quotasEmptyState() {
	ui.Column().Key("quotas-empty").Style(style.Padding(40, 28), style.Radius(12), style.Background(style.Palette.
		Background), style.BorderWidth(1), style.BorderColor(pal.Divider), style.Align(style.Center), style.Justify(style.Center), style.Gap(8)).Children(func() {
		ui.Icon(Icon("gauge")).Style(style.Width(28), style.Height(28), style.TextColor(pal.TextFaint))
		ui.Text(locales.QuotasEmptyTitle()).Style(style.FontSize(15), style.FontWeight(600), style.TextAlign(style.Center))
		ui.Text(locales.QuotasEmptyBody()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.TextAlign(style.Center), style.MaxWidth(520))
	})
}

// --- Shared formatting helpers (used by /ai/quotas, TrayPopoverView, and OS notifications) ---

// QuotaWindowDisplayName returns a localized human-readable label for w.
func QuotaWindowDisplayName(w aiquota.QuotaWindow) string {
	return quotaWindowLabel(w)
}

func quotaWindowLabel(w aiquota.QuotaWindow) string {
	if w.Label != "" {
		return w.Label
	}
	if w.Group != "" {
		return w.Group + " · " + quotaShortWindowLabel(w)
	}
	switch w.Kind {
	case aiquota.WindowSession:
		if w.Model != "" {
			return w.Model + " · " + locales.QuotasWindowShort5h()
		}
		return locales.QuotasWindowSession()
	case aiquota.WindowDaily:
		if w.Model != "" {
			return w.Model + " · " + locales.QuotasWindowShortDaily()
		}
		return locales.QuotasWindowDaily()
	case aiquota.WindowWeekly:
		if w.Model != "" {
			return locales.QuotasWindowWeeklyModel(w.Model)
		}
		return locales.QuotasWindowWeekly()
	case aiquota.WindowMonthly:
		if w.Model != "" {
			return w.Model + " · " + locales.QuotasWindowShortMonth()
		}
		return locales.QuotasWindowMonthly()
	case aiquota.WindowCredits:
		return locales.QuotasWindowCredits()
	default:
		return string(w.Kind)
	}
}

func quotaShortWindowLabel(w aiquota.QuotaWindow) string {
	if w.Model != "" && w.Kind != aiquota.WindowWeekly {
		return w.Model
	}
	switch w.Kind {
	case aiquota.WindowSession:
		return locales.QuotasWindowShort5h()
	case aiquota.WindowDaily:
		return locales.QuotasWindowShortDaily()
	case aiquota.WindowWeekly:
		return locales.QuotasWindowShortWeek()
	case aiquota.WindowMonthly:
		return locales.QuotasWindowShortMonth()
	case aiquota.WindowCredits:
		return locales.QuotasWindowCredits()
	default:
		return string(w.Kind)
	}
}

func quotaInactiveReason(s aiquota.Status) string {
	switch s {
	case aiquota.StatusSignedOut:
		return locales.QuotasStatusSignedOut()
	case aiquota.StatusAPIKey:
		return locales.QuotasStatusAPIKey()
	case aiquota.StatusExpired:
		return locales.QuotasStatusExpired()
	case aiquota.StatusUnavailable:
		return locales.QuotasStatusUnavailable()
	default:
		return locales.QuotasStatusNoData()
	}
}

func formatQuotaResetShort(d time.Duration) string {
	if d <= 0 {
		return locales.QuotasDurMin(0)
	}
	if d >= 48*time.Hour {
		days := int(math.Round(d.Hours() / 24))
		return locales.QuotasDurDays(days)
	}
	totalMins := int(math.Round(d.Minutes()))
	h := totalMins / 60
	m := totalMins % 60
	if h == 0 {
		return locales.QuotasDurMin(max(m, 1))
	}
	if m == 0 {
		return locales.QuotasDurHours(h)
	}
	return locales.QuotasDurHoursMin(h, m)
}

// formatQuotaResetAt formats a future reset timestamp as local "HH:MM" when
// within 24 hours, or as a compact localized month-day date ("Dec 2" / "2 дек.")
// when 24 hours or further away.
func formatQuotaResetAt(resetsAt, now time.Time) string {
	if resetsAt.IsZero() || !resetsAt.After(now) {
		return ""
	}
	local := resetsAt.Local()
	if resetsAt.Sub(now) < 24*time.Hour {
		return local.Format("15:04")
	}
	return locales.AgoOn(local)
}

func quotaUpdatedText(at time.Time) string {
	ago := windowNow().Sub(at)
	if ago < time.Minute {
		return locales.QuotasUpdatedJustNow()
	}
	if ago < time.Hour {
		return locales.QuotasUpdatedMinAgo(int(ago / time.Minute))
	}
	return locales.QuotasUpdatedHoursAgo(int(ago / time.Hour))
}

func quotaUpdatedShortText(at time.Time) string {
	ago := windowNow().Sub(at)
	if ago < time.Minute {
		return locales.QuotasUpdatedShortJustNow()
	}
	if ago < time.Hour {
		return locales.QuotasUpdatedShortMinAgo(int(ago / time.Minute))
	}
	return locales.QuotasUpdatedShortHoursAgo(int(ago / time.Hour))
}
