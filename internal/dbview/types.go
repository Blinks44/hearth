// Package dbview implements Hearth's on-demand database viewer and query runner
// for PostgreSQL, MySQL/MariaDB, SQLite, and Redis/Valkey.
//
// Connections open only on explicit user action and close when leaving the view.
// Table row counts are estimated strictly from system catalogs (never SELECT COUNT(*)).
package dbview

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/store"
)

// Engine identifies a supported database engine.
type Engine string

const (
	EnginePostgres Engine = "postgres"
	EngineMySQL    Engine = "mysql"
	EngineMariaDB  Engine = "mariadb"
	EngineSQLite   Engine = "sqlite"
	EngineRedis    Engine = "redis"
)

// NormalizeEngine converts user or inventory engine names into a canonical Engine.
func NormalizeEngine(s string) Engine {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "postgres", "postgresql", "pg":
		return EnginePostgres
	case "mysql":
		return EngineMySQL
	case "mariadb":
		return EngineMariaDB
	case "sqlite", "sqlite3":
		return EngineSQLite
	case "redis", "valkey":
		return EngineRedis
	default:
		return ""
	}
}

// DisplayName returns a human-readable engine label.
func (e Engine) DisplayName() string {
	switch e {
	case EnginePostgres:
		return "PostgreSQL"
	case EngineMySQL:
		return "MySQL"
	case EngineMariaDB:
		return "MariaDB"
	case EngineSQLite:
		return "SQLite"
	case EngineRedis:
		return "Redis"
	default:
		return string(e)
	}
}

// IsSQL reports whether e uses SQL tables and queries.
func (e Engine) IsSQL() bool {
	return e == EnginePostgres || e == EngineMySQL || e == EngineMariaDB || e == EngineSQLite
}

// DefaultPort returns the standard TCP port for e (0 for SQLite).
func (e Engine) DefaultPort() int {
	switch e {
	case EnginePostgres:
		return 5432
	case EngineMySQL, EngineMariaDB:
		return 3306
	case EngineRedis:
		return 6379
	default:
		return 0
	}
}

// TLSMode controls transport encryption for network databases.
type TLSMode string

const (
	TLSOff       TLSMode = "off"
	TLSPreferred TLSMode = "preferred"
	TLSRequired  TLSMode = "required"
	TLSVerifyCA  TLSMode = "verify-ca"
)

// EnvTag marks the safety tier of a connection profile.
type EnvTag string

const (
	EnvLocal   EnvTag = "local"
	EnvStaging EnvTag = "staging"
	EnvProd    EnvTag = "prod"
)

// Defaults and safety caps.
const (
	DefaultQueryTimeout = 10 * time.Second
	DefaultPageLimit    = 100
	MaxPageLimit        = 1000
	MaxCellGridBytes    = 4096
	MaxCellFullBytes    = 1 << 20 // 1 MiB cap per cell
	MaxQueryResultRows  = 1000
)

var (
	// ErrReadOnly is returned when a write is attempted on a read-only session.
	ErrReadOnly = errors.New("connection is in read-only mode")
	// ErrNoRowIdentifier is returned when inline editing is requested for a
	// table lacking a PRIMARY KEY, NOT NULL UNIQUE index, or SQLite rowid.
	ErrNoRowIdentifier = errors.New("table has no PRIMARY KEY or NOT NULL UNIQUE index")
	// ErrUnsupportedEngine is returned for unknown or unsupported engines.
	ErrUnsupportedEngine = errors.New("unsupported database engine")
)

// Credentials holds ephemeral secrets supplied when opening a connection.
// They are never serialized to settings or logs.
type Credentials struct {
	Password      string
	SSHPassphrase string
}

// IsLocalHost reports whether host refers to the local machine.
func IsLocalHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" || h == "localhost" || h == "127.0.0.1" || h == "::1" || h == "[::1]" {
		return true
	}
	if strings.HasSuffix(h, ".localhost") {
		return true
	}
	if ip := net.ParseIP(strings.Trim(h, "[]")); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// EffectiveReadOnly returns true when a profile should default to Read-Only.
func EffectiveReadOnly(p store.DatabaseProfile) bool {
	if p.ReadOnly || strings.EqualFold(p.Env, string(EnvProd)) {
		return true
	}
	if NormalizeEngine(p.Engine) == EngineSQLite {
		return false
	}
	if strings.EqualFold(p.Env, string(EnvLocal)) || strings.EqualFold(p.Env, string(EnvStaging)) {
		return false
	}
	return !IsLocalHost(p.Host)
}

// EffectiveTimeout returns the configured query timeout or DefaultQueryTimeout.
func EffectiveTimeout(p store.DatabaseProfile) time.Duration {
	if p.QueryTimeoutSec > 0 {
		return time.Duration(p.QueryTimeoutSec) * time.Second
	}
	return DefaultQueryTimeout
}

// ServerOverview summarizes server metadata, databases, and live connections.
type ServerOverview struct {
	Engine            Engine
	Version           string
	Latency           time.Duration
	CurrentDatabase   string
	CurrentSchema     string
	DataDir           string
	Encoding          string
	ActiveConnections int
	MaxConnections    int
	MemoryUsedBytes   int64
	UptimeSeconds     int64
	TotalKeys         int64 // Redis DBSIZE
	Databases         []DatabaseInfo
	Connections       []ActiveConnection
}

// DatabaseInfo describes one database on a server (or logical Redis DB).
type DatabaseInfo struct {
	Name        string
	Owner       string
	Encoding    string
	SizeBytes   int64
	SchemaCount int
	TableCount  int
	System      bool
}

// ActiveConnection represents one row from pg_stat_activity / SHOW PROCESSLIST / CLIENT LIST.
type ActiveConnection struct {
	PID      string
	Database string
	AppName  string
	User     string
	State    string
	Duration string
	Query    string
}

// SchemaInfo describes a namespace/schema within the current database.
type SchemaInfo struct {
	Name       string
	TableCount int
}

// TableInfo describes a table or view in the current schema.
// RowEstimate comes strictly from system catalogs, never SELECT COUNT(*).
type TableInfo struct {
	Schema      string
	Name        string
	Kind        string // "table" or "view"
	RowEstimate int64  // -1 when unknown
	SizeBytes   int64  // -1 when unknown
}

// ForeignKeyRef describes an outgoing foreign key reference on a column.
type ForeignKeyRef struct {
	ConstraintName string
	RefSchema      string
	RefTable       string
	RefColumn      string
}

// ColumnInfo describes a single column of a table.
type ColumnInfo struct {
	Ordinal       int
	Name          string
	Type          string
	Nullable      bool
	Default       string
	PrimaryKey    bool
	AutoIncrement bool
	UniqueNotNull bool
	ForeignKey    *ForeignKeyRef
}

// IndexInfo describes an index on a table.
type IndexInfo struct {
	Name    string
	Columns []string
	Unique  bool
	Primary bool
	Method  string
	Size    int64
}

// RowKeyKind identifies how rows in a table can be safely targeted by UPDATE/DELETE.
type RowKeyKind string

const (
	RowKeyPK     RowKeyKind = "pk"
	RowKeyUnique RowKeyKind = "unique"
	RowKeyRowID  RowKeyKind = "rowid"
	RowKeyNone   RowKeyKind = "none"
)

// TableStructure holds schema inspection details for one table or view.
type TableStructure struct {
	Schema      string
	Table       string
	Kind        string
	RowEstimate int64
	SizeBytes   int64
	Columns     []ColumnInfo
	Indexes     []IndexInfo
	DDL         string
	RowKeyKind  RowKeyKind
	RowKeyCols  []string
}

// CanInlineEdit reports whether rows in this table can be safely updated or deleted.
func (s TableStructure) CanInlineEdit() bool {
	return s.Kind != "view" && s.RowKeyKind != RowKeyNone && (len(s.RowKeyCols) > 0 || s.RowKeyKind == RowKeyRowID)
}

// FilterOp is an allowlisted comparison operator for the visual filter builder.
type FilterOp string

const (
	OpEq        FilterOp = "="
	OpNeq       FilterOp = "!="
	OpGt        FilterOp = ">"
	OpGte       FilterOp = ">="
	OpLt        FilterOp = "<"
	OpLte       FilterOp = "<="
	OpLike      FilterOp = "LIKE"
	OpILike     FilterOp = "ILIKE"
	OpIn        FilterOp = "IN"
	OpIsNull    FilterOp = "IS NULL"
	OpIsNotNull FilterOp = "IS NOT NULL"
)

// AllFilterOps lists the operators shown in the visual filter builder.
var AllFilterOps = []FilterOp{
	OpEq, OpNeq, OpGt, OpGte, OpLt, OpLte, OpLike, OpILike, OpIn, OpIsNull, OpIsNotNull,
}

// Filter represents a single structured WHERE predicate.
type Filter struct {
	Column string
	Op     FilterOp
	Value  string
}

// SortSpec specifies ordering for a Data Viewer query.
type SortSpec struct {
	Column string
	Desc   bool
}

// PageRequest requests one page of rows from a table.
type PageRequest struct {
	Schema     string
	Table      string
	Search     string // optional quick substring search across non-binary columns
	Filters    []Filter
	Combinator string // "AND" (default) or "OR"
	RawWhere   string // optional raw WHERE clause (validated read-only)
	Sort       *SortSpec
	Limit      int
	Offset     int
}

// CellValue holds a single table cell with explicit NULL vs empty-string distinction.
type CellValue struct {
	Null      bool
	Text      string // grid/inspector text representation
	FullBytes int    // original byte length before truncation
	Truncated bool
	Binary    bool
}

// DisplayText returns a safe preview string (empty string for non-null empty values).
func (c CellValue) DisplayText() string {
	if c.Null {
		return "NULL"
	}
	return c.Text
}

// PageResult holds one page of rows returned by the Data Viewer.
type PageResult struct {
	Columns    []ColumnInfo
	Rows       [][]CellValue
	RowIDs     []string // populated when RowKeyKind == RowKeyRowID (SQLite)
	Duration   time.Duration
	SQL        string
	HasMore    bool
	RowKeyKind RowKeyKind
	RowKeyCols []string
}

// EditKind classifies a staged row change.
type EditKind string

const (
	EditUpdate EditKind = "update"
	EditInsert EditKind = "insert"
	EditDelete EditKind = "delete"
)

// RowEdit describes one pending change in the Data Viewer draft.
type RowEdit struct {
	Kind EditKind
	// KeyValues maps identifying column name (or "_rowid_") to original cell value.
	KeyValues map[string]CellValue
	// Changes maps column name to new cell value (for EditUpdate and EditInsert).
	Changes map[string]CellValue
}

// BoundStatement is one parameterized SQL statement ready for transactional execution.
type BoundStatement struct {
	SQL  string
	Args []any
}

// StagedPlan holds both the human-readable SQL diff preview and parameterized statements.
type StagedPlan struct {
	SQLPreview string
	Statements []BoundStatement
	UpdateCnt  int
	InsertCnt  int
	DeleteCnt  int
}

// SQLClass classifies the risk level of a SQL statement.
type SQLClass int

const (
	SQLReadOnly SQLClass = iota
	SQLMutation
	SQLDestructive
)

// QueryResult holds the output of an ad-hoc SQL query or EXPLAIN run.
type QueryResult struct {
	Columns      []string
	Rows         [][]CellValue
	RowsAffected int64
	Duration     time.Duration
	Truncated    bool
	ExplainText  string
	Class        SQLClass
}

// RedisKey summarizes a key returned by cursor-based SCAN.
type RedisKey struct {
	Key       string
	Type      string // string, hash, list, set, zset, stream, unknown
	TTL       time.Duration
	HasTTL    bool
	SizeBytes int64 // -1 when MEMORY USAGE unavailable
}

// RedisScanResult holds one page of SCAN results.
type RedisScanResult struct {
	Cursor uint64
	Keys   []RedisKey
	Done   bool
}

// RedisHashField is a single field/value pair in a Redis Hash.
type RedisHashField struct {
	Field string
	Value string
}

// RedisZMember is a scored member in a Redis Sorted Set.
type RedisZMember struct {
	Member string
	Score  float64
}

// RedisValue holds the inspected value of one Redis key.
type RedisValue struct {
	Key       string
	Type      string
	TTL       time.Duration
	HasTTL    bool
	SizeBytes int64
	StringVal string
	HashVal   []RedisHashField
	ListVal   []string
	SetVal    []string
	ZSetVal   []RedisZMember
	RawJSON   string
}

// RedisCommandResult holds the output of an arbitrary Redis console command.
type RedisCommandResult struct {
	Output   string
	Duration time.Duration
}

// Session is an active, on-demand connection to one database target.
// Always call Close when leaving the database view.
type Session interface {
	Engine() Engine
	Profile() store.DatabaseProfile
	ReadOnly() bool
	SetReadOnly(ro bool)
	Close() error
	Ping(ctx context.Context) (time.Duration, error)
	Overview(ctx context.Context) (ServerOverview, error)
}

// SQLSession extends Session with SQL introspection, Data Viewer, and Query Runner.
type SQLSession interface {
	Session
	SwitchDatabase(ctx context.Context, dbName string) error
	Schemas(ctx context.Context) ([]SchemaInfo, error)
	Tables(ctx context.Context, schema string) ([]TableInfo, error)
	Structure(ctx context.Context, schema, table string) (TableStructure, error)
	FetchPage(ctx context.Context, req PageRequest) (PageResult, error)
	ApplyStaged(ctx context.Context, plan StagedPlan) error
	RunQuery(ctx context.Context, sql string, explain bool) (QueryResult, error)
}

// RedisSession extends Session with cursor-based SCAN, key inspection, and commands.
type RedisSession interface {
	Session
	SelectDB(ctx context.Context, db int) error
	ScanKeys(ctx context.Context, pattern string, cursor uint64, count int64, typeFilter string) (RedisScanResult, error)
	InspectKey(ctx context.Context, key string) (RedisValue, error)
	SetString(ctx context.Context, key, val string, ttl time.Duration) error
	SetHashField(ctx context.Context, key, field, val string) error
	DeleteHashField(ctx context.Context, key, field string) error
	SetTTL(ctx context.Context, key string, ttl time.Duration) error
	DeleteKey(ctx context.Context, key string) error
	FlushDB(ctx context.Context) error
	RunCommand(ctx context.Context, args []string) (RedisCommandResult, error)
}
