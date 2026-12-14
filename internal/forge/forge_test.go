package forge

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/secretstore"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func TestParseRemoteURL(t *testing.T) {
	cases := []struct {
		raw       string
		wantOK    bool
		wantHost  string
		wantRepo  string
		wantCanon string
	}{
		{
			raw:       "git@github.com:Blinks44/hearth.git",
			wantOK:    true,
			wantHost:  "github.com",
			wantRepo:  "Blinks44/hearth",
			wantCanon: "github.com/blinks44/hearth",
		},
		{
			raw:       "https://user:secret@gitlab.company.ru/platform/payments/payments-api.git",
			wantOK:    true,
			wantHost:  "gitlab.company.ru",
			wantRepo:  "platform/payments/payments-api",
			wantCanon: "gitlab.company.ru/platform/payments/payments-api",
		},
		{
			raw:       "ssh://git@gitlab.company.ru:2222/platform/billing-core.git",
			wantOK:    true,
			wantHost:  "gitlab.company.ru",
			wantRepo:  "platform/billing-core",
			wantCanon: "gitlab.company.ru/platform/billing-core",
		},
		{
			raw:       "github.com/owner/repo",
			wantOK:    true,
			wantHost:  "github.com",
			wantRepo:  "owner/repo",
			wantCanon: "github.com/owner/repo",
		},
		{
			raw:    "not-a-remote",
			wantOK: false,
		},
	}

	for _, tc := range cases {
		got, ok := ParseRemoteURL(tc.raw)
		if ok != tc.wantOK {
			t.Errorf("ParseRemoteURL(%q) ok = %v, want %v", tc.raw, ok, tc.wantOK)
			continue
		}
		if !ok {
			continue
		}
		if got.Host != tc.wantHost || got.RepoPath != tc.wantRepo || got.Canonical != tc.wantCanon {
			t.Errorf("ParseRemoteURL(%q) = %+v, want host=%q repo=%q canon=%q", tc.raw, got, tc.wantHost, tc.wantRepo, tc.wantCanon)
		}
	}
}

func TestMatchProjectRemote(t *testing.T) {
	hosts := []store.ForgeHost{
		{ID: "corp-gl", Kind: KindGitLab, BaseURL: "https://git.corp.local", Username: "sergey", AuthMode: store.ForgeAuthToken},
	}
	m, ok := MatchProjectRemote("git@git.corp.local:team/service.git", hosts)
	if !ok || !m.Connected || m.Kind != KindGitLab || m.Host.ID != "corp-gl" || m.Remote.RepoPath != "team/service" {
		t.Fatalf("unexpected match for connected self-hosted: ok=%v %+v", ok, m)
	}

	m2, ok := MatchProjectRemote("https://github.com/org/app.git", hosts)
	if !ok || m2.Connected || m2.Kind != KindGitHub || m2.Remote.RepoPath != "org/app" {
		t.Fatalf("unexpected fallback match for github.com: ok=%v %+v", ok, m2)
	}
}

func TestSanitizeErrorRedactsToken(t *testing.T) {
	secret := "glpat-super-secret-token-123456"
	err := SanitizeError(http.ErrAbortHandler, secret)
	if !errors.Is(err, http.ErrAbortHandler) {
		t.Fatalf("unrelated error should pass through unchanged")
	}
	leaked := &fakeErr{msg: "GET https://gitlab.local failed with " + secret + " in header"}
	clean := SanitizeError(leaked, secret)
	if strings.Contains(clean.Error(), secret) {
		t.Fatalf("token leaked in sanitized error: %v", clean)
	}
	if !strings.Contains(clean.Error(), "[REDACTED]") {
		t.Fatalf("expected [REDACTED] marker in %v", clean)
	}
}

type fakeErr struct{ msg string }

func (e *fakeErr) Error() string { return e.msg }

func TestGitHubClientAdapter(t *testing.T) {
	const token = "ghp_testtoken1234567890"
	var mux http.ServeMux
	var srvURL string

	mux.HandleFunc("/api/v3/user", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("X-RateLimit-Limit", "5000")
		w.Header().Set("X-RateLimit-Remaining", "4999")
		_ = json.NewEncoder(w).Encode(map[string]any{"login": "sergey", "name": "Sergey"})
	})
	mux.HandleFunc("/api/v3/search/issues", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		num := 11
		if strings.Contains(q, "review-requested") {
			num = 22
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"total_count": 1,
			"items": []map[string]any{{
				"id":             num * 10,
				"number":         num,
				"title":          "PR from search",
				"state":          "open",
				"repository_url": srvURL + "/api/v3/repos/acme/app",
				"user":           map[string]any{"login": "alice"},
			}},
		})
	})
	mux.HandleFunc("/api/v3/user/orgs", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 7, "login": "acme"}})
	})
	mux.HandleFunc("/api/v3/orgs/acme/repos", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"id":             101,
			"name":           "app",
			"full_name":      "acme/app",
			"default_branch": "main",
			"owner":          map[string]any{"login": "acme"},
			"clone_url":      "https://github.com/acme/app.git",
			"language":       "Go",
		}})
	})
	mux.HandleFunc("/api/v3/repos/acme/app/pulls", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 99, "number": 42, "title": "New feature", "state": "open",
				"head": map[string]any{"ref": "feat/x"}, "base": map[string]any{"ref": "main"},
			})
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"id": 50, "number": 11, "title": "Fix bug", "state": "open",
			"user": map[string]any{"login": "sergey"},
			"head": map[string]any{"ref": "fix/bug"}, "base": map[string]any{"ref": "main"},
		}})
	})
	mux.HandleFunc("/api/v3/repos/acme/app/pulls/11", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": 50, "number": 11, "title": "Fix bug", "state": "open", "additions": 10, "deletions": 2, "changed_files": 1,
			"user": map[string]any{"login": "sergey"},
			"head": map[string]any{"ref": "fix/bug"}, "base": map[string]any{"ref": "main"},
		})
	})
	mux.HandleFunc("/api/v3/repos/acme/app/pulls/11/files", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"filename": "main.go", "status": "modified", "additions": 10, "deletions": 2, "patch": "@@ -1 +1 @@\n-old\n+new\n",
		}})
	})
	mux.HandleFunc("/api/v3/repos/acme/app/issues/11/comments", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"id": 1, "body": "LGTM", "user": map[string]any{"login": "bob"},
		}})
	})
	mux.HandleFunc("/api/v3/repos/acme/app/pulls/11/reviews", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 2, "state": "APPROVED"})
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 1, "state": "APPROVED", "user": map[string]any{"login": "bob"}}})
	})
	mux.HandleFunc("/api/v3/repos/acme/app/pulls/11/merge", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"merged": true})
	})
	mux.HandleFunc("/api/v3/repos/acme/app/actions/runs", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"workflow_runs": []map[string]any{{
				"id": 700, "run_number": 9, "name": "CI", "head_branch": "fix/bug",
				"head_sha": "abcdef123456", "status": "completed", "conclusion": "failure",
			}},
		})
	})
	mux.HandleFunc("/api/v3/repos/acme/app/actions/runs/700/jobs", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jobs": []map[string]any{{
				"id": 701, "name": "test", "status": "completed", "conclusion": "failure",
			}},
		})
	})
	mux.HandleFunc("/api/v3/repos/acme/app/actions/jobs/701/logs", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srvURL+"/blob/job-701.log", http.StatusFound)
	})
	mux.HandleFunc("/blob/job-701.log", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("line1\nERROR: boom\n"))
	})
	mux.HandleFunc("/api/v3/repos/acme/app/actions/jobs/701/rerun", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("/api/v3/repos/acme/app/actions/runs/700/cancel", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})

	srv := httptest.NewServer(&mux)
	defer srv.Close()
	srvURL = srv.URL

	client, err := NewClient(store.ForgeHost{
		ID:      "gh-test",
		Kind:    KindGitHub,
		BaseURL: srv.URL + "/api/v3",
	}, token)
	if err != nil {
		t.Fatalf("NewClient github: %v", err)
	}
	ctx := context.Background()

	u, err := client.CurrentUser(ctx)
	if err != nil || u.Username != "sergey" {
		t.Fatalf("CurrentUser = %+v, err=%v", u, err)
	}
	if rl := client.RateLimit(); rl.Limit != 5000 || rl.Remaining != 4999 {
		t.Fatalf("unexpected rate limit: %+v", rl)
	}

	inbox, err := client.ListInbox(ctx)
	if err != nil || len(inbox.Authored) != 1 || len(inbox.ReviewRequested) != 1 || inbox.Authored[0].RepoFullName != "acme/app" {
		t.Fatalf("ListInbox = %+v, err=%v", inbox, err)
	}

	groups, err := client.ListGroups(ctx)
	if err != nil || len(groups) != 2 {
		t.Fatalf("ListGroups = %+v, err=%v", groups, err)
	}

	repos, err := client.ListRepos(ctx, "acme", "app")
	if err != nil || len(repos) != 1 || repos[0].FullName != "acme/app" {
		t.Fatalf("ListRepos = %+v, err=%v", repos, err)
	}

	detail, err := client.GetPullRequest(ctx, "acme/app", 11)
	if err != nil || len(detail.Files) != 1 || len(detail.Comments) != 1 || detail.Approvals != 1 || detail.PipelineStatus != StatusFailed {
		t.Fatalf("GetPullRequest = %+v, err=%v", detail, err)
	}

	if err := client.ApprovePullRequest(ctx, "acme/app", 11); err != nil {
		t.Fatalf("ApprovePullRequest: %v", err)
	}
	if err := client.MergePullRequest(ctx, "acme/app", 11, MergePRInput{Method: MergeMethodSquash}); err != nil {
		t.Fatalf("MergePullRequest: %v", err)
	}

	jobs, err := client.GetPipelineJobs(ctx, "acme/app", 700)
	if err != nil || len(jobs) != 1 || jobs[0].Status != StatusFailed {
		t.Fatalf("GetPipelineJobs = %+v, err=%v", jobs, err)
	}

	var logBuf strings.Builder
	if err := client.StreamJobLog(ctx, "acme/app", 701, func(b []byte) { logBuf.Write(b) }); err != nil {
		t.Fatalf("StreamJobLog: %v", err)
	}
	if !strings.Contains(logBuf.String(), "ERROR: boom") {
		t.Fatalf("unexpected job log: %q", logBuf.String())
	}
	if err := client.RetryJob(ctx, "acme/app", 701); err != nil {
		t.Fatalf("RetryJob: %v", err)
	}
	if err := client.CancelPipeline(ctx, "acme/app", 700); err != nil {
		t.Fatalf("CancelPipeline: %v", err)
	}
}

func TestGitLabClientWithCustomTLSCA(t *testing.T) {
	const token = "glpat-custom-ca-secret-999"
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/user", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"username": "s.vrenev", "name": "Sergey"})
	})
	mux.HandleFunc("/api/v4/groups", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"id": 10, "path": "platform", "full_path": "platform", "name": "Platform", "parent_id": 0},
			{"id": 11, "path": "payments", "full_path": "platform/payments", "name": "Payments", "parent_id": 10},
		})
	})
	mux.HandleFunc("/api/v4/groups/platform/projects", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"id": 55, "name": "payments-api", "path_with_namespace": "platform/payments/payments-api",
			"default_branch": "main", "http_url_to_repo": "https://gitlab.local/platform/payments/payments-api.git",
			"namespace": map[string]any{"full_path": "platform/payments"},
		}})
	})
	mux.HandleFunc("/api/v4/projects/platform%2Fpayments%2Fpayments-api/merge_requests", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"id": 1001, "iid": 418, "title": "Idempotency", "state": "opened",
			"source_branch": "feat/idemp", "target_branch": "main",
			"author": map[string]any{"username": "m.ivanov"},
		}})
	})
	mux.HandleFunc("/api/v4/projects/platform%2Fpayments%2Fpayments-api/pipelines", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"id": 98421, "iid": 12, "ref": "feat/idemp", "sha": "a3f91c200000", "status": "failed",
		}})
	})
	mux.HandleFunc("/api/v4/projects/platform%2Fpayments%2Fpayments-api/pipelines/98421/jobs", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"id": 5001, "name": "integration-tests", "stage": "test", "status": "failed", "duration": 124.5},
			{"id": 5002, "name": "deploy-prod", "stage": "deploy", "status": "manual"},
		})
	})
	mux.HandleFunc("/api/v4/projects/platform%2Fpayments%2Fpayments-api/jobs/5001/trace", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("\x1b[31mFAIL: TestStripe\x1b[0m\n"))
	})
	mux.HandleFunc("/api/v4/projects/platform%2Fpayments%2Fpayments-api/jobs/5002/play", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 5002, "status": "pending"})
	})

	srv := httptest.NewTLSServer(mux)
	defer srv.Close()

	caFile := filepath.Join(t.TempDir(), "corp-ca.pem")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(caFile, certPEM, 0o600); err != nil {
		t.Fatalf("write ca pem: %v", err)
	}

	client, err := NewClient(store.ForgeHost{
		ID:        "gl-corp",
		Kind:      KindGitLab,
		BaseURL:   srv.URL,
		TLSCAPath: caFile,
	}, token)
	if err != nil {
		t.Fatalf("NewClient gitlab: %v", err)
	}
	ctx := context.Background()

	u, err := client.CurrentUser(ctx)
	if err != nil || u.Username != "s.vrenev" {
		t.Fatalf("CurrentUser = %+v, err=%v", u, err)
	}
	groups, err := client.ListGroups(ctx)
	if err != nil || len(groups) != 3 {
		t.Fatalf("ListGroups = %+v, err=%v", groups, err)
	}
	repos, err := client.ListRepos(ctx, "platform", "")
	if err != nil || len(repos) != 1 || repos[0].FullName != "platform/payments/payments-api" {
		t.Fatalf("ListRepos = %+v, err=%v", repos, err)
	}
	jobs, err := client.GetPipelineJobs(ctx, "platform/payments/payments-api", 98421)
	if err != nil || len(jobs) != 2 || !jobs[1].Manual || !IsProductionJobName(jobs[1].Name, jobs[1].Stage) {
		t.Fatalf("GetPipelineJobs = %+v, err=%v", jobs, err)
	}
	var trace strings.Builder
	if err := client.StreamJobLog(ctx, "platform/payments/payments-api", 5001, func(b []byte) { trace.Write(b) }); err != nil {
		t.Fatalf("StreamJobLog: %v", err)
	}
	if !strings.Contains(trace.String(), "FAIL: TestStripe") {
		t.Fatalf("unexpected trace: %q", trace.String())
	}
	if err := client.TriggerManualJob(ctx, "platform/payments/payments-api", 5002); err != nil {
		t.Fatalf("TriggerManualJob: %v", err)
	}
}

type fakeRunner struct {
	out string
	err error
}

func (f fakeRunner) Run(_ context.Context, _ run.Cmd) (run.Result, error) {
	if f.err != nil {
		return run.Result{ExitCode: 1}, f.err
	}
	return run.Result{Stdout: []byte(f.out), ExitCode: 0}, nil
}

func TestTokenSourceModes(t *testing.T) {
	mgr := secretstore.NewManager(nil)
	hostTok := store.ForgeHost{ID: "h1", Kind: KindGitLab, BaseURL: "https://gitlab.local", AuthMode: store.ForgeAuthToken}
	_, _ = mgr.Set(hostTok.TokenSecretKey(), "pat-123", false)

	ts := TokenSource{
		Secrets: mgr,
		Runner:  fakeRunner{out: "cli-token-456\n"},
		Env:     sysenv.Env{},
	}
	got, err := ts.ResolveToken(context.Background(), hostTok)
	if err != nil || got != "pat-123" {
		t.Fatalf("ResolveToken(token) = %q, %v", got, err)
	}
	gotGH, err := ts.ResolveToken(context.Background(), store.ForgeHost{ID: "h2", Kind: KindGitHub, BaseURL: "https://github.com", AuthMode: store.ForgeAuthGH})
	if err != nil || gotGH != "cli-token-456" {
		t.Fatalf("ResolveToken(gh) = %q, %v", gotGH, err)
	}
	gotGL, err := ts.ResolveToken(context.Background(), store.ForgeHost{ID: "h3", Kind: KindGitLab, BaseURL: "https://gitlab.com", AuthMode: store.ForgeAuthGLab})
	if err != nil || gotGL != "cli-token-456" {
		t.Fatalf("ResolveToken(glab) = %q, %v", gotGL, err)
	}
}

func TestStripGitLabLogMarkersAndResolveAssetURL(t *testing.T) {
	raw := "section_end:1797250361:cleanup_file_variables\x1b[0KERROR: Job failed: exit code 1"
	got := StripGitLabLogMarkers(raw)
	if strings.Contains(got, "section_end:") || !strings.Contains(got, "ERROR: Job failed") {
		t.Fatalf("StripGitLabLogMarkers = %q", got)
	}

	host := store.ForgeHost{Kind: KindGitLab, BaseURL: "https://gitlab.example.com"}
	if u := ResolveAssetURL(host, "digital/planeta", "/uploads/abc/img.png"); u != "https://gitlab.example.com/digital/planeta/uploads/abc/img.png" {
		t.Fatalf("ResolveAssetURL relative = %q", u)
	}
	if u := ResolveAssetURL(host, "digital/planeta", "https://cdn.example.com/a.png"); u != "https://cdn.example.com/a.png" {
		t.Fatalf("ResolveAssetURL absolute = %q", u)
	}
}
