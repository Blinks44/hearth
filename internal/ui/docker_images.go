package ui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/cleanup"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type dockerPullHubState struct {
	lastQuery    string
	searchSeq    int
	searching    bool
	searchErr    string
	results      []docker.HubSearchResult
	cancelSearch func()

	selectedTag map[string]string
	tagsCache   map[string][]string
	tagsLoading map[string]bool
	tagsErr     map[string]string
	tagCancel   map[string]func()
	tagOpenRepo string
}

type dockerImagesState struct {
	target     docker.Target
	watching   string
	revision   int
	stop       func()
	items      []docker.Image
	err        error
	loaded     bool
	filter     int
	query      string
	sort       tableSort
	groups     [2]*bool
	bulk       resourceSelection
	pullOpen   bool
	pullRef    string
	pullHub    dockerPullHubState
	usedByOpen string
	planning   bool
}

func (s *dockerImagesState) cancelPullRequests() {
	if s.pullHub.cancelSearch != nil {
		s.pullHub.cancelSearch()
		s.pullHub.cancelSearch = nil
	}
	for repo, cancel := range s.pullHub.tagCancel {
		if cancel != nil {
			cancel()
		}
		delete(s.pullHub.tagCancel, repo)
	}
	clear(s.pullHub.tagsLoading)
	s.pullHub.searching = false
	s.pullHub.tagOpenRepo = ""
}

func (s *dockerImagesState) resetPullDialog() {
	s.cancelPullRequests()
	s.pullOpen = false
	s.pullRef = ""
	s.pullHub.lastQuery = ""
	s.pullHub.searchSeq++
	s.pullHub.searchErr = ""
	s.pullHub.results = nil
}

func (s *dockerImagesState) stopWatch() {
	if s.stop != nil {
		s.stop()
	}
	s.stop, s.watching = nil, ""
	s.revision++
	s.usedByOpen = ""
	s.planning = false
}

func (a *App) syncDockerImages(t docker.Target, key string) {
	s := &a.engine.images
	if a.engine.view != dockerImages || a.WatchDockerImages == nil {
		key = ""
	}
	if key == s.watching {
		return
	}
	s.stopWatch()
	if t != (docker.Target{}) && s.target != t {
		s.items, s.err, s.loaded = nil, nil, false
		s.resetPullDialog()
		s.usedByOpen = ""
		s.bulk.clear()
	} else if key == "" && !a.WindowHidden {
		s.resetPullDialog()
		s.usedByOpen = ""
		s.bulk.clear()
	}
	if key == "" {
		return
	}
	s.target, s.watching = t, key
	revision := s.revision
	s.stop = a.WatchDockerImages(t, func(items []docker.Image, err error) {
		if s.revision != revision {
			return
		}
		s.err = err
		if err != nil {
			a.NotifyDocker()
			return
		}
		s.items, s.loaded = items, true
		for id := range s.bulk.selected {
			if !slices.ContainsFunc(items, func(item docker.Image) bool { return item.ID == id }) {
				delete(s.bulk.selected, id)
			}
		}
		a.NotifyDocker()
	})
}

const (
	dockerImagesAll = iota
	dockerImagesUsed
	dockerImagesDangling
	dockerImagesEmulated
)

func showDockerImage(item docker.Image, filter int, query, arch string) bool {
	switch {
	case filter == dockerImagesUsed && len(item.Users) == 0:
		return false
	case filter == dockerImagesDangling && !item.Dangling():
		return false
	case filter == dockerImagesEmulated && !item.Emulated(arch):
		return false
	}
	return query == "" || strings.Contains(strings.ToLower(item.ID+" "+item.OS+"/"+item.Architecture), query) ||
		slices.ContainsFunc(item.RepoTags, func(tag string) bool { return strings.Contains(strings.ToLower(tag), query) }) ||
		slices.ContainsFunc(item.RepoDigests, func(digest string) bool { return strings.Contains(strings.ToLower(digest), query) }) ||
		slices.ContainsFunc(item.Users, func(user docker.ImageUser) bool { return strings.Contains(strings.ToLower(user.Name), query) })
}

func (a *App) dockerImagesView() {
	s := &a.engine.images
	s.bulk.onChange = a.NotifyDocker
	filterSig := boundSignal(func() int {
		a.readDocker()
		return s.filter
	}, func(v int) {
		s.filter = v
		a.NotifyDocker()
	})
	querySig := boundSignal(func() string {
		a.readDocker()
		return s.query
	}, func(v string) {
		s.query = v
		a.NotifyDocker()
	})
	loadedMemo := ui.NewMemo(func() bool {
		a.readDocker()
		return s.loaded
	})

	computeFiltered := func() (groups [2][]docker.Image, ids []string, total int64, query, arch string, expand bool) {
		if a.engine.data != nil {
			arch = a.engine.data.Arch
		}
		query = strings.ToLower(strings.TrimSpace(s.query))
		for _, item := range s.items {
			if !showDockerImage(item, s.filter, query, arch) {
				continue
			}
			group := 0
			if item.Dangling() {
				group = 1
			}
			groups[group] = append(groups[group], item)
			ids = append(ids, item.ID)
			total += item.Size
		}
		for i := range groups {
			sortDockerImages(s.sort, groups[i], arch)
			if len(groups[i]) > 0 && !s.groupOpen(i) {
				expand = true
			}
		}
		return
	}

	ui.DynamicOn(loadedMemo.Get, func(loaded bool) {
		if !loaded {
			ui.DynamicOn(func() string {
				a.readDocker()
				if s.err != nil {
					return s.err.Error()
				}
				return ""
			}, func(errMsg string) {
				if errMsg != "" {
					warningRow(errMsg)
				} else if a.WatchDockerImages != nil {
					tableSkeleton(locales.DockerImagesReading())
				}
			})
			return
		}

		ui.DynamicOn(func() string {
			a.readDocker()
			if s.err != nil {
				return s.err.Error()
			}
			return ""
		}, func(errMsg string) {
			if errMsg != "" {
				warningRow(locales.KubeClusterStale(errMsg))
			}
		})

		ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(true), style.NoShrink(true)).Children(func() {
			ui.DynamicOn(func() [4]int {
				a.readDocker()
				arch := ""
				if a.engine.data != nil {
					arch = a.engine.data.Arch
				}
				var counts [4]int
				for _, item := range s.items {
					for tab := range counts {
						if showDockerImage(item, tab, "", arch) {
							counts[tab]++
						}
					}
				}
				return counts
			}, func(counts [4]int) {
				segments("docker-image-filter", filterSig, []segment{
					{locales.TabAll(), strconv.Itoa(counts[dockerImagesAll])},
					{locales.DockerImagesUsed(), strconv.Itoa(counts[dockerImagesUsed])},
					{locales.DockerImagesDangling(), strconv.Itoa(counts[dockerImagesDangling])},
					{locales.DockerImagesEmulation(), strconv.Itoa(counts[dockerImagesEmulated])},
				})
			})
			ui.Box().Style(style.Grow(1))
			ui.Button(locales.DockerImageDownload()+"…").Key("docker-pull").Style(style.Height(controlHeight), style.NoShrink(true)).
				Disabled(func() bool {
					a.readDocker()
					a.readOps()
					return !a.canActOnDockerImages()
				}).OnClick(func() {
				s.pullOpen = true
				a.NotifyDocker()
			})
			ui.SearchField(querySig).
				Placeholder(locales.DockerImageSearch()).Key("docker-image-search").Label(locales.DockerImageSearch()).
				Style(
					style.Height(controlHeight),
					style.MinWidth(110),
					style.Shrink(1),
					style.Dynamic(func() style.Attr {
						if narrow() {
							return style.Width(160)
						}
						return style.Width(270)
					}),
				)
		})

		type imageHeadKey struct {
			narrow bool
			sort   tableSort
			idsKey string
		}
		type cacheKey struct {
			show bool
			size int64
		}
		type bulkKey struct {
			count  int
			canAct bool
		}

		workloadPanesWithFooter(func() {
			ui.DynamicOn(func() imageHeadKey {
				a.readDocker()
				_, ids, _, _, _, _ := computeFiltered()
				return imageHeadKey{
					narrow: narrow(),
					sort:   s.sort,
					idsKey: strings.Join(ids, "\x00"),
				}
			}, func(k imageHeadKey) {
				var ids []string
				if k.idsKey != "" {
					ids = strings.Split(k.idsKey, "\x00")
				}
				tracks := dockerImageTracks(k.narrow)
				sortHead(tracks, func() {
					s.bulk.checkbox("image-select-all", locales.KubeBulkSelectAll(), ids)
				}, &s.sort, a.NotifyDocker,
					sortCol(locales.KubeClusterName(), "name"),
					sortCol(locales.KubeClusterStatus(), "status"),
					sortCol(locales.DockerImageUsers(), "users"),
					sortColRight(locales.DockerImageSize(), "size"),
					sortColRight(locales.DockerContainerCreated(), "created"),
					sortColumn{},
				)
			})
		}, func() {
			ui.DynamicOn(narrowReader(), func(isNarrow bool) {
				tracks := dockerImageTracks(isNarrow)
				for i := range 2 {
					groupIdx := i
					a.dockerImageGroup(groupIdx, tracks, computeFiltered)
				}
			})
			ui.Show(func() bool {
				a.readDocker()
				_, ids, _, _, _, _ := computeFiltered()
				return len(ids) == 0
			}, func() {
				ui.Text(locales.DockerImagesEmpty()).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted), style.Padding(12, 16))
			})
			ui.DynamicOn(func() cacheKey {
				a.readDocker()
				a.readSnap()
				query := strings.ToLower(strings.TrimSpace(s.query))
				size := a.dockerImageCacheSize()
				return cacheKey{
					show: s.filter == dockerImagesAll && query == "" && size > 0,
					size: size,
				}
			}, func(ck cacheKey) {
				if !ck.show {
					return
				}
				workloadSelectionRow(pal.Line).Key("docker-image-build-cache").Style(style.MinHeight(40), style.Align(style.Center)).Children(func() {
					ui.Box().Style(style.Width(18), style.NoShrink(true))
					ui.Text(locales.DockerImageBuildCache()).Style(style.FontSize(13), style.FontWeight(600))
					aiTag(formatBytes(ck.size), pal.Muted, style.Palette.TextMuted)
					ui.Box().Style(style.Grow(1))
					a.dockerImageCleanup()
				})
			})
			ui.Show(func() bool {
				a.readDocker()
				s.bulk.signal().Get()
				return len(s.bulk.selected) > 0
			}, func() {
				ui.Box().Style(style.Height(56), style.NoShrink(true))
			})
		}, func() {
			ui.Row().Style(style.Gap(8), style.Padding(8, 14), style.Align(style.Center), style.Background(style.Palette.Background), style.NoShrink(true)).Children(func() {
				ui.Text(func() string {
					a.readDocker()
					_, ids, total, _, _, _ := computeFiltered()
					return locales.CleanupImageCount(len(ids)) + " · " + formatBytes(total)
				}).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Grow(1))
				ui.Show(func() bool {
					a.readDocker()
					_, ids, _, _, _, _ := computeFiltered()
					return len(ids) > 0
				}, func() {
					ui.Button(func() string {
						a.readDocker()
						_, _, _, _, _, expand := computeFiltered()
						if expand {
							return locales.DockerExpandAll()
						}
						return locales.DockerCollapseAll()
					}).Key("image-expand-all").Style(style.Height(24), style.NoShrink(true)).OnClick(func() {
						_, _, _, _, _, expand := computeFiltered()
						for i := range s.groups {
							s.groups[i] = new(expand)
						}
						a.NotifyDocker()
					})
				})
			})
		}, "", nil)

		ui.DynamicOn(func() bulkKey {
			a.readDocker()
			a.readOps()
			s.bulk.signal().Get()
			count := 0
			for _, item := range s.items {
				if s.bulk.selected[item.ID] {
					count++
				}
			}
			if count == 0 {
				return bulkKey{}
			}
			return bulkKey{count: count, canAct: a.canActOnDockerImages()}
		}, func(k bulkKey) {
			if k.count == 0 {
				return
			}
			a.dockerImageBulkBar()
		})
	})
}

func dockerImageTracks(isNarrow bool) []style.Track {
	if isNarrow {
		return []style.Track{style.Fixed(18), style.Fr(1), style.Fixed(128), style.Fixed(104), style.Fixed(62), style.Fixed(52), style.Fixed(54)}
	}
	return []style.Track{style.Fixed(18), style.Fr(1), style.Fixed(172), style.Fixed(186), style.Fixed(70), style.Fixed(80), style.Fixed(54)}
}

func sortDockerImages(s tableSort, items []docker.Image, arch string) {
	statusRank := func(item docker.Image) int {
		switch {
		case item.Emulated(arch):
			return 0
		case slices.ContainsFunc(item.Users, func(user docker.ImageUser) bool { return user.Active }):
			return 1
		case len(item.Users) > 0:
			return 2
		default:
			return 3
		}
	}
	sortRows(s, items, map[string]func(x, y docker.Image) int{
		"name": func(x, y docker.Image) int {
			return cmp.Compare(strings.ToLower(x.Name()), strings.ToLower(y.Name()))
		},
		"status": func(x, y docker.Image) int {
			if n := cmp.Compare(statusRank(x), statusRank(y)); n != 0 {
				return n
			}
			return cmp.Compare(strings.ToLower(x.Name()), strings.ToLower(y.Name()))
		},
		"users": func(x, y docker.Image) int {
			return cmp.Compare(len(x.Users), len(y.Users))
		},
		"size": func(x, y docker.Image) int {
			return cmp.Compare(x.Size, y.Size)
		},
		"created": func(x, y docker.Image) int {
			return x.Created.Compare(y.Created)
		},
	})
}

func (s *dockerImagesState) groupOpen(i int) bool {
	if open := s.groups[i]; open != nil {
		return *open
	}
	return i == 0 || s.filter != dockerImagesAll || strings.TrimSpace(s.query) != ""
}

func (a *App) dockerImageGroup(group int, tracks []style.Track, computeFiltered func() ([2][]docker.Image, []string, int64, string, string, bool)) {
	s := &a.engine.images
	name := locales.DockerImagesTagged()
	if group == 1 {
		name = locales.DockerImagesDanglingGroup()
	}
	groupItems := func() []docker.Image {
		a.readDocker()
		groups, _, _, _, _, _ := computeFiltered()
		return groups[group]
	}
	type summaryKey struct {
		count int
		size  int64
	}
	ui.Show(func() bool {
		return len(groupItems()) > 0
	}, func() {
		ui.Column().Key(fmt.Sprintf("image-group-%d", group)).Children(func() {
			line := workloadSelectionRow(pal.Line).Key(fmt.Sprintf("image-group-row-%d", group)).Style(
				style.Align(style.Center),
				style.Background(style.Palette.Background),
				style.Hover(style.Background(pal.RowHover)),
				colorFade,
			)
			line.Children(func() {
				ui.Column().Style(style.Width(18), style.NoShrink(true)).Children(func() {
					ui.DynamicOn(func() string {
						items := groupItems()
						ids := make([]string, len(items))
						for i, item := range items {
							ids[i] = item.ID
						}
						return strings.Join(ids, "\x00")
					}, func(idsKey string) {
						var ids []string
						if idsKey != "" {
							ids = strings.Split(idsKey, "\x00")
						}
						s.bulk.checkbox("image-select-group", locales.KubeBulkSelect(name), ids)
					})
				})
				btn := ui.ButtonBase().Key("image-group").Style(style.MinHeight(40), style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center), style.Justify(style.Start)).Label(name).OnClick(func() {
					s.groups[group] = new(!s.groupOpen(group))
					a.NotifyDocker()
				})
				btn.Children(func() {
					ui.Box().Style(
						style.Width(14), style.Height(14), style.NoShrink(true),
						style.Align(style.Center), style.Justify(style.Center),
						style.Rotate(func() float32 {
							a.readDocker()
							if s.groupOpen(group) {
								return 90
							}
							return 0
						}),
						ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 160 * time.Millisecond}}),
					).Children(func() {
						ui.Icon(Icon("chevron-right")).Style(style.Width(14), style.Height(14), style.TextColor(pal.TextFaint))
					})
					clipped(name).Style(style.FontSize(13), style.FontWeight(600), style.MinWidth(0))
					ui.DynamicOn(func() summaryKey {
						items := groupItems()
						var size int64
						for _, item := range items {
							size += item.Size
						}
						return summaryKey{count: len(items), size: size}
					}, func(sk summaryKey) {
						aiTag(strconv.Itoa(sk.count)+" · "+formatBytes(sk.size), pal.Muted, style.Palette.TextMuted).Style(style.NoShrink(true))
					})
				})
				if group == 1 {
					a.dockerImageCleanup()
				}
				ui.Box().Style(style.Width(24))
			})
			ui.Show(func() bool {
				a.readDocker()
				return s.groupOpen(group)
			}, func() {
				ui.Column().Key("image-group-items").Children(func() {
					ui.For(func() []string {
						items := groupItems()
						ids := make([]string, len(items))
						for i, item := range items {
							ids[i] = item.ID
						}
						return ids
					}, func(id string) string { return id }, func(id string) {
						a.dockerImageRow(id, tracks)
					})
				})
			})
		})
	})
}

func (a *App) dockerImageCacheSize() int64 {
	if a.Sizes != nil && a.dockerTarget().Context == a.engine.images.target.Context {
		for _, row := range a.Sizes.Docker {
			if row.Type == "Build Cache" {
				return row.Bytes
			}
		}
	}
	return 0
}

func (a *App) dockerImageCleanup() {
	ui.Button(locales.ChangesOpenCleanup()).Key("docker-image-cleanup").Style(style.Height(24), style.NoShrink(true)).OnClick(func() {
		a.cleanupTab = slices.Index(cleanupGroups, cleanup.Docker) + 1
		a.cleanupFilter = ""
		a.router.Push(cleanupPage)
	})
}

func (a *App) dockerImageRow(id string, tracks []style.Track) {
	s := &a.engine.images
	peekItem := func() (docker.Image, bool) {
		if i := slices.IndexFunc(s.items, func(img docker.Image) bool { return img.ID == id }); i >= 0 {
			return s.items[i], true
		}
		return docker.Image{}, false
	}
	currentItem := func() (docker.Image, bool) {
		a.readDocker()
		return peekItem()
	}
	currentArch := func() string {
		if a.engine.data != nil {
			return a.engine.data.Arch
		}
		return ""
	}

	type nameKey struct {
		name     string
		tags     string
		digests  string
		platform string
		tagCount int
	}
	type statusKey struct {
		activeUser bool
		userCount  int
		emulated   bool
		arch       string
	}
	type usedByKey struct {
		ctx      string
		usersSig string
	}
	type actionsKey struct {
		unused bool
		canAct bool
	}

	menu := func(m *ui.Menu) {
		item, ok := peekItem()
		if !ok {
			return
		}
		m.Item(locales.KubeCopyName()).Icon(menuIcon("copy")).OnClick(func() {
			copyName(item.Name())
		})
		m.Item(locales.DockerImageCopyID()).Icon(menuIcon("copy")).OnClick(func() {
			copyName(item.ID)
		})
		if a.canActOnDockerImages() && len(item.RepoTags) > 1 {
			m.Separator()
			for _, tag := range item.RepoTags {
				tagCopy := tag
				m.Item(locales.DockerImageUntag(tagCopy)).Icon(menuIcon("x")).OnClick(func() {
					a.planDockerImageUntag(item, tagCopy)
				})
			}
		}
		if a.canActOnDockerImages() {
			m.Separator()
			dangerItem(m.Item(locales.DockerContainerRemove() + "…").Icon(menuIcon("trash-2"))).OnClick(func() {
				a.planDockerImageRemoval([]docker.Image{item})
			})
		}
	}

	row := ui.Column().Key(id).Style(
		style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0),
		style.Dynamic(func() style.Attr {
			item, ok := currentItem()
			if ok && item.Emulated(currentArch()) {
				return style.Of(style.Background(pal.WarningSoft.Alpha(0.22)), style.Hover(style.Background(pal.WarningSoft.Alpha(0.50))))
			}
			return style.Hover(style.Background(pal.RowHover))
		}),
		colorFade,
	)
	contextMenu(row, menu)

	initialItem, _ := peekItem()
	shortID := strings.TrimPrefix(id, "sha256:")
	row.Children(func() {
		resourceGrid(ui.Box(), tracks).Style(style.Padding(6, 16), style.MinHeight(44)).Children(func() {
			s.bulk.checkbox("docker-select-image", locales.KubeBulkSelect(initialItem.Name()), []string{id})
			ui.DynamicOn(func() nameKey {
				item, ok := currentItem()
				if !ok {
					return nameKey{}
				}
				return nameKey{
					name:     item.Name(),
					tags:     strings.Join(item.RepoTags, "\n"),
					digests:  strings.Join(item.RepoDigests, "\n"),
					platform: strings.Trim(strings.Join([]string{item.OS, item.Architecture}, "/"), "/"),
					tagCount: len(item.RepoTags),
				}
			}, func(k nameKey) {
				tags := strings.TrimSpace(k.tags + "\n" + k.digests)
				ui.Row().Style(style.Gap(10), style.Padding(0, 0, 0, 10), style.Align(style.Center), style.MinWidth(0)).Children(func() {
					dockerTechTile(k.name, 26, nil)
					ui.Column().Style(style.Gap(1), style.Grow(1), style.MinWidth(0)).Children(func() {
						clipped(k.name).Style(style.Font(FontMono), style.FontSize(12.5)).Tooltip(strings.TrimSpace(k.name + "\n" + tags))
						sub := strings.TrimSpace(k.platform + "  " + shortID[:min(12, len(shortID))])
						if k.tagCount > 1 {
							sub = strings.TrimSpace(sub + " · " + locales.DockerImageTagsCount(k.tagCount))
						}
						ui.Text(sub).Style(style.SingleLine(true), style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint)).Tooltip(k.platform + " · " + id)
					})
				})
			})
			ui.DynamicOn(func() statusKey {
				item, ok := currentItem()
				if !ok {
					return statusKey{}
				}
				arch := currentArch()
				return statusKey{
					activeUser: slices.ContainsFunc(item.Users, func(user docker.ImageUser) bool { return user.Active }),
					userCount:  len(item.Users),
					emulated:   item.Emulated(arch),
					arch:       arch,
				}
			}, func(sk statusKey) {
				item, ok := peekItem()
				if !ok {
					return
				}
				status, bg, fg := locales.KubeStorageUnused(), pal.Muted, style.Palette.TextMuted
				switch {
				case sk.activeUser:
					status, bg, fg = locales.DockerImagesUsed(), pal.SuccessSoft, pal.SuccessText
				case sk.userCount > 0:
					status = locales.DockerImageStoppedUser()
				}
				var issue *rowIssue
				if sk.emulated {
					issue = &rowIssue{
						key:      "docker-image:" + item.ID,
						label:    locales.Details() + " · " + item.Name(),
						severity: issueWarning,
						title:    item.Architecture + " · " + locales.DockerImagesEmulation(),
						body:     locales.DockerImageEmulationHint(item.Architecture, sk.arch),
					}
				}
				a.workloadStatusIssue(status, bg, fg, issue)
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
					b.WriteByte(':')
					b.WriteString(u.Name)
				}
				return usedByKey{ctx: s.target.Context, usersSig: b.String()}
			}, func(uk usedByKey) {
				item, ok := peekItem()
				if !ok {
					return
				}
				var users []string
				for _, user := range item.Users {
					users = append(users, user.Name)
				}
				a.dockerUsedByCell(item.ID, uk.ctx, item.Users, strings.Join(users, ", "))
			})
			clipped(func() string {
				item, ok := currentItem()
				if !ok {
					return "—"
				}
				return formatBytes(item.Size)
			}).Style(style.Font(FontMono), style.FontSize(11.5), style.TextAlign(style.End), style.TextColor(style.Palette.Text))
			createdEl := clipped(func() string {
				item, ok := currentItem()
				if !ok || item.Created.IsZero() {
					return "—"
				}
				return age(item.Created)
			}).Style(style.Font(FontMono), style.FontSize(11.5), style.TextAlign(style.End), style.TextColor(style.Palette.Text))
			if !initialItem.Created.IsZero() {
				createdEl.Tooltip(initialItem.Created.Local().Format(time.DateTime))
			}
			ui.Row().Style(style.Gap(2), style.Align(style.Center), style.Justify(style.End)).Children(func() {
				rowMenu(iconButton("ellipsis", locales.MoreActions()), menu)
				ui.DynamicOn(func() actionsKey {
					a.readOps()
					item, ok := currentItem()
					if !ok {
						return actionsKey{}
					}
					return actionsKey{
						unused: len(item.Users) == 0,
						canAct: a.canActOnDockerImages(),
					}
				}, func(ak actionsKey) {
					if ak.unused && ak.canAct {
						hoverDangerIconButton("trash-2", locales.DockerContainerRemove()+"…", func() {
							if cur, ok := peekItem(); ok {
								a.planDockerImageRemoval([]docker.Image{cur})
							}
						})
					} else {
						disabledIconButton("trash-2", locales.DockerContainerRemove()+"…")
					}
				})
			})
		})
	})
}

func (a *App) dockerUsedByCell(imageID, contextName string, users []docker.ImageUser, tooltip string) {
	if len(users) == 0 {
		ui.Text("—").Style(style.SingleLine(true), style.Font(FontMono), style.FontSize(11.5), style.MinWidth(0))
		return
	}
	if contextName == "" {
		clipped(tooltip).Style(style.Font(FontMono), style.FontSize(11.5), style.MinWidth(0))
		return
	}
	s := &a.engine.images
	ui.Row().Style(style.Gap(4), style.Align(style.Center), style.MinWidth(0)).Children(func() {
		first := users[0]
		link := ui.ButtonBase().Key("user-0-"+first.Name).Style(style.Radius(4), style.Padding(1, 3), style.MinWidth(0), style.Shrink(1), style.Hover(style.Background(pal.Subtle))).
			Label(first.Name).
			OnClick(func() { a.requestDockerContainer(contextName, first.ID, first.Name, true, false) })
		link.Children(func() {
			tipIfTruncated(ui.Text(first.Name).Style(style.SingleLine(true), style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.AccentInk), style.MinWidth(0)), first.Name)
		})
		if len(users) > 1 {
			moreLabel := "+" + strconv.Itoa(len(users)-1)
			popOpen := boundSignal(func() bool {
				a.readDocker()
				return s.usedByOpen == imageID
			}, func(v bool) {
				if v {
					s.usedByOpen = imageID
				} else if s.usedByOpen == imageID {
					s.usedByOpen = ""
				}
				a.NotifyDocker()
			})
			more := ui.ButtonBase().Key("used-by-more:"+imageID).Style(
				style.Radius(6), style.Padding(2, 6), style.NoShrink(true),
				style.Background(pal.Muted), style.TextColor(style.Palette.TextMuted),
				style.When(popOpen.Get, style.Background(pal.AccentSoft), style.TextColor(pal.AccentInk)),
				style.Hover(style.Background(pal.AccentSoft), style.TextColor(pal.AccentInk)),
			).Label(moreLabel).Tooltip(tooltip).OnClick(func() {
				popOpen.Set(!popOpen.Peek())
			})
			more.Children(func() {
				ui.Text(moreLabel).Style(style.Font(FontMono), style.FontSize(11), style.FontWeight(500), style.SingleLine(true))
			})
			styledPopover(more, popOpen, func() {
				ui.Column().Style(style.Gap(2), style.MinWidth(180), style.MaxWidth(320)).Children(func() {
					for i, u := range users {
						user := u
						item := ui.ButtonBase().Key("used-by-item-"+strconv.Itoa(i)+"-"+user.ID).
							Style(style.Width(style.Fill), style.Radius(7), style.Padding(6, 10), style.Align(style.Center), style.Gap(6), style.Hover(style.Background(colorMenuHoverBg)), colorFade).
							Label(user.Name).OnClick(func() {
							popOpen.Set(false)
							a.requestDockerContainer(contextName, user.ID, user.Name, true, false)
						})
						item.Children(func() {
							tipIfTruncated(clipped(user.Name).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0)), user.Name)
							ui.Icon(Icon("chevron-right")).Style(style.Width(12), style.Height(12), style.TextColor(pal.TextFaint), style.NoShrink(true))
						})
					}
				})
			})
		}
	})
}

func (a *App) canActOnDockerImages() bool {
	s := &a.engine.images
	return a.canPlanDocker() && !s.planning && s.err == nil && a.engine.err == nil
}

func (a *App) dockerPullDialog() {
	s := &a.engine.images
	openSig := boundSignal(func() bool {
		a.readDocker()
		if !s.pullOpen && (s.pullHub.cancelSearch != nil || len(s.pullHub.tagCancel) > 0 || s.pullHub.tagOpenRepo != "") {
			s.cancelPullRequests()
		}
		return s.pullOpen
	}, func(v bool) {
		s.pullOpen = v
		if !v {
			s.cancelPullRequests()
		}
		a.NotifyDocker()
	})
	pullRefSig := boundSignal(func() string {
		a.readDocker()
		return s.pullRef
	}, func(v string) {
		s.pullRef = v
		a.syncDockerHubSearch(strings.TrimSpace(v))
		a.NotifyDocker()
	})

	submitPull := func(raw string) {
		ref := strings.TrimSpace(raw)
		if !a.canActOnDockerImages() || !ops.ValidDockerImageRef(ref) {
			return
		}
		openSig.Set(false)
		target := s.target
		a.buildDockerImagePlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
			return ops.PlanDockerPull(target, env, ref)
		})
	}

	onInputSubmit := func() {
		ref := strings.TrimSpace(pullRefSig.Peek())
		if ref == "" {
			return
		}
		if docker.IsRegistryRef(ref) || strings.ContainsAny(ref, ":@") || a.SearchDockerHub == nil {
			submitPull(ref)
			return
		}
		if q := hubSearchQuery(ref); q != "" {
			a.startDockerHubSearch(q)
		}
	}

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		panelW := float32(700)
		if narrowPeek() {
			panelW = 640
		}
		styleDialogPanel(backdrop, panel, panelW)

		// Header
		ui.Row().Style(style.Padding(16, dialogPadX, 14, dialogPadX), style.Gap(12), style.Align(style.Center), style.Width(style.Fill), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(func() string {
					a.readGeneral()
					return locales.DockerImageDownload()
				}).Style(style.FontSize(dialogTitlePx), style.FontWeight(600))
				ui.Text(func() string {
					a.readGeneral()
					return locales.DockerPullSubtitle()
				}).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
			dialogCloseButton("docker-pull-x", locales.DockerPullClose(), func() {
				openSig.Set(false)
			})
		})

		// Search / reference input
		ui.Row().Style(style.Padding(14, dialogPadX, 12, dialogPadX), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.TextInput(pullRefSig).
				Placeholder(locales.DockerPullSearchPlaceholder()).
				OnSubmit(onInputSubmit).
				Key("docker-image-reference").
				Label(locales.DockerImageSearch()).
				AutoFocus().
				Style(style.Height(36), style.Grow(1), style.MinWidth(0))
			ui.Show(func() bool { return pullRefSig.Get() != "" }, func() {
				iconButton("x", locales.SettingsClear()).OnClick(func() {
					pullRefSig.Set("")
				})
			})
		})

		// Body (3 states: empty popular grid, direct registry pull, Docker Hub search)
		type pullBodyKey struct {
			trimmed      string
			searching    bool
			searchErr    string
			searchSeq    int
			resultsCount int
			canAct       bool
			selectedTags string
		}
		ui.ScrollView().Key("docker-pull-body").Style(style.MaxHeight(400)).Children(func() {
			ui.Column().Style(style.Padding(0, dialogPadX, 16, dialogPadX), style.Gap(12)).Children(func() {
				ui.DynamicOn(func() pullBodyKey {
					a.readDocker()
					a.readOps()
					trimmed := strings.TrimSpace(pullRefSig.Get())
					var tagSig strings.Builder
					for _, r := range s.pullHub.results {
						tagSig.WriteString(r.Name)
						tagSig.WriteByte(':')
						tagSig.WriteString(s.selectedHubTag(r.Name))
						tagSig.WriteByte('\x00')
					}
					return pullBodyKey{
						trimmed:      trimmed,
						searching:    s.pullHub.searching,
						searchErr:    s.pullHub.searchErr,
						searchSeq:    s.pullHub.searchSeq,
						resultsCount: len(s.pullHub.results),
						canAct:       a.canActOnDockerImages(),
						selectedTags: tagSig.String(),
					}
				}, func(k pullBodyKey) {
					a.syncDockerHubSearch(k.trimmed)
					switch {
					case k.trimmed == "":
						a.dockerPullPopularGrid(submitPull)
					case docker.IsRegistryRef(k.trimmed):
						a.dockerPullDirectCard(k.trimmed)
					default:
						a.dockerPullHubSection(k.trimmed, submitPull)
					}
				})
			})
		})

		// Footer
		ui.Row().Style(style.Gap(actionButtonGap), style.Padding(12, dialogPadX), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			clipped(func() string {
				a.readDocker()
				return locales.DockerPullFooterContext(cmp.Or(s.target.Context, "default"))
			}).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.Grow(1), style.MinWidth(0))
			ui.Button(func() string {
				a.readGeneral()
				return locales.DockerPullClose()
			}).Key("docker-pull-close").Style(style.Height(controlHeight)).OnClick(func() {
				openSig.Set(false)
			})
			ui.Show(func() bool {
				trimmed := strings.TrimSpace(pullRefSig.Get())
				return docker.IsRegistryRef(trimmed) || (trimmed != "" && a.SearchDockerHub == nil)
			}, func() {
				ui.PrimaryButton(locales.DockerImageReview()).Key("docker-image-review").Style(style.Height(controlHeight)).
					Disabled(func() bool {
						a.readDocker()
						a.readOps()
						trimmed := strings.TrimSpace(pullRefSig.Get())
						return !a.canActOnDockerImages() || !ops.ValidDockerImageRef(trimmed)
					}).
					OnClick(func() { submitPull(strings.TrimSpace(pullRefSig.Peek())) })
			})
		})
	})
}

func (a *App) dockerPullPopularGrid(submitPull func(string)) {
	ui.Column().Style(style.Gap(2)).Children(func() {
		ui.Text(locales.DockerPullPopularTitle()).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Text))
		ui.Text(locales.DockerPullPopularHint()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
	})
	popular := docker.PopularOfficialImages()
	for i := 0; i < len(popular); i += 2 {
		ui.Row().Key("popular-row-" + strconv.Itoa(i)).Style(style.Gap(10)).Children(func() {
			for j := i; j < i+2 && j < len(popular); j++ {
				img := popular[j]
				ui.Row().Key("popular-card-"+img.Ref).Style(style.Grow(1), style.MinWidth(0), style.Gap(10), style.Padding(10, 12), style.Radius(8), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line), style.Align(style.Center)).Children(func() {
					dockerTechTile(img.Ref, 30, nil)
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						clipped(img.Title).Style(style.FontSize(13), style.FontWeight(600))
						clippedTip(img.Ref, FontMono, 11, 0).Style(style.TextColor(pal.TextFaint))
					})
					ui.Button(locales.DockerPullAction()).Key("docker-popular-pull:"+img.Ref).
						Label(locales.DockerImageDownload()+" "+img.Ref).
						Style(style.Height(26), style.Padding(0, 10), style.NoShrink(true)).
						Disabled(!a.canActOnDockerImages()).
						OnClick(func() { submitPull(img.Ref) })
				})
			}
		})
	}
}

func (a *App) dockerPullDirectCard(ref string) {
	s := &a.engine.images
	valid := ops.ValidDockerImageRef(ref)
	ui.Column().Key("docker-pull-direct-card").Style(style.Radius(10), style.Padding(14, 16), style.Gap(10), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			dockerTechTile(ref, 32, nil)
			clippedTip(ref, FontMono, 13, 600).Style(style.Grow(1), style.MinWidth(0))
			aiTag(locales.DockerPullDirectBadge(), pal.AccentSoft, pal.AccentInk).Style(style.NoShrink(true))
		})
		ui.Text(locales.DockerPullDirectHint()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		if !valid {
			ui.Text(locales.DockerImageReferenceInvalid()).Style(style.FontSize(11.5), style.TextColor(style.Palette.Warning))
		} else {
			ui.Box().Style(style.Width(style.Fill), style.Radius(6), style.Padding(8, 10), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
				ui.Text(dockerPullPreviewCommand(s.target.Context, ref)).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.MonoText))
			})
		}
	})
}

func (a *App) dockerPullHubSection(trimmed string, submitPull func(string)) {
	s := &a.engine.images
	valid := ops.ValidDockerImageRef(trimmed)
	hasExplicitTag := strings.ContainsAny(trimmed, ":@")
	showedDirectRow := false

	if hasExplicitTag {
		if valid {
			showedDirectRow = true
			a.dockerPullDirectActionRow(trimmed, submitPull)
		} else {
			ui.Text(locales.DockerImageReferenceInvalid()).Style(style.FontSize(11.5), style.TextColor(style.Palette.Warning))
		}
	}

	if a.SearchDockerHub == nil {
		if !showedDirectRow && !hasExplicitTag {
			a.dockerPullDirectCard(trimmed)
		}
		return
	}

	if s.pullHub.searching {
		ui.Row().Key("docker-hub-loading").Style(style.Padding(16, 12), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(locales.DockerPullSearching()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
		})
		return
	}

	if s.pullHub.searchErr != "" {
		ui.Column().Key("docker-hub-error").Style(style.Radius(8), style.Padding(12, 14), style.Gap(6), style.Background(pal.WarningSoft), style.BorderWidth(1), style.BorderColor(pal.WarningText.Alpha(0.25))).Children(func() {
			ui.Text(locales.DockerPullHubUnavailable(s.pullHub.searchErr)).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(pal.WarningText))
			ui.Text(locales.DockerPullOfflineDirectHint()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		})
		if valid && !showedDirectRow {
			a.dockerPullDirectActionRow(trimmed, submitPull)
		}
		return
	}

	if len(s.pullHub.results) == 0 {
		ui.Text(locales.DockerPullNoResults()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.Padding(12, 4))
		if valid && !showedDirectRow {
			a.dockerPullDirectActionRow(trimmed, submitPull)
		}
		return
	}

	ui.Text(locales.DockerPullHubResults(len(s.pullHub.results))).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint))
	ui.Column().Key("docker-hub-results").Style(style.Radius(8), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(pal.Line), style.Background(style.Palette.Background)).Children(func() {
		for i, res := range s.pullHub.results {
			a.dockerPullHubRow(res, i > 0, submitPull)
		}
	})
}

func (a *App) dockerPullDirectActionRow(ref string, submitPull func(string)) {
	ui.Row().Key("docker-pull-direct-row").Style(style.Radius(8), style.Padding(9, 12), style.Gap(10), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line), style.Align(style.Center)).Children(func() {
		dockerTechTile(ref, 26, nil)
		clippedTip(ref, FontMono, 12.5, 500).Style(style.Grow(1), style.MinWidth(0))
		ui.PrimaryButton(locales.DockerPullDirectAction(ref)).Key("docker-pull-direct-btn").
			Style(style.Height(26), style.Padding(0, 10), style.NoShrink(true)).
			Disabled(!a.canActOnDockerImages()).
			OnClick(func() { submitPull(ref) })
	})
}

func (a *App) dockerPullHubRow(res docker.HubSearchResult, topBorder bool, submitPull func(string)) {
	s := &a.engine.images
	selectedTag := s.selectedHubTag(res.Name)

	row := ui.Row().Key("hub-row:"+res.Name).Style(style.Gap(10), style.Padding(9, 12), style.MinHeight(52), style.Align(style.Center), style.Hover(style.Background(pal.RowHover)))
	if topBorder {
		row.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
	}
	row.Children(func() {
		dockerTechTile(res.Name, 28, nil)
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
				clippedTip(res.Name, FontMono, 12.5, 600).Style(style.MinWidth(0))
				if res.Official {
					aiTag(locales.DockerPullOfficial(), pal.SuccessSoft, pal.SuccessText).Style(style.NoShrink(true))
				}
				if res.Stars > 0 {
					ui.Row().Style(style.Gap(3), style.Align(style.Center), style.NoShrink(true)).Children(func() {
						ui.Icon(Icon("star")).Style(style.Width(11), style.Height(11), style.TextColor(pal.TextFaint))
						ui.Text(formatCompactCount(res.Stars)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
					})
				}
			})
			if res.Description != "" {
				clippedTip(res.Description, "", 11.5, 0).Style(style.TextColor(style.Palette.TextMuted))
			}
		})

		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			tagOpenSig := boundSignal(func() bool {
				a.readDocker()
				return s.pullHub.tagOpenRepo == res.Name
			}, func(v bool) {
				if v {
					s.pullHub.tagOpenRepo = res.Name
					if _, cached := s.pullHub.tagsCache[res.Name]; !cached && !s.pullHub.tagsLoading[res.Name] {
						a.loadDockerHubTags(res.Name)
					}
				} else if s.pullHub.tagOpenRepo == res.Name {
					s.pullHub.tagOpenRepo = ""
				}
				a.NotifyDocker()
			})
			tagBtn := ui.ButtonBase().Key("docker-hub-tag:"+res.Name).Style(
				style.Width(114), style.Height(26), style.Padding(0, 8), style.Radius(6),
				style.BorderWidth(1), style.BorderColor(pal.ControlBorder),
				style.Background(style.Palette.Background),
				style.When(tagOpenSig.Get, style.Background(pal.Subtle)),
				style.Hover(style.Background(pal.Subtle)),
				style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(4),
			).Label(locales.DockerPullTag() + ": " + res.Name + " (" + selectedTag + ")").OnClick(func() {
				tagOpenSig.Set(!tagOpenSig.Peek())
			})
			tagBtn.Children(func() {
				tipIfTruncated(clipped(selectedTag).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0)), selectedTag)
				ui.Icon(Icon("chevron-down")).Style(style.Width(12), style.Height(12), style.TextColor(pal.TextFaint), style.NoShrink(true))
			})

			styledPopover(tagBtn, tagOpenSig, func() {
				a.dockerPullTagPopover(res.Name, selectedTag, tagOpenSig)
			})

			ui.Button(locales.DockerPullAction()).Key("docker-hub-pull:"+res.Name).
				Label(locales.DockerImageDownload()+" "+res.Name).
				Style(style.Height(26), style.Padding(0, 10), style.NoShrink(true)).
				Disabled(!a.canActOnDockerImages()).
				OnClick(func() { submitPull(res.Name + ":" + selectedTag) })
		})
	})
}

func (a *App) dockerPullTagPopover(repo, current string, tagOpenSig *ui.Signal[bool]) {
	s := &a.engine.images
	type tagPopKey struct {
		loading  bool
		errText  string
		tagCount int
		firstTag string
	}
	ui.Column().Key("hub-tags:"+repo).Style(style.Width(180), style.Padding(6), style.Gap(2)).Children(func() {
		ui.DynamicOn(func() tagPopKey {
			a.readDocker()
			tags := s.pullHub.tagsCache[repo]
			first := ""
			if len(tags) > 0 {
				first = tags[0]
			}
			return tagPopKey{
				loading:  s.pullHub.tagsLoading[repo],
				errText:  s.pullHub.tagsErr[repo],
				tagCount: len(tags),
				firstTag: first,
			}
		}, func(k tagPopKey) {
			if k.loading {
				ui.Text(locales.DockerPullLoadingTags()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Padding(6, 8))
				return
			}
			if k.errText != "" {
				ui.Text(k.errText).Style(style.FontSize(11), style.TextColor(pal.WarningText), style.Padding(4, 8))
			}
			tags := s.pullHub.tagsCache[repo]
			if len(tags) == 0 {
				tags = []string{"latest"}
			}
			ui.ScrollView().Style(style.MaxHeight(220)).Children(func() {
				ui.Column().Style(style.Gap(2)).Children(func() {
					for _, tg := range tags {
						tagName := tg
						chosen := tagName == current
						item := ui.ButtonBase().Key("hub-tag-opt:"+tagName).Style(
							style.Width(style.Fill), style.Height(26), style.Padding(0, 8), style.Radius(5),
							style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6),
							style.When(chosen, style.Background(pal.RowHover)),
							style.Hover(style.Background(pal.RowHover)),
						).Label(tagName).OnClick(func() {
							if s.pullHub.selectedTag == nil {
								s.pullHub.selectedTag = map[string]string{}
							}
							s.pullHub.selectedTag[repo] = tagName
							tagOpenSig.Set(false)
						})
						item.Children(func() {
							clipped(tagName).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
							if chosen {
								ui.Icon(Icon("check")).Style(style.Width(12), style.Height(12), style.TextColor(pal.AccentInk), style.NoShrink(true))
							}
						})
					}
				})
			})
		})
	})
}

func (s *dockerImagesState) selectedHubTag(repo string) string {
	if s.pullHub.selectedTag != nil {
		if tag := s.pullHub.selectedTag[repo]; tag != "" {
			return tag
		}
	}
	return "latest"
}

func (a *App) syncDockerHubSearch(trimmed string) {
	s := &a.engine.images
	if trimmed == "" || docker.IsRegistryRef(trimmed) {
		if s.pullHub.cancelSearch != nil {
			s.pullHub.cancelSearch()
			s.pullHub.cancelSearch = nil
		}
		s.pullHub.lastQuery = ""
		s.pullHub.searching = false
		s.pullHub.searchErr = ""
		s.pullHub.results = nil
		return
	}
	q := hubSearchQuery(trimmed)
	if q == "" {
		if s.pullHub.cancelSearch != nil {
			s.pullHub.cancelSearch()
			s.pullHub.cancelSearch = nil
		}
		s.pullHub.lastQuery = ""
		s.pullHub.searching = false
		s.pullHub.searchErr = ""
		s.pullHub.results = nil
		return
	}
	if q == s.pullHub.lastQuery {
		return
	}
	a.startDockerHubSearch(q)
}

func (a *App) startDockerHubSearch(query string) {
	s := &a.engine.images
	if s.pullHub.cancelSearch != nil {
		s.pullHub.cancelSearch()
		s.pullHub.cancelSearch = nil
	}
	s.pullHub.lastQuery = query
	s.pullHub.searchErr = ""
	s.pullHub.tagOpenRepo = ""
	if a.SearchDockerHub == nil {
		s.pullHub.searching = false
		s.pullHub.results = nil
		return
	}
	s.pullHub.searchSeq++
	seq := s.pullHub.searchSeq
	s.pullHub.searching = true
	s.pullHub.cancelSearch = a.SearchDockerHub(query, func(results []docker.HubSearchResult, err error) {
		if s.pullHub.searchSeq != seq {
			return
		}
		s.pullHub.searching = false
		s.pullHub.cancelSearch = nil
		if err != nil {
			s.pullHub.searchErr = err.Error()
			s.pullHub.results = nil
			a.NotifyDocker()
			return
		}
		s.pullHub.searchErr = ""
		s.pullHub.results = results
		a.NotifyDocker()
	})
}

func (a *App) loadDockerHubTags(repo string) {
	s := &a.engine.images
	if a.LoadDockerHubTags == nil {
		return
	}
	if s.pullHub.tagsLoading == nil {
		s.pullHub.tagsLoading = map[string]bool{}
	}
	if s.pullHub.tagsCache == nil {
		s.pullHub.tagsCache = map[string][]string{}
	}
	if s.pullHub.tagsErr == nil {
		s.pullHub.tagsErr = map[string]string{}
	}
	if s.pullHub.tagCancel == nil {
		s.pullHub.tagCancel = map[string]func(){}
	}
	if prev := s.pullHub.tagCancel[repo]; prev != nil {
		prev()
	}
	s.pullHub.tagsLoading[repo] = true
	delete(s.pullHub.tagsErr, repo)
	rev := s.revision
	s.pullHub.tagCancel[repo] = a.LoadDockerHubTags(repo, func(tags []docker.HubTag, err error) {
		if s.revision != rev {
			return
		}
		delete(s.pullHub.tagsLoading, repo)
		delete(s.pullHub.tagCancel, repo)
		if err != nil {
			s.pullHub.tagsErr[repo] = err.Error()
			a.NotifyDocker()
			return
		}
		names := make([]string, 0, len(tags))
		for _, tg := range tags {
			if tg.Name != "" {
				names = append(names, tg.Name)
			}
		}
		if len(names) == 0 {
			names = []string{"latest"}
		}
		s.pullHub.tagsCache[repo] = names
		a.NotifyDocker()
	})
}

func hubSearchQuery(raw string) string {
	s := strings.TrimSpace(raw)
	if i := strings.IndexByte(s, '@'); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, ':'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

func dockerPullPreviewCommand(contextName, ref string) string {
	if contextName != "" {
		return "docker --context " + contextName + " image pull -- " + ref
	}
	return "docker image pull -- " + ref
}

func formatCompactCount(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	default:
		return strconv.Itoa(n)
	}
}

func (a *App) dockerImageBulkBar() {
	s := &a.engine.images
	var selected []docker.Image
	for _, item := range s.items {
		if s.bulk.selected[item.ID] {
			selected = append(selected, item)
		}
	}
	if len(selected) == 0 {
		return
	}
	a.floatingBulkBar("docker-image-bulk", locales.DockerSelected(len(selected)), func() {
		s.bulk.clear()
		a.NotifyDocker()
	}, func(_, dangerFg, dangerBg style.Color) {
		bulkAction("trash-2", locales.DockerContainerRemove()+"…", dangerFg, dangerBg, !a.canActOnDockerImages(), func() {
			a.planDockerImageRemoval(selected)
		}).Key("docker-image-bulk-remove")
	})
}

func (a *App) planDockerImageRemoval(items []docker.Image) {
	target := a.engine.images.target
	runner := cmp.Or[run.Runner](a.Runner, run.Exec{})
	a.buildDockerImagePlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.PlanDockerImageRemoval(context.Background(), runner, target, env, items)
	})
}

func (a *App) planDockerImageUntag(item docker.Image, tag string) {
	target := a.engine.images.target
	runner := cmp.Or[run.Runner](a.Runner, run.Exec{})
	a.buildDockerImagePlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.PlanDockerImageUntag(context.Background(), runner, target, env, item, tag)
	})
}

func (a *App) buildDockerImagePlan(build func(sysenv.Env, ops.Terminal) (ops.Plan, error)) {
	if !a.canActOnDockerImages() {
		return
	}
	s := &a.engine.images
	revision := s.revision
	s.planning = true
	a.NotifyDocker()
	a.BuildPlan(build, func(p ops.Plan, err error) {
		if s.revision != revision {
			return
		}
		s.planning = false
		a.NotifyDocker()
		if a.canActOnDockerImages() && a.router.Path() == dockerEnginePage &&
			a.router.Query("context") == s.target.Context && a.engine.view == dockerImages {
			a.proposeOrSay(p, err)
		}
	})
}
