package ui

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/catalog"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

type setupCatData struct {
	info  setupCatInfo
	all   []catalog.Entry
	avail []catalog.Entry
	have  []catalog.Entry
	total int
}

func (a *App) setupChoiceData() (ops.Setup, bool, string, []setupCatData, []catalog.Entry, int) {
	in := a.setupInput()
	wizard := a.setupWizard()
	query := strings.ToLower(strings.TrimSpace(a.setup.query))
	offers := a.setupAllOffers(in)
	var cats []setupCatData
	totalVisible := 0
	for _, info := range setupCategories {
		cd := setupCatData{info: info}
		for _, e := range offers {
			if setupCategory(e) != info.cat {
				continue
			}
			cd.all = append(cd.all, e)
			h := a.setupHave(e.ID)
			if h {
				cd.total++
			}
			if !wizard && a.setup.filter != 0 && (a.setup.filter == 2) != h {
				continue
			}
			if query != "" && !setupMatches(e, query) {
				continue
			}
			if h {
				cd.have = append(cd.have, e)
			} else {
				cd.avail = append(cd.avail, e)
			}
		}
		totalVisible += len(cd.avail) + len(cd.have)
		cats = append(cats, cd)
	}
	var baseRows []catalog.Entry
	for _, e := range a.setupOffers(in, catalog.Base) {
		h := a.setupHave(e.ID)
		if !wizard && a.setup.filter != 0 && (a.setup.filter == 2) != h {
			continue
		}
		if query != "" && !setupMatches(e, query) {
			continue
		}
		baseRows = append(baseRows, e)
	}
	return in, wizard, query, cats, baseRows, totalVisible
}

type setupFilterCounts struct {
	have, total int
}

// setupCatalogPage renders the Install catalog with pinned status filters,
// search, and category chips above a full-height catalog working island beside
// the selection queue, foundation, and set cards.
func (a *App) setupCatalogPage() {
	filterSig := boundSignal(func() int {
		a.readGeneral()
		return a.setup.filter
	}, func(v int) {
		a.setup.filter = v
		a.Notify()
	})
	querySig := boundSignal(func() string {
		a.readGeneral()
		return a.setup.query
	}, func(v string) {
		a.setup.query = v
		a.Notify()
	})
	isNarrow := narrowReader()

	topControls := func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(isNarrow)).Children(func() {
			ui.DynamicOn(func() setupFilterCounts {
				a.readSnap()
				a.readGeneral()
				have, total := a.setupCounts()
				return setupFilterCounts{have: have, total: total}
			}, func(fc setupFilterCounts) {
				segments("install-filter", filterSig, []segment{
					{locales.InstallFilterAll(), strconv.Itoa(fc.total)},
					{locales.InstallFilterMissing(), strconv.Itoa(fc.total - fc.have)},
					{locales.InstallFilterHave(), strconv.Itoa(fc.have)},
				})
			})
			ui.Box().Style(style.Grow(1), style.Height(1))
			in := ui.SearchField(querySig)
			ui.Effect(func() {
				a.readSnap()
				a.readGeneral()
				_, total := a.setupCounts()
				in.Placeholder(locales.InstallSearchAllPlaceholder(total))
			})
			in.Key("install-filter-search").Ref(&a.filterField).Style(style.Height(controlHeight), style.Width(290))
		})
		ui.DynamicOn(func() string {
			a.readGeneral()
			return a.setup.setNotice
		}, func(notice string) {
			if notice != "" {
				toolNote(notice)
			}
		})
		ui.Show(func() bool {
			a.readSnap()
			a.readGeneral()
			_, _, _, _, _, totalVisible := a.setupChoiceData()
			return totalVisible > 0
		}, func() {
			a.setupCategoryBar()
		})
	}
	sideCards := func(in ops.Setup, baseRows []catalog.Entry, wizard bool) {
		a.setupQueueCard(in, wizard)
		if len(baseRows) > 0 {
			a.setupBaseCard(in, baseRows, wizard)
		}
		if !wizard && (a.hasBlueprintDialogs() || a.SaveSet != nil || a.OpenSet != nil) {
			a.setupSetCard()
		}
	}
	ui.Column().Style(
		style.Grow(1), style.MinHeight(0), style.Gap(14),
		style.Padding(func() style.Edges {
			if isNarrow() {
				return style.Pad(20, 28, 0, 28)
			}
			return style.Pad(20, 28, 24, 28)
		}),
	).Children(func() {
		ui.Column().Style(style.NoShrink(true), style.Gap(12)).Children(topControls)
		ui.Show(isNarrow, func() {
			a.canvasScroll("setup-narrow-scroll", func() {
				ui.Column().Style(style.Gap(14), style.Padding(0, 0, 24, 0)).Children(func() {
					ui.Dynamic(func() {
						a.readSnap()
						a.readGeneral()
						in, wizard, query, cats, baseRows, totalVisible := a.setupChoiceData()
						if totalVisible == 0 && len(baseRows) == 0 {
							if query != "" {
								cardNote(locales.NothingMatches())
							} else {
								cardNote(locales.InstallNothingHere())
							}
							return
						}
						a.setupCatalogSections(in, cats, wizard, query)
						sideCards(in, baseRows, wizard)
					})
				})
			})
		}, func() {
			hasAny := ui.NewMemo(func() bool {
				a.readSnap()
				a.readGeneral()
				_, _, _, _, baseRows, totalVisible := a.setupChoiceData()
				return totalVisible > 0 || len(baseRows) > 0
			})
			ui.Show(hasAny.Get, func() {
				ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Gap(18), style.Align(style.Stretch)).Children(func() {
					a.canvasScroll("setup-catalog-scroll", func() {
						ui.Column().Style(style.Gap(12)).Children(func() {
							ui.Dynamic(func() {
								a.readSnap()
								a.readGeneral()
								in, wizard, query, cats, _, _ := a.setupChoiceData()
								a.setupCatalogSections(in, cats, wizard, query)
							})
						})
					})
					ui.ScrollView().Key("setup-side-scroll").Style(style.Width(320), style.NoShrink(true), style.MinHeight(0)).Children(func() {
						ui.Column().Style(style.Gap(12)).Children(func() {
							ui.Dynamic(func() {
								a.readSnap()
								a.readGeneral()
								in, wizard, _, _, baseRows, _ := a.setupChoiceData()
								sideCards(in, baseRows, wizard)
							})
						})
					})
				})
			}, func() {
				ui.Dynamic(func() {
					a.readGeneral()
					if strings.TrimSpace(a.setup.query) != "" {
						cardNote(locales.NothingMatches())
					} else {
						cardNote(locales.InstallNothingHere())
					}
				})
			})
		})
	})
}

// setupChoiceView is step 1 of the wizard: categorized catalog beside the
// selection queue and foundation card.
func (a *App) setupChoiceView() {
	ui.DynamicOn(func() string {
		a.readGeneral()
		return a.setup.setNotice
	}, func(notice string) {
		if notice != "" {
			toolNote(notice)
		}
	})
	hasAny := ui.NewMemo(func() bool {
		a.readSnap()
		a.readGeneral()
		_, _, _, _, baseRows, totalVisible := a.setupChoiceData()
		return totalVisible > 0 || len(baseRows) > 0
	})
	ui.Show(hasAny.Get, func() {
		ui.Show(func() bool {
			a.readSnap()
			a.readGeneral()
			_, _, _, _, _, totalVisible := a.setupChoiceData()
			return totalVisible > 0
		}, func() {
			a.setupCategoryBar()
		})
		columns(12, func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.readGeneral()
				in, wizard, query, cats, _, _ := a.setupChoiceData()
				a.setupCatalogSections(in, cats, wizard, query)
			})
		}, func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.readGeneral()
				in, wizard, _, _, baseRows, _ := a.setupChoiceData()
				a.setupQueueCard(in, wizard)
				if len(baseRows) > 0 {
					a.setupBaseCard(in, baseRows, wizard)
				}
				if !wizard && (a.hasBlueprintDialogs() || a.SaveSet != nil || a.OpenSet != nil) {
					a.setupSetCard()
				}
			})
		})
	}, func() {
		ui.Dynamic(func() {
			a.readGeneral()
			if strings.TrimSpace(a.setup.query) != "" {
				cardNote(locales.NothingMatches())
			} else {
				cardNote(locales.InstallNothingHere())
			}
		})
	})
}

func (a *App) setupCatalogSections(in ops.Setup, cats []setupCatData, wizard bool, query string) {
	shown := 0
	for _, cd := range cats {
		if query == "" && a.setup.cat != catAll && cd.info.cat != a.setup.cat {
			continue
		}
		if len(cd.avail) == 0 && len(cd.have) == 0 {
			continue
		}
		a.setupCategoryCard(in, cd, wizard, query)
		shown++
	}
	if shown == 0 {
		if query != "" {
			cardNote(locales.NothingMatches())
		} else {
			cardNote(locales.InstallNothingHere())
		}
	}
}

// setupCategoryBar draws single-line scrollable pill filter chips for the catalog's categories.
func (a *App) setupCategoryBar() {
	catScroll := a.setupCatScroll()
	catCount := func(cat installCat) int {
		a.readSnap()
		a.readGeneral()
		_, _, _, cats, _, _ := a.setupChoiceData()
		for _, cd := range cats {
			if cd.info.cat == cat {
				return len(cd.avail) + len(cd.have)
			}
		}
		return 0
	}
	chipFor := func(cat installCat, icon, label string, hasCount bool) {
		on := func() bool {
			a.readGeneral()
			return a.setup.cat == cat
		}
		textColor := func() style.Color {
			if on() {
				return style.Palette.Background
			}
			return style.Palette.Text
		}
		faintColor := func() style.Color {
			if on() {
				return style.Palette.Background.Alpha(0.6)
			}
			return pal.TextFaint
		}
		b := ui.ButtonBase().Key("install-cat:"+strconv.Itoa(int(cat))).Style(
			style.Gap(6), style.Padding(5, 10, 5, 9), style.Radius(13), style.Align(style.Center), style.NoShrink(true), style.BorderWidth(1),
			style.Background(style.Palette.Background),
			style.BorderColor(pal.ControlBorder),
			style.Hover(style.Background(pal.Subtle)),
			style.When(on, style.Background(style.Palette.Text), style.BorderColor(style.Palette.Text)),
		).Label(label)
		b.Children(func() {
			if icon != "" {
				ui.Icon(mustIcon(icon)).Style(style.Width(13), style.Height(13), style.TextColor(textColor))
			}
			ui.Text(label).Style(style.FontSize(12), style.TextColor(textColor), style.SingleLine(true))
			if hasCount {
				ui.Show(func() bool { return catCount(cat) > 0 }, func() {
					ui.Text(func() string {
						return strconv.Itoa(catCount(cat))
					}).Style(style.FontSize(11), style.TextColor(faintColor), style.SingleLine(true))
				})
			}
		})
		b.OnClick(func() {
			a.setup.cat = cat
			a.Notify()
		})
	}
	scrollBtn := func(key, iconName, label string, enabled func() bool, delta float32) {
		b := ui.ButtonBase().Key(key).Group().Style(
			style.Width(24), style.Height(24), style.Radius(12), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
			style.BorderWidth(1), style.BorderColor(pal.ControlBorder), style.Background(style.Palette.Background),
			style.Hover(style.Background(pal.Subtle)),
		).Label(label).Disabled(func() bool { return !enabled() }).OnClick(func() {
			if enabled() {
				next := min(max(catScroll.X()+delta, 0), catScroll.MaxX())
				catScroll.ScrollTo(next, 0, ui.Smooth)
			}
		})
		b.Children(func() {
			ui.Icon(Icon(iconName)).Style(
				style.Width(13), style.Height(13),
				style.TextColor(func() style.Color {
					if !enabled() {
						return pal.TextFaint.Alpha(0.5)
					}
					return style.Palette.TextMuted
				}),
				style.GroupHover(style.TextColor(style.Palette.Text)),
			)
		})
	}
	overflow := func() bool { return catScroll.MaxX() > 0.5 }
	canLeft := func() bool { return catScroll.X() > 0.5 }
	canRight := func() bool { return catScroll.X() < catScroll.MaxX()-0.5 }
	ui.Row().Key("install-cat-bar").Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
		ui.Show(overflow, func() {
			scrollBtn("install-cat-prev", "chevron-left", locales.InstallCatScrollLeft(), canLeft, -180)
		})
		ui.ScrollView().Key("install-cat-scroll").Scrollbars(false).TrackScroll(catScroll).
			Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1), style.MinWidth(0)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				chipFor(catAll, "", locales.TabAll(), false)
				for _, info := range setupCategories {
					ci := info
					ui.Show(func() bool {
						return catCount(ci.cat) > 0 || a.setup.cat == ci.cat
					}, func() {
						chipFor(ci.cat, ci.icon, ci.chip(), true)
					})
				}
			})
		})
		ui.Show(overflow, func() {
			scrollBtn("install-cat-next", "chevron-right", locales.InstallCatScrollRight(), canRight, 180)
		})
	})
}

func (a *App) setupCategoryCard(in ops.Setup, cd setupCatData, wizard bool, query string) {
	aside := locales.SetupHaveOf(cd.total, len(cd.all))
	cat := cd.info.cat
	// Collapse only when viewing all categories without search and more than
	// a couple of available tools would sit behind "N more".
	collapse := query == "" && a.setup.cat == catAll && !a.setup.more[cat] && (wizard || a.setup.filter == 0) && len(cd.avail) > setupFeatured+2
	rows := func() {
		var more []string
		for i, e := range cd.avail {
			_, system := a.setupSystemCopy(e.ID)
			if !collapse || i < setupFeatured || system || a.setupChosen(e.ID) {
				a.setupRow(in, e)
			} else {
				more = append(more, setupTitle(e.ID))
			}
		}
		if len(more) > 0 {
			b := ui.ButtonBase().Key("setup-more:"+strconv.Itoa(int(cat))).Style(style.Width(style.Fill), style.Gap(12), style.Padding(9, 14), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).
				Label(locales.SetupShowMore()).OnClick(func() {
				if a.setup.more == nil {
					a.setup.more = map[installCat]bool{}
				}
				a.setup.more[cat] = true
				a.Notify()
			})
			b.Style(style.Hover(style.Background(pal.RowHover)))
			b.Children(func() {
				ui.Box().Style(style.Width(28), style.Height(28), style.NoShrink(true), style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
					ui.Icon(Icon("plus")).Style(style.Width(13), style.Height(13), style.TextColor(pal.TextFaint))
				})
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					ui.Text(locales.SetupMore(len(more))).Style(style.FontSize(13), style.SingleLine(true))
					clipped(strings.Join(more, ", ")).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
				})
				ui.Text(locales.SetupShowMore()).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
			})
		}
		if len(cd.have) == 0 {
			return
		}
		// On the "All" tab of the catalog without search, collapse installed
		// tools into one calm summary row so green pills do not interleave
		// with switches.
		compactHave := !wizard && a.setup.filter == 0 && query == ""
		if compactHave && !a.setup.showHave[cat] {
			a.setupInstalledSummaryRow(cat, cd.have)
			return
		}
		if compactHave {
			a.setupInstalledExpandedHeader(cat, len(cd.have))
		}
		for _, e := range cd.have {
			a.setupRow(in, e)
		}
	}
	setupGroupCard(cd.info.icon, cd.info.title(), aside, rows)
}

func (a *App) setupInstalledSummaryRow(cat installCat, have []catalog.Entry) {
	var names []string
	limit := min(len(have), 3)
	for _, e := range have[:limit] {
		label := setupTitle(e.ID)
		if found, r := a.setupResult(e.ID); r != checkMissing && found.Version != "" {
			label += " " + found.Version
		}
		names = append(names, label)
	}
	summary := strings.Join(names, ", ")
	if len(have) > limit {
		summary += " +" + strconv.Itoa(len(have)-limit)
	}
	b := ui.ButtonBase().Key("setup-have-show:"+strconv.Itoa(int(cat))).Style(style.Width(style.Fill), style.Gap(8), style.Padding(9, 14), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).
		Label(locales.InstallAlreadyHave(len(have), summary)).OnClick(func() {
		if a.setup.showHave == nil {
			a.setup.showHave = map[installCat]bool{}
		}
		a.setup.showHave[cat] = true
		a.Notify()
	})
	b.Style(style.Background(style.Palette.Background), style.Hover(style.Background(pal.RowHover)))
	b.Children(func() {
		ui.Icon(Icon("circle-check")).Style(style.Width(13), style.Height(13), style.NoShrink(true), style.TextColor(style.Palette.Success))
		clipped(locales.InstallAlreadyHave(len(have), summary)).Style(style.Grow(1), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
		ui.Text(locales.SetupShowMore()).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
	})
}

func (a *App) setupInstalledExpandedHeader(cat installCat, count int) {
	ui.Row().Style(style.Gap(8), style.Padding(6, 14), style.Align(style.Center), style.Background(style.Palette.Background), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Text(strings.ToUpper(locales.InstallFilterHave())+" · "+strconv.Itoa(count)).Style(style.Grow(1), style.FontSize(10.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
		ui.ButtonBase().Key("setup-have-hide:" + strconv.Itoa(int(cat))).Label(locales.InstallHide()).OnClick(func() {
			if a.setup.showHave != nil {
				a.setup.showHave[cat] = false
				a.Notify()
			}
		}).Children(func() {
			ui.Text(locales.InstallHide()).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
		})
	})
}

// setupQueueCard shows the user's current selection on the right side along
// with any dependencies Hearth will install automatically first.
func (a *App) setupQueueCard(in ops.Setup, wizard bool) {
	c := ui.Current()
	parts := in.Parts()
	var explicit, autoDeps []ops.SetupPart
	for _, p := range parts {
		e, _ := catalog.Find(p.Tool)
		requiredBase := wizard && e.Group == catalog.Base
		if !requiredBase && a.setupChosen(p.Tool) && !a.setupHave(p.Tool) {
			explicit = append(explicit, p)
		} else {
			autoDeps = append(autoDeps, p)
		}
	}
	aside := ""
	if len(parts) > 0 {
		aside = strconv.Itoa(len(parts))
	}
	setupGroupCard("lucide/download", locales.InstallQueueTitle(), aside, func() {
		if len(explicit) == 0 && len(autoDeps) == 0 {
			ui.Row().Style(style.Padding(10, 14, 12, 14), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(locales.InstallNoteNone()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
			return
		}
		for _, p := range explicit {
			id := p.Tool
			title := setupTitle(id)
			tv := a.setupTargetVersion(id, p.Method, c.Now())
			ui.Row().Key("queue:"+id).Style(style.Gap(8), style.Padding(7, 10, 7, 14), style.MinHeight(38), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				iconOrLogo(setupToolIcon(id), 15, style.Palette.TextMuted)
				clipped(title).Style(style.Grow(1), style.FontSize(12.5))
				if tv != "" {
					ui.Text(tv).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
				}
				rm := ui.ButtonBase().Key("queue-rm:"+id).Style(style.Width(22), style.Height(22), style.NoShrink(true), style.Radius(6), style.Align(style.Center), style.Justify(style.Center)).
					Label(locales.InstallQueueRemove(title)).OnClick(func() {
					if a.setup.choice == nil {
						a.setup.choice = map[string]bool{}
					}
					a.setup.choice[id] = false
					delete(a.setup.packages, id)
					delete(a.setup.versions, id)
					a.Notify()
				})
				rm.Style(style.Hover(style.Background(pal.Muted)))
				rm.Children(func() {
					ui.Icon(Icon("x")).Style(style.Width(12), style.Height(12), style.TextColor(pal.TextFaint))
				})
			})
		}
		if len(autoDeps) > 0 {
			ui.Row().Style(style.Padding(6, 14), style.Background(style.Palette.Background), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(strings.ToUpper(locales.InstallQueueDeps())).Style(style.FontSize(10), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
			})
			for _, p := range autoDeps {
				id := p.Tool
				ui.Row().Key("queue-dep:"+id).Style(style.Gap(8), style.Padding(6, 14), style.MinHeight(32), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
					iconOrLogo(setupToolIcon(id), 14, pal.TextFaint)
					clipped(setupTitle(id)).Style(style.Grow(1), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				})
			}
		}
		note := ""
		if wizard {
			note = locales.SetupChoiceNote(len(parts))
		} else if len(explicit) > 0 {
			names := make([]string, len(explicit))
			for i, p := range explicit {
				names[i] = setupTitle(p.Tool)
			}
			note = locales.InstallNote(len(explicit), strings.Join(names, ", "))
		}
		if note != "" {
			ui.Row().Style(style.Padding(9, 14), style.Background(style.Palette.Background), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(note).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
			})
		}
	})
}

// setupBaseCard renders the compact foundation card (Homebrew, mise) in the
// side column without multi-line descriptions.
func (a *App) setupBaseCard(in ops.Setup, rows []catalog.Entry, wizard bool) {
	setupGroupCard("lucide/layers", locales.SetupBase(), "", func() {
		for _, e := range rows {
			a.setupBaseRow(in, e, wizard)
		}
	})
}

func (a *App) setupBaseRow(in ops.Setup, e catalog.Entry, wizard bool) {
	have := a.setupHave(e.ID)
	var methods []catalog.Method
	for _, m := range e.On(goos) {
		if in.Usable(m) {
			methods = append(methods, m)
		}
	}
	if len(methods) == 0 && !have {
		return
	}
	via := ""
	if len(methods) > 0 {
		via = locales.SetupVia(managerTitle(methods[0]))
	}
	if have {
		version, caption := "", ""
		if found, r := a.setupResult(e.ID); r != checkMissing {
			version = found.Version
			caption = tilde(found.Path, a.Home)
		}
		path := setupToolPath(e.ID)
		drawBody := func() {
			setupToolTile(e.ID, 26, false, true)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
				ui.Text(setupTitle(e.ID)).Style(style.FontSize(13), style.SingleLine(true))
				if caption != "" {
					clipped(caption).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
				}
			})
			short, _, trimmed := strings.Cut(version, "-")
			label := locales.InstalledPlain()
			if short != "" {
				label = locales.InstalledVersion(short)
			}
			tag := chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, label)
			if trimmed {
				tag.Tooltip(locales.InstalledVersion(version))
			}
			if path != "" {
				ui.Icon(Icon("chevron-right")).Style(style.Width(13), style.Height(13), style.NoShrink(true), style.TextColor(pal.TextFaint))
			}
		}
		if path != "" {
			b := ui.ButtonBase().Key("setup:"+e.ID).Style(style.Width(style.Fill), style.Gap(10), style.Padding(9, 12, 9, 14), style.MinHeight(46), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).
				Label(locales.InstallOpenTool(setupTitle(e.ID))).OnClick(func() { a.router.Push(path) })
			b.Style(style.Hover(style.Background(pal.RowHover)))
			b.Children(drawBody)
			return
		}
		ui.Row().Key("setup:"+e.ID).Style(style.Gap(10), style.Padding(9, 14), style.MinHeight(46), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(drawBody)
		return
	}
	on := a.setupChosen(e.ID)
	row := ui.Row().Key("setup:"+e.ID).Style(style.Gap(10), style.Padding(9, 14), style.MinHeight(48), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0))
	if !wizard && on {
		row.Style(style.Background(pal.AccentSoft.Alpha(0.45)))
	}
	row.Children(func() {
		if !wizard {
			onSig := ui.NewSignal(on)
			ui.Checkbox(onSig, "").Key("on").Label(locales.InstallNamed(setupTitle(e.ID))).OnChange(func() {
				if a.setup.choice == nil {
					a.setup.choice = map[string]bool{}
				}
				a.setup.choice[e.ID] = onSig.Peek()
				a.Notify()
			})
		}
		setupToolTile(e.ID, 26, !wizard && on, false)
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
				ui.Text(setupTitle(e.ID)).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true))
				if via != "" {
					clipped("· "+via).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
				}
			})
			if !wizard {
				ui.Text(locales.InstallQueueAutoHint()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			}
		})
		if wizard {
			ui.Text(locales.SetupRequired()).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
		}
	})
}

// setupSetCard surfaces Blueprint export/import (or legacy hearth-set.json
// when Blueprint dialogs are not wired) in the side column.
func (a *App) setupSetCard() {
	if a.hasBlueprintDialogs() {
		setupGroupCard("lucide/sliders-horizontal", locales.BlueprintCardTitle(), "", func() {
			ui.Column().Style(style.Gap(10), style.Padding(10, 14, 12, 14), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(locales.BlueprintCardCaption()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
				ui.Row().Style(style.Gap(8), style.Width(style.Fill)).Children(func() {
					if a.SaveBlueprint != nil {
						label := locales.BlueprintCardExport()
						ui.Button("").Key("bp-card-export").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(controlHeight), style.Padding(0, 10)).Label(label).Tooltip(locales.BlueprintExport()).
							Disabled(a.Snapshot == nil).OnClick(a.openBlueprintExport).Children(func() {
							ui.Icon(Icon("download")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
							ui.Text(label).Style(style.FontSize(12.5), style.SingleLine(true))
						})
					}
					if a.OpenBlueprint != nil {
						label := locales.BlueprintCardImport()
						ui.Button("").Key("bp-card-import").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(controlHeight), style.Padding(0, 10)).Label(label).Tooltip(locales.BlueprintImport()).
							OnClick(a.openBlueprintImport).Children(func() {
							ui.Icon(Icon("folder-open")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
							ui.Text(label).Style(style.FontSize(12.5), style.SingleLine(true))
						})
					}
				})
			})
		})
		return
	}
	setupGroupCard("lucide/sliders-horizontal", locales.InstallSetTitle(), "", func() {
		ui.Column().Style(style.Gap(10), style.Padding(10, 14, 12, 14), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Text(locales.InstallSetCaption()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
			ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
				if a.SaveSet != nil {
					ui.Button(locales.SetSave()).Key("set-card-save").Style(style.Height(controlHeight)).
						Disabled(len(a.setupSetTools()) == 0).OnClick(a.saveSet)
				}
				if a.OpenSet != nil {
					ui.Button(locales.SetOpen()).Key("set-card-open").Style(style.Height(controlHeight)).OnClick(a.openSet)
				}
			})
		})
	})
}

// setupRow is a compact 2-line tool row with an icon tile on the left:
// installed rows link to the tool's page when one exists; available rows show
// title, target version and install method on line 1 and description on line 2.
func (a *App) setupRow(in ops.Setup, e catalog.Entry) {
	c := ui.Current()
	var methods []catalog.Method
	for _, m := range e.On(goos) {
		if in.Usable(m) {
			methods = append(methods, m)
		}
	}
	have := a.setupHave(e.ID)
	if len(methods) == 0 && !have {
		return
	}
	if have {
		version, caption := "", ""
		if found, r := a.setupResult(e.ID); r != checkMissing {
			version = found.Version
			caption = strings.TrimPrefix(sourceName(found.Source)+" · "+tilde(found.Path, a.Home), " · ")
			if found.Source == (inventory.Source{}) {
				caption = tilde(found.Path, a.Home)
			}
		}
		path := setupToolPath(e.ID)
		drawBody := func() {
			setupToolTile(e.ID, 28, false, true)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
				ui.Text(setupTitle(e.ID)).Style(style.FontSize(13), style.TextColor(style.Palette.Text), style.SingleLine(true))
				if caption != "" {
					clipped(caption).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
				}
			})
			label := locales.InstalledPlain()
			if version != "" {
				label = locales.InstalledVersion(version)
			}
			chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, label)
			if path != "" {
				ui.Icon(Icon("chevron-right")).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(pal.TextFaint))
			}
		}
		if path != "" {
			b := ui.ButtonBase().Key("setup:"+e.ID).Style(style.Width(style.Fill), style.Gap(12), style.Padding(9, 12, 9, 14), style.MinHeight(50), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).
				Label(locales.InstallOpenTool(setupTitle(e.ID))).OnClick(func() { a.router.Push(path) })
			b.Style(style.Hover(style.Background(pal.RowHover)))
			b.Children(drawBody)
			return
		}
		ui.Row().Key("setup:"+e.ID).Style(style.Gap(12), style.Padding(9, 14), style.MinHeight(50), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(drawBody)
		return
	}

	about, via := catalog.About(e.ID), ""
	var m catalog.Method
	var distinctMethods []catalog.Method
	if len(methods) > 0 {
		m, _ = a.setupActiveMethod(e.ID, methods)
		if e.ID != "docker" {
			distinctMethods = distinctSetupMethods(methods)
		}
		via = locales.SetupVia(managerTitle(m))
		switch {
		case m.Engine == "Colima":
			about += " " + locales.ColimaWizard()
			via += " · " + locales.ColimaManaged()
		case e.ID == "docker" && m.Terms != "":
			via = locales.SetupEngineTerms(m.Engine)
		case e.ID == "docker":
			via = locales.SetupEngineOpen(m.Engine)
		case e.ID == "rust" && m.Manager == "installer":
			via = locales.SetupViaRustup()
		}
	}
	target := ""
	var verOpts []setupVersionOption
	if len(methods) > 0 {
		target = a.setupTargetVersion(e.ID, m, c.Now())
		verOpts = a.setupVersionOptions(e.ID, m, c.Now())
	}
	if sysIn, ok := a.setupSystemCopy(e.ID); ok {
		about = locales.SetupSystemCopy(sysIn.Version)
	}
	on := a.setupChosen(e.ID)
	conflict := a.setupConflict(e)
	row := ui.Row().Key("setup:"+e.ID).Style(style.Gap(12), style.Padding(9, 14), style.MinHeight(52), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0))
	if on && conflict == "" {
		row.Style(style.Background(pal.AccentSoft.Alpha(0.45)))
	}
	row.Children(func() {
		chkSig := ui.NewSignal(on && conflict == "")
		ui.Checkbox(chkSig, "").Key("on").Label(locales.InstallNamed(setupTitle(e.ID))).Disabled(conflict != "").OnChange(func() {
			if a.setup.choice == nil {
				a.setup.choice = map[string]bool{}
			}
			chkOn := chkSig.Peek()
			a.setup.choice[e.ID] = chkOn
			if !chkOn {
				delete(a.setup.packages, e.ID)
				delete(a.setup.versions, e.ID)
			}
			a.Notify()
		})
		setupToolTile(e.ID, 28, on && conflict == "", false)
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Text(setupTitle(e.ID)).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true))
				if target != "" {
					aiTag(target, pal.Muted, style.Palette.TextMuted)
				}
				if len(distinctMethods) > 1 && via != "" {
					a.setupManagerPicker(e.ID, m, via, distinctMethods)
				} else if via != "" {
					clipped("· "+via).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
				}
			})
			if about != "" {
				ui.Text(about).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
			}
		})
		switch {
		case conflict != "":
			ui.Text(locales.SetupConflicts(setupTitle(conflict))).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
		default:
			if e.ID == "docker" && on && len(methods) > 1 {
				labels := make([]string, len(methods))
				for i, em := range methods {
					labels[i] = em.Engine
				}
				valSig := ui.NewSignal(m.Engine)
				styledSelect(valSig, labels).Label(locales.SetupDockerEngine()).Style(style.Width(150)).OnChange(func() {
					if idx := slices.Index(labels, valSig.Peek()); idx >= 0 {
						a.setup.engine = methods[idx].Package
						a.Notify()
					}
				})
			} else if on && len(verOpts) > 1 {
				labels := make([]string, len(verOpts))
				for i, o := range verOpts {
					labels[i] = o.label
				}
				selSig := ui.NewSignal(a.setupSelectedOption(e.ID, verOpts).label)
				styledSelect(selSig, labels).Label(locales.SetupVersionLabel()).Style(style.Width(120)).OnChange(func() {
					idx := slices.Index(labels, selSig.Peek())
					if idx < 0 {
						return
					}
					chosen := verOpts[idx]
					if chosen.isPkg {
						if idx == 0 {
							delete(a.setup.packages, e.ID)
						} else {
							if a.setup.packages == nil {
								a.setup.packages = map[string]string{}
							}
							a.setup.packages[e.ID] = chosen.value
						}
					} else {
						if chosen.value == "" {
							delete(a.setup.versions, e.ID)
						} else {
							if a.setup.versions == nil {
								a.setup.versions = map[string]string{}
							}
							a.setup.versions[e.ID] = chosen.value
						}
					}
					a.Notify()
				})
			}
		}
	})
}

func distinctSetupMethods(methods []catalog.Method) []catalog.Method {
	var out []catalog.Method
	for _, m := range methods {
		if slices.ContainsFunc(out, func(x catalog.Method) bool { return x.Manager == m.Manager }) {
			continue
		}
		out = append(out, m)
	}
	return out
}

func (a *App) setupManagerPicker(id string, active catalog.Method, via string, options []catalog.Method) {
	openSig := boundSignal(func() bool {
		a.readGeneral()
		return a.setup.managerMenu == id && a.setup.managerMenuOpen
	}, func(v bool) {
		a.setup.managerMenuOpen = v
		if v {
			a.setup.managerMenu = id
		} else if a.setup.managerMenu == id {
			a.setup.managerMenu = ""
		}
		a.Notify()
	})
	overridden := a.setup.managers[id] != ""
	bg, fg := pal.Subtle, style.Palette.TextMuted
	border := pal.Line
	if overridden {
		bg, fg = pal.AccentSoft, Accent
		border = Accent.Alpha(0.3)
	}
	pill := ui.ButtonBase().Key("mgr-btn").Group().Style(
		style.Direction(style.Horizontal), style.Gap(3), style.Padding(2, 7), style.Radius(5), style.Align(style.Center),
		style.Background(bg), style.BorderWidth(1), style.BorderColor(border),
	).Label(locales.InstallChooseManager()).Tooltip(locales.InstallChooseManager()).
		OnClick(func() {
			openSig.Set(!openSig.Peek())
		})
	if !overridden {
		pill.Style(style.Hover(style.Background(pal.Muted)))
	}
	pill.Children(func() {
		txt := ui.Text(via).Style(style.FontSize(11), style.TextColor(fg), style.SingleLine(true))
		ic := ui.Icon(Icon("chevron-down")).Style(style.Width(11), style.Height(11), style.TextColor(fg), style.NoShrink(true))
		if !overridden {
			txt.Style(style.GroupHover(style.TextColor(style.Palette.Text)))
			ic.Style(style.GroupHover(style.TextColor(style.Palette.Text)))
		}
	})
	styledPopover(pill, openSig, func() {
		ui.Column().Style(style.Width(210), style.Gap(2)).Children(func() {
			ui.Text(locales.InstallChooseManager()).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Padding(2, 8, 4, 8))
			pickRow := func(key, label, sub string, selected bool, onPick func()) {
				b := ui.ButtonBase().Key(key).Style(
					style.Width(style.Fill), style.Direction(style.Horizontal), style.Gap(8), style.Padding(6, 8), style.Radius(6), style.Align(style.Center),
					style.Hover(style.Background(colorMenuHoverBg)),
				).Label(label).OnClick(func() {
					onPick()
					openSig.Set(false)
					a.Notify()
				})
				b.Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
						ui.Text(label).Style(style.FontSize(12.5), style.TextColor(style.Palette.Text), style.SingleLine(true))
						if sub != "" {
							ui.Text(sub).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
						}
					})
					if selected {
						ui.Icon(Icon("check")).Style(style.Width(13), style.Height(13), style.TextColor(Accent), style.NoShrink(true))
					}
				})
			}
			pickRow("auto", locales.InstallManagerAuto(), managerTitle(options[0]), !overridden, func() {
				delete(a.setup.managers, id)
				delete(a.setup.packages, id)
				delete(a.setup.versions, id)
			})
			for _, dm := range options {
				mgr := dm.Manager
				title := managerTitle(dm)
				selected := overridden && active.Manager == mgr
				pickRow("mgr:"+mgr, title, "", selected, func() {
					if a.setup.managers == nil {
						a.setup.managers = map[string]string{}
					}
					a.setup.managers[id] = mgr
					delete(a.setup.packages, id)
					delete(a.setup.versions, id)
				})
			}
		})
	})
}
