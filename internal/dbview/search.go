package dbview

import (
	"bytes"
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

type searchSession struct {
	mu       sync.RWMutex
	engine   Engine
	profile  store.DatabaseProfile
	creds    Credentials
	client   *http.Client
	tunnel   *SSHTunnel
	baseURL  string
	timeout  time.Duration
	readOnly atomic.Bool
}

func openSearch(ctx context.Context, engine Engine, profile store.DatabaseProfile, creds Credentials) (SearchSession, error) {
	s := &searchSession{
		engine:  engine,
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

	host := profile.Host
	if host == "" {
		host = "127.0.0.1"
	}
	port := profile.Port
	if port <= 0 {
		port = engine.DefaultPort()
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
		return nil, fmt.Errorf("connect %s: %w", engine.DisplayName(), err)
	}
	return s, nil
}

func (s *searchSession) Engine() Engine                 { return s.engine }
func (s *searchSession) Profile() store.DatabaseProfile { return s.profile }
func (s *searchSession) ReadOnly() bool                 { return s.readOnly.Load() }
func (s *searchSession) SetReadOnly(ro bool)            { s.readOnly.Store(ro) }

func (s *searchSession) Close() error {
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

func (s *searchSession) doJSON(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(qctx, method, s.baseURL+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if s.engine == EngineMeilisearch {
		if s.creds.Password != "" {
			req.Header.Set("Authorization", "Bearer "+s.creds.Password)
		}
	} else if s.profile.User != "" {
		req.SetBasicAuth(s.profile.User, s.creds.Password)
	} else if s.creds.Password != "" {
		req.Header.Set("Authorization", "ApiKey "+s.creds.Password)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		msg := strings.TrimSpace(string(data))
		if len(msg) > 512 {
			msg = msg[:512] + "…"
		}
		return nil, fmt.Errorf("%s HTTP %d: %s", s.engine.DisplayName(), resp.StatusCode, msg)
	}
	return data, nil
}

func (s *searchSession) Ping(ctx context.Context) (time.Duration, error) {
	start := time.Now()
	path := "/"
	if s.engine == EngineMeilisearch {
		path = "/health"
	}
	if _, err := s.doJSON(ctx, http.MethodGet, path, nil); err != nil {
		return 0, err
	}
	return time.Since(start), nil
}

func (s *searchSession) Overview(ctx context.Context) (ServerOverview, error) {
	ov := ServerOverview{
		Engine: s.engine,
	}
	start := time.Now()
	if s.engine == EngineMeilisearch {
		body, err := s.doJSON(ctx, http.MethodGet, "/version", nil)
		if err != nil {
			return ov, err
		}
		ov.Latency = time.Since(start)
		var v struct {
			PkgVersion string `json:"pkgVersion"`
		}
		if json.Unmarshal(body, &v) == nil {
			ov.Version = v.PkgVersion
		}
		if statsBody, err := s.doJSON(ctx, http.MethodGet, "/stats", nil); err == nil {
			var st struct {
				DatabaseSize int64 `json:"databaseSize"`
				Indexes      map[string]struct {
					NumberOfDocuments int64 `json:"numberOfDocuments"`
				} `json:"indexes"`
			}
			if json.Unmarshal(statsBody, &st) == nil {
				ov.MemoryUsedBytes = st.DatabaseSize
				for name, idx := range st.Indexes {
					ov.TotalKeys += idx.NumberOfDocuments
					ov.Databases = append(ov.Databases, DatabaseInfo{
						Name:       name,
						TableCount: int(idx.NumberOfDocuments),
					})
				}
			}
		}
		return ov, nil
	}

	body, err := s.doJSON(ctx, http.MethodGet, "/", nil)
	if err != nil {
		return ov, err
	}
	ov.Latency = time.Since(start)
	var root struct {
		ClusterName string `json:"cluster_name"`
		Version     struct {
			Number string `json:"number"`
		} `json:"version"`
	}
	if json.Unmarshal(body, &root) == nil {
		ov.CurrentDatabase = root.ClusterName
		ov.Version = root.Version.Number
	}

	if indices, err := s.Indices(ctx); err == nil {
		for _, idx := range indices {
			if idx.DocCount > 0 {
				ov.TotalKeys += idx.DocCount
			}
			ov.Databases = append(ov.Databases, DatabaseInfo{
				Name:      idx.Name,
				SizeBytes: idx.SizeBytes,
				System:    strings.HasPrefix(idx.Name, "."),
			})
		}
	}
	return ov, nil
}

func (s *searchSession) Indices(ctx context.Context) ([]SearchIndexInfo, error) {
	if s.engine == EngineMeilisearch {
		body, err := s.doJSON(ctx, http.MethodGet, "/indexes?limit=200", nil)
		if err != nil {
			return nil, fmt.Errorf("list Meilisearch indexes: %w", err)
		}
		var resp struct {
			Results []struct {
				UID        string `json:"uid"`
				PrimaryKey string `json:"primaryKey"`
			} `json:"results"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			return nil, err
		}
		docCounts := map[string]int64{}
		if statsBody, err := s.doJSON(ctx, http.MethodGet, "/stats", nil); err == nil {
			var st struct {
				Indexes map[string]struct {
					NumberOfDocuments int64 `json:"numberOfDocuments"`
				} `json:"indexes"`
			}
			if json.Unmarshal(statsBody, &st) == nil {
				for k, v := range st.Indexes {
					docCounts[k] = v.NumberOfDocuments
				}
			}
		}
		out := make([]SearchIndexInfo, 0, len(resp.Results))
		for _, r := range resp.Results {
			cnt, ok := docCounts[r.UID]
			if !ok {
				cnt = -1
			}
			out = append(out, SearchIndexInfo{
				Name:      r.UID,
				Status:    "open",
				DocCount:  cnt,
				SizeBytes: -1,
			})
		}
		slices.SortFunc(out, func(a, b SearchIndexInfo) int { return strings.Compare(a.Name, b.Name) })
		return out, nil
	}

	body, err := s.doJSON(ctx, http.MethodGet, "/_cat/indices?format=json&bytes=b&h=index,health,status,docs.count,store.size,pri,rep", nil)
	if err != nil {
		return nil, fmt.Errorf("list %s indices: %w", s.engine.DisplayName(), err)
	}
	var rows []struct {
		Index     string `json:"index"`
		Health    string `json:"health"`
		Status    string `json:"status"`
		DocsCount string `json:"docs.count"`
		StoreSize string `json:"store.size"`
		Pri       string `json:"pri"`
		Rep       string `json:"rep"`
	}
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, fmt.Errorf("decode indices: %w", err)
	}
	out := make([]SearchIndexInfo, 0, len(rows))
	for _, r := range rows {
		docs, err := strconv.ParseInt(strings.TrimSpace(r.DocsCount), 10, 64)
		if err != nil {
			docs = -1
		}
		sz, err := strconv.ParseInt(strings.TrimSpace(r.StoreSize), 10, 64)
		if err != nil {
			sz = -1
		}
		pri, _ := strconv.Atoi(strings.TrimSpace(r.Pri))
		rep, _ := strconv.Atoi(strings.TrimSpace(r.Rep))
		out = append(out, SearchIndexInfo{
			Name:          r.Index,
			Health:        r.Health,
			Status:        r.Status,
			DocCount:      docs,
			SizeBytes:     sz,
			PrimaryShards: pri,
			Replicas:      rep,
		})
	}
	slices.SortFunc(out, func(a, b SearchIndexInfo) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (s *searchSession) Mapping(ctx context.Context, index string) (string, error) {
	if strings.TrimSpace(index) == "" {
		return "", fmt.Errorf("index name required")
	}
	esc := url.PathEscape(index)
	path := "/" + esc + "/_mapping"
	if s.engine == EngineMeilisearch {
		path = "/indexes/" + esc + "/settings"
	}
	body, err := s.doJSON(ctx, http.MethodGet, path, nil)
	if err != nil {
		return "", err
	}
	return prettyJSONBytes(body), nil
}

func (s *searchSession) Search(ctx context.Context, req SearchQueryRequest) (SearchQueryResult, error) {
	if strings.TrimSpace(req.Index) == "" {
		return SearchQueryResult{}, fmt.Errorf("index name required")
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > MaxPageLimit {
		limit = MaxPageLimit
	}
	offset := max(req.Offset, 0)
	esc := url.PathEscape(req.Index)
	start := time.Now()

	if s.engine == EngineMeilisearch {
		payload, err := BuildMeilisearchBody(req.QueryText, req.BodyJSON, limit, offset)
		if err != nil {
			return SearchQueryResult{}, err
		}
		body, err := s.doJSON(ctx, http.MethodPost, "/indexes/"+esc+"/search", payload)
		if err != nil {
			return SearchQueryResult{}, err
		}
		var resp struct {
			Hits               []map[string]any `json:"hits"`
			EstimatedTotalHits int64            `json:"estimatedTotalHits"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			return SearchQueryResult{}, err
		}
		return buildSearchResultFromObjects(req.Index, resp.Hits, resp.EstimatedTotalHits, offset, limit, start), nil
	}

	payload, err := BuildElasticSearchBody(req.QueryText, req.BodyJSON, limit, offset)
	if err != nil {
		return SearchQueryResult{}, err
	}
	body, err := s.doJSON(ctx, http.MethodPost, "/"+esc+"/_search", payload)
	if err != nil {
		return SearchQueryResult{}, err
	}
	var resp struct {
		Hits struct {
			Total json.RawMessage `json:"total"`
			Hits  []struct {
				ID     string          `json:"_id"`
				Index  string          `json:"_index"`
				Score  float64         `json:"_score"`
				Source json.RawMessage `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return SearchQueryResult{}, fmt.Errorf("decode search response: %w", err)
	}

	total := parseElasticTotal(resp.Hits.Total)
	colSeen := map[string]bool{}
	var cols []string
	addCol := func(k string) {
		if !colSeen[k] {
			colSeen[k] = true
			cols = append(cols, k)
		}
	}
	addCol("_id")

	hits := make([]SearchHit, 0, len(resp.Hits.Hits))
	for _, h := range resp.Hits.Hits {
		fields := map[string]string{"_id": h.ID}
		var obj map[string]any
		if json.Unmarshal(h.Source, &obj) == nil {
			for k, v := range obj {
				addCol(k)
				fields[k] = chFormatAny(v)
			}
		}
		hits = append(hits, SearchHit{
			ID:         h.ID,
			Index:      h.Index,
			Score:      h.Score,
			SourceJSON: prettyJSONBytes(h.Source),
			Fields:     fields,
		})
	}
	return SearchQueryResult{
		Total:    total,
		Columns:  cols,
		Hits:     hits,
		Duration: time.Since(start),
		HasMore:  int64(offset+len(hits)) < total,
	}, nil
}

func (s *searchSession) UpsertDocument(ctx context.Context, index, id, docJSON string) (string, error) {
	if s.ReadOnly() {
		return "", ErrReadOnly
	}
	trimmed := strings.TrimSpace(docJSON)
	if !json.Valid([]byte(trimmed)) {
		return "", fmt.Errorf("invalid document JSON")
	}
	escIdx := url.PathEscape(index)

	if s.engine == EngineMeilisearch {
		body := []byte("[" + trimmed + "]")
		if _, err := s.doJSON(ctx, http.MethodPost, "/indexes/"+escIdx+"/documents", body); err != nil {
			return "", err
		}
		return id, nil
	}

	if strings.TrimSpace(id) != "" {
		escID := url.PathEscape(id)
		if _, err := s.doJSON(ctx, http.MethodPut, "/"+escIdx+"/_doc/"+escID+"?refresh=wait_for", []byte(trimmed)); err != nil {
			return "", err
		}
		return id, nil
	}
	respBody, err := s.doJSON(ctx, http.MethodPost, "/"+escIdx+"/_doc?refresh=wait_for", []byte(trimmed))
	if err != nil {
		return "", err
	}
	var out struct {
		ID string `json:"_id"`
	}
	_ = json.Unmarshal(respBody, &out)
	return out.ID, nil
}

func (s *searchSession) DeleteDocument(ctx context.Context, index, id string) error {
	if s.ReadOnly() {
		return ErrReadOnly
	}
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("document ID required")
	}
	escIdx := url.PathEscape(index)
	escID := url.PathEscape(id)
	if s.engine == EngineMeilisearch {
		_, err := s.doJSON(ctx, http.MethodDelete, "/indexes/"+escIdx+"/documents/"+escID, nil)
		return err
	}
	_, err := s.doJSON(ctx, http.MethodDelete, "/"+escIdx+"/_doc/"+escID+"?refresh=wait_for", nil)
	return err
}

// BuildElasticSearchBody constructs an Elasticsearch/OpenSearch _search JSON payload.
func BuildElasticSearchBody(queryText, bodyJSON string, limit, offset int) ([]byte, error) {
	if trimmed := strings.TrimSpace(bodyJSON); trimmed != "" {
		var obj map[string]any
		if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
			return nil, fmt.Errorf("invalid search DSL JSON: %w", err)
		}
		if _, ok := obj["size"]; !ok {
			obj["size"] = limit
		}
		if _, ok := obj["from"]; !ok {
			obj["from"] = offset
		}
		return json.Marshal(obj)
	}
	payload := map[string]any{
		"from": offset,
		"size": limit,
	}
	if q := strings.TrimSpace(queryText); q != "" {
		payload["query"] = map[string]any{
			"query_string": map[string]any{
				"query": q,
			},
		}
	} else {
		payload["query"] = map[string]any{"match_all": map[string]any{}}
	}
	return json.Marshal(payload)
}

// BuildMeilisearchBody constructs a Meilisearch /search JSON payload.
func BuildMeilisearchBody(queryText, bodyJSON string, limit, offset int) ([]byte, error) {
	if trimmed := strings.TrimSpace(bodyJSON); trimmed != "" {
		var obj map[string]any
		if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
			return nil, fmt.Errorf("invalid Meilisearch query JSON: %w", err)
		}
		if _, ok := obj["limit"]; !ok {
			obj["limit"] = limit
		}
		if _, ok := obj["offset"]; !ok {
			obj["offset"] = offset
		}
		return json.Marshal(obj)
	}
	return json.Marshal(map[string]any{
		"q":      strings.TrimSpace(queryText),
		"limit":  limit,
		"offset": offset,
	})
}

func buildSearchResultFromObjects(index string, objs []map[string]any, total int64, offset, limit int, start time.Time) SearchQueryResult {
	colSeen := map[string]bool{}
	var cols []string
	addCol := func(k string) {
		if !colSeen[k] {
			colSeen[k] = true
			cols = append(cols, k)
		}
	}
	hits := make([]SearchHit, 0, len(objs))
	for _, obj := range objs {
		id := ""
		for _, candidate := range []string{"id", "_id", "uid"} {
			if v, ok := obj[candidate]; ok && v != nil {
				id = chFormatAny(v)
				break
			}
		}
		fields := make(map[string]string, len(obj))
		for k, v := range obj {
			addCol(k)
			fields[k] = chFormatAny(v)
		}
		b, _ := json.MarshalIndent(obj, "", "  ")
		hits = append(hits, SearchHit{
			ID:         id,
			Index:      index,
			SourceJSON: string(b),
			Fields:     fields,
		})
	}
	_ = limit
	return SearchQueryResult{
		Total:    total,
		Columns:  cols,
		Hits:     hits,
		Duration: time.Since(start),
		HasMore:  int64(offset+len(hits)) < total,
	}
}

func parseElasticTotal(raw json.RawMessage) int64 {
	var n int64
	if json.Unmarshal(raw, &n) == nil {
		return n
	}
	var obj struct {
		Value int64 `json:"value"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		return obj.Value
	}
	return 0
}

func prettyJSONBytes(raw []byte) string {
	var buf bytes.Buffer
	if json.Indent(&buf, raw, "", "  ") == nil {
		return buf.String()
	}
	return string(raw)
}
