package dbview

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver

	"github.com/Blinks44/hearth/internal/store"
)

type sqliteSession struct {
	profile  store.DatabaseProfile
	filePath string
	db       *sql.DB
	timeout  time.Duration
	readOnly atomic.Bool
}

func openSQLite(ctx context.Context, profile store.DatabaseProfile) (SQLSession, error) {
	path := strings.TrimSpace(profile.File)
	if path == "" {
		return nil, fmt.Errorf("SQLite file path is empty")
	}
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			path = filepath.Join(home, path[2:])
		}
	}
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("open SQLite file %q: %w", path, err)
	}

	dsn := path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open SQLite: %w", err)
	}
	db.SetMaxOpenConns(1)

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping SQLite %q: %w", path, err)
	}

	s := &sqliteSession{
		profile:  profile,
		filePath: path,
		db:       db,
		timeout:  EffectiveTimeout(profile),
	}
	s.readOnly.Store(profile.ReadOnly)
	return s, nil
}

func (s *sqliteSession) Engine() Engine                 { return EngineSQLite }
func (s *sqliteSession) Profile() store.DatabaseProfile { return s.profile }
func (s *sqliteSession) ReadOnly() bool                 { return s.readOnly.Load() }
func (s *sqliteSession) SetReadOnly(ro bool)            { s.readOnly.Store(ro) }
func (s *sqliteSession) Close() error                   { return s.db.Close() }

func (s *sqliteSession) SwitchDatabase(_ context.Context, _ string) error {
	return nil
}

func (s *sqliteSession) Ping(ctx context.Context) (time.Duration, error) {
	start := time.Now()
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	if err := s.db.PingContext(qctx); err != nil {
		return 0, err
	}
	return time.Since(start), nil
}

func (s *sqliteSession) Overview(ctx context.Context) (ServerOverview, error) {
	start := time.Now()
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	var ver string
	_ = s.db.QueryRowContext(qctx, "SELECT sqlite_version()").Scan(&ver)
	var enc string
	_ = s.db.QueryRowContext(qctx, "PRAGMA encoding").Scan(&enc)

	var tableCount int
	_ = s.db.QueryRowContext(qctx, `SELECT count(*) FROM sqlite_master WHERE type IN ('table','view') AND name NOT LIKE 'sqlite_%'`).Scan(&tableCount)

	var sizeBytes int64
	if info, err := os.Stat(s.filePath); err == nil {
		sizeBytes = info.Size()
	}

	dbName := filepath.Base(s.filePath)
	return ServerOverview{
		Engine:            EngineSQLite,
		Version:           ver,
		Latency:           time.Since(start),
		CurrentDatabase:   dbName,
		CurrentSchema:     "main",
		DataDir:           s.filePath,
		Encoding:          enc,
		ActiveConnections: 1,
		MaxConnections:    1,
		Databases: []DatabaseInfo{
			{
				Name:        dbName,
				Encoding:    enc,
				SizeBytes:   sizeBytes,
				SchemaCount: 1,
				TableCount:  tableCount,
			},
		},
	}, nil
}

func (s *sqliteSession) Schemas(ctx context.Context) ([]SchemaInfo, error) {
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	var tableCount int
	_ = s.db.QueryRowContext(qctx, `SELECT count(*) FROM sqlite_master WHERE type IN ('table','view') AND name NOT LIKE 'sqlite_%'`).Scan(&tableCount)
	return []SchemaInfo{{Name: "main", TableCount: tableCount}}, nil
}

func (s *sqliteSession) Tables(ctx context.Context, _ string) ([]TableInfo, error) {
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	// Check if sqlite_stat1 exists for approximate row estimates (never SELECT COUNT(*)).
	statEstimates := map[string]int64{}
	var statExists int
	_ = s.db.QueryRowContext(qctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name='sqlite_stat1'`).Scan(&statExists)
	if statExists > 0 {
		if rows, err := s.db.QueryContext(qctx, `SELECT tbl, stat FROM sqlite_stat1`); err == nil {
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var tbl, stat string
				if rows.Scan(&tbl, &stat) == nil {
					if first, _, _ := strings.Cut(stat, " "); first != "" {
						if n, convErr := strconv.ParseInt(first, 10, 64); convErr == nil {
							if cur, ok := statEstimates[tbl]; !ok || n > cur {
								statEstimates[tbl] = n
							}
						}
					}
				}
			}
		}
	}

	rows, err := s.db.QueryContext(qctx, `
		SELECT name, type
		FROM sqlite_master
		WHERE type IN ('table', 'view') AND name NOT LIKE 'sqlite_%'
		ORDER BY type ASC, name ASC`)
	if err != nil {
		return nil, fmt.Errorf("list SQLite tables: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []TableInfo
	for rows.Next() {
		var name, kind string
		if err := rows.Scan(&name, &kind); err != nil {
			return nil, err
		}
		est := int64(-1)
		if n, ok := statEstimates[name]; ok {
			est = n
		}
		out = append(out, TableInfo{
			Schema:      "main",
			Name:        name,
			Kind:        kind,
			RowEstimate: est,
			SizeBytes:   -1,
		})
	}
	return out, rows.Err()
}

func (s *sqliteSession) Structure(ctx context.Context, _, table string) (TableStructure, error) {
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	st := TableStructure{
		Schema:      "main",
		Table:       table,
		Kind:        "table",
		RowEstimate: -1,
		SizeBytes:   -1,
		RowKeyKind:  RowKeyNone,
	}

	var sqlText sql.NullString
	var objType string
	if err := s.db.QueryRowContext(qctx, `SELECT type, sql FROM sqlite_master WHERE name = ? AND type IN ('table', 'view')`, table).Scan(&objType, &sqlText); err == nil {
		st.Kind = objType
		st.DDL = sqlText.String
	}

	// Columns via PRAGMA table_info
	rows, err := s.db.QueryContext(qctx, "PRAGMA table_info("+QuoteIdent(EngineSQLite, table)+")")
	if err != nil {
		return st, fmt.Errorf("inspect SQLite columns for %q: %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	type pkCol struct {
		order int
		name  string
	}
	var pkCols []pkCol
	colNotNull := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return st, err
		}
		col := ColumnInfo{
			Ordinal:    cid + 1,
			Name:       name,
			Type:       colType,
			Nullable:   notNull == 0 && pk == 0,
			Default:    dflt.String,
			PrimaryKey: pk > 0,
		}
		if notNull != 0 || pk > 0 {
			colNotNull[name] = true
		}
		if pk > 0 {
			pkCols = append(pkCols, pkCol{order: pk, name: name})
		}
		st.Columns = append(st.Columns, col)
	}
	if err := rows.Err(); err != nil {
		return st, err
	}
	if len(pkCols) == 1 {
		for i := range st.Columns {
			if st.Columns[i].Name == pkCols[0].name && strings.EqualFold(strings.TrimSpace(st.Columns[i].Type), "INTEGER") {
				st.Columns[i].AutoIncrement = true
				break
			}
		}
	}

	// Foreign keys via PRAGMA foreign_key_list
	if fkRows, err := s.db.QueryContext(qctx, "PRAGMA foreign_key_list("+QuoteIdent(EngineSQLite, table)+")"); err == nil {
		defer func() { _ = fkRows.Close() }()
		fkByCol := map[string]*ForeignKeyRef{}
		for fkRows.Next() {
			var id, seq int
			var refTable, fromCol, toCol, onUpdate, onDelete, match string
			if fkRows.Scan(&id, &seq, &refTable, &fromCol, &toCol, &onUpdate, &onDelete, &match) == nil {
				fkByCol[fromCol] = &ForeignKeyRef{
					ConstraintName: fmt.Sprintf("fk_%d", id),
					RefSchema:      "main",
					RefTable:       refTable,
					RefColumn:      toCol,
				}
			}
		}
		for i := range st.Columns {
			if fk, ok := fkByCol[st.Columns[i].Name]; ok {
				st.Columns[i].ForeignKey = fk
			}
		}
	}

	// Indexes via PRAGMA index_list + PRAGMA index_info
	type rawIndex struct {
		name    string
		unique  bool
		origin  string
		partial bool
	}
	var rawIndexes []rawIndex
	if idxRows, err := s.db.QueryContext(qctx, "PRAGMA index_list("+QuoteIdent(EngineSQLite, table)+")"); err == nil {
		for idxRows.Next() {
			var seq, unique, partial int
			var idxName, origin string
			if idxRows.Scan(&seq, &idxName, &unique, &origin, &partial) == nil {
				rawIndexes = append(rawIndexes, rawIndex{
					name:    idxName,
					unique:  unique != 0,
					origin:  origin,
					partial: partial != 0,
				})
			}
		}
		_ = idxRows.Close()
	}

	var uniqueNotNullCols []string
	for _, ri := range rawIndexes {
		var idxCols []string
		if iiRows, err := s.db.QueryContext(qctx, "PRAGMA index_info("+QuoteIdent(EngineSQLite, ri.name)+")"); err == nil {
			for iiRows.Next() {
				var seqno, cid int
				var colName sql.NullString
				if iiRows.Scan(&seqno, &cid, &colName) == nil && colName.Valid {
					idxCols = append(idxCols, colName.String)
				}
			}
			_ = iiRows.Close()
		}
		st.Indexes = append(st.Indexes, IndexInfo{
			Name:    ri.name,
			Columns: idxCols,
			Unique:  ri.unique,
			Primary: ri.origin == "pk",
			Method:  "BTREE",
		})
		if ri.unique && !ri.partial && len(idxCols) > 0 && len(uniqueNotNullCols) == 0 {
			allNN := true
			for _, cn := range idxCols {
				if !colNotNull[cn] {
					allNN = false
					break
				}
			}
			if allNN {
				uniqueNotNullCols = idxCols
			}
		}
	}

	// Resolve row identifier hierarchy: PK -> NOT NULL UNIQUE -> SQLite rowid (unless WITHOUT ROWID).
	if st.Kind != "view" {
		if len(pkCols) > 0 {
			slices.SortFunc(pkCols, func(a, b pkCol) int { return a.order - b.order })
			st.RowKeyKind = RowKeyPK
			for _, pk := range pkCols {
				st.RowKeyCols = append(st.RowKeyCols, pk.name)
			}
		} else if len(uniqueNotNullCols) > 0 {
			st.RowKeyKind = RowKeyUnique
			st.RowKeyCols = uniqueNotNullCols
			for i := range st.Columns {
				if slices.Contains(uniqueNotNullCols, st.Columns[i].Name) {
					st.Columns[i].UniqueNotNull = true
				}
			}
		} else if !strings.Contains(strings.ToUpper(st.DDL), "WITHOUT ROWID") {
			st.RowKeyKind = RowKeyRowID
		}
	}

	return st, nil
}

func (s *sqliteSession) FetchPage(ctx context.Context, req PageRequest) (PageResult, error) {
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	st, err := s.Structure(qctx, req.Schema, req.Table)
	if err != nil {
		return PageResult{}, err
	}

	includeRowID := st.RowKeyKind == RowKeyRowID
	query, args, err := BuildSelectQuery(EngineSQLite, req, st.Columns, includeRowID)
	if err != nil {
		return PageResult{}, err
	}

	limit := req.Limit
	if limit <= 0 {
		limit = DefaultPageLimit
	}
	if limit > MaxPageLimit {
		limit = MaxPageLimit
	}

	start := time.Now()
	rows, err := s.db.QueryContext(qctx, query, args...)
	if err != nil {
		return PageResult{}, fmt.Errorf("query %q: %w", req.Table, err)
	}
	defer func() { _ = rows.Close() }()

	colNames, err := rows.Columns()
	if err != nil {
		return PageResult{}, err
	}
	res := PageResult{
		Columns:    st.Columns,
		SQL:        query,
		RowKeyKind: st.RowKeyKind,
		RowKeyCols: st.RowKeyCols,
	}

	raw := make([]any, len(colNames))
	dest := make([]any, len(colNames))
	for i := range raw {
		dest[i] = &raw[i]
	}

	for rows.Next() {
		if len(res.Rows) >= limit {
			res.HasMore = true
			break
		}
		if err := rows.Scan(dest...); err != nil {
			return PageResult{}, err
		}
		startCol := 0
		if includeRowID {
			res.RowIDs = append(res.RowIDs, FormatCellValue(raw[0]).Text)
			startCol = 1
		}
		rowVals := make([]CellValue, 0, len(colNames)-startCol)
		for i := startCol; i < len(colNames); i++ {
			rowVals = append(rowVals, FormatCellValue(raw[i]))
		}
		res.Rows = append(res.Rows, rowVals)
	}
	res.Duration = time.Since(start)
	return res, rows.Err()
}

func (s *sqliteSession) ApplyStaged(ctx context.Context, plan StagedPlan) error {
	if s.ReadOnly() {
		return ErrReadOnly
	}
	if len(plan.Statements) == 0 {
		return nil
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	tx, err := s.db.BeginTx(qctx, nil)
	if err != nil {
		return fmt.Errorf("begin SQLite transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, stmt := range plan.Statements {
		if _, err := tx.ExecContext(qctx, stmt.SQL, stmt.Args...); err != nil {
			return fmt.Errorf("execute staged SQL: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit SQLite transaction: %w", err)
	}
	return nil
}

func (s *sqliteSession) RunQuery(ctx context.Context, query string, explain bool) (QueryResult, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return QueryResult{}, fmt.Errorf("empty SQL query")
	}
	analysis := ClassifySQL(trimmed)
	if s.ReadOnly() && analysis.Class != SQLReadOnly {
		return QueryResult{Class: analysis.Class}, ErrReadOnly
	}

	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	start := time.Now()
	if explain {
		rows, err := s.db.QueryContext(qctx, "EXPLAIN QUERY PLAN "+trimmed)
		if err != nil {
			return QueryResult{Class: analysis.Class}, fmt.Errorf("EXPLAIN QUERY PLAN: %w", err)
		}
		defer func() { _ = rows.Close() }()
		var lines []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if rows.Scan(&id, &parent, &notused, &detail) == nil {
				lines = append(lines, fmt.Sprintf("%d | %s", id, detail))
			}
		}
		return QueryResult{
			Duration:    time.Since(start),
			ExplainText: strings.Join(lines, "\n"),
			Class:       analysis.Class,
		}, rows.Err()
	}

	if analysis.Class == SQLReadOnly {
		rows, err := s.db.QueryContext(qctx, trimmed)
		if err != nil {
			return QueryResult{Class: analysis.Class}, err
		}
		defer func() { _ = rows.Close() }()
		return scanSQLRows(rows, start, analysis.Class)
	}

	res, err := s.db.ExecContext(qctx, trimmed)
	if err != nil {
		return QueryResult{Class: analysis.Class}, err
	}
	affected, _ := res.RowsAffected()
	return QueryResult{
		RowsAffected: affected,
		Duration:     time.Since(start),
		Class:        analysis.Class,
	}, nil
}

func scanSQLRows(rows *sql.Rows, start time.Time, cls SQLClass) (QueryResult, error) {
	cols, err := rows.Columns()
	if err != nil {
		return QueryResult{Class: cls}, err
	}
	out := QueryResult{
		Columns: cols,
		Class:   cls,
	}
	raw := make([]any, len(cols))
	dest := make([]any, len(cols))
	for i := range raw {
		dest[i] = &raw[i]
	}
	for rows.Next() {
		if len(out.Rows) >= MaxQueryResultRows {
			out.Truncated = true
			break
		}
		if err := rows.Scan(dest...); err != nil {
			return QueryResult{Class: cls}, err
		}
		rowVals := make([]CellValue, len(cols))
		for i := range cols {
			rowVals[i] = FormatCellValue(raw[i])
		}
		out.Rows = append(out.Rows, rowVals)
	}
	out.Duration = time.Since(start)
	return out, rows.Err()
}
