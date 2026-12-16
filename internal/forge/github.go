package forge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/go-github/v72/github"
)

type githubClient struct {
	baseURL    string
	token      string
	httpClient *http.Client
	api        *github.Client

	mu        sync.RWMutex
	rateLimit RateLimit
}

func newGitHubClient(baseURL, token string, httpClient *http.Client) (Client, error) {
	c := github.NewClient(httpClient).WithAuthToken(token)
	normalized := strings.TrimRight(baseURL, "/")
	if normalized != "" && !strings.EqualFold(normalized, "https://github.com") && !strings.EqualFold(normalized, "https://api.github.com") {
		apiURL := normalized
		if !strings.HasSuffix(apiURL, "/api/v3") && !strings.HasSuffix(apiURL, "/api/v3/") {
			// Support both direct test server URLs and GitHub Enterprise Server root URLs.
			if u, err := url.Parse(apiURL); err == nil && (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") {
				apiURL += "/api/v3/"
			} else {
				apiURL += "/"
			}
		} else if !strings.HasSuffix(apiURL, "/") {
			apiURL += "/"
		}
		var err error
		c, err = c.WithEnterpriseURLs(apiURL, apiURL)
		if err != nil {
			return nil, SanitizeError(fmt.Errorf("configure GitHub enterprise URL: %w", err), token)
		}
	}
	return &githubClient{
		baseURL:    normalized,
		token:      token,
		httpClient: httpClient,
		api:        c,
	}, nil
}

func (g *githubClient) Kind() string    { return KindGitHub }
func (g *githubClient) BaseURL() string { return g.baseURL }

func (g *githubClient) recordRate(resp *github.Response) {
	if resp == nil || resp.Rate.Limit == 0 {
		return
	}
	g.mu.Lock()
	g.rateLimit = RateLimit{
		Limit:     resp.Rate.Limit,
		Remaining: resp.Rate.Remaining,
		ResetAt:   resp.Rate.Reset.Time,
	}
	g.mu.Unlock()
}

func (g *githubClient) RateLimit() RateLimit {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.rateLimit
}

func (g *githubClient) wrapErr(op string, err error) error {
	if err == nil {
		return nil
	}
	return SanitizeError(fmt.Errorf("github %s: %w", op, err), g.token)
}

func (g *githubClient) CurrentUser(ctx context.Context) (User, error) {
	u, resp, err := g.api.Users.Get(ctx, "")
	g.recordRate(resp)
	if err != nil {
		return User{}, g.wrapErr("current user", err)
	}
	return User{
		Username:  u.GetLogin(),
		Name:      u.GetName(),
		AvatarURL: u.GetAvatarURL(),
		WebURL:    u.GetHTMLURL(),
	}, nil
}

func (g *githubClient) ListInbox(ctx context.Context) (Inbox, error) {
	authored, err := g.searchPRs(ctx, "is:pr is:open author:@me")
	if err != nil {
		return Inbox{}, err
	}
	reviewReq, err := g.searchPRs(ctx, "is:pr is:open review-requested:@me")
	if err != nil {
		return Inbox{}, err
	}
	return Inbox{
		Authored:        authored,
		ReviewRequested: reviewReq,
	}, nil
}

func (g *githubClient) searchPRs(ctx context.Context, query string) ([]PullRequest, error) {
	opts := &github.SearchOptions{
		Sort:    "updated",
		Order:   "desc",
		PerPage: 30,
	}
	res, resp, err := g.api.Search.Issues(ctx, query, opts)
	g.recordRate(resp)
	if err != nil {
		return nil, g.wrapErr("search pull requests", err)
	}
	out := make([]PullRequest, 0, len(res.Issues))
	for _, it := range res.Issues {
		if it == nil {
			continue
		}
		repoName := githubRepoFromAPIURL(it.GetRepositoryURL())
		pr := PullRequest{
			ID:            it.GetID(),
			Number:        it.GetNumber(),
			RepoFullName:  repoName,
			Title:         it.GetTitle(),
			Description:   it.GetBody(),
			State:         it.GetState(),
			Draft:         it.GetDraft(),
			Author:        it.GetUser().GetLogin(),
			WebURL:        it.GetHTMLURL(),
			UpdatedAt:     it.GetUpdatedAt().Time,
			CommentsCount: it.GetComments(),
		}
		for _, lbl := range it.Labels {
			if lbl != nil && lbl.GetName() != "" {
				pr.Labels = append(pr.Labels, lbl.GetName())
			}
		}
		out = append(out, pr)
	}
	return out, nil
}

func (g *githubClient) ListGroups(ctx context.Context) ([]Group, error) {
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
	opts := &github.ListOptions{PerPage: 100}
	for page := 1; page <= 5; page++ {
		opts.Page = page
		orgs, resp, err := g.api.Organizations.List(ctx, "", opts)
		g.recordRate(resp)
		if err != nil {
			return nil, g.wrapErr("list organizations", err)
		}
		for _, o := range orgs {
			if o == nil {
				continue
			}
			groups = append(groups, Group{
				ID:       o.GetID(),
				Path:     o.GetLogin(),
				FullPath: o.GetLogin(),
				Name:     o.GetLogin(),
				Kind:     "org",
			})
		}
		if resp == nil || resp.NextPage == 0 {
			break
		}
	}
	return groups, nil
}

func (g *githubClient) ListRepos(ctx context.Context, groupPath, query string) ([]Repo, error) {
	groupPath = strings.TrimSpace(groupPath)
	q := strings.ToLower(strings.TrimSpace(query))

	var raw []*github.Repository
	if groupPath != "" {
		// Check if groupPath matches an org first; fall back to filtering user repos (covers personal namespace).
		orgOpts := &github.RepositoryListByOrgOptions{
			Sort:      "updated",
			Direction: "desc",
			PerPage:   100,
		}
		orgRepos, resp, err := g.api.Repositories.ListByOrg(ctx, groupPath, orgOpts)
		g.recordRate(resp)
		if err == nil {
			raw = orgRepos
		}
	}
	if len(raw) == 0 {
		opts := &github.RepositoryListByAuthenticatedUserOptions{
			Sort:      "updated",
			Direction: "desc",
			PerPage:   100,
		}
		for page := 1; page <= 3; page++ {
			opts.Page = page
			repos, resp, err := g.api.Repositories.ListByAuthenticatedUser(ctx, opts)
			g.recordRate(resp)
			if err != nil {
				return nil, g.wrapErr("list repositories", err)
			}
			raw = append(raw, repos...)
			if resp == nil || resp.NextPage == 0 {
				break
			}
		}
	}

	out := make([]Repo, 0, len(raw))
	for _, r := range raw {
		if r == nil {
			continue
		}
		owner := r.GetOwner().GetLogin()
		if groupPath != "" && !strings.EqualFold(owner, groupPath) {
			continue
		}
		fullName := r.GetFullName()
		if q != "" && !strings.Contains(strings.ToLower(fullName), q) && !strings.Contains(strings.ToLower(r.GetDescription()), q) {
			continue
		}
		out = append(out, Repo{
			ID:            r.GetID(),
			FullName:      fullName,
			Name:          r.GetName(),
			GroupPath:     owner,
			DefaultBranch: r.GetDefaultBranch(),
			Description:   r.GetDescription(),
			WebURL:        r.GetHTMLURL(),
			CloneURL:      r.GetCloneURL(),
			SSHURL:        r.GetSSHURL(),
			Private:       r.GetPrivate(),
			Language:      r.GetLanguage(),
			UpdatedAt:     r.GetUpdatedAt().Time,
		})
	}
	return out, nil
}

func (g *githubClient) ListPullRequests(ctx context.Context, repo string, filter PRFilter) ([]PullRequest, error) {
	owner, name, err := splitGitHubRepo(repo)
	if err != nil {
		return nil, err
	}
	state := filter.State
	if state == "" {
		state = "open"
	}
	apiState := state
	if state == "merged" {
		apiState = "closed"
	}
	opts := &github.PullRequestListOptions{
		State:     apiState,
		Sort:      "updated",
		Direction: "desc",
		PerPage:   50,
	}
	if filter.Branch != "" {
		opts.Head = owner + ":" + filter.Branch
	}
	prs, resp, err := g.api.PullRequests.List(ctx, owner, name, opts)
	g.recordRate(resp)
	if err != nil {
		return nil, g.wrapErr("list pull requests", err)
	}
	var currentUser string
	if filter.Scope == "authored" || filter.Scope == "review_requested" {
		if u, uerr := g.CurrentUser(ctx); uerr == nil {
			currentUser = strings.ToLower(u.Username)
		}
	}
	q := strings.ToLower(strings.TrimSpace(filter.Query))
	out := make([]PullRequest, 0, len(prs))
	for _, p := range prs {
		if p == nil {
			continue
		}
		pr := mapGitHubPR(repo, p)
		if state == "merged" && pr.State != "merged" {
			continue
		}
		if filter.Scope == "authored" && currentUser != "" && !strings.EqualFold(pr.Author, currentUser) {
			continue
		}
		if filter.Scope == "review_requested" && currentUser != "" {
			if !slices.ContainsFunc(pr.Reviewers, func(r string) bool { return strings.EqualFold(r, currentUser) }) {
				continue
			}
		}
		if q != "" && !strings.Contains(strings.ToLower(pr.Title), q) && !strings.Contains(strings.ToLower(pr.SourceBranch), q) {
			continue
		}
		out = append(out, pr)
	}
	return out, nil
}

func (g *githubClient) GetPullRequest(ctx context.Context, repo string, number int) (PRDetail, error) {
	owner, name, err := splitGitHubRepo(repo)
	if err != nil {
		return PRDetail{}, err
	}
	p, resp, err := g.api.PullRequests.Get(ctx, owner, name, number)
	g.recordRate(resp)
	if err != nil {
		return PRDetail{}, g.wrapErr("get pull request", err)
	}
	detail := PRDetail{PullRequest: mapGitHubPR(repo, p)}

	if files, fresp, ferr := g.api.PullRequests.ListFiles(ctx, owner, name, number, &github.ListOptions{PerPage: 100}); ferr == nil {
		g.recordRate(fresp)
		for _, f := range files {
			if f == nil {
				continue
			}
			detail.Files = append(detail.Files, PRFile{
				Path:      f.GetFilename(),
				OldPath:   f.GetPreviousFilename(),
				Status:    f.GetStatus(),
				Additions: f.GetAdditions(),
				Deletions: f.GetDeletions(),
				Patch:     f.GetPatch(),
			})
		}
	}

	if comments, cresp, cerr := g.api.Issues.ListComments(ctx, owner, name, number, &github.IssueListCommentsOptions{PerPage: 50}); cerr == nil {
		g.recordRate(cresp)
		for _, c := range comments {
			if c == nil {
				continue
			}
			detail.Comments = append(detail.Comments, PRComment{
				ID:        c.GetID(),
				Author:    c.GetUser().GetLogin(),
				Body:      c.GetBody(),
				CreatedAt: c.GetCreatedAt().Time,
			})
		}
	}

	if reviews, rresp, rerr := g.api.PullRequests.ListReviews(ctx, owner, name, number, &github.ListOptions{PerPage: 50}); rerr == nil {
		g.recordRate(rresp)
		approvedBy := map[string]bool{}
		for _, rv := range reviews {
			if rv == nil || rv.GetUser() == nil {
				continue
			}
			user := rv.GetUser().GetLogin()
			switch rv.GetState() {
			case "APPROVED":
				approvedBy[user] = true
			case "CHANGES_REQUESTED", "DISMISSED":
				delete(approvedBy, user)
			}
		}
		detail.Approvals = len(approvedBy)
	}

	if detail.SourceBranch != "" {
		if pipes, perr := g.ListPipelines(ctx, repo, detail.SourceBranch); perr == nil && len(pipes) > 0 {
			detail.Pipelines = pipes
			detail.PipelineStatus = pipes[0].Status
		}
	}
	return detail, nil
}

func (g *githubClient) CreatePullRequest(ctx context.Context, repo string, in CreatePRInput) (PullRequest, error) {
	owner, name, err := splitGitHubRepo(repo)
	if err != nil {
		return PullRequest{}, err
	}
	newPR := &github.NewPullRequest{
		Title: new(strings.TrimSpace(in.Title)),
		Head:  new(strings.TrimSpace(in.SourceBranch)),
		Base:  new(strings.TrimSpace(in.TargetBranch)),
		Body:  new(in.Description),
		Draft: new(in.Draft),
	}
	p, resp, err := g.api.PullRequests.Create(ctx, owner, name, newPR)
	g.recordRate(resp)
	if err != nil {
		return PullRequest{}, g.wrapErr("create pull request", err)
	}
	if len(in.Labels) > 0 {
		_, _, _ = g.api.Issues.AddLabelsToIssue(ctx, owner, name, p.GetNumber(), in.Labels)
	}
	if len(in.Reviewers) > 0 {
		_, _, _ = g.api.PullRequests.RequestReviewers(ctx, owner, name, p.GetNumber(), github.ReviewersRequest{Reviewers: in.Reviewers})
	}
	return mapGitHubPR(repo, p), nil
}

func (g *githubClient) UpdatePullRequest(ctx context.Context, repo string, number int, in UpdatePRInput) (PullRequest, error) {
	owner, name, err := splitGitHubRepo(repo)
	if err != nil {
		return PullRequest{}, err
	}
	edit := &github.PullRequest{
		Title: in.Title,
		Body:  in.Description,
		Draft: in.Draft,
	}
	if in.TargetBranch != nil && strings.TrimSpace(*in.TargetBranch) != "" {
		edit.Base = &github.PullRequestBranch{Ref: in.TargetBranch}
	}
	p, resp, err := g.api.PullRequests.Edit(ctx, owner, name, number, edit)
	g.recordRate(resp)
	if err != nil {
		return PullRequest{}, g.wrapErr("update pull request", err)
	}
	if in.SetLabels {
		_, _, _ = g.api.Issues.ReplaceLabelsForIssue(ctx, owner, name, number, in.Labels)
	}
	return mapGitHubPR(repo, p), nil
}

func (g *githubClient) ApprovePullRequest(ctx context.Context, repo string, number int) error {
	owner, name, err := splitGitHubRepo(repo)
	if err != nil {
		return err
	}
	_, resp, err := g.api.PullRequests.CreateReview(ctx, owner, name, number, &github.PullRequestReviewRequest{
		Event: new("APPROVE"),
	})
	g.recordRate(resp)
	return g.wrapErr("approve pull request", err)
}

func (g *githubClient) MergePullRequest(ctx context.Context, repo string, number int, in MergePRInput) error {
	owner, name, err := splitGitHubRepo(repo)
	if err != nil {
		return err
	}
	method := string(in.Method)
	if method == "" {
		method = string(MergeMethodMerge)
	}
	opts := &github.PullRequestOptions{
		MergeMethod: method,
		CommitTitle: strings.TrimSpace(in.CommitTitle),
	}
	_, resp, err := g.api.PullRequests.Merge(ctx, owner, name, number, "", opts)
	g.recordRate(resp)
	return g.wrapErr("merge pull request", err)
}

func (g *githubClient) ClosePullRequest(ctx context.Context, repo string, number int) error {
	owner, name, err := splitGitHubRepo(repo)
	if err != nil {
		return err
	}
	_, resp, err := g.api.PullRequests.Edit(ctx, owner, name, number, &github.PullRequest{
		State: new("closed"),
	})
	g.recordRate(resp)
	return g.wrapErr("close pull request", err)
}

func (g *githubClient) ListPipelines(ctx context.Context, repo, ref string) ([]Pipeline, error) {
	owner, name, err := splitGitHubRepo(repo)
	if err != nil {
		return nil, err
	}
	opts := &github.ListWorkflowRunsOptions{
		Branch:  strings.TrimSpace(ref),
		PerPage: 25,
	}
	runs, resp, err := g.api.Actions.ListRepositoryWorkflowRuns(ctx, owner, name, opts)
	g.recordRate(resp)
	if err != nil {
		return nil, g.wrapErr("list workflow runs", err)
	}
	out := make([]Pipeline, 0, len(runs.WorkflowRuns))
	for _, r := range runs.WorkflowRuns {
		if r == nil {
			continue
		}
		dur := 0
		if !r.GetRunStartedAt().IsZero() && !r.GetUpdatedAt().IsZero() && r.GetUpdatedAt().After(r.GetRunStartedAt().Time) {
			dur = int(r.GetUpdatedAt().Sub(r.GetRunStartedAt().Time).Seconds())
		}
		out = append(out, Pipeline{
			ID:          r.GetID(),
			IID:         int64(r.GetRunNumber()),
			Name:        r.GetName(),
			Ref:         r.GetHeadBranch(),
			SHA:         shortSHA(r.GetHeadSHA()),
			Status:      normalizeGitHubRunStatus(r.GetStatus(), r.GetConclusion()),
			Source:      r.GetEvent(),
			Author:      r.GetActor().GetLogin(),
			WebURL:      r.GetHTMLURL(),
			CreatedAt:   r.GetCreatedAt().Time,
			UpdatedAt:   r.GetUpdatedAt().Time,
			DurationSec: dur,
		})
	}
	return out, nil
}

func (g *githubClient) GetPipelineJobs(ctx context.Context, repo string, pipelineID int64) ([]Job, error) {
	owner, name, err := splitGitHubRepo(repo)
	if err != nil {
		return nil, err
	}
	jobs, resp, err := g.api.Actions.ListWorkflowJobs(ctx, owner, name, pipelineID, &github.ListWorkflowJobsOptions{
		Filter:  "latest",
		PerPage: 100,
	})
	g.recordRate(resp)
	if err != nil {
		return nil, g.wrapErr("list workflow jobs", err)
	}
	out := make([]Job, 0, len(jobs.Jobs))
	for _, j := range jobs.Jobs {
		if j == nil {
			continue
		}
		dur := 0
		if !j.GetStartedAt().IsZero() && !j.GetCompletedAt().IsZero() && j.GetCompletedAt().After(j.GetStartedAt().Time) {
			dur = int(j.GetCompletedAt().Sub(j.GetStartedAt().Time).Seconds())
		}
		out = append(out, Job{
			ID:          j.GetID(),
			PipelineID:  pipelineID,
			Name:        j.GetName(),
			Stage:       "jobs",
			Status:      normalizeGitHubRunStatus(j.GetStatus(), j.GetConclusion()),
			DurationSec: dur,
			WebURL:      j.GetHTMLURL(),
			Runner:      j.GetRunnerName(),
			StartedAt:   j.GetStartedAt().Time,
			FinishedAt:  j.GetCompletedAt().Time,
		})
	}
	return out, nil
}

func (g *githubClient) StreamJobLog(ctx context.Context, repo string, jobID int64, onChunk func([]byte)) error {
	owner, name, err := splitGitHubRepo(repo)
	if err != nil {
		return err
	}
	logURL, resp, err := g.api.Actions.GetWorkflowJobLogs(ctx, owner, name, jobID, 2)
	g.recordRate(resp)
	if err != nil {
		return g.wrapErr("get job logs URL", err)
	}
	if logURL == nil {
		return errors.New("github job logs URL is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, logURL.String(), nil)
	if err != nil {
		return g.wrapErr("build job logs request", err)
	}
	// Copy client without auth header because GitHub redirects to pre-signed blob URLs.
	dlClient := *g.httpClient
	dlClient.Timeout = 45 * time.Second
	dlResp, err := dlClient.Do(req)
	if err != nil {
		return g.wrapErr("download job logs", err)
	}
	defer func() { _ = dlResp.Body.Close() }()
	if dlResp.StatusCode >= 400 {
		return fmt.Errorf("github download job logs: HTTP %d", dlResp.StatusCode)
	}
	return streamBounded(dlResp.Body, MaxJobLogBytes, onChunk)
}

func (g *githubClient) RetryJob(ctx context.Context, repo string, jobID int64) error {
	owner, name, err := splitGitHubRepo(repo)
	if err != nil {
		return err
	}
	resp, err := g.api.Actions.RerunJobByID(ctx, owner, name, jobID)
	g.recordRate(resp)
	if _, ok := errors.AsType[*github.AcceptedError](err); ok {
		return nil
	}
	return g.wrapErr("rerun job", err)
}

func (g *githubClient) CancelPipeline(ctx context.Context, repo string, pipelineID int64) error {
	owner, name, err := splitGitHubRepo(repo)
	if err != nil {
		return err
	}
	resp, err := g.api.Actions.CancelWorkflowRunByID(ctx, owner, name, pipelineID)
	g.recordRate(resp)
	if _, ok := errors.AsType[*github.AcceptedError](err); ok {
		return nil
	}
	return g.wrapErr("cancel workflow run", err)
}

func (g *githubClient) TriggerManualJob(ctx context.Context, repo string, jobID int64) error {
	// GitHub Actions does not have per-job manual play like GitLab CI; fall back to rerunning the job.
	return g.RetryJob(ctx, repo, jobID)
}

func mapGitHubPR(repo string, p *github.PullRequest) PullRequest {
	state := p.GetState()
	if p.GetMerged() || !p.GetMergedAt().IsZero() {
		state = "merged"
	}
	pr := PullRequest{
		ID:            p.GetID(),
		Number:        p.GetNumber(),
		RepoFullName:  repo,
		Title:         p.GetTitle(),
		Description:   p.GetBody(),
		State:         state,
		Draft:         p.GetDraft(),
		Author:        p.GetUser().GetLogin(),
		SourceBranch:  p.GetHead().GetRef(),
		TargetBranch:  p.GetBase().GetRef(),
		WebURL:        p.GetHTMLURL(),
		UpdatedAt:     p.GetUpdatedAt().Time,
		Additions:     p.GetAdditions(),
		Deletions:     p.GetDeletions(),
		ChangedFiles:  p.GetChangedFiles(),
		Mergeable:     p.GetMergeable(),
		CommentsCount: p.GetComments(),
	}
	for _, rv := range p.RequestedReviewers {
		if rv != nil && rv.GetLogin() != "" {
			pr.Reviewers = append(pr.Reviewers, rv.GetLogin())
		}
	}
	for _, lbl := range p.Labels {
		if lbl != nil && lbl.GetName() != "" {
			pr.Labels = append(pr.Labels, lbl.GetName())
		}
	}
	return pr
}

func splitGitHubRepo(fullName string) (owner, repo string, err error) {
	clean := strings.Trim(strings.TrimSuffix(strings.TrimSpace(fullName), ".git"), "/")
	owner, repo, ok := strings.Cut(clean, "/")
	if !ok || owner == "" || repo == "" || strings.Contains(repo, "/") {
		return "", "", fmt.Errorf("invalid GitHub repository %q (expected owner/repo)", fullName)
	}
	return owner, repo, nil
}

func githubRepoFromAPIURL(apiURL string) string {
	const marker = "/repos/"
	if _, rest, ok := strings.Cut(apiURL, marker); ok {
		return strings.Trim(rest, "/")
	}
	return ""
}

func normalizeGitHubRunStatus(status, conclusion string) string {
	switch strings.ToLower(status) {
	case "queued", "waiting", "pending", "requested":
		return StatusPending
	case "in_progress":
		return StatusRunning
	case "completed":
		switch strings.ToLower(conclusion) {
		case "success", "neutral":
			return StatusSuccess
		case "failure", "timed_out", "startup_failure":
			return StatusFailed
		case "cancelled":
			return StatusCanceled
		case "skipped":
			return StatusSkipped
		case "action_required":
			return StatusManual
		}
	}
	return StatusUnknown
}

func shortSHA(sha string) string {
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}

func streamBounded(r io.Reader, limit int64, onChunk func([]byte)) error {
	lr := io.LimitReader(r, limit)
	buf := make([]byte, 16*1024)
	for {
		n, err := lr.Read(buf)
		if n > 0 && onChunk != nil {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			onChunk(chunk)
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
