package dbview

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/Blinks44/hearth/internal/store"
)

type mongoSession struct {
	mu       sync.RWMutex
	profile  store.DatabaseProfile
	creds    Credentials
	client   *mongo.Client
	tunnel   *SSHTunnel
	dbName   string
	timeout  time.Duration
	readOnly atomic.Bool
}

func openMongo(ctx context.Context, profile store.DatabaseProfile, creds Credentials) (MongoSession, error) {
	s := &mongoSession{
		profile: profile,
		creds:   creds,
		dbName:  profile.DBName,
		timeout: EffectiveTimeout(profile),
	}
	if s.dbName == "" {
		s.dbName = "admin"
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
		port = EngineMongo.DefaultPort()
	}

	u := url.URL{
		Scheme: "mongodb",
		Host:   net.JoinHostPort(host, strconv.Itoa(port)),
	}
	if profile.User != "" {
		if creds.Password != "" {
			u.User = url.UserPassword(profile.User, creds.Password)
		} else {
			u.User = url.User(profile.User)
		}
	}
	if s.dbName != "" {
		u.Path = "/" + s.dbName
	}

	opts := options.Client().
		ApplyURI(u.String()).
		SetAppName("Hearth").
		SetConnectTimeout(10 * time.Second).
		SetServerSelectionTimeout(10 * time.Second)

	if s.tunnel != nil {
		opts.SetDialer(s.tunnel)
	}
	if tlsCfg, err := BuildTLSConfig(TLSMode(profile.TLSMode), profile.TLSCAPath, host); err != nil {
		_ = s.Close()
		return nil, err
	} else if tlsCfg != nil {
		opts.SetTLSConfig(tlsCfg)
	}

	client, err := mongo.Connect(opts)
	if err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("connect MongoDB: %w", err)
	}
	s.client = client

	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := client.Ping(pctx, nil); err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("ping MongoDB: %w", err)
	}
	return s, nil
}

func (s *mongoSession) Engine() Engine { return EngineMongo }
func (s *mongoSession) Profile() store.DatabaseProfile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p := s.profile
	p.DBName = s.dbName
	return p
}
func (s *mongoSession) ReadOnly() bool      { return s.readOnly.Load() }
func (s *mongoSession) SetReadOnly(ro bool) { s.readOnly.Store(ro) }

func (s *mongoSession) currentDBName() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.dbName
}

func (s *mongoSession) Close() error {
	s.mu.Lock()
	client := s.client
	s.client = nil
	tunnel := s.tunnel
	s.tunnel = nil
	s.mu.Unlock()

	var firstErr error
	if client != nil {
		dctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		err := client.Disconnect(dctx)
		cancel()
		if err != nil {
			firstErr = err
		}
	}
	if tunnel != nil {
		if err := tunnel.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (s *mongoSession) SwitchDatabase(_ context.Context, dbName string) error {
	dbName = strings.TrimSpace(dbName)
	if dbName == "" {
		return fmt.Errorf("empty MongoDB database name")
	}
	s.mu.Lock()
	s.dbName = dbName
	s.mu.Unlock()
	return nil
}

func (s *mongoSession) Ping(ctx context.Context) (time.Duration, error) {
	if s.client == nil {
		return 0, fmt.Errorf("MongoDB session closed")
	}
	start := time.Now()
	pctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	if err := s.client.Ping(pctx, nil); err != nil {
		return 0, err
	}
	return time.Since(start), nil
}

func (s *mongoSession) Overview(ctx context.Context) (ServerOverview, error) {
	if s.client == nil {
		return ServerOverview{}, fmt.Errorf("MongoDB session closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	ov := ServerOverview{
		Engine:          EngineMongo,
		CurrentDatabase: s.currentDBName(),
	}
	start := time.Now()
	var buildInfo bson.M
	if err := s.client.Database("admin").RunCommand(qctx, bson.D{{Key: "buildInfo", Value: 1}}).Decode(&buildInfo); err == nil {
		if v, ok := buildInfo["version"].(string); ok {
			ov.Version = v
		}
	} else if err := s.client.Ping(qctx, nil); err != nil {
		return ov, fmt.Errorf("MongoDB overview: %w", err)
	}
	ov.Latency = time.Since(start)

	var srvStatus bson.M
	if err := s.client.Database("admin").RunCommand(qctx, bson.D{{Key: "serverStatus", Value: 1}}).Decode(&srvStatus); err == nil {
		if up, ok := bsonInt64(srvStatus["uptime"]); ok {
			ov.UptimeSeconds = up
		}
		if conns, ok := srvStatus["connections"].(bson.M); ok {
			if cur, ok := bsonInt64(conns["current"]); ok {
				ov.ActiveConnections = int(cur)
			}
			if avail, ok := bsonInt64(conns["available"]); ok {
				ov.MaxConnections = ov.ActiveConnections + int(avail)
			}
		}
		if mem, ok := srvStatus["mem"].(bson.M); ok {
			if resMB, ok := bsonInt64(mem["resident"]); ok {
				ov.MemoryUsedBytes = resMB * 1024 * 1024
			}
		}
	}

	if list, err := s.client.ListDatabases(qctx, bson.D{}); err == nil {
		sysDBs := []string{"admin", "config", "local"}
		for _, db := range list.Databases {
			ov.Databases = append(ov.Databases, DatabaseInfo{
				Name:      db.Name,
				SizeBytes: db.SizeOnDisk,
				System:    slices.Contains(sysDBs, db.Name),
			})
		}
	}
	return ov, nil
}

func (s *mongoSession) Collections(ctx context.Context) ([]MongoCollectionInfo, error) {
	if s.client == nil {
		return nil, fmt.Errorf("MongoDB session closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	db := s.client.Database(s.currentDBName())
	specs, err := db.ListCollectionSpecifications(qctx, bson.D{})
	if err != nil {
		return nil, fmt.Errorf("list MongoDB collections: %w", err)
	}

	out := make([]MongoCollectionInfo, 0, len(specs))
	for _, sp := range specs {
		info := MongoCollectionInfo{
			Name:        sp.Name,
			Type:        sp.Type,
			DocEstimate: -1,
			SizeBytes:   -1,
			StorageSize: -1,
		}
		if sp.Type != "view" {
			// Catalog metadata estimate only (never full-scan CountDocuments).
			if cnt, cerr := db.Collection(sp.Name).EstimatedDocumentCount(qctx); cerr == nil {
				info.DocEstimate = cnt
			}
			var stats bson.M
			if serr := db.RunCommand(qctx, bson.D{{Key: "collStats", Value: sp.Name}}).Decode(&stats); serr == nil {
				if sz, ok := bsonInt64(stats["size"]); ok {
					info.SizeBytes = sz
				}
				if st, ok := bsonInt64(stats["storageSize"]); ok {
					info.StorageSize = st
				}
				if ni, ok := bsonInt64(stats["nindexes"]); ok {
					info.IndexCount = int(ni)
				}
			}
		}
		out = append(out, info)
	}
	slices.SortFunc(out, func(a, b MongoCollectionInfo) int {
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

func (s *mongoSession) Find(ctx context.Context, req MongoFindRequest) (MongoFindResult, error) {
	if s.client == nil {
		return MongoFindResult{}, fmt.Errorf("MongoDB session closed")
	}
	if strings.TrimSpace(req.Collection) == "" {
		return MongoFindResult{}, fmt.Errorf("collection name required")
	}
	filter, err := ParseMongoFilterJSON(req.FilterJSON)
	if err != nil {
		return MongoFindResult{}, fmt.Errorf("invalid filter JSON: %w", err)
	}
	sortDoc, err := ParseMongoFilterJSON(req.SortJSON)
	if err != nil {
		return MongoFindResult{}, fmt.Errorf("invalid sort JSON: %w", err)
	}
	projDoc, err := ParseMongoFilterJSON(req.ProjectionJSON)
	if err != nil {
		return MongoFindResult{}, fmt.Errorf("invalid projection JSON: %w", err)
	}

	limit := req.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > MaxPageLimit {
		limit = MaxPageLimit
	}
	skip := max(req.Skip, 0)

	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	db := s.client.Database(s.currentDBName())
	start := time.Now()

	if req.Explain {
		cmd := bson.D{
			{Key: "find", Value: req.Collection},
			{Key: "filter", Value: filter},
			{Key: "limit", Value: limit},
			{Key: "skip", Value: skip},
		}
		if len(sortDoc) > 0 {
			cmd = append(cmd, bson.E{Key: "sort", Value: sortDoc})
		}
		if len(projDoc) > 0 {
			cmd = append(cmd, bson.E{Key: "projection", Value: projDoc})
		}
		var raw bson.D
		err := db.RunCommand(qctx, bson.D{
			{Key: "explain", Value: cmd},
			{Key: "verbosity", Value: "queryPlanner"},
		}).Decode(&raw)
		if err != nil {
			return MongoFindResult{}, fmt.Errorf("MongoDB explain: %w", err)
		}
		ext, _ := bson.MarshalExtJSONIndent(raw, false, false, "", "  ")
		return MongoFindResult{
			Duration:    time.Since(start),
			ExplainJSON: string(ext),
		}, nil
	}

	findOpts := options.Find().SetLimit(int64(limit + 1)).SetSkip(int64(skip))
	if len(sortDoc) > 0 {
		findOpts.SetSort(sortDoc)
	}
	if len(projDoc) > 0 {
		findOpts.SetProjection(projDoc)
	}

	cur, err := db.Collection(req.Collection).Find(qctx, filter, findOpts)
	if err != nil {
		return MongoFindResult{}, fmt.Errorf("MongoDB find: %w", err)
	}
	defer func() { _ = cur.Close(qctx) }()

	return decodeMongoCursor(qctx, cur, limit, start)
}

func (s *mongoSession) Indexes(ctx context.Context, collection string) ([]MongoIndexInfo, error) {
	if s.client == nil {
		return nil, fmt.Errorf("MongoDB session closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	cur, err := s.client.Database(s.currentDBName()).Collection(collection).Indexes().List(qctx)
	if err != nil {
		return nil, fmt.Errorf("list MongoDB indexes: %w", err)
	}
	defer func() { _ = cur.Close(qctx) }()

	var out []MongoIndexInfo
	for cur.Next(qctx) {
		var raw bson.M
		if err := cur.Decode(&raw); err != nil {
			continue
		}
		info := MongoIndexInfo{
			Name: fmt.Sprint(raw["name"]),
		}
		if keyDoc, ok := raw["key"]; ok {
			if b, err := bson.MarshalExtJSON(keyDoc, false, false); err == nil {
				info.Keys = string(b)
			}
		}
		if u, ok := raw["unique"].(bool); ok {
			info.Unique = u
		}
		if sp, ok := raw["sparse"].(bool); ok {
			info.Sparse = sp
		}
		if ttl, ok := bsonInt64(raw["expireAfterSeconds"]); ok {
			info.TTLSecs = int32(ttl)
		}
		out = append(out, info)
	}
	return out, cur.Err()
}

func (s *mongoSession) Aggregate(ctx context.Context, collection, pipelineJSON string, explain bool) (MongoFindResult, error) {
	if s.client == nil {
		return MongoFindResult{}, fmt.Errorf("MongoDB session closed")
	}
	pipeline, err := ParseReadOnlyMongoPipeline(pipelineJSON)
	if err != nil {
		return MongoFindResult{}, err
	}

	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	db := s.client.Database(s.currentDBName())
	start := time.Now()

	if explain {
		var raw bson.D
		err := db.RunCommand(qctx, bson.D{
			{Key: "explain", Value: bson.D{
				{Key: "aggregate", Value: collection},
				{Key: "pipeline", Value: pipeline},
				{Key: "cursor", Value: bson.D{}},
			}},
			{Key: "verbosity", Value: "queryPlanner"},
		}).Decode(&raw)
		if err != nil {
			return MongoFindResult{}, fmt.Errorf("MongoDB aggregate explain: %w", err)
		}
		ext, _ := bson.MarshalExtJSONIndent(raw, false, false, "", "  ")
		return MongoFindResult{
			Duration:    time.Since(start),
			ExplainJSON: string(ext),
		}, nil
	}

	cur, err := db.Collection(collection).Aggregate(qctx, pipeline)
	if err != nil {
		return MongoFindResult{}, fmt.Errorf("MongoDB aggregate: %w", err)
	}
	defer func() { _ = cur.Close(qctx) }()
	return decodeMongoCursor(qctx, cur, MaxQueryResultRows, start)
}

func (s *mongoSession) InsertDocument(ctx context.Context, collection, docJSON string) (string, error) {
	if s.ReadOnly() {
		return "", ErrReadOnly
	}
	if s.client == nil {
		return "", fmt.Errorf("MongoDB session closed")
	}
	var doc bson.D
	if err := bson.UnmarshalExtJSON([]byte(strings.TrimSpace(docJSON)), false, &doc); err != nil {
		return "", fmt.Errorf("invalid document JSON: %w", err)
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	res, err := s.client.Database(s.currentDBName()).Collection(collection).InsertOne(qctx, doc)
	if err != nil {
		return "", fmt.Errorf("insert MongoDB document: %w", err)
	}
	return formatBSONValue(res.InsertedID), nil
}

func (s *mongoSession) ReplaceDocument(ctx context.Context, collection, idJSON, docJSON string) error {
	if s.ReadOnly() {
		return ErrReadOnly
	}
	if s.client == nil {
		return fmt.Errorf("MongoDB session closed")
	}
	idVal, err := parseMongoIDFilter(idJSON)
	if err != nil {
		return err
	}
	var doc bson.D
	if err := bson.UnmarshalExtJSON([]byte(strings.TrimSpace(docJSON)), false, &doc); err != nil {
		return fmt.Errorf("invalid document JSON: %w", err)
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	res, err := s.client.Database(s.currentDBName()).Collection(collection).ReplaceOne(qctx, idVal, doc)
	if err != nil {
		return fmt.Errorf("replace MongoDB document: %w", err)
	}
	if res.MatchedCount == 0 {
		return fmt.Errorf("document not found")
	}
	return nil
}

func (s *mongoSession) DeleteDocument(ctx context.Context, collection, idJSON string) error {
	if s.ReadOnly() {
		return ErrReadOnly
	}
	if s.client == nil {
		return fmt.Errorf("MongoDB session closed")
	}
	idVal, err := parseMongoIDFilter(idJSON)
	if err != nil {
		return err
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	res, err := s.client.Database(s.currentDBName()).Collection(collection).DeleteOne(qctx, idVal)
	if err != nil {
		return fmt.Errorf("delete MongoDB document: %w", err)
	}
	if res.DeletedCount == 0 {
		return fmt.Errorf("document not found")
	}
	return nil
}

// ParseMongoFilterJSON parses an optional Extended JSON filter/sort/projection object.
func ParseMongoFilterJSON(raw string) (bson.D, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return bson.D{}, nil
	}
	var doc bson.D
	if err := bson.UnmarshalExtJSON([]byte(trimmed), false, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// ParseReadOnlyMongoPipeline parses a MongoDB aggregation pipeline array and
// rejects mutating stages ($out, $merge) so aggregate stays strictly read-only.
func ParseReadOnlyMongoPipeline(raw string) ([]bson.D, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("empty aggregation pipeline")
	}
	var stages []bson.D
	// Wrap in an object because bson.UnmarshalExtJSON expects a top-level document.
	wrapped := `{"p":` + trimmed + `}`
	var holder struct {
		P []bson.D `bson:"p"`
	}
	if err := bson.UnmarshalExtJSON([]byte(wrapped), false, &holder); err != nil {
		return nil, fmt.Errorf("invalid aggregation pipeline JSON: %w", err)
	}
	stages = holder.P
	for _, stage := range stages {
		for _, elem := range stage {
			k := strings.ToLower(strings.TrimSpace(elem.Key))
			if k == "$out" || k == "$merge" {
				return nil, fmt.Errorf("%w: aggregation stage %q is not allowed in read-only mode", ErrReadOnly, elem.Key)
			}
		}
	}
	return stages, nil
}

func parseMongoIDFilter(idJSON string) (bson.D, error) {
	trimmed := strings.TrimSpace(idJSON)
	if trimmed == "" {
		return nil, fmt.Errorf("missing document _id")
	}
	var filter bson.D
	if err := bson.UnmarshalExtJSON([]byte(`{"_id":`+trimmed+`}`), false, &filter); err != nil {
		return nil, fmt.Errorf("invalid _id JSON: %w", err)
	}
	return filter, nil
}

func decodeMongoCursor(ctx context.Context, cur *mongo.Cursor, limit int, start time.Time) (MongoFindResult, error) {
	var docs []MongoDocument
	colSeen := map[string]bool{}
	var cols []string
	addCol := func(name string) {
		if !colSeen[name] {
			colSeen[name] = true
			cols = append(cols, name)
		}
	}

	hasMore := false
	for cur.Next(ctx) {
		if len(docs) >= limit {
			hasMore = true
			break
		}
		var raw bson.D
		if err := cur.Decode(&raw); err != nil {
			return MongoFindResult{}, err
		}
		extBytes, err := bson.MarshalExtJSONIndent(raw, false, false, "", "  ")
		if err != nil {
			return MongoFindResult{}, err
		}
		doc := MongoDocument{
			JSON:   string(extBytes),
			Fields: make(map[string]string, len(raw)),
		}
		for _, elem := range raw {
			addCol(elem.Key)
			valStr := formatBSONValue(elem.Value)
			if len(valStr) > MaxCellGridBytes {
				valStr = valStr[:MaxCellGridBytes] + "…"
			}
			doc.Fields[elem.Key] = valStr
			if elem.Key == "_id" {
				doc.ID = valStr
				if idWrap, err := bson.MarshalExtJSON(bson.D{{Key: "_id", Value: elem.Value}}, true, false); err == nil {
					// Extract the value portion of {"_id":<val>} for exact round-trip.
					var obj map[string]json.RawMessage
					if json.Unmarshal(idWrap, &obj) == nil {
						doc.IDJSON = string(obj["_id"])
					}
				}
			}
		}
		docs = append(docs, doc)
	}
	if err := cur.Err(); err != nil {
		return MongoFindResult{}, err
	}
	// Ensure _id is always the first column when present.
	if idx := slices.Index(cols, "_id"); idx > 0 {
		copy(cols[1:idx+1], cols[0:idx])
		cols[0] = "_id"
	}
	return MongoFindResult{
		Columns:   cols,
		Documents: docs,
		Duration:  time.Since(start),
		HasMore:   hasMore,
	}, nil
}

func formatBSONValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bson.ObjectID:
		return x.Hex()
	case bson.DateTime:
		return x.Time().UTC().Format(time.RFC3339)
	case bson.Decimal128:
		return x.String()
	case bson.Binary:
		if x.Subtype == 4 && len(x.Data) == 16 {
			return fmt.Sprintf("%x-%x-%x-%x-%x", x.Data[0:4], x.Data[4:6], x.Data[6:8], x.Data[8:10], x.Data[10:16])
		}
		return fmt.Sprintf("BinData(%d, %d bytes)", x.Subtype, len(x.Data))
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		if b, err := bson.MarshalExtJSON(bson.D{{Key: "v", Value: x}}, false, false); err == nil {
			var obj map[string]json.RawMessage
			if json.Unmarshal(b, &obj) == nil {
				return string(obj["v"])
			}
		}
		return fmt.Sprint(x)
	}
}

func bsonInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case int32:
		return int64(x), true
	case int64:
		return x, true
	case float64:
		return int64(x), true
	case int:
		return int64(x), true
	default:
		return 0, false
	}
}
