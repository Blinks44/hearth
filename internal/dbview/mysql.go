package dbview

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/Blinks44/hearth/internal/store"
)

var (
	mysqlDialOnce  sync.Once
	mysqlDialSeq   atomic.Uint64
	mysqlDialTable sync.Map // key: string -> *SSHTunnel
	mysqlTLSSeq    atomic.Uint64
)

const mysqlSSHNetwork = "hearth-ssh"

func registerMySQLSSHDialer() {
	mysqlDialOnce.Do(func() {
		mysql.RegisterDialContext(mysqlSSHNetwork, func(ctx context.Context, addr string) (net.Conn, error) {
			id, target, ok := strings.Cut(addr, "|")
			if !ok {
				return nil, fmt.Errorf("invalid SSH dial address")
			}
			v, loaded := mysqlDialTable.Load(id)
			if !loaded {
				return nil, fmt.Errorf("SSH tunnel closed")
			}
			return v.(*SSHTunnel).DialContext(ctx, "tcp", target)
		})
	})
}

type mysqlSession struct {
	mu       sync.RWMutex
	engine   Engine
	profile  store.DatabaseProfile
	creds    Credentials
	db       *sql.DB
	tunnel   *SSHTunnel
	dialID   string
	tlsName  string
	timeout  time.Duration
	readOnly atomic.Bool
}

func openMySQL(ctx context.Context, engine Engine, profile store.DatabaseProfile, creds Credentials) (SQLSession, error) {
	s := &mysqlSession{
		engine:  engine,
		profile: profile,
		creds:   creds,
		timeout: EffectiveTimeout(profile),
	}
	s.readOnly.Store(EffectiveReadOnly(profile))

	if profile.SSHEnabled {
		registerMySQLSSHDialer()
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
		s.dialID = strconv.FormatUint(mysqlDialSeq.Add(1), 10)
		mysqlDialTable.Store(s.dialID, tunnel)
	}

	db, tlsName, err := s.connectDB(ctx, profile.DBName)
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	s.db = db
	s.tlsName = tlsName
	return s, nil
}

func (s *mysqlSession) connectDB(ctx context.Context, dbName string) (*sql.DB, string, error) {
	host := s.profile.Host
	if host == "" {
		host = "127.0.0.1"
	}
	port := s.profile.Port
	if port <= 0 {
		port = EngineMySQL.DefaultPort()
	}
	user := s.profile.User
	if user == "" {
		user = "root"
	}

	cfg := mysql.NewConfig()
	cfg.User = user
	cfg.Passwd = s.creds.Password
	cfg.DBName = dbName
	cfg.Timeout = 10 * time.Second
	cfg.ReadTimeout = s.timeout + 2*time.Second
	cfg.WriteTimeout = s.timeout + 2*time.Second
	cfg.ParseTime = false
	cfg.AllowNativePasswords = true

	addr := net.JoinHostPort(host, strconv.Itoa(port))
	if s.tunnel != nil {
		cfg.Net = mysqlSSHNetwork
		cfg.Addr = s.dialID + "|" + addr
	} else {
		cfg.Net = "tcp"
		cfg.Addr = addr
	}

	var tlsName string
	switch TLSMode(s.profile.TLSMode) {
	case "", TLSOff:
		cfg.TLSConfig = "false"
	case TLSPreferred:
		cfg.TLSConfig = "preferred"
	case TLSRequired:
		cfg.TLSConfig = "skip-verify"
	case TLSVerifyCA:
		tlsCfg, err := BuildTLSConfig(TLSVerifyCA, s.profile.TLSCAPath, host)
		if err != nil {
			return nil, "", err
		}
		tlsName = "hearth-tls-" + strconv.FormatUint(mysqlTLSSeq.Add(1), 10)
		if err := mysql.RegisterTLSConfig(tlsName, tlsCfg); err != nil {
			return nil, "", fmt.Errorf("register MySQL TLS config: %w", err)
		}
		cfg.TLSConfig = tlsName
	}

	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		if tlsName != "" {
			mysql.DeregisterTLSConfig(tlsName)
		}
		return nil, "", fmt.Errorf("open MySQL: %w", err)
	}
	db.SetMaxOpenConns(3)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(60 * time.Second)

	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		if tlsName != "" {
			mysql.DeregisterTLSConfig(tlsName)
		}
		return nil, "", fmt.Errorf("ping MySQL (%s): %w", addr, err)
	}
	// Apply best-effort server-side query timeout (MySQL 5.7.8+ supports max_execution_time).
	_, _ = db.ExecContext(pingCtx, fmt.Sprintf("SET SESSION max_execution_time = %d", s.timeout.Milliseconds()))
	return db, tlsName, nil
}

func (s *mysqlSession) currentDB() *sql.DB {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.db
}

func (s *mysqlSession) Engine() Engine { return s.engine }
func (s *mysqlSession) Profile() store.DatabaseProfile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.profile
}
func (s *mysqlSession) ReadOnly() bool      { return s.readOnly.Load() }
func (s *mysqlSession) SetReadOnly(ro bool) { s.readOnly.Store(ro) }

func (s *mysqlSession) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var err error
	if s.db != nil {
		err = s.db.Close()
		s.db = nil
	}
	if s.tlsName != "" {
		mysql.DeregisterTLSConfig(s.tlsName)
		s.tlsName = ""
	}
	if s.dialID != "" {
		mysqlDialTable.Delete(s.dialID)
		s.dialID = ""
	}
	if s.tunnel != nil {
		if terr := s.tunnel.Close(); terr != nil && err == nil {
			err = terr
		}
		s.tunnel = nil
	}
	return err
}

func (s *mysqlSession) SwitchDatabase(ctx context.Context, dbName string) error {
	dbName = strings.TrimSpace(dbName)
	if dbName == "" {
		return nil
	}
	newDB, newTLS, err := s.connectDB(ctx, dbName)
	if err != nil {
		return err
	}
	s.mu.Lock()
	oldDB := s.db
	oldTLS := s.tlsName
	s.db = newDB
	s.tlsName = newTLS
	s.profile.DBName = dbName
	s.mu.Unlock()
	if oldDB != nil {
		_ = oldDB.Close()
	}
	if oldTLS != "" {
		mysql.DeregisterTLSConfig(oldTLS)
	}
	return nil
}

func (s *mysqlSession) Ping(ctx context.Context) (time.Duration, error) {
	db := s.currentDB()
	if db == nil {
		return 0, fmt.Errorf("session is closed")
	}
	start := time.Now()
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	if err := db.PingContext(qctx); err != nil {
		return 0, err
	}
	return time.Since(start), nil
}

func (s *mysqlSession) Overview(ctx context.Context) (ServerOverview, error) {
	db := s.currentDB()
	if db == nil {
		return ServerOverview{}, fmt.Errorf("session is closed")
	}
	start := time.Now()
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	ov := ServerOverview{Engine: s.engine}
	var curDB sql.NullString
	_ = db.QueryRowContext(qctx, "SELECT VERSION(), DATABASE(), @@character_set_server, @@datadir, @@max_connections").
		Scan(&ov.Version, &curDB, &ov.Encoding, &ov.DataDir, &ov.MaxConnections)
	ov.CurrentDatabase = curDB.String
	ov.CurrentSchema = curDB.String
	ov.Latency = time.Since(start)

	if rows, err := db.QueryContext(qctx, `
		SELECT s.SCHEMA_NAME,
		       s.DEFAULT_CHARACTER_SET_NAME,
		       COALESCE(COUNT(t.TABLE_NAME), 0),
		       COALESCE(SUM(COALESCE(t.DATA_LENGTH, 0) + COALESCE(t.INDEX_LENGTH, 0)), 0)
		FROM information_schema.SCHEMATA s
		LEFT JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = s.SCHEMA_NAME
		GROUP BY s.SCHEMA_NAME, s.DEFAULT_CHARACTER_SET_NAME
		ORDER BY s.SCHEMA_NAME ASC`); err == nil {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var info DatabaseInfo
			if rows.Scan(&info.Name, &info.Encoding, &info.TableCount, &info.SizeBytes) == nil {
				info.SchemaCount = 1
				info.System = slices.Contains([]string{"information_schema", "mysql", "performance_schema", "sys"}, info.Name)
				ov.Databases = append(ov.Databases, info)
			}
		}
	}

	if rows, err := db.QueryContext(qctx, "SHOW PROCESSLIST"); err == nil {
		defer func() { _ = rows.Close() }()
		cols, _ := rows.Columns()
		raw := make([]any, len(cols))
		dest := make([]any, len(cols))
		for i := range raw {
			dest[i] = &raw[i]
		}
		for rows.Next() {
			if rows.Scan(dest...) != nil {
				continue
			}
			get := func(i int) string {
				if i >= len(raw) || raw[i] == nil {
					return ""
				}
				return FormatCellValue(raw[i]).Text
			}
			ac := ActiveConnection{
				PID:      get(0),
				User:     get(1),
				Database: get(3),
				State:    get(4),
				Duration: get(5) + " s",
				Query:    get(7),
			}
			ov.Connections = append(ov.Connections, ac)
		}
		ov.ActiveConnections = len(ov.Connections)
	}
	return ov, nil
}

func (s *mysqlSession) Schemas(ctx context.Context) ([]SchemaInfo, error) {
	db := s.currentDB()
	if db == nil {
		return nil, fmt.Errorf("session is closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	rows, err := db.QueryContext(qctx, `
		SELECT s.SCHEMA_NAME, COUNT(t.TABLE_NAME)
		FROM information_schema.SCHEMATA s
		LEFT JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = s.SCHEMA_NAME
		WHERE s.SCHEMA_NAME NOT IN ('information_schema', 'mysql', 'performance_schema', 'sys')
		GROUP BY s.SCHEMA_NAME
		ORDER BY s.SCHEMA_NAME ASC`)
	if err != nil {
		return nil, fmt.Errorf("list MySQL databases: %w", err)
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

func (s *mysqlSession) Tables(ctx context.Context, schema string) ([]TableInfo, error) {
	db := s.currentDB()
	if db == nil {
		return nil, fmt.Errorf("session is closed")
	}
	if schema == "" {
		schema = s.Profile().DBName
	}
	if schema == "" {
		return nil, nil
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	// Row estimates strictly from information_schema.TABLES (never SELECT COUNT(*)).
	rows, err := db.QueryContext(qctx, `
		SELECT TABLE_SCHEMA,
		       TABLE_NAME,
		       CASE WHEN TABLE_TYPE = 'VIEW' THEN 'view' ELSE 'table' END,
		       COALESCE(TABLE_ROWS, -1),
		       COALESCE(DATA_LENGTH, 0) + COALESCE(INDEX_LENGTH, 0)
		FROM information_schema.TABLES
		WHERE TABLE_SCHEMA = ?
		ORDER BY (TABLE_TYPE = 'VIEW') ASC, TABLE_NAME ASC`, schema)
	if err != nil {
		return nil, fmt.Errorf("list MySQL tables in %q: %w", schema, err)
	}
	defer func() { _ = rows.Close() }()

	var out []TableInfo
	for rows.Next() {
		var ti TableInfo
		if err := rows.Scan(&ti.Schema, &ti.Name, &ti.Kind, &ti.RowEstimate, &ti.SizeBytes); err != nil {
			return nil, err
		}
		out = append(out, ti)
	}
	return out, rows.Err()
}

func (s *mysqlSession) Structure(ctx context.Context, schema, table string) (TableStructure, error) {
	db := s.currentDB()
	if db == nil {
		return TableStructure{}, fmt.Errorf("session is closed")
	}
	if schema == "" {
		schema = s.Profile().DBName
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

	_ = db.QueryRowContext(qctx, `
		SELECT CASE WHEN TABLE_TYPE = 'VIEW' THEN 'view' ELSE 'table' END,
		       COALESCE(TABLE_ROWS, -1),
		       COALESCE(DATA_LENGTH, 0) + COALESCE(INDEX_LENGTH, 0)
		FROM information_schema.TABLES
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?`, schema, table).Scan(&st.Kind, &st.RowEstimate, &st.SizeBytes)

	// Columns
	colRows, err := db.QueryContext(qctx, `
		SELECT ORDINAL_POSITION, COLUMN_NAME, COLUMN_TYPE, IS_NULLABLE, COLUMN_DEFAULT, COLUMN_KEY, EXTRA
		FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
		ORDER BY ORDINAL_POSITION`, schema, table)
	if err != nil {
		return st, fmt.Errorf("inspect MySQL columns for %s.%s: %w", schema, table, err)
	}
	defer func() { _ = colRows.Close() }()

	colNotNull := map[string]bool{}
	var pkCols []string
	for colRows.Next() {
		var col ColumnInfo
		var nullable, colKey, extra string
		var dflt sql.NullString
		if err := colRows.Scan(&col.Ordinal, &col.Name, &col.Type, &nullable, &dflt, &colKey, &extra); err != nil {
			return st, err
		}
		col.Nullable = strings.EqualFold(nullable, "YES")
		col.Default = dflt.String
		col.PrimaryKey = colKey == "PRI"
		col.AutoIncrement = strings.Contains(strings.ToLower(extra), "auto_increment")
		if !col.Nullable {
			colNotNull[col.Name] = true
		}
		if col.PrimaryKey {
			pkCols = append(pkCols, col.Name)
		}
		st.Columns = append(st.Columns, col)
	}
	if err := colRows.Err(); err != nil {
		return st, err
	}

	// Foreign keys
	if fkRows, err := db.QueryContext(qctx, `
		SELECT CONSTRAINT_NAME, COLUMN_NAME, REFERENCED_TABLE_SCHEMA, REFERENCED_TABLE_NAME, REFERENCED_COLUMN_NAME
		FROM information_schema.KEY_COLUMN_USAGE
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? AND REFERENCED_TABLE_NAME IS NOT NULL`, schema, table); err == nil {
		defer func() { _ = fkRows.Close() }()
		fkByCol := map[string]*ForeignKeyRef{}
		for fkRows.Next() {
			var cname, colName, refSchema, refTable, refCol string
			if fkRows.Scan(&cname, &colName, &refSchema, &refTable, &refCol) == nil {
				fkByCol[colName] = &ForeignKeyRef{
					ConstraintName: cname,
					RefSchema:      refSchema,
					RefTable:       refTable,
					RefColumn:      refCol,
				}
			}
		}
		for i := range st.Columns {
			if fk, ok := fkByCol[st.Columns[i].Name]; ok {
				st.Columns[i].ForeignKey = fk
			}
		}
	}

	// Indexes
	var uniqueNNCols []string
	if idxRows, err := db.QueryContext(qctx, `
		SELECT INDEX_NAME, NON_UNIQUE, COLUMN_NAME, INDEX_TYPE
		FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
		ORDER BY INDEX_NAME, SEQ_IN_INDEX`, schema, table); err == nil {
		defer func() { _ = idxRows.Close() }()
		byName := map[string]*IndexInfo{}
		var order []string
		for idxRows.Next() {
			var name, colName, idxType string
			var nonUnique int
			if idxRows.Scan(&name, &nonUnique, &colName, &idxType) != nil {
				continue
			}
			idx, ok := byName[name]
			if !ok {
				idx = &IndexInfo{
					Name:    name,
					Unique:  nonUnique == 0,
					Primary: name == "PRIMARY",
					Method:  idxType,
				}
				byName[name] = idx
				order = append(order, name)
			}
			idx.Columns = append(idx.Columns, colName)
		}
		for _, name := range order {
			idx := *byName[name]
			st.Indexes = append(st.Indexes, idx)
			if idx.Unique && !idx.Primary && len(idx.Columns) > 0 && len(uniqueNNCols) == 0 {
				allNN := true
				for _, cn := range idx.Columns {
					if !colNotNull[cn] {
						allNN = false
						break
					}
				}
				if allNN {
					uniqueNNCols = idx.Columns
				}
			}
		}
	}

	if st.Kind != "view" {
		if len(pkCols) > 0 {
			st.RowKeyKind = RowKeyPK
			st.RowKeyCols = pkCols
		} else if len(uniqueNNCols) > 0 {
			st.RowKeyKind = RowKeyUnique
			st.RowKeyCols = uniqueNNCols
			for i := range st.Columns {
				if slices.Contains(uniqueNNCols, st.Columns[i].Name) {
					st.Columns[i].UniqueNotNull = true
				}
			}
		}
	}

	// DDL via SHOW CREATE TABLE
	if row := db.QueryRowContext(qctx, "SHOW CREATE TABLE "+QuoteTable(s.engine, schema, table)); row != nil {
		var name, createSQL string
		if row.Scan(&name, &createSQL) == nil {
			st.DDL = createSQL
		}
	}

	return st, nil
}

func (s *mysqlSession) FetchPage(ctx context.Context, req PageRequest) (PageResult, error) {
	db := s.currentDB()
	if db == nil {
		return PageResult{}, fmt.Errorf("session is closed")
	}
	if req.Schema == "" {
		req.Schema = s.Profile().DBName
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	st, err := s.Structure(qctx, req.Schema, req.Table)
	if err != nil {
		return PageResult{}, err
	}

	query, args, err := BuildSelectQuery(s.engine, req, st.Columns, false)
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
	rows, err := db.QueryContext(qctx, query, args...)
	if err != nil {
		return PageResult{}, fmt.Errorf("query %s.%s: %w", req.Schema, req.Table, err)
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
		row := make([]CellValue, len(colNames))
		for i := range colNames {
			row[i] = FormatCellValue(raw[i])
		}
		res.Rows = append(res.Rows, row)
	}
	res.Duration = time.Since(start)
	return res, rows.Err()
}

func (s *mysqlSession) ApplyStaged(ctx context.Context, plan StagedPlan) error {
	if s.ReadOnly() {
		return ErrReadOnly
	}
	if len(plan.Statements) == 0 {
		return nil
	}
	db := s.currentDB()
	if db == nil {
		return fmt.Errorf("session is closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	tx, err := db.BeginTx(qctx, nil)
	if err != nil {
		return fmt.Errorf("begin MySQL transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, stmt := range plan.Statements {
		if _, err := tx.ExecContext(qctx, stmt.SQL, stmt.Args...); err != nil {
			return fmt.Errorf("execute staged SQL: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit MySQL transaction: %w", err)
	}
	return nil
}

func (s *mysqlSession) RunQuery(ctx context.Context, query string, explain bool) (QueryResult, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return QueryResult{}, fmt.Errorf("empty SQL query")
	}
	analysis := ClassifySQL(trimmed)
	ro := s.ReadOnly()
	if ro && analysis.Class != SQLReadOnly {
		return QueryResult{Class: analysis.Class}, ErrReadOnly
	}

	db := s.currentDB()
	if db == nil {
		return QueryResult{}, fmt.Errorf("session is closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	start := time.Now()
	if explain {
		rows, err := db.QueryContext(qctx, "EXPLAIN "+trimmed)
		if err != nil {
			return QueryResult{Class: analysis.Class}, fmt.Errorf("EXPLAIN: %w", err)
		}
		defer func() { _ = rows.Close() }()
		qr, err := scanSQLRows(rows, start, analysis.Class)
		if err != nil {
			return qr, err
		}
		var lines []string
		lines = append(lines, strings.Join(qr.Columns, " | "))
		for _, r := range qr.Rows {
			parts := make([]string, len(r))
			for i, cell := range r {
				parts[i] = cell.DisplayText()
			}
			lines = append(lines, strings.Join(parts, " | "))
		}
		qr.ExplainText = strings.Join(lines, "\n")
		return qr, nil
	}

	if analysis.Class == SQLReadOnly {
		if ro {
			tx, err := db.BeginTx(qctx, &sql.TxOptions{ReadOnly: true})
			if err == nil {
				defer func() { _ = tx.Rollback() }()
				rows, qerr := tx.QueryContext(qctx, trimmed)
				if qerr != nil {
					return QueryResult{Class: analysis.Class}, qerr
				}
				defer func() { _ = rows.Close() }()
				return scanSQLRows(rows, start, analysis.Class)
			}
		}
		rows, err := db.QueryContext(qctx, trimmed)
		if err != nil {
			return QueryResult{Class: analysis.Class}, err
		}
		defer func() { _ = rows.Close() }()
		return scanSQLRows(rows, start, analysis.Class)
	}

	res, err := db.ExecContext(qctx, trimmed)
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
