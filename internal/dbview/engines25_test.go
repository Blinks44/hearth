package dbview

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/store"
)

func TestParseAndFormatDSN_Engines25(t *testing.T) {
	cases := []struct {
		name       string
		raw        string
		wantEngine Engine
		wantHost   string
		wantPort   int
		wantDB     string
		wantPass   string
		wantRO     bool
		wantTLS    TLSMode
	}{
		{
			name:       "mssql local",
			raw:        "sqlserver://sa:S3cr3t@localhost:1433?database=orders",
			wantEngine: EngineMSSQL,
			wantHost:   "localhost",
			wantPort:   1433,
			wantDB:     "orders",
			wantPass:   "S3cr3t",
			wantRO:     false,
		},
		{
			name:       "mssql remote prod default RO",
			raw:        "mssql://app:pw@sql.prod.internal/billing?encrypt=true",
			wantEngine: EngineMSSQL,
			wantHost:   "sql.prod.internal",
			wantPort:   1433,
			wantDB:     "billing",
			wantPass:   "pw",
			wantRO:     true,
			wantTLS:    TLSRequired,
		},
		{
			name:       "clickhouse local always RO",
			raw:        "clickhouse://default:chpass@127.0.0.1:8123/analytics",
			wantEngine: EngineClickHouse,
			wantHost:   "127.0.0.1",
			wantPort:   8123,
			wantDB:     "analytics",
			wantPass:   "chpass",
			wantRO:     true,
		},
		{
			name:       "mongodb srv remote",
			raw:        "mongodb+srv://admin:topsecret@cluster0.example.net/shop",
			wantEngine: EngineMongo,
			wantHost:   "cluster0.example.net",
			wantPort:   27017,
			wantDB:     "shop",
			wantPass:   "topsecret",
			wantRO:     true,
			wantTLS:    TLSRequired,
		},
		{
			name:       "elasticsearch http port inference",
			raw:        "http://elastic:changeme@127.0.0.1:9200",
			wantEngine: EngineElastic,
			wantHost:   "127.0.0.1",
			wantPort:   9200,
			wantPass:   "changeme",
			wantRO:     false,
		},
		{
			name:       "opensearch explicit scheme",
			raw:        "opensearch://admin:pw@os.internal:9200",
			wantEngine: EngineOpenSearch,
			wantHost:   "os.internal",
			wantPort:   9200,
			wantPass:   "pw",
			wantRO:     true,
		},
		{
			name:       "meilisearch http port inference",
			raw:        "http://localhost:7700",
			wantEngine: EngineMeilisearch,
			wantHost:   "localhost",
			wantPort:   7700,
			wantRO:     false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, pw, err := ParseDSN(tc.raw)
			if err != nil {
				t.Fatalf("ParseDSN(%q): %v", tc.raw, err)
			}
			if NormalizeEngine(p.Engine) != tc.wantEngine {
				t.Errorf("Engine = %q, want %q", p.Engine, tc.wantEngine)
			}
			if p.Host != tc.wantHost || p.Port != tc.wantPort || p.DBName != tc.wantDB {
				t.Errorf("got %s:%d/%s, want %s:%d/%s", p.Host, p.Port, p.DBName, tc.wantHost, tc.wantPort, tc.wantDB)
			}
			if pw != tc.wantPass {
				t.Errorf("password = %q, want %q", pw, tc.wantPass)
			}
			if EffectiveReadOnly(p) != tc.wantRO {
				t.Errorf("EffectiveReadOnly = %v, want %v", EffectiveReadOnly(p), tc.wantRO)
			}
			if tc.wantTLS != "" && TLSMode(p.TLSMode) != tc.wantTLS {
				t.Errorf("TLSMode = %q, want %q", p.TLSMode, tc.wantTLS)
			}
			formatted := FormatDSN(p)
			if tc.wantPass != "" && strings.Contains(formatted, tc.wantPass) {
				t.Errorf("FormatDSN leaked password: %q", formatted)
			}
		})
	}
}

func TestMSSQLDialectQueriesAndStagedSQL(t *testing.T) {
	cols := []ColumnInfo{
		{Name: "id", Type: "int", PrimaryKey: true},
		{Name: "email", Type: "nvarchar(255)"},
	}
	st := TableStructure{
		Schema:     "dbo",
		Table:      "users",
		Kind:       "table",
		Columns:    cols,
		RowKeyKind: RowKeyPK,
		RowKeyCols: []string{"id"},
	}

	q, args, err := BuildSelectQuery(EngineMSSQL, PageRequest{
		Schema: "dbo",
		Table:  "users",
		Search: "alice",
		Limit:  25,
		Offset: 50,
	}, cols, false)
	if err != nil {
		t.Fatalf("BuildSelectQuery(MSSQL): %v", err)
	}
	if !strings.Contains(q, "[dbo].[users]") {
		t.Errorf("expected MSSQL bracket quoting, got %q", q)
	}
	if !strings.Contains(q, "ORDER BY (SELECT NULL) OFFSET 50 ROWS FETCH NEXT 26 ROWS ONLY") {
		t.Errorf("expected T-SQL OFFSET/FETCH pagination, got %q", q)
	}
	if !strings.Contains(q, "@p1") || len(args) == 0 {
		t.Errorf("expected @p1 placeholders and args, got %q args=%v", q, args)
	}

	plan, err := BuildStagedSQL(EngineMSSQL, st, []RowEdit{
		{
			Kind:      EditUpdate,
			KeyValues: map[string]CellValue{"id": {Text: "42"}},
			Changes:   map[string]CellValue{"email": {Text: "new@example.com"}},
		},
		{
			Kind:    EditInsert,
			Changes: map[string]CellValue{"email": {Text: "add@example.com"}},
		},
		{
			Kind:      EditDelete,
			KeyValues: map[string]CellValue{"id": {Text: "7"}},
		},
	})
	if err != nil {
		t.Fatalf("BuildStagedSQL(MSSQL): %v", err)
	}
	if plan.UpdateCnt != 1 || plan.InsertCnt != 1 || plan.DeleteCnt != 1 || len(plan.Statements) != 3 {
		t.Fatalf("unexpected plan counts: %+v", plan)
	}
	if !strings.Contains(plan.Statements[0].SQL, "UPDATE [dbo].[users] SET [email] = @p1 WHERE [id] = @p2") {
		t.Errorf("unexpected MSSQL UPDATE SQL: %q", plan.Statements[0].SQL)
	}
	if !strings.Contains(plan.Statements[1].SQL, "INSERT INTO [dbo].[users] ([email]) VALUES (@p1)") {
		t.Errorf("unexpected MSSQL INSERT SQL: %q", plan.Statements[1].SQL)
	}
	if !strings.Contains(plan.Statements[2].SQL, "DELETE FROM [dbo].[users] WHERE [id] = @p1") {
		t.Errorf("unexpected MSSQL DELETE SQL: %q", plan.Statements[2].SQL)
	}
}

func TestClickHouseRejectsStagedEdits(t *testing.T) {
	st := TableStructure{
		Schema:     "default",
		Table:      "events",
		Kind:       "table",
		Columns:    []ColumnInfo{{Name: "id", Type: "UInt64", PrimaryKey: true}},
		RowKeyKind: RowKeyPK,
		RowKeyCols: []string{"id"},
	}
	_, err := BuildStagedSQL(EngineClickHouse, st, []RowEdit{
		{
			Kind:      EditDelete,
			KeyValues: map[string]CellValue{"id": {Text: "1"}},
		},
	})
	if !errors.Is(err, ErrReadOnly) {
		t.Fatalf("expected ErrReadOnly for ClickHouse staged SQL, got %v", err)
	}
}

func TestMongoPipelineReadOnlyGuard(t *testing.T) {
	if _, err := ParseMongoFilterJSON(`{"status": "active", "count": {"$gte": 5}}`); err != nil {
		t.Fatalf("valid filter failed: %v", err)
	}
	if _, err := ParseReadOnlyMongoPipeline(`[{"$match": {"active": true}}, {"$limit": 10}]`); err != nil {
		t.Fatalf("valid read-only pipeline failed: %v", err)
	}
	for _, bad := range []string{
		`[{"$match": {}}, {"$out": "evil_copy"}]`,
		`[{"$merge": {"into": "other_coll"}}]`,
	} {
		_, err := ParseReadOnlyMongoPipeline(bad)
		if !errors.Is(err, ErrReadOnly) {
			t.Errorf("pipeline %s: got %v, want ErrReadOnly", bad, err)
		}
	}
}

func TestClickHouseHTTPAdapter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-ClickHouse-User") != "default" {
			t.Errorf("missing X-ClickHouse-User header")
		}
		if r.URL.Query().Get("readonly") != "1" {
			t.Errorf("expected readonly=1 query param")
		}
		q := r.URL.Query().Get("default_format")
		if q == "TabSeparated" {
			_, _ = w.Write([]byte("1\n"))
			return
		}
		if q == "TabSeparatedRaw" {
			_, _ = w.Write([]byte("Expression ((Projection + Before ORDER BY))\n  ReadFromMergeTree (default.events)\n"))
			return
		}
		resp := chJSONResponse{
			Meta: []struct {
				Name string `json:"name"`
				Type string `json:"type"`
			}{
				{Name: "id", Type: "UInt64"},
				{Name: "event", Type: "String"},
			},
			Data: []map[string]any{
				{"id": float64(1), "event": "signup"},
			},
			Rows: 1,
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	sess, err := openClickHouse(context.Background(), store.DatabaseProfile{
		Engine: string(EngineClickHouse),
		Host:   u.Hostname(),
		Port:   port,
		User:   "default",
		DBName: "default",
	}, Credentials{})
	if err != nil {
		t.Fatalf("openClickHouse: %v", err)
	}
	defer func() { _ = sess.Close() }()

	if !sess.ReadOnly() {
		t.Fatalf("ClickHouse session should default to read-only")
	}
	qr, err := sess.RunQuery(context.Background(), "SELECT id, event FROM events", false)
	if err != nil {
		t.Fatalf("RunQuery: %v", err)
	}
	if len(qr.Columns) != 2 || len(qr.Rows) != 1 || qr.Rows[0][1].Text != "signup" {
		t.Fatalf("unexpected query result: %+v", qr)
	}
	exp, err := sess.RunQuery(context.Background(), "SELECT id FROM events", true)
	if err != nil || !strings.Contains(exp.ExplainText, "ReadFromMergeTree") {
		t.Fatalf("EXPLAIN failed: %+v err=%v", exp, err)
	}
	if _, err := sess.RunQuery(context.Background(), "DROP TABLE events", false); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("expected ErrReadOnly on DROP TABLE, got %v", err)
	}
}

func TestSearchHTTPAdapter_ElasticAndReadOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/":
			_, _ = w.Write([]byte(`{"cluster_name":"local-es","version":{"number":"8.15.0"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/_cat/indices":
			_, _ = w.Write([]byte(`[{"index":"logs","health":"green","status":"open","docs.count":"42","store.size":"8192","pri":"1","rep":"0"}]`))
		case r.Method == http.MethodGet && r.URL.Path == "/logs/_mapping":
			_, _ = w.Write([]byte(`{"logs":{"mappings":{"properties":{"msg":{"type":"text"}}}}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/logs/_search":
			_, _ = w.Write([]byte(`{"hits":{"total":{"value":1},"hits":[{"_id":"doc-1","_index":"logs","_score":1.5,"_source":{"msg":"hello"}}]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	sess, err := openSearch(context.Background(), EngineElastic, store.DatabaseProfile{
		Engine:   string(EngineElastic),
		Host:     u.Hostname(),
		Port:     port,
		Env:      string(EnvProd),
		ReadOnly: true,
	}, Credentials{})
	if err != nil {
		t.Fatalf("openSearch: %v", err)
	}
	defer func() { _ = sess.Close() }()

	ov, err := sess.Overview(context.Background())
	if err != nil || ov.Version != "8.15.0" || ov.CurrentDatabase != "local-es" {
		t.Fatalf("Overview: %+v err=%v", ov, err)
	}
	idxs, err := sess.Indices(context.Background())
	if err != nil || len(idxs) != 1 || idxs[0].Name != "logs" || idxs[0].DocCount != 42 {
		t.Fatalf("Indices: %+v err=%v", idxs, err)
	}
	mapping, err := sess.Mapping(context.Background(), "logs")
	if err != nil || !strings.Contains(mapping, `"properties"`) {
		t.Fatalf("Mapping: %q err=%v", mapping, err)
	}
	res, err := sess.Search(context.Background(), SearchQueryRequest{Index: "logs", QueryText: "hello"})
	if err != nil || res.Total != 1 || len(res.Hits) != 1 || res.Hits[0].ID != "doc-1" {
		t.Fatalf("Search: %+v err=%v", res, err)
	}
	if _, err := sess.UpsertDocument(context.Background(), "logs", "doc-1", `{"msg":"x"}`); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("UpsertDocument in Prod RO: got %v, want ErrReadOnly", err)
	}
	if err := sess.DeleteDocument(context.Background(), "logs", "doc-1"); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("DeleteDocument in Prod RO: got %v, want ErrReadOnly", err)
	}
}
