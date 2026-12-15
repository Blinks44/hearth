package ui

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) clusterOverview(cl *kube.Cluster) {
	current := func() *kube.Cluster {
		if a.cluster.data != nil && a.cluster.data.Overview != nil {
			return a.cluster.data
		}
		return cl
	}
	ui.Dynamic(func() {
		a.readKube()
		cur := current()
		if cur == nil || cur.Overview == nil {
			return
		}
		o := cur.Overview
		var readyNodes, readyPods, podProblems int
		var requested, allocatable kube.Resources
		versions := make(map[string]bool)
		for _, n := range o.Nodes {
			if n.Ready {
				readyNodes++
			}
			if n.Version != "" {
				versions[n.Version] = true
			}
			requested.CPU += n.Requested.CPU
			requested.Memory += n.Requested.Memory
			allocatable.CPU += n.Allocatable.CPU
			allocatable.Memory += n.Allocatable.Memory
		}
		for _, p := range cur.Pods {
			if podTrouble(p) {
				podProblems++
			} else if p.Phase == "Running" {
				readyPods++
			}
		}
		ui.Row().Style(style.Gap(12)).Children(func() {
			nodes, caption := locales.KubeGroupReady(readyNodes, len(o.Nodes)), ""
			if o.NodesErr != nil {
				nodes, caption = "–", a.accessWords(o.NodesErr)
			} else if len(versions) == 1 {
				for v := range versions {
					caption = v
				}
			}
			overviewStat(locales.KubeOverviewNodes(), nodes, func() {
				overviewCaption(caption, pal.TextFaint)
			})
			overviewStat("Pods", locales.KubeGroupReady(readyPods, len(cur.Pods)), func() {
				if podProblems > 0 {
					overviewCaption(locales.KubeOverviewPodProblems(podProblems), pal.DangerText)
				}
			})
			err := o.NodesErr
			if err == nil {
				err = o.RequestsErr
			}
			a.overviewRequest(locales.KubeOverviewCPU(), requested.CPU, allocatable.CPU, err, locales.KubeOverviewCores)
			a.overviewRequest(locales.KubeOverviewMemory(), requested.Memory, allocatable.Memory, err, func(req, total float64) string {
				return locales.KubeOverviewGiB(req/(1<<30), total/(1<<30))
			})
		})
		a.metricsNotice(cur.MetricsErr)
	})
	a.overviewMetricsCharts(cl)
	ui.Dynamic(func() {
		a.readKube()
		cur := current()
		if cur == nil || cur.Overview == nil {
			return
		}
		o := cur.Overview
		columns(14, func() { a.overviewAttention(cur) }, func() {
			a.overviewNodes(o)
			a.overviewWarnings(o)
		})
	})
}

func overviewStat(label, value string, caption func()) {
	ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(92), style.Gap(3), style.Padding(10, 13), style.Radius(10), style.BorderWidth(1), style.BorderColor(pal.Divider), style.Background(style.Palette.
		Background)).Children(func() {
		clipped(label).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		ui.Text(value).Style(style.FontSize(19), style.FontWeight(600))
		caption()
	})
}

func overviewCaption(label string, color style.Color) {
	if label != "" {
		clipped(label).Style(style.FontSize(11.5), style.TextColor(color))
	}
}

func (a *App) overviewRequest(label string, requested, total float64, err error, amount func(float64, float64) string) {
	if err != nil || total <= 0 {
		caption := locales.KubeOverviewNoCapacity()
		if err != nil {
			caption = a.accessWords(err)
		}
		overviewStat(label, "–", func() { overviewCaption(caption, pal.TextFaint) })
		return
	}
	share := requested / total
	overviewStat(label, requestPercent(share), func() {
		requestBar(share, Accent)
		overviewCaption(amount(requested, total), pal.TextFaint)
	})
}

func requestPercent(share float64) string {
	if share > 0 && share < 0.005 {
		return "<1%"
	}
	return strconv.FormatFloat(math.Round(share*100), 'f', 0, 64) + "%"
}

func requestBar(share float64, color style.Color) {
	ui.Column().Style(style.Height(6), style.Radius(3), style.Background(pal.Line)).Children(func() {
		if share > 0 {
			ui.Box().Style(style.Width(style.Percent(float32(min(share, 1)*100))), style.Height(6), style.Radius(3), style.Background(color))
		}
	})
}

func overviewPanel(title, caption string, rows func()) {
	ui.Column().Style(style.Radius(12), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(pal.Divider), style.Background(style.Palette.Background)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(10, 13), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Text(title).Style(style.FontSize(13.5), style.FontWeight(500))
			overviewCaption(caption, pal.TextFaint)
		})
		rows()
	})
}

func overviewMessage(message string) {
	ui.Text(message).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(10, 13))
}

type overviewProblem struct {
	key, name, detail string
	waiting           bool
	open              func()
}

func (a *App) overviewAttention(cl *kube.Cluster) {
	c := ui.Current()
	s := &a.cluster
	var problems []overviewProblem
	for _, p := range cl.Pods {
		if story, ok := storyOf(p, nil, c.Now()); ok {
			problems = append(problems, overviewProblem{"pod-" + p.UID, "Pod · " + p.Name, p.Namespace + " · " + story.line(), story.waiting, func() {
				a.openPod(p)
			}})
		}
	}
	for _, d := range cl.Deployments {
		if deploymentTrouble(d) || d.Stalled != "" {
			label, _, _ := deploymentTag(d)
			if d.Stalled != "" {
				label = d.Stalled
			}
			problems = append(problems, overviewProblem{"deployment-" + d.UID, "Deployment · " + d.Name, d.Namespace + " · " + label, rolling(d) && d.Stalled == "", func() {
				s.kind, s.deployment, s.tab, s.deploymentFilter, s.query = kindDeployments, d.UID, 0, deploymentsAll, ""
				a.NotifyKube()
			}})
		}
	}
	if batch := cl.Batch; batch != nil {
		for _, j := range batch.Jobs {
			if j.State == kube.JobFailed && (j.CronJob == "" || batch.CronJobsErr != nil) {
				job := j
				problems = append(problems, overviewProblem{"job-" + job.UID, "Job · " + job.Name, job.Namespace + " · " + jobFailure(job), false, func() {
					a.openResourceLink(resourceLink{kind: kindJobs, namespace: job.Namespace, name: job.Name, uid: job.UID})
				}})
			}
		}
		for _, j := range batch.CronJobs {
			if lastCronFailed(j) {
				cj := j
				problems = append(problems, overviewProblem{"cronjob-" + cj.UID, "CronJob · " + cj.Name, cj.Namespace + " · " + jobFailure(cj.Runs[0]), false, func() {
					a.openResourceLink(resourceLink{kind: kindCronJobs, namespace: cj.Namespace, name: cj.Name, uid: cj.UID})
				}})
			}
		}
	}
	for _, n := range cl.Overview.Nodes {
		if !n.Ready {
			name := n.Name
			problems = append(problems, overviewProblem{
				key:    "node-" + name,
				name:   locales.KubeOverviewNode(name),
				detail: locales.KubeOverviewNodeNoReady(),
				open:   func() { a.openResourceLink(resourceLink{kind: kindNodes, name: name}) },
			})
		}
	}
	overviewPanel(locales.KubeOverviewAttention(), strconv.Itoa(len(problems)), func() {
		if len(problems) == 0 {
			if cl.Overview.NodesErr != nil || cl.Batch != nil && (cl.Batch.JobsErr != nil || cl.Batch.CronJobsErr != nil) {
				overviewMessage(locales.KubeOverviewNoWorkloadProblems())
			} else {
				overviewMessage(locales.KubeOverviewNoProblems())
			}
		}
		for i, p := range problems {
			a.overviewProblemRow(p, i > 0)
		}
	})
}

func (a *App) overviewProblemRow(p overviewProblem, divider bool) {
	icon, color := "circle-alert", pal.DangerText
	if p.waiting {
		icon, color = "triangle-alert", pal.WarningText
	}
	row := ui.Row().Key(p.key).Style(style.MinHeight(52), style.Gap(10), style.Align(style.Center), style.Padding(7, 13))
	if divider {
		row.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
	}
	row.Children(func() {
		ui.Icon(Icon(icon)).Style(style.Width(15), style.Height(15), style.TextColor(color), style.NoShrink(true))
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			clipped(p.name).Style(style.FontSize(13.5), style.FontWeight(500))
			clipped(p.detail).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		})
		if p.open != nil {
			ui.Button(locales.KubeClusterOpen()).Label(locales.KubeClusterOpen() + " " + p.name).Style(style.Height(24)).OnClick(p.open)
		}
	})
}

func (a *App) overviewNodes(o *kube.Overview) {
	caption := ""
	if o.NodesErr == nil {
		caption = strconv.Itoa(len(o.Nodes))
	}
	overviewPanel(locales.KubeOverviewNodes(), caption, func() {
		switch {
		case o.NodesErr != nil:
			overviewMessage(a.accessWords(o.NodesErr))
		case len(o.Nodes) == 0:
			overviewMessage(locales.KubeOverviewNoNodes())
		default:
			for _, n := range o.Nodes {
				a.overviewNodeRow(n, o.RequestsErr == nil)
			}
		}
	})
}

func (a *App) overviewNodeRow(n kube.Node, requests bool) {
	dot := style.Palette.Success
	if !n.Ready {
		dot = style.Palette.Danger
	}
	var shares [2]float64
	labels := [2]string{"–", "–"}
	if requests && n.Allocatable.CPU > 0 {
		shares[0] = n.Requested.CPU / n.Allocatable.CPU
		labels[0] = requestPercent(shares[0])
	}
	if requests && n.Allocatable.Memory > 0 {
		shares[1] = n.Requested.Memory / n.Allocatable.Memory
		labels[1] = requestPercent(shares[1])
	}
	name := n.Name
	row := ui.ButtonBase().Key("overview-node-"+name).Style(style.MinHeight(48), style.Padding(8, 13), style.Align(style.Stretch)).Label(locales.KubeClusterOpen() + " " + name).
		OnClick(func() { a.openResourceLink(resourceLink{kind: kindNodes, name: name}) })
	row.Style(style.Hover(style.Background(pal.RowHover)))
	row.Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(6)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.Background(dot), style.NoShrink(true))
				clipped(n.Name).Style(style.Font(FontMono), style.FontSize(12), style.Grow(1), style.MinWidth(0))
				overviewCaption(locales.KubeOverviewNodeRequests(labels[0], labels[1]), pal.TextFaint)
			})
			if n.Usage != nil {
				overviewCaption(locales.KubeMetricsNodeUse(metricsCPU(n.Usage.CPU), metricsMemory(n.Usage.Memory)), pal.TextFaint)
			}
			if requests {
				ui.Row().Style(style.Gap(8)).Children(func() {
					for _, share := range shares {
						ui.Column().Style(style.Grow(1), style.Basis(0)).Children(func() {
							color := pal.Info
							if share >= .7 {
								color = style.Palette.Warning
							}
							requestBar(share, color)
						})
					}
				})
			}
		})
	})
}

func (a *App) overviewWarnings(o *kube.Overview) {
	caption := ""
	if o.WarningsErr == nil {
		caption = locales.KubeOverviewLastHour(len(o.Warnings))
	}
	overviewPanel(locales.KubeOverviewWarnings(), caption, func() {
		if o.WarningsErr != nil {
			overviewMessage(a.accessWords(o.WarningsErr))
			return
		}
		if len(o.Warnings) == 0 {
			overviewMessage(locales.KubeOverviewNoWarnings())
		}
		for _, e := range o.Warnings[:min(3, len(o.Warnings))] {
			ui.Row().Style(style.Gap(8), style.Padding(6, 13), style.Align(style.Center)).Children(func() {
				aiTag(e.Reason, pal.WarningSoft, pal.WarningText).Style(style.NoShrink(true))
				object := e.Object.Name
				if e.Namespace != "" {
					object = e.Namespace + "/" + object
				}
				if e.Object.Kind != "" {
					object = strings.ToLower(e.Object.Kind) + "/" + object
				}
				if object == "" {
					object = e.Message
				}
				ui.Text(object).Style(style.SingleLine(true), style.Font(FontMono), style.FontSize(11.5), style.Grow(1), style.MinWidth(0)).Tooltip(e.Message)
				count := locales.KubeEventCount(e.Count)
				if !e.Last.IsZero() {
					count = locales.KubeEventRepeated(e.Count, age(e.Last))
				}
				ui.Text(count).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.NoShrink(true))
			})
		}
	})
}
