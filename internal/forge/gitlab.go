package forge

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"

	gitlab "gitlab.com/gitlab-org/api/client-go"
)

type gitlabClient struct {
	baseURL string
	token   string
	api     *gitlab.Client

	mu         sync.RWMutex
	rateLimit  RateLimit
	cachedUser *User
}

func newGitLabClient(baseURL, token string, httpClient *http.Client) (Client, error) {
	normalized := strings.TrimRight(baseURL, "/")
	opts := []gitlab.ClientOptionFunc{
		gitlab.WithHTTPClient(httpClient),
	}
	if normalized != "" {
		apiBase := normalized
		if !strings.HasSuffix(apiBase, "/api/v4") {
			apiBase += "/api/v4"
		}
		opts = append(opts, gitlab.WithBaseURL(apiBase))
	}
	c, err := gitlab.NewClient(token, opts...)
	if err != nil {
		return nil, SanitizeError(fmt.Errorf("create GitLab client: %w", err), token)
	}
	return &gitlabClient{
		baseURL: normalized,
		token:   token,
		api:     c,
	}, nil
}

func (g *gitlabClient) Kind() string    { return KindGitLab }
func (g *gitlabClient) BaseURL() string { return g.baseURL }

func (g *gitlabClient) RateLimit() RateLimit {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.rateLimit
}

func (g *gitlabClient) wrapErr(op string, err error) error {
	if err == nil {
		return nil
	}
	return SanitizeError(fmt.Errorf("gitlab %s: %w", op, err), g.token)
}

func (g *gitlabClient) CurrentUser(ctx context.Context) (User, error) {
	g.mu.RLock()
	if g.cachedUser != nil {
		u := *g.cachedUser
		g.mu.RUnlock()
		return u, nil
	}
	g.mu.RUnlock()

	u, _, err := g.api.Users.CurrentUser(gitlab.WithContext(ctx))
	if err != nil {
		return User{}, g.wrapErr("current user", err)
	}
	res := User{
		Username:  u.Username,
		Name:      u.Name,
		AvatarURL: u.AvatarURL,
		WebURL:    u.WebURL,
	}
	g.mu.Lock()
	g.cachedUser = &res
	g.mu.Unlock()
	return res, nil
}

func (g *gitlabClient) ListInbox(ctx context.Context) (Inbox, error) {
	u, err := g.CurrentUser(ctx)
	if err != nil {
		return Inbox{}, err
	}
	var (
		authored  []PullRequest
		reviewReq []PullRequest
		authErr   error
		revErr    error
		wg        sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		raw, _, e := g.api.MergeRequests.ListMergeRequests(&gitlab.ListMergeRequestsOptions{
			State:   new("opened"),
			Scope:   new("created_by_me"),
			OrderBy: new("updated_at"),
			Sort:    new("desc"),
			PerPage: 30,
		}, gitlab.WithContext(ctx))
		if e != nil {
			authErr = g.wrapErr("list authored merge requests", e)
			return
		}
		authored = make([]PullRequest, 0, len(raw))
		for _, mr := range raw {
			if mr != nil {
				authored = append(authored, mapGitLabBasicMR("", mr))
			}
		}
		g.enrichMRPipelines(ctx, authored)
	}()
	go func() {
		defer wg.Done()
		raw, _, e := g.api.MergeRequests.ListMergeRequests(&gitlab.ListMergeRequestsOptions{
			State:            new("opened"),
			Scope:            new("all"),
			ReviewerUsername: new(u.Username),
			OrderBy:          new("updated_at"),
			Sort:             new("desc"),
			PerPage:          30,
		}, gitlab.WithContext(ctx))
		if e != nil {
			revErr = g.wrapErr("list review-requested merge requests", e)
			return
		}
		reviewReq = make([]PullRequest, 0, len(raw))
		for _, mr := range raw {
			if mr != nil {
				reviewReq = append(reviewReq, mapGitLabBasicMR("", mr))
			}
		}
		g.enrichMRPipelines(ctx, reviewReq)
	}()
	wg.Wait()
	if authErr != nil {
		return Inbox{}, authErr
	}
	if revErr != nil {
		return Inbox{}, revErr
	}
	return Inbox{
		Authored:        authored,
		ReviewRequested: reviewReq,
	}, nil
}

func (g *gitlabClient) ListGroups(ctx context.Context) ([]Group, error) {
	var groups []Group
	if u, err := g.CurrentUser(ctx); err == nil && u.Username != "" {
		groups = append(groups, Group{
			ID:       0,
			Path:     u.Username,
			FullPath: u.Username,
			Name:     u.Username,
			Kind:     "personal",
		})
	}
	opts := &gitlab.ListGroupsOptions{
		OrderBy: new("path"),
		Sort:    new("asc"),
		PerPage: 100,
	}
	for page := int64(1); page <= 5; page++ {
		opts.Page = page
		raw, resp, err := g.api.Groups.ListGroups(opts, gitlab.WithContext(ctx))
		if err != nil {
			return nil, g.wrapErr("list groups", err)
		}
		for _, gr := range raw {
			if gr == nil {
				continue
			}
			groups = append(groups, Group{
				ID:       gr.ID,
				Path:     gr.Path,
				FullPath: gr.FullPath,
				Name:     gr.Name,
				ParentID: gr.ParentID,
				Kind:     "group",
			})
		}
		if resp == nil || resp.NextPage == 0 {
			break
		}
	}
	return groups, nil
}

func (g *gitlabClient) ListRepos(ctx context.Context, groupPath, query string) ([]Repo, error) {
	groupPath = strings.TrimSpace(groupPath)
	q := strings.TrimSpace(query)

	var projects []*gitlab.Project
	if groupPath != "" {
		opts := &gitlab.ListGroupProjectsOptions{
			IncludeSubGroups: new(true),
			OrderBy:          new("last_activity_at"),
			Sort:             new("desc"),
			PerPage:          100,
		}
		if q != "" {
			opts.Search = new(q)
		}
		raw, _, err := g.api.Groups.ListGroupProjects(groupPath, opts, gitlab.WithContext(ctx))
		if err == nil {
			projects = raw
		}
	}
	if len(projects) == 0 {
		opts := &gitlab.ListProjectsOptions{
			Membership: new(true),
			OrderBy:    new("last_activity_at"),
			Sort:       new("desc"),
			PerPage:    100,
		}
		if q != "" {
			opts.Search = new(q)
		}
		raw, _, err := g.api.Projects.ListProjects(opts, gitlab.WithContext(ctx))
		if err != nil {
			return nil, g.wrapErr("list projects", err)
		}
		projects = raw
	}

	ql := strings.ToLower(q)
	out := make([]Repo, 0, len(projects))
	for _, p := range projects {
		if p == nil {
			continue
		}
		ns := ""
		if p.Namespace != nil {
			ns = p.Namespace.FullPath
		}
		if groupPath != "" && ns != "" && !strings.EqualFold(ns, groupPath) && !strings.HasPrefix(strings.ToLower(ns), strings.ToLower(groupPath)+"/") {
			continue
		}
		if ql != "" && !strings.Contains(strings.ToLower(p.PathWithNamespace), ql) && !strings.Contains(strings.ToLower(p.Description), ql) {
			continue
		}
		out = append(out, Repo{
			ID:            p.ID,
			FullName:      p.PathWithNamespace,
			Name:          p.Name,
			GroupPath:     ns,
			DefaultBranch: p.DefaultBranch,
			Description:   p.Description,
			WebURL:        p.WebURL,
			CloneURL:      p.HTTPURLToRepo,
			SSHURL:        p.SSHURLToRepo,
			Private:       p.Visibility == gitlab.PrivateVisibility,
		})
	}
	return out, nil
}

func (g *gitlabClient) ListPullRequests(ctx context.Context, repo string, filter PRFilter) ([]PullRequest, error) {
	state := gitlabMRState(filter.State)
	opts := &gitlab.ListProjectMergeRequestsOptions{
		State:   new(state),
		OrderBy: new("updated_at"),
		Sort:    new("desc"),
		PerPage: 50,
	}
	if filter.Branch != "" {
		opts.SourceBranch = new(filter.Branch)
	}
	if filter.Query != "" {
		opts.Search = new(filter.Query)
	}
	switch filter.Scope {
	case "authored":
		opts.Scope = new("created_by_me")
	case "review_requested":
		if u, err := g.CurrentUser(ctx); err == nil && u.Username != "" {
			opts.ReviewerUsername = new(u.Username)
		}
	}
	raw, _, err := g.api.MergeRequests.ListProjectMergeRequests(repo, opts, gitlab.WithContext(ctx))
	if err != nil {
		return nil, g.wrapErr("list merge requests", err)
	}
	out := make([]PullRequest, 0, len(raw))
	for _, mr := range raw {
		if mr != nil {
			out = append(out, mapGitLabBasicMR(repo, mr))
		}
	}
	g.enrichMRPipelines(ctx, out)
	return out, nil
}

// enrichMRPipelines populates PipelineStatus and HeadPipelineID for open MRs
// concurrently (GitLab's list endpoint omits head_pipeline on BasicMergeRequest).
func (g *gitlabClient) enrichMRPipelines(ctx context.Context, prs []PullRequest) {
	const maxEnrich = 15
	const maxWorkers = 6
	var indices []int
	for i := range prs {
		if len(indices) >= maxEnrich {
			break
		}
		if prs[i].State == "open" && prs[i].RepoFullName != "" && prs[i].Number > 0 && prs[i].PipelineStatus == "" {
			indices = append(indices, i)
		}
	}
	if len(indices) == 0 {
		return
	}
	sem := make(chan struct{}, maxWorkers)
	var wg sync.WaitGroup
	for _, idx := range indices {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			pipes, _, err := g.api.MergeRequests.ListMergeRequestPipelines(
				prs[i].RepoFullName,
				int64(prs[i].Number),
				gitlab.WithContext(ctx),
			)
			if err != nil || len(pipes) == 0 || pipes[0] == nil {
				return
			}
			prs[i].PipelineStatus = normalizeGitLabStatus(pipes[0].Status)
			prs[i].HeadPipelineID = pipes[0].ID
		}(idx)
	}
	wg.Wait()
}

func (g *gitlabClient) GetPullRequest(ctx context.Context, repo string, number int) (PRDetail, error) {
	iid := int64(number)
	var (
		mr    *gitlab.MergeRequest
		mrErr error
		diffs []*gitlab.MergeRequestDiff
		notes []*gitlab.Note
		apps  *gitlab.MergeRequestApprovals
		wg    sync.WaitGroup
	)
	wg.Add(4)
	go func() {
		defer wg.Done()
		var err error
		mr, _, err = g.api.MergeRequests.GetMergeRequest(repo, iid, nil, gitlab.WithContext(ctx))
		if err != nil {
			mrErr = g.wrapErr("get merge request", err)
		}
	}()
	go func() {
		defer wg.Done()
		diffs, _, _ = g.api.MergeRequests.ListMergeRequestDiffs(repo, iid, &gitlab.ListMergeRequestDiffsOptions{
			PerPage: 100,
		}, gitlab.WithContext(ctx))
	}()
	go func() {
		defer wg.Done()
		notes, _, _ = g.api.Notes.ListMergeRequestNotes(repo, iid, &gitlab.ListMergeRequestNotesOptions{
			OrderBy: new("created_at"),
			Sort:    new("asc"),
			PerPage: 50,
		}, gitlab.WithContext(ctx))
	}()
	go func() {
		defer wg.Done()
		apps, _, _ = g.api.MergeRequestApprovals.GetConfiguration(repo, iid, gitlab.WithContext(ctx))
	}()
	wg.Wait()

	if mrErr != nil {
		return PRDetail{}, mrErr
	}
	pr := mapGitLabBasicMR(repo, &mr.BasicMergeRequest)
	if mr.HeadPipeline != nil {
		pr.PipelineStatus = normalizeGitLabStatus(mr.HeadPipeline.Status)
		pr.HeadPipelineID = mr.HeadPipeline.ID
	}
	detail := PRDetail{PullRequest: pr}

	addTot, delTot := 0, 0
	for _, d := range diffs {
		if d == nil {
			continue
		}
		status := "modified"
		switch {
		case d.NewFile:
			status = "added"
		case d.DeletedFile:
			status = "removed"
		case d.RenamedFile:
			status = "renamed"
		}
		adds, dels := countUnifiedDiffLines(d.Diff)
		addTot += adds
		delTot += dels
		detail.Files = append(detail.Files, PRFile{
			Path:      d.NewPath,
			OldPath:   d.OldPath,
			Status:    status,
			Additions: adds,
			Deletions: dels,
			Patch:     d.Diff,
		})
	}
	detail.Additions = addTot
	detail.Deletions = delTot
	detail.ChangedFiles = len(detail.Files)

	for _, n := range notes {
		if n == nil || n.System {
			continue
		}
		c := PRComment{
			ID:     n.ID,
			Author: n.Author.Username,
			Body:   n.Body,
			System: n.System,
		}
		if n.CreatedAt != nil {
			c.CreatedAt = *n.CreatedAt
		}
		detail.Comments = append(detail.Comments, c)
	}

	if apps != nil {
		detail.Approvals = len(apps.ApprovedBy)
		detail.RequiredApprovals = int(apps.ApprovalsRequired)
	}

	return detail, nil
}

func (g *gitlabClient) CreatePullRequest(ctx context.Context, repo string, in CreatePRInput) (PullRequest, error) {
	title := strings.TrimSpace(in.Title)
	if in.Draft && !strings.HasPrefix(strings.ToLower(title), "draft:") {
		title = "Draft: " + title
	}
	opts := &gitlab.CreateMergeRequestOptions{
		Title:        new(title),
		Description:  new(in.Description),
		SourceBranch: new(strings.TrimSpace(in.SourceBranch)),
		TargetBranch: new(strings.TrimSpace(in.TargetBranch)),
	}
	if len(in.Labels) > 0 {
		lbls := gitlab.LabelOptions(in.Labels)
		opts.Labels = &lbls
	}
	mr, _, err := g.api.MergeRequests.CreateMergeRequest(repo, opts, gitlab.WithContext(ctx))
	if err != nil {
		return PullRequest{}, g.wrapErr("create merge request", err)
	}
	return mapGitLabBasicMR(repo, &mr.BasicMergeRequest), nil
}

func (g *gitlabClient) UpdatePullRequest(ctx context.Context, repo string, number int, in UpdatePRInput) (PullRequest, error) {
	opts := &gitlab.UpdateMergeRequestOptions{
		Title:        in.Title,
		Description:  in.Description,
		TargetBranch: in.TargetBranch,
	}
	if in.SetLabels {
		lbls := gitlab.LabelOptions(in.Labels)
		opts.Labels = &lbls
	}
	mr, _, err := g.api.MergeRequests.UpdateMergeRequest(repo, int64(number), opts, gitlab.WithContext(ctx))
	if err != nil {
		return PullRequest{}, g.wrapErr("update merge request", err)
	}
	return mapGitLabBasicMR(repo, &mr.BasicMergeRequest), nil
}

func (g *gitlabClient) ApprovePullRequest(ctx context.Context, repo string, number int) error {
	_, _, err := g.api.MergeRequestApprovals.ApproveMergeRequest(repo, int64(number), nil, gitlab.WithContext(ctx))
	return g.wrapErr("approve merge request", err)
}

func (g *gitlabClient) MergePullRequest(ctx context.Context, repo string, number int, in MergePRInput) error {
	opts := &gitlab.AcceptMergeRequestOptions{
		ShouldRemoveSourceBranch: new(in.DeleteSourceBranch),
	}
	if in.Method == MergeMethodSquash {
		opts.Squash = new(true)
	}
	if title := strings.TrimSpace(in.CommitTitle); title != "" {
		opts.MergeCommitMessage = new(title)
	}
	_, _, err := g.api.MergeRequests.AcceptMergeRequest(repo, int64(number), opts, gitlab.WithContext(ctx))
	return g.wrapErr("merge merge request", err)
}

func (g *gitlabClient) ClosePullRequest(ctx context.Context, repo string, number int) error {
	_, _, err := g.api.MergeRequests.UpdateMergeRequest(repo, int64(number), &gitlab.UpdateMergeRequestOptions{
		StateEvent: new("close"),
	}, gitlab.WithContext(ctx))
	return g.wrapErr("close merge request", err)
}

func (g *gitlabClient) ListPipelines(ctx context.Context, repo, ref string) ([]Pipeline, error) {
	opts := &gitlab.ListProjectPipelinesOptions{
		OrderBy: new("id"),
		Sort:    new("desc"),
		PerPage: 25,
	}
	if strings.TrimSpace(ref) != "" {
		opts.Ref = new(strings.TrimSpace(ref))
	}
	raw, _, err := g.api.Pipelines.ListProjectPipelines(repo, opts, gitlab.WithContext(ctx))
	if err != nil {
		return nil, g.wrapErr("list pipelines", err)
	}
	out := make([]Pipeline, 0, len(raw))
	for _, p := range raw {
		if p == nil {
			continue
		}
		pl := Pipeline{
			ID:     p.ID,
			IID:    p.IID,
			Name:   fmt.Sprintf("#%d", p.ID),
			Ref:    p.Ref,
			SHA:    shortSHA(p.SHA),
			Status: normalizeGitLabStatus(p.Status),
			Source: p.Source,
			WebURL: p.WebURL,
		}
		if p.CreatedAt != nil {
			pl.CreatedAt = *p.CreatedAt
		}
		if p.UpdatedAt != nil {
			pl.UpdatedAt = *p.UpdatedAt
		}
		out = append(out, pl)
	}
	return out, nil
}

func (g *gitlabClient) GetPipelineJobs(ctx context.Context, repo string, pipelineID int64) ([]Job, error) {
	raw, _, err := g.api.Jobs.ListPipelineJobs(repo, pipelineID, &gitlab.ListJobsOptions{
		PerPage: 100,
	}, gitlab.WithContext(ctx))
	if err != nil {
		return nil, g.wrapErr("list pipeline jobs", err)
	}
	out := make([]Job, 0, len(raw))
	for _, j := range raw {
		if j == nil {
			continue
		}
		st := normalizeGitLabStatus(j.Status)
		job := Job{
			ID:           j.ID,
			PipelineID:   pipelineID,
			Name:         j.Name,
			Stage:        j.Stage,
			Status:       st,
			AllowFailure: j.AllowFailure,
			Manual:       st == StatusManual,
			DurationSec:  int(j.Duration),
			WebURL:       j.WebURL,
			Runner:       j.Runner.Description,
		}
		if j.StartedAt != nil {
			job.StartedAt = *j.StartedAt
		}
		if j.FinishedAt != nil {
			job.FinishedAt = *j.FinishedAt
		}
		out = append(out, job)
	}
	// GitLab returns pipeline jobs newest-first; sort ascending by ID so stages
	// appear in natural execution order (build -> test -> deploy).
	slices.SortStableFunc(out, func(a, b Job) int {
		switch {
		case a.ID < b.ID:
			return -1
		case a.ID > b.ID:
			return 1
		default:
			return 0
		}
	})
	return out, nil
}

func (g *gitlabClient) StreamJobLog(ctx context.Context, repo string, jobID int64, onChunk func([]byte)) error {
	reader, _, err := g.api.Jobs.GetTraceFile(repo, jobID, gitlab.WithContext(ctx))
	if err != nil {
		return g.wrapErr("get job trace", err)
	}
	if reader == nil {
		return nil
	}
	return streamBounded(reader, MaxJobLogBytes, onChunk)
}

func (g *gitlabClient) RetryJob(ctx context.Context, repo string, jobID int64) error {
	_, _, err := g.api.Jobs.RetryJob(repo, jobID, gitlab.WithContext(ctx))
	return g.wrapErr("retry job", err)
}

func (g *gitlabClient) CancelPipeline(ctx context.Context, repo string, pipelineID int64) error {
	_, _, err := g.api.Pipelines.CancelPipelineBuild(repo, pipelineID, gitlab.WithContext(ctx))
	return g.wrapErr("cancel pipeline", err)
}

func (g *gitlabClient) TriggerManualJob(ctx context.Context, repo string, jobID int64) error {
	_, _, err := g.api.Jobs.PlayJob(repo, jobID, nil, gitlab.WithContext(ctx))
	return g.wrapErr("trigger manual job", err)
}

func mapGitLabBasicMR(repo string, mr *gitlab.BasicMergeRequest) PullRequest {
	repoName := repo
	if repoName == "" && mr.References != nil && mr.References.Full != "" {
		if base, _, ok := strings.Cut(mr.References.Full, "!"); ok {
			repoName = base
		}
	}
	if repoName == "" && mr.WebURL != "" {
		if base, _, ok := strings.Cut(mr.WebURL, "/-/merge_requests/"); ok {
			if pr, ok2 := ParseRemoteURL(base); ok2 {
				repoName = pr.RepoPath
			}
		}
	}
	state := mr.State
	if state == "opened" {
		state = "open"
	}
	author := ""
	if mr.Author != nil {
		author = mr.Author.Username
	}
	var updatedAt = mr.UpdatedAt
	pr := PullRequest{
		ID:            mr.ID,
		Number:        int(mr.IID),
		RepoFullName:  repoName,
		Title:         mr.Title,
		Description:   mr.Description,
		State:         state,
		Draft:         mr.Draft,
		Author:        author,
		SourceBranch:  mr.SourceBranch,
		TargetBranch:  mr.TargetBranch,
		WebURL:        mr.WebURL,
		Labels:        slices.Clone([]string(mr.Labels)),
		Mergeable:     mr.DetailedMergeStatus == "mergeable" || (!mr.HasConflicts && state == "open"),
		CommentsCount: int(mr.UserNotesCount),
	}
	if updatedAt != nil {
		pr.UpdatedAt = *updatedAt
	}
	for _, rv := range mr.Reviewers {
		if rv != nil && rv.Username != "" {
			pr.Reviewers = append(pr.Reviewers, rv.Username)
		}
	}
	return pr
}

func gitlabMRState(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "", "open", "opened":
		return "opened"
	case "merged":
		return "merged"
	case "closed":
		return "closed"
	default:
		return "all"
	}
}

func normalizeGitLabStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "success", "passed":
		return StatusSuccess
	case "failed":
		return StatusFailed
	case "running":
		return StatusRunning
	case "pending", "created", "waiting_for_resource", "preparing", "scheduled":
		return StatusPending
	case "canceled", "cancelled":
		return StatusCanceled
	case "manual":
		return StatusManual
	case "skipped":
		return StatusSkipped
	default:
		return StatusUnknown
	}
}

func countUnifiedDiffLines(patch string) (adds, dels int) {
	for line := range strings.Lines(patch) {
		if strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---") {
			continue
		}
		if strings.HasPrefix(line, "+") {
			adds++
		} else if strings.HasPrefix(line, "-") {
			dels++
		}
	}
	return adds, dels
}
