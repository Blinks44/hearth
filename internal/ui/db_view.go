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

	"github.com/egoist/mygo/style"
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
	dbFixedOverview    = "overview"
	dbFixedKeys        = "keys"
	dbFixedConsole     = "console"
	dbFixedCollections = "collections"
	dbFixedIndices     = "indices"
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
	searchCancel  func()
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
	rowSel          *ui.Set[int]
	tableCells      *ui.Signal[ui.ColumnRange]
	tableLayout     *ui.Signal[ui.TableLayout]
	tableSortSig    *ui.Signal[ui.SortOrder]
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
	sqlRowSel    *ui.Set[int]
	sqlCells     *ui.Signal[ui.ColumnRange]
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

func (tab *dbOpenTab) ensureRowSel() *ui.Set[int] {
	if tab.rowSel == nil {
		tab.rowSel = ui.NewSet[int]()
	}
	return tab.rowSel
}

func (tab *dbOpenTab) ensureTableCells() *ui.Signal[ui.ColumnRange] {
	if tab.tableCells == nil {
		tab.tableCells = ui.NewSignal(ui.ColumnRange{})
	}
	return tab.tableCells
}

func (tab *dbOpenTab) ensureTableLayout() *ui.Signal[ui.TableLayout] {
	if tab.tableLayout == nil {
		tab.tableLayout = ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal)
	}
	return tab.tableLayout
}

func (tab *dbOpenTab) ensureTableSort() *ui.Signal[ui.SortOrder] {
	if tab.tableSortSig == nil {
		tab.tableSortSig = ui.NewSignal(tab.tableSort)
	}
	return tab.tableSortSig
}

func (tab *dbOpenTab) ensureSQLRowSel() *ui.Set[int] {
	if tab.sqlRowSel == nil {
		tab.sqlRowSel = ui.NewSet[int]()
	}
	return tab.sqlRowSel
}

func (tab *dbOpenTab) ensureSQLCells() *ui.Signal[ui.ColumnRange] {
	if tab.sqlCells == nil {
		tab.sqlCells = ui.NewSignal(ui.ColumnRange{})
	}
	return tab.sqlCells
}

func (tab *dbOpenTab) ensureSQLEditor() *editor.State {
	if tab.sqlEditor == nil {
		buf := editor.NewBuffer(tab.sqlText)
		buf.SetLanguage(editor.LanguageFor("query.sql"))
		tab.sqlEditor = &editor.State{
			Buffer:          buf,
			Font:            editor.Font{Family: FontMono, Size: 12.5},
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
	tab.sqlEditor.Refresh()
}

func (tab *dbOpenTab) selectRow(row int) {
	tab.selectedRow = row
	sel := tab.ensureRowSel()
	sel.Clear()
	if row >= 0 {
		sel.Add(row)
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

	redis  dbRedisState
	mongo  dbMongoState
	search dbSearchState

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

	// Native ui.Split persistent sizes across tabs
	sqlResultsPct  *ui.Signal[float32]
	inspectorWidth *ui.Signal[float32]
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
	switch {
	case eng == dbview.EngineRedis:
		initialTab = dbFixedKeys
	case eng.IsMongo():
		initialTab = dbFixedCollections
	case eng.IsSearch():
		initialTab = dbFixedIndices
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
		mongo: dbMongoState{
			limitStr:    "50",
			selectedIdx: -1,
		},
		search: dbSearchState{
			selectedIdx: -1,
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
		a.NotifyDB()
		return
	}
	a.NotifyDB()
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
			a.NotifyDB()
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
			a.NotifyDB()
			a.scanRedisKeys(true)
			return
		}
		if eng.IsMongo() {
			a.dbView.activeTab = dbFixedCollections
			a.NotifyDB()
			a.loadMongoCollections()
			return
		}
		if eng.IsSearch() {
			a.dbView.activeTab = dbFixedIndices
			a.NotifyDB()
			a.loadSearchIndices()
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
			return
		}
		a.NotifyDB()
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
	if !dbview.NormalizeEngine(matched.Engine).IsSQL() {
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
	a.NotifyDB()

	// Optional read-only preview SELECT (never executes the proposed mutation SQL).
	if tab.previewSQL != "" && s.sessionID != 0 && a.RunDBQuery != nil {
		if dbview.ClassifySQL(tab.previewSQL).Class == dbview.SQLReadOnly {
			seq := s.seq
			tab.previewRunning = true
			a.NotifyDB()
			a.RunDBQuery(s.sessionID, tab.previewSQL, false, func(res dbview.QueryResult, err error) {
				if a.dbView.seq != seq {
					return
				}
				tab.previewRunning = false
				if err != nil {
					tab.previewErr = err.Error()
					a.NotifyDB()
					return
				}
				tab.previewResult = &res
				a.NotifyDB()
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
	a.NotifyDB()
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

func (a *App) registerDBViewShortcuts() {
	s := &a.dbView
	dialogOpen := func() bool {
		return a.dbConnDlg.open || a.dbBackupDlg.open || a.dbCreateDlg.open || a.dbDropDlg.open || a.dbExpandDlg.open || s.stagedDlgOpen || s.sqlConfirmOpen || (a.op != nil && a.op.open)
	}
	ui.Shortcut(ui.Cmd, ui.KeyR, func() {
		if !dialogOpen() {
			a.refreshActiveDBView()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyJ, func() {
		if dialogOpen() || dbview.NormalizeEngine(s.profile.Engine) == dbview.EngineRedis {
			return
		}
		s.quickJumpOpen = !s.quickJumpOpen
		s.quickJumpQuery = ""
		s.quickJumpSel = 0
		a.NotifyDB()
	})
	ui.Shortcut(ui.Cmd, ui.KeyT, func() {
		if dialogOpen() || dbview.NormalizeEngine(s.profile.Engine) == dbview.EngineRedis {
			return
		}
		a.openNewSQLTab("")
	})
	ui.Shortcut(ui.Cmd, ui.KeyW, func() {
		if dialogOpen() || dbview.NormalizeEngine(s.profile.Engine) == dbview.EngineRedis {
			return
		}
		if cur := a.activeDBTab(); cur != nil {
			a.closeDBTab(cur.id)
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
		if dialogOpen() {
			return
		}
		if tab := a.activeDBTab(); tab != nil && tab.kind == dbTabTable && tab.subView == 0 {
			tab.filterOpen = !tab.filterOpen
			if tab.filterOpen && len(tab.filterDrafts) == 0 && tab.structure != nil && len(tab.structure.Columns) > 0 {
				tab.filterDrafts = []dbFilterDraft{{column: tab.structure.Columns[0].Name, op: "="}}
			}
			a.NotifyDB()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyS, func() {
		if dialogOpen() {
			return
		}
		if tab := a.activeDBTab(); tab != nil && tab.kind == dbTabTable && tab.stagedCount() > 0 {
			a.openStagedSQLReview(tab)
		}
	})
	ui.Shortcut(0, ui.KeySpace, func() {
		if dialogOpen() {
			return
		}
		if tab := a.activeDBTab(); tab != nil && tab.kind == dbTabTable {
			if tab.selectedRow >= 0 && tab.page != nil && tab.selectedRow < len(tab.page.Rows) {
				tab.inspectorOpen = !tab.inspectorOpen
				tab.inspectorNewRow = false
				a.NotifyDB()
			} else if tab.page != nil && len(tab.page.Rows) > 0 {
				tab.selectRow(0)
				tab.inspectorOpen = true
				tab.inspectorNewRow = false
				a.NotifyDB()
			}
		}
	})
	ui.Shortcut(0, ui.KeyEscape, func() {
		if dialogOpen() {
			return
		}
		switch {
		case s.quickJumpOpen:
			s.quickJumpOpen = false
			a.NotifyDB()
		case s.dbSwitchOpen:
			s.dbSwitchOpen = false
			a.NotifyDB()
		case s.serverSwitchOpen:
			s.serverSwitchOpen = false
			a.NotifyDB()
		default:
			if tab := a.activeDBTab(); tab != nil {
				if tab.kind == dbTabSQL && tab.sqlRunning && a.CancelDBQuery != nil {
					a.CancelDBQuery(s.sessionID)
					return
				}
				if tab.kind == dbTabTable && tab.inspectorOpen {
					tab.inspectorOpen = false
					tab.inspectorNewRow = false
					a.NotifyDB()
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

func (a *App) dbViewerView() {
	s := &a.dbView

	type dbViewPhase struct {
		connecting bool
		connectErr string
		seq        uint64
	}
	type dbTabRoute struct {
		activeTab string
		eng       dbview.Engine
		seq       uint64
	}

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Show(func() bool {
			a.readDB()
			return s.profile.Env == string(dbview.EnvProd)
		}, func() {
			ui.Box().Style(style.Height(3), style.NoShrink(true), style.Background(style.Palette.Danger))
		})
		a.dbViewerHeader()
		ui.DynamicOn(func() dbViewPhase {
			a.readDB()
			return dbViewPhase{
				connecting: s.connecting,
				connectErr: s.connectErr,
				seq:        s.seq,
			}
		}, func(phase dbViewPhase) {
			if phase.connecting {
				ui.Column().Style(style.Grow(1), style.Padding(20, 28, 24, 28)).Children(func() {
					tableSkeleton(locales.DbConnecting(s.profile.Name))
				})
				return
			}
			if phase.connectErr != "" {
				ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(12), style.Padding(28, 36)).Children(func() {
					ui.Icon(Icon("circle-alert")).Style(style.Width(28), style.Height(28), style.TextColor(style.Palette.Danger))
					ui.Text(locales.DbConnectFailed()).Style(style.FontSize(15), style.FontWeight(600))
					ui.Text(phase.connectErr).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.MaxWidth(640))
					ui.Row().Style(style.Gap(8)).Children(func() {
						ui.PrimaryButton(locales.DbRetryConnect()).Key("db-retry").Style(style.Height(controlHeight)).OnClick(func() {
							a.openDatabaseProfile(s.profile, dbview.Credentials{})
						})
						ui.Button(locales.DbEditConnection()).Key("db-edit-conn-err").Style(style.Height(controlHeight)).OnClick(func() {
							a.openConnDialog(s.profile, true)
						})
					})
				})
				return
			}
			// Match Docker & Kubernetes content rhythm: 20px top / 28px side padding,
			// pill chips sitting directly above the active view with no extra horizontal divider bar.
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(20, 28, 20, 28), style.Gap(14)).Children(func() {
				a.dbViewerTabStrip()
				ui.Show(func() bool {
					a.readDB()
					return s.profile.Env == string(dbview.EnvProd) || s.readOnly
				}, func() {
					a.dbSessionProtectionBar()
				})
				ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
					ui.DynamicOn(func() dbTabRoute {
						a.readDB()
						return dbTabRoute{
							activeTab: s.activeTab,
							eng:       dbview.NormalizeEngine(s.profile.Engine),
							seq:       s.seq,
						}
					}, func(route dbTabRoute) {
						switch route.activeTab {
						case dbFixedOverview:
							a.dbOverviewView()
						case dbFixedKeys:
							a.dbRedisKeysView()
						case dbFixedConsole:
							a.dbRedisConsoleView()
						case dbFixedCollections:
							a.dbMongoCollectionsView()
						case dbFixedIndices:
							a.dbSearchIndicesView()
						default:
							if tab := a.activeDBTab(); tab != nil {
								if tab.kind == dbTabTable {
									a.dbDataTabView(tab)
								} else {
									a.dbSQLTabView(tab)
								}
							} else if route.eng == dbview.EngineRedis {
								a.dbRedisKeysView()
							} else if route.eng.IsMongo() {
								a.dbMongoCollectionsView()
							} else if route.eng.IsSearch() {
								a.dbSearchIndicesView()
							} else {
								a.dbOverviewView()
							}
						}
					})
				})
			})
		})
	})
}

func (a *App) dbSessionProtectionBar() {
	s := &a.dbView
	ui.Dynamic(func() {
		a.readDB()
		isProd := s.profile.Env == string(dbview.EnvProd)
		bg, ink, msg, btnLabel := pal.Subtle, style.Palette.TextMuted, locales.DbSessionReadOnly(), locales.DbUnlockWrite()
		switch {
		case isProd && s.readOnly:
			bg, ink, msg, btnLabel = pal.DangerSoft, pal.DangerText, locales.DbProdBanner(), locales.DbUnlockWrite()
		case isProd && !s.readOnly:
			bg, ink, msg, btnLabel = pal.WarningSoft, pal.WarningText, locales.DbProdUnlockedBanner(), locales.DbLockWrite()
		}
		ui.Row().Style(style.NoShrink(true), style.Gap(10), style.Padding(8, 12), style.Radius(10), style.Align(style.Center), style.Background(bg), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
			ui.Icon(Icon("shield")).Style(style.Width(14), style.Height(14), style.TextColor(ink), style.NoShrink(true))
			ui.Text(msg).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(ink), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			ui.Button(btnLabel).Key("db-toggle-ro").Style(style.Height(24), style.NoShrink(true)).OnClick(func() {
				s.readOnly = !s.readOnly
				if a.SetDBReadOnly != nil && s.sessionID != 0 {
					a.SetDBReadOnly(s.sessionID, s.readOnly)
				}
				a.NotifyDB()
			})
		})
	})
}

func dbHeaderIconButton(key, icon, label string, onClick func()) ui.Element {
	btn := ui.Button("").Key(key).Label(label).Tooltip(label).Group().
		Style(style.Width(controlHeight), style.Height(controlHeight), style.NoShrink(true), style.Padding(0))
	if onClick != nil {
		btn.OnClick(onClick)
	}
	btn.Children(func() {
		ui.Icon(Icon(icon)).Style(
			style.Width(14), style.Height(14),
			style.TextColor(style.Palette.TextMuted),
			style.GroupHover(style.TextColor(style.Palette.Text)),
		)
	})
	return btn
}

// dbPathButton renders a header breadcrumb segment. Parent segments share
// breadcrumbRoot's lighter weight so only the active rightmost segment stands out.
func dbPathButton(key, icon, value string, width float32, active bool) ui.Element {
	col := style.Palette.Text.Alpha(0.82)
	weight := 500
	iconCol := style.Palette.TextMuted
	if active {
		col = style.Palette.Text
		weight = 600
		iconCol = col
	}
	b := ui.ButtonBase().Key(key).Group().
		Style(
			style.Height(controlHeight), style.Padding(0, 8), style.Radius(8), style.Align(style.Center), style.Gap(7),
			style.Hover(style.Background(pal.Muted)),
			colorFade,
		).Label(value)
	if width > 0 {
		b.Style(style.MinWidth(0), style.Shrink(1))
	}
	return b.Children(func() {
		iconOrLogo(icon, 16, iconCol)
		labelStyle := []style.Attr{
			style.FontSize(13.5), style.FontWeight(style.Weight(weight)),
			style.TextColor(col), style.GroupHover(style.TextColor(style.Palette.Text)),
			style.SingleLine(true), style.MaxWidth(260),
		}
		if width > 0 {
			labelStyle = append(labelStyle, style.MaxWidth(width), style.MinWidth(0), style.Shrink(1))
		}
		label := ui.Text(value).Style(labelStyle...)
		if width > 0 {
			tipIfTruncated(label, value)
		}
		ui.Icon(Icon("chevron-down")).Style(style.Width(12), style.Height(12), style.TextColor(pal.TextFaint))
	})
}

func (a *App) dbViewerHeader() {
	c := ui.Current()
	s := &a.dbView

	serverSwitchSig := boundSignal(func() bool {
		a.readDB()
		return s.serverSwitchOpen
	}, func(v bool) {
		s.serverSwitchOpen = v
		a.NotifyDB()
	})
	dbSwitchSig := boundSignal(func() bool {
		a.readDB()
		return s.dbSwitchOpen
	}, func(v bool) {
		s.dbSwitchOpen = v
		a.NotifyDB()
	})
	quickJumpSig := boundSignal(func() bool {
		a.readDB()
		return s.quickJumpOpen
	}, func(v bool) {
		s.quickJumpOpen = v
		a.NotifyDB()
	})

	type dbHeaderCrumbs struct {
		eng       dbview.Engine
		profName  string
		dbLabel   string
		tblLabel  string
		hasDB     bool
		hasTables bool
	}

	ui.Row().Style(
		style.Height(56), style.NoShrink(true), style.Align(style.Center), style.Gap(6),
		style.Dynamic(func() style.Attr {
			right := float32(28)
			if bar := c.TitleBar().Get(); bar.Right > 0 {
				right = bar.Right + 12
			}
			return style.Padding(0, right, 0, 20)
		}),
	).DragWindow().Children(func() {
		a.historyNav()
		breadcrumbRoot("db-root", "lucide/database", locales.DatabasesTitle(), locales.DbBackToDatabases(), func() {
			a.router.Push(databasesPage)
		})
		pathSlash()

		ui.DynamicOn(func() dbHeaderCrumbs {
			a.readDB()
			eng := dbview.NormalizeEngine(s.profile.Engine)
			dbLabel := a.dbBreadcrumbLabel()
			return dbHeaderCrumbs{
				eng:       eng,
				profName:  cmp.Or(s.profile.Name, eng.DisplayName()),
				dbLabel:   dbLabel,
				tblLabel:  a.dbTablesBreadcrumbLabel(),
				hasDB:     dbLabel != "",
				hasTables: eng.IsSQL() && s.sessionID != 0,
			}
		}, func(cr dbHeaderCrumbs) {
			// Server / profile switcher
			srvAnchor := dbPathButton("db-server-switch", databaseKindIconKey(cr.eng.DisplayName(), cr.profName), cr.profName, 150, !cr.hasDB && !cr.hasTables)
			srvAnchor.OnClick(func() {
				serverSwitchSig.Set(!serverSwitchSig.Peek())
			})
			styledPopover(srvAnchor, serverSwitchSig, func() {
				a.dbServerSwitchPopover()
			})

			// Database / schema breadcrumb switcher
			if cr.hasDB {
				pathSlash()
				dbAnchor := dbPathButton("db-schema-switch", "lucide/database", cr.dbLabel, 145, !cr.hasTables)
				dbAnchor.OnClick(func() {
					dbSwitchSig.Set(!dbSwitchSig.Peek())
				})
				styledPopover(dbAnchor, dbSwitchSig, func() {
					a.dbDatabaseSwitchPopover()
				})
			}

			// Table / view breadcrumb picker (matches Kubernetes header breadcrumb hierarchy)
			if cr.hasTables {
				pathSlash()
				tblAnchor := dbPathButton("db-tables-picker", "lucide/layers", cr.tblLabel, 160, true)
				tblAnchor.OnClick(func() {
					next := !quickJumpSig.Peek()
					s.quickJumpQuery = ""
					s.quickJumpSel = 0
					quickJumpSig.Set(next)
				})
				styledPopover(tblAnchor, quickJumpSig, func() {
					a.dbQuickJumpPopover()
				})
			}
		})

		ui.Box().Style(style.Grow(1), style.Height(1))

		// Single right-aligned connection status pill + details popover.
		a.dbHeaderStatus()

		// Clean right-side icon buttons matching Docker/K8s header: Backup & Restore + Refresh
		ui.Show(func() bool {
			a.readDB()
			eng := dbview.NormalizeEngine(s.profile.Engine)
			return (eng == dbview.EnginePostgres || eng == dbview.EngineMySQL || eng == dbview.EngineMariaDB || eng == dbview.EngineSQLite) && s.sessionID != 0
		}, func() {
			dbHeaderIconButton("db-backup-btn", "download", locales.DbBackupBtn(), func() {
				a.openBackupDialog(s.profile, s.overview.CurrentDatabase)
			})
		})

		headerRefreshButton("db-view-refresh", locales.KubeClusterRefresh(), func() bool {
			a.readDB()
			return s.overviewLoad || s.tablesLoad
		}, false, func() {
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

func (a *App) dbHeaderStatus() {
	s := &a.dbView
	statusOpenSig := boundSignal(func() bool {
		a.readDB()
		return s.statusOpen
	}, func(v bool) {
		s.statusOpen = v
		a.NotifyDB()
	})

	type statusKey struct {
		env      string
		readOnly bool
		allowMCP bool
		ssh      bool
		tlsMode  string
	}
	ui.DynamicOn(func() statusKey {
		a.readDB()
		return statusKey{
			env:      s.profile.Env,
			readOnly: s.readOnly,
			allowMCP: s.profile.AllowMCP,
			ssh:      s.profile.SSHEnabled,
			tlsMode:  s.profile.TLSMode,
		}
	}, func(st statusKey) {
		hasTLS := st.tlsMode != "" && st.tlsMode != string(dbview.TLSOff)
		var details []string
		if st.allowMCP {
			details = append(details, locales.DbMCPRoPill())
		}
		if st.ssh {
			details = append(details, locales.DbBadgeSSH())
		}
		if hasTLS {
			details = append(details, locales.DbBadgeTLS())
		}

		var (
			dot, bg, fg style.Color
			primary     string
			extraCount  int
			tipParts    []string
		)
		switch st.env {
		case string(dbview.EnvProd):
			dot, bg, fg = style.Palette.Danger, pal.DangerSoft, pal.DangerText
			primary = locales.DbEnvProd()
			if st.readOnly {
				primary = locales.DbEnvProdRO()
			}
			extraCount = len(details)
			tipParts = append([]string{primary}, details...)
		case string(dbview.EnvStaging):
			dot, bg, fg = style.Palette.Warning, pal.WarningSoft, pal.WarningText
			primary = locales.DbEnvStaging()
			if st.readOnly {
				primary += " · RO"
			}
			extraCount = len(details)
			tipParts = append([]string{primary}, details...)
		default:
			if !st.readOnly && len(details) == 0 {
				return
			}
			bg, fg = pal.Subtle, style.Palette.TextMuted
			if st.readOnly {
				dot = pal.TextFaint
				primary = locales.DbEnvLocal() + " · RO"
				extraCount = len(details)
				tipParts = append([]string{primary}, details...)
			} else {
				primary = details[0]
				dot = pal.Info
				if primary == locales.DbBadgeTLS() {
					dot = style.Palette.Success
				}
				extraCount = len(details) - 1
				tipParts = append(tipParts, details...)
			}
		}

		extra := ""
		if extraCount > 0 {
			extra = "+" + strconv.Itoa(extraCount)
		}
		anchor := headerStatusPill("db-header-status", dot, bg, fg, primary, extra, strings.Join(tipParts, " · "), statusOpenSig, true)
		anchor.OnClick(func() {
			statusOpenSig.Set(!statusOpenSig.Peek())
		})
		styledPopover(anchor, statusOpenSig, func() {
			a.dbStatusPopover()
		})
	})
}

func (a *App) dbStatusPopover() {
	c := ui.Current()
	s := &a.dbView
	roSig := boundSignal(func() bool {
		a.readDB()
		return s.readOnly
	}, func(v bool) {
		s.readOnly = v
		if a.SetDBReadOnly != nil && s.sessionID != 0 {
			a.SetDBReadOnly(s.sessionID, v)
		}
		a.NotifyDB()
	})

	ui.Dynamic(func() {
		a.readDB()
		eng := dbview.NormalizeEngine(s.profile.Engine)
		hasTLS := s.profile.TLSMode != "" && s.profile.TLSMode != string(dbview.TLSOff)

		envDot, envLabel := style.Palette.Success, locales.DbEnvLocal()
		switch s.profile.Env {
		case string(dbview.EnvProd):
			envDot, envLabel = style.Palette.Danger, locales.DbEnvProd()
		case string(dbview.EnvStaging):
			envDot, envLabel = style.Palette.Warning, locales.DbEnvStaging()
		}

		addr := profileEndpointLabel(s.profile)
		if eng == dbview.EngineSQLite {
			addr = tilde(s.profile.File, a.Home)
		}
		dsn := dbview.FormatDSN(s.profile)

		ui.Column().Style(style.Width(308)).Children(func() {
			// Popover header: connection identity
			ui.Row().Style(style.Gap(10), style.Padding(10, 12), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				entityTile(databaseKindIconKey(eng.DisplayName(), s.profile.Name), 26)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					clipped(cmp.Or(s.profile.Name, eng.DisplayName())).Style(style.FontSize(13), style.FontWeight(600))
					clipped(eng.DisplayName()).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
				})
			})

			// Structured status rows
			ui.Column().Style(style.Padding(6, 12), style.Gap(8)).Children(func() {
				// Environment
				ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Padding(2, 0)).Children(func() {
					ui.Text(locales.DbConnEnvLabel()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
					ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
						ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(envDot), style.NoShrink(true))
						ui.Text(envLabel).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true))
					})
				})
				// Endpoint address
				if addr != "" {
					ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Padding(2, 0)).Children(func() {
						ui.Text(locales.PortsColAddress()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
						clipped(addr).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.Text), style.TextAlign(style.End), style.Grow(1), style.MinWidth(0))
					})
				}
				// Live read-only switch
				ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Padding(2, 0)).Children(func() {
					ui.Text(locales.DbSessionReadOnly()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
					ui.Switch(roSig, "").Key("db-status-ro-toggle").Label(locales.DbSessionReadOnly())
				})
				// MCP access
				if s.profile.AllowMCP {
					ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Padding(2, 0)).Children(func() {
						ui.Text(locales.DbAllowMCPLabel()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
						aiTag(locales.DbMCPRoPill(), pal.InfoSoft, pal.InfoText).Style(style.NoShrink(true))
					})
				}
				// SSH tunnel
				if s.profile.SSHEnabled {
					sshTarget := s.profile.SSHHost
					if s.profile.SSHUser != "" {
						sshTarget = s.profile.SSHUser + "@" + sshTarget
					}
					ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Padding(2, 0)).Children(func() {
						ui.Text(locales.DbBadgeSSH()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
						clipped(cmp.Or(sshTarget, locales.StateOn())).Style(style.Font(FontMono), style.FontSize(11.5), style.TextAlign(style.End), style.Grow(1), style.MinWidth(0))
					})
				}
				// TLS
				if hasTLS {
					ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Padding(2, 0)).Children(func() {
						ui.Text(locales.DbConnTLSLabel()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
						aiTag(s.profile.TLSMode, pal.SuccessSoft, pal.SuccessText).Style(style.NoShrink(true))
					})
				}
			})

			// Footer actions
			if dsn != "" || s.profile.ID != "" {
				ui.Row().Style(style.Gap(8), style.Padding(8, 12), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
					if dsn != "" {
						ui.Button(locales.McpCopyURL()).Key("db-status-copy-dsn").Style(style.Height(controlHeight), style.Grow(1), style.MinWidth(0)).
							Tooltip(locales.DatabaseCopyURL()).OnClick(func() {
							c.WriteClipboard(dsn)
							c.Toast(locales.DatabaseURLCopied())
							s.statusOpen = false
							a.NotifyDB()
						})
					}
					if s.profile.ID != "" {
						ui.Button(locales.DbOverviewEditProfile()).Key("db-status-edit-profile").Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
							s.statusOpen = false
							a.NotifyDB()
							a.openConnDialog(s.profile, true)
						})
					}
				})
			}
		})
	})
}

func (a *App) dbEnvBadge(envTag string, readOnly bool) {
	switch envTag {
	case string(dbview.EnvProd):
		label := locales.DbEnvProd()
		if readOnly {
			label = locales.DbEnvProdRO()
		}
		chip(style.Palette.Danger, pal.DangerSoft, pal.DangerText, label).Style(style.NoShrink(true))
	case string(dbview.EnvStaging):
		chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.DbEnvStaging()).Style(style.NoShrink(true))
	default:
		if readOnly {
			chip(pal.TextFaint, pal.Muted, pal.MonoText, locales.DbEnvLocal()+" · RO").Style(style.NoShrink(true))
		} else {
			chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.DbEnvLocal()).Style(style.NoShrink(true))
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

func (a *App) dbServerSwitchPopover() {
	ui.Dynamic(func() {
		a.readDB()
		a.readSnap()
		ui.Column().Style(style.Width(280), style.Padding(6), style.Gap(2)).Children(func() {
			if len(a.DatabaseProfiles) > 0 {
				ui.Text(locales.DbSavedConnections()).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Padding(4, 8))
				for _, p := range a.DatabaseProfiles {
					prof := p
					active := prof.ID != "" && prof.ID == a.dbView.profile.ID
					a.dbSwitchRow("sw-prof:"+prof.ID, databaseKindIconKey(dbview.NormalizeEngine(prof.Engine).DisplayName(), prof.Name), prof.Name, profileEndpointLabel(prof), active, func() {
						a.dbView.serverSwitchOpen = false
						a.NotifyDB()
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
				ui.Text(locales.DatabaseServers()).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Padding(6, 8, 2, 8))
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
					a.dbSwitchRow("sw-srv:"+strconv.Itoa(i), databaseKindIconKey(db.Kind, db.Name), label, "localhost:"+port, false, func() {
						a.dbView.serverSwitchOpen = false
						a.NotifyDB()
						a.openDetectedDatabase(db, listeners)
					})
				}
			}
			ui.Box().Style(style.Height(1), style.Background(pal.Line), style.Margin(4, 0))
			plusActionButton(locales.DbNewConnection(), 28).Key("sw-new-conn").OnClick(func() {
				a.dbView.serverSwitchOpen = false
				a.NotifyDB()
				a.openConnDialog(store.DatabaseProfile{}, false)
			})
		})
	})
}

// plusActionButton renders a secondary button with a vertically centered Lucide plus icon.
func plusActionButton(label string, height float32) ui.Element {
	fs := baseControlFontSize
	b := ui.Button("").Style(style.Height(height), style.Gap(5)).Label(label)
	if height <= rowControlHeight {
		fs = 12
		b.Style(style.Radius(6))
	}
	return b.Children(func() {
		ui.Icon(Icon("plus")).Style(style.Width(14), style.Height(14), style.NoShrink(true))
		ui.Text(label).Style(style.FontSize(fs), style.SingleLine(true))
	})
}

// plusPrimaryButton renders a primary button with a vertically centered Lucide plus icon.
func plusPrimaryButton(label string, height float32) ui.Element {
	fs := baseControlFontSize
	b := ui.PrimaryButton("").Style(style.Height(height), style.Gap(5)).Label(label)
	if height <= rowControlHeight {
		fs = 12
		b.Style(style.Radius(6))
	}
	return b.Children(func() {
		ui.Icon(Icon("plus")).Style(style.Width(14), style.Height(14), style.NoShrink(true))
		ui.Text(label).Style(style.FontSize(fs), style.FontWeight(500), style.SingleLine(true))
	})
}

func (a *App) dbDatabaseSwitchPopover() {
	s := &a.dbView
	ui.Dynamic(func() {
		a.readDB()
		eng := dbview.NormalizeEngine(s.profile.Engine)
		ui.Column().Style(style.Width(260), style.MaxHeight(380), style.Padding(6), style.Gap(2)).Children(func() {
			ui.Text(locales.DbSwitchDBHeader()).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Padding(4, 8))
			ui.ScrollView().Style(style.MaxHeight(260)).Children(func() {
				ui.Column().Style(style.Gap(2)).Children(func() {
					if eng == dbview.EngineRedis {
						for idx := range 16 {
							label := fmt.Sprintf("db%d", idx)
							a.dbSwitchRow("sw-rdb:"+strconv.Itoa(idx), "brand/redis", label, "", s.profile.RedisDB == idx, func() {
								s.dbSwitchOpen = false
								a.NotifyDB()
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
						a.dbSwitchRow("sw-db:"+name, "lucide/database", name, sub, name == s.overview.CurrentDatabase, func() {
							s.dbSwitchOpen = false
							a.NotifyDB()
							if name != s.overview.CurrentDatabase {
								a.switchActiveDatabase(name)
							}
						})
					}
					if eng == dbview.EnginePostgres && len(s.schemas) > 1 {
						ui.Box().Style(style.Height(1), style.Background(pal.Line), style.Margin(4, 0))
						for _, sc := range s.schemas {
							scName := sc.Name
							a.dbSwitchRow("sw-sc:"+scName, "lucide/layers", scName, strconv.Itoa(sc.TableCount), scName == s.activeSchema, func() {
								s.dbSwitchOpen = false
								a.NotifyDB()
								a.switchActiveSchema(scName)
							})
						}
					}
				})
			})
			if eng == dbview.EnginePostgres || eng == dbview.EngineMySQL || eng == dbview.EngineMariaDB {
				ui.Box().Style(style.Height(1), style.Background(pal.Line), style.Margin(4, 0))
				plusActionButton(locales.DbCreateDBBtn(), 28).Key("sw-create-db").OnClick(func() {
					s.dbSwitchOpen = false
					a.NotifyDB()
					a.openCreateDBDialog()
				})
			}
		})
	})
}

func (a *App) dbSwitchRow(key, iconKey, title, meta string, active bool, onClick func()) {
	bgAttr := style.Hover(style.Background(colorMenuHoverBg))
	if active {
		bgAttr = style.Background(pal.ActiveRow)
	}
	btn := ui.ButtonBase().Key(key).Style(
		style.Direction(style.Horizontal), style.Gap(8), style.Padding(6, 8), style.Radius(6), style.Align(style.Center),
		bgAttr,
	).Label(title).OnClick(onClick)
	btn.Children(func() {
		iconOrLogo(iconKey, 14, style.Palette.TextMuted)
		ui.Text(title).Style(style.FontSize(12.5), style.FontWeight(500), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
		if meta != "" {
			ui.Text(meta).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true), style.NoShrink(true))
		}
		if active {
			ui.Icon(Icon("check")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.Accent), style.NoShrink(true))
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
	a.NotifyDB()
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
	a.NotifyDB()
}

func (a *App) clearDBSQLHistory() {
	scope := a.dbPinnedScopeKey()
	if len(a.DBSQLHistory[scope]) == 0 {
		return
	}
	delete(a.DBSQLHistory, scope)
	a.savePreferences()
	a.NotifyDB()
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
func (a *App) dbTablePinButton(tbl dbview.TableInfo) {
	pinned := a.isDBTablePinned(tbl.Schema, tbl.Name)
	label := locales.DbPinTable(tbl.Name)
	icon, color := "star", pal.TextFaint
	if pinned {
		label = locales.DbUnpinTable(tbl.Name)
		icon, color = "star-filled", style.Palette.Accent
	}
	b := ui.ButtonBase().Key("pin-tbl:"+tbl.Schema+"."+tbl.Name).Group().
		Style(
			style.Width(22), style.Height(22), style.Radius(5), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
			style.Hover(style.Background(pal.Muted)),
		).Label(label).Tooltip(label).
		OnClick(func() { a.toggleDBTablePin(tbl.Schema, tbl.Name) })
	b.Children(func() {
		iconStyle := []style.Attr{style.Width(14), style.Height(14), style.TextColor(color)}
		if !pinned {
			iconStyle = append(iconStyle, style.GroupHover(style.TextColor(style.Palette.TextMuted)))
		}
		ui.Icon(Icon(icon)).Style(iconStyle...)
	})
}

func (a *App) dbQuickJumpLists() (pinnedList, otherList, ordered []dbview.TableInfo, tblCount, viewCount int) {
	s := &a.dbView
	for _, item := range s.tables {
		if item.Kind == "view" || item.Kind == "materialized_view" {
			viewCount++
		} else {
			tblCount++
		}
	}
	filterMode := s.tablesFilter
	if viewCount == 0 {
		filterMode = 0
	}
	q := strings.ToLower(strings.TrimSpace(s.quickJumpQuery))
	pinnedKeys := a.dbPinnedKeys()
	pinnedByKey := make(map[string]dbview.TableInfo, len(pinnedKeys))
	otherList = make([]dbview.TableInfo, 0, len(s.tables))
	for _, tbl := range s.tables {
		isView := tbl.Kind == "view" || tbl.Kind == "materialized_view"
		if filterMode == 1 && isView {
			continue
		}
		if filterMode == 2 && !isView {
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
	pinnedList = make([]dbview.TableInfo, 0, len(pinnedByKey))
	for _, key := range pinnedKeys {
		if tbl, ok := pinnedByKey[key]; ok {
			pinnedList = append(pinnedList, tbl)
		}
	}
	ordered = make([]dbview.TableInfo, 0, len(pinnedList)+len(otherList))
	ordered = append(ordered, pinnedList...)
	ordered = append(ordered, otherList...)
	return pinnedList, otherList, ordered, tblCount, viewCount
}

// dbQuickJumpPopover is the K8s-style searchable Table & View picker anchored to
// the Tables breadcrumb in the top header (and triggered via Cmd/Ctrl+J).
func (a *App) dbQuickJumpPopover() {
	s := &a.dbView

	querySig := boundSignal(func() string {
		a.readDB()
		return s.quickJumpQuery
	}, func(v string) {
		s.quickJumpQuery = v
		s.quickJumpSel = 0
		s.quickJumpScroll = true
		a.NotifyDB()
	})
	filterSig := boundSignal(func() int {
		a.readDB()
		return s.tablesFilter
	}, func(v int) {
		s.tablesFilter = v
		a.NotifyDB()
	})

	choose := func(item dbview.TableInfo) {
		s.quickJumpOpen = false
		s.quickJumpQuery = ""
		s.quickJumpSel = 0
		a.NotifyDB()
		a.openTableTab(item.Schema, item.Name, nil)
	}
	move := func(by int) {
		_, _, ordered, _, _ := a.dbQuickJumpLists()
		if n := len(ordered); n > 0 {
			selected := max(min(s.quickJumpSel, n-1), 0)
			s.quickJumpSel = (selected + by + n) % n
			s.quickJumpScroll = true
			a.NotifyDB()
		}
	}

	ui.Shortcut(0, ui.KeyDown, func() { move(1) })
	ui.Shortcut(0, ui.KeyUp, func() { move(-1) })

	ui.Column().Style(style.Width(365), style.Padding(6), style.Gap(4)).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Padding(2, 2, 2, 2)).Children(func() {
			ui.SearchField(querySig).
				Placeholder(locales.DbQuickJumpPlaceholder()).
				OnSubmit(func() {
					_, _, ordered, _, _ := a.dbQuickJumpLists()
					if len(ordered) > 0 {
						selected := max(min(s.quickJumpSel, len(ordered)-1), 0)
						choose(ordered[selected])
					}
				}).Key("db-qj-input").
				Label(locales.DbQuickJumpPlaceholder()).
				Style(style.Height(30), style.Grow(1)).AutoFocus()

			ui.Text(ui.ShortcutText(ui.Cmd, ui.KeyJ)).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.Padding(2, 6), style.Radius(5), style.Background(pal.Muted), style.NoShrink(true))
		})

		ui.Dynamic(func() {
			a.readDB()
			_, _, _, tblCount, viewCount := a.dbQuickJumpLists()
			if viewCount > 0 {
				ui.Row().Style(style.Padding(0, 2, 2, 2)).Children(func() {
					segments("db-qj-kind", filterSig, []segment{
						{locales.DbTablesAll(), strconv.Itoa(len(s.tables))},
						{locales.DbTablesOnly(), strconv.Itoa(tblCount)},
						{locales.DbViewsOnly(), strconv.Itoa(viewCount)},
					})
				})
			}
			if s.tablesErr != "" {
				ui.Column().Style(style.Padding(4, 4)).Children(func() { warningRow(s.tablesErr) })
			}
		})

		ui.ScrollView().Key("db-qj-list").Style(style.MaxHeight(360)).Children(func() {
			ui.Dynamic(func() {
				a.readDB()
				pinnedList, otherList, ordered, _, _ := a.dbQuickJumpLists()
				selected := max(min(s.quickJumpSel, max(len(ordered)-1, 0)), 0)

				renderRow := func(idx int, tbl dbview.TableInfo) {
					isView := tbl.Kind == "view" || tbl.Kind == "materialized_view"
					isOpen := slices.ContainsFunc(s.tabs, func(tb *dbOpenTab) bool {
						return tb.kind == dbTabTable && tb.schema == tbl.Schema && tb.table == tbl.Name
					})
					bgAttr := style.Hover(style.Background(colorMenuHoverBg))
					if idx == selected {
						bgAttr = style.Background(pal.AccentSoft)
					}
					row := ui.ButtonBase().Key("qj:"+tbl.Schema+"."+tbl.Name).
						Style(style.Height(32), style.Radius(7), style.Padding(0, 10), style.Gap(8), style.Align(style.Center), bgAttr).
						Label(tbl.Name).OnClick(func() { choose(tbl) })
					if idx == selected && s.quickJumpScroll {
						row.ScrollIntoView(ui.ScrollIntoViewOptions{})
						s.quickJumpScroll = false
					}
					row.Children(func() {
						ic := "layers"
						if isView {
							ic = "eye"
						}
						icCol := style.Palette.TextMuted
						if isOpen || idx == selected {
							icCol = pal.AccentInk
						}
						ui.Icon(Icon(ic)).Style(style.Width(14), style.Height(14), style.TextColor(icCol), style.NoShrink(true))
						clipped(tbl.Name).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(500), style.MinWidth(0))
						ui.Box().Style(style.Grow(1))
						var meta []string
						if tbl.RowEstimate >= 0 {
							meta = append(meta, "~"+formatCompactInt(tbl.RowEstimate))
						}
						if tbl.SizeBytes > 0 {
							meta = append(meta, formatBytes(tbl.SizeBytes))
						}
						if len(meta) > 0 {
							ui.Text(strings.Join(meta, " · ")).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true), style.NoShrink(true))
						}
						if isOpen {
							ui.Box().Style(style.Width(6), style.Height(6), style.Radius(999), style.Background(style.Palette.Accent), style.NoShrink(true))
						}
						a.dbTablePinButton(tbl)
					})
				}

				ui.Column().Style(style.Gap(2)).Children(func() {
					if len(pinnedList) > 0 {
						ui.Text(strings.ToUpper(locales.DbTablesPinnedGroup())).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint), style.Margin(4, 0, 2, 10))
						for i, item := range pinnedList {
							renderRow(i, item)
						}
						if len(otherList) > 0 {
							ui.Text(strings.ToUpper(locales.DbTabTables())).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint), style.Margin(8, 0, 2, 10))
						}
					}
					for i, item := range otherList {
						renderRow(len(pinnedList)+i, item)
					}
					if len(ordered) == 0 {
						ui.Text(locales.NothingMatches()).Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.Padding(10, 8))
					}
				})
			})
		})
		ui.Row().Style(style.Gap(14), style.Padding(8, 10, 4, 10), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			for _, hint := range []string{locales.KubeKindHintMove(), locales.KubeKindHintOpen(), locales.KubeKindHintPin()} {
				ui.Text(hint).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
			}
		})
	})
}

func (a *App) dbViewerTabStrip() {
	s := &a.dbView
	ui.Row().Style(style.NoShrink(true), style.Gap(6), style.Align(style.Center)).Children(func() {
		ui.Dynamic(func() {
			a.readDB()
			eng := dbview.NormalizeEngine(s.profile.Engine)
			a.dbFixedTabChip(dbFixedOverview, "layout-dashboard", locales.DbTabOverview(), 0)
			switch {
			case eng == dbview.EngineRedis:
				a.dbFixedTabChip(dbFixedKeys, "key-round", locales.DbTabKeys(), len(s.redis.keys))
				a.dbFixedTabChip(dbFixedConsole, "terminal", locales.DbTabConsole(), 0)
			case eng.IsMongo():
				a.dbFixedTabChip(dbFixedCollections, "layers", locales.DbTabCollections(), len(s.mongo.collections))
			case eng.IsSearch():
				a.dbFixedTabChip(dbFixedIndices, "search", locales.DbTabIndices(), len(s.search.indices))
			}
		})

		ui.Show(func() bool {
			a.readDB()
			return dbview.NormalizeEngine(s.profile.Engine).IsSQL()
		}, func() {
			// Subtle vertical separator before pinned and open dynamic table/SQL tabs
			ui.Box().Style(style.Width(1), style.Height(16), style.NoShrink(true), style.Background(pal.Divider), style.Margin(0, 2))

			// Pinned tables and open dynamic tabs (scrollable horizontally when many are open)
			ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1), style.MinWidth(0)).Children(func() {
				ui.Dynamic(func() {
					a.readDB()
					pinnedTables := a.dbPinnedTablesList()
					pinnedShown := make(map[string]bool, len(pinnedTables))
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						for _, tbl := range pinnedTables {
							curTbl := tbl
							pinnedShown[dbTablePinKey(curTbl.Schema, curTbl.Name)] = true
							a.dbPinnedTabChip(curTbl)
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
							a.dbDynamicTabChip(cur)
						}
						// Circular pill "+" button opens a new SQL query tab (even 14x14 icon inside 26x26 inner box)
						addBtn := ui.ButtonBase().Key("db-new-sql-tab").Style(
							style.Width(28), style.Height(28), style.Radius(999), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
							style.BorderWidth(1), style.BorderColor(pal.ControlBorder), style.Background(style.Palette.Surface),
							style.Hover(style.Background(pal.Muted)),
						).Label(locales.DbNewSQLTab()).Tooltip(locales.DbNewSQLTab()).
							OnClick(func() { a.openNewSQLTab("") })
						addBtn.Children(func() {
							ui.Icon(Icon("plus")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
						})
					})
				})
			})
		})
	})
}

func (a *App) dbPinnedTabChip(tbl dbview.TableInfo) {
	s := &a.dbView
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

	bg, fg, border := style.Palette.Surface, style.Palette.Text, pal.ControlBorder
	starCol := style.Palette.Accent
	hoverAttr := style.Hover(style.Background(pal.Muted))
	if active {
		bg, fg, border = style.Palette.Text, style.Palette.Background, style.Palette.Text
		starCol = style.Palette.Background
		hoverAttr = style.Of()
	}
	btn := ui.ButtonBase().Key("db-ptab:"+pk).Style(
		style.Direction(style.Horizontal), style.Gap(6), style.Height(28), style.Padding(0, 11), style.Radius(999), style.Align(style.Center), style.NoShrink(true),
		style.Background(bg), style.BorderWidth(1), style.BorderColor(border), hoverAttr,
	).Label(tbl.Name).OnClick(func() { a.openTableTab(tbl.Schema, tbl.Name, nil) })
	btn.Children(func() {
		ui.Icon(Icon("star-filled")).Style(style.Width(12), style.Height(12), style.TextColor(starCol), style.NoShrink(true))
		ui.Text(tbl.Name).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
		if dirty {
			ui.Box().Style(style.Width(6), style.Height(6), style.Radius(999), style.Background(style.Palette.Accent), style.NoShrink(true))
		}
	})
}

func (a *App) dbFixedTabChip(id, iconName, label string, count int) {
	s := &a.dbView
	active := s.activeTab == id

	bg, fg, border := style.Palette.Surface, style.Palette.Text, pal.ControlBorder
	hoverAttr := style.Hover(style.Background(pal.Muted))
	if active {
		bg, fg, border = style.Palette.Text, style.Palette.Background, style.Palette.Text
		hoverAttr = style.Of()
	}
	btn := ui.ButtonBase().Key("db-ftab:"+id).Style(
		style.Direction(style.Horizontal), style.Gap(6), style.Height(28), style.Padding(0, 11), style.Radius(999), style.Align(style.Center), style.NoShrink(true),
		style.Background(bg), style.BorderWidth(1), style.BorderColor(border), hoverAttr,
	).Label(label).OnClick(func() {
		s.activeTab = id
		a.NotifyDB()
		if id == dbFixedOverview && len(s.overview.Databases) == 0 && !s.overviewLoad {
			a.refreshDBOverview()
		}
	})
	btn.Children(func() {
		ui.Icon(Icon(iconName)).Style(style.Width(14), style.Height(14), style.TextColor(fg), style.NoShrink(true))
		ui.Text(label).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
		if count > 0 {
			cntColor := pal.TextFaint
			if active {
				cntColor = style.Palette.Background.Alpha(0.75)
			}
			ui.Text(strconv.Itoa(count)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(cntColor), style.SingleLine(true))
		}
	})
}

func (a *App) dbDynamicTabChip(tab *dbOpenTab) {
	s := &a.dbView
	active := s.activeTab == tab.id
	bg, fg, border := style.Palette.Surface, style.Palette.Text, pal.ControlBorder
	hoverAttr := style.Hover(style.Background(pal.Muted))
	if active {
		bg, fg, border = style.Palette.Text, style.Palette.Background, style.Palette.Text
		hoverAttr = style.Of()
	}
	iconName := "layers"
	if tab.kind == dbTabSQL {
		iconName = "terminal"
		if tab.proposalID != "" {
			iconName = "sparkles"
		}
	}
	dirty := tab.stagedCount() > 0

	row := ui.Row().Key("db-dtab:"+tab.id).Style(
		style.Height(28), style.Radius(999), style.Align(style.Center), style.NoShrink(true),
		style.Background(bg), style.BorderWidth(1), style.BorderColor(border), hoverAttr,
	)
	row.Children(func() {
		sel := ui.ButtonBase().Key("sel").Style(style.Direction(style.Horizontal), style.Gap(6), style.Height(26), style.Padding(0, 4, 0, 11), style.Radius(999), style.Align(style.Center)).
			Label(tab.title).
			OnClick(func() {
				s.activeTab = tab.id
				a.NotifyDB()
			}).
			OnPointer(func(e ui.PointerEvent) {
				if e.Kind == ui.PointerPress && e.Button == 2 {
					a.closeDBTab(tab.id)
				}
			})
		sel.Children(func() {
			icColor := fg
			if !active && tab.proposalID != "" {
				icColor = style.Palette.Accent
			}
			ui.Icon(Icon(iconName)).Style(style.Width(12), style.Height(12), style.TextColor(icColor), style.NoShrink(true))
			ui.Text(tab.title).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
			if dirty {
				ui.Box().Style(style.Width(6), style.Height(6), style.Radius(999), style.Background(style.Palette.Accent), style.NoShrink(true))
			}
		})
		closeColor := pal.TextFaint
		closeHoverBg := pal.Divider
		if active {
			closeColor = style.Palette.Background.Alpha(0.75)
			closeHoverBg = style.Palette.Background.Alpha(0.16)
		}
		closeBtn := ui.ButtonBase().Key("close").Group().Style(
			style.Width(20), style.Height(20), style.Align(style.Center), style.Justify(style.Center), style.Radius(999), style.Margin(0, 4, 0, 0),
			style.Hover(style.Background(closeHoverBg)),
		).Label(locales.OpClose()).OnClick(func() { a.closeDBTab(tab.id) })
		closeBtn.Children(func() {
			ui.Icon(Icon("x")).Style(style.Width(12), style.Height(12), style.TextColor(closeColor), style.GroupHover(style.TextColor(fg)))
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
	a.NotifyDB()
}

func (a *App) openTableTab(schema, table string, initialFilters []dbview.Filter) {
	s := &a.dbView
	// Reuse existing tab if no special initial filter was requested.
	if len(initialFilters) == 0 {
		for _, tab := range s.tabs {
			if tab.kind == dbTabTable && tab.schema == schema && tab.table == table {
				s.activeTab = tab.id
				a.NotifyDB()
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
	a.NotifyDB()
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
	a.NotifyDB()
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
		if dbview.NormalizeEngine(s.profile.Engine).IsSQL() {
			a.refreshDBTables()
		}
	case dbFixedKeys:
		a.scanRedisKeys(true)
	case dbFixedCollections:
		a.loadMongoCollections()
		if s.mongo.selected != "" {
			a.runMongoFind(false, true)
		}
	case dbFixedIndices:
		a.loadSearchIndices()
		if s.search.selected != "" {
			a.runSearchQuery()
		}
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
	a.NotifyDB()
	a.LoadDBOverview(s.sessionID, func(ov dbview.ServerOverview, err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.overviewLoad = false
		if err != nil {
			a.dbView.overviewErr = err.Error()
			a.NotifyDB()
			return
		}
		a.dbView.overview = ov
		a.NotifyDB()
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
	a.NotifyDB()
	a.SwitchDatabase(s.sessionID, dbName, func(ov dbview.ServerOverview, schemas []dbview.SchemaInfo, tables []dbview.TableInfo, err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.tablesLoad = false
		a.dbView.overviewLoad = false
		if err != nil {
			a.dbView.overviewErr = err.Error()
			a.NotifyDB()
			return
		}
		a.dbView.overview = ov
		a.dbView.schemas = schemas
		if len(schemas) > 0 {
			a.dbView.activeSchema = schemas[0].Name
		}
		a.dbView.tables = tables
		if dbview.NormalizeEngine(s.profile.Engine) == dbview.EngineRedis {
			a.NotifyDB()
			a.scanRedisKeys(true)
			return
		}
		if dbview.NormalizeEngine(s.profile.Engine).IsMongo() {
			a.dbView.mongo.selected = ""
			a.dbView.mongo.collections = nil
			a.dbView.mongo.result = nil
			a.NotifyDB()
			a.loadMongoCollections()
			return
		}
		if len(tables) > 0 {
			a.openTableTab(tables[0].Schema, tables[0].Name, nil)
			return
		}
		a.NotifyDB()
	})
}

func (a *App) switchActiveSchema(schema string) {
	s := &a.dbView
	s.activeSchema = schema
	a.NotifyDB()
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
	a.NotifyDB()
	a.LoadDBTables(s.sessionID, s.activeSchema, func(tables []dbview.TableInfo, err error) {
		if a.dbView.seq != seq {
			return
		}
		a.dbView.tablesLoad = false
		if err != nil {
			a.dbView.tablesErr = err.Error()
			a.NotifyDB()
			return
		}
		a.dbView.tables = tables
		a.NotifyDB()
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
