package dbview

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mssql "github.com/microsoft/go-mssqldb"
	"github.com/microsoft/go-mssqldb/msdsn"

	"github.com/Blinks44/hearth/internal/store"
)

type mssqlSession struct {
	mu       sync.RWMutex
	profile  store.DatabaseProfile
	creds    Credentials
	db       *sql.DB
	tunnel   *SSHTunnel
	timeout  time.Duration
	readOnly atomic.Bool
}

func openMSSQL(ctx context.Context, profile store.DatabaseProfile, creds Credentials) (SQLSession, error) {
	s := &mssqlSession{
		profile: profile,
		creds:   creds,
		timeout: EffectiveTimeout(profile),
	}
	s.readOnly.Store(EffectiveReadOnly(profile))

	if profile.SSHEnabled {
		tunnel, err := OpenSSHTunnel(ctx, SSHConfig{
			Host:       profile.SSHHost,
			Port:       profile.SSHPort,
			User:       profile.SSHUser,
			KeyPath:    profile.SSHKeyPath,
			Passphrase: creds.SSHPassphrase,
		})
		if err != nil {
			return nil, err
		}
		s.tunnel = tunnel
	}

	db, err := s.connectDB(ctx, profile.DBName)
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	s.db = db
	return s, nil
}

func (s *mssqlSession) connectDB(ctx context.Context, dbName string) (*sql.DB, error) {
	host := s.profile.Host
	if host == "" {
		host = "127.0.0.1"
	}
	port := s.profile.Port
	if port <= 0 {
		port = EngineMSSQL.DefaultPort()
	}
	user := s.profile.User
	if user == "" {
		user = "sa"
	}

	cfg := msdsn.Config{
		Host:        host,
		Port:        uint64(port),
		User:        user,
		Password:    s.creds.Password,
		Database:    dbName,
		AppName:     "Hearth",
		DialTimeout: 10 * time.Second,
	}

	switch TLSMode(s.profile.TLSMode) {
	case "", TLSOff:
		cfg.Encryption = msdsn.EncryptionDisabled
	case TLSPreferred, TLSRequired:
		cfg.Encryption = msdsn.EncryptionRequired
		cfg.TrustServerCertificate = true
	case TLSVerifyCA:
		tlsCfg, err := BuildTLSConfig(TLSVerifyCA, s.profile.TLSCAPath, host)
		if err != nil {
			return nil, err
		}
		cfg.Encryption = msdsn.EncryptionRequired
		cfg.TLSConfig = tlsCfg
	}

	connector := mssql.NewConnectorConfig(cfg)
	if s.tunnel != nil {
		connector.Dialer = s.tunnel
	}

	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)

	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := db.PingContext(pctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connect SQL Server: %w", err)
	}
	return db, nil
}

func (s *mssqlSession) currentDB() *sql.DB {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.db
}

func (s *mssqlSession) Engine() Engine { return EngineMSSQL }
func (s *mssqlSession) Profile() store.DatabaseProfile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.profile
}
func (s *mssqlSession) ReadOnly() bool      { return s.readOnly.Load() }
func (s *mssqlSession) SetReadOnly(ro bool) { s.readOnly.Store(ro) }

func (s *mssqlSession) Close() error {
	s.mu.Lock()
	db := s.db
	s.db = nil
	tunnel := s.tunnel
	s.tunnel = nil
	s.mu.Unlock()
	var firstErr error
	if db != nil {
		if err := db.Close(); err != nil {
			firstErr = err
		}
	}
	if tunnel != nil {
		if err := tunnel.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (s *mssqlSession) SwitchDatabase(ctx context.Context, dbName string) error {
	db, err := s.connectDB(ctx, dbName)
	if err != nil {
		return err
	}
	s.mu.Lock()
	old := s.db
	s.db = db
	s.profile.DBName = dbName
	s.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	return nil
}

func (s *mssqlSession) Ping(ctx context.Context) (time.Duration, error) {
	db := s.currentDB()
	if db == nil {
		return 0, fmt.Errorf("SQL Server session closed")
	}
	start := time.Now()
	pctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	if err := db.PingContext(pctx); err != nil {
		return 0, err
	}
	return time.Since(start), nil
}

func (s *mssqlSession) Overview(ctx context.Context) (ServerOverview, error) {
	db := s.currentDB()
	if db == nil {
		return ServerOverview{}, fmt.Errorf("SQL Server session closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	ov := ServerOverview{
		Engine:        EngineMSSQL,
		CurrentSchema: "dbo",
	}
	start := time.Now()
	var ver, curDB, collation sql.NullString
	if err := db.QueryRowContext(qctx, `
		SELECT
			CAST(SERVERPROPERTY('ProductVersion') AS NVARCHAR(128)),
			DB_NAME(),
			CAST(SERVERPROPERTY('Collation') AS NVARCHAR(128))
	`).Scan(&ver, &curDB, &collation); err != nil {
		return ov, fmt.Errorf("query SQL Server overview: %w", err)
	}
	ov.Latency = time.Since(start)
	ov.Version = ver.String
	ov.CurrentDatabase = curDB.String
	ov.Encoding = collation.String

	// Active connections & uptime.
	_ = db.QueryRowContext(qctx, `SELECT COUNT(*) FROM sys.dm_exec_sessions WHERE is_user_process = 1`).Scan(&ov.ActiveConnections)
	_ = db.QueryRowContext(qctx, `SELECT DATEDIFF(second, sqlserver_start_time, GETDATE()) FROM sys.dm_os_sys_info`).Scan(&ov.UptimeSeconds)

	// Databases list.
	if rows, err := db.QueryContext(qctx, `
		SELECT d.name,
		       COALESCE(SUSER_SNAME(d.owner_sid), ''),
		       COALESCE(d.collation_name, ''),
		       COALESCE(SUM(CAST(mf.size AS BIGINT)) * 8192, 0)
		FROM sys.databases d
		LEFT JOIN sys.master_files mf ON mf.database_id = d.database_id
		GROUP BY d.name, d.owner_sid, d.collation_name
		ORDER BY d.name
	`); err == nil {
		defer func() { _ = rows.Close() }()
		sysDBs := []string{"master", "tempdb", "model", "msdb"}
		for rows.Next() {
			var info DatabaseInfo
			if rows.Scan(&info.Name, &info.Owner, &info.Encoding, &info.SizeBytes) == nil {
				info.System = slices.Contains(sysDBs, strings.ToLower(info.Name))
				ov.Databases = append(ov.Databases, info)
			}
		}
	}

	// Active connections snapshot (best-effort; requires VIEW SERVER STATE on locked-down servers).
	if rows, err := db.QueryContext(qctx, `
		SELECT TOP 50
			CAST(s.session_id AS NVARCHAR(32)),
			COALESCE(DB_NAME(s.database_id), ''),
			COALESCE(s.program_name, ''),
			COALESCE(s.login_name, ''),
			COALESCE(s.status, ''),
			COALESCE(CAST(r.total_elapsed_time AS NVARCHAR(32)) + 'ms', ''),
			COALESCE(SUBSTRING(t.text, 1, 240), '')
		FROM sys.dm_exec_sessions s
		LEFT JOIN sys.dm_exec_requests r ON s.session_id = r.session_id
		OUTER APPLY sys.dm_exec_sql_text(r.sql_handle) t
		WHERE s.is_user_process = 1
		ORDER BY s.session_id
	`); err == nil {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var c ActiveConnection
			if rows.Scan(&c.PID, &c.Database, &c.AppName, &c.User, &c.State, &c.Duration, &c.Query) == nil {
				ov.Connections = append(ov.Connections, c)
			}
		}
	}

	return ov, nil
}

func (s *mssqlSession) Schemas(ctx context.Context) ([]SchemaInfo, error) {
	db := s.currentDB()
	if db == nil {
		return nil, fmt.Errorf("SQL Server session closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	rows, err := db.QueryContext(qctx, `
		SELECT s.name, COUNT(o.object_id)
		FROM sys.schemas s
		LEFT JOIN sys.objects o ON o.schema_id = s.schema_id AND o.type IN ('U', 'V')
		WHERE s.name NOT IN ('sys', 'INFORMATION_SCHEMA', 'guest')
		  AND s.name NOT LIKE 'db_%'
		GROUP BY s.name
		HAVING COUNT(o.object_id) > 0 OR s.name = 'dbo'
		ORDER BY CASE WHEN s.name = 'dbo' THEN 0 ELSE 1 END, s.name
	`)
	if err != nil {
		return nil, fmt.Errorf("list SQL Server schemas: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []SchemaInfo
	for rows.Next() {
		var sc SchemaInfo
		if err := rows.Scan(&sc.Name, &sc.TableCount); err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

func (s *mssqlSession) Tables(ctx context.Context, schema string) ([]TableInfo, error) {
	db := s.currentDB()
	if db == nil {
		return nil, fmt.Errorf("SQL Server session closed")
	}
	if schema == "" {
		schema = "dbo"
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	// Row estimates strictly from sys.dm_db_partition_stats (never SELECT COUNT(*)).
	rows, err := db.QueryContext(qctx, `
		SELECT s.name, o.name,
		       CASE WHEN o.type = 'V' THEN 'view' ELSE 'table' END,
		       CASE WHEN o.type = 'V' THEN -1 ELSE COALESCE(SUM(CASE WHEN p.index_id IN (0, 1) THEN p.row_count ELSE 0 END), 0) END,
		       CASE WHEN o.type = 'V' THEN -1 ELSE COALESCE(SUM(p.reserved_page_count) * 8192, -1) END
		FROM sys.objects o
		JOIN sys.schemas s ON s.schema_id = o.schema_id
		LEFT JOIN sys.dm_db_partition_stats p ON p.object_id = o.object_id
		WHERE s.name = @p1 AND o.type IN ('U', 'V')
		GROUP BY s.name, o.name, o.type
		ORDER BY o.type, o.name
	`, schema)
	if err != nil {
		return nil, fmt.Errorf("list SQL Server tables: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []TableInfo
	for rows.Next() {
		var t TableInfo
		if err := rows.Scan(&t.Schema, &t.Name, &t.Kind, &t.RowEstimate, &t.SizeBytes); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *mssqlSession) Structure(ctx context.Context, schema, table string) (TableStructure, error) {
	db := s.currentDB()
	if db == nil {
		return TableStructure{}, fmt.Errorf("SQL Server session closed")
	}
	if schema == "" {
		schema = "dbo"
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	st := TableStructure{
		Schema:      schema,
		Table:       table,
		Kind:        "table",
		RowEstimate: -1,
		SizeBytes:   -1,
		RowKeyKind:  RowKeyNone,
	}

	// Kind, row estimate, size.
	_ = db.QueryRowContext(qctx, `
		SELECT CASE WHEN o.type = 'V' THEN 'view' ELSE 'table' END,
		       CASE WHEN o.type = 'V' THEN -1 ELSE COALESCE(SUM(CASE WHEN p.index_id IN (0, 1) THEN p.row_count ELSE 0 END), 0) END,
		       CASE WHEN o.type = 'V' THEN -1 ELSE COALESCE(SUM(p.reserved_page_count) * 8192, -1) END
		FROM sys.objects o
		JOIN sys.schemas s ON s.schema_id = o.schema_id
		LEFT JOIN sys.dm_db_partition_stats p ON p.object_id = o.object_id
		WHERE s.name = @p1 AND o.name = @p2 AND o.type IN ('U', 'V')
		GROUP BY o.type
	`, schema, table).Scan(&st.Kind, &st.RowEstimate, &st.SizeBytes)

	// Columns.
	colRows, err := db.QueryContext(qctx, `
		SELECT c.column_id, c.name,
		       TYPE_NAME(c.user_type_id) +
		       CASE
		           WHEN TYPE_NAME(c.user_type_id) IN ('nvarchar', 'nchar') THEN '(' + CASE WHEN c.max_length = -1 THEN 'max' ELSE CAST(c.max_length/2 AS NVARCHAR(10)) END + ')'
		           WHEN TYPE_NAME(c.user_type_id) IN ('varchar', 'char', 'varbinary', 'binary') THEN '(' + CASE WHEN c.max_length = -1 THEN 'max' ELSE CAST(c.max_length AS NVARCHAR(10)) END + ')'
		           WHEN TYPE_NAME(c.user_type_id) IN ('decimal', 'numeric') THEN '(' + CAST(c.precision AS NVARCHAR(10)) + ',' + CAST(c.scale AS NVARCHAR(10)) + ')'
		           ELSE ''
		       END,
		       c.is_nullable,
		       COALESCE(dc.definition, ''),
		       c.is_identity
		FROM sys.columns c
		JOIN sys.objects o ON o.object_id = c.object_id
		JOIN sys.schemas s ON s.schema_id = o.schema_id
		LEFT JOIN sys.default_constraints dc ON dc.parent_object_id = c.object_id AND dc.parent_column_id = c.column_id
		WHERE s.name = @p1 AND o.name = @p2
		ORDER BY c.column_id
	`, schema, table)
	if err != nil {
		return st, fmt.Errorf("inspect SQL Server columns: %w", err)
	}
	defer func() { _ = colRows.Close() }()

	colIdx := map[string]int{}
	for colRows.Next() {
		var c ColumnInfo
		if err := colRows.Scan(&c.Ordinal, &c.Name, &c.Type, &c.Nullable, &c.Default, &c.AutoIncrement); err != nil {
			return st, err
		}
		colIdx[c.Name] = len(st.Columns)
		st.Columns = append(st.Columns, c)
	}

	// Foreign keys.
	if fkRows, err := db.QueryContext(qctx, `
		SELECT fk.name, pc.name, rs.name, rt.name, rc.name
		FROM sys.foreign_keys fk
		JOIN sys.foreign_key_columns fkc ON fkc.constraint_object_id = fk.object_id
		JOIN sys.objects pt ON pt.object_id = fk.parent_object_id
		JOIN sys.schemas ps ON ps.schema_id = pt.schema_id
		JOIN sys.columns pc ON pc.object_id = pt.object_id AND pc.column_id = fkc.parent_column_id
		JOIN sys.objects rt ON rt.object_id = fk.referenced_object_id
		JOIN sys.schemas rs ON rs.schema_id = rt.schema_id
		JOIN sys.columns rc ON rc.object_id = rt.object_id AND rc.column_id = fkc.referenced_column_id
		WHERE ps.name = @p1 AND pt.name = @p2
	`, schema, table); err == nil {
		defer func() { _ = fkRows.Close() }()
		for fkRows.Next() {
			var cname, colName, refSchema, refTable, refCol string
			if fkRows.Scan(&cname, &colName, &refSchema, &refTable, &refCol) == nil {
				if idx, ok := colIdx[colName]; ok {
					st.Columns[idx].ForeignKey = &ForeignKeyRef{
						ConstraintName: cname,
						RefSchema:      refSchema,
						RefTable:       refTable,
						RefColumn:      refCol,
					}
				}
			}
		}
	}

	// Indexes & primary key / unique not-null key detection.
	if idxRows, err := db.QueryContext(qctx, `
		SELECT i.name, i.is_unique, i.is_primary_key, i.type_desc, c.name
		FROM sys.indexes i
		JOIN sys.index_columns ic ON ic.object_id = i.object_id AND ic.index_id = i.index_id AND ic.is_included_column = 0
		JOIN sys.columns c ON c.object_id = i.object_id AND c.column_id = ic.column_id
		JOIN sys.objects o ON o.object_id = i.object_id
		JOIN sys.schemas s ON s.schema_id = o.schema_id
		WHERE s.name = @p1 AND o.name = @p2 AND i.name IS NOT NULL
		ORDER BY i.is_primary_key DESC, i.name, ic.key_ordinal
	`, schema, table); err == nil {
		defer func() { _ = idxRows.Close() }()
		byName := map[string]int{}
		for idxRows.Next() {
			var name, method, colName string
			var unique, primary bool
			if idxRows.Scan(&name, &unique, &primary, &method, &colName) != nil {
				continue
			}
			pos, ok := byName[name]
			if !ok {
				pos = len(st.Indexes)
				byName[name] = pos
				st.Indexes = append(st.Indexes, IndexInfo{
					Name:    name,
					Unique:  unique,
					Primary: primary,
					Method:  method,
				})
			}
			st.Indexes[pos].Columns = append(st.Indexes[pos].Columns, colName)
		}
	}

	for _, idx := range st.Indexes {
		if idx.Primary && len(idx.Columns) > 0 {
			st.RowKeyKind = RowKeyPK
			st.RowKeyCols = slices.Clone(idx.Columns)
			for _, cn := range idx.Columns {
				if pos, ok := colIdx[cn]; ok {
					st.Columns[pos].PrimaryKey = true
				}
			}
			break
		}
	}
	if st.RowKeyKind == RowKeyNone && st.Kind != "view" {
		for _, idx := range st.Indexes {
			if !idx.Unique || len(idx.Columns) == 0 {
				continue
			}
			allNotNull := true
			for _, cn := range idx.Columns {
				if pos, ok := colIdx[cn]; !ok || st.Columns[pos].Nullable {
					allNotNull = false
					break
				}
			}
			if allNotNull {
				st.RowKeyKind = RowKeyUnique
				st.RowKeyCols = slices.Clone(idx.Columns)
				for _, cn := range idx.Columns {
					if pos, ok := colIdx[cn]; ok {
						st.Columns[pos].UniqueNotNull = true
					}
				}
				break
			}
		}
	}

	// Build a clean CREATE TABLE / VIEW preview DDL.
	var ddl strings.Builder
	fmt.Fprintf(&ddl, "-- %s\n", QuoteTable(EngineMSSQL, schema, table))
	if st.Kind == "view" {
		var def sql.NullString
		_ = db.QueryRowContext(qctx, `
			SELECT OBJECT_DEFINITION(OBJECT_ID(@p1))
		`, QuoteTable(EngineMSSQL, schema, table)).Scan(&def)
		if def.String != "" {
			st.DDL = strings.TrimSpace(def.String)
		}
	} else if len(st.Columns) > 0 {
		fmt.Fprintf(&ddl, "CREATE TABLE %s (\n", QuoteTable(EngineMSSQL, schema, table))
		for i, c := range st.Columns {
			comma := ","
			if i == len(st.Columns)-1 {
				comma = ""
			}
			nullStr := "NOT NULL"
			if c.Nullable {
				nullStr = "NULL"
			}
			identStr := ""
			if c.AutoIncrement {
				identStr = " IDENTITY"
			}
			fmt.Fprintf(&ddl, "  %s %s%s %s%s\n", QuoteIdent(EngineMSSQL, c.Name), c.Type, identStr, nullStr, comma)
		}
		ddl.WriteString(");")
		st.DDL = ddl.String()
	}

	return st, nil
}

func (s *mssqlSession) FetchPage(ctx context.Context, req PageRequest) (PageResult, error) {
	db := s.currentDB()
	if db == nil {
		return PageResult{}, fmt.Errorf("SQL Server session closed")
	}
	if req.Schema == "" {
		req.Schema = "dbo"
	}
	st, err := s.Structure(ctx, req.Schema, req.Table)
	if err != nil {
		return PageResult{}, err
	}
	query, args, err := BuildSelectQuery(EngineMSSQL, req, st.Columns, false)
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

	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	start := time.Now()
	rows, err := db.QueryContext(qctx, query, args...)
	if err != nil {
		return PageResult{}, fmt.Errorf("fetch SQL Server page: %w", err)
	}
	defer func() { _ = rows.Close() }()

	qr, err := scanSQLRows(rows, start, SQLReadOnly)
	if err != nil {
		return PageResult{}, err
	}
	hasMore := len(qr.Rows) > limit
	if hasMore {
		qr.Rows = qr.Rows[:limit]
	}

	return PageResult{
		Columns:    st.Columns,
		Rows:       qr.Rows,
		Duration:   qr.Duration,
		SQL:        query,
		HasMore:    hasMore,
		RowKeyKind: st.RowKeyKind,
		RowKeyCols: st.RowKeyCols,
	}, nil
}

func (s *mssqlSession) ApplyStaged(ctx context.Context, plan StagedPlan) error {
	if s.ReadOnly() {
		return ErrReadOnly
	}
	db := s.currentDB()
	if db == nil {
		return fmt.Errorf("SQL Server session closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	tx, err := db.BeginTx(qctx, nil)
	if err != nil {
		return fmt.Errorf("begin SQL Server transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, stmt := range plan.Statements {
		if _, err := tx.ExecContext(qctx, stmt.SQL, stmt.Args...); err != nil {
			return fmt.Errorf("execute staged SQL: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit SQL Server transaction: %w", err)
	}
	return nil
}

func (s *mssqlSession) RunQuery(ctx context.Context, query string, explain bool) (QueryResult, error) {
	db := s.currentDB()
	if db == nil {
		return QueryResult{}, fmt.Errorf("SQL Server session closed")
	}
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return QueryResult{}, fmt.Errorf("empty SQL query")
	}
	analysis := ClassifySQL(trimmed)
	if s.ReadOnly() && analysis.Class != SQLReadOnly {
		return QueryResult{}, ErrReadOnly
	}

	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	start := time.Now()

	if explain {
		conn, err := db.Conn(qctx)
		if err != nil {
			return QueryResult{}, fmt.Errorf("acquire SQL Server connection for EXPLAIN: %w", err)
		}
		defer func() { _ = conn.Close() }()
		if _, err := conn.ExecContext(qctx, "SET SHOWPLAN_TEXT ON"); err != nil {
			return QueryResult{}, fmt.Errorf("enable SHOWPLAN_TEXT: %w", err)
		}
		defer func() { _, _ = conn.ExecContext(context.Background(), "SET SHOWPLAN_TEXT OFF") }()

		rows, err := conn.QueryContext(qctx, trimmed)
		if err != nil {
			return QueryResult{}, fmt.Errorf("SQL Server EXPLAIN: %w", err)
		}
		defer func() { _ = rows.Close() }()
		var lines []string
		for {
			for rows.Next() {
				var line sql.NullString
				if rows.Scan(&line) == nil && line.String != "" {
					lines = append(lines, line.String)
				}
			}
			if !rows.NextResultSet() {
				break
			}
		}
		return QueryResult{
			Duration:    time.Since(start),
			ExplainText: strings.Join(lines, "\n"),
			Class:       analysis.Class,
		}, nil
	}

	if analysis.Class == SQLReadOnly {
		rows, err := db.QueryContext(qctx, trimmed)
		if err != nil {
			return QueryResult{}, fmt.Errorf("query SQL Server: %w", err)
		}
		defer func() { _ = rows.Close() }()
		return scanSQLRows(rows, start, analysis.Class)
	}

	res, err := db.ExecContext(qctx, trimmed)
	if err != nil {
		return QueryResult{}, fmt.Errorf("execute SQL Server statement: %w", err)
	}
	affected, _ := res.RowsAffected()
	return QueryResult{
		RowsAffected: affected,
		Duration:     time.Since(start),
		Class:        analysis.Class,
	}, nil
}
