package dbview

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Blinks44/hearth/internal/store"
)

type redisSession struct {
	mu       sync.RWMutex
	profile  store.DatabaseProfile
	creds    Credentials
	client   *redis.Client
	tunnel   *SSHTunnel
	timeout  time.Duration
	readOnly atomic.Bool
}

func openRedis(ctx context.Context, profile store.DatabaseProfile, creds Credentials) (RedisSession, error) {
	s := &redisSession{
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

	client, err := s.connectClient(ctx, profile.RedisDB)
	if err != nil {
		if s.tunnel != nil {
			_ = s.tunnel.Close()
		}
		return nil, err
	}
	s.client = client
	return s, nil
}

func (s *redisSession) connectClient(ctx context.Context, dbIndex int) (*redis.Client, error) {
	host := s.profile.Host
	if host == "" {
		host = "127.0.0.1"
	}
	port := s.profile.Port
	if port <= 0 {
		port = EngineRedis.DefaultPort()
	}
	tlsCfg, err := BuildTLSConfig(TLSMode(s.profile.TLSMode), s.profile.TLSCAPath, host)
	if err != nil {
		return nil, err
	}
	opts := &redis.Options{
		Addr:            net.JoinHostPort(host, strconv.Itoa(port)),
		Username:        s.profile.User,
		Password:        s.creds.Password,
		DB:              dbIndex,
		DialTimeout:     10 * time.Second,
		ReadTimeout:     s.timeout,
		WriteTimeout:    s.timeout,
		TLSConfig:       tlsCfg,
		PoolSize:        3,
		ConnMaxIdleTime: 60 * time.Second,
	}
	if s.tunnel != nil {
		tunnel := s.tunnel
		opts.Dialer = func(dctx context.Context, network, addr string) (net.Conn, error) {
			return tunnel.DialContext(dctx, network, addr)
		}
	}

	c := redis.NewClient(opts)
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := c.Ping(pingCtx).Err(); err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("ping Redis (%s): %w", opts.Addr, err)
	}
	return c, nil
}

func (s *redisSession) currentClient() *redis.Client {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.client
}

func (s *redisSession) Engine() Engine { return EngineRedis }
func (s *redisSession) Profile() store.DatabaseProfile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.profile
}
func (s *redisSession) ReadOnly() bool      { return s.readOnly.Load() }
func (s *redisSession) SetReadOnly(ro bool) { s.readOnly.Store(ro) }

func (s *redisSession) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var err error
	if s.client != nil {
		err = s.client.Close()
		s.client = nil
	}
	if s.tunnel != nil {
		if terr := s.tunnel.Close(); terr != nil && err == nil {
			err = terr
		}
		s.tunnel = nil
	}
	return err
}

func (s *redisSession) SelectDB(ctx context.Context, dbIndex int) error {
	if dbIndex < 0 {
		dbIndex = 0
	}
	newClient, err := s.connectClient(ctx, dbIndex)
	if err != nil {
		return err
	}
	s.mu.Lock()
	old := s.client
	s.client = newClient
	s.profile.RedisDB = dbIndex
	s.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	return nil
}

func (s *redisSession) Ping(ctx context.Context) (time.Duration, error) {
	c := s.currentClient()
	if c == nil {
		return 0, fmt.Errorf("session is closed")
	}
	start := time.Now()
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	if err := c.Ping(qctx).Err(); err != nil {
		return 0, err
	}
	return time.Since(start), nil
}

func (s *redisSession) Overview(ctx context.Context) (ServerOverview, error) {
	c := s.currentClient()
	if c == nil {
		return ServerOverview{}, fmt.Errorf("session is closed")
	}
	start := time.Now()
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	infoText, err := c.Info(qctx, "server", "memory", "clients", "keyspace").Result()
	if err != nil {
		return ServerOverview{}, fmt.Errorf("redis INFO: %w", err)
	}
	ov := ServerOverview{
		Engine:          EngineRedis,
		Latency:         time.Since(start),
		CurrentDatabase: fmt.Sprintf("db%d", s.Profile().RedisDB),
	}
	ov.TotalKeys, _ = c.DBSize(qctx).Result()

	infoMap := parseRedisInfo(infoText)
	ov.Version = infoMap["redis_version"]
	if v := infoMap["valkey_version"]; v != "" {
		ov.Version = "Valkey " + v
	}
	ov.ActiveConnections, _ = strconv.Atoi(infoMap["connected_clients"])
	ov.MaxConnections, _ = strconv.Atoi(infoMap["maxclients"])
	ov.MemoryUsedBytes, _ = strconv.ParseInt(infoMap["used_memory"], 10, 64)
	ov.UptimeSeconds, _ = strconv.ParseInt(infoMap["uptime_in_seconds"], 10, 64)

	// Logical databases from keyspace section (plus current DB if empty).
	seenCurrent := false
	for k, v := range infoMap {
		if !strings.HasPrefix(k, "db") {
			continue
		}
		keysCount := 0
		for part := range strings.SplitSeq(v, ",") {
			if rest, ok := strings.CutPrefix(part, "keys="); ok {
				keysCount, _ = strconv.Atoi(rest)
			}
		}
		if k == ov.CurrentDatabase {
			seenCurrent = true
		}
		ov.Databases = append(ov.Databases, DatabaseInfo{
			Name:       k,
			TableCount: keysCount,
		})
	}
	if !seenCurrent {
		ov.Databases = append(ov.Databases, DatabaseInfo{Name: ov.CurrentDatabase, TableCount: int(ov.TotalKeys)})
	}
	slices.SortFunc(ov.Databases, func(a, b DatabaseInfo) int { return strings.Compare(a.Name, b.Name) })

	if clientList, err := c.ClientList(qctx).Result(); err == nil {
		for line := range strings.SplitSeq(strings.TrimSpace(clientList), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			fields := map[string]string{}
			for tok := range strings.FieldsSeq(line) {
				if k, v, ok := strings.Cut(tok, "="); ok {
					fields[k] = v
				}
			}
			ov.Connections = append(ov.Connections, ActiveConnection{
				PID:      fields["id"],
				Database: "db" + fields["db"],
				AppName:  fields["name"],
				User:     fields["user"],
				State:    fields["flags"],
				Duration: fields["idle"] + " s",
				Query:    fields["cmd"],
			})
			if len(ov.Connections) >= 30 {
				break
			}
		}
	}
	return ov, nil
}

func parseRedisInfo(text string) map[string]string {
	out := map[string]string{}
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, ":"); ok {
			out[k] = v
		}
	}
	return out
}

// ScanKeys enumerates keys strictly via cursor-based SCAN (never KEYS *).
func (s *redisSession) ScanKeys(ctx context.Context, pattern string, cursor uint64, count int64, typeFilter string) (RedisScanResult, error) {
	c := s.currentClient()
	if c == nil {
		return RedisScanResult{}, fmt.Errorf("session is closed")
	}
	if strings.TrimSpace(pattern) == "" {
		pattern = "*"
	}
	if count <= 0 || count > 500 {
		count = 100
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	var rawKeys []string
	next := cursor
	// Run up to 5 bounded SCAN iterations if a sparse pattern returns empty pages.
	for i := 0; i < 5 && len(rawKeys) < int(count); i++ {
		var batch []string
		var err error
		if typeFilter != "" && !strings.EqualFold(typeFilter, "all") {
			batch, next, err = c.ScanType(qctx, next, pattern, count, strings.ToLower(typeFilter)).Result()
		} else {
			batch, next, err = c.Scan(qctx, next, pattern, count).Result()
		}
		if err != nil {
			return RedisScanResult{}, fmt.Errorf("redis SCAN: %w", err)
		}
		rawKeys = append(rawKeys, batch...)
		if next == 0 {
			break
		}
	}

	if len(rawKeys) == 0 {
		return RedisScanResult{Cursor: next, Done: next == 0}, nil
	}

	// Pipeline TYPE and PTTL for the returned keys.
	pipe := c.Pipeline()
	typeCmds := make([]*redis.StatusCmd, len(rawKeys))
	ttlCmds := make([]*redis.DurationCmd, len(rawKeys))
	for i, key := range rawKeys {
		typeCmds[i] = pipe.Type(qctx, key)
		ttlCmds[i] = pipe.PTTL(qctx, key)
	}
	_, _ = pipe.Exec(qctx)

	keys := make([]RedisKey, 0, len(rawKeys))
	for i, key := range rawKeys {
		typ, _ := typeCmds[i].Result()
		ttl, _ := ttlCmds[i].Result()
		keys = append(keys, RedisKey{
			Key:       key,
			Type:      typ,
			TTL:       ttl,
			HasTTL:    ttl > 0,
			SizeBytes: -1,
		})
	}
	return RedisScanResult{
		Cursor: next,
		Keys:   keys,
		Done:   next == 0,
	}, nil
}

func (s *redisSession) InspectKey(ctx context.Context, key string) (RedisValue, error) {
	c := s.currentClient()
	if c == nil {
		return RedisValue{}, fmt.Errorf("session is closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	typ, err := c.Type(qctx, key).Result()
	if err != nil {
		return RedisValue{}, err
	}
	ttl, _ := c.PTTL(qctx, key).Result()
	memUsage, memErr := c.MemoryUsage(qctx, key).Result()
	if memErr != nil {
		memUsage = -1
	}

	val := RedisValue{
		Key:       key,
		Type:      typ,
		TTL:       ttl,
		HasTTL:    ttl > 0,
		SizeBytes: memUsage,
	}

	switch typ {
	case "string":
		str, err := c.Get(qctx, key).Result()
		if err != nil {
			return val, err
		}
		if len(str) > MaxCellFullBytes {
			str = str[:MaxCellFullBytes]
		}
		val.StringVal = str
		val.RawJSON = prettyIfJSON(str)
	case "hash":
		all, err := c.HGetAll(qctx, key).Result()
		if err != nil {
			return val, err
		}
		keys := make([]string, 0, len(all))
		for k := range all {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			val.HashVal = append(val.HashVal, RedisHashField{Field: k, Value: all[k]})
		}
		if b, merr := json.MarshalIndent(all, "", "  "); merr == nil {
			val.RawJSON = string(b)
		}
	case "list":
		items, err := c.LRange(qctx, key, 0, 199).Result()
		if err != nil {
			return val, err
		}
		val.ListVal = items
		if b, merr := json.MarshalIndent(items, "", "  "); merr == nil {
			val.RawJSON = string(b)
		}
	case "set":
		items, _, err := c.SScan(qctx, key, 0, "*", 200).Result()
		if err != nil {
			return val, err
		}
		slices.Sort(items)
		val.SetVal = items
		if b, merr := json.MarshalIndent(items, "", "  "); merr == nil {
			val.RawJSON = string(b)
		}
	case "zset":
		items, err := c.ZRangeWithScores(qctx, key, 0, 199).Result()
		if err != nil {
			return val, err
		}
		for _, z := range items {
			val.ZSetVal = append(val.ZSetVal, RedisZMember{Member: fmt.Sprint(z.Member), Score: z.Score})
		}
		if b, merr := json.MarshalIndent(val.ZSetVal, "", "  "); merr == nil {
			val.RawJSON = string(b)
		}
	}
	return val, nil
}

func prettyIfJSON(s string) string {
	trimmed := strings.TrimSpace(s)
	if !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
		return ""
	}
	var v any
	if json.Unmarshal([]byte(trimmed), &v) != nil {
		return ""
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return ""
	}
	return string(b)
}

func (s *redisSession) SetString(ctx context.Context, key, val string, ttl time.Duration) error {
	if s.ReadOnly() {
		return ErrReadOnly
	}
	c := s.currentClient()
	if c == nil {
		return fmt.Errorf("session is closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	if ttl < 0 {
		ttl = redis.KeepTTL
	}
	return c.Set(qctx, key, val, ttl).Err()
}

func (s *redisSession) SetHashField(ctx context.Context, key, field, val string) error {
	if s.ReadOnly() {
		return ErrReadOnly
	}
	c := s.currentClient()
	if c == nil {
		return fmt.Errorf("session is closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	return c.HSet(qctx, key, field, val).Err()
}

func (s *redisSession) DeleteHashField(ctx context.Context, key, field string) error {
	if s.ReadOnly() {
		return ErrReadOnly
	}
	c := s.currentClient()
	if c == nil {
		return fmt.Errorf("session is closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	return c.HDel(qctx, key, field).Err()
}

func (s *redisSession) SetTTL(ctx context.Context, key string, ttl time.Duration) error {
	if s.ReadOnly() {
		return ErrReadOnly
	}
	c := s.currentClient()
	if c == nil {
		return fmt.Errorf("session is closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	if ttl <= 0 {
		return c.Persist(qctx, key).Err()
	}
	return c.Expire(qctx, key, ttl).Err()
}

func (s *redisSession) DeleteKey(ctx context.Context, key string) error {
	if s.ReadOnly() {
		return ErrReadOnly
	}
	c := s.currentClient()
	if c == nil {
		return fmt.Errorf("session is closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	return c.Del(qctx, key).Err()
}

func (s *redisSession) FlushDB(ctx context.Context) error {
	if s.ReadOnly() {
		return ErrReadOnly
	}
	c := s.currentClient()
	if c == nil {
		return fmt.Errorf("session is closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	return c.FlushDB(qctx).Err()
}

// ClassifyRedisCommand classifies a Redis command for Read-Only and confirmation checks.
func ClassifyRedisCommand(args []string) SQLClass {
	if len(args) == 0 {
		return SQLReadOnly
	}
	cmd := strings.ToUpper(strings.TrimSpace(args[0]))
	switch cmd {
	case "GET", "MGET", "STRLEN", "GETRANGE", "EXISTS", "TYPE", "TTL", "PTTL",
		"SCAN", "HGET", "HMGET", "HGETALL", "HKEYS", "HVALS", "HLEN", "HSCAN",
		"LRANGE", "LLEN", "LINDEX", "SMEMBERS", "SCARD", "SISMEMBER", "SSCAN",
		"ZRANGE", "ZREVRANGE", "ZCARD", "ZSCORE", "ZRANK", "ZSCAN",
		"DBSIZE", "INFO", "PING", "ECHO", "TIME", "CLIENT", "MEMORY", "SLOWLOG":
		return SQLReadOnly
	case "FLUSHDB", "FLUSHALL", "SHUTDOWN", "DEBUG", "CONFIG", "ACL", "SLAVEOF", "REPLICAOF", "KEYS":
		return SQLDestructive
	default:
		return SQLMutation
	}
}

func (s *redisSession) RunCommand(ctx context.Context, args []string) (RedisCommandResult, error) {
	if len(args) == 0 {
		return RedisCommandResult{}, fmt.Errorf("empty Redis command")
	}
	cls := ClassifyRedisCommand(args)
	if s.ReadOnly() && cls != SQLReadOnly {
		return RedisCommandResult{}, ErrReadOnly
	}
	c := s.currentClient()
	if c == nil {
		return RedisCommandResult{}, fmt.Errorf("session is closed")
	}
	qctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	iface := make([]any, len(args))
	for i, a := range args {
		iface[i] = a
	}
	start := time.Now()
	res, err := c.Do(qctx, iface...).Result()
	if err != nil {
		return RedisCommandResult{Duration: time.Since(start)}, err
	}
	return RedisCommandResult{
		Output:   formatRedisReply(res),
		Duration: time.Since(start),
	}, nil
}

func formatRedisReply(v any) string {
	switch x := v.(type) {
	case nil:
		return "(nil)"
	case string:
		return x
	case []byte:
		return string(x)
	case []any:
		if b, err := json.MarshalIndent(x, "", "  "); err == nil {
			return string(b)
		}
		return fmt.Sprint(x)
	case map[any]any:
		m := make(map[string]any, len(x))
		for k, val := range x {
			m[fmt.Sprint(k)] = val
		}
		if b, err := json.MarshalIndent(m, "", "  "); err == nil {
			return string(b)
		}
		return fmt.Sprint(x)
	default:
		return fmt.Sprint(x)
	}
}
