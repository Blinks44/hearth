package ui

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type dockerResourceSlot struct {
	items        []docker.Resource
	err, sizeErr error
	loaded       bool
	filter       int
	query        string
	collapsed    bool
	sort         tableSort
	bulk         resourceSelection
}

type dockerResourcesState struct {
	target   docker.Target
	kind     docker.ResourceKind
	watching string
	revision int
	stop     func()
	planning bool
	slots    [2]dockerResourceSlot
}

func dockerResourceSlotIndex(kind docker.ResourceKind) int {
	if kind == docker.NetworkResource {
		return 1
	}
	return 0
}

func (s *dockerResourcesState) stopWatch() {
	if s.stop != nil {
		s.stop()
	}
	s.watching, s.stop = "", nil
	s.revision++
	s.planning = false
}

func (a *App) syncDockerResources(target docker.Target, key string) {
	s := &a.engine.resources
	var kind docker.ResourceKind
	switch a.engine.view {
	case dockerVolumes:
		kind = docker.VolumeResource
	case dockerNetworks:
		kind = docker.NetworkResource
	}
	if kind == "" || a.WatchDockerResources == nil {
		key = ""
	}
	if key == s.watching && (key == "" || kind == s.kind) {
		return
	}
	s.stopWatch()
	if target != (docker.Target{}) && s.target != target {
		for i := range s.slots {
			s.slots[i].items, s.slots[i].err, s.slots[i].sizeErr, s.slots[i].loaded = nil, nil, nil, false
			s.slots[i].bulk.clear()
		}
	} else if (key == "" && !a.WindowHidden) || s.kind != kind {
		s.slots[0].bulk.clear()
		s.slots[1].bulk.clear()
	}
	if key == "" {
		return
	}
	s.target, s.kind, s.watching = target, kind, key
	index := dockerResourceSlotIndex(kind)
	revision := s.revision
	s.stop = a.WatchDockerResources(target, kind, func(items []docker.Resource, err, sizeErr error) {
		if s.revision != revision {
			return
		}
		slot := &s.slots[index]
		slot.err, slot.sizeErr = err, sizeErr
		if err == nil {
			slot.items, slot.loaded = items, true
			for id := range slot.bulk.selected {
				if !slices.ContainsFunc(items, func(item docker.Resource) bool { return item.ID == id }) {
					delete(slot.bulk.selected, id)
				}
			}
		}
		a.NotifyDocker()
	})
}

const (
	dockerResourceAll = iota
	dockerResourceUsed
	dockerResourceUnused
)

func dockerResourceStatus(kind docker.ResourceKind, item docker.Resource) int {
	if kind == docker.NetworkResource && item.SystemNetwork() {
		return dockerResourceAll
	}
	if len(item.Users) > 0 {
		return dockerResourceUsed
	}
	return dockerResourceUnused
}

func matchesDockerResource(item docker.Resource, query string) bool {
	return strings.Contains(strings.ToLower(item.Name+" "+item.Project+" "+item.Driver+" "+strings.Join(item.Subnets, " ")), query) ||
		slices.ContainsFunc(item.Users, func(user docker.ResourceUser) bool {
			return strings.Contains(strings.ToLower(user.Name+" "+user.Project), query)
		})
}

func (a *App) dockerResourcesView() {
	s := &a.engine.resources
	index := a.engine.view - dockerVolumes
	slot := &s.slots[index]
	kind := docker.VolumeResource
	if index == 1 {
		kind = docker.NetworkResource
	}
	reading, empty := locales.DockerVolumesReading(), locales.DockerVolumesEmpty()
	search, name, unused := locales.DockerVolumeSearch(), locales.DockerVolumesLocal(), locales.DockerNetworksUnused()
	column, hint := locales.DockerImageSize(), locales.DockerVolumesHint()
	if index == 1 {
		reading, empty = locales.DockerNetworksReading(), locales.DockerNetworksEmpty()
		search, name, unused = locales.DockerNetworkSearch(), locales.DockerViewNetworks(), locales.DockerNetworksUnused()
		column, hint = locales.DockerNetworkDriver(), locales.DockerNetworksHint()
	}

	filterSig := boundSignal(func() int {
		a.readDocker()
		return slot.filter
	}, func(v int) {
		slot.filter = v
		a.NotifyDocker()
	})
	querySig := boundSignal(func() string {
		a.readDocker()
		return slot.query
	}, func(v string) {
		slot.query = v
		a.NotifyDocker()
	})

	loadedMemo := ui.NewMemo(func() bool {
		a.readDocker()
		return slot.loaded
	})

	ui.DynamicOn(loadedMemo.Get, func(loaded bool) {
		if !loaded {
			ui.DynamicOn(func() string {
				a.readDocker()
				if slot.err != nil {
					return slot.err.Error()
				}
				return ""
			}, func(errMsg string) {
				if errMsg != "" {
					warningRow(errMsg)
				} else {
					tableSkeleton(reading)
				}
			})
			return
		}

		type errBannerKey struct {
			errMsg     string
			sizeErrMsg string
		}
		ui.DynamicOn(func() errBannerKey {
			a.readDocker()
			var k errBannerKey
			if slot.err != nil {
				k.errMsg = slot.err.Error()
			}
			if slot.sizeErr != nil {
				k.sizeErrMsg = slot.sizeErr.Error()
			}
			return k
		}, func(k errBannerKey) {
			if k.errMsg != "" {
				warningRow(locales.KubeClusterStale(k.errMsg))
			}
			if k.sizeErrMsg != "" {
				infoBanner(locales.DockerVolumeSizeUnavailable(k.sizeErrMsg), nil)
			}
		})

		ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(true), style.NoShrink(true)).Children(func() {
			ui.DynamicOn(func() [3]int {
				a.readDocker()
				var counts [3]int
				for _, item := range slot.items {
					status := dockerResourceStatus(kind, item)
					if status != dockerResourceAll {
						counts[status]++
					}
				}
				counts[dockerResourceAll] = len(slot.items)
				return counts
			}, func(counts [3]int) {
				segments("docker-resource-filter", filterSig, []segment{
					{locales.TabAll(), strconv.Itoa(counts[dockerResourceAll])},
					{locales.DockerImagesUsed(), strconv.Itoa(counts[dockerResourceUsed])},
					{unused, strconv.Itoa(counts[dockerResourceUnused])},
				})
			})
			ui.Box().Style(style.Grow(1))
			ui.SearchField(querySig).Placeholder(search).Key("docker-resource-search").Label(search).
				Style(
					style.Height(controlHeight),
					style.MinWidth(110),
					style.Shrink(1),
					style.Dynamic(func() style.Attr {
						if narrow() {
							return style.Width(220)
						}
						return style.Width(270)
					}),
				)
		})

		computeFiltered := func() (items []docker.Resource, selectableIDs []string, total int64, allSizes bool, query string) {
			allSizes = true
			query = strings.ToLower(strings.TrimSpace(slot.query))
			for _, item := range slot.items {
				status := dockerResourceStatus(kind, item)
				if (slot.filter == dockerResourceAll || status == slot.filter) && matchesDockerResource(item, query) {
					items = append(items, item)
					if kind != docker.NetworkResource || !item.SystemNetwork() {
						selectableIDs = append(selectableIDs, item.ID)
					}
					if item.Size >= 0 {
						total += item.Size
					} else {
						allSizes = false
					}
				}
			}
			sortDockerResources(slot.sort, items, kind)
			return
		}

		tracksFor := func(isNarrow bool) []style.Track {
			if isNarrow {
				return []style.Track{style.Fixed(18), style.Fr(1), style.Fixed(132), style.Fixed(94), style.Fixed(64), style.Fixed(54), style.Fixed(54)}
			}
			return []style.Track{style.Fixed(18), style.Fr(1), style.Fixed(152), style.Fixed(200), style.Fixed(70), style.Fixed(86), style.Fixed(54)}
		}

		type headKey struct {
			narrow bool
			sort   tableSort
			idsKey string
		}

		workloadPanes(func() {
			ui.DynamicOn(func() headKey {
				a.readDocker()
				_, selectableIDs, _, _, _ := computeFiltered()
				return headKey{
					narrow: narrow(),
					sort:   slot.sort,
					idsKey: strings.Join(selectableIDs, "\x00"),
				}
			}, func(k headKey) {
				var selectableIDs []string
				if k.idsKey != "" {
					selectableIDs = strings.Split(k.idsKey, "\x00")
				}
				tracks := tracksFor(k.narrow)
				metricCol := sortCol(column, "metric")
				if kind == docker.VolumeResource {
					metricCol.right = true
				}
				sortHead(tracks, func() {
					slot.bulk.checkbox("resource-select-all", locales.KubeBulkSelectAll(), selectableIDs)
				}, &slot.sort, a.NotifyDocker,
					sortCol(locales.KubeClusterName(), "name"),
					sortCol(locales.KubeClusterStatus(), "status"),
					sortCol(locales.DockerImageUsers(), "users"),
					metricCol,
					sortColRight(locales.DockerContainerCreated(), "created"),
					sortColumn{},
				)
			})
		}, func() {
			ui.Show(func() bool {
				a.readDocker()
				items, _, _, _, _ := computeFiltered()
				return len(items) == 0
			}, func() {
				ui.Text(empty).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted), style.Padding(12, 16))
			}, func() {
				line := workloadSelectionRow(pal.Line).Key("docker-resource-group-row").Style(
					style.Align(style.Center),
					style.Background(style.Palette.Background),
					style.Dynamic(func() style.Attr {
						a.readDocker()
						if strings.TrimSpace(slot.query) == "" {
							return style.Hover(style.Background(pal.RowHover))
						}
						return style.Of()
					}),
					colorFade,
				)
				line.Children(func() {
					ui.Column().Style(style.Width(18), style.NoShrink(true)).Children(func() {
						ui.DynamicOn(func() string {
							a.readDocker()
							_, selectableIDs, _, _, _ := computeFiltered()
							return strings.Join(selectableIDs, "\x00")
						}, func(idsKey string) {
							var selectableIDs []string
							if idsKey != "" {
								selectableIDs = strings.Split(idsKey, "\x00")
							}
							slot.bulk.checkbox("resource-select-group", locales.KubeBulkSelect(name), selectableIDs)
						})
					})
					btn := ui.ButtonBase().Key("docker-resource-group").Style(style.MinHeight(40), style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center), style.Justify(style.Start)).Label(name).
						Disabled(func() bool {
							a.readDocker()
							return strings.TrimSpace(slot.query) != ""
						}).
						OnClick(func() {
							open := !slot.collapsed || strings.TrimSpace(slot.query) != ""
							slot.collapsed = open
							a.NotifyDocker()
						})
					btn.Children(func() {
						ui.Box().Style(
							style.Width(14), style.Height(14), style.NoShrink(true),
							style.Align(style.Center), style.Justify(style.Center),
							style.Dynamic(func() style.Attr {
								a.readDocker()
								if !slot.collapsed || strings.TrimSpace(slot.query) != "" {
									return style.Rotate(90)
								}
								return style.Rotate(0)
							}),
							ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 160 * time.Millisecond}}),
						).Children(func() {
							ui.Icon(Icon("chevron-right")).Style(style.Width(14), style.Height(14), style.TextColor(pal.TextFaint))
						})
						clipped(name).Style(style.FontSize(13), style.FontWeight(600), style.MinWidth(0))
						ui.DynamicOn(func() string {
							a.readDocker()
							items, _, total, allSizes, _ := computeFiltered()
							summary := strconv.Itoa(len(items))
							if kind == docker.VolumeResource && allSizes && len(items) > 0 {
								summary += " · " + formatBytes(total)
							}
							return summary
						}, func(summary string) {
							aiTag(summary, pal.Muted, style.Palette.TextMuted).Style(style.NoShrink(true))
						})
					})
					ui.Show(func() bool { return !narrow() }, func() {
						clippedTip(hint, "", 11, 0).Style(style.TextColor(pal.TextFaint))
					})
				})
				ui.Show(func() bool {
					a.readDocker()
					return !slot.collapsed || strings.TrimSpace(slot.query) != ""
				}, func() {
					ui.DynamicOn(narrowReader(), func(isNarrow bool) {
						tracks := tracksFor(isNarrow)
						ui.Column().Key("docker-resource-items").Children(func() {
							ui.For(func() []string {
								a.readDocker()
								items, _, _, _, _ := computeFiltered()
								ids := make([]string, len(items))
								for i, item := range items {
									ids[i] = item.ID
								}
								return ids
							}, func(id string) string { return id }, func(id string) {
								a.dockerResourceRow(kind, slot, id, tracks)
							})
						})
					})
				})
				ui.Show(func() bool {
					slot.bulk.signal().Get()
					return len(slot.bulk.selected) > 0
				}, func() {
					ui.Box().Style(style.Height(56), style.NoShrink(true))
				})
			})
		}, "", nil)

		type bulkKey struct {
			count  int
			canAct bool
		}
		ui.DynamicOn(func() bulkKey {
			a.readDocker()
			a.readOps()
			slot.bulk.signal().Get()
			count := 0
			for _, item := range slot.items {
				if slot.bulk.selected[item.ID] {
					count++
				}
			}
			if count == 0 {
				return bulkKey{}
			}
			return bulkKey{
				count:  count,
				canAct: a.canActOnDockerResources(),
			}
		}, func(k bulkKey) {
			if k.count == 0 {
				return
			}
			a.dockerResourceBulkBar(slot, k.count, k.canAct)
		})
	})
}

func sortDockerResources(s tableSort, items []docker.Resource, kind docker.ResourceKind) {
	statusRank := func(item docker.Resource) int {
		switch {
		case kind == docker.NetworkResource && item.SystemNetwork():
			return 0
		case slices.ContainsFunc(item.Users, func(user docker.ResourceUser) bool { return user.Active }):
			return 1
		case len(item.Users) > 0:
			return 2
		default:
			return 3
		}
	}
	sortRows(s, items, map[string]func(x, y docker.Resource) int{
		"name": func(x, y docker.Resource) int {
			return cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
		},
		"status": func(x, y docker.Resource) int {
			if n := cmp.Compare(statusRank(x), statusRank(y)); n != 0 {
				return n
			}
			return cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
		},
		"users": func(x, y docker.Resource) int {
			return cmp.Compare(len(x.Users), len(y.Users))
		},
		"metric": func(x, y docker.Resource) int {
			if kind == docker.VolumeResource {
				return cmp.Compare(x.Size, y.Size)
			}
			return cmp.Compare(strings.ToLower(x.Driver), strings.ToLower(y.Driver))
		},
		"created": func(x, y docker.Resource) int {
			return x.Created.Compare(y.Created)
		},
	})
}

func (a *App) dockerResourceRow(kind docker.ResourceKind, slot *dockerResourceSlot, id string, tracks []style.Track) {
	peekItem := func() (docker.Resource, bool) {
		if idx := slices.IndexFunc(slot.items, func(item docker.Resource) bool { return item.ID == id }); idx >= 0 {
			return slot.items[idx], true
		}
		return docker.Resource{}, false
	}
	currentItem := func() (docker.Resource, bool) {
		a.readDocker()
		return peekItem()
	}
	remove := locales.DockerContainerRemove() + "…"
	menu := func(m *ui.Menu) {
		item, ok := peekItem()
		if !ok {
			return
		}
		system := kind == docker.NetworkResource && item.SystemNetwork()
		m.Item(locales.KubeCopyName()).Icon(menuIcon("copy")).OnClick(func() {
			copyName(item.Name)
		})
		if !system && a.canActOnDockerResources() {
			m.Separator()
			dangerItem(m.Item(remove).Icon(menuIcon("trash-2"))).OnClick(func() {
				a.planDockerResourcesRemoval([]docker.Resource{item})
			})
		}
	}

	initialItem, _ := peekItem()
	initialSystem := kind == docker.NetworkResource && initialItem.SystemNetwork()

	row := ui.Column().Key(id).Style(
		style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0),
		style.Hover(style.Background(pal.RowHover)),
		colorFade,
	)
	contextMenu(row, menu)

	type nameKey struct {
		name   string
		detail string
	}
	type statusKey struct {
		system   bool
		active   bool
		hasUsers bool
	}
	type usedByKey struct {
		contextName string
		project     string
		users       string
	}
	type createdKey struct {
		created string
		date    string
	}
	type actionKey struct {
		canRemove bool
	}

	row.Children(func() {
		resourceGrid(ui.Box(), tracks).Style(style.Padding(6, 16), style.MinHeight(44)).Children(func() {
			var boxIDs []string
			if !initialSystem {
				boxIDs = []string{id}
			}
			slot.bulk.checkbox("docker-select-resource", locales.KubeBulkSelect(initialItem.Name), boxIDs)
			ui.DynamicOn(func() nameKey {
				item, ok := currentItem()
				if !ok {
					return nameKey{}
				}
				detail := strings.Join(item.Subnets, ", ")
				if item.Project != "" {
					detail = strings.Trim(strings.Join([]string{item.Project, detail}, " · "), " ·")
				}
				return nameKey{name: item.Name, detail: detail}
			}, func(k nameKey) {
				ui.Column().Style(style.Gap(1), style.MinWidth(0)).Children(func() {
					clippedTip(k.name, FontMono, 12.5, 0)
					if k.detail != "" {
						clippedTip(k.detail, FontMono, 10.5, 0).Style(style.TextColor(pal.TextFaint))
					}
				})
			})
			ui.DynamicOn(func() statusKey {
				item, ok := currentItem()
				if !ok {
					return statusKey{}
				}
				return statusKey{
					system:   kind == docker.NetworkResource && item.SystemNetwork(),
					active:   slices.ContainsFunc(item.Users, func(user docker.ResourceUser) bool { return user.Active }),
					hasUsers: len(item.Users) > 0,
				}
			}, func(k statusKey) {
				status, bg, fg := locales.KubeStorageUnused(), pal.Muted, style.Palette.TextMuted
				switch {
				case k.system:
					status = locales.DockerNetworkSystem()
				case k.active:
					status, bg, fg = locales.DockerImagesUsed(), pal.SuccessSoft, pal.SuccessText
				case k.hasUsers:
					status = locales.DockerImageStoppedUser()
				}
				workloadStatus(status, bg, fg)
			})
			ui.DynamicOn(func() usedByKey {
				item, ok := currentItem()
				if !ok {
					return usedByKey{}
				}
				var b strings.Builder
				for i, u := range item.Users {
					if i > 0 {
						b.WriteByte('\x00')
					}
					b.WriteString(u.ID)
					b.WriteByte('\x01')
					b.WriteString(u.Name)
					b.WriteByte('\x01')
					b.WriteString(u.Project)
				}
				return usedByKey{
					contextName: a.engine.resources.target.Context,
					project:     item.Project,
					users:       b.String(),
				}
			}, func(_ usedByKey) {
				item, ok := peekItem()
				if !ok {
					return
				}
				var users []string
				for _, user := range item.Users {
					label := user.Name
					if user.Project != "" && user.Project != item.Project {
						label += " · " + user.Project
					}
					users = append(users, label)
				}
				names := strings.Join(users, ", ")
				if names == "" {
					names = "—"
				}
				a.dockerResourceUsedByCell(a.engine.resources.target.Context, item.Project, item.Users, names)
			})
			ui.DynamicOn(func() string {
				item, ok := currentItem()
				if !ok {
					return "—"
				}
				if kind == docker.VolumeResource {
					if item.Size >= 0 {
						return formatBytes(item.Size)
					}
					return "—"
				}
				return item.Driver
			}, func(metric string) {
				if kind == docker.VolumeResource {
					metricCell(metric, style.Palette.Text, "")
				} else {
					clippedTip(metric, "", 11.5, 0)
				}
			})
			ui.DynamicOn(func() createdKey {
				item, ok := currentItem()
				if !ok || item.Created.IsZero() {
					return createdKey{created: "—"}
				}
				return createdKey{
					created: age(item.Created),
					date:    item.Created.Local().Format(time.DateTime),
				}
			}, func(k createdKey) {
				metricCell(k.created, style.Palette.Text, k.date)
			})
			ui.Row().Style(style.Gap(2), style.Align(style.Center), style.Justify(style.End)).Children(func() {
				rowMenu(iconButton("ellipsis", locales.MoreActions()), menu)
				ui.DynamicOn(func() actionKey {
					a.readOps()
					item, ok := currentItem()
					if !ok {
						return actionKey{}
					}
					system := kind == docker.NetworkResource && item.SystemNetwork()
					return actionKey{canRemove: !system && len(item.Users) == 0 && a.canActOnDockerResources()}
				}, func(k actionKey) {
					if k.canRemove {
						hoverDangerIconButton("trash-2", remove, func() {
							if item, ok := peekItem(); ok {
								a.planDockerResourcesRemoval([]docker.Resource{item})
							}
						})
					} else {
						disabledIconButton("trash-2", remove)
					}
				})
			})
		})
		ui.Show(func() bool {
			item, ok := currentItem()
			if !ok {
				return false
			}
			system := kind == docker.NetworkResource && item.SystemNetwork()
			return !system && len(item.Users) == 0
		}, func() {
			hint := locales.DockerVolumeUnusedHint()
			if kind == docker.NetworkResource {
				hint = locales.DockerNetworkUnusedHint()
			}
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Padding(0, 16, 7, 44)).Children(func() {
				ui.Icon(Icon("info")).Style(style.Width(12), style.Height(12), style.NoShrink(true), style.TextColor(pal.TextFaint))
				ui.Text(hint).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.Grow(1), style.MinWidth(0))
			})
		})
	})
}

func (a *App) dockerResourceUsedByCell(contextName, itemProject string, users []docker.ResourceUser, tooltip string) {
	if len(users) == 0 {
		clipped("—").Style(style.Font(FontMono), style.FontSize(11.5), style.MinWidth(0))
		return
	}
	if contextName == "" {
		clippedTip(tooltip, FontMono, 11.5, 0).Style(style.MinWidth(0))
		return
	}
	row := ui.Row().Style(style.Gap(4), style.Align(style.Center), style.MinWidth(0), style.Overflow(style.Clip))
	if len(users) > 1 {
		row.Tooltip(tooltip)
	}
	row.Children(func() {
		for i, u := range users {
			user := u
			if i > 0 {
				ui.Text(",").Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
			}
			label := user.Name
			if user.Project != "" && user.Project != itemProject {
				label += " · " + user.Project
			}
			link := ui.ButtonBase().Key("res-user-"+strconv.Itoa(i)+"-"+user.Name).Style(style.Radius(4), style.Padding(1, 3)).
				Label(label).
				OnClick(func() { a.requestDockerContainer(contextName, user.ID, user.Name, true, false) })
			link.Style(style.Hover(style.Background(pal.Subtle)))
			link.Children(func() {
				tipIfTruncated(clipped(label).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.AccentInk)), label)
			})
		}
	})
}

func (a *App) dockerResourceBulkBar(slot *dockerResourceSlot, count int, canAct bool) {
	if count == 0 {
		return
	}
	a.floatingBulkBar("docker-resource-bulk", locales.DockerSelected(count), func() {
		slot.bulk.clear()
		a.NotifyDocker()
	}, func(_, dangerFg, dangerBg style.Color) {
		bulkAction("trash-2", locales.DockerContainerRemove()+"…", dangerFg, dangerBg, !canAct, func() {
			var selected []docker.Resource
			for _, item := range slot.items {
				if slot.bulk.selected[item.ID] {
					selected = append(selected, item)
				}
			}
			a.planDockerResourcesRemoval(selected)
		}).Key("docker-resource-bulk-remove")
	})
}

func (a *App) canActOnDockerResources() bool {
	s := &a.engine.resources
	slot := &s.slots[dockerResourceSlotIndex(s.kind)]
	return a.canPlanDocker() && s.watching != "" && !s.planning && slot.err == nil && a.engine.err == nil
}

func (a *App) planDockerResourcesRemoval(items []docker.Resource) {
	if !a.canActOnDockerResources() || len(items) == 0 {
		return
	}
	s := &a.engine.resources
	target, kind, revision, view := s.target, s.kind, s.revision, a.engine.view
	runner := cmp.Or[run.Runner](a.Runner, run.Exec{})
	s.planning = true
	a.NotifyDocker()
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.PlanDockerResourcesRemoval(context.Background(), runner, target, env, kind, items)
	}, func(p ops.Plan, err error) {
		if revision != s.revision {
			return
		}
		s.planning = false
		a.NotifyDocker()
		if a.canActOnDockerResources() && a.router.Path() == dockerEnginePage &&
			a.router.Query("context") == target.Context && a.engine.view == view {
			a.proposeOrSay(p, err)
		}
	})
}
