// Package forge provides unified on-demand GitHub and GitLab API clients for
// pull/merge requests, groups/orgs, repositories, CI pipelines, and job logs.
//
// No calls are ever made during background machine discovery: every request is
// explicitly initiated by the user and honors custom corporate CAs and OS proxy
// settings. Tokens are never logged or leaked into error strings.
package forge

import (
	"context"
	"time"
)

// Provider kind constants mirror store.ForgeKind* without creating a cycle.
const (
	KindGitHub = "github"
	KindGitLab = "gitlab"
)

// Pipeline/job status normalized across GitHub Actions and GitLab CI.
const (
	StatusSuccess  = "success"
	StatusFailed   = "failed"
	StatusRunning  = "running"
	StatusPending  = "pending"
	StatusCanceled = "canceled"
	StatusManual   = "manual"
	StatusSkipped  = "skipped"
	StatusUnknown  = "unknown"
)

// MergeMethod specifies how a PR/MR is merged.
type MergeMethod string

const (
	MergeMethodMerge  MergeMethod = "merge"
	MergeMethodSquash MergeMethod = "squash"
	MergeMethodRebase MergeMethod = "rebase"
)

// User is the authenticated account on a forge host.
type User struct {
	Username  string
	Name      string
	AvatarURL string
	WebURL    string
}

// Group is a GitHub organization, GitLab group/subgroup, or personal namespace.
type Group struct {
	ID        int64
	Path      string
	FullPath  string
	Name      string
	ParentID  int64
	Kind      string // "org", "group", "personal"
	RepoCount int
}

// Repo is one repository/project accessible on a forge host.
type Repo struct {
	ID                 int64
	FullName           string // e.g. "owner/repo" or "group/subgroup/repo"
	Name               string
	GroupPath          string
	DefaultBranch      string
	Description        string
	WebURL             string
	CloneURL           string
	SSHURL             string
	Private            bool
	Language           string
	OpenPRCount        int
	LastPipelineStatus string
	UpdatedAt          time.Time
}

// PullRequest is a GitHub Pull Request or GitLab Merge Request.
type PullRequest struct {
	ID                int64
	Number            int // GitHub PR number or GitLab MR IID
	RepoFullName      string
	Title             string
	Description       string
	State             string // "open", "merged", "closed"
	Draft             bool
	Author            string
	SourceBranch      string
	TargetBranch      string
	WebURL            string
	UpdatedAt         time.Time
	PipelineStatus    string
	HeadPipelineID    int64
	Approvals         int
	RequiredApprovals int
	ApprovedByMe      bool
	Reviewers         []string
	Labels            []string
	Additions         int
	Deletions         int
	ChangedFiles      int
	Mergeable         bool
	CommentsCount     int
}

// PRFile is one changed file and its unified diff hunk inside a PR/MR.
type PRFile struct {
	Path      string
	OldPath   string
	Status    string // "added", "modified", "removed", "renamed"
	Additions int
	Deletions int
	Patch     string
}

// PRComment is a general conversation note on a PR/MR.
type PRComment struct {
	ID        int64
	Author    string
	Body      string
	CreatedAt time.Time
	System    bool
}

// PRDetail bundles full PR/MR metadata with changed files, comments, and recent pipelines.
type PRDetail struct {
	PullRequest
	Files     []PRFile
	Comments  []PRComment
	Pipelines []Pipeline
}

// PRFilter filters repository PR/MR lists.
type PRFilter struct {
	State  string // "open" (default), "merged", "closed", "all"
	Scope  string // "all" (default), "authored", "review_requested"
	Branch string
	Query  string
}

// CreatePRInput creates a new PR/MR.
type CreatePRInput struct {
	Title        string
	Description  string
	SourceBranch string
	TargetBranch string
	Draft        bool
	Reviewers    []string
	Labels       []string
}

// UpdatePRInput edits an existing PR/MR.
type UpdatePRInput struct {
	Title        *string
	Description  *string
	Draft        *bool
	TargetBranch *string
	Labels       []string
	SetLabels    bool
}

// MergePRInput controls how a PR/MR is merged.
type MergePRInput struct {
	Method             MergeMethod
	DeleteSourceBranch bool
	CommitTitle        string
}

// Pipeline is a GitHub Actions workflow run or GitLab CI pipeline.
type Pipeline struct {
	ID          int64
	IID         int64
	Name        string
	Ref         string
	SHA         string
	Status      string
	Source      string
	Author      string
	WebURL      string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	DurationSec int
}

// Job is one execution unit inside a pipeline/workflow run.
type Job struct {
	ID           int64
	PipelineID   int64
	Name         string
	Stage        string
	Status       string
	AllowFailure bool
	Manual       bool
	DurationSec  int
	WebURL       string
	Runner       string
	StartedAt    time.Time
	FinishedAt   time.Time
}

// RateLimit reports the latest API rate-limit metadata when provided by the host.
type RateLimit struct {
	Limit     int
	Remaining int
	ResetAt   time.Time
}

// Inbox holds the user's authored and review-requested open PRs/MRs.
type Inbox struct {
	Authored        []PullRequest
	ReviewRequested []PullRequest
}

// Client is the unified provider interface implemented by GitHub and GitLab adapters.
type Client interface {
	Kind() string
	BaseURL() string
	CurrentUser(ctx context.Context) (User, error)
	ListInbox(ctx context.Context) (Inbox, error)
	ListGroups(ctx context.Context) ([]Group, error)
	ListRepos(ctx context.Context, groupPath, query string) ([]Repo, error)
	ListPullRequests(ctx context.Context, repo string, filter PRFilter) ([]PullRequest, error)
	GetPullRequest(ctx context.Context, repo string, number int) (PRDetail, error)
	CreatePullRequest(ctx context.Context, repo string, in CreatePRInput) (PullRequest, error)
	UpdatePullRequest(ctx context.Context, repo string, number int, in UpdatePRInput) (PullRequest, error)
	ApprovePullRequest(ctx context.Context, repo string, number int) error
	MergePullRequest(ctx context.Context, repo string, number int, in MergePRInput) error
	ClosePullRequest(ctx context.Context, repo string, number int) error
	ListPipelines(ctx context.Context, repo, ref string) ([]Pipeline, error)
	GetPipelineJobs(ctx context.Context, repo string, pipelineID int64) ([]Job, error)
	StreamJobLog(ctx context.Context, repo string, jobID int64, onChunk func([]byte)) error
	RetryJob(ctx context.Context, repo string, jobID int64) error
	CancelPipeline(ctx context.Context, repo string, pipelineID int64) error
	TriggerManualJob(ctx context.Context, repo string, jobID int64) error
	RateLimit() RateLimit
}
