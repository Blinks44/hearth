package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/forge"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

func forgeTestApp() *App {
	a := NewApp()
	a.Home = home
	gitCopy := inventory.Installation{
		Tool: "git", Version: "2.49.0", Path: "/opt/homebrew/bin/git", OnPath: 1, InGUI: 1,
		Source: inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew"},
	}
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Unix(1_000_000, 0),
		Tools: []inventory.ToolState{{
			Tool:          "git",
			Installations: []inventory.Installation{gitCopy},
			Git: &inventory.GitState{
				GitHub: &inventory.GitHubCLI{Path: "/opt/homebrew/bin/gh", Version: "2.68.0", Hosts: []inventory.GitHubHost{{Host: "github.com", User: "devuser"}}},
				GitLab: &inventory.GitLabCLI{Path: "/opt/homebrew/bin/glab", Version: "1.53.0", Hosts: []inventory.GitLabHost{{Host: "gitlab.company.ru", User: "s.vrenev"}}},
			},
		}},
	}
	a.ForgeHosts = []store.ForgeHost{{
		ID:            "gitlab-company",
		Kind:          store.ForgeKindGitLab,
		Name:          "GitLab · Company",
		BaseURL:       "https://gitlab.company.ru",
		Username:      "s.vrenev",
		AuthMode:      store.ForgeAuthToken,
		RememberToken: true,
		TLSCAPath:     "/etc/ssl/corp-ca.pem",
	}}
	a.Projects = []projects.Project{{
		Dir: home + "/dev/payments-api",
		Git: &projects.GitInfo{
			Branch:    "feat/redis-metrics",
			Remote:    "gitlab.company.ru/platform/payments-api",
			RemoteURL: "https://gitlab.company.ru/platform/payments-api",
		},
	}}
	a.ForgeLoadInbox = func(_ store.ForgeHost, done func(forge.Inbox, error)) {
		done(forge.Inbox{
			ReviewRequested: []forge.PullRequest{{
				ID: 1, Number: 418, RepoFullName: "platform/payments-api",
				Title: "feat: idempotency keys for stripe webhooks", State: "open",
				Author: "m.ivanov", SourceBranch: "feat/idempotency", TargetBranch: "main",
				PipelineStatus: forge.StatusSuccess, UpdatedAt: time.Unix(1_000_000, 0).Add(-15 * time.Minute),
			}},
			Authored: []forge.PullRequest{{
				ID: 2, Number: 421, RepoFullName: "platform/payments-api",
				Title: "feat: add Redis Streams consumer metrics", State: "open",
				Author: "s.vrenev", SourceBranch: "feat/redis-metrics", TargetBranch: "main",
				PipelineStatus: forge.StatusFailed, UpdatedAt: time.Unix(1_000_000, 0).Add(-30 * time.Minute),
			}},
		}, nil)
	}
	a.ForgeLoadGroups = func(_ store.ForgeHost, done func([]forge.Group, error)) {
		done([]forge.Group{
			{ID: 10, Path: "platform", FullPath: "platform", Name: "platform", Kind: "group"},
			{ID: 11, Path: "payments", FullPath: "platform/payments", Name: "payments", ParentID: 10, Kind: "group"},
		}, nil)
	}
	a.ForgeLoadRepos = func(_ store.ForgeHost, _, _ string, done func([]forge.Repo, error)) {
		done([]forge.Repo{
			{ID: 100, Name: "payments-api", FullName: "platform/payments-api", GroupPath: "platform", DefaultBranch: "main", Language: "Go"},
			{ID: 101, Name: "auth-gateway", FullName: "platform/auth-gateway", GroupPath: "platform", DefaultBranch: "main", Language: "Rust", CloneURL: "https://gitlab.company.ru/platform/auth-gateway.git"},
		}, nil)
	}
	a.ForgeLoadPRs = func(_ store.ForgeHost, repo string, _ forge.PRFilter, done func([]forge.PullRequest, error)) {
		done([]forge.PullRequest{
			{ID: 2, Number: 421, RepoFullName: repo, Title: "feat: add Redis Streams consumer metrics", State: "open", Author: "s.vrenev", SourceBranch: "feat/redis-metrics", TargetBranch: "main", PipelineStatus: forge.StatusSuccess},
			{ID: 1, Number: 418, RepoFullName: repo, Title: "feat: idempotency keys for stripe webhooks", State: "open", Author: "m.ivanov", SourceBranch: "feat/idempotency", TargetBranch: "main", PipelineStatus: forge.StatusSuccess},
		}, nil)
	}
	a.ForgeLoadPRDetail = func(_ store.ForgeHost, repo string, num int, done func(forge.PRDetail, error)) {
		done(forge.PRDetail{
			ID: 1, Number: num, RepoFullName: repo, Title: "feat: idempotency keys for stripe webhooks",
			Description: "Adds Redis-backed idempotency key checks.", State: "open", Author: "m.ivanov",
			SourceBranch: "feat/idempotency", TargetBranch: "main", PipelineStatus: forge.StatusSuccess,
			Approvals: 1, RequiredApprovals: 2, Additions: 48, Deletions: 12,
			Files: []forge.PRFile{{
				Path: "internal/webhook/idempotency.go", Status: "modified", Additions: 48, Deletions: 12,
				Patch: "@@ -1,2 +1,3 @@\n-old\n+new\n",
			}},
			Comments: []forge.PRComment{{ID: 9, Author: "a.petrova", Body: "Looks clean!"}},
		}, nil)
	}
	a.ForgeLoadPipelines = func(_ store.ForgeHost, _, _ string, done func([]forge.Pipeline, error)) {
		done([]forge.Pipeline{{
			ID: 98421, IID: 12, Name: "#98421", Ref: "feat/idempotency", SHA: "a3f91c2", Status: forge.StatusFailed,
		}}, nil)
	}
	a.ForgeLoadPipelineJobs = func(_ store.ForgeHost, _ string, pipeID int64, done func([]forge.Job, error)) {
		done([]forge.Job{
			{ID: 5001, PipelineID: pipeID, Name: "integration-tests", Stage: "test", Status: forge.StatusFailed, DurationSec: 124, Runner: "runner-k8s-03"},
			{ID: 5002, PipelineID: pipeID, Name: "deploy-prod", Stage: "deploy", Status: forge.StatusManual, Manual: true},
		}, nil)
	}
	a.ForgeStreamJobLog = func(_ store.ForgeHost, _ string, _ int64, _ bool, onLines func([]kube.LogLine), onDone func(error)) func() {
		onLines([]kube.LogLine{
			containerlog.ParseLine("00:01 $ go test ./...", containerlog.LevelNone),
			containerlog.ParseLine("\x1b[31mERROR: Job failed: exit code 1\x1b[0m", containerlog.LevelNone),
		})
		onDone(nil)
		return func() {}
	}
	return a
}

func TestForgeGitSectionAndConnectDetectedCLI(t *testing.T) {
	a := forgeTestApp()
	a.router.Push(gitPage)
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)

	hasTexts(t, tt, locales.ForgeSectionTitle(), "GitLab · Company", "Keychain · Corp CA", "github.com")
	if err := tt.Click(locales.ForgeConnectDetected()); err != nil {
		t.Fatalf("click connect detected gh: %v", err)
	}
	tt.Advance(200 * time.Millisecond)
	if len(a.ForgeHosts) != 2 {
		t.Fatalf("expected 2 connected hosts after connecting gh, got %d", len(a.ForgeHosts))
	}
	if a.router.Path() != forgeHostPage {
		t.Fatalf("expected navigation to %s, got %s", forgeHostPage, a.router.Path())
	}
}

func TestForgeHostInboxGroupsAndNarrowLayout(t *testing.T) {
	a := forgeTestApp()
	a.openForgeHost("gitlab-company")

	for _, size := range [][2]int{{1280, 820}, {1000, 680}} {
		tt := ui.NewTester(a.View, float32(size[0]), float32(size[1]))
		tt.Advance(250 * time.Millisecond)
		hasTexts(t, tt, locales.ForgeReviewRequested(), "feat: idempotency keys for stripe webhooks", "feat: add Redis Streams consumer metrics")

		if err := tt.Click(locales.ForgeTabGroupsRepos()); err != nil {
			t.Fatalf("switch to groups & repos (%vx%v): %v", size[0], size[1], err)
		}
		tt.Advance(250 * time.Millisecond)
		hasTexts(t, tt, "payments-api", "auth-gateway", locales.ForgeOpenProject(), locales.ForgeCloneRepo())

		// Switch back to Inbox for next size pass.
		_ = tt.Click(locales.ForgeTabInbox())
		tt.Advance(100 * time.Millisecond)
	}
}

func TestForgeRepoMutationsRequireConfirmationAndProdWarning(t *testing.T) {
	a := forgeTestApp()
	mergedCalled := false
	manualCalled := false
	a.ForgeMergePR = func(_ store.ForgeHost, _ string, _ int, _ forge.MergePRInput, done func(error)) {
		mergedCalled = true
		done(nil)
	}
	a.ForgeTriggerManualJob = func(_ store.ForgeHost, _ string, _ int64, done func(error)) {
		manualCalled = true
		done(nil)
	}

	a.openForgeRepo("gitlab-company", "platform/payments-api", "prs", 418)
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(250 * time.Millisecond)

	hasTexts(t, tt, "feat: idempotency keys for stripe webhooks", "Adds Redis-backed idempotency key checks.")

	// Clicking Merge opens confirmation dialog with target host/repo/branch; must NOT merge immediately.
	if err := tt.Click(locales.ForgeMerge()); err != nil {
		t.Fatalf("click Merge: %v", err)
	}
	tt.Advance(150 * time.Millisecond)
	if mergedCalled {
		t.Fatal("Merge executed without explicit confirmation")
	}
	if !a.forge.confirm.open || a.forge.confirm.kind != forgeConfirmMerge {
		t.Fatalf("expected merge confirm dialog open, got %+v", a.forge.confirm)
	}
	hasTexts(t, tt, locales.ForgeConfirmTitle(), "gitlab.company.ru · platform/payments-api")

	// Cancel closes dialog without mutating.
	if err := tt.Click(locales.Cancel()); err != nil {
		t.Fatalf("cancel confirm dialog: %v", err)
	}
	tt.Advance(100 * time.Millisecond)
	if mergedCalled {
		t.Fatal("Merge should not run after Cancel")
	}

	// Pipelines tab: loads jobs, opens failed job ANSI log on click, and shows prod warning before triggering deploy-prod.
	if err := tt.Click(locales.ForgeTabPipelines()); err != nil {
		t.Fatalf("click Pipelines tab: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	hasTexts(t, tt, "integration-tests", "deploy-prod")
	if err := tt.Click("integration-tests"); err != nil {
		t.Fatalf("click integration-tests job: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	hasTexts(t, tt, "ERROR: Job failed: exit code 1")

	if err := tt.Click(locales.ForgeJobTrigger()); err != nil {
		t.Fatalf("click Run manual job: %v", err)
	}
	tt.Advance(150 * time.Millisecond)
	if manualCalled {
		t.Fatal("Manual deploy job executed without confirmation")
	}
	if !a.forge.confirm.open || !a.forge.confirm.isProd {
		t.Fatalf("expected prod warning on deploy-prod confirm dialog: %+v", a.forge.confirm)
	}
	hasTexts(t, tt, locales.ForgeConfirmProdWarning())
}

func TestForgeProjectTabAndPaletteAndAllLocales(t *testing.T) {
	a := forgeTestApp()
	a.OpenProject(home + "/dev/payments-api")

	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(150 * time.Millisecond)
	if err := tt.Click("GitLab"); err != nil {
		t.Fatalf("click GitLab project tab: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	hasTexts(t, tt, "GitLab", "feat: add Redis Streams consumer metrics")

	// Palette search finds connected host and open PRs/MRs.
	idx := a.searchIndex()
	foundHost, foundPR := false, false
	for _, r := range idx {
		if r.id == "forge-host:gitlab-company" {
			foundHost = true
		}
		if r.id == "forge-pr:gitlab-company:platform/payments-api:421" {
			foundPR = true
		}
	}
	if !foundHost || !foundPR {
		t.Fatalf("expected forge host and PR in command palette index: foundHost=%v foundPR=%v", foundHost, foundPR)
	}

	// Smoke-check all 6 locales on narrow 1000x680 Repo View without panics.
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a.openForgeRepo("gitlab-company", "platform/payments-api", "prs", 418)
	for _, loc := range []string{"en", "ru", "de", "es", "fr", "zh-Hans"} {
		l := loc
		i18n.SetLocaleFunc(func() string { return l })
		narrowTT := ui.NewTester(a.View, 1000, 680)
		narrowTT.Advance(150 * time.Millisecond)
		if !narrowTT.HasText("feat: idempotency keys for stripe webhooks") {
			t.Fatalf("locale %s failed to render PR title on 1000x680", loc)
		}
	}
}

func TestForgeRepoTabLabelsDisambiguation(t *testing.T) {
	repos := []string{
		"digital/planeta",
		"digital/info-2.0/frontend",
		"digital/other/frontend",
		"team-a/app/api",
		"team-b/app/api",
	}
	got := forgeRepoTabLabels(repos)
	want := map[string][2]string{
		"digital/planeta":           {"", "planeta"},
		"digital/info-2.0/frontend": {"info-2.0/", "frontend"},
		"digital/other/frontend":    {"other/", "frontend"},
		"team-a/app/api":            {"team-a/app/", "api"},
		"team-b/app/api":            {"team-b/app/", "api"},
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("forgeRepoTabLabels[%q] = %q, want %q", k, got[k], w)
		}
	}
}
