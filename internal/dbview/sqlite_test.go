package dbview

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/Blinks44/hearth/internal/store"
)

func createTestSQLiteDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shop.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = db.Close() }()

	schema := `
	CREATE TABLE users (
		id INTEGER PRIMARY KEY,
		email TEXT NOT NULL UNIQUE
	);
	CREATE TABLE orders (
		id INTEGER PRIMARY KEY,
		user_id INTEGER NOT NULL REFERENCES users(id),
		status TEXT NOT NULL DEFAULT 'pending',
		total INTEGER NOT NULL,
		note TEXT
	);
	CREATE INDEX idx_orders_status ON orders(status);
	CREATE TABLE unique_only (
		code TEXT NOT NULL UNIQUE,
		label TEXT
	);
	CREATE TABLE logs_rowid (
		msg TEXT
	);
	CREATE VIEW v_paid AS SELECT id, total FROM orders WHERE status = 'paid';

	INSERT INTO users (id, email) VALUES (1, 'anna@acme.dev'), (2, 'mark@north.io');
	INSERT INTO orders (id, user_id, status, total, note) VALUES
		(101, 1, 'paid', 12400, ''),
		(102, 2, 'refunded', 8900, NULL),
		(103, 1, 'paid', 24500, 'vip');
	INSERT INTO unique_only (code, label) VALUES ('A1', 'alpha');
	INSERT INTO logs_rowid (msg) VALUES ('hello'), ('world');
	`
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("init schema: %v", err)
	}
	return path
}

func TestSQLiteSessionEndToEnd(t *testing.T) {
	ctx := context.Background()
	path := createTestSQLiteDB(t)

	sess, err := Open(ctx, ProfileFromSQLite(path), Credentials{})
	if err != nil {
		t.Fatalf("Open sqlite failed: %v", err)
	}
	defer func() { _ = sess.Close() }()

	sqlSess, ok := sess.(SQLSession)
	if !ok {
		t.Fatalf("expected SQLSession, got %T", sess)
	}

	ov, err := sqlSess.Overview(ctx)
	if err != nil {
		t.Fatalf("Overview failed: %v", err)
	}
	if ov.Engine != EngineSQLite || ov.Version == "" || len(ov.Databases) != 1 {
		t.Fatalf("unexpected overview: %+v", ov)
	}

	tables, err := sqlSess.Tables(ctx, "main")
	if err != nil {
		t.Fatalf("Tables failed: %v", err)
	}
	if len(tables) != 5 {
		t.Fatalf("got %d tables/views, want 5: %+v", len(tables), tables)
	}

	// 1. Primary key + Foreign key table
	ordersSt, err := sqlSess.Structure(ctx, "main", "orders")
	if err != nil {
		t.Fatalf("Structure(orders) failed: %v", err)
	}
	if ordersSt.RowKeyKind != RowKeyPK || len(ordersSt.RowKeyCols) != 1 || ordersSt.RowKeyCols[0] != "id" {
		t.Fatalf("orders RowKey = (%s, %v)", ordersSt.RowKeyKind, ordersSt.RowKeyCols)
	}
	var foundFK, foundAutoID bool
	for _, c := range ordersSt.Columns {
		if c.Name == "id" && c.PrimaryKey && c.AutoIncrement {
			foundAutoID = true
		}
		if c.Name == "user_id" && c.ForeignKey != nil && c.ForeignKey.RefTable == "users" && c.ForeignKey.RefColumn == "id" {
			foundFK = true
		}
	}
	if !foundAutoID {
		t.Fatalf("expected AutoIncrement on orders.id INTEGER PRIMARY KEY: %+v", ordersSt.Columns)
	}
	if !foundFK {
		t.Fatalf("expected FK on orders.user_id -> users.id: %+v", ordersSt.Columns)
	}

	// 2. NOT NULL UNIQUE fallback
	uniqSt, err := sqlSess.Structure(ctx, "main", "unique_only")
	if err != nil {
		t.Fatalf("Structure(unique_only) failed: %v", err)
	}
	if uniqSt.RowKeyKind != RowKeyUnique || len(uniqSt.RowKeyCols) != 1 || uniqSt.RowKeyCols[0] != "code" {
		t.Fatalf("unique_only RowKey = (%s, %v)", uniqSt.RowKeyKind, uniqSt.RowKeyCols)
	}

	// 3. SQLite rowid fallback
	rowidSt, err := sqlSess.Structure(ctx, "main", "logs_rowid")
	if err != nil {
		t.Fatalf("Structure(logs_rowid) failed: %v", err)
	}
	if rowidSt.RowKeyKind != RowKeyRowID || !rowidSt.CanInlineEdit() {
		t.Fatalf("logs_rowid RowKey = %s, canEdit = %v", rowidSt.RowKeyKind, rowidSt.CanInlineEdit())
	}

	// 4. View cannot be inline edited
	viewSt, err := sqlSess.Structure(ctx, "main", "v_paid")
	if err != nil {
		t.Fatalf("Structure(v_paid) failed: %v", err)
	}
	if viewSt.Kind != "view" || viewSt.CanInlineEdit() {
		t.Fatalf("v_paid should be read-only view: %+v", viewSt)
	}

	// FetchPage with filter, sort, pagination and NULL vs "" check
	page, err := sqlSess.FetchPage(ctx, PageRequest{
		Schema:  "main",
		Table:   "orders",
		Filters: []Filter{{Column: "status", Op: OpEq, Value: "paid"}},
		Sort:    &SortSpec{Column: "total", Desc: true},
		Limit:   1,
		Offset:  0,
	})
	if err != nil {
		t.Fatalf("FetchPage failed: %v", err)
	}
	if len(page.Rows) != 1 || !page.HasMore {
		t.Fatalf("expected 1 row + HasMore=true, got %d, %v", len(page.Rows), page.HasMore)
	}
	if page.Rows[0][0].Text != "103" {
		t.Fatalf("expected top paid order 103, got %s", page.Rows[0][0].Text)
	}

	// Check NULL vs empty string on orders
	allPage, err := sqlSess.FetchPage(ctx, PageRequest{
		Schema: "main",
		Table:  "orders",
		Sort:   &SortSpec{Column: "id"},
	})
	if err != nil {
		t.Fatalf("FetchPage all failed: %v", err)
	}
	// Row 101 note is "" (not null), row 102 note is NULL.
	if allPage.Rows[0][4].Null || allPage.Rows[0][4].Text != "" {
		t.Fatalf("expected non-null empty string for order 101 note, got %+v", allPage.Rows[0][4])
	}
	if !allPage.Rows[1][4].Null {
		t.Fatalf("expected NULL for order 102 note, got %+v", allPage.Rows[1][4])
	}

	// Quick search across all non-binary columns (case-insensitive substring + numeric match).
	searchText, err := sqlSess.FetchPage(ctx, PageRequest{
		Schema: "main",
		Table:  "orders",
		Search: "VIP",
	})
	if err != nil {
		t.Fatalf("FetchPage quick search text failed: %v", err)
	}
	if len(searchText.Rows) != 1 || searchText.Rows[0][0].Text != "103" {
		t.Fatalf("expected quick search 'VIP' to match order 103, got %+v", searchText.Rows)
	}
	searchNum, err := sqlSess.FetchPage(ctx, PageRequest{
		Schema: "main",
		Table:  "orders",
		Search: "102",
	})
	if err != nil {
		t.Fatalf("FetchPage quick search numeric failed: %v", err)
	}
	if len(searchNum.Rows) != 1 || searchNum.Rows[0][0].Text != "102" {
		t.Fatalf("expected quick search '102' to match order 102, got %+v", searchNum.Rows)
	}

	// Staged edit on PK table: update + insert + delete
	plan, err := BuildStagedSQL(EngineSQLite, ordersSt, []RowEdit{
		{
			Kind:      EditUpdate,
			KeyValues: map[string]CellValue{"id": {Text: "102"}},
			Changes:   map[string]CellValue{"status": {Text: "paid"}, "note": {Text: "recovered"}},
		},
		{
			Kind:    EditInsert,
			Changes: map[string]CellValue{"id": {Text: "104"}, "user_id": {Text: "2"}, "status": {Text: "pending"}, "total": {Text: "500"}},
		},
		{
			Kind:      EditDelete,
			KeyValues: map[string]CellValue{"id": {Text: "101"}},
		},
	})
	if err != nil {
		t.Fatalf("BuildStagedSQL failed: %v", err)
	}
	if err := sqlSess.ApplyStaged(ctx, plan); err != nil {
		t.Fatalf("ApplyStaged failed: %v", err)
	}

	// Verify staged changes persisted
	qr, err := sqlSess.RunQuery(ctx, "SELECT id, status, note FROM orders ORDER BY id", false)
	if err != nil {
		t.Fatalf("RunQuery failed: %v", err)
	}
	if len(qr.Rows) != 3 || qr.Rows[0][0].Text != "102" || qr.Rows[0][1].Text != "paid" || qr.Rows[2][0].Text != "104" {
		t.Fatalf("unexpected rows after staged edits: %+v", qr.Rows)
	}

	// Staged edit via SQLite rowid
	rowidPage, err := sqlSess.FetchPage(ctx, PageRequest{Schema: "main", Table: "logs_rowid"})
	if err != nil || len(rowidPage.RowIDs) != 2 {
		t.Fatalf("expected 2 rowids, got %v (err=%v)", rowidPage.RowIDs, err)
	}
	rowidPlan, err := BuildStagedSQL(EngineSQLite, rowidSt, []RowEdit{{
		Kind:      EditUpdate,
		KeyValues: map[string]CellValue{"_rowid_": {Text: rowidPage.RowIDs[0]}},
		Changes:   map[string]CellValue{"msg": {Text: "updated"}},
	}})
	if err != nil {
		t.Fatalf("BuildStagedSQL(rowid) failed: %v", err)
	}
	if err := sqlSess.ApplyStaged(ctx, rowidPlan); err != nil {
		t.Fatalf("ApplyStaged(rowid) failed: %v", err)
	}

	// EXPLAIN works
	exp, err := sqlSess.RunQuery(ctx, "SELECT * FROM orders WHERE status = 'paid'", true)
	if err != nil || exp.ExplainText == "" {
		t.Fatalf("EXPLAIN failed: %v (%q)", err, exp.ExplainText)
	}

	// Read-only mode blocks writes
	sqlSess.SetReadOnly(true)
	if _, err := sqlSess.RunQuery(ctx, "DELETE FROM orders WHERE id = 102", false); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("expected ErrReadOnly in RO mode, got %v", err)
	}
	if err := sqlSess.ApplyStaged(ctx, rowidPlan); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("expected ErrReadOnly on ApplyStaged in RO mode, got %v", err)
	}
}

func TestProfileFromKubeForwardAndServer(t *testing.T) {
	p, ok := ProfileFromKubeForward("kind-dev", "staging", "svc/postgres-primary", 15432, 5432)
	if !ok || p.Engine != "postgres" || p.Port != 15432 || !p.ReadOnly {
		t.Fatalf("unexpected k8s profile: %+v (ok=%v)", p, ok)
	}
	if p.PasswordSecretKey() == "" {
		t.Fatal("expected non-empty secret key")
	}
	if _, found := store.FindDatabaseProfile([]store.DatabaseProfile{p}, p.ID); !found {
		t.Fatal("FindDatabaseProfile failed")
	}
}
