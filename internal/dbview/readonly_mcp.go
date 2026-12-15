package dbview

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Blinks44/hearth/internal/store"
)

// Hard safety caps for MCP read-only database queries.
const (
	MCPDefaultRowLimit  = 100
	MCPMaxRowLimit      = 200
	MCPMaxResponseBytes = 64 * 1024
	MCPDefaultTimeout   = 8 * time.Second
	MCPMaxTimeout       = 10 * time.Second
)

// ErrMCPWriteDenied is returned when an MCP query attempts a non-read-only operation.
var ErrMCPWriteDenied = errors.New("MCP database access is strictly read-only; use propose_db_query to prepare a draft in Hearth")

// MCPQueryOptions bounds an MCP read-only query.
type MCPQueryOptions struct {
	MaxRows  int
	MaxBytes int
	Timeout  time.Duration
}

func normalizeMCPOpts(opts MCPQueryOptions) (maxRows, maxBytes int, timeout time.Duration) {
	maxRows = opts.MaxRows
	if maxRows <= 0 {
		maxRows = MCPDefaultRowLimit
	}
	if maxRows > MCPMaxRowLimit {
		maxRows = MCPMaxRowLimit
	}
	maxBytes = opts.MaxBytes
	if maxBytes <= 0 || maxBytes > MCPMaxResponseBytes {
		maxBytes = MCPMaxResponseBytes
	}
	timeout = opts.Timeout
	if timeout <= 0 {
		timeout = MCPDefaultTimeout
	}
	if timeout > MCPMaxTimeout {
		timeout = MCPMaxTimeout
	}
	return maxRows, maxBytes, timeout
}

// RunMCPReadOnlyQuery opens a strictly DBMS-enforced read-only connection/transaction
// against profile (optionally overriding database name) and executes a single read-only
// SQL query with hard timeout, row cap, and response byte cap.
func RunMCPReadOnlyQuery(ctx context.Context, profile store.DatabaseProfile, creds Credentials, dbName, query string, opts MCPQueryOptions) (QueryResult, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return QueryResult{}, errors.New("empty SQL query")
	}
	// Reject non-read-only statements up front before touching the DB, then
	// ALSO enforce read-only inside the DBMS itself (defense in depth).
	analysis := ClassifySQL(trimmed)
	if analysis.Class != SQLReadOnly {
		return QueryResult{Class: analysis.Class}, ErrMCPWriteDenied
	}

	eng := NormalizeEngine(profile.Engine)
	if !eng.IsSQL() {
		return QueryResult{}, fmt.Errorf("engine %q does not accept SQL queries", profile.Engine)
	}

	maxRows, maxBytes, timeout := normalizeMCPOpts(opts)
	if dbName != "" && eng != EngineSQLite {
		profile.DBName = dbName
	}
	profile.ReadOnly = true
	profile.QueryTimeoutSec = int(timeout.Seconds())

	qctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	switch eng {
	case EngineSQLite:
		return runSQLiteMCPReadOnly(qctx, profile, trimmed, maxRows, maxBytes)
	case EnginePostgres:
		return runPostgresMCPReadOnly(qctx, profile, creds, trimmed, maxRows, maxBytes, timeout)
	case EngineMySQL, EngineMariaDB:
		return runMySQLMCPReadOnly(qctx, eng, profile, creds, trimmed, maxRows, maxBytes, timeout)
	case EngineMSSQL:
		return runMSSQLMCPReadOnly(qctx, profile, creds, trimmed, maxRows, maxBytes)
	case EngineClickHouse:
		return runClickHouseMCPReadOnly(qctx, profile, creds, trimmed, maxRows, maxBytes)
	default:
		return QueryResult{}, ErrUnsupportedEngine
	}
}

func runMSSQLMCPReadOnly(ctx context.Context, profile store.DatabaseProfile, creds Credentials, query string, maxRows, maxBytes int) (QueryResult, error) {
	sess, err := openMSSQL(ctx, profile, creds)
	if err != nil {
		return QueryResult{}, err
	}
	defer func() { _ = sess.Close() }()

	msSess, ok := sess.(*mssqlSession)
	if !ok {
		return QueryResult{}, errors.New("unexpected mssql session type")
	}
	db := msSess.currentDB()
	if db == nil {
		return QueryResult{}, errors.New("mssql pool is closed")
	}

	start := time.Now()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return QueryResult{}, fmt.Errorf("begin read-only transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return QueryResult{}, err
	}
	defer func() { _ = rows.Close() }()
	return scanSQLRowsBounded(rows, start, maxRows, maxBytes)
}

func runClickHouseMCPReadOnly(ctx context.Context, profile store.DatabaseProfile, creds Credentials, query string, maxRows, maxBytes int) (QueryResult, error) {
	profile.ReadOnly = true
	sess, err := openClickHouse(ctx, profile, creds)
	if err != nil {
		return QueryResult{}, err
	}
	defer func() { _ = sess.Close() }()

	qr, err := sess.RunQuery(ctx, query, false)
	if err != nil {
		return QueryResult{}, err
	}
	return capQueryResult(qr, maxRows, maxBytes), nil
}

// RunMCPReadOnlyMongo executes a strictly read-only MongoDB find or aggregate
// request encoded as JSON:
//
//	{"collection":"users","filter":{...},"sort":{...},"projection":{...},"limit":50}
//	{"collection":"users","aggregate":[{"$match":{...}},{"$limit":20}]}
func RunMCPReadOnlyMongo(ctx context.Context, profile store.DatabaseProfile, creds Credentials, dbName, queryJSON string, opts MCPQueryOptions) (QueryResult, error) {
	var spec struct {
		Collection string          `json:"collection"`
		Filter     json.RawMessage `json:"filter"`
		Sort       json.RawMessage `json:"sort"`
		Projection json.RawMessage `json:"projection"`
		Aggregate  json.RawMessage `json:"aggregate"`
		Limit      int             `json:"limit"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(queryJSON)), &spec); err != nil {
		return QueryResult{}, fmt.Errorf("MongoDB MCP query must be JSON ({\"collection\":\"...\",\"filter\":{}}): %w", err)
	}
	if strings.TrimSpace(spec.Collection) == "" {
		return QueryResult{}, errors.New("MongoDB MCP query requires \"collection\"")
	}
	// Pre-validate read-only pipeline before opening a network connection.
	if len(spec.Aggregate) > 0 && strings.TrimSpace(string(spec.Aggregate)) != "null" {
		if _, err := ParseReadOnlyMongoPipeline(string(spec.Aggregate)); err != nil {
			if errors.Is(err, ErrReadOnly) {
				return QueryResult{Class: SQLMutation}, ErrMCPWriteDenied
			}
			return QueryResult{}, err
		}
	}

	maxRows, maxBytes, timeout := normalizeMCPOpts(opts)
	limit := maxRows
	if spec.Limit > 0 && spec.Limit < limit {
		limit = spec.Limit
	}
	if dbName != "" {
		profile.DBName = dbName
	}
	profile.ReadOnly = true
	profile.QueryTimeoutSec = int(timeout.Seconds())

	qctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	sess, err := openMongo(qctx, profile, creds)
	if err != nil {
		return QueryResult{}, err
	}
	defer func() { _ = sess.Close() }()

	var res MongoFindResult
	if len(spec.Aggregate) > 0 && strings.TrimSpace(string(spec.Aggregate)) != "null" {
		res, err = sess.Aggregate(qctx, spec.Collection, string(spec.Aggregate), false)
	} else {
		res, err = sess.Find(qctx, MongoFindRequest{
			Collection:     spec.Collection,
			FilterJSON:     string(spec.Filter),
			SortJSON:       string(spec.Sort),
			ProjectionJSON: string(spec.Projection),
			Limit:          limit,
		})
	}
	if err != nil {
		return QueryResult{}, err
	}

	qr := QueryResult{
		Columns:  res.Columns,
		Duration: res.Duration,
		Class:    SQLReadOnly,
	}
	for _, doc := range res.Documents {
		row := make([]CellValue, len(res.Columns))
		for i, col := range res.Columns {
			if val, ok := doc.Fields[col]; ok {
				row[i] = CellValue{Text: val}
			} else {
				row[i] = CellValue{Null: true}
			}
		}
		qr.Rows = append(qr.Rows, row)
	}
	return capQueryResult(qr, limit, maxBytes), nil
}

func capQueryResult(qr QueryResult, maxRows, maxBytes int) QueryResult {
	usedBytes := 0
	for _, c := range qr.Columns {
		usedBytes += len(c) + 4
	}
	capped := make([][]CellValue, 0, min(len(qr.Rows), maxRows))
	for _, row := range qr.Rows {
		if len(capped) >= maxRows || usedBytes >= maxBytes {
			qr.Truncated = true
			break
		}
		rowBytes := 4
		for _, cell := range row {
			rowBytes += len(cell.Text) + 6
		}
		if len(capped) > 0 && usedBytes+rowBytes > maxBytes {
			qr.Truncated = true
			break
		}
		usedBytes += rowBytes
		capped = append(capped, row)
	}
	qr.Rows = capped
	return qr
}

func runSQLiteMCPReadOnly(ctx context.Context, profile store.DatabaseProfile, query string, maxRows, maxBytes int) (QueryResult, error) {
	path := strings.TrimSpace(profile.File)
	if path == "" {
		return QueryResult{}, errors.New("SQLite file path is empty")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return QueryResult{}, err
	}
	// Keep the drive letter in the URI path (file:///C:/...), not the host.
	u := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(abs), "/")}
	q := u.Query()
	q.Set("mode", "ro")
	q.Add("_pragma", "query_only(ON)")
	q.Add("_pragma", "busy_timeout(5000)")
	u.RawQuery = q.Encode()

	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return QueryResult{}, fmt.Errorf("open SQLite read-only: %w", err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)

	start := time.Now()
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return QueryResult{}, err
	}
	defer func() { _ = rows.Close() }()
	return scanSQLRowsBounded(rows, start, maxRows, maxBytes)
}

func runPostgresMCPReadOnly(ctx context.Context, profile store.DatabaseProfile, creds Credentials, query string, maxRows, maxBytes int, timeout time.Duration) (QueryResult, error) {
	sess, err := openPostgres(ctx, profile, creds)
	if err != nil {
		return QueryResult{}, err
	}
	defer func() { _ = sess.Close() }()

	pgSess, ok := sess.(*postgresSession)
	if !ok {
		return QueryResult{}, errors.New("unexpected postgres session type")
	}
	pool := pgSess.currentPool()
	if pool == nil {
		return QueryResult{}, errors.New("postgres pool is closed")
	}

	start := time.Now()
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return QueryResult{}, fmt.Errorf("begin read-only transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Reinforce server-side timeout inside the read-only transaction.
	_, _ = tx.Exec(ctx, "SET LOCAL statement_timeout = '"+strconv.Itoa(int(timeout.Milliseconds()))+"'")

	rows, err := tx.Query(ctx, query)
	if err != nil {
		return QueryResult{}, err
	}
	defer rows.Close()
	return scanPgRowsBounded(rows, start, maxRows, maxBytes)
}

func runMySQLMCPReadOnly(ctx context.Context, eng Engine, profile store.DatabaseProfile, creds Credentials, query string, maxRows, maxBytes int, timeout time.Duration) (QueryResult, error) {
	sess, err := openMySQL(ctx, eng, profile, creds)
	if err != nil {
		return QueryResult{}, err
	}
	defer func() { _ = sess.Close() }()

	mySess, ok := sess.(*mysqlSession)
	if !ok {
		return QueryResult{}, errors.New("unexpected mysql session type")
	}
	db := mySess.currentDB()
	if db == nil {
		return QueryResult{}, errors.New("mysql pool is closed")
	}

	start := time.Now()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return QueryResult{}, fmt.Errorf("begin read-only transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if eng == EngineMySQL {
		_, _ = tx.ExecContext(ctx, "SET SESSION max_execution_time = "+strconv.Itoa(int(timeout.Milliseconds())))
	} else {
		_, _ = tx.ExecContext(ctx, "SET SESSION max_statement_time = "+strconv.FormatFloat(timeout.Seconds(), 'f', 2, 64))
	}

	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return QueryResult{}, err
	}
	defer func() { _ = rows.Close() }()
	return scanSQLRowsBounded(rows, start, maxRows, maxBytes)
}

func scanSQLRowsBounded(rows *sql.Rows, start time.Time, maxRows, maxBytes int) (QueryResult, error) {
	cols, err := rows.Columns()
	if err != nil {
		return QueryResult{Class: SQLReadOnly}, err
	}
	out := QueryResult{
		Columns: cols,
		Class:   SQLReadOnly,
	}
	usedBytes := 0
	for _, c := range cols {
		usedBytes += len(c) + 4
	}
	raw := make([]any, len(cols))
	dest := make([]any, len(cols))
	for i := range raw {
		dest[i] = &raw[i]
	}
	for rows.Next() {
		if len(out.Rows) >= maxRows || usedBytes >= maxBytes {
			out.Truncated = true
			break
		}
		if err := rows.Scan(dest...); err != nil {
			return QueryResult{Class: SQLReadOnly}, err
		}
		rowVals := make([]CellValue, len(cols))
		rowBytes := 4
		for i := range cols {
			cell := FormatCellValue(raw[i])
			rowVals[i] = cell
			rowBytes += len(cell.Text) + 6
		}
		if len(out.Rows) > 0 && usedBytes+rowBytes > maxBytes {
			out.Truncated = true
			break
		}
		usedBytes += rowBytes
		out.Rows = append(out.Rows, rowVals)
	}
	out.Duration = time.Since(start)
	return out, rows.Err()
}

func scanPgRowsBounded(rows pgx.Rows, start time.Time, maxRows, maxBytes int) (QueryResult, error) {
	fds := rows.FieldDescriptions()
	cols := make([]string, len(fds))
	usedBytes := 0
	for i, fd := range fds {
		cols[i] = fd.Name
		usedBytes += len(fd.Name) + 4
	}
	out := QueryResult{
		Columns: cols,
		Class:   SQLReadOnly,
	}
	for rows.Next() {
		if len(out.Rows) >= maxRows || usedBytes >= maxBytes {
			out.Truncated = true
			break
		}
		vals, err := rows.Values()
		if err != nil {
			return QueryResult{Class: SQLReadOnly}, err
		}
		row := make([]CellValue, len(vals))
		rowBytes := 4
		for i, v := range vals {
			cell := formatPgValue(v)
			row[i] = cell
			rowBytes += len(cell.Text) + 6
		}
		if len(out.Rows) > 0 && usedBytes+rowBytes > maxBytes {
			out.Truncated = true
			break
		}
		usedBytes += rowBytes
		out.Rows = append(out.Rows, row)
	}
	out.Duration = time.Since(start)
	if err := rows.Err(); err != nil && !errors.Is(err, context.Canceled) {
		return out, err
	}
	return out, rows.Err()
}

// mcpAllowedRedisCommands is the strict allowlist of read-only Redis commands
// permitted through MCP. KEYS * is deliberately forbidden; use SCAN instead.
var mcpAllowedRedisCommands = map[string]bool{
	"PING":      true,
	"GET":       true,
	"MGET":      true,
	"TYPE":      true,
	"TTL":       true,
	"PTTL":      true,
	"STRLEN":    true,
	"EXISTS":    true,
	"HGET":      true,
	"HGETALL":   true,
	"HLEN":      true,
	"HKEYS":     true,
	"LLEN":      true,
	"LRANGE":    true,
	"SCARD":     true,
	"SMEMBERS":  true,
	"SISMEMBER": true,
	"ZCARD":     true,
	"ZRANGE":    true,
	"ZSCORE":    true,
	"SCAN":      true,
	"HSCAN":     true,
	"SSCAN":     true,
	"ZSCAN":     true,
	"DBSIZE":    true,
	"INFO":      true,
}

// IsMCPAllowedRedisCommand reports whether args[0] is on the strict MCP read-only allowlist.
func IsMCPAllowedRedisCommand(args []string) bool {
	if len(args) == 0 {
		return false
	}
	return mcpAllowedRedisCommands[strings.ToUpper(strings.TrimSpace(args[0]))]
}

// RunMCPReadOnlyRedis executes a single allowlisted read-only Redis command with
// hard timeout and response byte cap.
func RunMCPReadOnlyRedis(ctx context.Context, profile store.DatabaseProfile, creds Credentials, args []string, opts MCPQueryOptions) (RedisCommandResult, bool, error) {
	if len(args) == 0 {
		return RedisCommandResult{}, false, errors.New("empty Redis command")
	}
	if !IsMCPAllowedRedisCommand(args) {
		cmd := strings.ToUpper(strings.TrimSpace(args[0]))
		if cmd == "KEYS" {
			return RedisCommandResult{}, false, errors.New("KEYS is disabled in MCP; use cursor-based SCAN instead")
		}
		return RedisCommandResult{}, false, ErrMCPWriteDenied
	}
	_, maxBytes, timeout := normalizeMCPOpts(opts)
	profile.ReadOnly = true
	profile.QueryTimeoutSec = int(timeout.Seconds())

	qctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	sess, err := openRedis(qctx, profile, creds)
	if err != nil {
		return RedisCommandResult{}, false, err
	}
	defer func() { _ = sess.Close() }()

	res, err := sess.RunCommand(qctx, args)
	if err != nil {
		return res, false, err
	}
	truncated := false
	if len(res.Output) > maxBytes {
		res.Output = res.Output[:maxBytes]
		truncated = true
	}
	return res, truncated, nil
}
