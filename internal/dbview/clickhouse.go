package dbview

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Blinks44/hearth/internal/store"
)

type clickhouseSession struct {
	mu       sync.RWMutex
	profile  store.DatabaseProfile
	creds    Credentials
	client   *http.Client
	tunnel   *SSHTunnel
	baseURL  string
	dbName   string
	timeout  time.Duration
	readOnly atomic.Bool
}

type chJSONResponse struct {
	Meta []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	} `json:"meta"`
	Data       []map[string]any `json:"data"`
	Rows       int64            `json:"rows"`
	Statistics struct {
		Elapsed   float64 `json:"elapsed"`
		RowsRead  int64   `json:"rows_read"`
		BytesRead int64   `json:"bytes_read"`
	} `json:"statistics"`
}

func openClickHouse(ctx context.Context, profile store.DatabaseProfile, creds Credentials) (SQLSession, error) {
	s := &clickhouseSession{
		profile: profile,
		creds:   creds,
		dbName:  profile.DBName,
		timeout: EffectiveTimeout(profile),
	}
	if s.dbName == "" {
		s.dbName = "default"
	}
	// ClickHouse OLAP sessions default to read-only.
	s.readOnly.Store(true)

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

	host := profile.Host
	if host == "" {
		host = "127.0.0.1"
	}
	port := profile.Port
	if port <= 0 {
		port = EngineClickHouse.DefaultPort()
	}

	scheme := "http"
	tlsCfg, err := BuildTLSConfig(TLSMode(profile.TLSMode), profile.TLSCAPath, host)
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	if tlsCfg != nil {
		scheme = "https"
	}
	s.baseURL = fmt.Sprintf("%s://%s", scheme, net.JoinHostPort(host, strconv.Itoa(port)))

	tr := &http.Transport{
		TLSClientConfig:     tlsCfg,
		MaxIdleConns:        4,
		IdleConnTimeout:     30 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	if s.tunnel != nil {
		tr.DialContext = s.tunnel.DialContext
	} else {
		tr.DialContext = (&net.Dialer{Timeout: 10 * time.Second}).DialContext
	}
	s.client = &http.Client{Transport: tr}

	if _, err := s.Ping(ctx); err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("connect ClickHouse: %w", err)
	}
	return s, nil
}

func (s *clickhouseSession) Engine() Engine { return EngineClickHouse }
func (s *clickhouseSession) Profile() store.DatabaseProfile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p := s.profile
	p.DBName = s.dbName
	return p
}
func (s *clickhouseSession) ReadOnly() bool { return s.readOnly.Load() }
func (s *clickhouseSession) SetReadOnly(ro bool) {
	// Keep read-only enforceable, allow user to unlock only for ad-hoc SQL if desired.
	s.readOnly.Store(ro)
}

func (s *clickhouseSession) Close() error {
	s.mu.Lock()
	tunnel := s.tunnel
	s.tunnel = nil
	if s.client != nil {
		s.client.CloseIdleConnections()
	}
	s.mu.Unlock()
	if tunnel != nil {
		return tunnel.Close()
	}
	return nil
}

func (s *clickhouseSession) currentDBName() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.dbName
}

func (s *clickhouseSession) SwitchDatabase(ctx context.Context, dbName string) error {
	dbName = strings.TrimSpace(dbName)
	if dbName == "" {
		return fmt.Errorf("empty database name")
	}
	s.mu.Lock()
	prev := s.dbName
	s.dbName = dbName
	s.mu.Unlock()
	if _, err := s.Ping(ctx); err != nil {
		s.mu.Lock()
		s.dbName = prev
		s.mu.Unlock()
		return err
	}
	return nil
}

func (s *clickhouseSession) execHTTP(ctx context.Context, query string, params map[string]string, format string) ([]byte, error) {
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	u, err := url.Parse(s.baseURL)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	if db := s.currentDBName(); db != "" {
		q.Set("database", db)
	}
	if format != "" {
		q.Set("default_format", format)
	}
	if s.ReadOnly() {
		q.Set("readonly", "1")
	}
	for k, v := range params {
		q.Set("param_"+k, v)
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(qctx, http.MethodPost, u.String(), strings.NewReader(query))
	if err != nil {
		return nil, err
	}
	if s.profile.User != "" {
		req.Header.Set("X-ClickHouse-User", s.profile.User)
	}
	if s.creds.Password != "" {
		req.Header.Set("X-ClickHouse-Key", s.creds.Password)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 512 {
			msg = msg[:512] + "…"
		}
		return nil, fmt.Errorf("ClickHouse HTTP %d: %s", resp.StatusCode, msg)
	}
	return body, nil
}

func (s *clickhouseSession) queryJSON(ctx context.Context, query string, params map[string]string) (chJSONResponse, error) {
	body, err := s.execHTTP(ctx, query, params, "JSON")
	if err != nil {
		return chJSONResponse{}, err
	}
	var out chJSONResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return chJSONResponse{}, fmt.Errorf("decode ClickHouse JSON: %w", err)
	}
	return out, nil
}

func (s *clickhouseSession) Ping(ctx context.Context) (time.Duration, error) {
	start := time.Now()
	if _, err := s.execHTTP(ctx, "SELECT 1", nil, "TabSeparated"); err != nil {
		return 0, err
	}
	return time.Since(start), nil
}

func (s *clickhouseSession) Overview(ctx context.Context) (ServerOverview, error) {
	ov := ServerOverview{
		Engine:          EngineClickHouse,
		CurrentDatabase: s.currentDBName(),
		CurrentSchema:   s.currentDBName(),
	}
	start := time.Now()
	res, err := s.queryJSON(ctx, "SELECT version() AS ver, uptime() AS up", nil)
	if err != nil {
		return ov, fmt.Errorf("ClickHouse overview: %w", err)
	}
	ov.Latency = time.Since(start)
	if len(res.Data) > 0 {
		ov.Version = chString(res.Data[0]["ver"])
		ov.UptimeSeconds = chInt64(res.Data[0]["up"])
	}

	if dbs, err := s.queryJSON(ctx, `
		SELECT d.name AS name,
		       d.engine AS engine,
		       countIf(t.name != '') AS tables,
		       coalesce(sum(t.total_bytes), 0) AS bytes
		FROM system.databases d
		LEFT JOIN system.tables t ON t.database = d.name
		GROUP BY d.name, d.engine
		ORDER BY d.name
	`, nil); err == nil {
		sysDBs := []string{"system", "information_schema"}
		for _, row := range dbs.Data {
			name := chString(row["name"])
			ov.Databases = append(ov.Databases, DatabaseInfo{
				Name:       name,
				Encoding:   chString(row["engine"]),
				TableCount: int(chInt64(row["tables"])),
				SizeBytes:  chInt64(row["bytes"]),
				System:     slices.Contains(sysDBs, strings.ToLower(name)),
			})
		}
	}

	if procs, err := s.queryJSON(ctx, `
		SELECT query_id, initial_database, user, elapsed, substring(query, 1, 240) AS q
		FROM system.processes
		LIMIT 50
	`, nil); err == nil {
		ov.ActiveConnections = len(procs.Data)
		for _, row := range procs.Data {
			ov.Connections = append(ov.Connections, ActiveConnection{
				PID:      chString(row["query_id"]),
				Database: chString(row["initial_database"]),
				User:     chString(row["user"]),
				State:    "running",
				Duration: fmt.Sprintf("%.2fs", chFloat64(row["elapsed"])),
				Query:    chString(row["q"]),
			})
		}
	}

	return ov, nil
}

func (s *clickhouseSession) Schemas(ctx context.Context) ([]SchemaInfo, error) {
	res, err := s.queryJSON(ctx, `
		SELECT d.name AS name, countIf(t.name != '') AS tables
		FROM system.databases d
		LEFT JOIN system.tables t ON t.database = d.name
		WHERE d.name NOT IN ('system', 'INFORMATION_SCHEMA', 'information_schema')
		GROUP BY d.name
		ORDER BY d.name
	`, nil)
	if err != nil {
		return nil, fmt.Errorf("list ClickHouse databases: %w", err)
	}
	out := make([]SchemaInfo, 0, len(res.Data))
	for _, row := range res.Data {
		out = append(out, SchemaInfo{
			Name:       chString(row["name"]),
			TableCount: int(chInt64(row["tables"])),
		})
	}
	return out, nil
}

func (s *clickhouseSession) Tables(ctx context.Context, schema string) ([]TableInfo, error) {
	if schema == "" {
		schema = s.currentDBName()
	}
	res, err := s.queryJSON(ctx, `
		SELECT database, name, engine,
		       coalesce(total_rows, -1) AS total_rows,
		       coalesce(total_bytes, -1) AS total_bytes
		FROM system.tables
		WHERE database = {db:String}
		ORDER BY name
	`, map[string]string{"db": schema})
	if err != nil {
		return nil, fmt.Errorf("list ClickHouse tables: %w", err)
	}
	out := make([]TableInfo, 0, len(res.Data))
	for _, row := range res.Data {
		engine := chString(row["engine"])
		kind := "table"
		if strings.Contains(strings.ToLower(engine), "view") {
			kind = "view"
		}
		out = append(out, TableInfo{
			Schema:      chString(row["database"]),
			Name:        chString(row["name"]),
			Kind:        kind,
			RowEstimate: chInt64(row["total_rows"]),
			SizeBytes:   chInt64(row["total_bytes"]),
		})
	}
	return out, nil
}

func (s *clickhouseSession) Structure(ctx context.Context, schema, table string) (TableStructure, error) {
	if schema == "" {
		schema = s.currentDBName()
	}
	st := TableStructure{
		Schema:      schema,
		Table:       table,
		Kind:        "table",
		RowEstimate: -1,
		SizeBytes:   -1,
		RowKeyKind:  RowKeyNone, // OLAP: inline row edits disabled
	}
	params := map[string]string{"db": schema, "tbl": table}

	var engineName string
	if meta, err := s.queryJSON(ctx, `
		SELECT engine,
		       coalesce(total_rows, -1) AS total_rows,
		       coalesce(total_bytes, -1) AS total_bytes,
		       create_table_query
		FROM system.tables
		WHERE database = {db:String} AND name = {tbl:String}
		LIMIT 1
	`, params); err == nil && len(meta.Data) > 0 {
		row := meta.Data[0]
		engineName = chString(row["engine"])
		if strings.Contains(strings.ToLower(engineName), "view") {
			st.Kind = "view"
		}
		st.RowEstimate = chInt64(row["total_rows"])
		st.SizeBytes = chInt64(row["total_bytes"])
		st.DDL = chString(row["create_table_query"])
	}

	cols, err := s.queryJSON(ctx, `
		SELECT position, name, type, default_expression, is_in_primary_key
		FROM system.columns
		WHERE database = {db:String} AND table = {tbl:String}
		ORDER BY position
	`, params)
	if err != nil {
		return st, fmt.Errorf("inspect ClickHouse columns: %w", err)
	}
	for _, row := range cols.Data {
		typ := chString(row["type"])
		st.Columns = append(st.Columns, ColumnInfo{
			Ordinal:    int(chInt64(row["position"])),
			Name:       chString(row["name"]),
			Type:       typ,
			Nullable:   strings.HasPrefix(typ, "Nullable("),
			Default:    chString(row["default_expression"]),
			PrimaryKey: chInt64(row["is_in_primary_key"]) == 1,
		})
	}

	// Surface active partitions in Indexes list so users can inspect partition sizes & engines.
	if parts, err := s.queryJSON(ctx, `
		SELECT partition, count() AS parts_cnt, sum(rows) AS rows_sum, sum(bytes_on_disk) AS bytes_sum
		FROM system.parts
		WHERE database = {db:String} AND table = {tbl:String} AND active = 1
		GROUP BY partition
		ORDER BY partition DESC
		LIMIT 50
	`, params); err == nil {
		for _, row := range parts.Data {
			st.Indexes = append(st.Indexes, IndexInfo{
				Name:    "partition:" + chString(row["partition"]),
				Columns: []string{fmt.Sprintf("%d rows · %d parts", chInt64(row["rows_sum"]), chInt64(row["parts_cnt"]))},
				Method:  engineName,
				Size:    chInt64(row["bytes_sum"]),
			})
		}
	}

	return st, nil
}

func (s *clickhouseSession) FetchPage(ctx context.Context, req PageRequest) (PageResult, error) {
	if req.Schema == "" {
		req.Schema = s.currentDBName()
	}
	st, err := s.Structure(ctx, req.Schema, req.Table)
	if err != nil {
		return PageResult{}, err
	}
	query, args, err := BuildSelectQuery(EngineClickHouse, req, st.Columns, false)
	if err != nil {
		return PageResult{}, err
	}
	params := make(map[string]string, len(args))
	for i, arg := range args {
		params["p"+strconv.Itoa(i+1)] = fmt.Sprint(arg)
	}

	limit := req.Limit
	if limit <= 0 {
		limit = DefaultPageLimit
	}
	if limit > MaxPageLimit {
		limit = MaxPageLimit
	}

	start := time.Now()
	res, err := s.queryJSON(ctx, query, params)
	if err != nil {
		return PageResult{}, fmt.Errorf("fetch ClickHouse page: %w", err)
	}
	rows := chRowsToCells(res)
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	return PageResult{
		Columns:    st.Columns,
		Rows:       rows,
		Duration:   time.Since(start),
		SQL:        query,
		HasMore:    hasMore,
		RowKeyKind: RowKeyNone,
	}, nil
}

func (s *clickhouseSession) ApplyStaged(_ context.Context, _ StagedPlan) error {
	return fmt.Errorf("%w: ClickHouse OLAP tables do not support row-level edits", ErrReadOnly)
}

func (s *clickhouseSession) RunQuery(ctx context.Context, query string, explain bool) (QueryResult, error) {
	trimmed := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(query), ";"))
	if trimmed == "" {
		return QueryResult{}, fmt.Errorf("empty SQL query")
	}
	analysis := ClassifySQL(trimmed)
	if s.ReadOnly() && analysis.Class != SQLReadOnly {
		return QueryResult{}, ErrReadOnly
	}
	start := time.Now()

	if explain {
		body, err := s.execHTTP(ctx, "EXPLAIN "+trimmed, nil, "TabSeparatedRaw")
		if err != nil {
			return QueryResult{}, fmt.Errorf("ClickHouse EXPLAIN: %w", err)
		}
		return QueryResult{
			Duration:    time.Since(start),
			ExplainText: strings.TrimSpace(string(body)),
			Class:       analysis.Class,
		}, nil
	}

	if analysis.Class != SQLReadOnly {
		if _, err := s.execHTTP(ctx, trimmed, nil, "TabSeparated"); err != nil {
			return QueryResult{}, err
		}
		return QueryResult{
			Duration: time.Since(start),
			Class:    analysis.Class,
		}, nil
	}

	res, err := s.queryJSON(ctx, trimmed, nil)
	if err != nil {
		return QueryResult{}, err
	}
	cols := make([]string, len(res.Meta))
	for i, m := range res.Meta {
		cols[i] = m.Name
	}
	rows := chRowsToCells(res)
	truncated := false
	if len(rows) > MaxQueryResultRows {
		rows = rows[:MaxQueryResultRows]
		truncated = true
	}
	return QueryResult{
		Columns:   cols,
		Rows:      rows,
		Duration:  time.Since(start),
		Truncated: truncated,
		Class:     analysis.Class,
	}, nil
}

func chRowsToCells(res chJSONResponse) [][]CellValue {
	rows := make([][]CellValue, 0, len(res.Data))
	for _, rec := range res.Data {
		row := make([]CellValue, len(res.Meta))
		for i, m := range res.Meta {
			v, ok := rec[m.Name]
			if !ok || v == nil {
				row[i] = CellValue{Null: true}
				continue
			}
			text := chFormatAny(v)
			full := len(text)
			trunc := false
			if len(text) > MaxCellGridBytes {
				text = text[:MaxCellGridBytes]
				trunc = true
			}
			row[i] = CellValue{Text: text, FullBytes: full, Truncated: trunc}
		}
		rows = append(rows, row)
	}
	return rows
}

func chFormatAny(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprint(x)
		}
		return string(b)
	}
}

func chString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func chInt64(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case int64:
		return x
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	default:
		return 0
	}
}

func chFloat64(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		f, _ := strconv.ParseFloat(x, 64)
		return f
	default:
		return 0
	}
}
