package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/locales"
)

const (
	accessRulesTab = iota
	accessAccountsTab
	accessRolesTab
	accessBindingsTab
)

type accessView struct {
	tab, detailTab int
	selected       string
	reveal         string
}

func (v *accessView) resetSelection() {
	v.selected, v.reveal, v.detailTab = "", "", 0
}

func (v *accessView) selectRow(key string) {
	if v.selected == key {
		v.selected = ""
	} else {
		v.selected, v.reveal = key, key
	}
	v.detailTab = 0
}

func (a *App) accessNamespace(context string) string {
	names := a.clusterNamespaces(context)
	preferred := "default"
	if k := a.kubeContext(context); k != nil {
		preferred = namespaceOf(*k)
	}
	if len(names) == 0 || slices.Contains(names, preferred) {
		return preferred
	}
	return names[0]
}

func accessResourceTab(kind kube.ResourceKind) int {
	switch kind {
	case kube.ServiceAccounts:
		return accessAccountsTab
	case kube.Roles, kube.ClusterRoles:
		return accessRolesTab
	default:
		return accessBindingsTab
	}
}

func accessKindName(kind kube.ResourceKind) string {
	switch kind {
	case kube.ServiceAccounts:
		return "ServiceAccount"
	case kube.Roles:
		return "Role"
	case kube.ClusterRoles:
		return "ClusterRole"
	case kube.RoleBindings:
		return "RoleBinding"
	default:
		return "ClusterRoleBinding"
	}
}

func (a *App) clusterAccessView(context string, review *kube.AccessReview) {
	s := &a.cluster
	v := &s.access
	currentReview := func() *kube.AccessReview {
		if s.data != nil && s.data.Access != nil {
			return s.data.Access
		}
		return review
	}
	tabCounts := func(cur *kube.AccessReview) [4]string {
		var counts [4]string
		if cur == nil {
			return counts
		}
		if cur.RulesErr == nil {
			counts[accessRulesTab] = strconv.Itoa(len(cur.Rules))
		}
		for tab := accessAccountsTab; tab <= accessBindingsTab; tab++ {
			count, known := 0, true
			for _, list := range cur.Resources {
				if accessResourceTab(list.Kind) == tab {
					count += len(list.Items)
					known = known && list.Err == nil
				}
			}
			if known {
				counts[tab] = strconv.Itoa(count)
			}
		}
		return counts
	}
	tabSig := boundSignal(func() int {
		a.readKube()
		return v.tab
	}, func(val int) {
		v.tab = val
		v.resetSelection()
		a.NotifyKube()
	})
	querySig := boundSignal(func() string {
		a.readKube()
		return s.query
	}, func(val string) {
		s.query = val
		v.resetSelection()
		a.NotifyKube()
	})
	kubeToolbar(func() {
		ui.DynamicOn(func() [4]string {
			a.readKube()
			return tabCounts(currentReview())
		}, func(counts [4]string) {
			segments("access-tabs", tabSig, []segment{
				{locales.KubeAccessCanI(), counts[accessRulesTab]},
				{locales.KubeAccessAccounts(), counts[accessAccountsTab]},
				{locales.KubeAccessRoles(), counts[accessRolesTab]},
				{locales.KubeAccessBindings(), counts[accessBindingsTab]},
			})
		})
	}, func() {
		ui.DynamicOn(func() bool {
			a.readKube()
			return v.tab == accessRulesTab
		}, func(isRules bool) {
			placeholder := locales.KubeDeploymentsSearch()
			if isRules {
				placeholder = locales.KubeAccessSearch()
			}
			kubeSearchField("access-search", querySig, &s.queryField, placeholder)
		})
	})
	ui.Dynamic(func() {
		a.readKube()
		cur := currentReview()
		if cur == nil {
			return
		}
		ui.Column().Key("access-tab-"+strconv.Itoa(v.tab)).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			if v.tab == accessRulesTab {
				a.accessRulesView(context, cur)
			} else {
				a.accessResourcesView(cur)
			}
		})
	})
}

func accessRuleKey(r kube.AccessRule) string {
	return fmt.Sprintf("access-rule-%q", []string{r.Resource, r.URL, r.Names, r.Verbs})
}

func accessRuleTitle(r kube.AccessRule) string {
	if r.Resource != "" {
		return r.Resource
	}
	return r.URL
}

func (a *App) accessRulesView(context string, review *kube.AccessReview) {
	v := &a.cluster.access
	if review.RulesErr != nil {
		a.accessReadError("kubectl auth can-i --list", review.RulesErr)
		return
	}
	if review.RulesWarning != "" {
		warningRow(review.RulesWarning)
	}
	q := resourceQuery(a.cluster.query)
	var shown []kube.AccessRule
	for _, rule := range review.Rules {
		if strings.Contains(strings.ToLower(strings.Join([]string{rule.Resource, rule.URL, rule.Names, rule.Verbs}, " ")), q) {
			shown = append(shown, rule)
		}
	}
	if len(shown) == 0 {
		message := locales.KubeAccessNoRules()
		if q != "" {
			message = locales.SearchNoResults(a.cluster.query)
		}
		toolNote(message)
		return
	}
	selected := v.selected
	if selected == "" {
		selected = accessRuleKey(shown[0])
	}
	index := slices.IndexFunc(shown, func(rule kube.AccessRule) bool { return accessRuleKey(rule) == selected })
	if index < 0 {
		selected = ""
	}
	tracks := []style.Track{style.Fr(1.25), style.Fr(1)}
	workloadPanes(func() {
		resourceHead(tracks, locales.KubeAccessResource(), locales.KubeAccessVerbs())
	}, func() {
		for _, rule := range shown {
			key := accessRuleKey(rule)
			v.tableRow(tracks, key, selected, accessRuleTitle(rule), func() {
				if selected == key {
					v.selected, v.detailTab = "-", 0
				} else {
					v.selectRow(key)
				}
				a.NotifyKube()
			}, func() {
				accessCell(accessRuleTitle(rule))
				workloadStatus(rule.Verbs, pal.SuccessSoft, pal.SuccessText)
			})
		}
	}, selected, func() { a.accessRuleDetail(context, review, shown[index]) })
}

func (v *accessView) tableRow(tracks []style.Track, key, selected, title string, click, cells func()) {
	rowStyle := style.Of(
		style.MinHeight(kubeRowMinHeight),
		style.Padding(6, 16),
		style.BorderColor(pal.Line),
		style.BorderWidth(0, 0, 1, 0),
		style.Hover(style.Background(pal.RowHover)),
	)
	if key == selected {
		rowStyle = style.Of(rowStyle, style.Background(pal.ActiveRow), style.Hover(style.Background(pal.ActiveRow)))
	}
	row := resourceGrid(ui.ButtonBase().Key(key), tracks).
		Label(title).Style(rowStyle).OnClick(click)
	if key == v.reveal {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{})
		v.reveal = ""
	}
	row.Children(cells)
}

func accessCell(text string) {
	clipped(text).Style(style.Font(FontMono), style.FontSize(12))
}

func (a *App) accessRuleDetail(context string, review *kube.AccessReview, rule kube.AccessRule) {
	s := &a.cluster
	v := &s.access
	detailTabSig := boundSignal(func() int {
		a.readKube()
		return v.detailTab
	}, func(val int) {
		v.detailTab = val
		a.NotifyKube()
	})
	detailFrame(v.detailTab, false, func() {
		kubeDetailHeader(kubeDetailHeaderSpec{
			icon:     "key-round",
			title:    accessRuleTitle(rule),
			subtitle: context + " · " + review.Namespace,
			onClose: func() {
				v.selected, v.detailTab = "-", 0
				a.NotifyKube()
			},
			tabs: func() {
				segments("access-detail-tabs", detailTabSig, []segment{{locales.KubeTabOverview(), ""}, {locales.KubeAccessBindings(), ""}})
			},
			actions: func() {
				kubeIconAction("refresh-cw", locales.KubeClusterRefresh()).
					OnClick(func() {
						s.refresh++
						a.NotifyKube()
					})
			},
		})
	}, func() {
		if v.detailTab == 0 {
			detailSection(locales.KubeTabOverview())
			factRows([][2]string{
				{locales.KubeAccessUser(), review.Identity.Username},
				{locales.KubeAccessGroups(), strings.Join(review.Identity.Groups, ", ")},
				{locales.KubeContextLabel(), context},
				{locales.KubeNamespaceLabel(), review.Namespace},
				{locales.KubeAccessSource(), "kubectl auth can-i --list"},
			})
			detailSection(locales.KubeAccessVerbs())
			factRows([][2]string{
				{locales.KubeAccessResource(), rule.Resource},
				{locales.KubeAccessURL(), rule.URL},
				{locales.KubeAccessVerbs(), rule.Verbs},
				{locales.KubeAccessNames(), rule.Names},
			})
		}
		a.accessMatchingBindings(review)
	})
}

func (a *App) accessReadError(title string, err error) {
	text := title + " · " + a.accessWords(err)
	ui.Column().Style(style.Padding(0, 16)).Children(func() {
		warningRow(text)
	})
}

func (a *App) accessMatchingBindings(review *kube.AccessReview) {
	detailSection(locales.KubeAccessMatchingBindings())
	if review.IdentityErr != nil {
		a.accessReadError("kubectl auth whoami", review.IdentityErr)
		return
	}
	found, complete := false, true
	for _, list := range review.Resources {
		if accessResourceTab(list.Kind) != accessBindingsTab {
			continue
		}
		if list.Err != nil {
			a.accessReadError(accessKindName(list.Kind), list.Err)
			complete = false
		}
		for _, item := range list.Items {
			if !slices.ContainsFunc(item.RBAC.Subjects, func(subject kube.RBACSubject) bool {
				return review.Identity.Matches(subject, item.Namespace)
			}) {
				continue
			}
			found = true
			a.accessResourceLink(item,
				item.RBAC.RoleRef.Kind+" "+item.RBAC.RoleRef.Name)
		}
	}
	if !found && complete {
		storageReadNote(locales.KubeAccessNoBindings())
	}
}

func accessObjectKey(item kube.Resource) string {
	return "access-object-" + item.UID
}

func (a *App) accessResourceLink(item kube.Resource, detail string) {
	ui.Row().Key("access-link-"+item.UID).Style(style.Gap(8), style.Align(style.Center), style.Padding(4, 16)).Children(func() {
		clipped(accessKindName(item.Kind)+" "+item.Name).Style(style.FontSize(12), style.Grow(1), style.MinWidth(0))
		if detail != "" {
			clipped(detail).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
		}
		iconButton("arrow-right", locales.KubeClusterOpen()).OnClick(func() {
			v := &a.cluster.access
			a.cluster.query = ""
			v.tab, v.selected, v.reveal, v.detailTab = accessResourceTab(item.Kind), accessObjectKey(item), accessObjectKey(item), 0
			a.NotifyKube()
		})
	})
}

func (a *App) accessResourcesView(review *kube.AccessReview) {
	v := &a.cluster.access
	q := resourceQuery(a.cluster.query)
	var shown []kube.Resource
	failed := false
	for _, list := range review.Resources {
		if accessResourceTab(list.Kind) != v.tab {
			continue
		}
		if list.Err != nil {
			a.accessReadError(accessKindName(list.Kind), list.Err)
			failed = true
		}
		for _, item := range list.Items {
			if strings.Contains(strings.ToLower(item.Name+" "+item.Namespace+" "+accessKindName(item.Kind)), q) {
				shown = append(shown, item)
			}
		}
	}
	if len(shown) == 0 {
		if q != "" {
			toolNote(locales.SearchNoResults(a.cluster.query))
		} else if !failed {
			toolNote(locales.KubeResourcesEmpty())
		}
		return
	}
	slices.SortStableFunc(shown, func(a, b kube.Resource) int { return strings.Compare(a.Name, b.Name) })
	index := slices.IndexFunc(shown, func(item kube.Resource) bool { return accessObjectKey(item) == v.selected })
	key := ""
	if index >= 0 {
		key = v.selected
	}
	tracks := []style.Track{style.Fr(1), style.Fixed(122)}
	workloadPanes(func() {
		resourceHead(tracks, locales.KubeClusterName(), locales.KubeAccessResource())
	}, func() {
		for _, item := range shown {
			id := accessObjectKey(item)
			v.tableRow(tracks, id, key, item.Name, func() {
				v.selectRow(id)
				a.NotifyKube()
			}, func() {
				accessCell(item.Name)
				accessCell(accessKindName(item.Kind))
			})
		}
	}, key, func() { a.accessObjectDetail(review, shown[index]) })
}

func (a *App) accessObjectDetail(review *kube.AccessReview, item kube.Resource) {
	v := &a.cluster.access
	scope := item.Namespace
	if scope == "" {
		scope = locales.KubeCustomClusterScoped()
	}
	detailFrame(0, false, func() {
		kubeDetailHeader(kubeDetailHeaderSpec{
			icon:     "key-round",
			title:    item.Name,
			subtitle: accessKindName(item.Kind) + " · " + scope,
			onClose: func() {
				v.resetSelection()
				a.NotifyKube()
			},
		})
	}, func() {
		detailSection(locales.KubeTabOverview())
		factRows([][2]string{{locales.KubeClusterAge(), otherResourceAge(item)}})
		if item.RBAC == nil {
			return
		}
		if ref := item.RBAC.RoleRef; ref.Name != "" {
			detailSection(ref.Kind)
			role, ok := accessRole(review, item)
			if ok {
				a.accessResourceLink(role, "")
			} else {
				storageReadNote(ref.Name)
			}
			detailSection(locales.KubeAccessSubjects())
			var subjects [][2]string
			for _, subject := range item.RBAC.Subjects {
				name := subject.Name
				if subject.Namespace != "" {
					name = subject.Namespace + "/" + name
				}
				subjects = append(subjects, [2]string{subject.Kind, name})
			}
			factRows(subjects)
			return
		}
		if len(item.RBAC.Rules) == 0 {
			storageReadNote(locales.KubeAccessNoRules())
		}
		for i, rule := range item.RBAC.Rules {
			detailSection(locales.KubeAccessRule(i + 1))
			factRows([][2]string{
				{locales.KubeAccessAPIGroups(), strings.Join(rule.APIGroups, ", ")},
				{locales.KubeAccessResource(), strings.Join(rule.Resources, ", ")},
				{locales.KubeAccessURL(), strings.Join(rule.NonResourceURLs, ", ")},
				{locales.KubeAccessVerbs(), strings.Join(rule.Verbs, ", ")},
				{locales.KubeAccessNames(), strings.Join(rule.ResourceNames, ", ")},
			})
		}
		if item.Kind == kube.Roles || item.Kind == kube.ClusterRoles {
			detailSection(locales.KubeAccessBoundBy())
			bound := accessBindingsForRole(review, item)
			if len(bound) == 0 {
				storageReadNote(locales.KubeAccessNoBoundBy())
			} else {
				for _, binding := range bound {
					var subjNames []string
					for _, s := range binding.RBAC.Subjects {
						subjNames = append(subjNames, s.Kind+":"+s.Name)
					}
					a.accessResourceLink(binding, strings.Join(subjNames, ", "))
				}
			}
		}
	})
}

func accessBindingsForRole(review *kube.AccessReview, role kube.Resource) []kube.Resource {
	roleKind := accessKindName(role.Kind)
	var out []kube.Resource
	for _, list := range review.Resources {
		if list.Kind != kube.RoleBindings && list.Kind != kube.ClusterRoleBindings {
			continue
		}
		for _, binding := range list.Items {
			if binding.RBAC == nil {
				continue
			}
			ref := binding.RBAC.RoleRef
			if ref.Kind != roleKind || ref.Name != role.Name {
				continue
			}
			if role.Kind == kube.Roles && binding.Namespace != role.Namespace {
				continue
			}
			out = append(out, binding)
		}
	}
	return out
}

func accessRole(review *kube.AccessReview, binding kube.Resource) (kube.Resource, bool) {
	ref := binding.RBAC.RoleRef
	for _, list := range review.Resources {
		if list.Kind != kube.Roles && list.Kind != kube.ClusterRoles || accessKindName(list.Kind) != ref.Kind {
			continue
		}
		for _, role := range list.Items {
			if role.Name == ref.Name && (role.Kind == kube.ClusterRoles || role.Namespace == binding.Namespace) {
				return role, true
			}
		}
	}
	return kube.Resource{}, false
}
