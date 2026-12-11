package ui

import (
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/proposals"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

const (
	databasesPage = "/tools/databases"
	dbViewPage    = databasesPage + "/view"
)

const (
	dbFixedOverview = "overview"
	dbFixedKeys     = "keys"
	dbFixedConsole  = "console"
)

type dbTabKind int

const (
	dbTabTable dbTabKind = iota
	dbTabSQL
)

type dbFilterDraft struct {
	column string
	op     string
	value  string
}

type dbOpenTab struct {
	id    string
	kind  dbTabKind
	title string

	// Table tab state
	schema        string
	table         string
	subView       int // 0 = Data, 1 = Structure
	structure     *dbview.TableStructure
	structErr     string
	page          *dbview.PageResult
	pageErr       string
	loading       bool
	fetchSeq      uint64
	pageNum       int
	limit         int
	limitLabel    string
	sortCol       string
	sortDesc      bool
	quickSearch   string
	appliedSearch string
	searchDirtyAt time.Time
	filterOpen    bool
	filterMode    int // 0 = Visual, 1 = Raw WHERE
	filterJoin    string
	filterDrafts  []dbFilterDraft
	rawWhere      string
	appliedFlt    []dbview.Filter
	appliedRaw    string
	appliedJoin   string
	colsOpen      bool
	colsSearch    string
	hiddenCols    map[string]bool
	exportOpen    bool

	// Selection & Row Inspector
	selectedRow     int // -1 = none
	rowSel          ui.Selection[int]
	inspectorOpen   bool
	inspectorNewRow bool
	inspectorSearch string
	inspectorTab    int // 0 = All, 1 = Non-empty, 2 = Edits
	newRowValues    map[string]dbview.CellValue

	// Staged edits for this table tab
	edits        map[int]map[string]dbview.CellValue // rowIndex -> col -> new value
	deletedRows  map[int]bool
	inserts      []map[string]dbview.CellValue
	stagedBusy   bool
	stagedErr    string
	tableState   ui.ListState
	tableSort    ui.SortOrder
	rowEditCache map[string]string // "row:col" -> text binding

	// SQL tab state
	sqlText      string
	sqlEditor    *editor.State
	sqlRunning   bool
	sqlStartedAt time.Time
	sqlResult    *dbview.QueryResult
	sqlErr       string
	sqlHistOpen  bool
	sqlExportOpn bool
	sqlTable     ui.ListState
	sqlRowSel    ui.Selection[int]
	sqlSelRow    int

	// AI-proposed SQL draft state (opened via MCP propose_db_query; never auto-executed)
	proposalID       string
	proposedBy       string
	proposalReason   string
	proposalReported bool
	previewSQL       string
	previewResult    *dbview.QueryResult
	previewErr       string
	previewRunning   bool
}

func (tab *dbOpenTab) ensureSQLEditor() *editor.State {
	if tab.sqlEditor == nil {
		buf := editor.NewBuffer(tab.sqlText)
		buf.SetLanguage(editor.LanguageFor("query.sql"))
		tab.sqlEditor = &editor.State{
			Buffer:          buf,
			Font:            ui.Font{Family: FontMono, Size: 12.5},
			LineHeight:      1.5,
			GutterDigits:    2,
			SoftWrap:        true,
			NoFolding:       true,
			NoScrollPastEnd: true,
			Placeholder:     locales.DbSQLPlaceholder(),
			Label:           locales.DbSQLPlaceholder(),
		}
	}
	return tab.sqlEditor
}

func (tab *dbOpenTab) setSQLText(q string) {
	tab.sqlText = q
	buf := editor.NewBuffer(q)
	buf.SetLanguage(editor.LanguageFor("query.sql"))
	if tab.sqlEditor == nil {
		tab.ensureSQLEditor()
		return
	}
	tab.sqlEditor.Buffer = buf
}

func (tab *dbOpenTab) selectRow(row int) {
	tab.selectedRow = row
	tab.rowSel.Clear()
	if row >= 0 {
		tab.rowSel.Add(row)
	}
}

type dbRedisState struct {
	pattern      string
	typeFilter   string // "", "string", "hash", "list", "set", "zset"
	keys         []dbview.RedisKey
	cursor       uint64
	hasMore      bool
	loading      bool
	err          string
	selectedKey  string
	inspectVal   *dbview.RedisValue
	inspectLoad  bool
	inspectErr   string
	editStr      string
	editTTL      string
	newHashKey   string
	newHashVal   string
	hashEdits    map[string]string
	saving       bool
	consoleInput string
	consoleBusy  bool
	consoleLog   []dbRedisLogEntry
}

type dbRedisLogEntry struct {
	cmd string
	out string
	err string
	dur time.Duration
}

type dbViewerState struct {
	profile   store.DatabaseProfile
	sessionID uint64
	seq       uint64

	connecting bool
	connectErr string
	readOnly   bool

	overview     dbview.ServerOverview
	overviewLoad bool
	overviewErr  string

	schemas      []dbview.SchemaInfo
	activeSchema string
	tables       []dbview.TableInfo
	tablesLoad   bool
	tablesErr    string
	tablesFilter int // 0 = All, 1 = Tables, 2 = Views

	activeTab string // dbFixedOverview, dbFixedKeys, dbFixedConsole, or tab.id
	tabs      []*dbOpenTab
	nextTabNo int

	redis dbRedisState

	serverSwitchOpen bool
	dbSwitchOpen     bool
	statusOpen       bool
	quickJumpOpen    bool
	quickJumpQuery   string
	quickJumpSel     int
	quickJumpScroll  bool

	// Staged SQL review dialog state
	stagedDlgOpen bool
	stagedDlgTab  string
	stagedDlgPlan dbview.StagedPlan

	// Destructive SQL confirmation dialog state
	sqlConfirmOpen    bool
	sqlConfirmTabID   string
	sqlConfirmQuery   string
	sqlConfirmExplain bool

	// Queued AI-proposed SQL draft waiting for async connect to finish
	pendingProposal *pendingDBProposal
}

type pendingDBProposal struct {
	proposalID string
	req        proposals.Request
}

func (a *App) openDatabaseProfile(profile store.DatabaseProfile, creds dbview.Credentials) {
	a.openDatabaseProfileWithProposal(profile, creds, nil)
}

func (a *App) openDatabaseProfileWithProposal(profile store.DatabaseProfile, creds dbview.Credentials, pending *pendingDBProposal) {
	s := &a.dbView
	if s.sessionID != 0 && a.CloseDatabaseSession != nil {
		a.CloseDatabaseSession(s.sessionID)
	}
	s.seq++
	seq := s.seq
	eng := dbview.NormalizeEngine(profile.Engine)
	initialTab := dbFixedOverview
	if eng == dbview.EngineRedis {
		initialTab = dbFixedKeys
	}
	*s = dbViewerState{
		profile:         profile,
		seq:             seq,
		connecting:      true,
		readOnly:        dbview.EffectiveReadOnly(profile),
		activeTab:       initialTab,
		pendingProposal: pending,
		redis: dbRedisState{
			pattern:   "*",
			hashEdits: map[string]string{},
		},
	}
	targetPath := dbViewPage + "?id=" + url.QueryEscape(cmp.Or(profile.ID, profile.Name))
	if a.router.Path() == dbViewPage {
		a.router.Replace(targetPath)
	} else {
		a.router.Push(targetPath)
	}
	if a.OpenDatabaseSession == nil {
		s.connecting = false
		s.connectErr = "database viewer is not wired"
		if pending != nil && a.OnProposalUpdate != nil {
			a.OnProposalUpdate(pending.proposalID, proposals.StatusFailed, s.connectErr)
		}
		return
	}
	a.OpenDatabaseSession(profile, creds, func(sessionID uint64, ov dbview.ServerOverview, schemas []dbview.SchemaInfo, tables []dbview.TableInfo, err error) {
		if a.dbView.seq != seq {
			if sessionID != 0 && a.CloseDatabaseSession != nil {
				a.CloseDatabaseSession(sessionID)
			}
			return
		}
		a.dbView.connecting = false
		if err != nil {
			a.dbView.connectErr = err.Error()
			if p := a.dbView.pendingProposal; p != nil {
				a.dbView.pendingProposal = nil
				if a.OnProposalUpdate != nil {
					a.OnProposalUpdate(p.proposalID, proposals.StatusFailed, err.Error())
				}
			}
			return
		}
		a.dbView.sessionID = sessionID
		a.dbView.overview = ov
		a.dbView.schemas = schemas
		if ov.CurrentSchema != "" {
			a.dbView.activeSchema = ov.CurrentSchema
		} else if len(schemas) > 0 {
			a.dbView.activeSchema = schemas[0].Name
		}
		a.dbView.tables = tables
		if eng == dbview.EngineRedis {
			a.dbView.activeTab = dbFixedKeys
			a.scanRedisKeys(true)
			return
		}
		if p := a.dbView.pendingProposal; p != nil {
			a.dbView.pendingProposal = nil
			a.openProposedSQLTab(p.proposalID, p.req)
			return
		}
		// When a specific database (or SQLite file) was targeted and it has tables,
		// open the first table directly so the user lands on live data immediately.
		if (eng == dbview.EngineSQLite || strings.TrimSpace(profile.DBName) != "") && len(tables) > 0 {
			a.openTableTab(tables[0].Schema, tables[0].Name, nil)
		}
	})
}

// OpenProposedDBQuery opens an AI-proposed SQL draft tab in Database Viewer
// for an AllowMCP-enabled SQL profile. It NEVER executes the proposed SQL
// automatically; the user reviews, edits if desired, and runs it manually.
func (a *App) OpenProposedDBQuery(proposalID string, q proposals.Request) error {
	selector := strings.TrimSpace(q.Profile)
	if selector == "" {
		return errors.New("database profile is required")
	}
	var matched store.DatabaseProfile
	found := false
	for _, p := range a.DatabaseProfiles {
		if p.ID == selector || strings.EqualFold(p.Name, selector) {
			matched = p
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("database profile %q not found", selector)
	}
	if !matched.AllowMCP {
		return fmt.Errorf("database profile %q does not have Allow MCP enabled", matched.Name)
	}
	if dbview.NormalizeEngine(matched.Engine) == dbview.EngineRedis {
		return errors.New("propose_db_query requires a SQL database profile")
	}

	if a.dbView.sessionID != 0 && a.dbView.profile.ID == matched.ID {
		if a.router != nil && a.router.Path() != dbViewPage {
			a.router.Push(dbViewPage + "?id=" + url.QueryEscape(cmp.Or(matched.ID, matched.Name)))
		}
		a.openProposedSQLTab(proposalID, q)
		return nil
	}

	a.openDatabaseProfileWithProposal(matched, dbview.Credentials{}, &pendingDBProposal{
		proposalID: proposalID,
		req:        q,
	})
	return nil
}

func (a *App) openProposedSQLTab(proposalID string, q proposals.Request) {
	s := &a.dbView
	s.nextTabNo++
	sqlCount := 0
	for _, tab := range s.tabs {
		if tab.kind == dbTabSQL {
			sqlCount++
		}
	}
	tab := &dbOpenTab{
		id:             fmt.Sprintf("sql-prop-%d", s.nextTabNo),
		kind:           dbTabSQL,
		title:          cmp.Or(strings.TrimSpace(q.Title), fmt.Sprintf("proposal-%d.sql", sqlCount+1)),
		sqlText:        strings.TrimSpace(q.SQL),
		proposalID:     proposalID,
		proposedBy:     cmp.Or(strings.TrimSpace(q.Client), "AI agent"),
		proposalReason: strings.TrimSpace(q.Reason),
		previewSQL:     strings.TrimSpace(q.PreviewSQL),
	}
	tab.ensureSQLEditor()
	s.tabs = append(s.tabs, tab)
	s.activeTab = tab.id

	// Optional read-only preview SELECT (never executes the proposed mutation SQL).
	if tab.previewSQL != "" && s.sessionID != 0 && a.RunDBQuery != nil {
		if dbview.ClassifySQL(tab.previewSQL).Class == dbview.SQLReadOnly {
			seq := s.seq
			tab.previewRunning = true
			a.RunDBQuery(s.sessionID, tab.previewSQL, false, func(res dbview.QueryResult, err error) {
				if a.dbView.seq != seq {
					return
				}
				tab.previewRunning = false
				if err != nil {
					tab.previewErr = err.Error()
					return
				}
				tab.previewResult = &res
			})
		}
	}
}

func (a *App) findDBProfileByID(id string) (store.DatabaseProfile, bool) {
	if id == "" {
		return store.DatabaseProfile{}, false
	}
	for _, p := range a.DatabaseProfiles {
		if p.ID == id || p.Name == id {
			return p, true
		}
	}
	return store.DatabaseProfile{}, false
}

func (a *App) openDetectedDatabase(db inventory.Database, listeners []inventory.DatabaseListener) {
	port := databasePort(db, listeners)
	user := filepath.Base(a.Home)
	p, ok := dbview.ProfileFromServer(db, port, user)
	if !ok {
		return
	}
	if saved, found := a.findDBProfileByID(p.ID); found {
		p = saved
	}
	a.openDatabaseProfile(p, dbview.Credentials{})
}

func (a *App) openSQLiteDatabase(path string) {
	p := dbview.ProfileFromSQLite(path)
	a.openDatabaseProfile(p, dbview.Credentials{})
}

func (a *App) syncDatabaseSession() {
	if a.router == nil {
		return
	}
	if a.router.Path() != dbViewPage {
		if a.dbView.sessionID != 0 || a.dbView.connecting {
			a.StopDatabase()
		}
		return
	}
	if a.dbView.sessionID != 0 || a.dbView.connecting || a.dbView.connectErr != "" {
		return
	}
	// Returned to /tools/databases/view (e.g. via Back/Forward or app relaunch)
	// without an active session: reconnect saved/previous profile or fall back cleanly.
	prof, ok := a.findDBProfileByID(a.router.Query("id"))
	if !ok && a.dbView.profile.Engine != "" {
		prof = a.dbView.profile
		ok = true
	}
	if ok && a.OpenDatabaseSession != nil {
		a.openDatabaseProfile(prof, dbview.Credentials{})
		return
	}
	a.router.Replace(databasesPage)
}

// StopDatabase closes the active on-demand database session cleanly.
func (a *App) StopDatabase() {
	s := &a.dbView
	if s.sessionID != 0 && a.CloseDatabaseSession != nil {
		a.CloseDatabaseSession(s.sessionID)
	}
	s.seq++
	s.sessionID = 0
	s.connecting = false
	s.serverSwitchOpen = false
	s.dbSwitchOpen = false
	s.quickJumpOpen = false
	s.stagedDlgOpen = false
	s.sqlConfirmOpen = false
}

// evictIdleDBViewCaches drops cached table pages, structures, SQL results, and
// Redis key lists when no database session is active (e.g. while hidden in tray).
func (a *App) evictIdleDBViewCaches() {
	s := &a.dbView
	if s.sessionID != 0 || s.connecting {
		return
	}
	s.overview = dbview.ServerOverview{}
	s.schemas = nil
	s.tables = nil
	s.redis.keys = nil
	s.redis.inspectVal = nil
	s.redis.consoleLog = nil
	for _, tab := range s.tabs {
		tab.page = nil
		tab.structure = nil
		tab.sqlResult = nil
		tab.rowEditCache = nil
	}
}

func (a *App) registerDBViewShortcuts(c *ui.Context) {
	s := &a.dbView
	if a.dbConnDlg.open || a.dbBackupDlg.open || a.dbCreateDlg.open || a.dbDropDlg.open || a.dbExpandDlg.open || s.stagedDlgOpen || s.sqlConfirmOpen || (a.op != nil && a.op.open) {
		return
	}
	c.OnShortcut(ui.Cmd, ui.KeyR, a.refreshActiveDBView)
	eng := dbview.NormalizeEngine(s.profile.Engine)
	if eng != dbview.EngineRedis {
		c.OnShortcut(ui.Cmd, ui.KeyJ, func() {
			s.quickJumpOpen = !s.quickJumpOpen
			s.quickJumpQuery = ""
			s.quickJumpSel = 0
		})
		c.OnShortcut(ui.Cmd, ui.KeyT, func() {
			a.openNewSQLTab("")
		})
		c.OnShortcut(ui.Cmd, ui.KeyW, func() {
			if cur := a.activeDBTab(); cur != nil {
				a.closeDBTab(cur.id)
			}
		})
	}
	if tab := a.activeDBTab(); tab != nil && tab.kind == dbTabTable {
		if tab.subView == 0 {
			c.OnShortcut(ui.Cmd, ui.KeyF, func() {
				tab.filterOpen = !tab.filterOpen
				if tab.filterOpen && len(tab.filterDrafts) == 0 && tab.structure != nil && len(tab.structure.Columns) > 0 {
					tab.filterDrafts = []dbFilterDraft{{column: tab.structure.Columns[0].Name, op: "="}}
				}
			})
		}
		if tab.stagedCount() > 0 {
			c.OnShortcut(ui.Cmd, ui.KeyS, func() {
				a.openStagedSQLReview(tab)
			})
		}
		c.OnShortcut(0, ui.KeySpace, func() {
			if tab.selectedRow >= 0 && tab.page != nil && tab.selectedRow < len(tab.page.Rows) {
				tab.inspectorOpen = !tab.inspectorOpen
				tab.inspectorNewRow = false
			} else if tab.page != nil && len(tab.page.Rows) > 0 {
				tab.selectRow(0)
				tab.inspectorOpen = true
				tab.inspectorNewRow = false
			}
		})
	}
	c.OnShortcut(0, ui.KeyEscape, func() {
		switch {
		case s.quickJumpOpen:
			s.quickJumpOpen = false
		case s.dbSwitchOpen:
			s.dbSwitchOpen = false
		case s.serverSwitchOpen:
			s.serverSwitchOpen = false
		default:
			if tab := a.activeDBTab(); tab != nil {
				if tab.kind == dbTabSQL && tab.sqlRunning && a.CancelDBQuery != nil {
					a.CancelDBQuery(s.sessionID)
					return
				}
				if tab.kind == dbTabTable && tab.inspectorOpen {
					tab.inspectorOpen = false
					tab.inspectorNewRow = false
				}
			}
		}
	})
}

func (a *App) activeDBTab() *dbOpenTab {
	for _, tab := range a.dbView.tabs {
		if tab.id == a.dbView.activeTab {
			return tab
		}
	}
	return nil
}

func (a *App) dbViewerView(c *ui.Context) {
	s := &a.dbView
	t := c.Theme()
	eng := dbview.NormalizeEngine(s.profile.Engine)

	ui.Column(c).Fill().Children(func() {
		if s.profile.Env == string(dbview.EnvProd) {
			ui.Box(c).Height(3).Shrink(0).Background(t.Danger)
		}
		a.dbViewerHeader(c)
		if s.connecting {
			ui.Column(c).Grow(1).Padding(20, 28, 24, 28).Children(func() {
				tableSkeleton(c, locales.DbConnecting(s.profile.Name))
			})
			return
		}
		if s.connectErr != "" {
			ui.Column(c).Grow(1).Center().Gap(12).Padding(28, 36).Children(func() {
				ui.Icon(c, Icon("circle-alert")).Size(28, 28).TextColor(t.Danger)
				ui.Text(c, locales.DbConnectFailed()).FontSize(15).FontWeight(600)
				ui.Text(c, s.connectErr).Font(FontMono).FontSize(12).TextColor(t.TextMuted).MaxWidth(640).Wrap()
				ui.Row(c).Gap(8).Children(func() {
					ui.PrimaryButton(c.Key("db-retry"), locales.DbRetryConnect()).Height(controlHeight).OnClick(func() {
						a.openDatabaseProfile(s.profile, dbview.Credentials{})
					})
					ui.Button(c.Key("db-edit-conn-err"), locales.DbEditConnection()).Height(controlHeight).OnClick(func() {
						a.openConnDialog(s.profile, true)
					})
				})
			})
			return
		}
		// Match Docker & Kubernetes content rhythm: 20px top / 28px side padding,
		// pill chips sitting directly above the active view with no extra horizontal divider bar.
		ui.Column(c).Grow(1).MinHeight(0).Padding(20, 28, 20, 28).Gap(14).Children(func() {
			a.dbViewerTabStrip(c)
			if s.profile.Env == string(dbview.EnvProd) || s.readOnly {
				a.dbSessionProtectionBar(c)
			}
			ui.Column(c).Grow(1).MinHeight(0).Children(func() {
				switch s.activeTab {
				case dbFixedOverview:
					a.dbOverviewView(c)
				case dbFixedKeys:
					a.dbRedisKeysView(c)
				case dbFixedConsole:
					a.dbRedisConsoleView(c)
				default:
					if tab := a.activeDBTab(); tab != nil {
						if tab.kind == dbTabTable {
							a.dbDataTabView(c, tab)
						} else {
							a.dbSQLTabView(c, tab)
						}
					} else if eng == dbview.EngineRedis {
						a.dbRedisKeysView(c)
					} else {
						a.dbOverviewView(c)
					}
				}
			})
		})
	})
}

func (a *App) dbSessionProtectionBar(c *ui.Context) {
	s := &a.dbView
	t := c.Theme()
	pal := Colors(t)
	isProd := s.profile.Env == string(dbview.EnvProd)
	bg, ink, msg, btnLabel := pal.Subtle, t.TextMuted, locales.DbSessionReadOnly(), locales.DbUnlockWrite()
	switch {
	case isProd && s.readOnly:
		bg, ink, msg, btnLabel = pal.DangerSoft, pal.DangerText, locales.DbProdBanner(), locales.DbUnlockWrite()
	case isProd && !s.readOnly:
		bg, ink, msg, btnLabel = pal.WarningSoft, pal.WarningText, locales.DbProdUnlockedBanner(), locales.DbLockWrite()
	}
	ui.Row(c).Shrink(0).Gap(10).Padding(8, 12).Radius(10).AlignItems(ui.Center).Background(bg).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Icon(c, Icon("shield")).Size(14, 14).TextColor(ink).Shrink(0)
		ui.Text(c, msg).FontSize(12).FontWeight(500).TextColor(ink).Grow(1).MinWidth(0).SingleLine()
		ui.Button(c.Key("db-toggle-ro"), btnLabel).Height(24).Shrink(0).OnClick(func() {
			s.readOnly = !s.readOnly
			if a.SetDBReadOnly != nil && s.sessionID != 0 {
				a.SetDBReadOnly(s.sessionID, s.readOnly)
			}
		})
	})
}

func dbHeaderIconButton(c *ui.Context, key, icon, label string, onClick func()) ui.Element {
	t := c.Theme()
	btn := ui.Button(c.Key(key), "").Label(label).Tooltip(label).
		Size(controlHeight, controlHeight).Shrink(0).Padding(0)
	if onClick != nil {
		btn.OnClick(onClick)
	}
	iconCol := t.TextMuted
	if btn.Hovered() {
		iconCol = t.Text
	}
	btn.Children(func() {
		ui.Icon(c, Icon(icon)).Size(14, 14).TextColor(iconCol)
	})
	return btn
}

// dbPathButton renders a header breadcrumb segment. Parent segments share
// breadcrumbRoot's lighter weight so only the active rightmost segment stands out.
func dbPathButton(c *ui.Context, key, icon, value string, width float32, active bool) ui.Element {
	t := c.Theme()
	pal := Colors(t)
	b := ui.ButtonBase(c.Key(key)).Height(controlHeight).Padding(0, 8).Radius(8).AlignItems(ui.Center).Gap(7).Label(value)
	if width > 0 {
		b.MinWidth(0).Shrink(1)
	}
	col := t.Text.Alpha(0.82)
	weight := 500
	if active {
		col = t.Text
		weight = 600
	}
	if b.Hovered() {
		b.Background(pal.Muted)
		col = t.Text
	}
	return b.Children(func() {
		iconCol := t.TextMuted
		if active || b.Hovered() {
			iconCol = col
		}
		iconOrLogo(c, icon, 16, iconCol)
		label := ui.Text(c, value).FontSize(13.5).FontWeight(weight).TextColor(col).SingleLine().MaxWidth(260)
		if width > 0 {
			tipIfTruncated(label.MaxWidth(width).MinWidth(0).Shrink(1), value)
		}
		ui.Icon(c, Icon("chevron-down")).Size(12, 12).TextColor(pal.TextFaint)
	})
}

func (a *App) dbViewerHeader(c *ui.Context) {
	s := &a.dbView
	eng := dbview.NormalizeEngine(s.profile.Engine)
	right := float32(28)
	if bar := c.TitleBar(); bar.Right > 0 {
		right = bar.Right + 12
	}

	dbLabel := a.dbBreadcrumbLabel()
	hasDB := dbLabel != ""
	hasTables := eng != dbview.EngineRedis && s.sessionID != 0

	ui.Row(c).Height(56).Shrink(0).AlignItems(ui.Center).Gap(6).Padding(0, right, 0, 20).
		DragWindow().Children(func() {
		a.historyNav(c)
		breadcrumbRoot(c, "db-root", "lucide/database", locales.DatabasesTitle(), locales.DbBackToDatabases(), func() {
			a.router.Push(databasesPage)
		})
		pathSlash(c)

		// Server / profile switcher
		srvAnchor := dbPathButton(c, "db-server-switch", databaseKindIconKey(eng.DisplayName(), s.profile.Name), cmp.Or(s.profile.Name, eng.DisplayName()), 150, !hasDB && !hasTables)
		if srvAnchor.Clicked() {
			s.serverSwitchOpen = !s.serverSwitchOpen
		}
		styledPopover(c, srvAnchor, &s.serverSwitchOpen, func() {
			a.dbServerSwitchPopover(c)
		})

		// Database / schema breadcrumb switcher
		if hasDB {
			pathSlash(c)
			dbAnchor := dbPathButton(c, "db-schema-switch", "lucide/database", dbLabel, 145, !hasTables)
			if dbAnchor.Clicked() {
				s.dbSwitchOpen = !s.dbSwitchOpen
			}
			styledPopover(c, dbAnchor, &s.dbSwitchOpen, func() {
				a.dbDatabaseSwitchPopover(c)
			})
		}

		// Table / view breadcrumb picker (matches Kubernetes header breadcrumb hierarchy)
		if hasTables {
			pathSlash(c)
			tblAnchor := dbPathButton(c, "db-tables-picker", "lucide/layers", a.dbTablesBreadcrumbLabel(), 160, true)
			if tblAnchor.Clicked() {
				s.quickJumpOpen = !s.quickJumpOpen
				s.quickJumpQuery = ""
				s.quickJumpSel = 0
			}
			styledPopover(c, tblAnchor, &s.quickJumpOpen, func() {
				a.dbQuickJumpPopover(c)
			})
		}

		ui.Box(c).Grow(1).Height(1)

		// Single right-aligned connection status pill + details popover.
		a.dbHeaderStatus(c)

		// Clean right-side icon buttons matching Docker/K8s header: Backup & Restore + Refresh
		if eng != dbview.EngineRedis && s.sessionID != 0 {
			dbHeaderIconButton(c, "db-backup-btn", "download", locales.DbBackupBtn(), func() {
				a.openBackupDialog(s.profile, s.overview.CurrentDatabase)
			})
		}

		headerRefreshButton(c, "db-view-refresh", locales.KubeClusterRefresh(), s.overviewLoad || s.tablesLoad, false, func() {
			a.refreshActiveDBView()
		})
	})
}

func (a *App) dbTablesBreadcrumbLabel() string {
	s := &a.dbView
	if tab := a.activeDBTab(); tab != nil && tab.kind == dbTabTable && tab.table != "" {
		return tab.table
	}
	if len(s.tables) > 0 {
		return fmt.Sprintf("%s (%d)", locales.DbTabTables(), len(s.tables))
	}
	return locales.DbTabTables()
}

func (a *App) dbBreadcrumbLabel() string {
	s := &a.dbView
	eng := dbview.NormalizeEngine(s.profile.Engine)
	switch eng {
	case dbview.EngineSQLite:
		return ""
	case dbview.EngineRedis:
		return fmt.Sprintf("db%d", s.profile.RedisDB)
	default:
		db := cmp.Or(s.overview.CurrentDatabase, s.profile.DBName)
		if s.activeSchema != "" && eng == dbview.EnginePostgres && s.activeSchema != db {
			return db + " · " + s.activeSchema
		}
		return db
	}
}

func (a *App) dbHeaderStatus(c *ui.Context) {
	s := &a.dbView
	t := c.Theme()
	pal := Colors(t)

	hasTLS := s.profile.TLSMode != "" && s.profile.TLSMode != string(dbview.TLSOff)
	var details []string
	if s.profile.AllowMCP {
		details = append(details, locales.DbMCPRoPill())
	}
	if s.profile.SSHEnabled {
		details = append(details, locales.DbBadgeSSH())
	}
	if hasTLS {
		details = append(details, locales.DbBadgeTLS())
	}

	var (
		dot, bg, fg ui.Color
		primary     string
		extraCount  int
		tipParts    []string
	)
	switch s.profile.Env {
	case string(dbview.EnvProd):
		dot, bg, fg = t.Danger, pal.DangerSoft, pal.DangerText
		primary = locales.DbEnvProd()
		if s.readOnly {
			primary = locales.DbEnvProdRO()
		}
		extraCount = len(details)
		tipParts = append([]string{primary}, details...)
	case string(dbview.EnvStaging):
		dot, bg, fg = t.Warning, pal.WarningSoft, pal.WarningText
		primary = locales.DbEnvStaging()
		if s.readOnly {
			primary += " · RO"
		}
		extraCount = len(details)
		tipParts = append([]string{primary}, details...)
	default:
		if !s.readOnly && len(details) == 0 {
			return
		}
		bg, fg = pal.Subtle, t.TextMuted
		if s.readOnly {
			dot = pal.TextFaint
			primary = locales.DbEnvLocal() + " · RO"
			extraCount = len(details)
			tipParts = append([]string{primary}, details...)
		} else {
			primary = details[0]
			dot = pal.Info
			if primary == locales.DbBadgeTLS() {
				dot = t.Success
			}
			extraCount = len(details) - 1
			tipParts = append(tipParts, details...)
		}
	}

	extra := ""
	if extraCount > 0 {
		extra = "+" + strconv.Itoa(extraCount)
	}
	anchor := headerStatusPill(c, "db-header-status", dot, bg, fg, primary, extra, strings.Join(tipParts, " · "), s.statusOpen, true)
	if anchor.Clicked() {
		s.statusOpen = !s.statusOpen
	}
	styledPopover(c, anchor, &s.statusOpen, func() {
		a.dbStatusPopover(c)
	})
}

func (a *App) dbStatusPopover(c *ui.Context) {
	s := &a.dbView
	t := c.Theme()
	pal := Colors(t)
	eng := dbview.NormalizeEngine(s.profile.Engine)
	hasTLS := s.profile.TLSMode != "" && s.profile.TLSMode != string(dbview.TLSOff)

	envDot, envLabel := t.Success, locales.DbEnvLocal()
	switch s.profile.Env {
	case string(dbview.EnvProd):
		envDot, envLabel = t.Danger, locales.DbEnvProd()
	case string(dbview.EnvStaging):
		envDot, envLabel = t.Warning, locales.DbEnvStaging()
	}

	addr := profileEndpointLabel(s.profile)
	if eng == dbview.EngineSQLite {
		addr = tilde(s.profile.File, a.Home)
	}
	dsn := dbview.FormatDSN(s.profile)

	ui.Column(c).Width(308).Children(func() {
		// Popover header: connection identity
		ui.Row(c).Gap(10).Padding(10, 12).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			entityTile(c, databaseKindIconKey(eng.DisplayName(), s.profile.Name), 26)
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				clipped(c, cmp.Or(s.profile.Name, eng.DisplayName())).FontSize(13).FontWeight(600)
				clipped(c, eng.DisplayName()).FontSize(11).TextColor(pal.TextFaint)
			})
		})

		// Structured status rows
		ui.Column(c).Padding(6, 12).Gap(8).Children(func() {
			// Environment
			ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(2, 0).Children(func() {
				ui.Text(c, locales.DbConnEnvLabel()).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0)
				ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Box(c).Size(6, 6).Radius(3).Background(envDot).Shrink(0)
					ui.Text(c, envLabel).FontSize(12).FontWeight(500).SingleLine()
				})
			})
			// Endpoint address
			if addr != "" {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(2, 0).Children(func() {
					ui.Text(c, locales.PortsColAddress()).FontSize(12).TextColor(t.TextMuted).Shrink(0)
					clipped(c, addr).Font(FontMono).FontSize(11.5).TextColor(t.Text).TextAlign(ui.End).Grow(1).MinWidth(0)
				})
			}
			// Live read-only switch
			ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(2, 0).Children(func() {
				ui.Text(c, locales.DbSessionReadOnly()).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0)
				ro := s.readOnly
				sw := ui.Switch(c.Key("db-status-ro-toggle"), &ro).Label(locales.DbSessionReadOnly())
				if sw.Changed() {
					s.readOnly = ro
					if a.SetDBReadOnly != nil && s.sessionID != 0 {
						a.SetDBReadOnly(s.sessionID, s.readOnly)
					}
				}
			})
			// MCP access
			if s.profile.AllowMCP {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(2, 0).Children(func() {
					ui.Text(c, locales.DbAllowMCPLabel()).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0)
					aiTag(c, locales.DbMCPRoPill(), pal.InfoSoft, pal.InfoText).Shrink(0)
				})
			}
			// SSH tunnel
			if s.profile.SSHEnabled {
				sshTarget := s.profile.SSHHost
				if s.profile.SSHUser != "" {
					sshTarget = s.profile.SSHUser + "@" + sshTarget
				}
				ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(2, 0).Children(func() {
					ui.Text(c, locales.DbBadgeSSH()).FontSize(12).TextColor(t.TextMuted).Shrink(0)
					clipped(c, cmp.Or(sshTarget, locales.StateOn())).Font(FontMono).FontSize(11.5).TextAlign(ui.End).Grow(1).MinWidth(0)
				})
			}
			// TLS
			if hasTLS {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(2, 0).Children(func() {
					ui.Text(c, locales.DbConnTLSLabel()).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0)
					aiTag(c, s.profile.TLSMode, pal.SuccessSoft, pal.SuccessText).Shrink(0)
				})
			}
		})

		// Footer actions
		if dsn != "" || s.profile.ID != "" {
			ui.Row(c).Gap(8).Padding(8, 12).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				if dsn != "" {
					ui.Button(c.Key("db-status-copy-dsn"), locales.McpCopyURL()).Height(controlHeight).Grow(1).MinWidth(0).
						Tooltip(locales.DatabaseCopyURL()).OnClick(func() {
						c.WriteClipboard(dsn)
						c.Toast(locales.DatabaseURLCopied())
						s.statusOpen = false
					})
				}
				if s.profile.ID != "" {
					ui.Button(c.Key("db-status-edit-profile"), locales.DbOverviewEditProfile()).Height(controlHeight).Shrink(0).OnClick(func() {
						s.statusOpen = false
						a.openConnDialog(s.profile, true)
					})
				}
			})
		}
	})
}

func (a *App) dbEnvBadge(c *ui.Context, envTag string, readOnly bool) {
	t := c.Theme()
	pal := Colors(t)
	switch envTag {
	case string(dbview.EnvProd):
		label := locales.DbEnvProd()
		if readOnly {
			label = locales.DbEnvProdRO()
		}
		chip(c, t.Danger, pal.DangerSoft, pal.DangerText, label).Shrink(0)
	case string(dbview.EnvStaging):
		chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.DbEnvStaging()).Shrink(0)
	default:
		if readOnly {
			chip(c, pal.TextFaint, pal.Muted, pal.MonoText, locales.DbEnvLocal()+" · RO").Shrink(0)
		} else {
			chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.DbEnvLocal()).Shrink(0)
		}
	}
}

func profileEndpointLabel(p store.DatabaseProfile) string {
	eng := dbview.NormalizeEngine(p.Engine)
	if eng == dbview.EngineSQLite {
		return filepath.Base(p.File)
	}
	host := cmp.Or(p.Host, "localhost")
	port := p.Port
	if port <= 0 {
		port = eng.DefaultPort()
	}
	if port > 0 {
		return fmt.Sprintf("%s:%d", host, port)
	}
	return host
}

func (a *App) dbServerSwitchPopover(c *ui.Context) {
	pal := Colors(c.Theme())
	ui.Column(c).Width(280).Padding(6).Gap(2).Children(func() {
		if len(a.DatabaseProfiles) > 0 {
			ui.Text(c, locales.DbSavedConnections()).FontSize(11).FontWeight(600).TextColor(pal.TextFaint).Padding(4, 8)
			for _, p := range a.DatabaseProfiles {
				prof := p
				active := prof.ID != "" && prof.ID == a.dbView.profile.ID
				a.dbSwitchRow(c, "sw-prof:"+prof.ID, databaseKindIconKey(dbview.NormalizeEngine(prof.Engine).DisplayName(), prof.Name), prof.Name, profileEndpointLabel(prof), active, func() {
					a.dbView.serverSwitchOpen = false
					a.openDatabaseProfile(prof, dbview.Credentials{})
				})
			}
		}
		servers := inventory.DatabaseServers(a.Snapshot)
		var listeners []inventory.DatabaseListener
		if a.Snapshot != nil {
			if st, ok := a.Snapshot.Tool("databases"); ok && st.Databases != nil {
				listeners = st.Databases.Listeners
			}
		}
		if len(servers) > 0 {
			ui.Text(c, locales.DatabaseServers()).FontSize(11).FontWeight(600).TextColor(pal.TextFaint).Padding(6, 8, 2, 8)
			for i, srv := range servers {
				if srv.Status != "running" {
					continue
				}
				db := srv
				port := databasePort(db, listeners)
				label := db.Kind
				if db.Source == "docker" && db.Name != "" {
					label = db.Name
				}
				a.dbSwitchRow(c, "sw-srv:"+strconv.Itoa(i), databaseKindIconKey(db.Kind, db.Name), label, "localhost:"+port, false, func() {
					a.dbView.serverSwitchOpen = false
					a.openDetectedDatabase(db, listeners)
				})
			}
		}
		ui.Box(c).Height(1).Background(pal.Line).Margin(4, 0)
		plusActionButton(c.Key("sw-new-conn"), locales.DbNewConnection(), 28).OnClick(func() {
			a.dbView.serverSwitchOpen = false
			a.openConnDialog(store.DatabaseProfile{}, false)
		})
	})
}

// plusActionButton renders a secondary button with a vertically centered Lucide plus icon.
func plusActionButton(c *ui.Context, label string, height float32) ui.Element {
	fs := baseControlFontSize
	b := ui.Button(c, "").Height(height).Label(label).Gap(5)
	if height <= rowControlHeight {
		fs = 12
		b.Radius(6)
	}
	return b.Children(func() {
		ui.Icon(c, Icon("plus")).Size(14, 14).Shrink(0)
		ui.Text(c, label).FontSize(fs).SingleLine()
	})
}

// plusPrimaryButton renders a primary button with a vertically centered Lucide plus icon.
func plusPrimaryButton(c *ui.Context, label string, height float32) ui.Element {
	fs := baseControlFontSize
	b := ui.PrimaryButton(c, "").Height(height).Label(label).Gap(5)
	if height <= rowControlHeight {
		fs = 12
		b.Radius(6)
	}
	return b.Children(func() {
		ui.Icon(c, Icon("plus")).Size(14, 14).Shrink(0)
		ui.Text(c, label).FontSize(fs).FontWeight(500).SingleLine()
	})
}

func (a *App) dbDatabaseSwitchPopover(c *ui.Context) {
	s := &a.dbView
	pal := Colors(c.Theme())
	eng := dbview.NormalizeEngine(s.profile.Engine)
	ui.Column(c).Width(260).MaxHeight(380).Padding(6).Gap(2).Children(func() {
		ui.Text(c, locales.DbSwitchDBHeader()).FontSize(11).FontWeight(600).TextColor(pal.TextFaint).Padding(4, 8)
		ui.Scroll(c).MaxHeight(260).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				if eng == dbview.EngineRedis {
					for idx := range 16 {
						label := fmt.Sprintf("db%d", idx)
						a.dbSwitchRow(c, "sw-rdb:"+strconv.Itoa(idx), "brand/redis", label, "", s.profile.RedisDB == idx, func() {
							s.dbSwitchOpen = false
							a.switchActiveDatabase(strconv.Itoa(idx))
						})
					}
					return
				}
				for _, db := range s.overview.Databases {
					name := db.Name
					sub := ""
					if db.SizeBytes > 0 {
						sub = formatBytes(db.SizeBytes)
					}
					a.dbSwitchRow(c, "sw-db:"+name, "lucide/database", name, sub, name == s.overview.CurrentDatabase, func() {
						s.dbSwitchOpen = false
						if name != s.overview.CurrentDatabase {
							a.switchActiveDatabase(name)
						}
					})
				}
				if eng == dbview.EnginePostgres && len(s.schemas) > 1 {
					ui.Box(c).Height(1).Background(pal.Line).Margin(4, 0)
					for _, sc := range s.schemas {
						scName := sc.Name
						a.dbSwitchRow(c, "sw-sc:"+scName, "lucide/layers", scName, strconv.Itoa(sc.TableCount), scName == s.activeSchema, func() {
							s.dbSwitchOpen = false
							a.switchActiveSchema(scName)
						})
					}
				}
			})
		})
		if eng == dbview.EnginePostgres || eng == dbview.EngineMySQL || eng == dbview.EngineMariaDB {
			ui.Box(c).Height(1).Background(pal.Line).Margin(4, 0)
			plusActionButton(c.Key("sw-create-db"), locales.DbCreateDBBtn(), 28).OnClick(func() {
				s.dbSwitchOpen = false
				a.openCreateDBDialog()
			})
		}
	})
}

func (a *App) dbSwitchRow(c *ui.Context, key, iconKey, title, meta string, active bool, onClick func()) {
	t := c.Theme()
	pal := Colors(t)
	btn := ui.ButtonBase(c.Key(key)).Row().Gap(8).Padding(6, 8).Radius(6).AlignItems(ui.Center).
		Label(title).OnClick(onClick)
	if active {
		btn.Background(pal.ActiveRow)
	} else if btn.Hovered() {
		btn.Background(menuHoverBg(t))
	}
	btn.Children(func() {
		iconOrLogo(c, iconKey, 14, t.TextMuted)
		ui.Text(c, title).FontSize(12.5).FontWeight(500).Grow(1).MinWidth(0).SingleLine()
		if meta != "" {
			ui.Text(c, meta).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine().Shrink(0)
		}
		if active {
			ui.Icon(c, Icon("check")).Size(14, 14).TextColor(t.Accent).Shrink(0)
		}
	})
}

func (a *App) dbPinnedScopeKey() string {
	s := &a.dbView
	eng := dbview.NormalizeEngine(s.profile.Engine)
	dbName := cmp.Or(s.overview.CurrentDatabase, s.profile.DBName)
	if s.profile.ID != "" {
		if dbName != "" {
			return s.profile.ID + "/" + dbName
		}
		return s.profile.ID
	}
	if eng == dbview.EngineSQLite {
		return "sqlite:" + s.profile.File
	}
	host := cmp.Or(s.profile.Host, "localhost")
	port := s.profile.Port
	if port <= 0 {
		port = eng.DefaultPort()
	}
	return fmt.Sprintf("%s:%s:%d/%s", eng, host, port, dbName)
}

func dbTablePinKey(schema, name string) string {
	if schema != "" && schema != "main" {
		return schema + "." + name
	}
	return name
}

func (a *App) dbPinnedKeys() []string {
	if len(a.DBPinnedTables) == 0 {
		return nil
	}
	return a.DBPinnedTables[a.dbPinnedScopeKey()]
}

func (a *App) isDBTablePinned(schema, name string) bool {
	return slices.Contains(a.dbPinnedKeys(), dbTablePinKey(schema, name))
}

func (a *App) toggleDBTablePin(schema, name string) {
	scope := a.dbPinnedScopeKey()
	key := dbTablePinKey(schema, name)
	pinned := slices.Clone(a.DBPinnedTables[scope])
	if i := slices.Index(pinned, key); i >= 0 {
		pinned = slices.Delete(pinned, i, i+1)
	} else {
		pinned = append(pinned, key)
	}
	if len(pinned) == 0 {
		delete(a.DBPinnedTables, scope)
	} else {
		if a.DBPinnedTables == nil {
			a.DBPinnedTables = map[string][]string{}
		}
		a.DBPinnedTables[scope] = pinned
	}
	a.savePreferences()
}

func (a *App) dbSQLHistory() []string {
	if len(a.DBSQLHistory) == 0 {
		return nil
	}
	return a.DBSQLHistory[a.dbPinnedScopeKey()]
}

func (a *App) pushDBSQLHistory(q string) {
	q = strings.TrimSpace(q)
	if q == "" {
		return
	}
	scope := a.dbPinnedScopeKey()
	hist := slices.Clone(a.DBSQLHistory[scope])
	hist = slices.DeleteFunc(hist, func(prev string) bool { return prev == q })
	hist = append([]string{q}, hist...)
	if len(hist) > 25 {
		hist = hist[:25]
	}
	if a.DBSQLHistory == nil {
		a.DBSQLHistory = map[string][]string{}
	}
	a.DBSQLHistory[scope] = hist
	a.savePreferences()
}

func (a *App) clearDBSQLHistory() {
	scope := a.dbPinnedScopeKey()
	if len(a.DBSQLHistory[scope]) == 0 {
		return
	}
	delete(a.DBSQLHistory, scope)
	a.savePreferences()
}

func (a *App) dbPinnedTablesList() []dbview.TableInfo {
	keys := a.dbPinnedKeys()
	if len(keys) == 0 {
		return nil
	}
	s := &a.dbView
	byKey := make(map[string]dbview.TableInfo, len(s.tables))
	for _, tbl := range s.tables {
		byKey[dbTablePinKey(tbl.Schema, tbl.Name)] = tbl
	}
	out := make([]dbview.TableInfo, 0, len(keys))
	for _, key := range keys {
		if tbl, ok := byKey[key]; ok {
			out = append(out, tbl)
			continue
		}
		for _, tab := range s.tabs {
			if tab.kind == dbTabTable && dbTablePinKey(tab.schema, tab.table) == key {
				out = append(out, dbview.TableInfo{Schema: tab.schema, Name: tab.table, Kind: "table"})
				break
			}
		}
	}
	return out
}

// dbTablePinButton pins or unpins a table in the Database Viewer tab strip,
// matching Kubernetes' pinButton in kube_kinds.go.
func (a *App) dbTablePinButton(c *ui.Context, tbl dbview.TableInfo) {
	t := c.Theme()
	pal := Colors(t)
	pinned := a.isDBTablePinned(tbl.Schema, tbl.Name)
	label := locales.DbPinTable(tbl.Name)
	icon, color := "star", pal.TextFaint
	if pinned {
		label = locales.DbUnpinTable(tbl.Name)
		icon, color = "star-filled", t.Accent
	}
	b := ui.ButtonBase(c.Key("pin-tbl:"+tbl.Schema+"."+tbl.Name)).Size(22, 22).Radius(5).Center().
		Label(label).Tooltip(label).Shrink(0).
		OnClick(func() { a.toggleDBTablePin(tbl.Schema, tbl.Name) })
	if b.Hovered() {
		b.Background(pal.Muted)
		if !pinned {
			color = t.TextMuted
		}
	}
	b.Children(func() { ui.Icon(c, Icon(icon)).Size(14, 14).TextColor(color) })
}

// dbQuickJumpPopover is the K8s-style searchable Table & View picker anchored to
// the Tables breadcrumb in the top header (and triggered via Cmd/Ctrl+J).
func (a *App) dbQuickJumpPopover(c *ui.Context) {
	s := &a.dbView
	t := c.Theme()
	pal := Colors(t)

	tblCount, viewCount := 0, 0
	for _, item := range s.tables {
		if item.Kind == "view" || item.Kind == "materialized_view" {
			viewCount++
		} else {
			tblCount++
		}
	}
	if viewCount == 0 {
		s.tablesFilter = 0
	}

	q := strings.ToLower(strings.TrimSpace(s.quickJumpQuery))
	pinnedKeys := a.dbPinnedKeys()
	pinnedByKey := make(map[string]dbview.TableInfo, len(pinnedKeys))
	otherList := make([]dbview.TableInfo, 0, len(s.tables))
	for _, tbl := range s.tables {
		isView := tbl.Kind == "view" || tbl.Kind == "materialized_view"
		if s.tablesFilter == 1 && isView {
			continue
		}
		if s.tablesFilter == 2 && !isView {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(tbl.Name+" "+tbl.Schema), q) {
			continue
		}
		pk := dbTablePinKey(tbl.Schema, tbl.Name)
		if slices.Contains(pinnedKeys, pk) {
			pinnedByKey[pk] = tbl
		} else {
			otherList = append(otherList, tbl)
		}
	}
	pinnedList := make([]dbview.TableInfo, 0, len(pinnedByKey))
	for _, key := range pinnedKeys {
		if tbl, ok := pinnedByKey[key]; ok {
			pinnedList = append(pinnedList, tbl)
		}
	}
	ordered := make([]dbview.TableInfo, 0, len(pinnedList)+len(otherList))
	ordered = append(ordered, pinnedList...)
	ordered = append(ordered, otherList...)

	selected := max(min(s.quickJumpSel, max(len(ordered)-1, 0)), 0)
	choose := func(item dbview.TableInfo) {
		s.quickJumpOpen = false
		s.quickJumpQuery = ""
		s.quickJumpSel = 0
		a.openTableTab(item.Schema, item.Name, nil)
	}
	move := func(by int) {
		if n := len(ordered); n > 0 {
			s.quickJumpSel = (selected + by + n) % n
			s.quickJumpScroll = true
		}
	}
	renderRow := func(idx int, tbl dbview.TableInfo) {
		isView := tbl.Kind == "view" || tbl.Kind == "materialized_view"
		isOpen := slices.ContainsFunc(s.tabs, func(tb *dbOpenTab) bool {
			return tb.kind == dbTabTable && tb.schema == tbl.Schema && tb.table == tbl.Name
		})
		row := ui.ButtonBase(c.Key("qj:"+tbl.Schema+"."+tbl.Name)).Height(32).Radius(7).Padding(0, 10).Gap(8).
			AlignItems(ui.Center).Label(tbl.Name).OnClick(func() { choose(tbl) })
		if idx == selected {
			row.Background(pal.AccentSoft)
			if s.quickJumpScroll {
				row.ScrollIntoView()
				s.quickJumpScroll = false
			}
		} else if row.Hovered() {
			row.Background(menuHoverBg(t))
		}
		row.Children(func() {
			ic := "layers"
			if isView {
				ic = "eye"
			}
			icCol := t.TextMuted
			if isOpen || idx == selected {
				icCol = pal.AccentInk
			}
			ui.Icon(c, Icon(ic)).Size(14, 14).TextColor(icCol).Shrink(0)
			clipped(c, tbl.Name).Font(FontMono).FontSize(12).FontWeight(500).MinWidth(0)
			ui.Box(c).Grow(1)
			var meta []string
			if tbl.RowEstimate >= 0 {
				meta = append(meta, "~"+formatCompactInt(tbl.RowEstimate))
			}
			if tbl.SizeBytes > 0 {
				meta = append(meta, formatBytes(tbl.SizeBytes))
			}
			if len(meta) > 0 {
				ui.Text(c, strings.Join(meta, " · ")).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).SingleLine().Shrink(0)
			}
			if isOpen {
				ui.Box(c).Size(6, 6).Radius(999).Background(t.Accent).Shrink(0)
			}
			a.dbTablePinButton(c, tbl)
		})
	}

	ui.Column(c).Width(365).Padding(6).Gap(4).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(2, 2, 2, 2).Children(func() {
			ui.SearchField(c.Key("db-qj-input"), &s.quickJumpQuery).
				Placeholder(locales.DbQuickJumpPlaceholder()).Label(locales.DbQuickJumpPlaceholder()).
				Height(30).Grow(1).AutoFocus().
				OnChange(func() { s.quickJumpSel, s.quickJumpScroll = 0, true }).
				OnSubmit(func() {
					if len(ordered) > 0 {
						choose(ordered[selected])
					}
				})
			ui.Text(c, ui.ShortcutText(ui.Cmd, ui.KeyJ)).Font(FontMono).FontSize(10.5).
				TextColor(pal.TextFaint).Padding(2, 6).Radius(5).Background(pal.Muted).Shrink(0)
		})
		if viewCount > 0 {
			ui.Row(c).Padding(0, 2, 2, 2).Children(func() {
				segments(c, "db-qj-kind", &s.tablesFilter, []segment{
					{locales.DbTablesAll(), strconv.Itoa(len(s.tables))},
					{locales.DbTablesOnly(), strconv.Itoa(tblCount)},
					{locales.DbViewsOnly(), strconv.Itoa(viewCount)},
				})
			})
		}
		c.OnShortcut(0, ui.KeyDown, func() { move(1) })
		c.OnShortcut(0, ui.KeyUp, func() { move(-1) })

		if s.tablesErr != "" {
			ui.Column(c).Padding(4, 4).Children(func() { warningRow(c, s.tablesErr) })
		}

		ui.Scroll(c.Key("db-qj-list")).MaxHeight(360).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				if len(pinnedList) > 0 {
					ui.Text(c, strings.ToUpper(locales.DbTablesPinnedGroup())).FontSize(10.5).TextColor(pal.TextFaint).Margin(4, 0, 2, 10)
					for i, item := range pinnedList {
						renderRow(i, item)
					}
					if len(otherList) > 0 {
						ui.Text(c, strings.ToUpper(locales.DbTabTables())).FontSize(10.5).TextColor(pal.TextFaint).Margin(8, 0, 2, 10)
					}
				}
				for i, item := range otherList {
					renderRow(len(pinnedList)+i, item)
				}
				if len(ordered) == 0 {
					ui.Text(c, locales.NothingMatches()).FontSize(12).TextColor(pal.TextFaint).Padding(10, 8)
				}
			})
		})
		ui.Row(c).Gap(14).Padding(8, 10, 4, 10).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			for _, hint := range []string{locales.KubeKindHintMove(), locales.KubeKindHintOpen(), locales.KubeKindHintPin()} {
				ui.Text(c, hint).FontSize(11).TextColor(pal.TextFaint).SingleLine()
			}
		})
	})
}

func (a *App) dbViewerTabStrip(c *ui.Context) {
	s := &a.dbView
	t := c.Theme()
	pal := Colors(t)
	eng := dbview.NormalizeEngine(s.profile.Engine)

	ui.Row(c).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
		a.dbFixedTabChip(c, dbFixedOverview, "layout-dashboard", locales.DbTabOverview(), 0)
		if eng == dbview.EngineRedis {
			a.dbFixedTabChip(c, dbFixedKeys, "key-round", locales.DbTabKeys(), len(s.redis.keys))
			a.dbFixedTabChip(c, dbFixedConsole, "terminal", locales.DbTabConsole(), 0)
			return
		}

		// Subtle vertical separator before pinned and open dynamic table/SQL tabs
		ui.Box(c).Width(1).Height(16).Shrink(0).Background(pal.Divider).Margin(0, 2)

		// Pinned tables and open dynamic tabs (scrollable horizontally when many are open)
		pinnedTables := a.dbPinnedTablesList()
		pinnedShown := make(map[string]bool, len(pinnedTables))
		ui.ScrollHorizontal(c).Grow(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				for _, tbl := range pinnedTables {
					curTbl := tbl
					pinnedShown[dbTablePinKey(curTbl.Schema, curTbl.Name)] = true
					a.dbPinnedTabChip(c, curTbl)
				}
				consumedPinned := make(map[string]bool, len(pinnedTables))
				for _, tab := range s.tabs {
					cur := tab
					if cur.kind == dbTabTable {
						pk := dbTablePinKey(cur.schema, cur.table)
						if pinnedShown[pk] && !consumedPinned[pk] {
							consumedPinned[pk] = true
							continue
						}
					}
					a.dbDynamicTabChip(c, cur)
				}
				// Circular pill "+" button opens a new SQL query tab (even 14x14 icon inside 26x26 inner box)
				addBtn := ui.ButtonBase(c.Key("db-new-sql-tab")).Size(28, 28).Radius(999).Center().Shrink(0).
					BorderWidth(1).BorderColor(pal.ControlBorder).Background(t.Surface).
					Label(locales.DbNewSQLTab()).Tooltip(locales.DbNewSQLTab()).
					OnClick(func() { a.openNewSQLTab("") })
				if addBtn.Hovered() {
					addBtn.Background(pal.Muted)
				}
				addBtn.Children(func() {
					ui.Icon(c, Icon("plus")).Size(14, 14).TextColor(t.TextMuted)
				})
			})
		})
	})
}

func (a *App) dbPinnedTabChip(c *ui.Context, tbl dbview.TableInfo) {
	s := &a.dbView
	t := c.Theme()
	pal := Colors(t)
	pk := dbTablePinKey(tbl.Schema, tbl.Name)

	cur := a.activeDBTab()
	active := cur != nil && cur.kind == dbTabTable && dbTablePinKey(cur.schema, cur.table) == pk
	dirty := false
	for _, tab := range s.tabs {
		if tab.kind == dbTabTable && dbTablePinKey(tab.schema, tab.table) == pk && tab.stagedCount() > 0 {
			dirty = true
			break
		}
	}

	btn := ui.ButtonBase(c.Key("db-ptab:"+pk)).Row().Gap(6).Height(28).Padding(0, 11).Radius(999).AlignItems(ui.Center).Shrink(0).
		Label(tbl.Name).OnClick(func() { a.openTableTab(tbl.Schema, tbl.Name, nil) })
	bg, fg, border := t.Surface, t.Text, pal.ControlBorder
	starCol := t.Accent
	if active {
		bg, fg, border = t.Text, t.Background, t.Text
		starCol = t.Background
	} else if btn.Hovered() {
		bg = pal.Muted
	}
	btn.Background(bg).BorderWidth(1).BorderColor(border)
	btn.Children(func() {
		ui.Icon(c, Icon("star-filled")).Size(12, 12).TextColor(starCol).Shrink(0)
		ui.Text(c, tbl.Name).Font(FontMono).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
		if dirty {
			ui.Box(c).Size(6, 6).Radius(999).Background(t.Accent).Shrink(0)
		}
	})
}

func (a *App) dbFixedTabChip(c *ui.Context, id, iconName, label string, count int) {
	s := &a.dbView
	t := c.Theme()
	pal := Colors(t)
	active := s.activeTab == id

	btn := ui.ButtonBase(c.Key("db-ftab:"+id)).Row().Gap(6).Height(28).Padding(0, 11).Radius(999).AlignItems(ui.Center).Shrink(0).
		Label(label).OnClick(func() {
		s.activeTab = id
		if id == dbFixedOverview && len(s.overview.Databases) == 0 && !s.overviewLoad {
			a.refreshDBOverview()
		}
	})
	bg, fg, border := t.Surface, t.Text, pal.ControlBorder
	if active {
		bg, fg, border = t.Text, t.Background, t.Text
	} else if btn.Hovered() {
		bg = pal.Muted
	}
	btn.Background(bg).BorderWidth(1).BorderColor(border)
	btn.Children(func() {
		ui.Icon(c, Icon(iconName)).Size(14, 14).TextColor(fg).Shrink(0)
		ui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(fg).SingleLine()
		if count > 0 {
			cntColor := pal.TextFaint
			if active {
				cntColor = t.Background.Alpha(0.75)
			}
			ui.Text(c, strconv.Itoa(count)).Font(FontMono).FontSize(11).TextColor(cntColor).SingleLine()
		}
	})
}

func (a *App) dbDynamicTabChip(c *ui.Context, tab *dbOpenTab) {
	s := &a.dbView
	t := c.Theme()
	pal := Colors(t)
	active := s.activeTab == tab.id
	bg, fg, border := t.Surface, t.Text, pal.ControlBorder
	if active {
		bg, fg, border = t.Text, t.Background, t.Text
	}
	iconName := "layers"
	if tab.kind == dbTabSQL {
		iconName = "terminal"
		if tab.proposalID != "" {
			iconName = "sparkles"
		}
	}
	dirty := tab.stagedCount() > 0

	row := ui.Row(c.Key("db-dtab:" + tab.id)).Height(28).Radius(999).AlignItems(ui.Center).Shrink(0).
		Background(bg).BorderWidth(1).BorderColor(border)
	row.Children(func() {
		sel := ui.ButtonBase(c.Key("sel")).Row().Gap(6).Height(26).Padding(0, 4, 0, 11).Radius(999).AlignItems(ui.Center).
			Label(tab.title).OnClick(func() { s.activeTab = tab.id })
		if btn, ok := sel.PressedButton(); ok && btn == 2 {
			a.closeDBTab(tab.id)
		}
		if !active && sel.Hovered() {
			row.Background(pal.Muted)
		}
		sel.Children(func() {
			icColor := fg
			if !active && tab.proposalID != "" {
				icColor = t.Accent
			}
			ui.Icon(c, Icon(iconName)).Size(12, 12).TextColor(icColor).Shrink(0)
			ui.Text(c, tab.title).Font(FontMono).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
			if dirty {
				ui.Box(c).Size(6, 6).Radius(999).Background(t.Accent).Shrink(0)
			}
		})
		closeBtn := ui.ButtonBase(c.Key("close")).Size(20, 20).Center().Radius(999).Margin(0, 4, 0, 0).
			Label(locales.OpClose()).OnClick(func() { a.closeDBTab(tab.id) })
		closeColor := pal.TextFaint
		if active {
			closeColor = t.Background.Alpha(0.75)
		}
		if closeBtn.Hovered() {
			closeColor = fg
			if active {
				closeBtn.Background(t.Background.Alpha(0.16))
			} else {
				closeBtn.Background(pal.Divider)
			}
		}
		closeBtn.Children(func() {
			ui.Icon(c, Icon("x")).Size(12, 12).TextColor(closeColor)
		})
	})
}

func (a *App) closeDBTab(id string) {
	s := &a.dbView
	idx := slices.IndexFunc(s.tabs, func(t *dbOpenTab) bool { return t.id == id })
	if idx < 0 {
		return
	}
	closing := s.tabs[idx]
	if closing.proposalID != "" && !closing.proposalReported {
		closing.proposalReported = true
		if a.OnProposalUpdate != nil {
			a.OnProposalUpdate(closing.proposalID, proposals.StatusRejected, "dismissed by user")
		}
	}
	s.tabs = slices.Delete(slices.Clone(s.tabs), idx, idx+1)
	if s.activeTab == id {
		if len(s.tabs) > 0 {
			next := idx
			if next >= len(s.tabs) {
				next = len(s.tabs) - 1
			}
			s.activeTab = s.tabs[next].id
		} else {
			s.activeTab = dbFixedOverview
		}
	}
}

func (a *App) openTableTab(schema, table string, initialFilters []dbview.Filter) {
	s := &a.dbView
	// Reuse existing tab if no special initial filter was requested.
	if len(initialFilters) == 0 {
		for _, tab := range s.tabs {
			if tab.kind == dbTabTable && tab.schema == schema && tab.table == table {
				s.activeTab = tab.id
				return
			}
		}
	}
	s.nextTabNo++
	tab := &dbOpenTab{
		id:           fmt.Sprintf("tbl-%d", s.nextTabNo),
		kind:         dbTabTable,
		title:        table,
		schema:       schema,
		table:        table,
		limit:        100,
		limitLabel:   "100",
		filterJoin:   "AND",
		appliedJoin:  "AND",
		selectedRow:  -1,
		hiddenCols:   map[string]bool{},
		edits:        map[int]map[string]dbview.CellValue{},
		deletedRows:  map[int]bool{},
		rowEditCache: map[string]string{},
		newRowValues: map[string]dbview.CellValue{},
	}
	if len(initialFilters) > 0 {
		tab.appliedFlt = slices.Clone(initialFilters)
		for _, f := range initialFilters {
			tab.filterDrafts = append(tab.filterDrafts, dbFilterDraft{
				column: f.Column,
				op:     string(f.Op),
				value:  f.Value,
			})
		}
	}
	s.tabs = append(s.tabs, tab)
	s.activeTab = tab.id
	a.loadTabStructureAndPage(tab)
}

func (a *App) openNewSQLTab(initialSQL string) {
	s := &a.dbView
	s.nextTabNo++
	sqlCount := 0
	for _, tab := range s.tabs {
		if tab.kind == dbTabSQL {
			sqlCount++
		}
	}
	title := fmt.Sprintf("query-%d.sql", sqlCount+1)
	tab := &dbOpenTab{
		id:      fmt.Sprintf("sql-%d", s.nextTabNo),
		kind:    dbTabSQL,
		title:   title,
		sqlText: initialSQL,
	}
	tab.ensureSQLEditor()
	s.tabs = append(s.tabs, tab)
	s.activeTab = tab.id
}

func (a *App) refreshActiveDBView() {
	s := &a.dbView
	if s.sessionID == 0 {
		a.openDatabaseProfile(s.profile, dbview.Credentials{})
		return
	}
	switch s.activeTab {
	case dbFixedOverview:
		a.refreshDBOverview()
		if dbview.NormalizeEngine(s.profile.Engine) != dbview.EngineRedis {
			a.refreshDBTables()
		}
	case dbFixedKeys:
		a.scanRedisKeys(true)
	default:
		if tab := a.activeDBTab(); tab != nil && tab.kind == dbTabTable {
			a.fetchTabPage(tab)
		}
	}
}

func (a *App) refreshDBOverview() {
	s := &a.dbView
	if a.LoadDBOverview == nil || s.sessionID == 0 {
		return
	}
	seq := s.seq
	s.overviewLoad = true
	s.overviewErr = ""
	a.LoadDBOverview(s.sessionID, func(ov dbview.ServerOverview, err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.overviewLoad = false
		if err != nil {
			a.dbView.overviewErr = err.Error()
			return
		}
		a.dbView.overview = ov
	})
}

func (a *App) switchActiveDatabase(dbName string) {
	s := &a.dbView
	if a.SwitchDatabase == nil || s.sessionID == 0 {
		return
	}
	seq := s.seq
	s.tablesLoad = true
	s.overviewLoad = true
	s.tabs = nil
	if dbview.NormalizeEngine(s.profile.Engine) == dbview.EngineRedis {
		if n, err := strconv.Atoi(dbName); err == nil {
			s.profile.RedisDB = n
		}
	} else {
		s.profile.DBName = dbName
		s.activeTab = dbFixedOverview
	}
	a.SwitchDatabase(s.sessionID, dbName, func(ov dbview.ServerOverview, schemas []dbview.SchemaInfo, tables []dbview.TableInfo, err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.tablesLoad = false
		a.dbView.overviewLoad = false
		if err != nil {
			a.dbView.overviewErr = err.Error()
			return
		}
		a.dbView.overview = ov
		a.dbView.schemas = schemas
		if len(schemas) > 0 {
			a.dbView.activeSchema = schemas[0].Name
		}
		a.dbView.tables = tables
		if dbview.NormalizeEngine(s.profile.Engine) == dbview.EngineRedis {
			a.scanRedisKeys(true)
			return
		}
		if len(tables) > 0 {
			a.openTableTab(tables[0].Schema, tables[0].Name, nil)
		}
	})
}

func (a *App) switchActiveSchema(schema string) {
	s := &a.dbView
	s.activeSchema = schema
	a.refreshDBTables()
}

func (a *App) refreshDBTables() {
	s := &a.dbView
	if a.LoadDBTables == nil || s.sessionID == 0 {
		return
	}
	seq := s.seq
	s.tablesLoad = true
	s.tablesErr = ""
	a.LoadDBTables(s.sessionID, s.activeSchema, func(tables []dbview.TableInfo, err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.tablesLoad = false
		if err != nil {
			a.dbView.tablesErr = err.Error()
			return
		}
		a.dbView.tables = tables
	})
}

func (tab *dbOpenTab) stagedCount() int {
	n := len(tab.deletedRows) + len(tab.inserts)
	for _, cols := range tab.edits {
		if len(cols) > 0 {
			n++
		}
	}
	return n
}

func formatCompactInt(n int64) string {
	if n < 0 {
		return "—"
	}
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
	}
	for i := rem; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}
