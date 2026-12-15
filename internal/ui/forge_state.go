package ui

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/forge"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

const (
	forgeHostPage  = "/tools/git/forge"
	forgeTabInbox  = "inbox"
	forgeTabRepos  = "repos"
	forgeTabPrefix = "repo:"
)

type forgeUIState struct {
	// Live host workspace state (Database Viewer style: fixed Inbox/Repos tabs + dynamic repo tabs)
	hostID          string
	hostRouteKey    string
	hostPopOpen     bool
	repoPickerOpen  bool
	repoPickerQuery string
	activeTab       string                     // "inbox", "repos", or "repo:<fullName>"
	openRepos       []string                   // open dynamic repository tabs (full names)
	repoTabs        map[string]*forgeRepoState // cached state per open repo tab (instant tab switch)
	inboxQuery      string
	inboxLoading    bool
	inboxLoadedID   string
	inboxErr        string
	inbox           forge.Inbox

	groupsLoading  bool
	groupsLoadedID string
	groupsErr      string
	groups         []forge.Group
	selectedGroup  string

	reposLoading   bool
	reposLoadedKey string
	reposErr       string
	repos          []forge.Repo
	repoQuery      string
	repoLocalOnly  bool

	// Shared Repo View state (used both from Git › Host › Repo and Projects › GitHub/GitLab tab)
	repo forgeRepoState

	// Dialogs
	hostDlg forgeHostDlgState
	prDlg   forgePRDlgState
	confirm forgeConfirmState
}

type forgeRepoState struct {
	hostID string
	repo   string
	tab    int // 0 = PR/MR, 1 = Pipelines

	// PR / MR list + detail
	prFilter      int // 0 = Open, 1 = Mine, 2 = Review, 3 = Merged
	prsLoading    bool
	prsLoadedKey  string
	prsErr        string
	prs           []forge.PullRequest
	selectedPR    int
	prPickerOpen  bool
	detailSubtab  int // 0 = Overview, 1 = Diff, 2 = Comments, 3 = Pipeline
	detailLoading bool
	detailKey     string
	detailErr     string
	detail        *forge.PRDetail

	// Pipelines & ANSI job logs
	pipesLoading   bool
	pipesLoadedKey string
	pipesErr       string
	pipes          []forge.Pipeline
	selectedPipe   int64
	pipeRefFilter  string
	pipePickerOpen bool
	pipeFailedOnly bool

	jobsLoading   bool
	jobsLoadedKey string
	jobsErr       string
	jobs          []forge.Job
	selectedJob   int64
	selectedJobNm string
	selectedJobSt string
	selectedJobRn string
	selectedJobDr int

	logDrawer  logDrawerState
	logOpen    bool
	log        logView
	logLoading bool
	logStop    func()
	pollKey    string
	pollStop   func()
	actionBusy bool
	actionErr  string

	// Cached decoded PR/MR screenshots keyed by resolved URL.
	images map[string]*forgeImageEntry
}

type forgeImageEntry struct {
	loading bool
	img     ui.ImageSource
	err     string
}

type forgeHostDlgState struct {
	open      bool
	editingID string
	kind      string // "github" or "gitlab"
	name      string
	baseURL   string
	authMode  string // "gh", "glab", "token"
	token     string
	remember  bool
	caPath    string
	showCA    bool
	username  string
	testing   bool
	testOK    string
	err       string
}

type forgePRDlgState struct {
	open         bool
	editingNum   int // 0 = create new
	host         store.ForgeHost
	repo         string
	title        string
	description  string
	sourceBranch string
	targetBranch string
	draft        bool
	labels       string
	reviewers    string
	submitting   bool
	err          string
}

type forgeConfirmKind int

const (
	forgeConfirmNone forgeConfirmKind = iota
	forgeConfirmApprove
	forgeConfirmMerge
	forgeConfirmClose
	forgeConfirmRetryJob
	forgeConfirmCancelPipeline
	forgeConfirmTriggerManual
	forgeConfirmDisconnectHost
)

type forgeConfirmState struct {
	open               bool
	kind               forgeConfirmKind
	host               store.ForgeHost
	repo               string
	branch             string
	prNumber           int
	prTitle            string
	targetBranch       string
	pipelineID         int64
	jobID              int64
	jobName            string
	jobStage           string
	mergeMethod        forge.MergeMethod
	deleteSourceBranch bool
	isProd             bool
	busy               bool
	err                string
}

func (a *App) stopForgeLiveStreams() {
	if a.forge.repo.logStop != nil {
		a.forge.repo.logStop()
		a.forge.repo.logStop = nil
	}
	if a.forge.repo.pollStop != nil {
		a.forge.repo.pollStop()
		a.forge.repo.pollStop = nil
	}
	a.forge.repo.pollKey = ""
}

func forgeHostRoute(hostID, repo, tab string, pr int) string {
	q := url.Values{}
	if hostID != "" {
		q.Set("host", hostID)
	}
	if repo != "" {
		q.Set("repo", repo)
	}
	if tab != "" {
		q.Set("tab", tab)
	}
	if pr > 0 {
		q.Set("pr", strconv.Itoa(pr))
	}
	if enc := q.Encode(); enc != "" {
		return forgeHostPage + "?" + enc
	}
	return forgeHostPage
}

func (a *App) openForgeHost(hostID string) {
	a.forge.activeTab = forgeTabInbox
	a.NotifyForge()
	a.router.Push(forgeHostRoute(hostID, "", "inbox", 0))
}

func (a *App) openForgeRepo(hostID, repo, tab string, pr int) {
	a.activateForgeRepoTab(hostID, repo, tab, pr)
	if a.router.Path() != forgeHostPage {
		a.router.Push(forgeHostRoute(hostID, repo, tab, pr))
	}
}

func (a *App) activateForgeRepoTab(hostID, repo, subtab string, pr int) {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		a.forge.activeTab = forgeTabInbox
		a.NotifyForge()
		return
	}
	if a.forge.repoTabs == nil {
		a.forge.repoTabs = map[string]*forgeRepoState{}
	}
	// Save current repo tab's state before switching so switching back is instant.
	// Clear transient loading/popover flags so an in-flight request canceled by
	// switching away never leaves the cached tab stuck in a loading state.
	if cur := a.forge.repo.repo; cur != "" && cur != repo && a.forge.repo.hostID == hostID {
		a.stopForgeLiveStreams()
		cp := a.forge.repo
		cp.prsLoading = false
		cp.detailLoading = false
		cp.pipesLoading = false
		cp.jobsLoading = false
		cp.prPickerOpen = false
		cp.pipePickerOpen = false
		a.forge.repoTabs[cur] = &cp
	}
	if !slices.Contains(a.forge.openRepos, repo) {
		a.forge.openRepos = append(a.forge.openRepos, repo)
	}
	a.forge.activeTab = forgeTabPrefix + repo
	if a.forge.repo.hostID != hostID || a.forge.repo.repo != repo {
		a.stopForgeLiveStreams()
		if cached, ok := a.forge.repoTabs[repo]; ok && cached.hostID == hostID {
			a.forge.repo = *cached
		} else {
			a.forge.repo = forgeRepoState{hostID: hostID, repo: repo}
		}
	}
	if pr > 0 && a.forge.repo.selectedPR != pr {
		a.forge.repo.selectedPR = pr
		a.forge.repo.detailKey = ""
		a.forge.repo.detail = nil
	}
	switch subtab {
	case "pipelines":
		a.forge.repo.tab = 1
	case "prs":
		a.forge.repo.tab = 0
	}
	a.NotifyForge()
}

func (a *App) closeForgeRepoTab(repo string) {
	idx := -1
	for i, r := range a.forge.openRepos {
		if r == repo {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	delete(a.forge.repoTabs, repo)
	a.forge.openRepos = append(a.forge.openRepos[:idx], a.forge.openRepos[idx+1:]...)
	if a.forge.activeTab == forgeTabPrefix+repo {
		a.stopForgeLiveStreams()
		switch {
		case idx > 0 && idx-1 < len(a.forge.openRepos):
			next := a.forge.openRepos[idx-1]
			a.activateForgeRepoTab(a.forge.hostID, next, "", 0)
		case len(a.forge.openRepos) > 0:
			next := a.forge.openRepos[0]
			a.activateForgeRepoTab(a.forge.hostID, next, "", 0)
		default:
			a.forge.activeTab = forgeTabInbox
		}
	}
	a.NotifyForge()
}

func (a *App) activeForgeRepoName() string {
	if repo, ok := strings.CutPrefix(a.forge.activeTab, forgeTabPrefix); ok {
		return repo
	}
	return ""
}

func forgeProviderBrandIcon(kind string) string {
	if kind == store.ForgeKindGitLab {
		return "brand/gitlab"
	}
	return "brand/github"
}

func forgeShortRepoName(fullName string) string {
	if i := strings.LastIndex(fullName, "/"); i >= 0 && i+1 < len(fullName) {
		return fullName[i+1:]
	}
	return fullName
}

func (a *App) forgePinnedRepos(hostID string) []string {
	if h, ok := store.FindForgeHost(a.ForgeHosts, hostID); ok {
		return h.PinnedRepos
	}
	return nil
}

func (a *App) isForgeRepoPinned(hostID, repo string) bool {
	return slices.Contains(a.forgePinnedRepos(hostID), repo)
}

func (a *App) toggleForgeRepoPin(hostID, repo string) {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		return
	}
	h, ok := store.FindForgeHost(a.ForgeHosts, hostID)
	if !ok {
		return
	}
	pinned := slices.Clone(h.PinnedRepos)
	if idx := slices.Index(pinned, repo); idx >= 0 {
		pinned = append(pinned[:idx], pinned[idx+1:]...)
	} else {
		pinned = append(pinned, repo)
	}
	h.PinnedRepos = pinned
	a.ForgeHosts = store.UpsertForgeHost(a.ForgeHosts, h)
	a.savePreferences()
	a.NotifyForge()
}

// forgeMatchLocalProject locates an added Hearth project matching host+repo.
func (a *App) forgeMatchLocalProject(baseURL, repoFullName string) (projects.Project, bool) {
	want := forge.RepoCanonicalKey(baseURL, repoFullName)
	if want == "" {
		return projects.Project{}, false
	}
	for _, p := range a.Projects {
		if p.Git == nil {
			continue
		}
		for _, raw := range []string{p.Git.RemoteURL, p.Git.Remote} {
			if pr, ok := forge.ParseRemoteURL(raw); ok && pr.Canonical == want {
				return p, true
			}
		}
	}
	return projects.Project{}, false
}

// projectForgeMatch resolves a project's Git remote to a GitHub/GitLab provider and optional connected host.
func (a *App) projectForgeMatch(p projects.Project) (forge.ProjectMatch, bool) {
	if p.Git == nil {
		return forge.ProjectMatch{}, false
	}
	for _, raw := range []string{p.Git.RemoteURL, p.Git.Remote} {
		if m, ok := forge.MatchProjectRemote(raw, a.ForgeHosts); ok {
			return m, true
		}
	}
	return forge.ProjectMatch{}, false
}

type detectedCLIHost struct {
	Kind     string
	CLI      string // "gh" or "glab"
	Host     string
	BaseURL  string
	User     string
	AuthMode string
}

// undetectedForgeCLIHosts returns authenticated gh / glab accounts from the
// latest read-only scan that are not yet connected in ForgeHosts.
func (a *App) undetectedForgeCLIHosts(g *inventory.GitState) []detectedCLIHost {
	if g == nil {
		return nil
	}
	connected := map[string]bool{}
	for _, h := range a.ForgeHosts {
		connected[h.Kind+":"+store.ForgeHostname(h.BaseURL)] = true
	}
	var out []detectedCLIHost
	if g.GitHub != nil {
		for _, gh := range g.GitHub.Hosts {
			host := strings.ToLower(strings.TrimSpace(gh.Host))
			if host == "" || connected[store.ForgeKindGitHub+":"+host] {
				continue
			}
			out = append(out, detectedCLIHost{
				Kind:     store.ForgeKindGitHub,
				CLI:      "gh",
				Host:     host,
				BaseURL:  store.NormalizeForgeBaseURL(store.ForgeKindGitHub, host),
				User:     gh.User,
				AuthMode: store.ForgeAuthGH,
			})
		}
	}
	if g.GitLab != nil {
		for _, gl := range g.GitLab.Hosts {
			host := strings.ToLower(strings.TrimSpace(gl.Host))
			if host == "" || connected[store.ForgeKindGitLab+":"+host] {
				continue
			}
			out = append(out, detectedCLIHost{
				Kind:     store.ForgeKindGitLab,
				CLI:      "glab",
				Host:     host,
				BaseURL:  store.NormalizeForgeBaseURL(store.ForgeKindGitLab, host),
				User:     gl.User,
				AuthMode: store.ForgeAuthGLab,
			})
		}
	}
	return out
}

func forgeProviderTitle(kind string) string {
	if kind == store.ForgeKindGitLab {
		return "GitLab"
	}
	return "GitHub"
}

func forgeProviderShort(kind string) string {
	if kind == store.ForgeKindGitLab {
		return "GL"
	}
	return "GH"
}

func forgePRPrefix(kind string) string {
	if kind == store.ForgeKindGitLab {
		return "!"
	}
	return "#"
}

func forgePRTabLabel(kind string) string {
	if kind == store.ForgeKindGitLab {
		return locales.ForgeTabMRs()
	}
	return locales.ForgeTabPRs()
}

func forgeNewPRLabel(kind string) string {
	if kind == store.ForgeKindGitLab {
		return locales.ForgeNewMR()
	}
	return locales.ForgeNewPR()
}

func forgeStatusVisual(status string) (label string, bg, fg s.Color) {
	switch status {
	case forge.StatusSuccess:
		return "● " + locales.ForgeStatusSuccess(), pal.SuccessSoft, pal.SuccessText
	case forge.StatusFailed:
		return "✕ " + locales.ForgeStatusFailed(), pal.DangerSoft, pal.DangerText
	case forge.StatusRunning:
		return "● " + locales.ForgeStatusRunning(), pal.InfoSoft, pal.InfoText
	case forge.StatusPending:
		return "○ " + locales.ForgeStatusPending(), pal.WarningSoft, pal.WarningText
	case forge.StatusCanceled:
		return "■ " + locales.ForgeStatusCanceled(), pal.Muted, s.Palette.TextMuted
	case forge.StatusManual:
		return "▶ " + locales.ForgeStatusManual(), pal.WarningSoft, pal.WarningText
	case forge.StatusSkipped:
		return "– " + locales.ForgeStatusSkipped(), pal.Muted, s.Palette.TextMuted
	default:
		return "", pal.Muted, s.Palette.TextMuted
	}
}

func forgeDurationLabel(sec int) string {
	if sec <= 0 {
		return ""
	}
	if sec < 60 {
		return fmt.Sprintf("%ds", sec)
	}
	return fmt.Sprintf("%dm %02ds", sec/60, sec%60)
}

func forgeRelativeAge(now, at time.Time) string {
	if at.IsZero() {
		return ""
	}
	d := max(now.Sub(at), 0)
	switch {
	case d < time.Minute:
		return "<1m"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	default:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	}
}

func forgeAuthBadgeLabel(h store.ForgeHost) string {
	switch h.AuthMode {
	case store.ForgeAuthGH:
		return locales.ForgeAuthGH()
	case store.ForgeAuthGLab:
		return locales.ForgeAuthGLab()
	default:
		lbl := locales.ForgeAuthSession()
		if h.RememberToken {
			lbl = locales.ForgeAuthKeychain()
		}
		if strings.TrimSpace(h.TLSCAPath) != "" {
			lbl += " · " + locales.ForgeAuthCorpCA()
		}
		return lbl
	}
}
