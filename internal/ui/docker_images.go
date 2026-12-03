package ui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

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
			return
		}
		s.items, s.loaded = items, true
		for id := range s.bulk.selected {
			if !slices.ContainsFunc(items, func(item docker.Image) bool { return item.ID == id }) {
				delete(s.bulk.selected, id)
			}
		}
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

func (a *App) dockerImagesView(c *ui.Context) {
	s := &a.engine.images
	if !s.loaded {
		if s.err != nil {
			warningRow(c, s.err.Error())
		} else if a.WatchDockerImages != nil {
			tableSkeleton(c, locales.DockerImagesReading())
		}
		return
	}
	if s.err != nil {
		warningRow(c, locales.KubeClusterStale(s.err.Error()))
	}
	arch := a.engine.data.Arch
	var counts [4]int
	for _, item := range s.items {
		for tab := range counts {
			if showDockerImage(item, tab, "", arch) {
				counts[tab]++
			}
		}
	}
	ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Shrink(0).Children(func() {
		segments(c, "docker-image-filter", &s.filter, []segment{
			{locales.TabAll(), strconv.Itoa(counts[dockerImagesAll])},
			{locales.DockerImagesUsed(), strconv.Itoa(counts[dockerImagesUsed])},
			{locales.DockerImagesDangling(), strconv.Itoa(counts[dockerImagesDangling])},
			{locales.DockerImagesEmulation(), strconv.Itoa(counts[dockerImagesEmulated])},
		})
		ui.Box(c).Grow(1)
		ui.Button(c.Key("docker-pull"), locales.DockerImageDownload()+"…").Height(controlHeight).Shrink(0).
			Disabled(!a.canActOnDockerImages()).OnClick(func() { s.pullOpen = true })
		width := float32(270)
		if narrow(c) {
			width = 160
		}
		ui.SearchField(c.Key("docker-image-search"), &s.query).Label(locales.DockerImageSearch()).
			Placeholder(locales.DockerImageSearch()).Height(controlHeight).Width(width).MinWidth(110).Shrink(1)
	})
	var groups [2][]docker.Image
	var ids []string
	var total int64
	query := strings.ToLower(strings.TrimSpace(s.query))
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
	}
	tracks := dockerImageTracks(c)
	hasBulk := len(s.bulk.selected) > 0
	workloadPanes(c.Key("docker-image-panes"), func() {
		sortHead(c, tracks, func() {
			s.bulk.checkbox(c, "image-select-all", locales.KubeBulkSelectAll(), ids)
		}, &s.sort,
			sortColumn{locales.KubeClusterName(), "name"},
			sortColumn{locales.KubeClusterStatus(), "status"},
			sortColumn{locales.DockerImageUsers(), "users"},
			sortColumn{locales.DockerImageSize(), "size"},
			sortColumn{locales.DockerContainerCreated(), "created"},
			sortColumn{"", ""},
		)
	}, func() {
		expand := false
		for i, items := range groups {
			if len(items) > 0 {
				open := s.groupOpen(i)
				expand = expand || !open
				a.dockerImageGroup(c.Key(strconv.Itoa(i)), i, items, tracks, arch, open)
			}
		}
		if len(ids) == 0 {
			ui.Text(c, locales.DockerImagesEmpty()).FontSize(13).TextColor(c.Theme().TextMuted).Padding(12, 16).Wrap()
		}
		pal := Colors(c.Theme())
		if cacheSize := a.dockerImageCacheSize(); s.filter == dockerImagesAll && query == "" && cacheSize > 0 {
			workloadSelectionRow(c, pal.Line).MinHeight(40).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Width(18).Shrink(0)
				ui.Text(c, locales.DockerImageBuildCache()).FontSize(13).FontWeight(600)
				aiTag(c, formatBytes(cacheSize), pal.Muted, c.Theme().TextMuted)
				ui.Box(c).Grow(1)
				a.dockerImageCleanup(c)
			})
		}
		ui.Row(c).Gap(8).Padding(8, 14).AlignItems(ui.Center).Background(pal.Subtle).Shrink(0).Children(func() {
			ui.Text(c, locales.CleanupImageCount(len(ids))+" · "+formatBytes(total)).FontSize(11.5).TextColor(c.Theme().TextMuted).Grow(1).Wrap()
			if len(ids) > 0 {
				label := locales.DockerCollapseAll()
				if expand {
					label = locales.DockerExpandAll()
				}
				ui.Button(c.Key("image-expand-all"), label).Height(24).Shrink(0).OnClick(func() {
					for i := range groups {
						s.groups[i] = new(expand)
					}
				})
			}
		})
		if hasBulk {
			ui.Box(c).Height(56).Shrink(0)
		}
	}, "", nil)
	a.dockerImageBulkBar(c)
}

func dockerImageTracks(c *ui.Context) []ui.Track {
	if narrow(c) {
		return []ui.Track{ui.Fixed(18), ui.Fr(1), ui.Fixed(128), ui.Fixed(104), ui.Fixed(62), ui.Fixed(52), ui.Fixed(54)}
	}
	return []ui.Track{ui.Fixed(18), ui.Fr(1), ui.Fixed(172), ui.Fixed(186), ui.Fixed(70), ui.Fixed(80), ui.Fixed(54)}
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

func (a *App) dockerImageGroup(c *ui.Context, group int, items []docker.Image, tracks []ui.Track, arch string, open bool) {
	s := &a.engine.images
	pal := Colors(c.Theme())
	name := locales.DockerImagesTagged()
	if group == 1 {
		name = locales.DockerImagesDanglingGroup()
	}
	var ids []string
	var size int64
	for _, item := range items {
		ids = append(ids, item.ID)
		size += item.Size
	}
	ui.Column(c).Children(func() {
		line := workloadSelectionRow(c.Key("image-group-row"), pal.Line).AlignItems(ui.Center)
		line.Children(func() {
			ui.Column(c).Width(18).Shrink(0).Children(func() {
				s.bulk.checkbox(c, "image-select-group", locales.KubeBulkSelect(name), ids)
			})
			btn := ui.ButtonBase(c.Key("image-group")).MinHeight(40).Grow(1).MinWidth(0).Gap(8).
				AlignItems(ui.Center).Justify(ui.Start).Label(name).OnClick(func() { s.groups[group] = new(!open) })
			bg := pal.Subtle
			if btn.Hovered() {
				bg = pal.Muted
			}
			line.Background(line.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
			btn.Children(func() {
				turn := float32(0)
				if open {
					turn = 90
				}
				chevron := ui.Box(c).Size(14, 14).Shrink(0).Center()
				chevron.Rotate(chevron.AnimateTo("turn", turn, ui.Animation{Duration: 160 * time.Millisecond})).Children(func() {
					ui.Icon(c, Icon("chevron-right")).Size(14, 14).TextColor(pal.TextFaint)
				})
				clipped(c, name).FontSize(13).FontWeight(600).MinWidth(0)
				aiTag(c, strconv.Itoa(len(items))+" · "+formatBytes(size), pal.Muted, c.Theme().TextMuted).Shrink(0)
			})
			if group == 1 {
				a.dockerImageCleanup(c)
			}
			ui.Box(c).Width(24)
		})
		if open {
			ui.Column(c.Key("image-group-items")).Transition(rowMotion).Children(func() {
				for _, item := range items {
					a.dockerImageRow(c.Key(item.ID), item, tracks, arch)
				}
			})
		}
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

func (a *App) dockerImageCleanup(c *ui.Context) {
	ui.Button(c.Key("docker-image-cleanup"), locales.ChangesOpenCleanup()).Height(24).Shrink(0).OnClick(func() {
		a.cleanupTab = slices.Index(cleanupGroups, cleanup.Docker) + 1
		a.cleanupFilter = ""
		a.router.Push(cleanupPage)
	})
}

func (a *App) dockerImageRow(c *ui.Context, item docker.Image, tracks []ui.Track, arch string) {
	t := c.Theme()
	pal := Colors(t)
	var users []string
	for _, user := range item.Users {
		users = append(users, user.Name)
	}
	names := strings.Join(users, ", ")
	id := strings.TrimPrefix(item.ID, "sha256:")
	platform := strings.Trim(strings.Join([]string{item.OS, item.Architecture}, "/"), "/")
	tags := strings.Join(append(slices.Clone(item.RepoTags), item.RepoDigests...), "\n")
	created, createdAt := "—", ""
	if !item.Created.IsZero() {
		created, createdAt = age(c, item.Created), item.Created.Local().Format(time.DateTime)
	}
	status, bg, fg := locales.KubeStorageUnused(), pal.Muted, t.TextMuted
	switch {
	case slices.ContainsFunc(item.Users, func(user docker.ImageUser) bool { return user.Active }):
		status, bg, fg = locales.DockerImagesUsed(), pal.SuccessSoft, pal.SuccessText
	case len(users) > 0:
		status = locales.DockerImageStoppedUser()
	}
	var issue *rowIssue
	if item.Emulated(arch) {
		issue = &rowIssue{
			key:      "docker-image:" + item.ID,
			label:    locales.Details() + " · " + item.Name(),
			severity: issueWarning,
			title:    item.Architecture + " · " + locales.DockerImagesEmulation(),
			body:     locales.DockerImageEmulationHint(item.Architecture, arch),
		}
	}
	menu := func(m *ui.Menu) {
		if m.Item(locales.KubeCopyName()).Icon(menuIcon("copy")).Chosen() {
			copyName(c, item.Name())
		}
		if m.Item(locales.DockerImageCopyID()).Icon(menuIcon("copy")).Chosen() {
			copyName(c, item.ID)
		}
		if a.canActOnDockerImages() && len(item.RepoTags) > 1 {
			m.Separator()
			for _, tag := range item.RepoTags {
				if m.Item(locales.DockerImageUntag(tag)).Icon(menuIcon("x")).Chosen() {
					a.planDockerImageUntag(item, tag)
				}
			}
		}
		if a.canActOnDockerImages() {
			m.Separator()
			if dangerItem(m.Item(locales.DockerContainerRemove() + "…").Icon(menuIcon("trash-2"))).Chosen() {
				a.planDockerImageRemoval([]docker.Image{item})
			}
		}
	}
	row := ui.Column(c).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
	contextMenu(c, row, menu)
	rowBg := t.Background.Alpha(0)
	switch {
	case item.Emulated(arch):
		rowBg = pal.WarningSoft.Alpha(0.22)
	case row.Hovered():
		rowBg = pal.Subtle
	}
	row.Background(row.AnimateColor("bg", rowBg, ui.Animation{Duration: 120 * time.Millisecond}))
	row.Children(func() {
		resourceGrid(ui.Box(c), tracks).Padding(6, 16).MinHeight(44).Children(func() {
			a.engine.images.bulk.checkbox(c, "docker-select-image", locales.KubeBulkSelect(item.Name()), []string{item.ID})
			ui.Row(c).Gap(10).Padding(0, 0, 0, 10).AlignItems(ui.Center).MinWidth(0).Children(func() {
				dockerTechTile(c, item.Name(), 26, nil)
				ui.Column(c).Gap(1).Grow(1).MinWidth(0).Children(func() {
					clipped(c, item.Name()).Font(FontMono).FontSize(12.5).Tooltip(strings.TrimSpace(item.Name() + "\n" + tags))
					sub := strings.TrimSpace(platform + "  " + id[:min(12, len(id))])
					if len(item.RepoTags) > 1 {
						sub = strings.TrimSpace(sub + " · " + locales.DockerImageTagsCount(len(item.RepoTags)))
					}
					ui.Text(c, sub).SingleLine().Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).Tooltip(platform + " · " + item.ID)
				})
			})
			a.workloadStatusIssue(c, status, bg, fg, issue)
			a.dockerUsedByCell(c, item.ID, a.engine.images.target.Context, item.Users, names)
			clipped(c, formatBytes(item.Size)).FontSize(11.5)
			ui.Text(c, created).SingleLine().FontSize(11.5).Tooltip(createdAt)
			ui.Row(c).Gap(2).AlignItems(ui.Center).Justify(ui.End).Children(func() {
				rowMenu(c, iconButton(c.Key("image-menu"), "ellipsis", locales.MoreActions()), menu)
				if len(item.Users) == 0 && a.canActOnDockerImages() {
					hoverDangerIconButton(c.Key("image-remove"), "trash-2", locales.DockerContainerRemove()+"…", func() {
						a.planDockerImageRemoval([]docker.Image{item})
					})
				} else {
					disabledIconButton(c.Key("image-remove"), "trash-2", locales.DockerContainerRemove()+"…")
				}
			})
		})
	})
}

func (a *App) dockerUsedByCell(c *ui.Context, imageID, contextName string, users []docker.ImageUser, tooltip string) {
	t := c.Theme()
	pal := Colors(t)
	if len(users) == 0 {
		ui.Text(c, "—").SingleLine().Font(FontMono).FontSize(11.5).MinWidth(0)
		return
	}
	if contextName == "" {
		clipped(c, tooltip).Font(FontMono).FontSize(11.5).MinWidth(0)
		return
	}
	s := &a.engine.images
	ui.Row(c).Gap(4).AlignItems(ui.Center).MinWidth(0).Children(func() {
		first := users[0]
		link := ui.ButtonBase(c.Key("user-0-"+first.Name)).Radius(4).Padding(1, 3).MinWidth(0).Shrink(1).
			Label(first.Name).Tooltip(first.Name).
			OnClick(func() { a.requestDockerContainer(contextName, first.ID, first.Name, true, false) })
		if link.Hovered() {
			link.Background(pal.Subtle)
		}
		link.Children(func() {
			ui.Text(c, first.Name).SingleLine().Font(FontMono).FontSize(11.5).TextColor(pal.AccentInk).MinWidth(0)
		})
		if len(users) > 1 {
			moreLabel := "+" + strconv.Itoa(len(users)-1)
			open := s.usedByOpen == imageID
			more := ui.ButtonBase(c.Key("used-by-more:"+imageID)).Radius(6).Padding(2, 6).Shrink(0).
				Label(moreLabel).Tooltip(tooltip).OnClick(func() {
				if s.usedByOpen == imageID {
					s.usedByOpen = ""
				} else {
					s.usedByOpen = imageID
				}
			})
			bg := pal.Muted
			ink := t.TextMuted
			if open || more.Hovered() {
				bg = pal.AccentSoft
				ink = pal.AccentInk
			}
			more.Background(bg).Children(func() {
				ui.Text(c, moreLabel).Font(FontMono).FontSize(11).FontWeight(500).TextColor(ink).SingleLine()
			})
			if open {
				popOpen := true
				styledPopover(c.Key("used-by-popover:"+imageID), more, &popOpen, func() {
					ui.Column(c).Gap(2).MinWidth(180).MaxWidth(320).Children(func() {
						for i, u := range users {
							user := u
							item := ui.ButtonBase(c.Key("used-by-item-"+strconv.Itoa(i)+"-"+user.ID)).
								FillWidth().Radius(6).Padding(6, 8).AlignItems(ui.Center).Gap(6).
								Label(user.Name).Tooltip(user.Name).OnClick(func() {
								s.usedByOpen = ""
								a.requestDockerContainer(contextName, user.ID, user.Name, true, false)
							})
							if item.Hovered() {
								item.Background(pal.Muted)
							}
							item.Children(func() {
								clipped(c, user.Name).Font(FontMono).FontSize(12).TextColor(t.Text).Grow(1).MinWidth(0)
								ui.Icon(c, Icon("chevron-right")).Size(12, 12).TextColor(pal.TextFaint).Shrink(0)
							})
						}
					})
				})
				if !popOpen {
					s.usedByOpen = ""
				}
			}
		}
	})
}

func (a *App) canActOnDockerImages() bool {
	s := &a.engine.images
	return a.canPlanDocker() && !s.planning && s.err == nil && a.engine.err == nil
}

func (a *App) dockerPullDialog(c *ui.Context) {
	s := &a.engine.images
	if !s.pullOpen {
		if s.pullHub.cancelSearch != nil || len(s.pullHub.tagCancel) > 0 || s.pullHub.tagOpenRepo != "" {
			s.cancelPullRequests()
		}
		return
	}
	t, pal := c.Theme(), Colors(c.Theme())
	trimmed := strings.TrimSpace(s.pullRef)
	isRegistry := docker.IsRegistryRef(trimmed)
	a.syncDockerHubSearch(trimmed)

	submitPull := func(raw string) {
		ref := strings.TrimSpace(raw)
		if !a.canActOnDockerImages() || !ops.ValidDockerImageRef(ref) {
			return
		}
		s.pullOpen = false
		s.cancelPullRequests()
		target := s.target
		a.buildDockerImagePlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
			return ops.PlanDockerPull(target, env, ref)
		})
	}

	onInputSubmit := func() {
		ref := strings.TrimSpace(s.pullRef)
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

	panelW := float32(700)
	if narrow(c) {
		panelW = 640
	}

	dialogBase(c.Key("docker-pull-dialog"), &s.pullOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.25))
		panel.Width(panelW).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.18))

		// Header
		ui.Row(c).Padding(18, 20, 12, 20).Gap(12).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, locales.DockerImageDownload()).FontSize(17).FontWeight(600)
				ui.Text(c, locales.DockerPullSubtitle()).FontSize(12).TextColor(t.TextMuted).Wrap()
			})
			iconButton(c.Key("docker-pull-x"), "x", locales.DockerPullClose()).OnClick(func() {
				s.pullOpen = false
				s.cancelPullRequests()
			})
		})

		// Search / reference input
		ui.Row(c).Padding(0, 20, 12, 20).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c.Key("docker-image-reference"), &s.pullRef).
				Label(locales.DockerImageSearch()).
				Placeholder(locales.DockerPullSearchPlaceholder()).
				Height(36).Grow(1).MinWidth(0).AutoFocus().
				OnChange(c.Invalidate).OnSubmit(onInputSubmit)
			if s.pullRef != "" {
				iconButton(c.Key("docker-pull-clear"), "x", locales.SettingsClear()).OnClick(func() {
					s.pullRef = ""
					a.syncDockerHubSearch("")
				})
			}
		})

		// Body (3 states: empty popular grid, direct registry pull, Docker Hub search)
		ui.Scroll(c.Key("docker-pull-body")).MaxHeight(400).Children(func() {
			ui.Column(c).Padding(0, 20, 16, 20).Gap(12).Children(func() {
				switch {
				case trimmed == "":
					a.dockerPullPopularGrid(c, submitPull)
				case isRegistry:
					a.dockerPullDirectCard(c, trimmed)
				default:
					a.dockerPullHubSection(c, trimmed, submitPull)
				}
			})
		})

		// Footer
		ctxName := cmp.Or(s.target.Context, "default")
		ui.Row(c).Gap(8).Padding(12, 20).AlignItems(ui.Center).
			BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			clipped(c, locales.DockerPullFooterContext(ctxName)).FontSize(11.5).TextColor(pal.TextFaint).Grow(1).MinWidth(0)
			ui.Button(c.Key("docker-pull-close"), locales.DockerPullClose()).Height(controlHeight).OnClick(func() {
				s.pullOpen = false
				s.cancelPullRequests()
			})
			if isRegistry || (trimmed != "" && a.SearchDockerHub == nil) {
				ui.PrimaryButton(c.Key("docker-image-review"), locales.DockerImageReview()).Height(controlHeight).
					Disabled(!a.canActOnDockerImages() || !ops.ValidDockerImageRef(trimmed)).
					OnClick(func() { submitPull(trimmed) })
			}
		})
	})
}

func (a *App) dockerPullPopularGrid(c *ui.Context, submitPull func(string)) {
	t, pal := c.Theme(), Colors(c.Theme())
	ui.Column(c).Gap(2).Children(func() {
		ui.Text(c, locales.DockerPullPopularTitle()).FontSize(12).FontWeight(600).TextColor(t.Text)
		ui.Text(c, locales.DockerPullPopularHint()).FontSize(11.5).TextColor(t.TextMuted).Wrap()
	})
	popular := docker.PopularOfficialImages()
	for i := 0; i < len(popular); i += 2 {
		ui.Row(c.Key("popular-row-" + strconv.Itoa(i))).Gap(10).Children(func() {
			for j := i; j < i+2 && j < len(popular); j++ {
				img := popular[j]
				ui.Row(c.Key("popular-card-"+img.Ref)).Grow(1).MinWidth(0).Gap(10).Padding(10, 12).
					Radius(8).Background(pal.Subtle).Border(1, pal.Line).AlignItems(ui.Center).Children(func() {
					dockerTechTile(c, img.Ref, 30, nil)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						clipped(c, img.Title).FontSize(13).FontWeight(600)
						clipped(c, img.Ref).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Tooltip(img.Ref)
					})
					ui.Button(c.Key("docker-popular-pull:"+img.Ref), locales.DockerPullAction()).
						Label(locales.DockerImageDownload()+" "+img.Ref).
						Height(26).Padding(0, 10).Shrink(0).
						Disabled(!a.canActOnDockerImages()).
						OnClick(func() { submitPull(img.Ref) })
				})
			}
		})
	}
}

func (a *App) dockerPullDirectCard(c *ui.Context, ref string) {
	t, pal := c.Theme(), Colors(c.Theme())
	s := &a.engine.images
	valid := ops.ValidDockerImageRef(ref)
	ui.Column(c.Key("docker-pull-direct-card")).Radius(10).Padding(14, 16).Gap(10).
		Background(pal.Subtle).Border(1, pal.Line).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			dockerTechTile(c, ref, 32, nil)
			clipped(c, ref).Font(FontMono).FontSize(13).FontWeight(600).Grow(1).MinWidth(0).Tooltip(ref)
			aiTag(c, locales.DockerPullDirectBadge(), pal.AccentSoft, pal.AccentInk).Shrink(0)
		})
		ui.Text(c, locales.DockerPullDirectHint()).FontSize(12).TextColor(t.TextMuted).Wrap()
		if !valid {
			ui.Text(c, locales.DockerImageReferenceInvalid()).FontSize(11.5).TextColor(t.Warning).Wrap()
		} else {
			ui.Box(c).FillWidth().Radius(6).Padding(8, 10).Background(t.Background).Border(1, pal.Line).Children(func() {
				ui.Text(c, dockerPullPreviewCommand(s.target.Context, ref)).Font(FontMono).FontSize(11.5).TextColor(pal.MonoText).Wrap()
			})
		}
	})
}

func (a *App) dockerPullHubSection(c *ui.Context, trimmed string, submitPull func(string)) {
	t, pal := c.Theme(), Colors(c.Theme())
	s := &a.engine.images
	valid := ops.ValidDockerImageRef(trimmed)
	hasExplicitTag := strings.ContainsAny(trimmed, ":@")
	showedDirectRow := false

	if hasExplicitTag {
		if valid {
			showedDirectRow = true
			a.dockerPullDirectActionRow(c, trimmed, submitPull)
		} else {
			ui.Text(c, locales.DockerImageReferenceInvalid()).FontSize(11.5).TextColor(t.Warning).Wrap()
		}
	}

	if a.SearchDockerHub == nil {
		if !showedDirectRow && !hasExplicitTag {
			a.dockerPullDirectCard(c, trimmed)
		}
		return
	}

	if s.pullHub.searching {
		ui.Row(c.Key("docker-hub-loading")).Padding(16, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.DockerPullSearching()).FontSize(12.5).TextColor(t.TextMuted)
		})
		return
	}

	if s.pullHub.searchErr != "" {
		ui.Column(c.Key("docker-hub-error")).Radius(8).Padding(12, 14).Gap(6).
			Background(pal.WarningSoft).Border(1, pal.WarningText.Alpha(0.25)).Children(func() {
			ui.Text(c, locales.DockerPullHubUnavailable(s.pullHub.searchErr)).FontSize(12.5).FontWeight(500).TextColor(pal.WarningText).Wrap()
			ui.Text(c, locales.DockerPullOfflineDirectHint()).FontSize(12).TextColor(t.TextMuted).Wrap()
		})
		if valid && !showedDirectRow {
			a.dockerPullDirectActionRow(c, trimmed, submitPull)
		}
		return
	}

	if len(s.pullHub.results) == 0 {
		ui.Text(c, locales.DockerPullNoResults()).FontSize(12.5).TextColor(t.TextMuted).Padding(12, 4).Wrap()
		if valid && !showedDirectRow {
			a.dockerPullDirectActionRow(c, trimmed, submitPull)
		}
		return
	}

	ui.Text(c, locales.DockerPullHubResults(len(s.pullHub.results))).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint)
	ui.Column(c.Key("docker-hub-results")).Radius(8).Clip().Border(1, pal.Line).Background(t.Background).Children(func() {
		for i, res := range s.pullHub.results {
			a.dockerPullHubRow(c.Key("hub-row-"+res.Name), res, i > 0, submitPull)
		}
	})
}

func (a *App) dockerPullDirectActionRow(c *ui.Context, ref string, submitPull func(string)) {
	pal := Colors(c.Theme())
	ui.Row(c.Key("docker-pull-direct-row")).Radius(8).Padding(9, 12).Gap(10).
		Background(pal.Subtle).Border(1, pal.Line).AlignItems(ui.Center).Children(func() {
		dockerTechTile(c, ref, 26, nil)
		clipped(c, ref).Font(FontMono).FontSize(12.5).FontWeight(500).Grow(1).MinWidth(0).Tooltip(ref)
		ui.PrimaryButton(c.Key("docker-pull-direct-btn"), locales.DockerPullDirectAction(ref)).
			Height(26).Padding(0, 10).Shrink(0).
			Disabled(!a.canActOnDockerImages()).
			OnClick(func() { submitPull(ref) })
	})
}

func (a *App) dockerPullHubRow(c *ui.Context, res docker.HubSearchResult, topBorder bool, submitPull func(string)) {
	t, pal := c.Theme(), Colors(c.Theme())
	s := &a.engine.images
	selectedTag := s.selectedHubTag(res.Name)

	row := ui.Row(c).Gap(10).Padding(9, 12).MinHeight(52).AlignItems(ui.Center)
	if topBorder {
		row.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
	}
	if row.Hovered() {
		row.Background(pal.Subtle)
	}
	row.Children(func() {
		dockerTechTile(c, res.Name, 28, nil)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
				clipped(c, res.Name).Font(FontMono).FontSize(12.5).FontWeight(600).MinWidth(0).Tooltip(res.Name)
				if res.Official {
					aiTag(c, locales.DockerPullOfficial(), pal.SuccessSoft, pal.SuccessText).Shrink(0)
				}
				if res.Stars > 0 {
					ui.Row(c).Gap(3).AlignItems(ui.Center).Shrink(0).Children(func() {
						ui.Icon(c, Icon("star")).Size(11, 11).TextColor(pal.TextFaint)
						ui.Text(c, formatCompactCount(res.Stars)).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
					})
				}
			})
			if res.Description != "" {
				clipped(c, res.Description).FontSize(11.5).TextColor(t.TextMuted).Tooltip(res.Description)
			}
		})

		ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			tagOpen := s.pullHub.tagOpenRepo == res.Name
			tagBtn := ui.ButtonBase(c.Key("docker-hub-tag:"+res.Name)).Width(114).Height(26).Padding(0, 8).
				Radius(6).Border(1, pal.ControlBorder).Background(t.Background).
				AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(4).
				Label(locales.DockerPullTag() + ": " + res.Name + " (" + selectedTag + ")").Tooltip(selectedTag).
				OnClick(func() {
					if s.pullHub.tagOpenRepo == res.Name {
						s.pullHub.tagOpenRepo = ""
						return
					}
					s.pullHub.tagOpenRepo = res.Name
					if _, cached := s.pullHub.tagsCache[res.Name]; !cached && !s.pullHub.tagsLoading[res.Name] {
						a.loadDockerHubTags(res.Name)
					}
				})
			if tagOpen || tagBtn.Hovered() {
				tagBtn.Background(pal.Subtle)
			}
			tagBtn.Children(func() {
				clipped(c, selectedTag).Font(FontMono).FontSize(11.5).TextColor(t.Text).Grow(1).MinWidth(0)
				ui.Icon(c, Icon("chevron-down")).Size(12, 12).TextColor(pal.TextFaint).Shrink(0)
			})

			if tagOpen {
				popOpen := true
				styledPopover(c.Key("docker-hub-tag-pop:"+res.Name), tagBtn, &popOpen, func() {
					a.dockerPullTagPopover(c, res.Name, selectedTag)
				})
				if !popOpen {
					s.pullHub.tagOpenRepo = ""
				}
			}

			ui.Button(c.Key("docker-hub-pull:"+res.Name), locales.DockerPullAction()).
				Label(locales.DockerImageDownload()+" "+res.Name).
				Height(26).Padding(0, 10).Shrink(0).
				Disabled(!a.canActOnDockerImages()).
				OnClick(func() { submitPull(res.Name + ":" + selectedTag) })
		})
	})
}

func (a *App) dockerPullTagPopover(c *ui.Context, repo, current string) {
	t, pal := c.Theme(), Colors(c.Theme())
	s := &a.engine.images
	ui.Column(c.Key("hub-tags:" + repo)).Width(180).Padding(6).Gap(2).Children(func() {
		if s.pullHub.tagsLoading[repo] {
			ui.Text(c, locales.DockerPullLoadingTags()).FontSize(11.5).TextColor(t.TextMuted).Padding(6, 8)
			return
		}
		if errText := s.pullHub.tagsErr[repo]; errText != "" {
			ui.Text(c, errText).FontSize(11).TextColor(pal.WarningText).Padding(4, 8).Wrap()
		}
		tags := s.pullHub.tagsCache[repo]
		if len(tags) == 0 {
			tags = []string{"latest"}
		}
		ui.Scroll(c).MaxHeight(220).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				for _, tg := range tags {
					tagName := tg
					chosen := tagName == current
					item := ui.ButtonBase(c.Key("hub-tag-opt:"+tagName)).FillWidth().Height(26).Padding(0, 8).
						Radius(5).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(6).
						Label(tagName).OnClick(func() {
						if s.pullHub.selectedTag == nil {
							s.pullHub.selectedTag = map[string]string{}
						}
						s.pullHub.selectedTag[repo] = tagName
						s.pullHub.tagOpenRepo = ""
					})
					if item.Hovered() || chosen {
						item.Background(pal.Subtle)
					}
					item.Children(func() {
						clipped(c, tagName).Font(FontMono).FontSize(11.5).TextColor(t.Text).Grow(1).MinWidth(0)
						if chosen {
							ui.Icon(c, Icon("check")).Size(12, 12).TextColor(pal.AccentInk).Shrink(0)
						}
					})
				}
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
			return
		}
		s.pullHub.searchErr = ""
		s.pullHub.results = results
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

func (a *App) dockerImageBulkBar(c *ui.Context) {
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
	a.floatingBulkBar(c, "docker-image-bulk", locales.DockerSelected(len(selected)), s.bulk.clear, func(_, dangerFg, dangerBg ui.Color) {
		bulkAction(c.Key("remove"), "trash-2", locales.DockerContainerRemove()+"…", dangerFg, dangerBg, !a.canActOnDockerImages(), func() {
			a.planDockerImageRemoval(selected)
		})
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
	a.BuildPlan(build, func(p ops.Plan, err error) {
		if s.revision != revision {
			return
		}
		s.planning = false
		if a.canActOnDockerImages() && a.router.Path() == dockerEnginePage &&
			a.router.Query("context") == s.target.Context && a.engine.view == dockerImages {
			a.proposeOrSay(p, err)
		}
	})
}
