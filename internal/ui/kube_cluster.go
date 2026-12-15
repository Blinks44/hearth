package ui

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// kubeClusterPage is a context's cluster: its pods and Deployments, read
// while the page shows.
const kubeClusterPage = kubePage + "/cluster"

// kubeClusterPath is the cluster page of the context name.
func kubeClusterPath(name string) string {
	return kubeClusterPage + "?context=" + url.QueryEscape(name)
}

// The kinds of resources the cluster page lists, in its chips' order.
const (
	kindPods = iota
	kindDeployments
	kindOverview
	kindJobs
	kindCronJobs
	kindServices
	kindHelm
	kindSecrets
	kindStatefulSets
	kindDaemonSets
	kindReplicaSets
	kindIngresses
	kindEndpoints
	kindNetworkPolicies
	kindConfigMaps
	kindPVCs
	kindPVs
	kindStorageClasses
	kindNodes
	kindPolicies
	kindNamespaces
	kindServiceAccounts
	kindAccess
	kindEvents
	kindCustom
)

// kubeClusterState is the cluster page's: what it reads and what it read.
type kubeClusterState struct {
	// namespaces are those chosen by context; a context without an entry
	// reads its own namespace, an empty entry all of them.
	namespaces map[string][]string
	kind       int
	entry      clusterEntry
	// target is what the data was read from; running is what the watch
	// reads, with refresh, and stop ends it.
	target, running string
	refresh         int
	watch           int
	stop            func()
	data            *kube.Cluster
	batchData       bool
	// cache is the last read of each kind's view of the target, by what
	// it reads: going back to a kind shows it at once while it is read
	// again.
	cache    map[string]kube.Cluster
	dataView string
	err      error
	// failedAt is when the last read failed, after data was read.
	failedAt time.Time
	// reading is true from a read the user is waiting for, the first of a
	// watch, to its answer: the reads that follow every few seconds are
	// quiet.
	reading bool
	// metricsNoticeDismissed holds the metrics notice message the user
	// closed for the current target; it clears once metrics succeed or the
	// target changes.
	metricsNoticeDismissed string
	metricsHistory         kube.MetricsHistory
	metricsWindow          int
	metricsHoverCPU        int
	metricsHoverMem        int
	metricsHoverInit       bool
	events                 eventsViewState
	kv                     kvEditorState

	contextOpen, namespaceOpen bool
	contextQuery               string
	kindsOpen                  bool
	kindQuery                  string
	kindSelected               int
	kindScroll                 bool
	kindShowAll                bool
	kindShowEmpty              bool
	jobFilter, cronJobFilter   int
	job, cronJob               string
	serviceFilter              int
	service                    string
	helmFilter                 int
	helmDetail                 *helmDetails
	secret                     secretView
	forward                    *forwardForm
	forwardRev                 *ui.Signal[uint64]
	shell                      *shellForm
	term                       terminalDrawerState
	logDrawer                  logDrawerState
	other                      otherResourceView
	custom                     customResourceView
	resourceLink               resourceLink
	claimFilter, nodeFilter    int
	namespaceFilter            int
	namespaceCreate            *namespaceCreateForm
	cleanup                    *kubeCleanupForm
	access                     accessView
	policyTab                  int
	resources                  map[ops.KubeResource]*kubeResourceForm
	resourceDialog             *kubeResourceForm
	scale                      *scaleForm
	bulk                       resourceSelection
	// nsNames are the context's namespaces, listed as the namespace
	// popover opened; nsErr says why they could not be.
	nsRequest *kubeNamespaceRequest
	nsLoading bool
	nsNames   []string
	nsErr     error
	nsTyped   string

	// podFilter and deploymentFilter are the lists' tabs; query filters
	// both.
	podFilter, deploymentFilter int
	query                       string
	// queryField is the search's own: the Kubernetes page's filter,
	// bound to App.filterField, is built beside it while the page slides
	// in.
	queryField ui.Element
	// toggled are the owner groups shown otherwise than by default:
	// open, as groups show closed.
	toggled map[string]bool
	// sorts are the tables' orders, by kind.
	sorts map[int]*tableSort
	// envShown are the pods' variables that look like secrets shown, by
	// pod UID, container and name.
	envShown map[string]bool
	// pod and deployment are the UIDs of those whose details show beside
	// the list, tab the details' tab.
	pod, deployment string
	revealWorkload  string
	tab             int
	// logs is the log shown in place of the list, nil for none;
	// logRunning is what its kubectl logs reads, and logStop ends it.
	logs       *logView
	logRunning string
	logStop    func()
	notify     func()
}

func (s *kubeClusterState) fireNotify() {
	if s.notify != nil {
		s.notify()
	}
}

// clusterEntry records access for the last context opened this session.
type clusterEntry struct {
	context  inventory.KubeContext
	kubectl  string
	verified bool
}

func (a *App) kubeEntryPath() string {
	entry := a.cluster.entry
	current := a.kubeContext(entry.context.Name)
	kubectl, _ := cliCopy(a.cliState(), "kubectl")
	if a.WatchCluster == nil || !entry.verified || current == nil || *current != entry.context || kubectl.Path != entry.kubectl {
		return kubePage
	}
	return kubeClusterPath(entry.context.Name)
}

// clusterNamespaces are the namespaces the page reads in the context:
// none means all of them.
func (a *App) clusterNamespaces(name string) []string {
	if ns, ok := a.cluster.namespaces[name]; ok {
		return ns
	}
	if k := a.kubeContext(name); k != nil {
		return []string{namespaceOf(*k)}
	}
	return []string{"default"}
}

// kubeContext is the context of that name kubectl uses, nil when no file
// defines it.
func (a *App) kubeContext(name string) *inventory.KubeContext {
	cli := a.cliState()
	for i, k := range cli.KubeContexts {
		if k.Name == name && !k.Shadowed {
			return &cli.KubeContexts[i]
		}
	}
	return nil
}

// syncCluster keeps the watch of the cluster page's target running while
// the page shows, and stops it once it does not: the router tells no page
// that it left. It starts and stops only as the target changes, so a view
// built again does nothing. The events of the object whose details show
// are read with the rest; choosing another keeps what was read.
func (a *App) syncCluster() {
	s := &a.cluster
	if request := s.nsRequest; request != nil && (!s.namespaceOpen ||
		a.router.Path() != kubeClusterPage || a.router.Query("context") != request.context) {
		s.namespaceOpen = false
		s.stopNamespaceList()
	}
	var t kube.Target
	target := ""
	if a.router.Path() == kubeClusterPage && a.WatchCluster != nil {
		name := a.router.Query("context")
		if s.custom.context != name {
			s.custom.reset(name)
		}
		if name != "" {
			in, _ := cliCopy(a.cliState(), "kubectl")
			if ctx := a.kubeContext(name); ctx == nil {
				s.entry = clusterEntry{}
			} else if s.entry.context != *ctx || s.entry.kubectl != in.Path {
				check := a.kubeChecks[name]
				verified := check.context == *ctx && check.kubectl == in.Path && !check.running && check.res.State == detect.KubeReachable
				s.entry = clusterEntry{context: *ctx, kubectl: in.Path, verified: verified}
			}
			t = kube.Target{Kubectl: in.Path, Context: name, Namespaces: a.clusterNamespaces(name)}
			t.Overview = s.kind == kindOverview
			t.Metrics = s.kind == kindPods || t.Overview || s.kind == kindNodes
			t.Batch = t.Overview || isBatchKind(a.cluster.kind)
			t.Secrets = s.kind == kindSecrets
			t.Services = s.kind == kindServices
			t.EventsList = s.kind == kindEvents
			t.Resource = otherResourceKind(s.kind)
			t.Policies = s.kind == kindPolicies
			if s.kind == kindAccess {
				t.AccessNamespace = a.accessNamespace(name)
			}
			t.DeploymentAutoscalers = s.kind == kindDeployments
			if s.kind == kindCustom {
				t.CustomKind = s.custom.name
			}
			target = fmt.Sprintf("%q", []string{t.Kubectl, t.Context, strings.Join(t.Namespaces, ","),
				s.entry.context.File, s.entry.context.Cluster, s.entry.context.Namespace, s.entry.context.Auth})
			if s.kind == kindHelm {
				if helm, found := cliCopy(a.cliState(), "helm"); found {
					t.Helm, t.HelmVersion = helm.Path, helm.Version
				}
			}
		}
	}
	if target != s.target || s.kind != s.bulk.kind {
		s.bulk.clear()
		s.bulk.kind = s.kind
		s.shell = nil
		s.service = ""
		s.clearHelmDetails()
		s.other.reset()
		s.access.resetSelection()
		s.namespaceCreate = nil
		if s.resourceLink.kind != s.kind {
			s.resourceLink = resourceLink{}
		}
	}
	running := ""
	if !a.WindowHidden && target != "" && (s.kind != kindCustom || t.CustomKind != "") && (s.kind != kindHelm || t.Helm != "") {
		if target == s.target {
			t.Events, t.Tail = a.detailRef(), a.detailTail()
		}
		running = fmt.Sprintf("%s#%d#%s#%s#%+v", target, s.refresh, viewKey(t), t.Events.UID, t.Tail)
	}
	ownerLog := s.logs
	if running != "" && target == s.target && ownerLog != nil && ownerLog.owner.UID != "" {
		t.LogOwner = ownerLog.owner
		running += fmt.Sprintf("#logs:%p", ownerLog)
	}
	if running == s.running {
		return
	}
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
	s.running = running
	s.watch++
	if target != s.target {
		// Another cluster or namespace: what was read is not its.
		s.clearHelmDetails()
		s.target, s.data, s.err, s.failedAt = target, nil, nil, time.Time{}
		s.metricsNoticeDismissed = ""
		s.logs, s.forward, s.revealWorkload = nil, nil, ""
		s.job, s.cronJob = "", ""
		s.resourceLink = resourceLink{}
		s.cache = nil
	}
	view := target + viewKey(t)
	if cached, ok := s.cache[view]; ok && running != "" && t.LogOwner.UID == "" && (s.data == nil || s.dataView != view) {
		s.data, s.dataView, s.err, s.failedAt = &cached, view, nil, time.Time{}
		s.batchData = t.Batch && !t.Overview
	}
	if running == "" {
		s.reading = false
		return
	}
	watch, refresh := s.watch, s.refresh
	entry, kind := s.entry, s.kind
	s.reading = true
	s.stop = a.WatchCluster(t, func(cl kube.Cluster, err error) {
		if s.watch != watch {
			return
		}
		s.reading = false
		if t.LogOwner.UID != "" {
			ownerLog.podsErr, ownerLog.podsRead = err, true
			if err == nil {
				ownerLog.pods = cl.Pods
			}
			a.NotifyKube()
			return
		}
		check := a.kubeChecks[t.Context]
		checking := check.running && check.context == entry.context && check.kubectl == entry.kubectl
		if kind == s.kind && entry.kubectl == s.entry.kubectl && entry.context == s.entry.context && !checking {
			s.entry.verified = err == nil && kubeViewRead(kind, cl)
		}
		if err != nil {
			s.err, s.failedAt = err, time.Now()
			if kerr, ok := errors.AsType[*kube.Error](err); t.CustomKind != "" && ok && kerr.Access.State == detect.KubeForbidden {
				s.data = nil
				delete(s.cache, view)
				s.other.reset()
			}
			a.NotifyKube()
			return
		}
		s.bulk.retain(cl)
		s.metricsHistory.Record(t.Context, cl)
		s.data, s.err, s.failedAt = &cl, nil, time.Time{}
		if s.cache == nil {
			s.cache = map[string]kube.Cluster{}
		}
		s.cache[view], s.dataView = cl, view
		if t.Helm != "" {
			a.syncHelmRelease(cl.HelmReleases)
		}
		if cl.Resources != nil && cl.Resources.Kind == kube.PersistentVolumeClaims &&
			(cl.Resources.Claims == nil || cl.Resources.Claims.ConsumersErr != nil) && s.claimFilter == 2 {
			s.claimFilter = 0
		}
		if s.refresh == refresh {
			s.followResourceLink(cl)
		}
		if s.other.uid != "" && s.otherResource() == nil {
			s.other.reset()
		}
		s.batchData = t.Batch && !t.Overview
		a.NotifyKube()
	})
}

// Some views return independent replies and keep their errors in the snapshot.
func kubeViewRead(kind int, cl kube.Cluster) bool {
	switch kind {
	case kindJobs:
		return cl.Batch != nil && cl.Batch.JobsErr == nil
	case kindCronJobs:
		return cl.Batch != nil && cl.Batch.CronJobsErr == nil
	case kindAccess:
		return cl.Access != nil && (cl.Access.IdentityErr == nil || cl.Access.RulesErr == nil ||
			slices.ContainsFunc(cl.Access.Resources, func(list kube.ResourceList) bool { return list.Err == nil }))
	case kindPolicies:
		return slices.ContainsFunc(cl.Policies, func(list kube.ResourceList) bool { return list.Err == nil })
	default:
		return true
	}
}

// viewKey names what a target reads besides its cluster and namespaces:
// the kind's view, whose reads the cache keeps apart.
func viewKey(t kube.Target) string {
	return fmt.Sprintf("#%t#%t#%t#%t#%t#%t#%t#%t#%s#%q#%q#%q#%q", t.Overview, t.Batch, t.Services, t.Secrets, t.Metrics, t.Policies,
		t.DeploymentAutoscalers, t.EventsList, t.Resource, t.CustomKind, t.AccessNamespace, t.Helm, t.HelmVersion)
}

// detailRef is the object whose details show, zero for none.
func (a *App) detailRef() kube.Ref {
	s := &a.cluster
	if s.data == nil {
		return kube.Ref{}
	}
	if item := s.otherResource(); item != nil {
		return kube.Ref{Namespace: item.Namespace, UID: item.UID}
	}
	if s.kind == kindJobs && s.data.Batch != nil {
		for _, j := range s.data.Batch.Jobs {
			if j.UID == s.job {
				return kube.Ref{Namespace: j.Namespace, UID: j.UID}
			}
		}
		return kube.Ref{}
	}
	if s.kind == kindCronJobs && s.data.Batch != nil {
		for _, cj := range s.data.Batch.CronJobs {
			if cj.UID == s.cronJob {
				return kube.Ref{Namespace: cj.Namespace, UID: cj.UID}
			}
		}
		return kube.Ref{}
	}
	if s.kind == kindServices {
		for _, service := range s.data.Services {
			if service.UID == s.service {
				return kube.Ref{Namespace: service.Namespace, UID: service.UID}
			}
		}
	}
	if s.kind == kindDeployments {
		for _, d := range s.data.Deployments {
			if d.UID == s.deployment {
				return kube.Ref{Namespace: d.Namespace, UID: d.UID}
			}
		}
		return kube.Ref{}
	}
	if s.kind == kindPods {
		for _, p := range s.data.Pods {
			if p.UID == s.pod {
				return kube.Ref{Namespace: p.Namespace, UID: p.UID}
			}
		}
	}
	return kube.Ref{}
}

// detailTail is the container of the pod whose details show that keeps
// failing, whose failed run's last line they tell; zero for none.
func (a *App) detailTail() kube.Tail {
	s := &a.cluster
	if s.data == nil || s.kind != kindPods || s.logs != nil {
		return kube.Tail{}
	}
	for _, p := range s.data.Pods {
		if p.UID != s.pod {
			continue
		}
		if story, ok := storyOf(p, nil, time.Now()); ok && story.crashed != "" {
			return kube.Tail{Namespace: p.Namespace, Pod: p.Name, Container: story.crashed, Previous: !story.ended}
		}
	}
	return kube.Tail{}
}

// StopCluster ends the cluster page's reads, as the window closes.
func (a *App) StopCluster() {
	a.cluster.clearHelmDetails()
	a.cluster.cache = nil
	a.cluster.namespaceOpen = false
	a.cluster.stopNamespaceList()
	if a.cluster.stop != nil {
		a.cluster.stop()
		a.cluster.stop, a.cluster.running, a.cluster.reading = nil, "", false
		a.cluster.watch++
	}
	a.stopLogs()
	a.cluster.term.closeAll()
	a.cluster.shell = nil
	a.cluster.other.reset()
	a.cluster.custom.reset("")
	a.cluster.secret.reset()
	a.cluster.kv.reset()
	a.cluster.cleanup.close()
	a.ClearSecretClipboard()
}

// openCluster shows the cluster of the context name.
func (a *App) openCluster(name string) {
	a.cluster.contextOpen, a.cluster.kindsOpen = false, false
	a.NotifyKube()
	a.router.Push(kubeClusterPath(name))
}

// setNamespaces chooses the namespaces the page reads in the context.
func (a *App) setNamespaces(name string, ns []string) {
	if a.cluster.namespaces == nil {
		a.cluster.namespaces = map[string][]string{}
	}
	a.cluster.namespaces[name] = ns
	a.NotifyKube()
}

type kubeNamespaceRequest struct {
	context string
	stop    func()
}

func (s *kubeClusterState) stopNamespaceList() {
	if request := s.nsRequest; request != nil {
		s.nsRequest = nil
		if request.stop != nil {
			request.stop()
		}
	}
	s.nsLoading, s.nsNames, s.nsErr = false, nil, nil
}

// listNamespaces asks the context's cluster for its namespaces, for the
// namespace popover.
func (a *App) listNamespaces(name string) {
	s := &a.cluster
	in, _ := cliCopy(a.cliState(), "kubectl")
	if a.ListNamespaces == nil {
		return
	}
	s.stopNamespaceList()
	request := &kubeNamespaceRequest{context: name}
	s.nsRequest, s.nsLoading = request, true
	request.stop = a.ListNamespaces(kube.Target{Kubectl: in.Path, Context: name}, func(names []string, err error) {
		if s.nsRequest != request || !s.namespaceOpen || a.router.Path() != kubeClusterPage || a.router.Query("context") != name {
			return
		}
		s.nsLoading, s.nsNames, s.nsErr = false, names, err
		a.NotifyKube()
	})
}

func isSplitClusterKind(kind int) bool {
	return kind == kindPods || kind == kindDeployments || isBatchKind(kind) ||
		kind == kindServices || kind == kindHelm || kind == kindSecrets ||
		otherResourceKind(kind) != "" || kind == kindCustom || kind == kindPolicies ||
		kind == kindAccess || kind == kindEvents
}

type clusterContentMode struct {
	state      int
	kind       int
	customName string
	errText    string
}

func (a *App) kubeClusterView(name string) {
	s := &a.cluster
	s.notify = a.NotifyKube
	s.bulk.onChange = a.NotifyKube
	bodyContent := func(split bool) {
		body := ui.Column().Style(
			style.Gap(14),
			style.Dynamic(func() style.Attr {
				a.readKube()
				bottom := float32(24)
				if len(s.bulk.selected) > 0 {
					bottom = 54
				}
				return style.Padding(20, 28, bottom, 28)
			}),
		)
		if split {
			body.Style(style.Grow(1), style.MinHeight(0))
		}
		body.Children(func() {
			a.kindChips()
			a.forwardList(name)
			ui.Show(func() bool {
				a.readSnap()
				_, hasKubectl := cliCopy(a.cliState(), "kubectl")
				return a.Snapshot != nil && !hasKubectl
			}, func() {
				ui.Row().Key("kube-no-kubectl-notice").Style(style.Gap(10), style.Padding(8, 12), style.Radius(9), style.Background(pal.InfoSoft), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					ui.Icon(Icon("info")).Style(style.Width(15), style.Height(15), style.NoShrink(true), style.TextColor(pal.InfoText))
					ui.Text(locales.KubeReadOnlyNoKubectl()).Style(style.FontSize(12), style.TextColor(pal.InfoText), style.Grow(1), style.MinWidth(0))
					a.installToolButton("kubectl")
				})
			})
			ui.DynamicOn(func() clusterContentMode {
				a.readKube()
				a.readSnap()
				_, hasHelm := cliCopy(a.cliState(), "helm")
				resourceKind := otherResourceKind(s.kind)
				waiting := s.data == nil || (s.kind == kindSecrets) != (s.data.Secrets != nil) || (s.kind == kindServices) != (s.data.Services != nil) || (s.kind == kindHelm) != (s.data.HelmReleases != nil) || s.kind == kindOverview && s.data.Overview == nil || !isBatchKind(s.kind) && s.batchData || isBatchKind(s.kind) && s.data.Batch == nil
				if s.data != nil && (s.kind == kindEvents || s.data.EventsList != nil) {
					waiting = s.kind != kindEvents || s.data.EventsList == nil
				} else if s.data != nil && (s.kind == kindAccess || s.data.Access != nil) {
					waiting = s.kind != kindAccess || s.data.Access == nil
				} else if s.kind == kindCustom && s.custom.name != "" {
					waiting = s.custom.list(s.data) == nil
				} else if s.data != nil && (s.kind == kindPolicies || s.data.Policies != nil) {
					waiting = s.kind != kindPolicies || s.data.Policies == nil
				} else if s.data != nil && (resourceKind != "" || s.data.Resources != nil) {
					waiting = s.data.Resources == nil || s.data.Resources.Kind != resourceKind
				}
				switch {
				case a.Snapshot == nil:
					return clusterContentMode{state: 0}
				case s.kind == kindHelm && (!hasHelm || errors.Is(s.err, fs.ErrNotExist)):
					return clusterContentMode{state: 1}
				case s.kind == kindCustom && s.custom.name == "":
					return clusterContentMode{state: 2}
				case waiting && s.err != nil:
					return clusterContentMode{state: 3, kind: s.kind, errText: s.err.Error()}
				case waiting:
					return clusterContentMode{state: 4, kind: s.kind}
				default:
					return clusterContentMode{state: 5, kind: s.kind, customName: s.custom.name}
				}
			}, func(mode clusterContentMode) {
				switch mode.state {
				case 0:
					toolNote(locales.CleanupWaiting())
				case 1:
					infoBanner(locales.KubeHelmMissing(), func() {
						a.installPrimary("helm")
					})
				case 2:
					a.customDefinitionsView()
				case 3:
					a.clusterError(name, s.err)
				case 4:
					tableSkeleton(locales.KubeClusterReading(name))
				default:
					ui.Show(func() bool { a.readKube(); return s.err != nil }, func() {
						ui.Dynamic(func() {
							a.readKube()
							if s.err != nil {
								warningRow(locales.KubeClusterStale(s.err.Error()))
							}
						})
					})
					helm, _ := cliCopy(a.cliState(), "helm")
					switch mode.kind {
					case kindOverview:
						a.clusterOverview(s.data)
					case kindEvents:
						a.eventsView(s.data.EventsList)
					case kindDeployments:
						a.deploymentsView(s.data)
					case kindPods:
						a.podsView(s.data)
					case kindJobs:
						a.jobsView(s.data)
					case kindCronJobs:
						a.cronJobsView(s.data)
					case kindServices:
						a.servicesView(s.data)
					case kindSecrets:
						a.secretsView(s.data.Secrets)
					case kindAccess:
						a.clusterAccessView(name, s.data.Access)
					case kindPolicies:
						view := *s.data
						view.Resources = s.activeResourceList(s.data)
						a.otherResourcesView(&view)
					case kindCustom:
						a.customResourcesView(s.data)
					case kindHelm:
						a.helmView(s.data.HelmReleases, helm.Version)
					default:
						a.otherResourcesView(s.data)
					}
					ui.Show(func() bool {
						a.readKube()
						return s.resourceLink.missing && s.resourceLink.kind == s.kind
					}, func() {
						ui.Dynamic(func() {
							a.readKube()
							toolNote(locales.KubeStorageTargetMissing(s.resourceLink.name))
						})
					})
				}
			})
		})
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.clusterHeader(name)
		a.resourceEditorDialog()
		a.namespaceCreate()
		a.kubeCleanupDialog()
		a.kubeApplyView()
		ui.Show(func() bool {
			a.readKube()
			return isSplitClusterKind(s.kind)
		}, func() {
			ui.Column().Key("cluster-workloads").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
				bodyContent(true)
			})
		}, func() {
			ui.ScrollView().Key("cluster-resources").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
				bodyContent(false)
			})
		})
		a.kubeLogsDrawer()
		a.clusterTerminalDrawer()
	})
}

// sortOf is the order of the kind's table.
func (s *kubeClusterState) sortOf(kind int) *tableSort {
	if s.sorts == nil {
		s.sorts = map[int]*tableSort{}
	}
	if s.sorts[kind] == nil {
		s.sorts[kind] = &tableSort{}
	}
	return s.sorts[kind]
}

// tableSkeleton stands for a table being read for the first time: its
// header and rows of bars under a line saying what is read; it fades as
// the table comes.
func tableSkeleton(reading string) {
	bar := func(w float32) {
		ui.Box().Style(style.Width(w), style.Height(8), style.Radius(4), style.Background(pal.Muted))
	}
	ui.Column().Key("table-skeleton").Style(skeletonExit, style.Gap(10)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Spinner().Style(style.Width(14), style.Height(14))
			ui.Text(reading).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
		})
		ui.Column().Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
			ui.Row().Style(style.Gap(40), style.Padding(12, 16), style.Background(style.Palette.Background), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				for _, w := range []float32{60, 50, 40, 50} {
					bar(w)
				}
			})
			for i, w := range []float32{220, 180, 260, 150, 200, 240} {
				ui.Row().Style(style.Gap(10), style.Padding(14, 16), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
					ui.Box().Style(style.Width(14), style.Height(14), style.Radius(4), style.Background(pal.Muted))
					ui.Box().Style(style.Width(w), style.Height(10), style.Radius(5), style.Background(pal.Muted))
					ui.Box().Style(style.Grow(1))
					ui.Box().Style(style.Width(float32(60+i%3*14)), style.Height(14), style.Radius(7), style.Background(pal.Muted))
					ui.Box().Style(style.Width(120), style.Height(1))
				})
			}
		})
	})
}

// toggleWorkload keeps the clicked row in view when the list changes width.
func (s *kubeClusterState) toggleWorkload(selection *string, uid string) {
	s.revealWorkload = uid
	s.shell = nil
	if *selection == uid {
		*selection = ""
		return
	}
	*selection, s.tab = uid, 0
}

func (s *kubeClusterState) revealWorkloadRow(row ui.Element, uid string) {
	if s.revealWorkload == uid {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{})
		s.revealWorkload = ""
	}
}

// workloadPanes keeps the list's scroll position as the details open and
// gives each selected resource its own details viewport inside paired 12px islands.
func workloadPanes(header, list func(), uid string, detail func()) {
	workloadPanesWithFooter(header, list, nil, uid, detail)
}

// workloadPanesWithFooter renders workloadPanes with an optional pinned footer
// anchored to the bottom edge of the left island below the scrollable list.
func workloadPanesWithFooter(header, list, footer func(), uid string, detail func()) {
	workloadPanesReactive(header, list, footer, func() string { return uid }, func(string) {
		if detail != nil {
			detail()
		}
	})
}

// workloadPanesReactive keeps the left ScrollView mounted while the selected
// resource uid changes, so opening or switching details preserves list scroll.
func workloadPanesReactive(header, list, footer func(), uidFn func() string, detail func(uid string)) {
	ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Gap(14), style.Align(style.Stretch)).Children(func() {
		left := ui.Column().Style(
			style.MinWidth(0),
			style.MinHeight(0),
			style.Radius(12),
			style.Overflow(style.Clip),
			style.Background(style.Palette.Background),
			style.BorderWidth(1),
			style.BorderColor(pal.Divider),
			style.Dynamic(func() style.Attr {
				if uidFn() == "" {
					return style.Grow(1)
				}
				if narrow() {
					return style.Of(style.Width(300), style.NoShrink(true))
				}
				return style.Of(style.Width(390), style.NoShrink(true))
			}),
		)
		left.Children(func() {
			ui.Column().Style(style.NoShrink(true)).Children(header)
			ui.ScrollView().Key("workload-list").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
				ui.Column().Children(list)
			})
			if footer != nil {
				ui.Column().Style(style.NoShrink(true), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(footer)
			}
		})
		ui.DynamicOn(uidFn, func(uid string) {
			if uid != "" && detail != nil {
				ui.Column().Key("workload-detail-"+uid).Style(drawerEnter, style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() {
					detail(uid)
				})
			}
		})
	})
}

// clusterHeader is the page's path: context, namespaces and kind, each a
// select; and how fresh the data is, with a button reading it again.
func (a *App) clusterHeader(name string) {
	c := ui.Current()
	s := &a.cluster

	contextOpen := boundSignal(
		func() bool { a.readKube(); return s.contextOpen },
		func(v bool) { s.contextOpen = v; a.NotifyKube() },
	)
	namespaceOpen := boundSignal(
		func() bool { a.readKube(); return s.namespaceOpen },
		func(v bool) { s.namespaceOpen = v; a.NotifyKube() },
	)

	nsLabel := func() string {
		a.readKube()
		ns := a.clusterNamespaces(name)
		if s.kind == kindAccess {
			ns = []string{a.accessNamespace(name)}
		}
		if len(ns) == 0 {
			return locales.KubeClusterAllNamespaces()
		}
		return strings.Join(ns, ", ")
	}

	ui.Row().Style(
		style.Height(56),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Gap(6),
		style.Dynamic(func() style.Attr {
			right := float32(28)
			if bar := c.TitleBar().Get(); bar.Right > 0 {
				right = bar.Right + 12
			}
			return style.Padding(0, right, 0, 20)
		}),
	).DragWindow().Children(func() {
		a.historyNav()
		breadcrumbRoot("kube-root", "brand/kubernetes", "Kubernetes", locales.BackToKubernetes(), func() { a.router.Push(kubePage) })
		pathSlash()
		ctxIcon := "brand/kubernetes"
		if k := a.kubeContext(name); k != nil {
			ctxIcon = kubeContextIcon(*k)
		}
		anchor := pathButton("cluster-context", ctxIcon, name, 0)
		anchor.OnClick(func() {
			s.contextOpen = !s.contextOpen
			a.NotifyKube()
		})
		styledPopover(anchor, contextOpen, func() { a.contextPopover(name) })
		pathSlash()
		nsAnchor := ui.ButtonBase().Key("cluster-namespace").
			Style(style.Height(controlHeight), style.Padding(0, 8), style.Radius(8), style.Align(style.Center), style.Gap(7), style.Hover(style.Background(pal.Muted))).
			Label(nsLabel).
			OnClick(func() {
				s.namespaceOpen = !s.namespaceOpen
				if s.namespaceOpen {
					a.listNamespaces(name)
				}
				a.NotifyKube()
			}).
			Children(func() {
				iconOrLogo("lucide/folder-tree", 16, style.Palette.TextMuted)
				ui.Text(nsLabel).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true), style.MaxWidth(260))
				ui.Icon(Icon("chevron-down")).Style(style.Width(12), style.Height(12), style.TextColor(pal.TextFaint))
			})
		styledPopover(nsAnchor, namespaceOpen, func() { a.namespacePopover(name) })
		ui.Box().Style(style.Grow(1), style.Height(1))
		a.freshness()
		ui.Show(func() bool {
			a.readKube()
			a.readSnap()
			ns := a.clusterNamespaces(name)
			if s.kind == kindAccess {
				ns = []string{a.accessNamespace(name)}
			}
			_, ok := cliCopy(a.cliState(), "kubectl")
			return ok && len(ns) == 1 && a.BuildPlan != nil
		}, func() {
			if a.SearchKubeCleanup != nil {
				ui.Button("").Key("cluster-cleanup").Label(locales.KubeCleanupOpen()).Tooltip(locales.KubeCleanupOpen()).
					Group().
					Style(style.Width(controlHeight), style.Height(controlHeight), style.NoShrink(true), style.Padding(0)).
					OnClick(func() {
						ns := a.clusterNamespaces(name)
						if s.kind == kindAccess {
							ns = []string{a.accessNamespace(name)}
						}
						if len(ns) == 1 {
							a.openKubeCleanup(name, ns[0])
						}
					}).
					Children(func() {
						ui.Icon(Icon("brush-cleaning")).Style(
							style.Width(14), style.Height(14),
							style.TextColor(style.Palette.TextMuted),
							style.GroupHover(style.TextColor(style.Palette.Text)),
						)
					})
			}
			if a.PickManifest != nil {
				ui.Button("").Key("cluster-apply").Label(locales.KubeApplyOpen()).Tooltip(locales.KubeApplyOpen()).
					Group().
					Style(style.Width(controlHeight), style.Height(controlHeight), style.NoShrink(true), style.Padding(0)).
					OnClick(func() {
						cli, ok := cliCopy(a.cliState(), "kubectl")
						ns := a.clusterNamespaces(name)
						if s.kind == kindAccess {
							ns = []string{a.accessNamespace(name)}
						}
						if ok && len(ns) == 1 {
							a.openProjectApply(projects.Project{}, cli.Path, name, ns[0])
						}
					}).
					Children(func() {
						ui.Icon(Icon("file-text")).Style(
							style.Width(14), style.Height(14),
							style.TextColor(style.Palette.TextMuted),
							style.GroupHover(style.TextColor(style.Palette.Text)),
						)
					})
			}
		})
		headerRefreshButton(locales.KubeClusterRefresh(), locales.KubeClusterRefresh(), func() bool { a.readKube(); return s.reading }, false, func() {
			s.refresh++
			s.custom.catalog.invalidatePresence()
			if s.kind == kindCustom {
				a.loadCustomDefinitions(name)
			}
			a.NotifyKube()
		})
	})
}

// pathButton is a select of the header's path: an icon, the value and a
// chevron.
func pathButton(key, icon, value string, width float32) ui.Element {
	b := ui.ButtonBase().Key(key).Style(
		style.Height(controlHeight),
		style.Padding(0, 8),
		style.Radius(8),
		style.Align(style.Center),
		style.Gap(7),
		style.Hover(style.Background(pal.Muted)),
	).Label(value)
	if width > 0 {
		b.Style(style.MinWidth(0), style.Shrink(1))
	}
	return b.Children(func() {
		iconOrLogo(icon, 16, style.Palette.TextMuted)
		label := ui.Text(value).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true), style.MaxWidth(260))
		if width > 0 {
			tipIfTruncated(label.Style(style.MaxWidth(width), style.MinWidth(0), style.Shrink(1)), value)
		}
		ui.Icon(Icon("chevron-down")).Style(style.Width(12), style.Height(12), style.TextColor(pal.TextFaint))
	})
}

func pathSlash() {
	ui.Icon(Icon("chevron-right")).Style(style.Width(12), style.Height(12), style.TextColor(pal.TextFaint), style.NoShrink(true))
}

// freshness says when the data was read: as it keeps coming, how long ago
// the last read was; after a failure, why.
func (a *App) freshness() {
	s := &a.cluster
	state := func() (style.Color, string) {
		a.readKube()
		a.readSnap()
		a.readGeneral()
		dot, text := pal.TextFaint, locales.KubeClusterConnecting()
		readErr := s.err
		var taken time.Time
		if s.kind == kindCustom && s.custom.name == "" {
			readErr = nil
			if catalog := s.custom.catalog; catalog != nil && catalog.result != nil {
				taken, readErr = catalog.taken, catalog.result.Err
			}
		} else if s.data != nil {
			taken = s.data.Taken
			if s.kind == kindAccess && s.access.tab == accessRulesTab && s.data.Access != nil {
				readErr = s.data.Access.RulesErr
			}
		}
		switch {
		case s.kind == kindHelm && a.Snapshot != nil && (cliFound(a.cliState(), []string{"helm"}) == 0 || errors.Is(s.err, fs.ErrNotExist)):
			dot, text = style.Palette.Warning, locales.KubeHelmUnavailable()
		case readErr != nil:
			dot, text = style.Palette.Warning, a.accessWords(readErr)
		case !taken.IsZero() || s.data != nil && s.kind != kindCustom:
			dot, text = style.Palette.Success, liveFreshness(taken, a.WindowHidden)
		}
		return dot, text
	}
	ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true), style.Padding(0, 4)).Children(func() {
		ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(func() style.Color {
			dot, _ := state()
			return dot
		}))
		ui.Text(func() string {
			_, text := state()
			return text
		}).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MaxWidth(260))
	})
}

// accessWords is what a failed read says in the header: the access
// check's words for what kubectl said.
func (a *App) accessWords(err error) string {
	kerr, ok := errors.AsType[*kube.Error](err)
	if !ok {
		return locales.KubeAccessUnknown()
	}
	switch kerr.Access.State {
	case detect.KubeUnreachable:
		return locales.KubeAccessUnreachable()
	case detect.KubeNoAuthProgram:
		return locales.KubeAccessNoProgram(kerr.Access.Detail)
	case detect.KubeNeedsLogin:
		return locales.KubeAccessLogin()
	case detect.KubeAuthFailed:
		return locales.KubeAccessAuthFailed()
	case detect.KubeForbidden:
		return locales.KubeClusterForbidden()
	}
	return locales.KubeAccessUnknown()
}

// clusterError is the page when nothing could be read: why, kubectl's
// own line, and a button to read again.
func (a *App) clusterError(name string, err error) {
	s := &a.cluster
	title, text := locales.KubeClusterUnknownTitle(), locales.KubeClusterUnknownText()
	detail := err.Error()
	if kerr, ok := errors.AsType[*kube.Error](err); ok {
		detail = kerr.Access.Detail
		switch kerr.Access.State {
		case detect.KubeUnreachable:
			title, text = locales.KubeClusterUnreachableTitle(), locales.KubeClusterUnreachableText(name)
		case detect.KubeNoAuthProgram:
			title, text = locales.KubeClusterNoProgramTitle(kerr.Access.Detail), locales.KubeClusterNoProgramText(name, kerr.Access.Detail)
			detail = ""
		case detect.KubeNeedsLogin, detect.KubeAuthFailed:
			title, text = locales.KubeClusterLoginTitle(), locales.KubeClusterLoginText(name)
		case detect.KubeForbidden:
			if s.kind == kindCustom {
				title, text = locales.KubeCustomForbiddenTitle(), locales.KubeCustomForbiddenText()
			} else {
				title, text = locales.KubeClusterForbiddenTitle(), locales.KubeClusterForbiddenText(strings.Join(a.clusterNamespaces(name), ", "))
			}
		}
	}
	if s.kind == kindHelm {
		title, text = locales.KubeHelmReadFailed(), a.accessWords(err)
	}
	kerr, _ := errors.AsType[*kube.Error](err)
	icon := "log-in"
	if kerr != nil && (kerr.Access.State == detect.KubeUnreachable || kerr.Access.State == detect.KubeForbidden) {
		icon = "triangle-alert"
	}
	k := a.kubeContext(name)
	// The state is centered as the other empty states are: icon, title,
	// words and buttons on one axis, the checks under them full width.
	ui.Column().Style(style.Width(520), style.MaxWidth(style.Percent(100)), style.Gap(12), style.Padding(56, 0, 0, 0), style.AlignSelf(style.Center), style.Align(style.Center)).Children(func() {
		ui.Box().Style(style.Width(48), style.Height(48), style.Radius(12), style.Background(pal.WarningSoft), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Icon(Icon(icon)).Style(style.Width(22), style.Height(22), style.TextColor(pal.WarningText))
		})
		ui.Text(title).Style(style.FontSize(19), style.FontWeight(600), style.TextAlign(style.Center))
		ui.Text(text).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.TextAlign(style.Center))
		ui.Row().Style(style.Gap(8), style.Margin(4, 0, 0, 0), style.Wrap(true), style.Justify(style.Center)).Children(func() {
			ui.PrimaryButton("").Key("cluster-retry").Style(style.Height(podActionHeight)).Label(locales.KubeClusterRetry()).OnClick(func() {
				s.refresh++
				a.NotifyKube()
			}).Children(func() {
				spinIcon("refresh-cw", 14, style.Color{}, func() bool { a.readKube(); return s.reading })
				ui.Text(locales.KubeClusterRetry()).Style(style.FontSize(12), style.SingleLine(true))
			})
			if a.OpenTerminal != nil {
				kubeActionButton("terminal", locales.KubeOpenTerminal(), podActionHeight).OnClick(func() {
					a.OpenTerminal(func(err error) {
						if err != nil {
							a.planErr = locales.KubeShellLaunchFailed(err.Error())
							a.NotifyOps()
						}
					})
				})
			}
			kubeActionButton("chevron-left", locales.KubeClusterAllContexts(), podActionHeight).OnClick(func() { a.router.Push(kubePage) })
		})
		// What Hearth checked, as the access check's steps.
		ui.Column().Style(style.AlignSelf(style.Stretch), style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider), style.Margin(4, 0, 0, 0)).Children(func() {
			if k != nil {
				checkStep(true, locales.KubeStepContext(name), tilde(k.File, a.Home))
				if k.Auth != "" {
					found := kerr == nil || kerr.Access.State != detect.KubeNoAuthProgram
					label := locales.KubeStepProgramFound()
					if !found {
						label = locales.KubeStepProgramMissing()
					}
					checkStep(found, label, tilde(k.Auth, a.Home))
				}
			}
			if line := kubectlLine(detail); line != "" {
				checkStep(false, locales.KubeStepAnswer(), line)
			}
		})
	})
}

// checkStep is a step of an access check: done or not, what it is, and
// its detail in kubectl's words.
func checkStep(ok bool, label, detail string) {
	ui.Row().Style(style.Gap(10), style.Padding(9, 12), style.Align(style.Start), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		icon, color := "circle-check", style.Palette.Success
		if !ok {
			icon, color = "circle-alert", style.Palette.Warning
		}
		ui.Icon(Icon(icon)).Style(style.Width(15), style.Height(15), style.NoShrink(true), style.TextColor(color), style.Margin(1, 0, 0, 0))
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(label).Style(style.FontSize(12.5), style.FontWeight(500))
			if detail != "" {
				ui.Text(detail).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(style.Palette.TextMuted)).Selectable()
			}
		})
	})
}

// klogPrefix is the header client-go's log puts before its lines, as
// "E1119 22:49:23.703365   18248 memcache.go:265] ".
var klogPrefix = regexp.MustCompile(`^[IWEF]\d{4} [\d:.]+\s+\d+ [\w./-]+:\d+\] `)

// kubectlLine is kubectl's answer without client-go's log headers,
// escaped quotes and repeated lines, at most three of them.
func kubectlLine(detail string) string {
	var lines []string
	for line := range strings.SplitSeq(strings.ReplaceAll(detail, `\"`, `"`), "\n") {
		line = strings.TrimSpace(klogPrefix.ReplaceAllString(strings.TrimSpace(line), ""))
		if quoted, ok := strings.CutPrefix(line, `"Unhandled Error" err="`); ok {
			line = strings.TrimSuffix(quoted, `"`)
		}
		if line != "" && !slices.Contains(lines, line) {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines[:min(len(lines), 3)], "\n")
}

func (a *App) toggleContextSwitcher() {
	a.cluster.contextOpen = !a.cluster.contextOpen
	a.cluster.contextQuery = ""
	a.NotifyKube()
}

func (a *App) isContextPinned(name string) bool {
	return slices.Contains(a.KubePinnedContexts, name)
}

func (a *App) togglePinContext(name string) {
	if i := slices.Index(a.KubePinnedContexts, name); i >= 0 {
		a.KubePinnedContexts = slices.Delete(slices.Clone(a.KubePinnedContexts), i, i+1)
	} else {
		a.KubePinnedContexts = append(slices.Clone(a.KubePinnedContexts), name)
	}
	if a.OnSettings != nil {
		a.OnSettings()
	}
	a.NotifyKube()
}

// contextPopover chooses the context the page shows, with search, Pinned
// contexts at top, and remaining contexts grouped by kubeconfig file.
func (a *App) contextPopover(name string) {
	contextQuery := boundSignal(
		func() string { a.readKube(); return a.cluster.contextQuery },
		func(v string) { a.cluster.contextQuery = v; a.NotifyKube() },
	)
	renderContextItem := func(prefix string, k inventory.KubeContext, current *inventory.KubeContext) {
		pinned := a.isContextPinned(k.Name)
		ui.Row().Key(prefix+"-wrap-"+k.File+"\n"+k.Name).Style(style.Align(style.Center), style.Gap(4)).Children(func() {
			row := ui.ButtonBase().Key(prefix+"-"+k.File+"\n"+k.Name).Style(
				style.Grow(1),
				style.MinWidth(0),
				style.Padding(7, 10),
				style.Radius(7),
				style.Align(style.Center),
				style.Gap(10),
			).Label(k.Name)
			if k.Name == name {
				row.Style(style.Background(pal.ActiveRow))
			} else {
				row.Style(style.Hover(style.Background(colorMenuHoverBg)))
			}
			row.OnClick(func() {
				a.cluster.contextOpen = false
				a.cluster.contextQuery = ""
				a.NotifyKube()
				if k.Name != name {
					a.router.Replace(kubeClusterPath(k.Name))
				}
			}).Children(func() {
				entityTile(kubeContextIcon(k), 28)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						clipped(k.Name).Style(style.FontSize(13), style.FontWeight(500))
						if current != nil && current.Name == k.Name {
							aiTag(locales.KubeKubectlNow(), pal.InfoSoft, pal.InfoText)
						}
					})
					clipped(locales.KubeCluster(k.Cluster)).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint))
				})
				if ch, ok := a.kubeChecks[k.Name]; ok {
					a.kubeAccessTag(k, ch)
				}
			})
			starIcon := "star"
			starLabel := locales.KubeContextPin()
			starColor := pal.TextFaint
			if pinned {
				starIcon = "star-filled"
				starLabel = locales.KubeContextUnpin()
				starColor = style.Palette.Warning
			}
			pinBtn := ui.ButtonBase().Key(prefix+"-pin-"+k.Name).Style(
				style.Width(26),
				style.Height(26),
				style.Radius(6),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.NoShrink(true),
				style.Hover(style.Background(pal.Muted)),
			).Label(starLabel).Tooltip(starLabel).OnClick(func() { a.togglePinContext(k.Name) })
			pinBtn.Children(func() {
				ui.Icon(Icon(starIcon)).Style(style.Width(13), style.Height(13), style.TextColor(starColor))
			})
		})
	}
	ui.Column().Style(style.Width(460), style.Gap(2), style.Padding(6)).Children(func() {
		ui.Row().Style(style.Padding(4, 6, 6, 6), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.SearchField(contextQuery).
				Placeholder(locales.KubeContextSearch()).Key("context-search").
				Style(style.Height(30), style.Grow(1)).AutoFocus()
			ui.Text(ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyK)).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.Padding(2, 6), style.Radius(5), style.Background(pal.Muted), style.NoShrink(true))
		})
		ui.ScrollView().Key("context-list-scroll").Style(style.MaxHeight(340)).Children(func() {
			ui.Column().Style(style.Gap(2)).Children(func() {
				ui.Dynamic(func() {
					a.readKube()
					a.readSnap()
					a.readGeneral()
					cli := a.cliState()
					current := kubeCurrent(cli)
					q := strings.ToLower(strings.TrimSpace(a.cluster.contextQuery))
					matches := func(k inventory.KubeContext) bool {
						if q == "" {
							return true
						}
						return strings.Contains(strings.ToLower(k.Name+" "+k.Cluster+" "+k.Namespace), q)
					}
					var pinnedList []inventory.KubeContext
					pinnedSet := make(map[string]bool, len(a.KubePinnedContexts))
					for _, pn := range a.KubePinnedContexts {
						for _, k := range cli.KubeContexts {
							if k.Name == pn && !k.Shadowed && matches(k) {
								pinnedList = append(pinnedList, k)
								pinnedSet[k.Name] = true
								break
							}
						}
					}
					if len(pinnedList) > 0 {
						ui.Text(strings.ToUpper(locales.KubeContextPinned())).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Padding(4, 10, 4, 10))
						for _, k := range pinnedList {
							renderContextItem("pinned-context", k, current)
						}
						ui.Box().Style(style.Height(1), style.Background(pal.Line), style.Margin(4, 6))
					}
					shown := len(pinnedList)
					for _, f := range cli.KubeFiles {
						var ks []inventory.KubeContext
						for _, k := range cli.KubeContexts {
							if k.File == f.Path && !k.Shadowed && !pinnedSet[k.Name] && matches(k) {
								ks = append(ks, k)
							}
						}
						if len(ks) == 0 {
							continue
						}
						shown += len(ks)
						ui.Text(tilde(f.Path, a.Home)).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.Padding(6, 10, 4, 10))
						for _, k := range ks {
							renderContextItem("context", k, current)
						}
					}
					if shown == 0 {
						ui.Text(locales.SearchNoResults(a.cluster.contextQuery)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(10))
					}
				})
			})
		})
		ui.Box().Style(style.Height(1), style.Background(pal.Line), style.Margin(4, 0))
		ui.Row().Style(style.Gap(8), style.Padding(4, 10)).Children(func() {
			ui.Icon(Icon("info")).Style(style.Width(14), style.Height(14), style.TextColor(pal.Info))
			ui.Text(func() string {
				a.readSnap()
				if current := kubeCurrent(a.cliState()); current != nil {
					return locales.KubeClusterPickNote(current.Name)
				}
				return locales.KubeClusterPickNoteNone()
			}).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Grow(1))
		})
		ui.Row().Style(style.Gap(8), style.Padding(4, 10, 6, 10), style.Align(style.Center)).Children(func() {
			ui.Show(func() bool {
				a.readSnap()
				cli := a.cliState()
				current := kubeCurrent(cli)
				_, found := cliCopy(cli, "kubectl")
				return found && a.BuildPlan != nil && (current == nil || current.Name != name) && a.kubeContext(name) != nil
			}, func() {
				ui.Button(locales.KubeClusterUse(name)).Key("context-use").OnClick(func() {
					cli := a.cliState()
					in, _ := cliCopy(cli, "kubectl")
					from := ""
					if current := kubeCurrent(cli); current != nil {
						from = current.Name
					}
					a.cluster.contextOpen = false
					a.NotifyKube()
					a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
						return ops.KubeContextPlan(in.Path, from, name, env, run.Exec{})
					}, a.proposeThen(a.refreshKubeConfigAfter))
				})
			})
			ui.Box().Style(style.Grow(1))
			ui.Button(locales.KubeClusterAllContexts() + " ›").Key("context-all").OnClick(func() {
				a.cluster.contextOpen = false
				a.NotifyKube()
				a.router.Push(kubePage)
			})
		})
	})
}

// namespacePopover chooses the namespaces the page reads: all of them,
// or some of those the cluster lists, or one typed when it lets no one
// list them.
func (a *App) namespacePopover(name string) {
	s := &a.cluster
	allSig := boundSignal(
		func() bool {
			a.readKube()
			return len(a.clusterNamespaces(name)) == 0
		},
		func(all bool) {
			if all {
				a.setNamespaces(name, []string{})
			} else if k := a.kubeContext(name); k != nil {
				a.setNamespaces(name, []string{namespaceOf(*k)})
			} else {
				a.setNamespaces(name, []string{"default"})
			}
		},
	)
	nsTypedSig := boundSignal(
		func() string { a.readKube(); return s.nsTyped },
		func(v string) { s.nsTyped = v; a.NotifyKube() },
	)
	ui.Column().Style(style.Width(300), style.Gap(4), style.Padding(10)).Children(func() {
		ui.Show(func() bool { a.readKube(); return s.kind != kindAccess }, func() {
			ui.Checkbox(allSig, locales.KubeClusterAllNamespaces()).Key("ns-all")
			ui.Box().Style(style.Height(1), style.Background(pal.Line), style.Margin(4, 0))
		})
		ui.Dynamic(func() {
			a.readKube()
			switch {
			case s.nsLoading:
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Spinner().Style(style.Width(12), style.Height(12))
					ui.Text(locales.KubeClusterListingNamespaces()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
				})
			case s.nsErr != nil:
				ui.Text(locales.KubeClusterNoNamespaces(a.accessWords(s.nsErr))).Style(style.FontSize(11.5), style.TextColor(pal.WarningText))
			}
		})
		ui.ScrollView().Style(style.MaxHeight(280)).Children(func() {
			ui.Column().Style(style.Gap(2)).Children(func() {
				ui.Dynamic(func() {
					a.readKube()
					chosen := a.clusterNamespaces(name)
					if s.kind == kindAccess {
						chosen = []string{a.accessNamespace(name)}
					}
					names := slices.Clone(s.nsNames)
					for _, ns := range chosen {
						if !slices.Contains(names, ns) {
							names = append(names, ns)
						}
					}
					slices.Sort(names)
					for _, ns := range names {
						on := slices.Contains(chosen, ns)
						if s.kind == kindAccess {
							ui.Button(ns).Key("ns-" + ns).Disabled(on).OnClick(func() {
								a.setNamespaces(name, []string{ns})
								s.namespaceOpen = false
								a.NotifyKube()
							})
							continue
						}
						onSig := ui.NewSignal(on)
						ui.Checkbox(onSig, ns).Key("ns-" + ns).OnChange(func() {
							cur := a.clusterNamespaces(name)
							next := slices.DeleteFunc(slices.Clone(cur), func(n string) bool { return n == ns })
							if onSig.Peek() {
								next = append(next, ns)
								slices.Sort(next)
							}
							if len(next) == 0 {
								// None chosen is not all: keep the last one.
								next = []string{ns}
							}
							a.setNamespaces(name, next)
						})
					}
				})
			})
		})
		ui.Show(func() bool { a.readKube(); return s.nsErr != nil }, func() {
			ui.TextInput(nsTypedSig).Placeholder(locales.KubeClusterTypeNamespace()).OnSubmit(func() {
				if ns := strings.TrimSpace(s.nsTyped); ns != "" {
					a.setNamespaces(name, []string{ns})
					s.nsTyped, s.namespaceOpen = "", false
					a.NotifyKube()
				}
			}).Key("ns-typed")
		})
	})
}

// kindChips are the cluster's overview, then the kinds pinned in ⌘J; a
// kind chosen there that is not pinned shows after them while it is
// chosen. Trouble counts live inside each view's filter tabs so switching
// views never shifts chip widths.
func (a *App) kindChips() {
	s := &a.cluster
	kindsOpen := boundSignal(
		func() bool { a.readKube(); return s.kindsOpen },
		func(v bool) { s.kindsOpen = v; a.NotifyKube() },
	)
	ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
		ui.Dynamic(func() {
			a.readKube()
			a.readGeneral()
			options := clusterKindOptions()
			k := options[kindOverview]
			kindChip(&s.kind, kindOverview, k.icon, k.label, 0, func() { s.tab = 0; a.NotifyKube() })
			pinned := a.pinnedKinds()
			if !slices.Contains(pinned, s.kind) && s.kind != kindOverview {
				pinned = append(pinned, s.kind)
			}
			for _, i := range pinned {
				k := options[i]
				if i == kindCustom && s.kind == kindCustom && s.custom.name != "" {
					k.label = s.custom.label
				}
				kindChip(&s.kind, i, k.icon, k.label, 0, func() { s.tab = 0; a.NotifyKube() })
			}
		})
		b := ui.ButtonBase().Key("all-kinds").Style(
			style.Height(28),
			style.Padding(0, 11),
			style.Radius(14),
			style.Align(style.Center),
			style.Gap(6),
			style.Background(style.Palette.Background),
			style.BorderWidth(1),
			style.BorderColor(pal.ControlBorder),
			style.Hover(style.Background(pal.Subtle)),
		).Label(locales.KubeKindsAll()).OnClick(func() {
			a.toggleClusterKinds()
			a.NotifyKube()
		})
		b.Children(func() {
			ui.Icon(Icon("plus")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
			ui.Text(locales.KubeKindsAll()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
			ui.Show(func() bool { return !narrow() }, func() {
				ui.Text(ui.ShortcutText(ui.Cmd, ui.KeyJ)).Style(style.FontSize(10), style.TextColor(pal.TextFaint))
			})
		})
		styledPopover(b, kindsOpen, func() { a.clusterKindPicker() })
	})
}

// defaultPinned are the kinds pinned until the user pins others.
var defaultPinned = []string{"po", "deploy", "job", "cj", "svc", "secret"}

// pinnedKinds are the kinds pinned above the tables, in the order they
// were pinned.
func (a *App) pinnedKinds() []int {
	aliases := a.KubePinned
	if aliases == nil {
		aliases = defaultPinned
	}
	options := clusterKindOptions()
	var kinds []int
	for _, alias := range aliases {
		for i, k := range options {
			if k.alias == alias && i != kindOverview && !slices.Contains(kinds, i) {
				kinds = append(kinds, i)
			}
		}
	}
	return kinds
}

// togglePin pins the kind above the tables, or unpins it, and keeps the
// choice.
func (a *App) togglePin(kind int) {
	alias := clusterKindOptions()[kind].alias
	pinned := slices.Clone(a.KubePinned)
	if pinned == nil {
		pinned = slices.Clone(defaultPinned)
	}
	if i := slices.Index(pinned, alias); i >= 0 {
		pinned = slices.Delete(pinned, i, i+1)
	} else {
		pinned = append(pinned, alias)
	}
	// An empty list is kept as such, not as the defaults.
	a.KubePinned = append(make([]string, 0, len(pinned)), pinned...)
	a.savePreferences()
}

// clampDetailTab keeps a shared detail tab index within the current view's
// valid range so switching between kinds with different tab counts or closing
// an unsaved YAML editor can never render a blank detail pane.
func clampDetailTab(tab *int, yamlTab int, hasYAML bool) int {
	maxTab := yamlTab - 1
	if hasYAML {
		maxTab = yamlTab
	}
	if *tab < 0 || *tab > maxTab {
		*tab = 0
	}
	return *tab
}

func kindChip(kind *int, value int, icon, label string, trouble int, onChange func()) {
	chosen := *kind == value
	b := ui.ButtonBase().Key("kind-"+label).Style(
		style.Height(28),
		style.Padding(0, 11),
		style.Radius(14),
		style.Align(style.Center),
		style.Gap(6),
		style.Background(style.Palette.Background),
		style.BorderWidth(1),
		style.BorderColor(pal.ControlBorder),
	).Label(label)
	fg := style.Palette.Text
	if chosen {
		b.Style(style.Background(style.Palette.Text), style.BorderColor(style.Palette.Text))
		fg = style.Palette.Background
	} else {
		b.Style(style.Hover(style.Background(pal.Subtle)))
	}
	b.OnClick(func() {
		if *kind != value {
			*kind = value
			if onChange != nil {
				onChange()
			}
		}
	}).Children(func() {
		ui.Icon(Icon(icon)).Style(style.Width(14), style.Height(14), style.TextColor(fg))
		ui.Text(label).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(fg))
		if trouble > 0 {
			ui.Text(strconv.Itoa(trouble)).Style(style.FontSize(11), style.TextColor(style.Palette.Danger))
		}
	})
}

// podTrouble reports a pod that needs attention: a reason, a phase gone
// wrong or containers not ready while it runs.
func podTrouble(p kube.Pod) bool {
	switch p.Phase {
	case "Succeeded":
		return false
	case "Failed", "Unknown", "Pending":
		return true
	}
	return p.Reason != "" || p.Ready < len(p.Containers)
}

// deploymentTrouble reports a Deployment with fewer pods ready than it
// wants.
func deploymentTrouble(d kube.Deployment) bool { return d.Ready < d.Replicas }

// age says how old a resource is, as kubectl does: 40s, 5m, 2h, 12d.
func age(t time.Time) string { return span(windowNow().Sub(t)) }
