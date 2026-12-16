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
	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// mobilePage is the page of iOS and Android development.
const mobilePage = "/tools/mobile"

// mobileCaches are the caches of mobile development, by disk's cache IDs.
var mobileCaches = []string{"xcode", "cocoapods", "gradle", "pub"}

// mobileRow is a row of the mobile table: a name, a line about it and
// the space it takes, when counted.
type mobileRow struct {
	name, about string
	path        string
	size        int64
	sized       bool
	xcode       *inventory.XcodeApp
}

// mobileGroup is a section of the table, a tab each.
type mobileGroup struct {
	title string
	rows  []mobileRow
}

// mobileState is what the mobile detector found; empty before a scan.
func (a *App) mobileState() inventory.MobileState {
	if st, _ := a.Snapshot.Tool("mobile"); st.Mobile != nil {
		return *st.Mobile
	}
	return inventory.MobileState{}
}

// mobileCount is the sidebar's number: the Xcodes, an Android SDK with a
// platform and Flutter found.
func (a *App) mobileCount() int {
	m := a.mobileState()
	n := len(m.Xcodes)
	if m.Android != nil && len(m.Android.Platforms) > 0 {
		n++
	}
	if m.Flutter != nil {
		n++
	}
	return n
}

// mobileFound reports whether the Mobile page has any detected installation,
// runtime, SDK, or CocoaPods to display (so it is not hidden in the sidebar).
func (a *App) mobileFound() bool {
	m := a.mobileState()
	return len(m.Xcodes) > 0 || len(m.Runtimes) > 0 || len(m.Simulators) > 0 || m.CocoaPods != nil || m.Android != nil || m.Flutter != nil
}

// pathSize is the space the last count found at path.
func (a *App) pathSize(path string) (int64, bool) {
	if a.Sizes == nil {
		return 0, false
	}
	u, ok := a.Sizes.Paths[path]
	return u.Bytes, ok
}

// cachePath is where a cache of the last count is, "" when it is not on
// disk.
func (a *App) cachePath(id string) string {
	if a.Sizes != nil {
		for _, c := range a.Sizes.Caches {
			if c.ID == id {
				return c.Path
			}
		}
	}
	return ""
}

// newestRuntimes are the newest runtime's version of each platform.
func newestRuntimes(rts []inventory.SimRuntime) map[string]string {
	newest := map[string]string{}
	for _, rt := range rts {
		if cur, ok := newest[rt.Platform]; !ok || compareVersions(rt.Version, cur) > 0 {
			newest[rt.Platform] = rt.Version
		}
	}
	return newest
}

// compareVersions compares dotted versions by their numbers: 18.2 > 17.5.
func compareVersions(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(as), len(bs)) {
		var x, y int
		if i < len(as) {
			x, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(bs[i])
		}
		if x != y {
			return cmp.Compare(x, y)
		}
	}
	return 0
}

// currentMobileDevices returns the live-probed devices for the current snapshot
// when available, falling back to passively discovered simulators and AVDs.
func (a *App) currentMobileDevices(m inventory.MobileState) []detect.MobileDevice {
	if a.mobileDevicesProbed && a.mobileDevicesSnap == a.Snapshot {
		return a.mobileDevices
	}
	return detect.StaticMobileDevices(m)
}

func (a *App) refreshMobileDevices(m inventory.MobileState) {
	if a.ProbeMobileDevices == nil || a.mobileDevicesBusy {
		return
	}
	snap := a.Snapshot
	a.mobileDevicesSnap = snap
	a.mobileDevicesBusy = true
	a.mobileDevicesErr = ""
	a.Notify()
	a.ProbeMobileDevices(m, func(res detect.MobileDevicesResult) {
		a.mobileDevicesBusy = false
		if a.Snapshot != snap {
			a.Notify()
			return
		}
		a.mobileDevices = res.Devices
		a.mobileDevicesProbed = true
		a.mobileDevicesErr = res.Err
		a.Notify()
	})
}

// mobileGroups are the table's groups: iOS, Android and Flutter, each
// when something of it is found.
func (a *App) mobileGroups(m inventory.MobileState) []mobileGroup {
	row := func(name, about, path string) mobileRow {
		r := mobileRow{name: name, about: about, path: path}
		if path != "" {
			r.size, r.sized = a.pathSize(path)
		}
		return r
	}
	cacheRow := func(name, id string, parts ...string) (mobileRow, bool) {
		path := a.cachePath(id)
		if path == "" {
			return mobileRow{}, false
		}
		return row(name, strings.Join(append(parts, locales.MobileRestorable()), " · "), path), true
	}
	var groups []mobileGroup

	var ios []mobileRow
	for _, x := range m.Xcodes {
		app := x
		parts := []string{locales.SourceInstaller()}
		if app.AppStore {
			parts[0] = "App Store"
		}
		if app.Selected {
			parts = append(parts, locales.MobileSelected())
		}
		r := row("Xcode "+app.Version, strings.Join(parts, " · "), app.Path)
		r.xcode = &app
		ios = append(ios, r)
	}
	newest := newestRuntimes(m.Runtimes)
	runtimes := slices.Clone(m.Runtimes)
	slices.SortStableFunc(runtimes, func(a, b inventory.SimRuntime) int {
		return cmp.Or(strings.Compare(a.Platform, b.Platform), compareVersions(b.Version, a.Version))
	})
	for _, rt := range runtimes {
		about := locales.MobileNewest(rt.Platform)
		if rt.Version != newest[rt.Platform] {
			about = locales.MobileOlder(rt.Platform + " " + newest[rt.Platform])
		}
		ios = append(ios, row(locales.MobileSimulator(rt.Platform, rt.Version), about, rt.Path))
	}
	if r, ok := cacheRow("DerivedData", "xcode", locales.MobileBuildCache()); ok {
		ios = append(ios, r)
	}
	if pod := m.CocoaPods; pod != nil {
		r := row(strings.TrimSpace("CocoaPods "+pod.Version), sourceName(pod.Source)+" · "+locales.MobileSpecsCache(), a.cachePath("cocoapods"))
		ios = append(ios, r)
	}
	if len(ios) > 0 {
		groups = append(groups, mobileGroup{"iOS · Xcode", ios})
	}

	var android []mobileRow
	if sdk := m.Android; sdk != nil {
		from := "SDK"
		if sdk.Studio != "" {
			from = "Android Studio"
		}
		where := locales.MobileDefaultDir()
		if sdk.Var != "" {
			where = locales.MobileVarSet(sdk.Var)
		}
		for _, p := range sdk.Platforms {
			android = append(android, row(locales.MobilePlatform(p.API), from+" · "+where, p.Path))
		}
		if len(sdk.Platforms) == 0 {
			android = append(android, row("Android SDK", strings.Join([]string{from, locales.MobileNoPlatforms()}, " · "), ""))
		}
		for _, img := range sdk.Images {
			about := locales.MobileNoAVD()
			if len(img.AVDs) > 0 {
				about = "AVD " + strings.Join(img.AVDs, ", ")
			}
			android = append(android, row(locales.MobileImage(img.API), strings.Join(strings.Split(img.Name, "/")[1:], " · ")+" · "+about, img.Path))
		}
		if r, ok := cacheRow(locales.MobileGradleCache(), "gradle", tilde(a.cachePath("gradle"), a.Home)); ok {
			android = append(android, r)
		}
	}
	if len(android) > 0 {
		groups = append(groups, mobileGroup{"Android", android})
	}

	var flutter []mobileRow
	if f := m.Flutter; f != nil {
		parts := []string{sourceName(f.Source)}
		if f.Version == "" {
			parts = append(parts, locales.UnknownVersion())
		}
		if f.Channel != "" {
			parts = append(parts, locales.MobileChannel(f.Channel))
		}
		flutter = append(flutter, row(strings.TrimSpace("Flutter "+f.Version), strings.Join(parts, " · "), f.Root))
	}
	if r, ok := cacheRow(locales.MobilePubCache(), "pub", tilde(a.cachePath("pub"), a.Home)); ok && m.Flutter != nil {
		flutter = append(flutter, r)
	}
	if len(flutter) > 0 {
		groups = append(groups, mobileGroup{"Flutter", flutter})
	}
	return groups
}

func (a *App) mobileView(p page) {
	tabSig := boundSignal(
		func() int { a.readGeneral(); return a.mobileTab },
		func(v int) { a.mobileTab = v; a.Notify() },
	)
	filterSig := boundSignal(
		func() string { a.readGeneral(); return a.mobileFilter },
		func(v string) { a.mobileFilter = v; a.Notify() },
	)
	isNarrow := narrowReader()

	ui.Effect(func() {
		a.readSnap()
		m := a.mobileState()
		if a.Snapshot != nil && a.ProbeMobileDevices != nil && a.mobileDevicesSnap != a.Snapshot && !a.mobileDevicesBusy && (len(m.Xcodes) > 0 || m.Android != nil) {
			a.refreshMobileDevices(m)
		}
	})

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.DynamicOn(func() string {
			a.readSnap()
			a.readGeneral()
			m := a.mobileState()
			groups := a.mobileGroups(m)
			var total int64
			totalKnown := a.Sizes != nil
			for _, g := range groups {
				for _, r := range g.rows {
					if r.path != "" && !r.sized {
						totalKnown = false
					}
					total += r.size
				}
			}
			sub := p.subtitle()
			if totalKnown && total > 0 {
				sub += " · " + formatBytes(total)
			}
			return sub
		}, func(sub string) {
			a.headerWith(p.title(), sub, headerExtras{
				after: func() {
					ui.Show(func() bool {
						a.readSnap()
						m := a.mobileState()
						return a.ProbeMobileDevices != nil && a.Snapshot != nil && (len(m.Xcodes) > 0 || m.Android != nil)
					}, func() {
						headerRefreshButton(
							"mobile-refresh-devices",
							locales.MobileDeviceRefresh(),
							func() bool { a.readGeneral(); return a.mobileDevicesBusy },
							false,
							func() { a.refreshMobileDevices(a.mobileState()) },
						)
					})
				},
				help: func() {
					helpSection(locales.MobileHelpReadOnly(), "", true, func() {
						helpRow(locales.MobileHelpReadOnly(), locales.MobileHelpReadOnlyCaption(), true)
					})
				},
			})
		})
		ui.Column().Style(s.NoShrink(true), s.Padding(20, 28, 10, 28)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(isNarrow)).Children(func() {
				ui.Watch(func() [2]int {
					a.readSnap()
					a.readGeneral()
					m := a.mobileState()
					devices := a.currentMobileDevices(m)
					groups := a.mobileGroups(m)
					n := 1 + len(groups)
					if len(devices) > 0 || len(m.Xcodes) > 0 || m.Android != nil {
						n++
					}
					return [2]int{n, a.mobileTab}
				}, func(v, _ [2]int) {
					if v[1] >= v[0] {
						a.mobileTab = 0
						tabSig.Set(0)
					}
				})
				ui.DynamicOn(func() string {
					a.readSnap()
					a.readGeneral()
					m := a.mobileState()
					devices := a.currentMobileDevices(m)
					groups := a.mobileGroups(m)
					showDevicesGroup := len(devices) > 0 || len(m.Xcodes) > 0 || m.Android != nil
					var b strings.Builder
					if showDevicesGroup {
						b.WriteString("dev:")
						b.WriteString(strconv.Itoa(len(devices)))
					}
					for _, g := range groups {
						b.WriteByte('|')
						b.WriteString(g.title)
						b.WriteByte(':')
						b.WriteString(strconv.Itoa(len(g.rows)))
					}
					return b.String()
				}, func(_ string) {
					m := a.mobileState()
					devices := a.currentMobileDevices(m)
					groups := a.mobileGroups(m)
					showDevicesGroup := len(devices) > 0 || len(m.Xcodes) > 0 || m.Android != nil
					n := len(devices)
					segs := []segment{{locales.TabAll(), ""}}
					if showDevicesGroup {
						segs = append(segs, segment{locales.MobileDevicesTab(), strconv.Itoa(len(devices))})
					}
					for _, g := range groups {
						n += len(g.rows)
						segs = append(segs, segment{strings.Split(g.title, " · ")[0], strconv.Itoa(len(g.rows))})
					}
					segs[0].count = strconv.Itoa(n)
					segments("mobile-tabs", tabSig, segs)
				})
				ui.Box().Style(s.Grow(1), s.Height(1))
				ui.SearchField(filterSig).Placeholder(locales.CleanupFilter()).
					Key("mobile-filter").Ref(&a.filterField).Style(s.Height(controlHeight), s.Width(200))
			})
		})
		a.canvasScroll("mobile-scroll", func() {
			ui.Column().Style(s.Gap(18), s.Padding(4, 28, 24, 28)).Children(func() {
				ui.Dynamic(func() {
					a.readSnap()
					a.readGeneral()
					a.readOps()
					m := a.mobileState()
					devices := a.currentMobileDevices(m)
					groups := a.mobileGroups(m)
					showDevicesGroup := len(devices) > 0 || len(m.Xcodes) > 0 || m.Android != nil
					var removable []cleanup.Candidate
					for _, cand := range a.candidates() {
						if cand.Kind == cleanup.Cache && slices.Contains(mobileCaches, cand.ID) {
							removable = append(removable, cand)
						}
					}
					columns(12, func() {
						switch {
						case a.Snapshot == nil:
							if a.Scanning {
								toolNote(locales.Checking())
							} else {
								toolNote(locales.NotChecked())
							}
						case len(groups) == 0 && len(devices) == 0:
							toolNote(locales.MobileNone())
						default:
							a.mobileTable(m, devices, showDevicesGroup, groups)
						}
					}, func() {
						if a.Snapshot != nil {
							mobileInstall(m)
						}
						a.mobileDiagnostics(m)
						a.mobileEnv(m)
						a.mobileRemovable(m, removable)
					})
				})
			})
		})
	})
}

// mobileTable renders the Devices & simulators group followed by the SDK groups.
func (a *App) mobileTable(m inventory.MobileState, devices []detect.MobileDevice, showDevicesGroup bool, groups []mobileGroup) {
	filter := strings.ToLower(strings.TrimSpace(a.mobileFilter))
	shown := 0
	groupTabOffset := 1
	if showDevicesGroup {
		groupTabOffset = 2
	}
	ui.Column().Style(s.Gap(12)).Children(func() {
		if showDevicesGroup && (a.mobileTab == 0 || a.mobileTab == 1) {
			filtered := slices.DeleteFunc(slices.Clone(devices), func(d detect.MobileDevice) bool {
				return filter != "" && !strings.Contains(strings.ToLower(d.Name+" "+d.Runtime+" "+d.Platform+" "+d.ID), filter)
			})
			if len(filtered) > 0 || a.mobileTab == 1 {
				titledGroupIsland("mobile-devices", nil, locales.MobileDevicesGroup(), func() {
					ui.Text(strconv.Itoa(len(filtered))).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
				}, func() {
					if a.mobileDevicesErr != "" {
						cardNote(a.mobileDevicesErr)
					}
					if len(filtered) == 0 {
						cardNote(locales.MobileDevicesNone())
					}
					for _, dev := range filtered {
						d := dev
						a.mobileDeviceRow(m, d)
						shown++
					}
				})
			}
		}
		for i, g := range groups {
			if a.mobileTab > 0 && a.mobileTab-groupTabOffset != i {
				continue
			}
			rows := slices.DeleteFunc(slices.Clone(g.rows), func(r mobileRow) bool {
				return filter != "" && !strings.Contains(strings.ToLower(r.name+" "+r.about+" "+r.path), filter)
			})
			if len(rows) == 0 {
				continue
			}
			var size int64
			sized := true
			hasPath := false
			for _, r := range rows {
				if r.path != "" {
					hasPath = true
					if !r.sized {
						sized = false
					}
				}
				size += r.size
			}
			groupSize := "—"
			switch {
			case hasPath && !sized:
				groupSize = "…"
			case hasPath:
				groupSize = formatBytes(size)
			}
			grp, grpRows, grpSize := g, rows, groupSize
			titledGroupIsland("mobile-group:"+grp.title, nil, grp.title, func() {
				ui.Text(grpSize).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
				if a.Shell != nil {
					ui.Box().Style(s.Width(50), s.NoShrink(true))
				}
			}, func() {
				for _, r := range grpRows {
					size := "—" // nothing on disk to count
					switch {
					case r.sized:
						size = formatBytes(r.size)
					case r.path != "":
						size = "…"
					}
					rowKey := grp.title + ":" + r.name + ":" + r.path
					ui.Row().Key(rowKey).Style(s.Gap(12), s.Padding(6, 16), s.MinHeight(44), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							clipped(r.name).Style(s.FontSize(13))
							clipped(r.about).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint))
						})
						if r.xcode != nil && !r.xcode.Selected {
							if plan, ok := ops.SwitchXcodePlan(*r.xcode, a.detect("mobile")); ok {
								ui.Button(locales.MobileXcodeUse()).Key("xcode-use:"+r.xcode.Path).Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() {
									a.Propose(plan)
								})
							}
						}
						ui.Text(size).Style(s.Font(FontMono), s.FontSize(12), s.NoShrink(true), s.SingleLine(true))
						a.pathActions(rowKey, r.path)
					})
				}
			})
			shown += len(rows)
		}
		if shown == 0 && a.mobileTab != 1 {
			groupIsland("mobile-none", func() {
				cardNote(locales.NothingMatches())
			})
		}
	})
}

func (a *App) mobileDeviceRow(m inventory.MobileState, d detect.MobileDevice) {
	kindLabel := locales.MobileDeviceAndroidAvd()
	switch d.Kind {
	case "physical":
		kindLabel = locales.MobileDevicePhysical()
	case "ios-sim":
		kindLabel = locales.MobileDeviceIosSim()
	}
	about := kindLabel
	if d.Runtime != "" {
		about += " · " + d.Runtime
	}
	statusText, statusBg, statusFg := locales.MobileDeviceShutdown(), pal.Muted, pal.TextFaint
	switch d.State {
	case "booted":
		statusText, statusBg, statusFg = locales.MobileDeviceBooted(), pal.SuccessSoft, pal.SuccessText
	case "offline":
		statusText, statusBg, statusFg = locales.MobileDeviceOffline(), pal.WarningSoft, pal.WarningText
	case "unauthorized":
		statusText, statusBg, statusFg = locales.MobileDeviceUnauthorized(), pal.WarningSoft, pal.WarningText
	}
	sdkRoot := ""
	if m.Android != nil {
		sdkRoot = m.Android.Root
	}
	busy := a.mobileDeviceBusy[d.ID]
	ui.Row().Key("mdev:"+d.Kind+":"+d.ID).Style(s.Gap(10), s.Padding(6, 16), s.MinHeight(44), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			clipped(d.Name).Style(s.FontSize(13))
			clipped(about).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint))
		})
		aiTag(statusText, statusBg, statusFg).Style(s.NoShrink(true))
		if a.ControlMobileDevice != nil && (d.Kind == "ios-sim" || d.Kind == "android-avd") {
			switch {
			case busy == "starting":
				ui.Button(locales.MobileDeviceStarting()).Key("mdev-act:"+d.ID).Style(s.Height(rowControlHeight), s.NoShrink(true)).Disabled(true)
			case busy == "stopping":
				ui.Button(locales.MobileDeviceStopping()).Key("mdev-act:"+d.ID).Style(s.Height(rowControlHeight), s.NoShrink(true)).Disabled(true)
			case d.State == "booted" && (d.Kind == "ios-sim" || d.Serial != ""):
				ui.Button(locales.MobileDeviceStop()).Key("mdev-act:"+d.ID).Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() {
					a.triggerMobileDevice(m, d.Kind, "stop", d.ID, d.Serial, sdkRoot)
				})
			case d.State != "booted":
				ui.Button(locales.MobileDeviceStart()).Key("mdev-act:"+d.ID).Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() {
					a.triggerMobileDevice(m, d.Kind, "start", d.ID, d.Serial, sdkRoot)
				})
			}
		}
	})
}

func (a *App) triggerMobileDevice(m inventory.MobileState, kind, action, id, serial, sdkRoot string) {
	if a.ControlMobileDevice == nil {
		return
	}
	if a.mobileDeviceBusy == nil {
		a.mobileDeviceBusy = map[string]string{}
	}
	if action == "start" {
		a.mobileDeviceBusy[id] = "starting"
	} else {
		a.mobileDeviceBusy[id] = "stopping"
	}
	a.Notify()
	a.ControlMobileDevice(kind, action, id, serial, sdkRoot, func(err error) {
		delete(a.mobileDeviceBusy, id)
		if err != nil {
			a.planErr = err.Error()
			a.NotifyOps()
			a.Notify()
			return
		}
		a.Notify()
		a.refreshMobileDevices(m)
		if kind == "android-avd" && action == "start" && a.SecretTimer != nil {
			a.SecretTimer(3*time.Second, func() {
				if a.router.Path() == mobilePage {
					a.refreshMobileDevices(a.mobileState())
				}
			})
		}
	})
}

// mobileDiagnostics shows on-demand Flutter doctor checks and Android SDK
// license status/acceptance.
func (a *App) mobileDiagnostics(m inventory.MobileState) {
	hasFlutter := m.Flutter != nil
	hasAndroid := m.Android != nil && !m.Android.Missing
	if !hasFlutter && !hasAndroid {
		return
	}
	listCard(locales.MobileDiagnostics(), "", func() {
		if hasFlutter {
			caption := locales.MobileFlutterDoctorCaption()
			switch {
			case a.flutterDoctorBusy:
				caption = locales.MobileFlutterDoctorRunning()
			case a.flutterDoctor != nil && a.flutterDoctor.Err != "":
				caption = a.flutterDoctor.Err
			case a.flutterDoctor != nil && a.flutterDoctor.Issues == 0:
				caption = locales.MobileFlutterDoctorOk()
			case a.flutterDoctor != nil:
				caption = locales.MobileFlutterDoctorIssues(a.flutterDoctor.Issues)
			}
			flutterBin := m.Flutter.Path
			listRow(locales.MobileFlutterDoctor(), false, caption, func() {
				if a.RunFlutterDoctor != nil {
					ui.Button(locales.MobileFlutterDoctorRun()).Key("flutter-doctor-run").Style(s.Height(rowControlHeight), s.NoShrink(true)).Disabled(a.flutterDoctorBusy).OnClick(func() {
						a.flutterDoctorBusy = true
						a.Notify()
						a.RunFlutterDoctor(flutterBin, func(res detect.FlutterDoctorResult) {
							a.flutterDoctorBusy = false
							copyRes := res
							a.flutterDoctor = &copyRes
							a.Notify()
						})
					})
				}
			})
			if doc := a.flutterDoctor; doc != nil && (len(doc.Checks) > 0 || doc.Output != "") {
				ui.Column().Key("flutter-doctor-results").Style(s.Gap(6), s.Padding(8, 14, 10, 14), s.Background(pal.Subtle), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
					for i, ch := range doc.Checks {
						icon, color := "check", s.Palette.Success
						switch ch.Status {
						case "warn":
							icon, color = "triangle-alert", s.Palette.Warning
						case "fail":
							icon, color = "x", s.Palette.Danger
						}
						ui.Row().Key("fdoc-chk:"+strconv.Itoa(i)).Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Icon(Icon(icon)).Style(s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(color))
							clipped(ch.Summary).Style(s.FontSize(11), s.TextColor(pal.MonoText), s.Grow(1), s.MinWidth(0))
						})
					}
					if doc.Output != "" {
						toggleLabel := locales.MobileFlutterShowOutput()
						if a.flutterDoctorExpanded {
							toggleLabel = locales.MobileFlutterHideOutput()
						}
						ui.Row().Style(s.Align(s.Center)).Children(func() {
							ui.ButtonBase().Key("flutter-doctor-toggle").
								Style(s.Padding(2, 6), s.Radius(5), s.Hover(s.Background(pal.Muted)), colorFade).
								Label(toggleLabel).OnClick(func() {
								a.flutterDoctorExpanded = !a.flutterDoctorExpanded
								a.Notify()
							}).Children(func() {
								ui.Text(toggleLabel).Style(s.FontSize(11), s.TextColor(Accent), s.SingleLine(true))
							})
						})
						if a.flutterDoctorExpanded {
							ui.Column().Style(s.Padding(8, 10), s.Radius(8), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
								ui.Text(doc.Output).Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(pal.MonoText))
							})
						}
					}
				})
			}
		}
		if hasAndroid {
			sdk := m.Android
			caption := tilde(filepath.Join(sdk.Root, "licenses"), a.Home)
			listRow(locales.MobileAndroidLicenses(), false, caption, func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					if sdk.LicensesAccepted {
						aiTag(locales.MobileAndroidLicensesOk(), pal.SuccessSoft, pal.SuccessText).Style(s.NoShrink(true))
					} else {
						aiTag(locales.MobileAndroidLicensesMissing(), pal.WarningSoft, pal.WarningText).Style(s.NoShrink(true))
						if a.BuildPlan != nil {
							sdkRoot := sdk.Root
							ui.Button(locales.MobileAndroidLicensesAccept()).Key("android-accept-licenses").Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() {
								a.acceptAndroidLicenses(sdkRoot)
							})
						}
					}
				})
			})
		}
	})
}

// mobileInstall links the official install pages of the tools not found:
// their installers are large and ask along the way, so Hearth does not
// run them.
func mobileInstall(m inventory.MobileState) {
	type link struct{ name, about, url string }
	var links []link
	if xcodeHere && len(m.Xcodes) == 0 {
		links = append(links, link{"Xcode", locales.MobileInstallXcode(), "https://apps.apple.com/app/xcode/id497799835"})
	}
	if m.Android == nil {
		links = append(links, link{"Android Studio", locales.MobileInstallStudio(), "https://developer.android.com/studio"})
	}
	if m.Flutter == nil {
		links = append(links, link{"Flutter", locales.MobileInstallFlutter(), "https://docs.flutter.dev/get-started/install"})
	}
	if len(links) == 0 {
		return
	}
	listCard(locales.MobileInstall(), "", func() {
		for _, l := range links {
			listRow(l.name, false, l.about, func() {
				ui.Link(locales.MobileInstallOpen()+" ↗", l.url).Key("install:"+l.name).Style(s.FontSize(12.5), s.NoShrink(true))
			})
		}
		cardNote(locales.MobileInstallNote())
	})
}

// mobileEnv is what decides which SDK and JDK the builds take.
func (a *App) mobileEnv(m inventory.MobileState) {
	listCard(locales.MobileEnv(), "", func() {
		if sdk := m.Android; sdk != nil {
			state := locales.MobileDirExists()
			if sdk.Missing {
				state = locales.MobileDirMissing()
			}
			root := sdk.Root
			if sdk.Var != "" {
				listRow(sdk.Var, true, tilde(root, a.Home)+" · "+state, func() {
					if root != "" {
						a.pathActions("mobile-android", root)
					}
				})
			} else {
				listRow("ANDROID_HOME", true, locales.MobileUnset()+" · "+tilde(root, a.Home), func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						if !sdk.Missing && root != "" && a.BuildPlan != nil {
							ui.Button(locales.EnvVarSetButton()).Key("mobile-android-set").Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() {
								a.setEnvVar("ANDROID_HOME", root)
							})
						}
						if root != "" {
							a.pathActions("mobile-android", root)
						}
					})
				})
			}
		}
		javaHome := locales.MobileUnset()
		javaRaw := ""
		if a.Snapshot != nil {
			for _, v := range a.Snapshot.Variables {
				if v.Name == "JAVA_HOME" && v.Terminal != "" {
					javaRaw = v.Terminal
					javaHome = tilde(v.Terminal, a.Home)
				}
			}
		}
		activeJava := a.activeJavaHome()
		listRow(locales.MobileJavaHome(), false, javaHome, func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				if activeJava != "" && a.BuildPlan != nil {
					if javaRaw == "" {
						ui.Button(locales.EnvVarSetButton()).Key("mobile-javahome-set").Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() {
							a.setEnvVar("JAVA_HOME", activeJava)
						})
					} else if activeJava != a.javaHome() {
						ui.Button(locales.EnvVarFixButton()).Key("mobile-javahome-fix").Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() {
							a.setEnvVar("JAVA_HOME", activeJava)
						})
					}
				}
				if javaRaw != "" {
					a.pathActions("mobile-javahome", javaRaw)
				}
			})
		})
		devDir := m.DeveloperDir
		if devDir == "" && a.Snapshot != nil {
			if st, _ := a.Snapshot.Tool("cpp"); st.Cpp != nil && st.Cpp.Base != nil && len(m.Xcodes) > 0 {
				devDir = st.Cpp.Base.Path
			}
		}
		if devDir != "" {
			listRow("xcode-select", true, devDir, func() {
				a.pathActions("mobile-xcode-select", devDir)
			})
		}
	})
}

// mobileRemovable is what Cleanup offers of mobile development, the older
// simulators, unused Android system images, direct DerivedData cleanup, and
// the way to Cleanup.
func (a *App) mobileRemovable(m inventory.MobileState, caches []cleanup.Candidate) {
	listCard(locales.MobileStorageCleanup(), "", func() {
		newest := newestRuntimes(m.Runtimes)
		shown := 0
		for _, rt := range m.Runtimes {
			if rt.Version == newest[rt.Platform] {
				continue
			}
			runtime := rt
			caption := rt.Platform + " " + rt.Version
			if size, ok := a.pathSize(rt.Path); ok {
				caption = formatBytes(size) + " · " + caption
			}
			listRow(locales.MobileOldSimulator(), false, caption, func() {
				if a.BuildPlan != nil {
					ui.Button(locales.RemoveEllipsis()).Key("remove-sim:"+runtime.ID+":"+runtime.Path+":"+runtime.Platform+":"+runtime.Version).Style(s.Height(rowControlHeight), s.NoShrink(true)).
						OnClick(func() { a.removeSimRuntime(runtime) })
				}
			})
			shown++
		}
		if sdk := m.Android; sdk != nil {
			for _, img := range sdk.Images {
				if len(img.AVDs) > 0 {
					continue
				}
				part := img
				caption := img.Name
				if size, ok := a.pathSize(img.Path); ok {
					caption = formatBytes(size) + " · " + caption
				}
				listRow(locales.MobileUnusedImage(), false, caption, func() {
					if a.BuildPlan != nil {
						ui.Button(locales.RemoveEllipsis()).Key("remove-img:"+part.Path).Style(s.Height(rowControlHeight), s.NoShrink(true)).
							OnClick(func() { a.removeAndroidImage(sdk.Root, part) })
					}
				})
				shown++
			}
		}
		for _, cand := range caches {
			cd := cand
			listRow(cacheName(cd.ID), false, formatBytes(cd.Frees())+" · "+locales.MobileRestorable(), func() {
				if a.BuildPlan != nil && ops.Cleans(cd, a.Snapshot) {
					title := a.candidateTitle(cd)
					ui.Button(locales.MobileCleanEllipsis()).Key("clean-mobile-cache:"+cd.ID).Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() {
						snap, target := a.Snapshot, a.dockerTarget()
						a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
							return ops.CleanupPlan([]cleanup.Candidate{cd}, []string{title}, snap, env, target, nil)
						}, a.proposeOrSay)
					})
				}
			})
			shown++
		}
		if shown == 0 {
			cardNote(locales.MobileNothing())
			return
		}
		if len(caches) == 0 {
			return
		}
		ui.ButtonBase().Key("mobile-cleanup").Style(
			s.Direction(s.Vertical), s.Align(s.Start), s.Gap(1), s.Padding(9, 12, 9, 14),
			s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0),
			s.Hover(s.Background(pal.RowHover)), colorFade,
		).Label(locales.MobileOpenCleanup()).OnClick(func() {
			a.cleanupTab = slices.Index(cleanupGroups, cleanup.Caches) + 1
			a.Notify()
			a.router.Push(cleanupPage)
		}).Children(func() {
			ui.Text(locales.MobileOpenCleanup()).Style(s.FontSize(13), s.TextColor(Accent), s.SingleLine(true))
			ui.Text(locales.MobileOpenCleanupCaption()).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
		})
	})
}

// acceptAndroidLicenses proposes accepting Android SDK licenses via sdkmanager.
func (a *App) acceptAndroidLicenses(sdkRoot string) {
	if a.BuildPlan == nil {
		return
	}
	detectFn := a.detect("mobile")
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.AcceptAndroidLicensesPlan(sdkRoot, env, detectFn)
	}, a.proposeOrSay)
}

// removeSimRuntime proposes removing an older simulator runtime via simctl.
func (a *App) removeSimRuntime(rt inventory.SimRuntime) {
	if a.BuildPlan == nil {
		return
	}
	detect := a.detect("mobile")
	runner := a.Runner
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.RemoveSimRuntimePlan(context.Background(), runner, rt, env, detect)
	}, a.proposeOrSay)
}

// removeAndroidImage proposes removing an unused Android system image.
func (a *App) removeAndroidImage(sdkRoot string, img inventory.AndroidPart) {
	if a.BuildPlan == nil {
		return
	}
	detect := a.detect("mobile")
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.RemoveAndroidImagePlan(sdkRoot, img, env, detect)
	}, a.proposeOrSay)
}
