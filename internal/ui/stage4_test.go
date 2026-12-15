package ui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/proposals"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

func TestStage4MCP20AndProfiles(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	for _, loc := range []string{"en", "ru"} {
		locale := loc
		i18n.SetLocaleFunc(func() string { return locale })

		for _, size := range [][2]int{{1280, 820}, {1000, 680}} {
			snap := aiSnapshot()
			snap.MCP = append(snap.MCP,
				inventory.MCPServer{
					Name:            "postgres",
					Agent:           "claude",
					Transport:       "stdio",
					Command:         "hearth",
					Args:            []string{"env", "exec", "--secret", "PGPASSWORD", "--", "npx", "pg-mcp"},
					KeychainSecrets: []string{"PGPASSWORD"},
					File:            "/home/u/.claude.json",
				},
				inventory.MCPServer{
					Name:      "stripe",
					Agent:     "claude",
					Transport: "stdio",
					Command:   "npx",
					Args:      []string{"-y", "@stripe/mcp"},
					Env:       []string{"STRIPE_API_KEY"},
					PlainEnv:  []string{"STRIPE_API_KEY"},
					File:      "/home/u/.claude.json",
				},
			)

			a := NewApp()
			a.Snapshot = snap
			a.HearthExecutable = filepath.Join(t.TempDir(), "hearth")
			a.MCPBridgeActive = true
			a.KeychainAvailable = func() bool { return true }
			a.BuildKeychainSecretPlan = func(_ inventory.MCPServer, _ func(string) string, done func(ops.Plan, error)) {
				done(ops.Plan{Title: "Move secrets to Keychain"}, nil)
			}
			a.MCPProfiles = []store.MCPProfile{
				{ID: "backend", Name: "Backend", Servers: []string{"hearth", "postgres"}},
			}
			a.DatabaseProfiles = []store.DatabaseProfile{
				{ID: "db1", Name: "local-pg", Engine: "postgres", Host: "127.0.0.1", Port: 5432, AllowMCP: true},
			}
			a.MCPActivity = []proposals.MCPActivityEntry{
				{
					Timestamp:  time.Unix(1_000_000, 0).Unix(),
					Client:     "claude-code",
					Tool:       "db_query",
					Target:     "local-pg",
					Status:     "ok",
					Summary:    "12 rows",
					DurationMS: 18,
				},
			}
			a.mcpChosen = "\x00hearth"

			var savedSettings bool
			a.OnSettings = func() { savedSettings = true }

			tt := ui.NewTester(a.View, float32(size[0]), float32(size[1]))
			a.NotifyAll()
			tt.Frame()
			a.OpenMCP()
			tt.Frame()

			hasTexts(t, tt,
				"hearth",
				strings.ToUpper(locales.McpBuiltinSection()),
				locales.McpProfileBarLabel(),
				locales.McpProfileAll(),
				strings.ToUpper(locales.McpCapabilitiesHeader()),
				locales.McpCapDiagnosticsTitle(),
				locales.McpCapLogsTitle(),
				locales.McpCapDockerTitle(),
				locales.McpCapKubernetesTitle(),
				locales.McpCapDatabasesTitle(),
				locales.McpCapProposalsTitle(),
				strings.ToUpper(locales.McpActivityHeader()),
				"db_query · local-pg",
				locales.McpKeychainTag(),
			)

			// Switch to "stripe" server to verify Move to Keychain action renders.
			a.mcpChosen = "\x00stripe"
			a.NotifyAll()
			tt.Frame()
			hasTexts(t, tt, "STRIPE_API_KEY", locales.McpMoveToKeychain())

			// Switch back to hearth and open + Profile modal.
			a.mcpChosen = "\x00hearth"
			a.NotifyAll()
			tt.Frame()
			if err := tt.Click(locales.McpProfileNew()); err != nil {
				t.Fatalf("[%s %dx%d] click + Profile: %v", locale, size[0], size[1], err)
			}
			tt.Frame()
			hasTexts(t, tt, locales.McpProfileModalTitle(), locales.McpProfileNameLabel())

			// Close modal and toggle Hearth MCP kill-switch.
			a.mcpProfileDlg.open = false
			a.NotifyAll()
			tt.Frame()
			a.HearthMCP.SetEnabled(false)
			a.OnSettings()
			a.NotifyAll()
			tt.Frame()
			if !savedSettings {
				t.Fatalf("[%s] expected OnSettings to be called", locale)
			}
			hasTexts(t, tt, locales.McpDisabledLabel())
		}
	}
}

func TestStage4DatabaseMCPAllowAndProposal(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	for _, loc := range []string{"en", "ru"} {
		locale := loc
		i18n.SetLocaleFunc(func() string { return locale })

		for _, size := range [][2]int{{1280, 820}, {1000, 680}} {
			a := NewApp()
			a.Snapshot = aiSnapshot()
			prof := store.DatabaseProfile{
				ID:       "pg-prod",
				Name:     "prod-main",
				Engine:   "postgres",
				Host:     "db.prod.internal",
				Port:     5432,
				DBName:   "app",
				Env:      "prod",
				ReadOnly: true,
				AllowMCP: true,
			}
			a.DatabaseProfiles = []store.DatabaseProfile{prof}

			// 1. Verify connection modal shows Allow MCP (read-only) + amber warning for prod/non-local.
			tt := ui.NewTester(a.View, float32(size[0]), float32(size[1]))
			a.NotifyAll()
			tt.Frame()
			a.openConnDialog(prof, true)
			tt.Frame()
			hasTexts(t, tt, locales.DbAllowMCPLabel(), locales.DbAllowMCPProdWarn(locales.DbEnvProd()))
			a.dbConnDlg.open = false

			// 2. Verify OpenProposedDBQuery opens draft SQL tab with MCP · RO pill and preview,
			// WITHOUT auto-executing the proposed mutation SQL.
			var executedQueries []string
			var reportedID string
			var reportedStatus proposals.ProposalStatus
			a.OpenDatabaseSession = func(p store.DatabaseProfile, _ dbview.Credentials, done func(uint64, dbview.ServerOverview, []dbview.SchemaInfo, []dbview.TableInfo, error)) {
				done(7, dbview.ServerOverview{Engine: dbview.EnginePostgres, CurrentDatabase: p.DBName, CurrentSchema: "public"}, []dbview.SchemaInfo{{Name: "public", TableCount: 1}}, []dbview.TableInfo{{Schema: "public", Name: "users", Kind: "table"}}, nil)
			}
			a.RunDBQuery = func(_ uint64, sql string, _ bool, done func(dbview.QueryResult, error)) {
				executedQueries = append(executedQueries, sql)
				done(dbview.QueryResult{
					Columns: []string{"id", "status"},
					Rows:    [][]dbview.CellValue{{{Text: "42"}, {Text: "active"}}},
				}, nil)
			}
			a.OnProposalUpdate = func(id string, status proposals.ProposalStatus, _ string) {
				reportedID = id
				reportedStatus = status
			}

			proposedMutation := "UPDATE users SET status = 'vacation' WHERE id = 42;"
			previewSelect := "SELECT id, status FROM users WHERE id = 42;"
			err := a.OpenProposedDBQuery("prop-99", proposals.Request{
				Kind:       proposals.KindDBQuery,
				Profile:    "pg-prod",
				SQL:        proposedMutation,
				PreviewSQL: previewSelect,
				Title:      "update_vacation.sql",
				Reason:     "Mark user 42 on vacation",
				Client:     "Claude Code",
			})
			if err != nil {
				t.Fatalf("[%s] OpenProposedDBQuery: %v", locale, err)
			}
			tt.Frame()

			// Proposed mutation SQL MUST NOT have executed automatically; only read-only preview SELECT ran.
			if len(executedQueries) != 1 || executedQueries[0] != previewSelect {
				t.Fatalf("[%s] expected only preview SELECT to run, got %v", locale, executedQueries)
			}
			hasTexts(t, tt,
				locales.DbEnvProdRO(),
				"+1",
				"update_vacation.sql",
				"Mark user 42 on vacation",
				locales.DbProposalPreviewTag(),
				locales.DbProposalDismiss(),
				locales.DbProposalEditHint(),
			)
			// Clicking the right-aligned header status pill reveals MCP · RO in its popover.
			if err := tt.Click(locales.DbEnvProdRO()); err != nil {
				t.Fatalf("[%s] click DB status pill: %v", locale, err)
			}
			tt.Frame()
			hasTexts(t, tt, locales.DbMCPRoPill())
			a.dbView.statusOpen = false
			a.NotifyAll()
			tt.Frame()

			// Dismiss reports StatusRejected back to the bridge.
			if err := tt.Click(locales.DbProposalDismiss()); err != nil {
				t.Fatalf("[%s] click Dismiss: %v", locale, err)
			}
			tt.Frame()
			if reportedID != "prop-99" || reportedStatus != proposals.StatusRejected {
				t.Fatalf("[%s] expected proposal prop-99 rejected, got id=%q status=%q", locale, reportedID, reportedStatus)
			}

			// Refuses profiles without AllowMCP.
			a.DatabaseProfiles = append(a.DatabaseProfiles, store.DatabaseProfile{
				ID: "pg-no-mcp", Name: "private", Engine: "postgres", AllowMCP: false,
			})
			if err := a.OpenProposedDBQuery("prop-100", proposals.Request{
				Kind: proposals.KindDBQuery, Profile: "pg-no-mcp", SQL: "SELECT 1;",
			}); err == nil {
				t.Fatalf("[%s] expected error for profile without AllowMCP", locale)
			}
		}
	}
}

func TestStage4TrayPopoverAndCmdK(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	for _, loc := range []string{"en", "ru"} {
		locale := loc
		i18n.SetLocaleFunc(func() string { return locale })

		a := NewApp()
		a.Snapshot = aiSnapshot()
		a.Projects = []projects.Project{{Dir: "/work/hearth"}}
		a.MCPProfiles = []store.MCPProfile{
			{ID: "backend", Name: "Backend", Servers: []string{"hearth", "github"}},
			{ID: "minimal", Name: "Minimal", Servers: []string{"hearth"}},
		}
		a.ActiveMCPProfile = "backend"
		a.RadarSessions = []inventory.ActiveAgentSession{
			{
				Agent:        "claude",
				Status:       inventory.AgentStatusWaiting,
				Cwd:          "/work/hearth-wt",
				ProjectName:  "hearth",
				ProjectDir:   "/work/hearth",
				Branch:       "feat/mcp-2",
				WorktreePath: "/work/hearth-wt",
				CostUSD:      0.55,
				UpdatedAt:    time.Unix(1_000_000, 0),
			},
		}
		a.PendingMCPCount = 1
		a.PendingMCPProposal = &PendingMCPBanner{
			ID:     "prop-7",
			Client: "Claude Code",
			Tool:   "propose_db_query",
			Target: "local-pg",
		}

		var switchedProfile string
		var openedProposal bool
		var openedTermDir string
		tt := ui.NewTester(func() {
			a.TrayPopoverView(func() TrayPopoverActions {
				return TrayPopoverActions{
					DockerContext:       "colima",
					DockerContexts:      []string{"colima"},
					KubeContext:         "kind-dev",
					KubeContexts:        []string{"kind-dev"},
					MCPProfiles:         a.MCPProfiles,
					ActiveMCPProfile:    a.ActiveMCPProfile,
					OnSwitchMCPProfile:  func(id string) { switchedProfile = id },
					OnOpenMCPProposal:   func() { openedProposal = true },
					OnOpenAgentTerminal: func(dir string) { openedTermDir = dir },
					OnRefresh:           func() {},
					OnOpenHearth:        func() {},
					OnOpenSettings:      func() {},
				}
			})
		}, trayPopoverWidth, trayPopoverMaxHeight)
		tt.Frame()

		hasTexts(t, tt,
			locales.TrayAgentsHeaderBadge(1),
			locales.TrayMcpHeaderBadge(a.activeMCPServerCount()),
			locales.TrayMcpProposalTitle("Claude Code"),
			"propose_db_query · local-pg",
			"Claude Code · hearth",
			"feat/mcp-2",
		)

		// Click MCP proposal banner review button.
		if err := tt.Click(locales.TrayMcpProposalOpen()); err != nil {
			t.Fatalf("[%s] click Review: %v", locale, err)
		}
		tt.Frame()
		if !openedProposal {
			t.Fatalf("[%s] expected OnOpenMCPProposal callback", locale)
		}

		// Click agent terminal button.
		if err := tt.Click(locales.ProjectOpenTerminal()); err != nil {
			t.Fatalf("[%s] click agent terminal: %v", locale, err)
		}
		tt.Frame()
		if openedTermDir != "/work/hearth-wt" {
			t.Fatalf("[%s] expected terminal dir /work/hearth-wt, got %q", locale, openedTermDir)
		}

		// Switch MCP profile via Contexts picker.
		if err := tt.Click(locales.TrayMcpProfileLabel() + ": Backend"); err != nil {
			t.Fatalf("[%s] click MCP profile picker: %v", locale, err)
		}
		tt.Frame()
		if err := chooseDrawnMenuItem(tt, "Minimal"); err != nil {
			t.Fatalf("[%s] choose Minimal profile: %v", locale, err)
		}
		tt.Frame()
		if switchedProfile != "minimal" {
			t.Fatalf("[%s] expected switched MCP profile minimal, got %q", locale, switchedProfile)
		}

		// Verify Cmd+K search index includes MCP profile switching entries.
		items := a.searchIndexAt(time.Unix(1_000_000, 0))
		foundProfileCmd := false
		for _, it := range items {
			if it.id == "mcp-profile:backend" && it.group == "MCP" && strings.Contains(it.title, "Backend") {
				foundProfileCmd = true
				break
			}
		}
		if !foundProfileCmd {
			t.Fatalf("[%s] expected MCP profile switch entry in Cmd+K search index", locale)
		}
	}
}

func TestStage4KubeAllowMCPToggle(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	for _, loc := range []string{"en", "ru"} {
		locale := loc
		i18n.SetLocaleFunc(func() string { return locale })

		for _, size := range [][2]int{{1280, 820}, {1000, 680}} {
			a := kubeApp()
			var saved int
			a.OnSettings = func() { saved++ }
			a.router.Push(kubePage)

			tt := ui.NewTester(a.View, float32(size[0]), float32(size[1]))
			a.NotifyAll()
			tt.Advance(time.Second)

			if tt.HasText(locales.DbMCPRoPill()) {
				t.Fatalf("[%s %dx%d] unexpected MCP · RO pill before opt-in", locale, size[0], size[1])
			}
			if err := tt.Click(locales.MoreActions()); err != nil {
				t.Fatalf("[%s %dx%d] click more actions: %v", locale, size[0], size[1], err)
			}
			if err := chooseDrawnMenuItem(tt, locales.KubeContextAllowMCP()); err != nil {
				t.Fatalf("[%s %dx%d] choose Allow MCP: %v", locale, size[0], size[1], err)
			}
			tt.Advance(time.Second)

			if !a.HearthMCP.IsKubeContextAllowed("kind-dev") || saved != 1 || a.allowedMCPKubeCount() != 1 {
				t.Fatalf("[%s %dx%d] Allow MCP did not persist: allowed=%v saved=%d count=%d", locale, size[0], size[1], a.HearthMCP.AllowedKubeContexts, saved, a.allowedMCPKubeCount())
			}
			hasTexts(t, tt, locales.DbMCPRoPill())

			if err := tt.Click(locales.MoreActions()); err != nil {
				t.Fatalf("[%s %dx%d] click more actions again: %v", locale, size[0], size[1], err)
			}
			if err := chooseDrawnMenuItem(tt, locales.KubeContextRevokeMCP()); err != nil {
				t.Fatalf("[%s %dx%d] choose Revoke MCP: %v", locale, size[0], size[1], err)
			}
			tt.Advance(time.Second)

			if a.HearthMCP.IsKubeContextAllowed("kind-dev") || saved != 2 || a.allowedMCPKubeCount() != 0 {
				t.Fatalf("[%s %dx%d] Revoke MCP did not persist: allowed=%v saved=%d count=%d", locale, size[0], size[1], a.HearthMCP.AllowedKubeContexts, saved, a.allowedMCPKubeCount())
			}
		}
	}
}
