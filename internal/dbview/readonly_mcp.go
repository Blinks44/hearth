package dbview

import (
	"context"
	"database/sql"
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
	default:
		return QueryResult{}, ErrUnsupportedEngine
	}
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
	// SQLite URI with mode=ro + query_only=ON prevents all writes at the engine level
	// (including CTEs, triggers, PRAGMAs, and ATTACH writes).
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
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
