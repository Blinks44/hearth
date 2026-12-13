package dbview

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Blinks44/hearth/internal/store"
)

type postgresSession struct {
	mu       sync.RWMutex
	profile  store.DatabaseProfile
	creds    Credentials
	pool     *pgxpool.Pool
	tunnel   *SSHTunnel
	timeout  time.Duration
	readOnly atomic.Bool
}

func openPostgres(ctx context.Context, profile store.DatabaseProfile, creds Credentials) (SQLSession, error) {
	s := &postgresSession{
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

	pool, err := s.connectPool(ctx, profile.DBName)
	if err != nil {
		if s.tunnel != nil {
			_ = s.tunnel.Close()
		}
		return nil, err
	}
	s.pool = pool
	return s, nil
}

func (s *postgresSession) connectPool(ctx context.Context, dbName string) (*pgxpool.Pool, error) {
	host := s.profile.Host
	if host == "" {
		host = "localhost"
	}
	port := s.profile.Port
	if port <= 0 {
		port = EnginePostgres.DefaultPort()
	}
	if dbName == "" {
		dbName = "postgres"
	}
	user := s.profile.User
	if user == "" {
		user = "postgres"
	}

	cfg, err := pgxpool.ParseConfig("")
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.Host = host
	cfg.ConnConfig.Port = uint16(port)
	cfg.ConnConfig.Database = dbName
	cfg.ConnConfig.User = user
	cfg.ConnConfig.Password = s.creds.Password
	cfg.ConnConfig.ConnectTimeout = 10 * time.Second
	cfg.ConnConfig.RuntimeParams["application_name"] = "hearth"
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = strconv.Itoa(int(s.timeout.Milliseconds()))
	cfg.MaxConns = 3
	cfg.MinConns = 0
	cfg.MaxConnIdleTime = 60 * time.Second

	tlsCfg, err := BuildTLSConfig(TLSMode(s.profile.TLSMode), s.profile.TLSCAPath, host)
	if err != nil {
		return nil, err
	}
	if tlsCfg != nil {
		cfg.ConnConfig.TLSConfig = tlsCfg
	}

	if s.tunnel != nil {
		tunnel := s.tunnel
		cfg.ConnConfig.DialFunc = func(dctx context.Context, network, addr string) (net.Conn, error) {
			return tunnel.DialContext(dctx, network, addr)
		}
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect PostgreSQL: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping PostgreSQL (%s:%d/%s): %w", host, port, dbName, err)
	}
	return pool, nil
}

func (s *postgresSession) currentPool() *pgxpool.Pool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.pool
}

func (s *postgresSession) Engine() Engine { return EnginePostgres }
func (s *postgresSession) Profile() store.DatabaseProfile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.profile
}
func (s *postgresSession) ReadOnly() bool      { return s.readOnly.Load() }
func (s *postgresSession) SetReadOnly(ro bool) { s.readOnly.Store(ro) }

func (s *postgresSession) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pool != nil {
		s.pool.Close()
		s.pool = nil
	}
	if s.tunnel != nil {
		err := s.tunnel.Close()
		s.tunnel = nil
		return err
	}
	return nil
}

func (s *postgresSession) SwitchDatabase(ctx context.Context, dbName string) error {
	dbName = strings.TrimSpace(dbName)
	if dbName == "" {
		return nil
	}
	newPool, err := s.connectPool(ctx, dbName)
	if err != nil {
		return err
	}
	s.mu.Lock()
	old := s.pool
	s.pool = newPool
	s.profile.DBName = dbName
	s.mu.Unlock()
	if old != nil {
		old.Close()
	}
	return nil
}

func (s *postgresSession) Ping(ctx context.Context) (time.Duration, error) {
	pool := s.currentPool()
	if pool == nil {
		return 0, fmt.Errorf("session is closed")
	}
	start := time.Now()
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	if err := pool.Ping(qctx); err != nil {
		return 0, err
	}
	return time.Since(start), nil
}

func (s *postgresSession) Overview(ctx context.Context) (ServerOverview, error) {
	pool := s.currentPool()
	if pool == nil {
		return ServerOverview{}, fmt.Errorf("session is closed")
	}
	start := time.Now()
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	ov := ServerOverview{
		Engine:        EnginePostgres,
		CurrentSchema: "public",
	}
	_ = pool.QueryRow(qctx, "SHOW server_version").Scan(&ov.Version)
	_ = pool.QueryRow(qctx, "SELECT current_database(), current_schema()").Scan(&ov.CurrentDatabase, &ov.CurrentSchema)
	_ = pool.QueryRow(qctx, "SHOW server_encoding").Scan(&ov.Encoding)
	_ = pool.QueryRow(qctx, "SHOW data_directory").Scan(&ov.DataDir)
	var maxConns string
	if pool.QueryRow(qctx, "SHOW max_connections").Scan(&maxConns) == nil {
		ov.MaxConnections, _ = strconv.Atoi(maxConns)
	}
	ov.Latency = time.Since(start)

	// Databases on server (non-template).
	if rows, err := pool.Query(qctx, `
		SELECT d.datname,
		       pg_catalog.pg_get_userbyid(d.datdba),
		       pg_catalog.pg_encoding_to_char(d.encoding),
		       COALESCE(pg_catalog.pg_database_size(d.datname), 0)
		FROM pg_catalog.pg_database d
		WHERE NOT d.datistemplate
		ORDER BY (d.datname = current_database()) DESC, d.datname ASC`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var info DatabaseInfo
			if rows.Scan(&info.Name, &info.Owner, &info.Encoding, &info.SizeBytes) == nil {
				info.System = info.Name == "postgres"
				ov.Databases = append(ov.Databases, info)
			}
		}
	}

	// Fill schema/table counts for current database.
	var schemaCnt, tableCnt int
	_ = pool.QueryRow(qctx, `
		SELECT COUNT(DISTINCT n.nspname), COUNT(c.oid)
		FROM pg_catalog.pg_namespace n
		LEFT JOIN pg_catalog.pg_class c ON c.relnamespace = n.oid AND c.relkind IN ('r','p','v','m')
		WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname <> 'information_schema'`).Scan(&schemaCnt, &tableCnt)
	for i := range ov.Databases {
		if ov.Databases[i].Name == ov.CurrentDatabase {
			ov.Databases[i].SchemaCount = schemaCnt
			ov.Databases[i].TableCount = tableCnt
		}
	}

	// Active connections from pg_stat_activity (snapshot on refresh).
	if rows, err := pool.Query(qctx, `
		SELECT pid::text,
		       COALESCE(datname, ''),
		       COALESCE(application_name, ''),
		       COALESCE(usename, ''),
		       COALESCE(state, ''),
		       CASE
		           WHEN query_start IS NOT NULL AND state = 'active'
		           THEN round(extract(epoch FROM (now() - query_start)) * 1000)::text || ' ms'
		           WHEN xact_start IS NOT NULL AND state = 'idle in transaction'
		           THEN round(extract(epoch FROM (now() - xact_start)))::text || ' s'
		           ELSE '—'
		       END,
		       COALESCE(left(query, 240), '')
		FROM pg_catalog.pg_stat_activity
		WHERE datname IS NOT NULL
		ORDER BY (state = 'active') DESC, query_start DESC NULLS LAST
		LIMIT 40`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var ac ActiveConnection
			if rows.Scan(&ac.PID, &ac.Database, &ac.AppName, &ac.User, &ac.State, &ac.Duration, &ac.Query) == nil {
				ov.Connections = append(ov.Connections, ac)
			}
		}
		ov.ActiveConnections = len(ov.Connections)
	}

	return ov, nil
}

func (s *postgresSession) Schemas(ctx context.Context) ([]SchemaInfo, error) {
	pool := s.currentPool()
	if pool == nil {
		return nil, fmt.Errorf("session is closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	rows, err := pool.Query(qctx, `
		SELECT n.nspname,
		       COUNT(c.oid)::int
		FROM pg_catalog.pg_namespace n
		LEFT JOIN pg_catalog.pg_class c
		       ON c.relnamespace = n.oid AND c.relkind IN ('r','p','v','m','f')
		WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname <> 'information_schema'
		GROUP BY n.nspname
		ORDER BY (n.nspname = 'public') DESC, n.nspname ASC`)
	if err != nil {
		return nil, fmt.Errorf("list PostgreSQL schemas: %w", err)
	}
	defer rows.Close()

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

func (s *postgresSession) Tables(ctx context.Context, schema string) ([]TableInfo, error) {
	pool := s.currentPool()
	if pool == nil {
		return nil, fmt.Errorf("session is closed")
	}
	if schema == "" {
		schema = "public"
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	// Row counts come strictly from pg_class.reltuples (never SELECT COUNT(*)).
	rows, err := pool.Query(qctx, `
		SELECT n.nspname,
		       c.relname,
		       CASE WHEN c.relkind IN ('v', 'm') THEN 'view' ELSE 'table' END,
		       CASE WHEN c.reltuples < 0 THEN -1 ELSE c.reltuples::bigint END,
		       CASE WHEN c.relkind = 'v' THEN -1 ELSE pg_catalog.pg_total_relation_size(c.oid) END
		FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = $1
		  AND c.relkind IN ('r', 'p', 'v', 'm', 'f')
		ORDER BY (c.relkind IN ('v', 'm')) ASC, c.relname ASC`, schema)
	if err != nil {
		return nil, fmt.Errorf("list PostgreSQL tables in %q: %w", schema, err)
	}
	defer rows.Close()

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

func (s *postgresSession) Structure(ctx context.Context, schema, table string) (TableStructure, error) {
	pool := s.currentPool()
	if pool == nil {
		return TableStructure{}, fmt.Errorf("session is closed")
	}
	if schema == "" {
		schema = "public"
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

	_ = pool.QueryRow(qctx, `
		SELECT CASE WHEN c.relkind IN ('v', 'm') THEN 'view' ELSE 'table' END,
		       CASE WHEN c.reltuples < 0 THEN -1 ELSE c.reltuples::bigint END,
		       CASE WHEN c.relkind = 'v' THEN -1 ELSE pg_catalog.pg_total_relation_size(c.oid) END
		FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = $1 AND c.relname = $2`, schema, table).Scan(&st.Kind, &st.RowEstimate, &st.SizeBytes)

	// Columns
	colRows, err := pool.Query(qctx, `
		SELECT a.attnum,
		       a.attname,
		       pg_catalog.format_type(a.atttypid, a.atttypmod),
		       NOT a.attnotnull,
		       COALESCE(pg_catalog.pg_get_expr(ad.adbin, ad.adrelid), ''),
		       a.attidentity::text
		FROM pg_catalog.pg_attribute a
		JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		LEFT JOIN pg_catalog.pg_attrdef ad ON ad.adrelid = a.attrelid AND ad.adnum = a.attnum
		WHERE n.nspname = $1 AND c.relname = $2 AND a.attnum > 0 AND NOT a.attisdropped
		ORDER BY a.attnum`, schema, table)
	if err != nil {
		return st, fmt.Errorf("inspect PostgreSQL columns for %s.%s: %w", schema, table, err)
	}
	defer colRows.Close()

	colNotNull := map[string]bool{}
	for colRows.Next() {
		var col ColumnInfo
		var identity string
		if err := colRows.Scan(&col.Ordinal, &col.Name, &col.Type, &col.Nullable, &col.Default, &identity); err != nil {
			return st, err
		}
		col.AutoIncrement = identity != "" || strings.Contains(strings.ToLower(col.Default), "nextval(")
		if !col.Nullable {
			colNotNull[col.Name] = true
		}
		st.Columns = append(st.Columns, col)
	}
	if err := colRows.Err(); err != nil {
		return st, err
	}

	// Foreign keys
	if fkRows, err := pool.Query(qctx, `
		SELECT con.conname,
		       att.attname,
		       fn.nspname,
		       fc.relname,
		       fatt.attname
		FROM pg_catalog.pg_constraint con
		JOIN pg_catalog.pg_class c ON c.oid = con.conrelid
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_catalog.pg_class fc ON fc.oid = con.confrelid
		JOIN pg_catalog.pg_namespace fn ON fn.oid = fc.relnamespace
		JOIN LATERAL unnest(con.conkey, con.confkey) WITH ORDINALITY AS k(attnum, fattnum, ord) ON true
		JOIN pg_catalog.pg_attribute att ON att.attrelid = c.oid AND att.attnum = k.attnum
		JOIN pg_catalog.pg_attribute fatt ON fatt.attrelid = fc.oid AND fatt.attnum = k.fattnum
		WHERE con.contype = 'f' AND n.nspname = $1 AND c.relname = $2`, schema, table); err == nil {
		defer fkRows.Close()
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

	// Indexes + PK / NOT NULL UNIQUE detection
	var pkCols, uniqueNNCols []string
	if idxRows, err := pool.Query(qctx, `
		SELECT ic.relname,
		       am.amname,
		       ix.indisunique,
		       ix.indisprimary,
		       ix.indpred IS NOT NULL,
		       pg_catalog.pg_relation_size(ic.oid),
		       ARRAY(
		           SELECT a.attname
		           FROM unnest(ix.indkey) WITH ORDINALITY AS u(attnum, ord)
		           JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid AND a.attnum = u.attnum
		           ORDER BY u.ord
		       )
		FROM pg_catalog.pg_index ix
		JOIN pg_catalog.pg_class c ON c.oid = ix.indrelid
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_catalog.pg_class ic ON ic.oid = ix.indexrelid
		JOIN pg_catalog.pg_am am ON am.oid = ic.relam
		WHERE n.nspname = $1 AND c.relname = $2
		ORDER BY ix.indisprimary DESC, ic.relname ASC`, schema, table); err == nil {
		defer idxRows.Close()
		for idxRows.Next() {
			var idx IndexInfo
			var isPartial bool
			if idxRows.Scan(&idx.Name, &idx.Method, &idx.Unique, &idx.Primary, &isPartial, &idx.Size, &idx.Columns) != nil {
				continue
			}
			idx.Method = strings.ToUpper(idx.Method)
			st.Indexes = append(st.Indexes, idx)
			if idx.Primary && len(idx.Columns) > 0 {
				pkCols = idx.Columns
			} else if idx.Unique && !isPartial && len(idx.Columns) > 0 && len(uniqueNNCols) == 0 {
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
			for i := range st.Columns {
				if slices.Contains(pkCols, st.Columns[i].Name) {
					st.Columns[i].PrimaryKey = true
				}
			}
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

	st.DDL = reconstructPostgresDDL(st)
	return st, nil
}

func reconstructPostgresDDL(st TableStructure) string {
	var b strings.Builder
	fmt.Fprintf(&b, "CREATE TABLE %s (\n", QuoteTable(EnginePostgres, st.Schema, st.Table))
	for i, c := range st.Columns {
		b.WriteString("  ")
		b.WriteString(QuoteIdent(EnginePostgres, c.Name))
		b.WriteString(" ")
		b.WriteString(c.Type)
		if !c.Nullable {
			b.WriteString(" NOT NULL")
		}
		if c.Default != "" {
			b.WriteString(" DEFAULT ")
			b.WriteString(c.Default)
		}
		if i+1 < len(st.Columns) || len(st.RowKeyCols) > 0 && st.RowKeyKind == RowKeyPK {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	if st.RowKeyKind == RowKeyPK && len(st.RowKeyCols) > 0 {
		quoted := make([]string, len(st.RowKeyCols))
		for i, col := range st.RowKeyCols {
			quoted[i] = QuoteIdent(EnginePostgres, col)
		}
		fmt.Fprintf(&b, "  PRIMARY KEY (%s)\n", strings.Join(quoted, ", "))
	}
	b.WriteString(");")
	return b.String()
}

func (s *postgresSession) FetchPage(ctx context.Context, req PageRequest) (PageResult, error) {
	pool := s.currentPool()
	if pool == nil {
		return PageResult{}, fmt.Errorf("session is closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	st, err := s.Structure(qctx, req.Schema, req.Table)
	if err != nil {
		return PageResult{}, err
	}

	query, args, err := BuildSelectQuery(EnginePostgres, req, st.Columns, false)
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
	rows, err := pool.Query(qctx, query, args...)
	if err != nil {
		return PageResult{}, fmt.Errorf("query %s.%s: %w", req.Schema, req.Table, err)
	}
	defer rows.Close()

	res := PageResult{
		Columns:    st.Columns,
		SQL:        query,
		RowKeyKind: st.RowKeyKind,
		RowKeyCols: st.RowKeyCols,
	}
	for rows.Next() {
		if len(res.Rows) >= limit {
			res.HasMore = true
			break
		}
		vals, verr := rows.Values()
		if verr != nil {
			return PageResult{}, verr
		}
		row := make([]CellValue, len(vals))
		for i, v := range vals {
			row[i] = formatPgValue(v)
		}
		res.Rows = append(res.Rows, row)
	}
	res.Duration = time.Since(start)
	return res, rows.Err()
}

func (s *postgresSession) ApplyStaged(ctx context.Context, plan StagedPlan) error {
	if s.ReadOnly() {
		return ErrReadOnly
	}
	if len(plan.Statements) == 0 {
		return nil
	}
	pool := s.currentPool()
	if pool == nil {
		return fmt.Errorf("session is closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	tx, err := pool.Begin(qctx)
	if err != nil {
		return fmt.Errorf("begin PostgreSQL transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(qctx) }()

	for _, stmt := range plan.Statements {
		if _, err := tx.Exec(qctx, stmt.SQL, stmt.Args...); err != nil {
			return fmt.Errorf("execute staged SQL: %w", err)
		}
	}
	if err := tx.Commit(qctx); err != nil {
		return fmt.Errorf("commit PostgreSQL transaction: %w", err)
	}
	return nil
}

func (s *postgresSession) RunQuery(ctx context.Context, query string, explain bool) (QueryResult, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return QueryResult{}, fmt.Errorf("empty SQL query")
	}
	analysis := ClassifySQL(trimmed)
	ro := s.ReadOnly()
	if ro && analysis.Class != SQLReadOnly {
		return QueryResult{Class: analysis.Class}, ErrReadOnly
	}

	pool := s.currentPool()
	if pool == nil {
		return QueryResult{}, fmt.Errorf("session is closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	start := time.Now()
	if explain {
		rows, err := pool.Query(qctx, "EXPLAIN "+trimmed)
		if err != nil {
			return QueryResult{Class: analysis.Class}, fmt.Errorf("EXPLAIN: %w", err)
		}
		defer rows.Close()
		var lines []string
		for rows.Next() {
			var line string
			if rows.Scan(&line) == nil {
				lines = append(lines, line)
			}
		}
		return QueryResult{
			Duration:    time.Since(start),
			ExplainText: strings.Join(lines, "\n"),
			Class:       analysis.Class,
		}, rows.Err()
	}

	if ro {
		tx, err := pool.BeginTx(qctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
		if err != nil {
			return QueryResult{Class: analysis.Class}, err
		}
		defer func() { _ = tx.Rollback(qctx) }()
		rows, err := tx.Query(qctx, trimmed)
		if err != nil {
			return QueryResult{Class: analysis.Class}, err
		}
		defer rows.Close()
		return scanPgRows(rows, start, analysis.Class)
	}

	if analysis.Class == SQLReadOnly {
		rows, err := pool.Query(qctx, trimmed)
		if err != nil {
			return QueryResult{Class: analysis.Class}, err
		}
		defer rows.Close()
		return scanPgRows(rows, start, analysis.Class)
	}

	tag, err := pool.Exec(qctx, trimmed)
	if err != nil {
		return QueryResult{Class: analysis.Class}, err
	}
	return QueryResult{
		RowsAffected: tag.RowsAffected(),
		Duration:     time.Since(start),
		Class:        analysis.Class,
	}, nil
}

func scanPgRows(rows pgx.Rows, start time.Time, cls SQLClass) (QueryResult, error) {
	fds := rows.FieldDescriptions()
	cols := make([]string, len(fds))
	for i, fd := range fds {
		cols[i] = fd.Name
	}
	out := QueryResult{
		Columns: cols,
		Class:   cls,
	}
	for rows.Next() {
		if len(out.Rows) >= MaxQueryResultRows {
			out.Truncated = true
			break
		}
		vals, err := rows.Values()
		if err != nil {
			return QueryResult{Class: cls}, err
		}
		row := make([]CellValue, len(vals))
		for i, v := range vals {
			row[i] = formatPgValue(v)
		}
		out.Rows = append(out.Rows, row)
	}
	out.Duration = time.Since(start)
	if err := rows.Err(); err != nil && !errors.Is(err, context.Canceled) {
		return out, err
	}
	return out, rows.Err()
}

func formatPgValue(v any) CellValue {
	if v == nil {
		return CellValue{Null: true}
	}
	switch x := v.(type) {
	case time.Time:
		return truncateCellText(x.Format("2006-01-02 15:04:05"))
	case [16]byte:
		h := hex.EncodeToString(x[:])
		return truncateCellText(h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32])
	case pgtype.Numeric:
		if !x.Valid {
			return CellValue{Null: true}
		}
		if x.NaN {
			return truncateCellText("NaN")
		}
		if x.Int == nil {
			return truncateCellText("0")
		}
		return truncateCellText(formatBigDecimal(x.Int, x.Exp))
	case map[string]any, []any:
		if b, err := json.Marshal(x); err == nil {
			return truncateCellText(string(b))
		}
	}
	return FormatCellValue(v)
}

func formatBigDecimal(n *big.Int, exp int32) string {
	s := n.String()
	if exp >= 0 {
		return s + strings.Repeat("0", int(exp))
	}
	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	}
	dec := int(-exp)
	if len(s) <= dec {
		s = "0." + strings.Repeat("0", dec-len(s)) + s
	} else {
		split := len(s) - dec
		s = s[:split] + "." + s[split:]
	}
	if neg {
		return "-" + s
	}
	return s
}
