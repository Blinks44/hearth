package dbview

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Blinks44/hearth/internal/store"
)

func TestClassifySQL(t *testing.T) {
	tests := []struct {
		name string
		sql  string
		want SQLClass
	}{
		{"simple select", "SELECT * FROM orders LIMIT 10;", SQLReadOnly},
		{"leading comments", "-- note\n/* block */ SELECT id FROM users", SQLReadOnly},
		{"cte select", "WITH recent AS (SELECT * FROM orders) SELECT * FROM recent", SQLReadOnly},
		{"show tables", "SHOW TABLES", SQLReadOnly},
		{"pragma read", "PRAGMA table_info('orders')", SQLReadOnly},
		{"pragma write", "PRAGMA foreign_keys = OFF", SQLMutation},
		{"insert", "INSERT INTO users(email) VALUES ('a@b.c')", SQLMutation},
		{"update with where", "UPDATE orders SET status = 'paid' WHERE id = 1", SQLMutation},
		{"update without where", "UPDATE orders SET status = 'paid'", SQLDestructive},
		{"delete with where", "DELETE FROM orders WHERE id = 1", SQLMutation},
		{"delete without where", "DELETE FROM orders", SQLDestructive},
		{"delete where inside string", "DELETE FROM orders -- WHERE id = 1", SQLDestructive},
		{"drop table", "DROP TABLE orders;", SQLDestructive},
		{"truncate", "TRUNCATE TABLE logs", SQLDestructive},
		{"alter", "ALTER TABLE users ADD COLUMN role text", SQLDestructive},
		{"multi stmt mixed", "SELECT 1; DROP TABLE foo;", SQLDestructive},
		{"explain select", "EXPLAIN SELECT * FROM orders", SQLReadOnly},
		{"explain analyze delete", "EXPLAIN ANALYZE DELETE FROM orders", SQLDestructive},
		{"string containing drop", "SELECT 'DROP TABLE users' AS txt", SQLReadOnly},
		{"dollar quote containing delete", "SELECT $$DELETE FROM orders$$ AS txt", SQLReadOnly},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ClassifySQL(tc.sql)
			if got.Class != tc.want {
				t.Fatalf("ClassifySQL(%q) = %v (%s), want %v", tc.sql, got.Class, got.Reason, tc.want)
			}
		})
	}
}

func TestQuoteIdentAndPlaceholder(t *testing.T) {
	if got := QuoteIdent(EnginePostgres, `a"b`); got != `"a""b"` {
		t.Fatalf("pg quote = %s", got)
	}
	if got := QuoteIdent(EngineMySQL, "a`b"); got != "`a``b`" {
		t.Fatalf("mysql quote = %s", got)
	}
	if got := Placeholder(EnginePostgres, 2); got != "$2" {
		t.Fatalf("pg placeholder = %s", got)
	}
	if got := Placeholder(EngineMySQL, 2); got != "?" {
		t.Fatalf("mysql placeholder = %s", got)
	}
}

func TestBuildSelectQuerySafety(t *testing.T) {
	cols := []ColumnInfo{
		{Name: "id", Type: "bigint", PrimaryKey: true},
		{Name: "status", Type: "text"},
		{Name: "total", Type: "integer"},
	}

	q, args, err := BuildSelectQuery(EnginePostgres, PageRequest{
		Schema: "public",
		Table:  "orders",
		Filters: []Filter{
			{Column: "status", Op: OpEq, Value: "paid"},
			{Column: "total", Op: OpGte, Value: "5000"},
		},
		Sort:   &SortSpec{Column: "id", Desc: true},
		Limit:  50,
		Offset: 100,
	}, cols, false)
	if err != nil {
		t.Fatalf("BuildSelectQuery failed: %v", err)
	}
	if !strings.Contains(q, `FROM "public"."orders" WHERE "status" = $1 AND "total" >= $2 ORDER BY "id" DESC LIMIT 51 OFFSET 100`) {
		t.Fatalf("unexpected query: %s", q)
	}
	if len(args) != 2 || args[0] != "paid" || args[1] != "5000" {
		t.Fatalf("unexpected args: %#v", args)
	}

	// Reject unknown filter column (SQL injection guard).
	if _, _, err := BuildSelectQuery(EnginePostgres, PageRequest{
		Schema:  "public",
		Table:   "orders",
		Filters: []Filter{{Column: "id; DROP TABLE orders", Op: OpEq, Value: "1"}},
	}, cols, false); err == nil {
		t.Fatal("expected error for unknown filter column")
	}

	// Reject multi-statement RawWhere.
	if _, _, err := BuildSelectQuery(EnginePostgres, PageRequest{
		Schema:   "public",
		Table:    "orders",
		RawWhere: "1=1; DROP TABLE orders",
	}, cols, false); err == nil {
		t.Fatal("expected error for multi-statement RawWhere")
	}
}

func TestBuildSelectQueryQuickSearch(t *testing.T) {
	cols := []ColumnInfo{
		{Name: "id", Type: "bigint", PrimaryKey: true},
		{Name: "title", Type: "varchar(255)"},
		{Name: "payload", Type: "bytea"},
		{Name: "raw_blob", Type: "longblob"},
		{Name: "description", Type: "text"},
	}

	// PostgreSQL: reuses one $N arg across searchable non-binary columns and escapes %, _, !.
	q, args, err := BuildSelectQuery(EnginePostgres, PageRequest{
		Schema:  "public",
		Table:   "badge",
		Search:  "100%_!Контакт",
		Filters: []Filter{{Column: "id", Op: OpGt, Value: "0"}},
	}, cols, false)
	if err != nil {
		t.Fatalf("postgres quick search failed: %v", err)
	}
	wantWhere := `WHERE ("id" > $1) AND (CAST("id" AS TEXT) ILIKE $2 ESCAPE '!' OR CAST("title" AS TEXT) ILIKE $2 ESCAPE '!' OR CAST("description" AS TEXT) ILIKE $2 ESCAPE '!')`
	if !strings.Contains(q, wantWhere) {
		t.Fatalf("unexpected postgres query:\ngot:  %s\nwant: %s", q, wantWhere)
	}
	if strings.Contains(q, `"payload"`) || strings.Contains(q, `"raw_blob"`) {
		if strings.Contains(q[strings.Index(q, "WHERE"):], `"payload"`) || strings.Contains(q[strings.Index(q, "WHERE"):], `"raw_blob"`) {
			t.Fatalf("binary columns should be skipped in quick search WHERE: %s", q)
		}
	}
	if len(args) != 2 || args[0] != "0" || args[1] != "%100!%!_!!Контакт%" {
		t.Fatalf("unexpected postgres args: %#v", args)
	}

	// MariaDB / MySQL: casts to CHAR with LOWER(...) LIKE LOWER(?) ESCAPE '!'.
	mq, margs, err := BuildSelectQuery(EngineMariaDB, PageRequest{
		Schema: "appdb",
		Table:  "badge",
		Search: "Контакт",
	}, cols, false)
	if err != nil {
		t.Fatalf("mariadb quick search failed: %v", err)
	}
	wantMaria := "WHERE LOWER(CAST(`id` AS CHAR)) LIKE LOWER(?) ESCAPE '!' OR LOWER(CAST(`title` AS CHAR)) LIKE LOWER(?) ESCAPE '!' OR LOWER(CAST(`description` AS CHAR)) LIKE LOWER(?) ESCAPE '!'"
	if !strings.Contains(mq, wantMaria) {
		t.Fatalf("unexpected mariadb query:\ngot:  %s\nwant: %s", mq, wantMaria)
	}
	if len(margs) != 3 || margs[0] != "%Контакт%" {
		t.Fatalf("unexpected mariadb args: %#v", margs)
	}

	// SQLite: casts to TEXT.
	sq, sargs, err := BuildSelectQuery(EngineSQLite, PageRequest{
		Schema: "main",
		Table:  "badge",
		Search: "hero",
	}, cols, false)
	if err != nil {
		t.Fatalf("sqlite quick search failed: %v", err)
	}
	if !strings.Contains(sq, `LOWER(CAST("title" AS TEXT)) LIKE LOWER(?) ESCAPE '!'`) {
		t.Fatalf("unexpected sqlite query: %s", sq)
	}
	if len(sargs) != 3 || sargs[0] != "%hero%" {
		t.Fatalf("unexpected sqlite args: %#v", sargs)
	}
}

func TestBuildStagedSQLHierarchy(t *testing.T) {
	noKeyStruct := TableStructure{
		Schema:     "public",
		Table:      "events",
		Kind:       "table",
		Columns:    []ColumnInfo{{Name: "payload", Type: "text"}},
		RowKeyKind: RowKeyNone,
	}
	_, err := BuildStagedSQL(EnginePostgres, noKeyStruct, []RowEdit{{
		Kind:    EditUpdate,
		Changes: map[string]CellValue{"payload": {Text: "x"}},
	}})
	if !errors.Is(err, ErrNoRowIdentifier) {
		t.Fatalf("expected ErrNoRowIdentifier, got %v", err)
	}

	pkStruct := TableStructure{
		Schema: "public",
		Table:  "orders",
		Kind:   "table",
		Columns: []ColumnInfo{
			{Name: "id", Type: "bigint", PrimaryKey: true},
			{Name: "status", Type: "text"},
			{Name: "note", Type: "text", Nullable: true},
		},
		RowKeyKind: RowKeyPK,
		RowKeyCols: []string{"id"},
	}
	plan, err := BuildStagedSQL(EnginePostgres, pkStruct, []RowEdit{
		{
			Kind:      EditUpdate,
			KeyValues: map[string]CellValue{"id": {Text: "10481"}},
			Changes: map[string]CellValue{
				"status": {Text: "refunded"},
				"note":   {Null: true},
			},
		},
		{
			Kind:      EditDelete,
			KeyValues: map[string]CellValue{"id": {Text: "10479"}},
		},
	})
	if err != nil {
		t.Fatalf("BuildStagedSQL failed: %v", err)
	}
	if plan.UpdateCnt != 1 || plan.DeleteCnt != 1 || len(plan.Statements) != 2 {
		t.Fatalf("unexpected plan counts: %+v", plan)
	}
	if !strings.Contains(plan.SQLPreview, "BEGIN;") || !strings.Contains(plan.SQLPreview, "COMMIT;") {
		t.Fatalf("preview missing transaction wrapper: %s", plan.SQLPreview)
	}
	if !strings.Contains(plan.Statements[0].SQL, `"note" = NULL`) {
		t.Fatalf("expected explicit NULL assignment: %s", plan.Statements[0].SQL)
	}
}

func TestParseAndFormatDSNNeverLeaksPassword(t *testing.T) {
	p, pw, err := ParseDSN("postgres://alice:supersecret@db.prod.internal:5433/shop?sslmode=verify-ca&sslrootcert=/etc/ca.pem")
	if err != nil {
		t.Fatalf("ParseDSN failed: %v", err)
	}
	if pw != "supersecret" {
		t.Fatalf("password = %q, want supersecret", pw)
	}
	if p.Engine != "postgres" || p.Host != "db.prod.internal" || p.Port != 5433 || p.DBName != "shop" {
		t.Fatalf("unexpected profile: %+v", p)
	}
	if !p.ReadOnly || p.Env != "prod" {
		t.Fatalf("remote host must default to prod + read-only: %+v", p)
	}
	if p.TLSMode != "verify-ca" || p.TLSCAPath != "/etc/ca.pem" {
		t.Fatalf("unexpected TLS fields: %+v", p)
	}
	formatted := FormatDSN(p)
	if strings.Contains(formatted, "supersecret") {
		t.Fatalf("FormatDSN leaked password: %s", formatted)
	}
	if formatted != "postgresql://alice@db.prod.internal:5433/shop" {
		t.Fatalf("FormatDSN = %q", formatted)
	}
	sp, _, err := ParseDSN("sqlite:///C:/Users/dev/app.sqlite")
	if err != nil {
		t.Fatalf("ParseDSN sqlite windows URI: %v", err)
	}
	if strings.HasPrefix(sp.File, "/") || !strings.HasPrefix(sp.File, "C:") {
		t.Fatalf("expected stripped Windows drive path, got %q", sp.File)
	}
}

func TestEffectiveReadOnlyDefaults(t *testing.T) {
	if EffectiveReadOnly(store.DatabaseProfile{Engine: "postgres", Host: "127.0.0.1"}) {
		t.Fatal("localhost should default to read-write")
	}
	if !EffectiveReadOnly(store.DatabaseProfile{Engine: "postgres", Host: "pg.staging.corp"}) {
		t.Fatal("untagged remote host should default to read-only")
	}
	if EffectiveReadOnly(store.DatabaseProfile{Engine: "mysql", Host: "db.staging.corp", Env: string(EnvStaging), ReadOnly: false}) {
		t.Fatal("explicit staging profile with ReadOnly=false should open writable")
	}
	if !EffectiveReadOnly(store.DatabaseProfile{Engine: "mysql", Host: "db.staging.corp", Env: string(EnvStaging), ReadOnly: true}) {
		t.Fatal("staging profile with ReadOnly=true should open read-only")
	}
	if !EffectiveReadOnly(store.DatabaseProfile{Engine: "postgres", Host: "db.prod.corp", Env: string(EnvProd), ReadOnly: false}) {
		t.Fatal("prod profile should always default to read-only")
	}
	if EffectiveReadOnly(store.DatabaseProfile{Engine: "sqlite", File: "/tmp/app.sqlite"}) {
		t.Fatal("local sqlite should default to read-write")
	}
}

func TestBuildTLSConfigCustomCA(t *testing.T) {
	dir := t.TempDir()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "Test CA"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IsCA:         true,
		KeyUsage:     x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	caPath := filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(caPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := BuildTLSConfig(TLSVerifyCA, caPath, "db.internal")
	if err != nil {
		t.Fatalf("BuildTLSConfig failed: %v", err)
	}
	if cfg == nil || cfg.InsecureSkipVerify || cfg.RootCAs == nil {
		t.Fatalf("unexpected tls config: %+v", cfg)
	}
}

func TestClassifyRedisCommand(t *testing.T) {
	if ClassifyRedisCommand([]string{"SCAN", "0"}) != SQLReadOnly {
		t.Fatal("SCAN should be read-only")
	}
	if ClassifyRedisCommand([]string{"HSET", "k", "f", "v"}) != SQLMutation {
		t.Fatal("HSET should be mutation")
	}
	if ClassifyRedisCommand([]string{"FLUSHDB"}) != SQLDestructive {
		t.Fatal("FLUSHDB should be destructive")
	}
	if ClassifyRedisCommand([]string{"KEYS", "*"}) != SQLDestructive {
		t.Fatal("KEYS * should be flagged destructive")
	}
}
