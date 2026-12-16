package ui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// Batch filters use the conditions reported by the controller. A retry
// does not make a Job failed until its Failed condition is true.
const (
	batchAll = iota
	batchFailed
	batchRunning
	batchSuspended
)

func lastCronFailed(j kube.CronJob) bool { return len(j.Runs) > 0 && j.Runs[0].State == kube.JobFailed }

func jobState(state kube.JobState) (text string, bg, fg style.Color) {
	switch state {
	case kube.JobFailed:
		return locales.KubeJobFailed(), pal.DangerSoft, pal.DangerText
	case kube.JobSucceeded:
		return locales.KubeJobSucceeded(), pal.SuccessSoft, pal.SuccessText
	case kube.JobRunning:
		return locales.KubeJobRunning(), pal.InfoSoft, pal.InfoText
	case kube.JobSuspended:
		return locales.KubeJobSuspended(), pal.Muted, style.Palette.TextMuted
	default:
		return locales.KubeJobPending(), pal.WarningSoft, pal.WarningText
	}
}

func cronStatusTag(j kube.CronJob) (text string, bg, fg style.Color) {
	switch {
	case j.Suspended:
		return locales.KubeJobSuspended(), pal.Muted, style.Palette.TextMuted
	case j.Active > 0:
		return locales.KubeJobRunning(), pal.InfoSoft, pal.InfoText
	case lastCronFailed(j):
		return locales.KubeCronScheduled(), pal.DangerSoft, pal.DangerText
	default:
		return locales.KubeCronScheduled(), pal.SuccessSoft, pal.SuccessText
	}
}

func batchMatches(query, name, namespace string) bool {
	return strings.Contains(strings.ToLower(namespace+"/"+name), strings.ToLower(strings.TrimSpace(query)))
}

func batchKindFilter(selected int, failed, running, suspended bool) bool {
	switch selected {
	case batchFailed:
		return failed
	case batchRunning:
		return running
	case batchSuspended:
		return suspended
	default:
		return true
	}
}

func (a *App) batchFilters(filter *int, counts func() [4]int, placeholder string) {
	s := &a.cluster
	filterSig := boundSignal(func() int {
		a.readKube()
		return *filter
	}, func(v int) {
		*filter = v
		a.NotifyKube()
	})
	querySig := boundSignal(func() string {
		a.readKube()
		return s.query
	}, func(v string) {
		s.query = v
		a.NotifyKube()
	})
	kubeToolbar(func() {
		ui.DynamicOn(func() [4]int {
			a.readKube()
			return counts()
		}, func(c [4]int) {
			segments("batch-filter", filterSig, []segment{
				{locales.TabAll(), strconv.Itoa(c[batchAll])},
				{locales.KubeJobFilterFailed(), strconv.Itoa(c[batchFailed])},
				{locales.KubeJobRunning(), strconv.Itoa(c[batchRunning])},
				{locales.KubeJobSuspended(), strconv.Itoa(c[batchSuspended])},
			})
		})
	}, func() {
		kubeSearchField("cluster-query", querySig, &s.queryField, placeholder)
	})
}

func (a *App) openJob(j kube.Job) {
	s := &a.cluster
	s.kind, s.query, s.jobFilter, s.resourceLink = kindJobs, "", batchAll, resourceLink{}
	s.job, s.tab, s.revealWorkload = j.UID, 0, j.UID
	a.NotifyKube()
}

func (a *App) openCronJob(cj kube.CronJob) {
	s := &a.cluster
	s.kind, s.query, s.cronJobFilter, s.resourceLink = kindCronJobs, "", batchAll, resourceLink{}
	s.cronJob, s.tab, s.revealWorkload = cj.UID, 0, cj.UID
	a.NotifyKube()
}

func (a *App) jobsView(cl *kube.Cluster) {
	s := &a.cluster
	currentCluster := func() *kube.Cluster {
		if s.data != nil && s.data.Batch != nil {
			return s.data
		}
		return cl
	}
	compute := func(cur *kube.Cluster) (counts [4]int, shown []kube.Job, selected kube.Job, ids []string, bulkSelected []kubeBulkTarget) {
		if cur == nil || cur.Batch == nil {
			return
		}
		for _, j := range cur.Batch.Jobs {
			failed, running, suspended := j.State == kube.JobFailed, j.State == kube.JobRunning, j.State == kube.JobSuspended
			for i := range counts {
				if batchKindFilter(i, failed, running, suspended) {
					counts[i]++
				}
			}
			if batchKindFilter(s.jobFilter, failed, running, suspended) && batchMatches(s.query, j.Name, j.Namespace) {
				shown = append(shown, j)
			}
			if j.UID != "" && j.UID == s.job {
				selected = j
			}
		}
		slices.SortStableFunc(shown, func(a, b kube.Job) int {
			return cmp.Compare(batchIssueOrder(a.State == kube.JobFailed), batchIssueOrder(b.State == kube.JobFailed))
		})
		sort := s.sortOf(kindJobs)
		sortRows(*sort, shown, map[string]func(x, y kube.Job) int{
			"name":      func(x, y kube.Job) int { return cmp.Compare(x.Name, y.Name) },
			"status":    func(x, y kube.Job) int { return cmp.Compare(x.State, y.State) },
			"completed": func(x, y kube.Job) int { return cmp.Compare(x.Completed, y.Completed) },
			"age":       func(x, y kube.Job) int { return y.Created.Compare(x.Created) },
		})
		for _, j := range shown {
			if j.UID == "" {
				continue
			}
			ids = append(ids, j.UID)
			if s.bulk.selected[j.UID] {
				bulkSelected = append(bulkSelected, kubeBulkTarget{ref: a.resourceRef("Job", j.Namespace, j.Name, j.UID)})
			}
		}
		return
	}
	ui.Show(func() bool {
		a.readKube()
		cur := currentCluster()
		return cur != nil && cur.Batch != nil && cur.Batch.JobsErr != nil
	}, func() {
		ui.DynamicOn(func() string {
			a.readKube()
			if cur := currentCluster(); cur != nil && cur.Batch != nil && cur.Batch.JobsErr != nil {
				return a.accessWords(cur.Batch.JobsErr)
			}
			return ""
		}, func(msg string) {
			if msg != "" {
				warningRow(locales.KubeBatchReadError("Jobs", msg))
			}
		})
	}, func() {
		a.batchFilters(&s.jobFilter, func() [4]int {
			counts, _, _, _, _ := compute(currentCluster())
			return counts
		}, locales.KubeJobSearch())
		type paneKey struct {
			empty bool
			uid   string
		}
		ui.DynamicOn(func() paneKey {
			a.readKube()
			_, shown, selected, _, _ := compute(currentCluster())
			if len(shown) == 0 {
				return paneKey{empty: true}
			}
			return paneKey{uid: selected.UID}
		}, func(pk paneKey) {
			if pk.empty {
				toolNote(locales.KubeBatchEmpty("Jobs"))
				return
			}
			compact := pk.uid != ""
			tracks := []style.Track{style.Fixed(18), style.Fr(1.35), style.Fr(1), style.Fr(0.85), style.Fixed(66), style.Fixed(28)}
			headers := []sortColumn{
				sortCol(locales.KubeClusterName(), "name"), sortCol(locales.KubeClusterStatus(), "status"),
				sortCol(locales.KubeJobCompleted(), "completed"), sortColRight(locales.KubeClusterAge(), "age"), {},
			}
			if compact {
				tracks = []style.Track{style.Fixed(18), style.Fr(1.35), style.Fr(0.85)}
				headers = []sortColumn{sortCol(locales.KubeClusterName(), "name"), sortCol(locales.KubeClusterStatus(), "status")}
			}
			dataTracks := tracks[1:]
			if !compact {
				dataTracks = tracks[1 : len(tracks)-1]
			}
			var detail func()
			if compact {
				detail = func() {
					cur := currentCluster()
					if cur == nil || cur.Batch == nil {
						return
					}
					if idx := slices.IndexFunc(cur.Batch.Jobs, func(j kube.Job) bool { return j.UID == pk.uid }); idx >= 0 {
						a.jobDetail(cur, cur.Batch.Jobs[idx])
					}
				}
			}
			type headKey struct {
				sort       tableSort
				hasKubectl bool
				idsKey     string
			}
			type jobsListModel struct {
				keys  []string
				byKey map[string]kube.Job
			}
			jobKey := func(j kube.Job) string {
				if j.UID != "" {
					return j.UID
				}
				return j.Namespace + "/" + j.Name
			}
			listMemo := ui.NewMemo(func() *jobsListModel {
				a.readKube()
				_, shown, _, _, _ := compute(currentCluster())
				keys := make([]string, len(shown))
				byKey := make(map[string]kube.Job, len(shown))
				for i, j := range shown {
					k := jobKey(j)
					keys[i] = k
					byKey[k] = j
				}
				return &jobsListModel{keys: keys, byKey: byKey}
			})
			workloadPanes(func() {
				ui.DynamicOn(func() headKey {
					a.readKube()
					a.readSnap()
					_, _, _, ids, _ := compute(currentCluster())
					_, hasKubectl := cliCopy(a.cliState(), "kubectl")
					return headKey{
						sort:       *s.sortOf(kindJobs),
						hasKubectl: hasKubectl,
						idsKey:     strings.Join(ids, "\x00"),
					}
				}, func(k headKey) {
					var ids []string
					if k.idsKey != "" {
						ids = strings.Split(k.idsKey, "\x00")
					}
					sort := s.sortOf(kindJobs)
					sortHead(tracks, func() {
						if k.hasKubectl {
							s.bulk.checkbox("jobs-select-all", locales.KubeBulkSelectAll(), ids)
						}
					}, sort, a.NotifyKube, headers...)
				})
			}, func() {
				ui.For(func() []string {
					return listMemo.Get().keys
				}, func(k string) string { return k }, func(rowKey string) {
					currentJob := func() (kube.Job, bool) {
						j, ok := listMemo.Get().byKey[rowKey]
						return j, ok
					}
					peekJob := func() (kube.Job, bool) {
						m := listMemo.Peek()
						if m == nil {
							return kube.Job{}, false
						}
						j, ok := m.byKey[rowKey]
						return j, ok
					}
					initial, _ := peekJob()
					ref := ui.Untrack(func() ops.KubeResource {
						return a.resourceRef("Job", initial.Namespace, initial.Name, initial.UID)
					})
					line := workloadSelectionRow(pal.Line).Key("job-row-" + initial.UID).Style(style.Dynamic(func() style.Attr {
						j, ok := currentJob()
						if !ok {
							return style.Of()
						}
						switch {
						case j.UID != "" && j.UID == s.job:
							return style.Of(style.Background(pal.ActiveRow), style.Hover(style.Background(pal.ActiveRow)))
						case j.State == kube.JobFailed:
							return style.Background(pal.DangerSoft.Alpha(0.35))
						default:
							return style.Of()
						}
					}))
					line.Children(func() {
						var rowIDs []string
						if initial.UID != "" {
							rowIDs = []string{initial.UID}
						}
						ui.Column().Style(style.Width(18), style.NoShrink(true), style.Align(style.Start), style.Justify(style.Center)).Children(func() {
							ui.Show(func() bool {
								a.readSnap()
								_, hasKubectl := cliCopy(a.cliState(), "kubectl")
								return hasKubectl
							}, func() {
								s.bulk.checkbox("job-select", locales.KubeBulkSelect(initial.Name), rowIDs)
							})
						})
						row := resourceGrid(ui.ButtonBase().Key("select-job"), dataTracks).
							Style(style.Padding(6, 0), style.MinHeight(kubeRowMinHeight), style.Grow(1), style.MinWidth(0)).Label(initial.Name).
							OnClick(func() {
								s.toggleWorkload(&s.job, initial.UID)
								a.NotifyKube()
							})
						a.resourceContextMenu(row, ref, func(m *ui.Menu) {
							curRef := ui.Untrack(func() ops.KubeResource {
								return a.resourceRef("Job", initial.Namespace, initial.Name, initial.UID)
							})
							if a.StreamLogs != nil && a.WatchCluster != nil && curRef.Kubectl != "" {
								m.Item(locales.KubeLogsOpen()).Icon(menuIcon("scroll-text")).OnClick(func() {
									a.openOwnerLogs(curRef)
								})
							}
						})
						s.revealWorkloadRow(row, initial.UID)
						row.Children(func() {
							ui.Column().Style(style.MinWidth(0), style.Gap(1)).Children(func() {
								clippedTip(initial.Name, "", 13, 500)
								clipped(initial.Namespace).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint))
							})
							type jobStatusKey struct {
								state   kube.JobState
								reason  string
								message string
							}
							ui.DynamicOn(func() jobStatusKey {
								j, ok := currentJob()
								if !ok {
									return jobStatusKey{}
								}
								return jobStatusKey{state: j.State, reason: j.Reason, message: j.Message}
							}, func(_ jobStatusKey) {
								j, ok := peekJob()
								if !ok {
									return
								}
								var issue *rowIssue
								if failure := jobFailure(j); failure != "" {
									title := locales.KubeJobFailed()
									if j.Reason != "" && j.Message != "" {
										title = j.Reason
									}
									issue = &rowIssue{
										key:      "kube-job:" + j.UID,
										label:    locales.Details() + " · " + j.Name,
										severity: issueDanger,
										title:    title,
										body:     failure,
									}
								}
								ui.Row().Style(style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
									text, bg, fg := jobState(j.State)
									tipIfTruncated(aiTag(text, bg, fg).Style(style.Shrink(1), style.MinWidth(0), style.MaxWidth(style.Percent(100))), text)
									if !compact {
										a.rowIssueBadge(issue)
									}
								})
							})
							if !compact {
								clipped(func() string {
									j, ok := currentJob()
									if !ok {
										return "0/0"
									}
									return fmt.Sprintf("%d/%d", j.Completed, j.Want)
								}).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
								ui.DynamicOn(func() string {
									j, ok := currentJob()
									if !ok || j.Created.IsZero() {
										return ""
									}
									return age(j.Created)
								}, func(_ string) {
									if j, ok := peekJob(); ok {
										ageCell(j.Created, style.Palette.TextMuted)
									}
								})
							}
						})
						if !compact {
							ui.Row().Style(style.Align(style.Center), style.NoShrink(true)).Children(func() {
								ui.DynamicOn(func() bool {
									a.readSnap()
									_, hasKubectl := cliCopy(a.cliState(), "kubectl")
									return hasKubectl
								}, func(_ bool) {
									curRef := ui.Untrack(func() ops.KubeResource {
										return a.resourceRef("Job", initial.Namespace, initial.Name, initial.UID)
									})
									a.batchResourceMenu(curRef)
								})
							})
						}
					})
				})
			}, pk.uid, detail)
		})
		type bulkKey struct {
			idsKey     string
			blocked    bool
			hasKubectl bool
		}
		ui.DynamicOn(func() bulkKey {
			a.readKube()
			a.readOps()
			a.readSnap()
			_, _, _, _, bulkSelected := compute(currentCluster())
			if len(bulkSelected) == 0 {
				return bulkKey{}
			}
			ids := make([]string, len(bulkSelected))
			for i, t := range bulkSelected {
				ids[i] = t.ref.UID
			}
			return bulkKey{
				idsKey:     strings.Join(ids, "\x00"),
				blocked:    s.bulk.busy || a.op.running(),
				hasKubectl: bulkSelected[0].ref.Kubectl != "",
			}
		}, func(k bulkKey) {
			if k.idsKey == "" {
				return
			}
			bulkSelected := ui.Untrack(func() []kubeBulkTarget {
				_, _, _, _, sel := compute(currentCluster())
				return sel
			})
			a.kubeBulkBar(bulkSelected)
		})
	})
}

func (a *App) jobDetail(cl *kube.Cluster, selected kube.Job) {
	s := &a.cluster
	tabSig := boundSignal(func() int {
		a.readKube()
		return s.tab
	}, func(v int) {
		s.tab = v
		a.NotifyKube()
	})
	current := func() (*kube.Cluster, kube.Job) {
		cur := cl
		if s.data != nil && s.data.Batch != nil {
			cur = s.data
		}
		j := selected
		if cur != nil && cur.Batch != nil {
			if idx := slices.IndexFunc(cur.Batch.Jobs, func(item kube.Job) bool { return item.UID == selected.UID }); idx >= 0 {
				j = cur.Batch.Jobs[idx]
			}
		}
		return cur, j
	}
	ref := a.resourceRef("Job", selected.Namespace, selected.Name, selected.UID)
	type frameKey struct {
		tab     int
		hasYAML bool
	}
	ui.DynamicOn(func() frameKey {
		a.readKube()
		f := s.resources[ref]
		hasYAML := f != nil && (f.editor != nil || s.tab == 2)
		tab := clampDetailTab(&s.tab, 2, hasYAML)
		return frameKey{tab: tab, hasYAML: hasYAML}
	}, func(fk frameKey) {
		detailFrame(fk.tab, fk.tab == 2, func() {
			type headerKey struct {
				name       string
				state      kube.JobState
				subtitle   string
				cronJob    string
				eventsText string
				busy       bool
				opRunning  bool
			}
			ui.DynamicOn(func() headerKey {
				a.readKube()
				a.readOps()
				cur, j := current()
				events, read := clusterEvents(cur, j.UID)
				meta := []string{"Job", j.Namespace}
				meta = append(meta, j.Images...)
				if !j.Created.IsZero() {
					meta = append(meta, locales.KubeCreatedAgo(age(j.Created)))
				}
				eventsText := ""
				if read && cur.EventsErr == nil {
					eventsText = strconv.Itoa(len(events))
				}
				f := a.cluster.resources[ref]
				return headerKey{
					name:       j.Name,
					state:      j.State,
					subtitle:   strings.Join(meta, " · "),
					cronJob:    j.CronJob,
					eventsText: eventsText,
					busy:       f != nil && f.busy,
					opRunning:  a.op.running(),
				}
			}, func(hk headerKey) {
				_, j := current()
				label, bg, fg := jobState(hk.state)
				var extra func()
				if hk.cronJob != "" {
					extra = func() {
						a.ownerChip(j.Namespace, kube.Owner{Kind: "CronJob", Name: hk.cronJob})
					}
				}
				hasActions := ref.Kubectl != "" && (a.BuildPlan != nil || a.StreamLogs != nil && a.WatchCluster != nil)
				var actions func()
				if hasActions {
					actions = func() {
						a.ownerLogsButton(ref)
						a.resourceActions(ref, 2)
					}
				}
				kubeDetailHeader(kubeDetailHeaderSpec{
					icon:     ownerIcon("Job"),
					title:    hk.name,
					badge:    &kubeDetailBadge{label: label, bg: bg, fg: fg},
					subtitle: hk.subtitle,
					extra:    extra,
					onClose: func() {
						s.toggleWorkload(&s.job, j.UID)
						a.NotifyKube()
					},
					tabs: func() {
						tabs := []segment{{locales.KubeTabOverview(), ""}, {locales.KubeTabEvents(), hk.eventsText}}
						if fk.hasYAML {
							tabs = append(tabs, segment{locales.KubeResourceYaml(), ""})
						}
						segments("job-tab", tabSig, tabs)
					},
					actions: actions,
				})
			})
		}, func() {
			if fk.tab == 2 {
				if s.resources[ref] != nil {
					a.resourceEditor(s.resources[ref])
				}
				return
			}
			if fk.tab == 1 {
				type eventsKey struct {
					read     bool
					errStr   string
					count    int
					lastNano int64
					totalCnt int
					narrow   bool
				}
				ui.DynamicOn(func() eventsKey {
					a.readKube()
					cur, j := current()
					events, read := clusterEvents(cur, j.UID)
					var errStr string
					if cur.EventsErr != nil {
						errStr = cur.EventsErr.Error()
					}
					var lastNano int64
					var totalCnt int
					for _, e := range events {
						if n := e.Last.UnixNano(); n > lastNano {
							lastNano = n
						}
						totalCnt += max(e.Count, 1)
					}
					return eventsKey{read: read, errStr: errStr, count: len(events), lastNano: lastNano, totalCnt: totalCnt, narrow: narrow()}
				}, func(_ eventsKey) {
					cur, j := current()
					events, read := clusterEvents(cur, j.UID)
					workloadEventList(events, read, cur.EventsErr, 0)
				})
				return
			}
			type overviewKey struct {
				state       kube.JobState
				reason      string
				message     string
				completed   int
				want        int
				active      int
				failed      int
				startedAge  string
				duration    string
				parallelism int
				backoff     int
				hasBackoff  bool
				relCount    int
				relErrs     int
			}
			ui.DynamicOn(func() overviewKey {
				a.readKube()
				a.readOps()
				cur, j := current()
				startedAge := ""
				if !j.Started.IsZero() {
					startedAge = age(j.Started)
				}
				duration := ""
				if !j.Started.IsZero() && !j.CompletedAt.IsZero() && !j.CompletedAt.Before(j.Started) {
					duration = span(j.CompletedAt.Sub(j.Started))
				}
				backoff, hasBackoff := 0, false
				if j.BackoffLimit != nil {
					backoff, hasBackoff = *j.BackoffLimit, true
				}
				relations := relationshipsFor(cur, j.Namespace, j.UID)
				return overviewKey{
					state:       j.State,
					reason:      j.Reason,
					message:     j.Message,
					completed:   j.Completed,
					want:        j.Want,
					active:      j.Active,
					failed:      j.Failed,
					startedAge:  startedAge,
					duration:    duration,
					parallelism: j.Parallelism,
					backoff:     backoff,
					hasBackoff:  hasBackoff,
					relCount:    len(relations.Links),
					relErrs:     len(relations.Errors),
				}
			}, func(_ overviewKey) {
				cur, j := current()
				label, _, _ := jobState(j.State)
				if failure := jobFailure(j); failure != "" {
					storyCard(podStory{title: cmp.Or(j.Reason, locales.KubeJobFailed()), detail: failure, known: true}, nil)
				}
				detailSection(locales.KubeFacts())
				facts := [][2]string{
					{locales.KubeClusterStatus(), label},
					{locales.KubeJobCompleted(), fmt.Sprintf("%d/%d", j.Completed, j.Want)},
				}
				if j.Active > 0 {
					facts = append(facts, [2]string{locales.KubeJobActive(), strconv.Itoa(j.Active)})
				}
				if j.Failed > 0 {
					facts = append(facts, [2]string{locales.KubeJobFailed(), strconv.Itoa(j.Failed)})
				}
				if !j.Started.IsZero() {
					facts = append(facts, [2]string{locales.KubeJobStarted(), locales.KubeCreatedAgo(age(j.Started))})
				}
				if !j.Started.IsZero() && !j.CompletedAt.IsZero() && !j.CompletedAt.Before(j.Started) {
					facts = append(facts, [2]string{locales.KubeJobDuration(), span(j.CompletedAt.Sub(j.Started))})
				}
				if j.Parallelism > 0 {
					facts = append(facts, [2]string{locales.KubeJobParallelism(), strconv.Itoa(j.Parallelism)})
				}
				if j.BackoffLimit != nil {
					facts = append(facts, [2]string{locales.KubeJobBackoffLimit(), strconv.Itoa(*j.BackoffLimit)})
				}
				factRows(facts)
				relations := relationshipsFor(cur, j.Namespace, j.UID)
				a.resourceRelationships(relations.Links, relations.Errors)
			})
		})
	})
}

func (a *App) cronJobsView(cl *kube.Cluster) {
	s := &a.cluster
	currentCluster := func() *kube.Cluster {
		if s.data != nil && s.data.Batch != nil {
			return s.data
		}
		return cl
	}
	compute := func(cur *kube.Cluster) (counts [4]int, shown []kube.CronJob, selected kube.CronJob, ids []string, bulkSelected []kubeBulkTarget) {
		if cur == nil || cur.Batch == nil {
			return
		}
		for _, j := range cur.Batch.CronJobs {
			for i := range counts {
				if batchKindFilter(i, lastCronFailed(j), j.Active > 0, j.Suspended) {
					counts[i]++
				}
			}
			if batchKindFilter(s.cronJobFilter, lastCronFailed(j), j.Active > 0, j.Suspended) && batchMatches(s.query, j.Name, j.Namespace) {
				shown = append(shown, j)
			}
			if j.UID != "" && j.UID == s.cronJob {
				selected = j
			}
		}
		slices.SortStableFunc(shown, func(a, b kube.CronJob) int {
			return cmp.Compare(batchIssueOrder(lastCronFailed(a)), batchIssueOrder(lastCronFailed(b)))
		})
		sort := s.sortOf(kindCronJobs)
		sortRows(*sort, shown, map[string]func(x, y kube.CronJob) int{
			"name":     func(x, y kube.CronJob) int { return cmp.Compare(x.Name, y.Name) },
			"schedule": func(x, y kube.CronJob) int { return cmp.Compare(x.Schedule, y.Schedule) },
			"runs": func(x, y kube.CronJob) int {
				return cmp.Compare(batchIssueOrder(lastCronFailed(x)), batchIssueOrder(lastCronFailed(y)))
			},
			"status": func(x, y kube.CronJob) int { return cmp.Compare(cronStatus(x), cronStatus(y)) },
		})
		for _, j := range shown {
			if j.UID == "" {
				continue
			}
			ids = append(ids, j.UID)
			if s.bulk.selected[j.UID] {
				bulkSelected = append(bulkSelected, kubeBulkTarget{ref: a.resourceRef("CronJob", j.Namespace, j.Name, j.UID)})
			}
		}
		return
	}
	ui.Show(func() bool {
		a.readKube()
		cur := currentCluster()
		return cur != nil && cur.Batch != nil && cur.Batch.CronJobsErr != nil
	}, func() {
		ui.DynamicOn(func() string {
			a.readKube()
			if cur := currentCluster(); cur != nil && cur.Batch != nil && cur.Batch.CronJobsErr != nil {
				return a.accessWords(cur.Batch.CronJobsErr)
			}
			return ""
		}, func(msg string) {
			if msg != "" {
				warningRow(locales.KubeBatchReadError("CronJobs", msg))
			}
		})
	}, func() {
		a.batchFilters(&s.cronJobFilter, func() [4]int {
			counts, _, _, _, _ := compute(currentCluster())
			return counts
		}, locales.KubeCronSearch())
		type paneKey struct {
			empty      bool
			uid        string
			hasActions bool
		}
		ui.DynamicOn(func() paneKey {
			a.readKube()
			a.readSnap()
			_, shown, selected, _, _ := compute(currentCluster())
			if len(shown) == 0 {
				return paneKey{empty: true}
			}
			_, hasKubectl := cliCopy(a.cliState(), "kubectl")
			return paneKey{uid: selected.UID, hasActions: hasKubectl && a.BuildPlan != nil}
		}, func(pk paneKey) {
			if pk.empty {
				toolNote(locales.KubeBatchEmpty("CronJobs"))
				return
			}
			compact := pk.uid != ""
			var actionWidth float32 = 28
			actionHeader := ""
			if pk.hasActions {
				actionWidth, actionHeader = cronActionsWidth, locales.KubeCronOn()
			}
			tracks := []style.Track{style.Fixed(18), style.Fr(1.35), style.Fr(0.95), style.Fr(1), style.Fr(1), style.Fixed(actionWidth)}
			headers := []sortColumn{
				sortCol(locales.KubeClusterName(), "name"), sortCol(locales.KubeClusterStatus(), "status"),
				sortCol(locales.KubeCronSchedule(), "schedule"), sortCol(locales.KubeCronRuns(), "runs"), {label: actionHeader},
			}
			if compact {
				tracks = []style.Track{style.Fixed(18), style.Fr(1.35), style.Fr(0.85)}
				headers = []sortColumn{sortCol(locales.KubeClusterName(), "name"), sortCol(locales.KubeClusterStatus(), "status")}
			}
			dataTracks := tracks[1:]
			if !compact {
				dataTracks = tracks[1 : len(tracks)-1]
			}
			var detail func()
			if compact {
				detail = func() {
					cur := currentCluster()
					if cur == nil || cur.Batch == nil {
						return
					}
					if idx := slices.IndexFunc(cur.Batch.CronJobs, func(j kube.CronJob) bool { return j.UID == pk.uid }); idx >= 0 {
						a.cronJobDetail(cur, cur.Batch.CronJobs[idx])
					}
				}
			}
			type headKey struct {
				sort       tableSort
				hasKubectl bool
				idsKey     string
			}
			type cronListModel struct {
				keys    []string
				byKey   map[string]kube.CronJob
				jobsErr error
			}
			cronKey := func(j kube.CronJob) string {
				if j.UID != "" {
					return j.UID
				}
				return j.Namespace + "/" + j.Name
			}
			listMemo := ui.NewMemo(func() *cronListModel {
				a.readKube()
				cur := currentCluster()
				_, shown, _, _, _ := compute(cur)
				keys := make([]string, len(shown))
				byKey := make(map[string]kube.CronJob, len(shown))
				for i, j := range shown {
					k := cronKey(j)
					keys[i] = k
					byKey[k] = j
				}
				var jobsErr error
				if cur != nil && cur.Batch != nil {
					jobsErr = cur.Batch.JobsErr
				}
				return &cronListModel{keys: keys, byKey: byKey, jobsErr: jobsErr}
			})
			workloadPanes(func() {
				ui.DynamicOn(func() headKey {
					a.readKube()
					a.readSnap()
					_, _, _, ids, _ := compute(currentCluster())
					_, hasKubectl := cliCopy(a.cliState(), "kubectl")
					return headKey{
						sort:       *s.sortOf(kindCronJobs),
						hasKubectl: hasKubectl,
						idsKey:     strings.Join(ids, "\x00"),
					}
				}, func(k headKey) {
					var ids []string
					if k.idsKey != "" {
						ids = strings.Split(k.idsKey, "\x00")
					}
					sort := s.sortOf(kindCronJobs)
					sortHead(tracks, func() {
						if k.hasKubectl {
							s.bulk.checkbox("cronjobs-select-all", locales.KubeBulkSelectAll(), ids)
						}
					}, sort, a.NotifyKube, headers...)
				})
			}, func() {
				ui.For(func() []string {
					return listMemo.Get().keys
				}, func(k string) string { return k }, func(rowKey string) {
					currentCron := func() (kube.CronJob, error, bool) {
						m := listMemo.Get()
						j, ok := m.byKey[rowKey]
						return j, m.jobsErr, ok
					}
					peekCron := func() (kube.CronJob, error, bool) {
						m := listMemo.Peek()
						if m == nil {
							return kube.CronJob{}, nil, false
						}
						j, ok := m.byKey[rowKey]
						return j, m.jobsErr, ok
					}
					initial, _, _ := peekCron()
					ref := ui.Untrack(func() ops.KubeResource {
						return a.resourceRef("CronJob", initial.Namespace, initial.Name, initial.UID)
					})
					line := workloadSelectionRow(pal.Line).Key("cronjob-row-" + initial.UID).Style(style.Dynamic(func() style.Attr {
						j, _, ok := currentCron()
						if !ok {
							return style.Of()
						}
						switch {
						case j.UID != "" && j.UID == s.cronJob:
							return style.Of(style.Background(pal.ActiveRow), style.Hover(style.Background(pal.ActiveRow)))
						case lastCronFailed(j):
							return style.Background(pal.DangerSoft.Alpha(0.35))
						default:
							return style.Of()
						}
					}))
					line.Children(func() {
						var rowIDs []string
						if initial.UID != "" {
							rowIDs = []string{initial.UID}
						}
						ui.Column().Style(style.Width(18), style.NoShrink(true), style.Align(style.Start), style.Justify(style.Center)).Children(func() {
							ui.Show(func() bool {
								a.readSnap()
								_, hasKubectl := cliCopy(a.cliState(), "kubectl")
								return hasKubectl
							}, func() {
								s.bulk.checkbox("cronjob-select", locales.KubeBulkSelect(initial.Name), rowIDs)
							})
						})
						row := resourceGrid(ui.ButtonBase().Key("select-cronjob"), dataTracks).
							Style(style.Padding(6, 0), style.MinHeight(kubeRowMinHeight), style.Grow(1), style.MinWidth(0)).Label(initial.Name).
							OnClick(func() {
								s.toggleWorkload(&s.cronJob, initial.UID)
								a.NotifyKube()
							})
						a.resourceContextMenu(row, ref, nil)
						s.revealWorkloadRow(row, initial.UID)
						row.Children(func() {
							ui.Column().Style(style.MinWidth(0), style.Gap(1)).Children(func() {
								clippedTip(initial.Name, "", 13, 500)
								clipped(initial.Namespace).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint))
							})
							type cronStatusKey struct {
								suspended  bool
								active     bool
								lastFailed bool
								failTitle  string
								failBody   string
							}
							statusKeyFn := func() cronStatusKey {
								j, _, ok := currentCron()
								if !ok {
									return cronStatusKey{}
								}
								k := cronStatusKey{
									suspended:  j.Suspended,
									active:     j.Active > 0,
									lastFailed: lastCronFailed(j),
								}
								if k.lastFailed {
									k.failTitle = j.Runs[0].Name
									k.failBody = jobFailure(j.Runs[0])
								}
								return k
							}
							if compact {
								ui.DynamicOn(statusKeyFn, func(_ cronStatusKey) {
									if j, _, ok := peekCron(); ok {
										text, bg, fg := cronStatusTag(j)
										ui.Row().Style(style.MinWidth(0), style.Align(style.Center)).Children(func() {
											tipIfTruncated(aiTag(text, bg, fg).Style(style.Shrink(1), style.MinWidth(0), style.MaxWidth(style.Percent(100))), text)
										})
									}
								})
								return
							}
							ui.DynamicOn(statusKeyFn, func(k cronStatusKey) {
								if j, _, ok := peekCron(); ok {
									var issue *rowIssue
									if k.lastFailed {
										issue = &rowIssue{
											key:      "kube-cron:" + j.UID,
											label:    locales.Details() + " · " + j.Name,
											severity: issueDanger,
											title:    k.failTitle,
											body:     k.failBody,
										}
									}
									ui.Row().Style(style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
										text, bg, fg := cronStatusTag(j)
										workloadStatus(text, bg, fg)
										a.rowIssueBadge(issue)
									})
								}
							})
							type schedKey struct {
								schedule string
								tz       string
							}
							ui.DynamicOn(func() schedKey {
								j, _, ok := currentCron()
								if !ok {
									return schedKey{}
								}
								return schedKey{schedule: j.Schedule, tz: j.TimeZone}
							}, func(k schedKey) {
								ui.Column().Style(style.MinWidth(0), style.Gap(1)).Children(func() {
									clipped(k.schedule).Style(style.Font(FontMono), style.FontSize(12))
									caption := cronCaption(k.schedule)
									if k.tz != "" {
										caption = strings.TrimPrefix(caption+" · "+k.tz, " · ")
									}
									overviewCaption(caption, pal.TextFaint)
								})
							})
							ui.DynamicOn(func() string {
								j, jobsErr, ok := currentCron()
								if !ok {
									return ""
								}
								if jobsErr != nil {
									return "err:" + jobsErr.Error()
								}
								var b strings.Builder
								for i, r := range j.Runs {
									if i > 0 {
										b.WriteByte('\x00')
									}
									b.WriteString(r.UID)
									b.WriteByte('|')
									b.WriteString(strconv.Itoa(int(r.State)))
									b.WriteByte('|')
									b.WriteString(age(r.Created))
								}
								return b.String()
							}, func(_ string) {
								if j, jobsErr, ok := peekCron(); ok {
									a.cronHistory(j.Runs, jobsErr)
								}
							})
						})
						if !compact {
							type cronActionsKey struct {
								suspended  bool
								hasKubectl bool
								busy       bool
								opRunning  bool
							}
							ui.Row().Style(style.Align(style.Center), style.NoShrink(true)).Children(func() {
								ui.DynamicOn(func() cronActionsKey {
									a.readSnap()
									a.readOps()
									j, _, ok := currentCron()
									if !ok {
										return cronActionsKey{}
									}
									_, hasKubectl := cliCopy(a.cliState(), "kubectl")
									curRef := ui.Untrack(func() ops.KubeResource {
										return a.resourceRef("CronJob", j.Namespace, j.Name, j.UID)
									})
									f := a.cluster.resources[curRef]
									return cronActionsKey{
										suspended:  j.Suspended,
										hasKubectl: hasKubectl,
										busy:       f != nil && f.busy,
										opRunning:  a.op.running(),
									}
								}, func(_ cronActionsKey) {
									if j, _, ok := peekCron(); ok {
										ui.Untrack(func() bool {
											a.cronJobActions(j, actionWidth)
											return true
										})
									}
								})
							})
						}
					})
				})
			}, pk.uid, detail)
		})
		type bulkKey struct {
			idsKey     string
			blocked    bool
			hasKubectl bool
		}
		ui.DynamicOn(func() bulkKey {
			a.readKube()
			a.readOps()
			a.readSnap()
			_, _, _, _, bulkSelected := compute(currentCluster())
			if len(bulkSelected) == 0 {
				return bulkKey{}
			}
			ids := make([]string, len(bulkSelected))
			for i, t := range bulkSelected {
				ids[i] = t.ref.UID
			}
			return bulkKey{
				idsKey:     strings.Join(ids, "\x00"),
				blocked:    s.bulk.busy || a.op.running(),
				hasKubectl: bulkSelected[0].ref.Kubectl != "",
			}
		}, func(k bulkKey) {
			if k.idsKey == "" {
				return
			}
			bulkSelected := ui.Untrack(func() []kubeBulkTarget {
				_, _, _, _, sel := compute(currentCluster())
				return sel
			})
			a.kubeBulkBar(bulkSelected)
		})
	})
}

func (a *App) cronJobDetail(cl *kube.Cluster, selected kube.CronJob) {
	s := &a.cluster
	tabSig := boundSignal(func() int {
		a.readKube()
		return s.tab
	}, func(v int) {
		s.tab = v
		a.NotifyKube()
	})
	current := func() (*kube.Cluster, kube.CronJob) {
		cur := cl
		if s.data != nil && s.data.Batch != nil {
			cur = s.data
		}
		cj := selected
		if cur != nil && cur.Batch != nil {
			if idx := slices.IndexFunc(cur.Batch.CronJobs, func(item kube.CronJob) bool { return item.UID == selected.UID }); idx >= 0 {
				cj = cur.Batch.CronJobs[idx]
			}
		}
		return cur, cj
	}
	ref := a.resourceRef("CronJob", selected.Namespace, selected.Name, selected.UID)
	type frameKey struct {
		tab     int
		hasYAML bool
	}
	ui.DynamicOn(func() frameKey {
		a.readKube()
		f := s.resources[ref]
		hasYAML := f != nil && (f.editor != nil || s.tab == 3)
		tab := clampDetailTab(&s.tab, 3, hasYAML)
		return frameKey{tab: tab, hasYAML: hasYAML}
	}, func(fk frameKey) {
		detailFrame(fk.tab, fk.tab == 3, func() {
			type headerKey struct {
				name       string
				suspended  bool
				active     bool
				lastFailed bool
				subtitle   string
				runsCount  int
				eventsText string
				busy       bool
				opRunning  bool
			}
			ui.DynamicOn(func() headerKey {
				a.readKube()
				a.readOps()
				cur, cj := current()
				events, read := clusterEvents(cur, cj.UID)
				meta := []string{"CronJob", cj.Namespace}
				meta = append(meta, cj.Images...)
				if !cj.Created.IsZero() {
					meta = append(meta, locales.KubeCreatedAgo(age(cj.Created)))
				}
				eventsText := ""
				if read && cur.EventsErr == nil {
					eventsText = strconv.Itoa(len(events))
				}
				f := a.cluster.resources[ref]
				return headerKey{
					name:       cj.Name,
					suspended:  cj.Suspended,
					active:     cj.Active > 0,
					lastFailed: lastCronFailed(cj),
					subtitle:   strings.Join(meta, " · "),
					runsCount:  len(cj.Runs),
					eventsText: eventsText,
					busy:       f != nil && f.busy,
					opRunning:  a.op.running(),
				}
			}, func(hk headerKey) {
				_, cj := current()
				label, bg, fg := cronStatusTag(cj)
				hasActions := ref.Kubectl != "" && a.BuildPlan != nil
				var actions func()
				if hasActions {
					actions = func() {
						busy := hk.busy || hk.opRunning
						toggleLabel := locales.KubeCronPauseAction()
						toggleIcon := "pause"
						if hk.suspended {
							toggleLabel = locales.KubeCronResumeAction()
							toggleIcon = "clock-3"
						}
						kubeIconAction(toggleIcon, toggleLabel+"…").Disabled(busy).
							OnClick(func() {
								a.planCronAction(ref, func(ctx context.Context, r run.Runner, env sysenv.Env, ref ops.KubeResource) (ops.Plan, error) {
									return ops.PlanKubeCronSuspend(ctx, r, env, ref, !hk.suspended)
								})
							})
						kubeIconAction("play", locales.KubeCronRunAction()+"…").Disabled(busy).
							OnClick(func() { a.planCronAction(ref, ops.PlanKubeCronRun) })
						a.resourceActions(ref, 3)
					}
				}
				kubeDetailHeader(kubeDetailHeaderSpec{
					icon:     ownerIcon("CronJob"),
					title:    hk.name,
					badge:    &kubeDetailBadge{label: label, bg: bg, fg: fg},
					subtitle: hk.subtitle,
					onClose: func() {
						s.toggleWorkload(&s.cronJob, cj.UID)
						a.NotifyKube()
					},
					tabs: func() {
						tabs := []segment{
							{locales.KubeTabOverview(), ""},
							{"Jobs", strconv.Itoa(hk.runsCount)},
							{locales.KubeTabEvents(), hk.eventsText},
						}
						if fk.hasYAML {
							tabs = append(tabs, segment{locales.KubeResourceYaml(), ""})
						}
						segments("cronjob-tab", tabSig, tabs)
					},
					actions: actions,
				})
			})
		}, func() {
			if fk.tab == 3 {
				if s.resources[ref] != nil {
					a.resourceEditor(s.resources[ref])
				}
				return
			}
			if fk.tab == 1 {
				type runsKey struct {
					errMsg  string
					runsSig string
				}
				ui.DynamicOn(func() runsKey {
					a.readKube()
					cur, cj := current()
					if cur.Batch != nil && cur.Batch.JobsErr != nil {
						return runsKey{errMsg: a.accessWords(cur.Batch.JobsErr)}
					}
					var b strings.Builder
					for i, r := range cj.Runs {
						if i > 0 {
							b.WriteByte('\x00')
						}
						b.WriteString(r.UID)
						b.WriteByte('|')
						b.WriteString(strconv.Itoa(int(r.State)))
						b.WriteByte('|')
						b.WriteString(strconv.Itoa(r.Completed))
						b.WriteByte('/')
						b.WriteString(strconv.Itoa(r.Want))
						b.WriteByte('|')
						if !r.Created.IsZero() {
							b.WriteString(age(r.Created))
						}
					}
					return runsKey{runsSig: b.String()}
				}, func(k runsKey) {
					if k.errMsg != "" {
						storageReadNote(k.errMsg)
						return
					}
					_, cj := current()
					if len(cj.Runs) == 0 {
						storageReadNote(locales.KubeCronNoRuns())
						return
					}
					for _, run := range cj.Runs {
						a.ownedJobRow(run)
					}
				})
				return
			}
			if fk.tab == 2 {
				type eventsKey struct {
					read     bool
					errStr   string
					count    int
					lastNano int64
					totalCnt int
					narrow   bool
				}
				ui.DynamicOn(func() eventsKey {
					a.readKube()
					cur, cj := current()
					events, read := clusterEvents(cur, cj.UID)
					var errStr string
					if cur.EventsErr != nil {
						errStr = cur.EventsErr.Error()
					}
					var lastNano int64
					var totalCnt int
					for _, e := range events {
						if n := e.Last.UnixNano(); n > lastNano {
							lastNano = n
						}
						totalCnt += max(e.Count, 1)
					}
					return eventsKey{read: read, errStr: errStr, count: len(events), lastNano: lastNano, totalCnt: totalCnt, narrow: narrow()}
				}, func(_ eventsKey) {
					cur, cj := current()
					events, read := clusterEvents(cur, cj.UID)
					workloadEventList(events, read, cur.EventsErr, 0)
				})
				return
			}
			type overviewKey struct {
				status      string
				schedule    string
				tz          string
				concurrency string
				active      int
				lastSched   string
				lastFailed  bool
				failUID     string
				failMsg     string
				relCount    int
				relErrs     int
			}
			ui.DynamicOn(func() overviewKey {
				a.readKube()
				a.readOps()
				cur, cj := current()
				lastSched := ""
				if !cj.LastSchedule.IsZero() {
					lastSched = age(cj.LastSchedule)
				}
				failUID, failMsg := "", ""
				if lastCronFailed(cj) {
					failUID = cj.Runs[0].UID
					failMsg = jobFailure(cj.Runs[0])
				}
				relations := relationshipsFor(cur, cj.Namespace, cj.UID)
				return overviewKey{
					status:      cronStatus(cj),
					schedule:    cj.Schedule,
					tz:          cj.TimeZone,
					concurrency: cj.ConcurrencyPolicy,
					active:      cj.Active,
					lastSched:   lastSched,
					lastFailed:  lastCronFailed(cj),
					failUID:     failUID,
					failMsg:     failMsg,
					relCount:    len(relations.Links),
					relErrs:     len(relations.Errors),
				}
			}, func(_ overviewKey) {
				cur, cj := current()
				if lastCronFailed(cj) {
					failed := cj.Runs[0]
					ui.Column().Style(style.Gap(4), style.Margin(0, 16, 6, 16), style.Padding(10, 14), style.Radius(10), style.Background(pal.DangerSoft)).Children(func() {
						ui.Text(locales.KubeJobFailed()).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(pal.DangerText))
						link := ui.ButtonBase().Key("cron-failed-" + failed.UID).Style(style.AlignSelf(style.Start)).Label(failed.Name).OnClick(func() { a.openJob(failed) })
						link.Children(func() {
							ui.Text(failed.Name+": "+jobFailure(failed)).Style(style.FontSize(12), style.TextColor(style.Palette.Text))
						})
					})
				}
				detailSection(locales.KubeFacts())
				schedule := cj.Schedule
				if caption := cronCaption(cj.Schedule); caption != "" {
					schedule += " · " + caption
				}
				facts := [][2]string{
					{locales.KubeClusterStatus(), cronStatus(cj)},
					{locales.KubeCronSchedule(), schedule},
					{locales.KubeCronTimeZone(), cj.TimeZone},
					{locales.KubeCronConcurrency(), cj.ConcurrencyPolicy},
					{locales.KubeJobActive(), strconv.Itoa(cj.Active)},
				}
				if !cj.LastSchedule.IsZero() {
					facts = append(facts, [2]string{locales.KubeCronLastSchedule(), locales.KubeCreatedAgo(age(cj.LastSchedule))})
				}
				factRows(facts)
				relations := relationshipsFor(cur, cj.Namespace, cj.UID)
				a.resourceRelationships(relations.Links, relations.Errors)
			})
		})
	})
}

func (a *App) ownedJobRow(j kube.Job) {
	label, bg, fg := jobState(j.State)
	row := ui.ButtonBase().Key("owned-job-"+j.UID).Style(style.Gap(10), style.Padding(7, 16), style.Align(style.Center)).Label(j.Name).OnClick(func() { a.openJob(j) })
	row.Style(style.Hover(style.Background(pal.RowHover)))
	row.Children(func() {
		clipped(j.Name).Style(style.Font(FontMono), style.FontSize(12.5), style.Grow(1), style.MinWidth(0))
		ui.Textf("%d/%d", j.Completed, j.Want).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		if !j.Created.IsZero() {
			ui.Text(age(j.Created)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		}
		aiTag(label, bg, fg).Style(style.NoShrink(true))
	})
}

// cronStatus is the CronJob's state in words.
func cronStatus(j kube.CronJob) string {
	switch {
	case j.Suspended:
		return locales.KubeJobSuspended()
	case j.Active > 0:
		return locales.KubeJobRunning()
	}
	return locales.KubeCronScheduled()
}

func (a *App) batchResourceMenu(ref ops.KubeResource) {
	ui.Row().Style(style.Width(28), style.NoShrink(true), style.Justify(style.End)).Children(func() { a.resourceMenu(ref) })
}

func batchIssueOrder(failed bool) int {
	if failed {
		return 0
	}
	return 1
}

func jobFailure(j kube.Job) string {
	if j.State != kube.JobFailed {
		return ""
	}
	if j.Message != "" {
		return j.Message
	}
	if j.Reason != "" {
		return j.Reason
	}
	return locales.KubeJobFailed()
}

func (a *App) cronHistory(runs []kube.Job, err error) {
	ui.Column().Style(style.MinWidth(0), style.Gap(3)).Children(func() {
		if err != nil {
			overviewCaption(a.accessWords(err), pal.WarningText)
			return
		}
		if len(runs) == 0 {
			overviewCaption(locales.KubeCronNoRuns(), pal.TextFaint)
			return
		}
		ui.Row().Style(style.Gap(3)).Children(func() {
			for range 10 - len(runs) {
				ui.Box().Style(style.Width(6), style.Height(14), style.Radius(2), style.Background(pal.Line))
			}
			for _, j := range slices.Backward(runs) {
				label, _, fg := jobState(j.State)
				ui.Box().Key(j.UID).Style(style.Width(6), style.Height(14), style.Radius(2), style.Background(fg)).Tooltip(j.Name + " · " + label + " · " + age(j.Created))
			}
		})
		last := runs[0]
		label, _, fg := jobState(last.State)
		overviewCaption(label+" · "+age(last.Created), fg)
	})
}

// cronCaption describes common schedules. The table always shows the exact
// expression alongside any caption.
func cronCaption(schedule string) string {
	switch schedule {
	case "@hourly":
		return locales.KubeCronHourly()
	case "@daily", "@midnight":
		return locales.KubeCronDaily("00:00")
	case "@weekly":
		return locales.KubeCronWeekly("0", "00:00")
	case "@monthly":
		return locales.KubeCronMonthly()
	case "@yearly", "@annually":
		return locales.KubeCronYearly()
	}
	f := strings.Fields(schedule)
	if len(f) != 5 {
		return ""
	}
	minute, hour := cronNumber(f[0], 59), cronNumber(f[1], 23)
	if f[2] == "*" && f[3] == "*" && f[4] == "*" {
		if f[0] == "*" && f[1] == "*" {
			return locales.KubeCronEveryMinute()
		}
		if n, ok := strings.CutPrefix(f[0], "*/"); ok && f[1] == "*" {
			if step := cronNumber(n, 59); step == 1 {
				return locales.KubeCronEveryMinute()
			} else if step > 1 {
				if 60%step == 0 {
					return locales.KubeCronMinutes(step)
				}
				return locales.KubeCronMinutesOfHour(step)
			}
		}
		if minute >= 0 && f[1] == "*" {
			if minute == 0 {
				return locales.KubeCronHourly()
			}
			return locales.KubeCronHourlyAt(fmt.Sprintf("%02d", minute))
		}
		if n, ok := strings.CutPrefix(f[1], "*/"); ok && minute >= 0 {
			if step := cronNumber(n, 23); step == 1 {
				if minute == 0 {
					return locales.KubeCronHourly()
				}
				return locales.KubeCronHourlyAt(fmt.Sprintf("%02d", minute))
			} else if step > 1 {
				if minute == 0 {
					return locales.KubeCronHours(step)
				}
				return locales.KubeCronHoursAt(step, fmt.Sprintf("%02d", minute))
			}
		}
		if minute >= 0 && strings.Contains(f[1], ",") {
			if times, ok := cronHourList(f[1], minute); ok {
				return locales.KubeCronDaily(times)
			}
		}
	}
	if minute < 0 || hour < 0 {
		return ""
	}
	at := fmt.Sprintf("%02d:%02d", hour, minute)
	if f[2] == "*" && f[3] == "*" {
		if f[4] == "*" {
			return locales.KubeCronDaily(at)
		}
		if dow := strings.ToUpper(f[4]); dow == "1-5" || dow == "MON-FRI" {
			return locales.KubeCronWeekdays(at)
		}
		if day := cronWeekday(f[4]); day >= 0 {
			return locales.KubeCronWeekly(strconv.Itoa(day), at)
		}
		return ""
	}
	if f[4] != "*" {
		return ""
	}
	dom := cronNumber(f[2], 31)
	if dom < 1 {
		return ""
	}
	if f[3] == "*" {
		return locales.KubeCronMonthlyOn(dom, at)
	}
	if month := cronMonth(f[3]); month >= 1 {
		return locales.KubeCronYearlyOn(strconv.Itoa(month), dom, at)
	}
	return ""
}

func cronHourList(field string, minute int) (string, bool) {
	parts := strings.Split(field, ",")
	if len(parts) < 2 || len(parts) > 6 {
		return "", false
	}
	times := make([]string, 0, len(parts))
	for _, p := range parts {
		h := cronNumber(p, 23)
		if h < 0 {
			return "", false
		}
		times = append(times, fmt.Sprintf("%02d:%02d", h, minute))
	}
	return strings.Join(times, ", "), true
}

func cronWeekday(field string) int {
	if day := cronNumber(field, 7); day >= 0 {
		if day == 7 {
			return 0
		}
		return day
	}
	return slices.Index([]string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}, strings.ToUpper(field))
}

func cronMonth(field string) int {
	if m := cronNumber(field, 12); m >= 1 {
		return m
	}
	if i := slices.Index([]string{"JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"}, strings.ToUpper(field)); i >= 0 {
		return i + 1
	}
	return -1
}

func cronNumber(s string, maxValue int) int {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > maxValue {
		return -1
	}
	return n
}
