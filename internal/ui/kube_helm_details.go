package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

const (
	helmOverview = iota
	helmValues
	helmHistory
	helmManifest
)

type helmDetails struct {
	release      kube.HelmRelease
	target       kube.HelmTarget
	history      []kube.HelmRevision
	readErr      error
	tab          int
	content      *helmContent
	stop         func()
	busy         bool
	planErr      error
	diffFrom     int
	diffTo       int
	diffFromLbl  string
	diffToLbl    string
	diffTab      int // 0=values, 1=manifest
	diffPending  int
	diffFromText string
	diffToText   string
	diffErr      error
	diffDone     bool
	diffStopFrom func()
	diffStopTo   func()
}

type helmContent struct {
	text     string
	manifest bool
	err      error
	stop     func()
	done     bool
}

func (d *helmDetails) clearContent() {
	if d.content != nil && d.content.stop != nil {
		d.content.stop()
	}
	d.content = nil
}

func (d *helmDetails) clearDiff() {
	if d.diffStopFrom != nil {
		d.diffStopFrom()
		d.diffStopFrom = nil
	}
	if d.diffStopTo != nil {
		d.diffStopTo()
		d.diffStopTo = nil
	}
	d.diffPending = 0
	d.diffDone = false
	d.diffErr = nil
	d.diffFromText = ""
	d.diffToText = ""
}

func (s *kubeClusterState) clearHelmDetails() {
	if d := s.helmDetail; d != nil {
		if d.stop != nil {
			d.stop()
		}
		d.clearContent()
		d.clearDiff()
		s.helmDetail = nil
	}
}

func (a *App) selectHelm(r kube.HelmRelease) {
	helm, ok := cliCopy(a.cliState(), "helm")
	if !ok || a.ReadHelmHistory == nil {
		return
	}
	a.cluster.clearHelmDetails()
	d := &helmDetails{release: r, target: kube.HelmTarget{
		Helm: helm.Path, Context: a.router.Query("context"), Namespace: r.Namespace, Name: r.Name,
	}}
	a.cluster.helmDetail = d
	a.NotifyKube()
	d.stop = a.ReadHelmHistory(d.target, func(history []kube.HelmRevision, err error) {
		if a.cluster.helmDetail != d {
			return
		}
		if err == nil && (len(history) == 0 || strconv.Itoa(history[0].Revision) != r.Revision || history[0].Status != r.Status) {
			err = errors.New(locales.KubeHelmChanged())
		}
		d.history, d.readErr = history, err
		a.NotifyKube()
	})
}

func (a *App) syncHelmRelease(releases []kube.HelmRelease) {
	d := a.cluster.helmDetail
	if d == nil {
		return
	}
	i := slices.IndexFunc(releases, func(r kube.HelmRelease) bool { return helmKey(r) == helmKey(d.release) })
	if i == -1 {
		a.cluster.clearHelmDetails()
		a.NotifyKube()
	} else if r := releases[i]; r.Revision != d.release.Revision || r.Status != d.release.Status || r.Updated != d.release.Updated {
		a.cluster.clearHelmDetails()
		a.selectHelm(r)
	}
}

func (a *App) syncHelmContent() {
	d := a.cluster.helmDetail
	if d == nil {
		return
	}
	if d.tab != helmValues && d.tab != helmManifest {
		d.clearContent()
		return
	}
	manifest := d.tab == helmManifest
	if d.content != nil && d.content.manifest != manifest {
		d.clearContent()
	}
	if d.content != nil || len(d.history) == 0 || d.readErr != nil || a.ReadHelmContent == nil {
		return
	}
	request := &helmContent{manifest: manifest}
	d.content = request
	request.stop = a.ReadHelmContent(d.target, d.history[0].Revision, manifest, func(text string, err error) {
		if a.cluster.helmDetail == d && d.content == request {
			request.text, request.err, request.done = text, err, true
			a.NotifyKube()
		}
	})
}

func (a *App) planHelm(d *helmDetails, target int) {
	kubectl, ok := cliCopy(a.cliState(), "kubectl")
	if !ok || a.BuildPlan == nil || len(d.history) == 0 || d.busy || a.op.running() {
		return
	}
	d.busy, d.planErr = true, nil
	a.NotifyKube()
	ref, current := d.target, d.history[0]
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		return ops.PlanKubeHelm(ctx, run.Exec{}, env, kubectl.Path, ref, current, target)
	}, func(p ops.Plan, err error) {
		d.busy, d.planErr = false, err
		a.NotifyKube()
		if err != nil || a.cluster.helmDetail != d || a.op.running() {
			return
		}
		a.Propose(p)
		a.op.after = func() {
			a.cluster.refresh++
			a.NotifyKube()
		}
	})
}

func (a *App) helmDetailsView(d *helmDetails) {
	r := d.release
	_, hasKubectl := cliCopy(a.cliState(), "kubectl")
	blocked := !hasKubectl || a.BuildPlan == nil || a.cluster.err != nil || a.op.running() || d.busy || d.readErr != nil ||
		len(d.history) == 0 || r.Pending() || r.Status == "uninstalling"
	var previous int
	if len(d.history) != 0 {
		for _, v := range d.history[1:] {
			if v.CanRollback(d.history[0]) {
				previous = v.Revision
				break
			}
		}
	}
	label, bg, fg := helmStatusTag(r.Status)
	subtitle := strings.Join([]string{r.Namespace, r.Chart, cmp.Or(r.AppVersion, "—"), locales.KubeResourceVersion(r.Revision)}, " · ")
	rollbackTip := locales.KubeRollbackOpen()
	if previous > 0 {
		rollbackTip = locales.KubeHelmRollbackTo(previous)
	}
	tabSig := boundSignal(func() int {
		a.readKube()
		return d.tab
	}, func(v int) {
		d.tab = v
		a.syncHelmContent()
		a.NotifyKube()
	})
	detailFrame(d.tab, false, func() {
		kubeDetailHeader(kubeDetailHeaderSpec{
			icon:     "layers",
			title:    r.Name,
			badge:    &kubeDetailBadge{label: label, bg: bg, fg: fg},
			subtitle: subtitle,
			onClose: func() {
				a.cluster.clearHelmDetails()
				a.NotifyKube()
			},
			tabs: func() {
				count := ""
				if len(d.history) > 0 {
					count = strconv.Itoa(len(d.history))
				}
				segments("helm-tabs", tabSig, []segment{
					{locales.KubeTabOverview(), ""}, {locales.KubeHelmValues(), ""}, {locales.KubeHelmHistory(), count},
					{locales.KubeHelmManifest(), ""},
				})
			},
			actions: func() {
				kubeIconActionTip("history", locales.KubeRollbackOpen(), rollbackTip).
					Key("helm-rollback").
					Disabled(blocked || previous == 0).
					OnClick(func() { a.planHelm(d, previous) })
				kubeDangerIconAction("trash-2", locales.KubeHelmDeleteOpen()).
					Disabled(blocked).
					OnClick(func() { a.planHelm(d, 0) })
			},
		})
	}, func() {
		if d.planErr != nil {
			ui.Column().Style(style.Padding(4, 16)).Children(func() { toolNote(d.planErr.Error()) })
		}
		switch {
		case d.readErr != nil:
			ui.Column().Style(style.Gap(8), style.Padding(8, 16)).Children(func() {
				toolNote(a.helmReadError(d.readErr))
				ui.Button(locales.KubeResourceReload()).Key("helm-retry").Style(style.AlignSelf(style.Start)).OnClick(func() {
					a.cluster.clearHelmDetails()
					a.selectHelm(r)
				})
			})
		case len(d.history) == 0:
			ui.Row().Style(style.Padding(12, 16)).Children(func() { ui.Spinner().Style(style.Width(16), style.Height(16)) })
		case d.tab == helmValues || d.tab == helmManifest:
			a.helmContentView(d)
		default:
			if d.tab == helmOverview {
				a.helmOverviewView(d, previous, blocked)
			}
			revisions := d.history
			if d.tab == helmOverview {
				revisions = revisions[:min(3, len(revisions))]
			}
			a.helmRevisions(d, revisions, blocked)
			if d.tab == helmHistory && len(d.history) >= 2 && a.ReadHelmContent != nil {
				a.helmRevisionDiffView(d)
			}
		}
	})
}

func (a *App) helmReadError(err error) string {
	if _, ok := errors.AsType[*kube.Error](err); ok {
		return a.accessWords(err)
	}
	if errors.Is(err, kube.ErrHelmReleaseMissing) {
		return locales.KubeHelmCheckMissing()
	}
	return err.Error()
}

func (a *App) helmOverviewView(d *helmDetails, previous int, blocked bool) {
	current := d.history[0]
	if current.Status == "failed" && current.Description != "" {
		ui.Row().Style(style.Margin(0, 16, 6, 16), style.Padding(10, 14), style.Radius(10), style.Background(pal.DangerSoft), style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Icon(Icon("triangle-alert")).Style(style.Width(15), style.Height(15), style.NoShrink(true), style.TextColor(pal.DangerText))
			ui.Text(current.Description).Style(style.FontSize(12), style.TextColor(pal.DangerText), style.Grow(1), style.MinWidth(110)).Selectable()
			if previous != 0 {
				kubeActionButton("history", locales.KubeHelmRollbackTo(previous), podActionHeight).
					Key("helm-overview-rollback").
					Disabled(blocked).OnClick(func() { a.planHelm(d, previous) })
			}
		})
	}
	detailSection(locales.KubeFacts())
	factRows([][2]string{
		{locales.KubeHelmChart(), current.Chart},
		{locales.KubeHelmAppVersion(), cmp.Or(current.AppVersion, "—")},
		{locales.KubeHelmUpdated(), helmUpdated(current.Updated)},
	})
}

func (a *App) helmRevisions(d *helmDetails, rows []kube.HelmRevision, blocked bool) {
	detailSection(locales.KubeHelmHistory())
	ui.Column().Style(style.Margin(0, 16, 6, 16), style.Radius(9), style.BorderWidth(1), style.BorderColor(pal.Line), style.Overflow(style.Clip)).Children(func() {
		for i, v := range rows {
			row := ui.Row().Key(strconv.Itoa(v.Revision)).Style(style.Align(style.Center), style.Gap(8), style.Padding(8, 12))
			if i < len(rows)-1 {
				row.Style(style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line))
			}
			row.Children(func() {
				ui.Text("#"+strconv.Itoa(v.Revision)).Style(style.Width(30), style.NoShrink(true), style.Font(FontMono), style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				ui.Column().Style(style.Gap(2), style.MinWidth(0), style.Grow(1)).Children(func() {
					text := v.Status + " · " + v.Chart
					clippedTip(text, "", 12, 500)
					text = strings.Trim(strings.Join([]string{helmUpdated(v.Updated), v.Description}, " · "), " ·")
					clippedTip(text, "", 11, 0).Style(style.TextColor(style.Palette.TextMuted))
				})
				if v.CanRollback(d.history[0]) {
					iconButtonTip("history", locales.KubeRollbackOpen(), locales.KubeHelmRollbackTo(v.Revision)).
						Disabled(blocked).OnClick(func() { a.planHelm(d, v.Revision) })
				}
			})
		}
	})
}

func (a *App) loadHelmDiff(d *helmDetails) {
	if a.ReadHelmContent == nil || d.diffFrom <= 0 || d.diffTo <= 0 {
		return
	}
	d.clearDiff()
	d.diffPending = 2
	a.NotifyKube()
	manifest := d.diffTab == 1
	fromRev, toRev := d.diffFrom, d.diffTo
	finish := func() {
		d.diffPending--
		if d.diffPending <= 0 {
			d.diffDone = true
		}
		a.NotifyKube()
	}
	d.diffStopFrom = a.ReadHelmContent(d.target, fromRev, manifest, func(text string, err error) {
		if a.cluster.helmDetail != d {
			return
		}
		if err != nil && d.diffErr == nil {
			d.diffErr = err
		}
		d.diffFromText = text
		finish()
	})
	d.diffStopTo = a.ReadHelmContent(d.target, toRev, manifest, func(text string, err error) {
		if a.cluster.helmDetail != d {
			return
		}
		if err != nil && d.diffErr == nil {
			d.diffErr = err
		}
		d.diffToText = text
		finish()
	})
}

func (a *App) helmRevisionDiffView(d *helmDetails) {
	labels := make([]string, len(d.history))
	byLabel := make(map[string]int, len(d.history))
	for i, v := range d.history {
		lbl := "#" + strconv.Itoa(v.Revision)
		labels[i] = lbl
		byLabel[lbl] = v.Revision
	}
	if d.diffFrom == 0 || byLabel[d.diffFromLbl] == 0 {
		d.diffFrom = d.history[1].Revision
		d.diffFromLbl = "#" + strconv.Itoa(d.diffFrom)
	}
	if d.diffTo == 0 || byLabel[d.diffToLbl] == 0 {
		d.diffTo = d.history[0].Revision
		d.diffToLbl = "#" + strconv.Itoa(d.diffTo)
	}
	fromSig := boundSignal(func() string {
		a.readKube()
		return d.diffFromLbl
	}, func(v string) {
		d.diffFromLbl = v
		d.diffFrom = byLabel[v]
		d.clearDiff()
		a.NotifyKube()
	})
	toSig := boundSignal(func() string {
		a.readKube()
		return d.diffToLbl
	}, func(v string) {
		d.diffToLbl = v
		d.diffTo = byLabel[v]
		d.clearDiff()
		a.NotifyKube()
	})
	diffTabSig := boundSignal(func() int {
		a.readKube()
		return d.diffTab
	}, func(v int) {
		if d.diffTab != v {
			d.diffTab = v
			d.clearDiff()
			a.NotifyKube()
		}
	})
	detailSection(locales.KubeHelmDiffTitle())
	ui.Column().Style(style.Margin(0, 16, 6, 16), style.Gap(10), style.Padding(10, 12), style.Radius(9), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Text(locales.KubeHelmDiffFrom()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
			styledSelect(fromSig, labels).Style(style.Width(78), style.Height(podActionHeight))
			ui.Text(locales.KubeHelmDiffTo()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
			styledSelect(toSig, labels).Style(style.Width(78), style.Height(podActionHeight))
			segments("helm-diff-kind", diffTabSig, []segment{
				{locales.KubeHelmValues(), ""},
				{locales.KubeHelmManifest(), ""},
			})
			kubeActionButton("git-branch", locales.KubeHelmDiffCompare(), podActionHeight).
				Key("helm-diff-compare").
				Disabled(d.diffPending > 0 || d.diffFrom == d.diffTo).
				OnClick(func() { a.loadHelmDiff(d) })
		})
		switch {
		case d.diffPending > 0:
			ui.Spinner().Style(style.Width(14), style.Height(14))
		case d.diffDone && d.diffErr != nil:
			toolNote(a.helmReadError(d.diffErr))
		case d.diffDone:
			lines := ops.Diff(d.diffFromText, d.diffToText)
			if len(lines) == 0 {
				toolNote(locales.KubeHelmDiffSame())
			} else {
				compareDiffCard(fmt.Sprintf("#%d → #%d", d.diffFrom, d.diffTo), lines)
			}
		}
	})
}

func helmUpdated(updated string) string {
	if parsed, err := time.Parse(time.RFC3339Nano, updated); err == nil {
		return parsed.Local().Format("2006-01-02 15:04")
	}
	return cmp.Or(updated, "—")
}

func (a *App) helmContentView(d *helmDetails) {
	part := d.content
	ui.Column().Style(style.Gap(8), style.Padding(8, 16)).Children(func() {
		switch {
		case a.ReadHelmContent == nil:
			return
		case part == nil || !part.done:
			ui.Spinner().Style(style.Width(16), style.Height(16))
		case part.err != nil:
			toolNote(a.helmReadError(part.err))
			ui.Button(locales.KubeResourceReload()).Key("helm-content-retry").Style(style.AlignSelf(style.Start)).OnClick(func() {
				d.clearContent()
				a.syncHelmContent()
				a.NotifyKube()
			})
		default:
			text := strings.TrimRight(part.text, "\r\n")
			if text == "" || d.tab == helmValues && (text == "null" || text == "{}") {
				toolNote(locales.KubeHelmContentEmpty())
				return
			}
			ui.Text(text).Style(style.Font(FontMono), style.FontSize(11.5)).Selectable()
		}
	})
}
