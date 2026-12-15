package ui

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/mod/semver"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

// commonRustTargets are popular cross-compilation targets offered in the
// quick-add menu beside the custom target input.
var commonRustTargets = []string{
	"wasm32-unknown-unknown",
	"wasm32-wasip1",
	"x86_64-unknown-linux-gnu",
	"aarch64-unknown-linux-gnu",
	"x86_64-pc-windows-msvc",
	"aarch64-apple-darwin",
	"x86_64-apple-darwin",
}

// rust is the Rust page: the tool's header with where it stands, the
// toolchains and other copies installed, how the terminal finds rustc,
// the channels available, rustup, the active toolchain's targets and
// the commands cargo install put in CARGO_HOME/bin.
func (a *App) rust(p page) {
	tabSig := boundSignal(
		func() int { a.readGeneral(); return a.rustTab },
		func(v int) { a.rustTab = v; a.Notify() },
	)
	tcSig := boundSignal(
		func() string {
			a.readSnap()
			a.readGeneral()
			if _, tc, _, ok := a.currentRustToolchain(); ok {
				return tc.Name
			}
			return ""
		},
		func(v string) {
			a.rustToolchain = v
			a.Notify()
		},
	)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{after: func() {
			ui.DynamicOn(func() rustInstallKey {
				a.readSnap()
				return a.rustInstallHeaderKey()
			}, func(k rustInstallKey) {
				switch k.mode {
				case 1:
					installVersionButton("rust", "stable", locales.InstallVersionVia("stable", "rustup"), false, func() { a.installRustToolchain("stable") })
				case 2:
					updateVersionButton("rust", k.target, locales.Through("rustup"), func() { a.installRustToolchain("stable") })
				}
			})
		}})
		hasRust := func() bool {
			a.readSnap()
			_, ok := a.toolState("rust")
			return ok
		}
		ui.Show(hasRust, func() {
			a.canvasScroll("rust-scroll", func() {
				ui.Column().Style(style.Gap(18), style.Padding(22, 28, 24, 28)).Children(func() {
					ui.DynamicOn(func() string {
						a.readSnap()
						st, ok := a.toolState("rust")
						if !ok {
							return ""
						}
						return rustStateKey(st) + "\x1f" + rustProjectsKey(a.toolProjects("rust"))
					}, func(key string) {
						if key == "" {
							return
						}
						st, ok := a.toolState("rust")
						if !ok {
							return
						}
						ins := st.Installations
						rows := rustSortedRows(ins)
						active := inventory.TerminalCopy(ins)
						projs := a.toolProjects("rust")
						a.rustHeader(ins, rows, active, projs)
						toolTabs("rust-tabs", tabSig, len(rows), len(projs))
					})
					ui.DynamicOn(tabSig.Get, func(tab int) {
						switch tab {
						case 0:
							columns(12, func() {
								ui.DynamicOn(func() string {
									a.readSnap()
									st, ok := a.toolState("rust")
									if !ok {
										return ""
									}
									return rustStateKey(st)
								}, func(key string) {
									if key == "" {
										return
									}
									st, ok := a.toolState("rust")
									if !ok {
										return
									}
									ins := st.Installations
									rows := rustSortedRows(ins)
									active := inventory.TerminalCopy(ins)
									a.versionTable(ins, rows, active, rustBuild)
									if rustToolchains(ins, rows) > 0 {
										toolNote(locales.RustToolchainNote())
									}
									pathCard("rustc", ins, active, a.Home)
								})
							}, func() {
								a.rustAvailable()
								ui.DynamicOn(func() string {
									a.readSnap()
									st, ok := a.toolState("rust")
									if !ok {
										return ""
									}
									return rustStateKey(st)
								}, func(key string) {
									if key == "" {
										return
									}
									st, ok := a.toolState("rust")
									if !ok {
										return
									}
									ins := st.Installations
									rows := rustSortedRows(ins)
									active := inventory.TerminalCopy(ins)
									a.managerCard(st, rows, active, nil)
								})
								ui.Show(func() bool {
									a.readSnap()
									_, _, _, ok := a.currentRustToolchain()
									return ok
								}, func() {
									a.rustTargets(tcSig)
									a.rustComponents(tcSig)
								})
								ui.DynamicOn(func() string {
									a.readSnap()
									st, ok := a.toolState("rust")
									if !ok {
										return ""
									}
									return rustGlobalsKey(st)
								}, func(key string) {
									if key == "" {
										return
									}
									st, ok := a.toolState("rust")
									if !ok {
										return
									}
									ins := st.Installations
									if active := inventory.TerminalCopy(ins); active >= 0 {
										a.managedGlobalsCard("rust", locales.RustCargoTools(), locales.NoCargoTools(), ins[active].Packages, "cargo install")
									}
								})
							})
						case 1:
							a.rustAvailable()
						case 2:
							ui.DynamicOn(func() string {
								a.readSnap()
								st, ok := a.toolState("rust")
								if !ok {
									return ""
								}
								return rustStateKey(st) + "\x1f" + rustProjectsKey(a.toolProjects("rust"))
							}, func(key string) {
								if key == "" {
									return
								}
								st, ok := a.toolState("rust")
								if !ok {
									return
								}
								a.toolProjectsTab("rust", st, a.toolProjects("rust"))
							})
						case 3:
							ui.DynamicOn(func() string {
								a.readSnap()
								st, ok := a.toolState("rust")
								if !ok {
									return ""
								}
								return rustStateKey(st)
							}, func(key string) {
								if key == "" {
									return
								}
								st, ok := a.toolState("rust")
								if !ok {
									return
								}
								pathCard("rustc", st.Installations, inventory.TerminalCopy(st.Installations), a.Home)
							})
						}
					})
				})
			})
		}, func() {
			type rustEmptyKey struct {
				scanning   bool
				hasSnap    bool
				canInstall bool
				toolErr    string
			}
			ui.DynamicOn(func() rustEmptyKey {
				a.readSnap()
				a.readGeneral()
				k := rustEmptyKey{
					scanning:   a.Scanning,
					hasSnap:    a.Snapshot != nil,
					canInstall: a.canInstallTool("rust"),
				}
				if a.Snapshot != nil {
					if st, ok := a.Snapshot.Tool("rust"); ok {
						k.toolErr = st.Err
					}
				}
				return k
			}, func(_ rustEmptyKey) {
				a.toolEmpty("rust", "Rust")
			})
		})
	})
}

func rustSortedRows(ins []inventory.Installation) []int {
	// rustup's toolchains first, as the terminal finds them through
	// its proxies; other copies after.
	rows := listed(ins)
	slices.SortStableFunc(rows, func(i, j int) int { return cmp.Compare(rustOrder(ins[i]), rustOrder(ins[j])) })
	return rows
}

func (a *App) currentRustToolchain() (inventory.ToolState, inventory.RustToolchain, []inventory.RustToolchain, bool) {
	st, ok := a.toolState("rust")
	if !ok {
		return st, inventory.RustToolchain{}, nil, false
	}
	ins := st.Installations
	rows := rustSortedRows(ins)
	tc, all, has := a.selectedRustToolchain(ins, rows, inventory.TerminalCopy(ins))
	return st, tc, all, has
}

type rustInstallKey struct {
	mode   uint8
	target string
}

// rustInstallHeaderKey computes the comparable key for the header install/update
// button so unrelated snapshot updates do not rebuild it.
func (a *App) rustInstallHeaderKey() rustInstallKey {
	st, ok := a.toolState("rust")
	if !ok || a.installManager(st) != "rustup" {
		return rustInstallKey{}
	}
	stableIdx := -1
	for i, in := range st.Installations {
		if rustChannel(in) == "stable" {
			stableIdx = i
			break
		}
	}
	if stableIdx >= 0 {
		if a.RustVersions != nil {
			if train, err := a.RustVersions.Train(); err == nil && rustVersionOlder(st.Installations[stableIdx].Version, train.Stable) {
				return rustInstallKey{mode: 2, target: train.Stable}
			}
		}
		return rustInstallKey{}
	}
	return rustInstallKey{mode: 1}
}

func rustStateKey(st inventory.ToolState) string {
	var b strings.Builder
	for _, in := range st.Installations {
		b.WriteString(in.Version)
		b.WriteByte('|')
		b.WriteString(in.Path)
		b.WriteByte('|')
		b.WriteString(in.Source.Manager)
		b.WriteByte('|')
		b.WriteByte(byte(in.Source.Kind))
		b.WriteByte('|')
		if in.Source.Shim {
			b.WriteByte('s')
		}
		if in.Default {
			b.WriteByte('d')
		}
		if in.OnPath > 0 {
			b.WriteByte('p')
			b.WriteByte(byte(in.OnPath))
		}
		if in.InGUI > 0 {
			b.WriteByte('g')
			b.WriteByte(byte(in.InGUI))
		}
		if in.Rust != nil {
			b.WriteByte('|')
			b.WriteString(in.Rust.Name)
			b.WriteByte('|')
			b.WriteString(in.Rust.Date)
		}
		b.WriteByte('\n')
	}
	b.WriteByte('\x1e')
	for _, m := range st.Managers {
		b.WriteString(m.Name)
		b.WriteByte('|')
		b.WriteString(m.Version)
		b.WriteByte('|')
		b.WriteString(m.ConfigPath)
		b.WriteByte('\n')
	}
	return b.String()
}

func rustProjectsKey(projs []toolProject) string {
	var b strings.Builder
	for _, tp := range projs {
		b.WriteString(tp.project.Dir)
		b.WriteByte('|')
		if tp.status.Terminal != nil {
			b.WriteString(tp.status.Terminal.Version)
			b.WriteByte('@')
			b.WriteString(tp.status.Terminal.Path)
		}
		for _, ch := range tp.status.Checks {
			b.WriteByte('|')
			b.WriteString(ch.Want)
			b.WriteByte(':')
			b.WriteString(ch.File)
			b.WriteByte(':')
			b.WriteString(ch.Key)
			b.WriteByte(':')
			b.WriteString(ch.Err)
			b.WriteByte(':')
			if ch.Met {
				b.WriteByte('1')
			} else {
				b.WriteByte('0')
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func rustGlobalsKey(st inventory.ToolState) string {
	active := inventory.TerminalCopy(st.Installations)
	if active < 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("a:")
	for _, pkg := range st.Installations[active].Packages {
		b.WriteString(pkg.Name)
		b.WriteByte('@')
		b.WriteString(pkg.Version)
		b.WriteByte('|')
		b.WriteString(pkg.Manager)
		b.WriteByte('\n')
	}
	return b.String()
}

// rustVersionOlder reports whether installed version have is strictly older
// than available version want using semver comparison.
func rustVersionOlder(have, want string) bool {
	hv, wv := "v"+strings.TrimPrefix(have, "v"), "v"+strings.TrimPrefix(want, "v")
	if !semver.IsValid(hv) || !semver.IsValid(wv) {
		return have != "" && want != "" && have != want
	}
	return semver.Compare(hv, wv) < 0
}

// installRustToolchain proposes installing or updating a rustup toolchain.
func (a *App) installRustToolchain(toolchain string) {
	toolchain = strings.TrimSpace(toolchain)
	if toolchain == "" {
		return
	}
	if p, ok := a.versionPlan(ops.VersionInstall, "rust", "rustup", toolchain, toolchain, ""); ok {
		a.Propose(p)
	}
}

// proposeRustTarget proposes adding or removing a rustup target on toolchain.
func (a *App) proposeRustTarget(add bool, toolchain, target string) {
	target = strings.TrimSpace(target)
	if target == "" {
		return
	}
	a.proposeOrSay(ops.RustTargetPlan(add, toolchain, target, a.detect("rust")))
}

// proposeRustComponent proposes adding or removing a rustup component on toolchain.
func (a *App) proposeRustComponent(add bool, toolchain, component string) {
	component = strings.TrimSpace(component)
	if component == "" {
		return
	}
	a.proposeOrSay(ops.RustComponentPlan(add, toolchain, component, a.detect("rust")))
}

// selectedRustToolchain returns the rustup toolchain selected for Targets and
// Components plus all installed rustup toolchains, without mutating App state.
func (a *App) selectedRustToolchain(ins []inventory.Installation, rows []int, active int) (inventory.RustToolchain, []inventory.RustToolchain, bool) {
	var all []inventory.RustToolchain
	for _, i := range rows {
		if ins[i].Rust != nil {
			all = append(all, *ins[i].Rust)
		}
	}
	if len(all) == 0 {
		return inventory.RustToolchain{}, nil, false
	}
	if a.rustToolchain != "" {
		for _, tc := range all {
			if tc.Name == a.rustToolchain {
				return tc, all, true
			}
		}
	}
	if active >= 0 && ins[active].Rust != nil {
		return *ins[active].Rust, all, true
	}
	return all[0], all, true
}

// rustHeader is Rust's logo, name and how its versions are managed, and
// the cards of where it stands: installed, in the terminal, in a project.
func (a *App) rustHeader(ins []inventory.Installation, rows []int, active int, projs []toolProject) {
	toolHead("rust", "Rust", func() {}, managedBy(ins, rows, active), func() {
		installed := locales.CopiesCount(len(rows))
		if n := rustToolchains(ins, rows); n > 0 {
			installed = locales.RustToolchainsCount(n)
		}
		stateCard(pal.TextFaint, locales.Installed(), installed, strings.Join(sourceNames(ins, rows, active), " · "))
		if active >= 0 {
			via := sourceName(ins[active].Source)
			if first := pathOrder(ins); len(first) > 0 && ins[first[0]].Source.Shim {
				via = ins[first[0]].Source.Manager
			}
			stateCard(style.Palette.Success, locales.InTerminal(), copyVersion(ins[active]), "rustc → "+via)
		} else {
			stateCard(pal.TextFaint, locales.InTerminal(), "—", locales.NotInPath())
		}
		a.toolProjectCard("rust", projs)
	})
}

// rustOrder puts rustup's toolchains before other copies.
func rustOrder(in inventory.Installation) int {
	if in.Rust != nil {
		return 0
	}
	return 1
}

// rustToolchains counts the copies at rows that are rustup's toolchains.
func rustToolchains(ins []inventory.Installation, rows []int) int {
	n := 0
	for _, i := range rows {
		if ins[i].Rust != nil {
			n++
		}
	}
	return n
}

// rustChannel is the channel a rustup toolchain follows, as stable of
// stable-aarch64-apple-darwin; "" for one pinned to a version, or a copy
// rustup does not keep.
func rustChannel(in inventory.Installation) string {
	if in.Rust == nil {
		return ""
	}
	ch, _, _ := strings.Cut(in.Rust.Name, "-")
	switch ch {
	case "stable", "beta", "nightly":
		return ch
	}
	return ""
}

// rustBuild tells a nightly toolchain by the day it was built.
func rustBuild(in inventory.Installation) (string, bool) {
	if rustChannel(in) == "nightly" && in.Rust.Date != "" {
		return in.Rust.Date, false
	}
	return "", false
}

// rustAvailable lists what each channel ships now, with how it stands to
// the toolchains installed, plus rustup install/update actions when rustup
// is present.
func (a *App) rustAvailable() {
	c := ui.Current()
	canRustup := func() bool {
		a.readSnap()
		st, ok := a.toolState("rust")
		return ok && a.installManager(st) == "rustup"
	}
	aside := reactiveAside(func() string {
		a.readSnap()
		st, _ := a.toolState("rust")
		if a.installManager(st) == "rustup" {
			return locales.Through("rustup")
		}
		if a.RustVersions != nil && !a.RustVersions.Fetched.IsZero() {
			return locales.VersionsAsOf(a.RustVersions.Fetched)
		}
		return ""
	})
	listCardHeader(locales.AvailableTitle(), aside, func() {
		type rustAvailableKey struct {
			hasVersions      bool
			versionsErr      string
			hasRustup        bool
			trainStable      string
			trainBeta        string
			trainNightly     string
			stableInstalled  bool
			stableVer        string
			stableOlder      bool
			stableActive     bool
			betaInstalled    bool
			betaVer          string
			betaOlder        bool
			betaWeeks        int
			nightlyInstalled bool
			nightlyDate      string
		}
		ui.DynamicOn(func() rustAvailableKey {
			a.readSnap()
			st, _ := a.toolState("rust")
			ins := st.Installations
			rows := rustSortedRows(ins)
			active := inventory.TerminalCopy(ins)
			k := rustAvailableKey{
				hasRustup: a.installManager(st) == "rustup",
			}
			if a.RustVersions == nil {
				k.versionsErr = a.RustVersionsErr
				return k
			}
			train, err := a.RustVersions.Train()
			if err != nil {
				k.hasVersions = true
				k.versionsErr = err.Error()
				return k
			}
			k.hasVersions = true
			k.trainStable = train.Stable
			k.trainBeta = train.Beta
			k.trainNightly = train.Nightly
			installed := func(channel string) int {
				for _, i := range rows {
					if rustChannel(ins[i]) == channel {
						return i
					}
				}
				return -1
			}
			if stableIdx := installed("stable"); stableIdx >= 0 {
				k.stableInstalled = true
				k.stableVer = ins[stableIdx].Version
				k.stableOlder = rustVersionOlder(k.stableVer, train.Stable)
				k.stableActive = stableIdx == active
			}
			if days := train.NextStable.Sub(c.Now()).Hours() / 24; days > 0 {
				k.betaWeeks = int(math.Ceil(days / 7))
			}
			if betaIdx := installed("beta"); betaIdx >= 0 {
				k.betaInstalled = true
				k.betaVer = ins[betaIdx].Version
				base, _, _ := strings.Cut(k.betaVer, "-")
				k.betaOlder = rustVersionOlder(base, train.Beta)
			}
			if nightlyIdx := installed("nightly"); nightlyIdx >= 0 {
				k.nightlyInstalled = true
				k.nightlyDate = ins[nightlyIdx].Rust.Date
			}
			return k
		}, func(k rustAvailableKey) {
			if !k.hasVersions {
				text := locales.VersionsLoading()
				if k.versionsErr != "" {
					text = locales.VersionsFailed(k.versionsErr)
				}
				cardNote(text)
				return
			}
			if k.versionsErr != "" {
				cardNote(locales.VersionsFailed(k.versionsErr))
				return
			}

			caption, update := "", false
			if k.stableInstalled {
				caption = locales.NoteInstalled()
				if k.stableOlder {
					caption, update = locales.NoteUpdateFor(k.stableVer), k.stableActive
				}
			}
			listRow("stable "+k.trainStable, true, caption, func() {
				if update {
					ui.Text(locales.TagRecommended()).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(pal.AccentInk), style.Padding(1, 6), style.Radius(5), style.Background(pal.AccentSoft), style.SingleLine(true))
				}
				if k.hasRustup {
					if !k.stableInstalled {
						iconButton("download", locales.InstallNamed("stable")).
							OnClick(func() { a.installRustToolchain("stable") })
					} else if k.stableOlder {
						iconButton("download", locales.RustUpdateChannel("stable")).
							OnClick(func() { a.installRustToolchain("stable") })
					}
				}
			})

			caption = locales.RustBetaNext()
			if k.betaWeeks > 0 {
				caption = locales.RustBetaWeeks(k.betaWeeks)
			}
			if k.betaInstalled {
				if k.betaOlder {
					caption = locales.NoteUpdateFor(k.betaVer)
				} else {
					caption = locales.NoteInstalled()
				}
			}
			listRow("beta "+k.trainBeta, true, caption, func() {
				if k.hasRustup {
					if !k.betaInstalled {
						iconButton("download", locales.InstallNamed("beta")).
							OnClick(func() { a.installRustToolchain("beta") })
					} else if k.betaOlder {
						iconButton("download", locales.RustUpdateChannel("beta")).
							OnClick(func() { a.installRustToolchain("beta") })
					}
				}
			})

			caption = locales.RustNightlyNote()
			if k.nightlyInstalled && k.nightlyDate != "" {
				caption = locales.RustNightlyInstalled(k.nightlyDate)
			}
			listRow("nightly "+k.trainNightly, true, caption, func() {
				if k.hasRustup {
					label := locales.InstallNamed("nightly")
					if k.nightlyInstalled {
						label = locales.RustUpdateChannel("nightly")
					}
					iconButton("download", label).
						OnClick(func() { a.installRustToolchain("nightly") })
				}
			})
		})
		ui.Show(canRustup, func() {
			inputSig := boundSignal(
				func() string { a.readGeneral(); return a.rustToolchainInput },
				func(v string) { a.rustToolchainInput = v },
			)
			install := func() {
				v := strings.TrimSpace(inputSig.Peek())
				if !ops.ValidRustupIdent(v) {
					return
				}
				a.rustToolchainInput = ""
				inputSig.Set("")
				a.installRustToolchain(v)
			}
			ui.Row().Style(style.Gap(8), style.Padding(8, 12, 10, 14), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.TextInput(inputSig).
					Placeholder(locales.RustToolchainPlaceholder()).
					OnSubmit(install).
					Key("rust-toolchain-input").
					Style(style.Height(28), style.Grow(1), style.MinWidth(0))
				ui.Button(locales.Install()).
					Key("rust-toolchain-install").
					Style(style.Height(controlHeight), style.NoShrink(true)).
					Label(func() string {
						if v := strings.TrimSpace(inputSig.Get()); v != "" {
							return locales.InstallNamed(v)
						}
						return locales.InstallVersion()
					}).
					Disabled(func() bool {
						return !ops.ValidRustupIdent(strings.TrimSpace(inputSig.Get()))
					}).
					OnClick(install)
			})
		})
	})
}

// rustTargets lists the targets the selected toolchain can build for, its host
// marked, with add/remove actions when rustup is present.
func (a *App) rustTargets(tcSig *ui.Signal[string]) {
	canRustup := func() bool {
		a.readSnap()
		st, ok := a.toolState("rust")
		return ok && a.installManager(st) == "rustup"
	}
	availableTargets := func(tc inventory.RustToolchain) []string {
		var available []string
		for _, target := range commonRustTargets {
			if !slices.Contains(tc.Targets, target) {
				available = append(available, target)
			}
		}
		return available
	}
	options := func() []string {
		a.readSnap()
		_, _, all, _ := a.currentRustToolchain()
		values := make([]string, len(all))
		for i, item := range all {
			values[i] = item.Name
		}
		return values
	}
	decorate := func(name string) (string, string) {
		_, _, all, _ := a.currentRustToolchain()
		shortCount := map[string]int{}
		for _, item := range all {
			sh, _, _ := strings.Cut(item.Name, "-")
			shortCount[sh]++
		}
		label, _, _ := strings.Cut(name, "-")
		if label == "" || shortCount[label] > 1 {
			label = name
		}
		return "", label
	}
	ui.Column().Style(style.Gap(6)).Children(func() {
		ui.Row().Style(groupHeaderRowStyle).Children(func() {
			ui.Text(func() string {
				a.readSnap()
				name := tcSig.Get()
				ch, _, _ := strings.Cut(name, "-")
				return locales.RustTargets(ch)
			}).Style(groupHeaderTitleStyle)
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Show(func() bool {
					a.readSnap()
					_, _, all, _ := a.currentRustToolchain()
					return len(all) > 1
				}, func() {
					styledSelectWith("", tcSig, options, decorate).Style(style.Width(130)).Label(locales.RustSelectToolchain())
				}, func() {
					ui.Text("rustup target").Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
				})
				ui.Show(func() bool {
					a.readSnap()
					_ = tcSig.Get()
					st, tc, _, ok := a.currentRustToolchain()
					return ok && a.installManager(st) == "rustup" && len(availableTargets(tc)) > 0
				}, func() {
					rowMenu(iconButton("plus", locales.RustTargetAdd()), func(m *ui.Menu) {
						_, tc, _, ok := a.currentRustToolchain()
						if !ok {
							return
						}
						for _, target := range availableTargets(tc) {
							t := target
							tcName := tc.Name
							m.Item(t).Icon(menuIcon("plus")).OnClick(func() {
								a.proposeRustTarget(true, tcName, t)
							})
						}
					})
				})
			})
		})
		ui.Column().Style(islandChromeStyle).Children(func() {
			ui.Column().Style(style.Margin(-1, 0, 0, 0)).Children(func() {
				type rustTargetsCtx struct {
					tcName    string
					hasRustup bool
				}
				ui.DynamicOn(func() rustTargetsCtx {
					a.readSnap()
					_ = tcSig.Get()
					st, tc, _, ok := a.currentRustToolchain()
					if !ok {
						return rustTargetsCtx{}
					}
					return rustTargetsCtx{
						tcName:    tc.Name,
						hasRustup: a.installManager(st) == "rustup",
					}
				}, func(ctx rustTargetsCtx) {
					if ctx.tcName == "" {
						return
					}
					ui.For(func() []string {
						a.readSnap()
						_ = tcSig.Get()
						_, tc, _, ok := a.currentRustToolchain()
						if !ok {
							return nil
						}
						return tc.Targets
					}, func(target string) string { return target }, func(t string) {
						host := strings.HasSuffix(ctx.tcName, "-"+t)
						caption := ""
						if host {
							caption = locales.RustHostTarget()
						}
						listRow(t, false, caption, func() {
							if ctx.hasRustup && !host {
								iconButton("trash-2", locales.RustTargetRemove(t)).
									OnClick(func() { a.proposeRustTarget(false, ctx.tcName, t) })
							}
						})
					})
					ui.Show(func() bool {
						a.readSnap()
						_ = tcSig.Get()
						_, tc, _, ok := a.currentRustToolchain()
						return ok && len(tc.Targets) == 0
					}, func() {
						cardNote(locales.RustNoTargets())
					})
				})
				ui.Show(canRustup, func() {
					targetSig := boundSignal(
						func() string { a.readGeneral(); return a.rustTargetInput },
						func(v string) { a.rustTargetInput = v },
					)
					add := func() {
						v := strings.TrimSpace(targetSig.Peek())
						_, tc, _, ok := a.currentRustToolchain()
						if !ok || !ops.ValidRustupIdent(v) || slices.Contains(tc.Targets, v) {
							return
						}
						a.rustTargetInput = ""
						targetSig.Set("")
						a.proposeRustTarget(true, tc.Name, v)
					}
					ui.Row().Style(style.Gap(8), style.Padding(8, 12, 10, 14), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
						ui.TextInput(targetSig).
							Placeholder(locales.RustTargetPlaceholder()).
							OnSubmit(add).
							Key("rust-target-input").
							Style(style.Height(28), style.Grow(1), style.MinWidth(0))
						ui.Button(locales.RustTargetAdd()).
							Key("rust-target-add").
							Style(style.Height(controlHeight), style.NoShrink(true)).
							Label(func() string {
								if v := strings.TrimSpace(targetSig.Get()); v != "" {
									return locales.RustTargetAddTitle(v)
								}
								return locales.RustTargetAdd()
							}).
							Disabled(func() bool {
								a.readSnap()
								_ = tcSig.Get()
								v := strings.TrimSpace(targetSig.Get())
								_, tc, _, ok := a.currentRustToolchain()
								return !ok || !ops.ValidRustupIdent(v) || slices.Contains(tc.Targets, v)
							}).
							OnClick(add)
					})
				})
			})
		})
	})
}

var commonRustComponents = []string{"clippy", "rustfmt", "rust-src", "rust-analyzer"}

// rustComponents lists common rustup components (clippy, rustfmt, rust-src,
// rust-analyzer) for the selected toolchain with install/remove actions when
// rustup is present.
func (a *App) rustComponents(tcSig *ui.Signal[string]) {
	type rustCompKey struct {
		tcName        string
		canRustup     bool
		installedMask uint8
	}
	ui.DynamicOn(func() rustCompKey {
		a.readSnap()
		_ = tcSig.Get()
		st, tc, _, ok := a.currentRustToolchain()
		if !ok {
			return rustCompKey{}
		}
		var mask uint8
		for i, comp := range commonRustComponents {
			if slices.Contains(tc.Components, comp) {
				mask |= 1 << uint(i)
			}
		}
		return rustCompKey{
			tcName:        tc.Name,
			canRustup:     a.installManager(st) == "rustup",
			installedMask: mask,
		}
	}, func(k rustCompKey) {
		if k.tcName == "" {
			return
		}
		ch, _, _ := strings.Cut(k.tcName, "-")
		listCard(locales.RustComponents(ch), "rustup component", func() {
			for i, comp := range commonRustComponents {
				installed := k.installedMask&(1<<uint(i)) != 0
				caption := ""
				if installed {
					caption = locales.NoteInstalled()
				}
				name := comp
				listRow(name, true, caption, func() {
					if !k.canRustup {
						return
					}
					if installed {
						iconButton("trash-2", locales.RustComponentRemove(name)).
							OnClick(func() { a.proposeRustComponent(false, k.tcName, name) })
					} else {
						iconButton("download", locales.RustComponentInstall(name)).
							OnClick(func() { a.proposeRustComponent(true, k.tcName, name) })
					}
				})
			}
		})
	})
}
