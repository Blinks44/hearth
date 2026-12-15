package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/secretstore"
	"github.com/Blinks44/hearth/internal/store"
)

// dbHostManager owns the single active on-demand database session and active
// query cancellation handle off the UI thread.
type dbHostManager struct {
	mu          sync.Mutex
	nextID      uint64
	activeID    uint64
	session     dbview.Session
	profile     store.DatabaseProfile
	creds       dbview.Credentials
	queryCancel context.CancelFunc
}

func (m *dbHostManager) setSession(profile store.DatabaseProfile, creds dbview.Credentials, sess dbview.Session) uint64 {
	m.mu.Lock()
	old := m.session
	if m.queryCancel != nil {
		m.queryCancel()
		m.queryCancel = nil
	}
	m.nextID++
	id := m.nextID
	m.activeID = id
	m.session = sess
	m.profile = profile
	m.creds = creds
	m.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	return id
}

func (m *dbHostManager) closeIf(id uint64) {
	m.mu.Lock()
	if id != 0 && m.activeID != id {
		m.mu.Unlock()
		return
	}
	old := m.session
	if m.queryCancel != nil {
		m.queryCancel()
		m.queryCancel = nil
	}
	m.session = nil
	m.activeID = 0
	m.creds = dbview.Credentials{}
	m.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
}

func (m *dbHostManager) get(id uint64) (dbview.Session, store.DatabaseProfile, dbview.Credentials, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.session == nil || (id != 0 && m.activeID != id) {
		return nil, store.DatabaseProfile{}, dbview.Credentials{}, false
	}
	return m.session, m.profile, m.creds, true
}

func (m *dbHostManager) setQueryCancel(cancel context.CancelFunc) {
	m.mu.Lock()
	prev := m.queryCancel
	m.queryCancel = cancel
	m.mu.Unlock()
	if prev != nil {
		prev()
	}
}

func (m *dbHostManager) clearQueryCancel() {
	m.mu.Lock()
	m.queryCancel = nil
	m.mu.Unlock()
}

func (m *dbHostManager) cancelQuery(id uint64) {
	m.mu.Lock()
	if id != 0 && m.activeID != id {
		m.mu.Unlock()
		return
	}
	cancel := m.queryCancel
	m.queryCancel = nil
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (h *appHost) resolveDBCredentials(profile store.DatabaseProfile, provided dbview.Credentials) dbview.Credentials {
	creds := provided
	if h.secrets == nil || profile.ID == "" || dbview.NormalizeEngine(profile.Engine) == dbview.EngineSQLite {
		return creds
	}
	lookup := h.secrets.GetSession
	if profile.RememberPassword {
		lookup = h.secrets.Get
	}
	if creds.Password == "" {
		if val, err := lookup(profile.PasswordSecretKey()); err == nil {
			creds.Password = val
		}
	}
	if creds.SSHPassphrase == "" && profile.SSHEnabled {
		if val, err := lookup(profile.SSHPassphraseSecretKey()); err == nil {
			creds.SSHPassphrase = val
		}
	}
	return creds
}

func (h *appHost) wireDatabases() {
	a := h.app
	if h.secrets == nil {
		h.secrets = secretstore.DefaultManager()
	}
	if h.dbMgr == nil {
		h.dbMgr = &dbHostManager{}
	}

	a.KeychainAvailable = func() bool {
		return h.secrets != nil && h.secrets.PersistentAvailable()
	}

	a.SaveDatabaseSecret = func(key, value string, done func(error)) {
		go func() {
			var err error
			if h.secrets != nil && key != "" {
				if value == "" {
					err = h.secrets.Delete(key)
				} else {
					_, err = h.secrets.Set(key, value, true)
				}
			}
			if done != nil {
				h.updateDB(func() { done(err) })
			}
		}()
	}

	a.DeleteDatabaseSecret = func(key string) {
		if h.secrets == nil || key == "" {
			return
		}
		go func() {
			_ = h.secrets.Delete(key)
		}()
	}

	a.LoadDatabaseSecret = func(key string, done func(string, bool, error)) {
		go func() {
			if h.secrets == nil || key == "" {
				h.updateDB(func() { done("", false, nil) })
				return
			}
			val, err := h.secrets.Get(key)
			if errors.Is(err, secretstore.ErrNotFound) {
				h.updateDB(func() { done("", false, nil) })
				return
			}
			if err != nil {
				h.updateDB(func() { done("", false, err) })
				return
			}
			h.updateDB(func() { done(val, true, nil) })
		}()
	}

	a.ListSSHConfigHosts = dbview.ListSSHConfigHosts

	a.TestDatabaseConnection = func(profile store.DatabaseProfile, provided dbview.Credentials, done func(time.Duration, string, error)) {
		go func() {
			creds := h.resolveDBCredentials(profile, provided)
			ctx, cancel := context.WithTimeout(h.dbCtx, 12*time.Second)
			defer cancel()
			start := time.Now()
			sess, err := dbview.Open(ctx, profile, creds)
			if err != nil {
				h.updateDB(func() { done(time.Since(start), "", err) })
				return
			}
			defer func() { _ = sess.Close() }()
			ov, ovErr := sess.Overview(ctx)
			ver := ov.Version
			if ovErr != nil {
				ver = ""
			}
			h.updateDB(func() { done(time.Since(start), ver, nil) })
		}()
	}

	a.OpenDatabaseSession = func(profile store.DatabaseProfile, provided dbview.Credentials, done func(uint64, dbview.ServerOverview, []dbview.SchemaInfo, []dbview.TableInfo, error)) {
		go func() {
			creds := h.resolveDBCredentials(profile, provided)
			ctx, cancel := context.WithTimeout(h.dbCtx, 20*time.Second)
			defer cancel()
			sess, err := dbview.Open(ctx, profile, creds)
			if err != nil {
				h.updateDB(func() { done(0, dbview.ServerOverview{}, nil, nil, err) })
				return
			}
			id := h.dbMgr.setSession(profile, creds, sess)
			ov, _ := sess.Overview(ctx)
			var schemas []dbview.SchemaInfo
			var tables []dbview.TableInfo
			if sqlSess, ok := sess.(dbview.SQLSession); ok {
				schemas, _ = sqlSess.Schemas(ctx)
				schema := ov.CurrentSchema
				if schema == "" && len(schemas) > 0 {
					schema = schemas[0].Name
				}
				tables, _ = sqlSess.Tables(ctx, schema)
			}
			h.updateDB(func() { done(id, ov, schemas, tables, nil) })
		}()
	}

	a.CloseDatabaseSession = func(sessionID uint64) {
		go func() {
			h.dbMgr.closeIf(sessionID)
			releaseMemory()
		}()
	}

	a.SetDBReadOnly = func(sessionID uint64, ro bool) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if ok {
				sess.SetReadOnly(ro)
			}
		}()
	}

	a.LoadDBOverview = func(sessionID uint64, done func(dbview.ServerOverview, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(dbview.ServerOverview{}, fmt.Errorf("database session closed")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 12*time.Second)
			defer cancel()
			ov, err := sess.Overview(ctx)
			h.updateDB(func() { done(ov, err) })
		}()
	}

	a.SwitchDatabase = func(sessionID uint64, dbName string, done func(dbview.ServerOverview, []dbview.SchemaInfo, []dbview.TableInfo, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(dbview.ServerOverview{}, nil, nil, fmt.Errorf("database session closed")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 20*time.Second)
			defer cancel()
			switch s := sess.(type) {
			case dbview.SQLSession:
				if err := s.SwitchDatabase(ctx, dbName); err != nil {
					h.updateDB(func() { done(dbview.ServerOverview{}, nil, nil, err) })
					return
				}
			case dbview.RedisSession:
				idx, err := strconv.Atoi(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(dbName)), "db"))
				if err != nil {
					h.updateDB(func() { done(dbview.ServerOverview{}, nil, nil, fmt.Errorf("invalid Redis database %q", dbName)) })
					return
				}
				if err := s.SelectDB(ctx, idx); err != nil {
					h.updateDB(func() { done(dbview.ServerOverview{}, nil, nil, err) })
					return
				}
			case dbview.MongoSession:
				if err := s.SwitchDatabase(ctx, dbName); err != nil {
					h.updateDB(func() { done(dbview.ServerOverview{}, nil, nil, err) })
					return
				}
			}
			ov, _ := sess.Overview(ctx)
			var schemas []dbview.SchemaInfo
			var tables []dbview.TableInfo
			if sqlSess, ok := sess.(dbview.SQLSession); ok {
				schemas, _ = sqlSess.Schemas(ctx)
				schema := ov.CurrentSchema
				if schema == "" && len(schemas) > 0 {
					schema = schemas[0].Name
				}
				tables, _ = sqlSess.Tables(ctx, schema)
			}
			h.updateDB(func() { done(ov, schemas, tables, nil) })
		}()
	}

	a.LoadDBTables = func(sessionID uint64, schema string, done func([]dbview.TableInfo, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(nil, fmt.Errorf("database session closed")) })
				return
			}
			sqlSess, ok := sess.(dbview.SQLSession)
			if !ok {
				h.updateDB(func() { done(nil, fmt.Errorf("not a SQL session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 15*time.Second)
			defer cancel()
			tables, err := sqlSess.Tables(ctx, schema)
			h.updateDB(func() { done(tables, err) })
		}()
	}

	a.LoadDBStructure = func(sessionID uint64, schema, table string, done func(dbview.TableStructure, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(dbview.TableStructure{}, fmt.Errorf("database session closed")) })
				return
			}
			sqlSess, ok := sess.(dbview.SQLSession)
			if !ok {
				h.updateDB(func() { done(dbview.TableStructure{}, fmt.Errorf("not a SQL session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 15*time.Second)
			defer cancel()
			st, err := sqlSess.Structure(ctx, schema, table)
			h.updateDB(func() { done(st, err) })
		}()
	}

	a.FetchDBPage = func(sessionID uint64, req dbview.PageRequest, done func(dbview.PageResult, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(dbview.PageResult{}, fmt.Errorf("database session closed")) })
				return
			}
			sqlSess, ok := sess.(dbview.SQLSession)
			if !ok {
				h.updateDB(func() { done(dbview.PageResult{}, fmt.Errorf("not a SQL session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 30*time.Second)
			defer cancel()
			res, err := sqlSess.FetchPage(ctx, req)
			h.updateDB(func() { done(res, err) })
		}()
	}

	a.ApplyDBStaged = func(sessionID uint64, plan dbview.StagedPlan, done func(int64, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(0, fmt.Errorf("database session closed")) })
				return
			}
			sqlSess, ok := sess.(dbview.SQLSession)
			if !ok {
				h.updateDB(func() { done(0, fmt.Errorf("not a SQL session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 30*time.Second)
			defer cancel()
			err := sqlSess.ApplyStaged(ctx, plan)
			affected := int64(plan.UpdateCnt + plan.InsertCnt + plan.DeleteCnt)
			if affected == 0 && err == nil {
				affected = int64(len(plan.Statements))
			}
			h.updateDB(func() { done(affected, err) })
		}()
	}

	a.RunDBQuery = func(sessionID uint64, sqlText string, explain bool, done func(dbview.QueryResult, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(dbview.QueryResult{}, fmt.Errorf("database session closed")) })
				return
			}
			sqlSess, ok := sess.(dbview.SQLSession)
			if !ok {
				h.updateDB(func() { done(dbview.QueryResult{}, fmt.Errorf("not a SQL session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 60*time.Second)
			h.dbMgr.setQueryCancel(cancel)
			defer func() {
				cancel()
				h.dbMgr.clearQueryCancel()
			}()
			res, err := sqlSess.RunQuery(ctx, sqlText, explain)
			h.updateDB(func() { done(res, err) })
		}()
	}

	a.CancelDBQuery = func(sessionID uint64) {
		h.dbMgr.cancelQuery(sessionID)
	}

	a.ScanRedisKeys = func(sessionID uint64, pattern string, cursor uint64, count int64, done func([]dbview.RedisKey, uint64, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(nil, 0, fmt.Errorf("database session closed")) })
				return
			}
			rs, ok := sess.(dbview.RedisSession)
			if !ok {
				h.updateDB(func() { done(nil, 0, fmt.Errorf("not a Redis session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 15*time.Second)
			defer cancel()
			scan, err := rs.ScanKeys(ctx, pattern, cursor, count, "")
			h.updateDB(func() { done(scan.Keys, scan.Cursor, err) })
		}()
	}

	a.InspectRedisKey = func(sessionID uint64, key string, done func(dbview.RedisValue, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(dbview.RedisValue{}, fmt.Errorf("database session closed")) })
				return
			}
			rs, ok := sess.(dbview.RedisSession)
			if !ok {
				h.updateDB(func() { done(dbview.RedisValue{}, fmt.Errorf("not a Redis session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 10*time.Second)
			defer cancel()
			val, err := rs.InspectKey(ctx, key)
			h.updateDB(func() { done(val, err) })
		}()
	}

	a.SetRedisString = func(sessionID uint64, key, value string, ttl time.Duration, done func(error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(fmt.Errorf("database session closed")) })
				return
			}
			rs, ok := sess.(dbview.RedisSession)
			if !ok {
				h.updateDB(func() { done(fmt.Errorf("not a Redis session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 10*time.Second)
			defer cancel()
			err := rs.SetString(ctx, key, value, ttl)
			h.updateDB(func() { done(err) })
		}()
	}

	a.SetRedisHashField = func(sessionID uint64, key, field, value string, done func(error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(fmt.Errorf("database session closed")) })
				return
			}
			rs, ok := sess.(dbview.RedisSession)
			if !ok {
				h.updateDB(func() { done(fmt.Errorf("not a Redis session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 10*time.Second)
			defer cancel()
			err := rs.SetHashField(ctx, key, field, value)
			h.updateDB(func() { done(err) })
		}()
	}

	a.DelRedisHashField = func(sessionID uint64, key, field string, done func(error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(fmt.Errorf("database session closed")) })
				return
			}
			rs, ok := sess.(dbview.RedisSession)
			if !ok {
				h.updateDB(func() { done(fmt.Errorf("not a Redis session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 10*time.Second)
			defer cancel()
			err := rs.DeleteHashField(ctx, key, field)
			h.updateDB(func() { done(err) })
		}()
	}

	a.SetRedisTTL = func(sessionID uint64, key string, ttl time.Duration, done func(error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(fmt.Errorf("database session closed")) })
				return
			}
			rs, ok := sess.(dbview.RedisSession)
			if !ok {
				h.updateDB(func() { done(fmt.Errorf("not a Redis session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 10*time.Second)
			defer cancel()
			err := rs.SetTTL(ctx, key, ttl)
			h.updateDB(func() { done(err) })
		}()
	}

	a.DelRedisKey = func(sessionID uint64, key string, done func(error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(fmt.Errorf("database session closed")) })
				return
			}
			rs, ok := sess.(dbview.RedisSession)
			if !ok {
				h.updateDB(func() { done(fmt.Errorf("not a Redis session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 10*time.Second)
			defer cancel()
			err := rs.DeleteKey(ctx, key)
			h.updateDB(func() { done(err) })
		}()
	}

	a.RunRedisCommand = func(sessionID uint64, args []string, done func(string, time.Duration, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done("", 0, fmt.Errorf("database session closed")) })
				return
			}
			rs, ok := sess.(dbview.RedisSession)
			if !ok {
				h.updateDB(func() { done("", 0, fmt.Errorf("not a Redis session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 15*time.Second)
			defer cancel()
			res, err := rs.RunCommand(ctx, args)
			h.updateDB(func() { done(res.Output, res.Duration, err) })
		}()
	}

	a.LoadMongoCollections = func(sessionID uint64, done func([]dbview.MongoCollectionInfo, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(nil, fmt.Errorf("database session closed")) })
				return
			}
			ms, ok := sess.(dbview.MongoSession)
			if !ok {
				h.updateDB(func() { done(nil, fmt.Errorf("not a MongoDB session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 15*time.Second)
			defer cancel()
			cols, err := ms.Collections(ctx)
			h.updateDB(func() { done(cols, err) })
		}()
	}

	a.FindMongoDocs = func(sessionID uint64, req dbview.MongoFindRequest, done func(dbview.MongoFindResult, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(dbview.MongoFindResult{}, fmt.Errorf("database session closed")) })
				return
			}
			ms, ok := sess.(dbview.MongoSession)
			if !ok {
				h.updateDB(func() { done(dbview.MongoFindResult{}, fmt.Errorf("not a MongoDB session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 20*time.Second)
			defer cancel()
			res, err := ms.Find(ctx, req)
			h.updateDB(func() { done(res, err) })
		}()
	}

	a.LoadMongoIndexes = func(sessionID uint64, collection string, done func([]dbview.MongoIndexInfo, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(nil, fmt.Errorf("database session closed")) })
				return
			}
			ms, ok := sess.(dbview.MongoSession)
			if !ok {
				h.updateDB(func() { done(nil, fmt.Errorf("not a MongoDB session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 15*time.Second)
			defer cancel()
			idxs, err := ms.Indexes(ctx, collection)
			h.updateDB(func() { done(idxs, err) })
		}()
	}

	a.RunMongoAggregate = func(sessionID uint64, collection, pipelineJSON string, explain bool, done func(dbview.MongoFindResult, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(dbview.MongoFindResult{}, fmt.Errorf("database session closed")) })
				return
			}
			ms, ok := sess.(dbview.MongoSession)
			if !ok {
				h.updateDB(func() { done(dbview.MongoFindResult{}, fmt.Errorf("not a MongoDB session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 20*time.Second)
			defer cancel()
			res, err := ms.Aggregate(ctx, collection, pipelineJSON, explain)
			h.updateDB(func() { done(res, err) })
		}()
	}

	a.InsertMongoDoc = func(sessionID uint64, collection, docJSON string, done func(string, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done("", fmt.Errorf("database session closed")) })
				return
			}
			ms, ok := sess.(dbview.MongoSession)
			if !ok {
				h.updateDB(func() { done("", fmt.Errorf("not a MongoDB session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 15*time.Second)
			defer cancel()
			id, err := ms.InsertDocument(ctx, collection, docJSON)
			h.updateDB(func() { done(id, err) })
		}()
	}

	a.ReplaceMongoDoc = func(sessionID uint64, collection, idJSON, docJSON string, done func(error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(fmt.Errorf("database session closed")) })
				return
			}
			ms, ok := sess.(dbview.MongoSession)
			if !ok {
				h.updateDB(func() { done(fmt.Errorf("not a MongoDB session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 15*time.Second)
			defer cancel()
			err := ms.ReplaceDocument(ctx, collection, idJSON, docJSON)
			h.updateDB(func() { done(err) })
		}()
	}

	a.DeleteMongoDoc = func(sessionID uint64, collection, idJSON string, done func(error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(fmt.Errorf("database session closed")) })
				return
			}
			ms, ok := sess.(dbview.MongoSession)
			if !ok {
				h.updateDB(func() { done(fmt.Errorf("not a MongoDB session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 15*time.Second)
			defer cancel()
			err := ms.DeleteDocument(ctx, collection, idJSON)
			h.updateDB(func() { done(err) })
		}()
	}

	a.LoadSearchIndices = func(sessionID uint64, done func([]dbview.SearchIndexInfo, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(nil, fmt.Errorf("database session closed")) })
				return
			}
			ss, ok := sess.(dbview.SearchSession)
			if !ok {
				h.updateDB(func() { done(nil, fmt.Errorf("not a search engine session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 15*time.Second)
			defer cancel()
			idxs, err := ss.Indices(ctx)
			h.updateDB(func() { done(idxs, err) })
		}()
	}

	a.LoadSearchMapping = func(sessionID uint64, index string, done func(string, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done("", fmt.Errorf("database session closed")) })
				return
			}
			ss, ok := sess.(dbview.SearchSession)
			if !ok {
				h.updateDB(func() { done("", fmt.Errorf("not a search engine session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 15*time.Second)
			defer cancel()
			m, err := ss.Mapping(ctx, index)
			h.updateDB(func() { done(m, err) })
		}()
	}

	a.RunSearchQuery = func(sessionID uint64, req dbview.SearchQueryRequest, done func(dbview.SearchQueryResult, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(dbview.SearchQueryResult{}, fmt.Errorf("database session closed")) })
				return
			}
			ss, ok := sess.(dbview.SearchSession)
			if !ok {
				h.updateDB(func() { done(dbview.SearchQueryResult{}, fmt.Errorf("not a search engine session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 20*time.Second)
			defer cancel()
			res, err := ss.Search(ctx, req)
			h.updateDB(func() { done(res, err) })
		}()
	}

	a.UpsertSearchDoc = func(sessionID uint64, index, id, docJSON string, done func(string, error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done("", fmt.Errorf("database session closed")) })
				return
			}
			ss, ok := sess.(dbview.SearchSession)
			if !ok {
				h.updateDB(func() { done("", fmt.Errorf("not a search engine session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 15*time.Second)
			defer cancel()
			outID, err := ss.UpsertDocument(ctx, index, id, docJSON)
			h.updateDB(func() { done(outID, err) })
		}()
	}

	a.DeleteSearchDoc = func(sessionID uint64, index, id string, done func(error)) {
		go func() {
			sess, _, _, ok := h.dbMgr.get(sessionID)
			if !ok {
				h.updateDB(func() { done(fmt.Errorf("database session closed")) })
				return
			}
			ss, ok := sess.(dbview.SearchSession)
			if !ok {
				h.updateDB(func() { done(fmt.Errorf("not a search engine session")) })
				return
			}
			ctx, cancel := context.WithTimeout(h.dbCtx, 15*time.Second)
			defer cancel()
			err := ss.DeleteDocument(ctx, index, id)
			h.updateDB(func() { done(err) })
		}()
	}

	a.BuildDBBackupPlan = func(sessionID uint64, opts ops.BackupOptions, restore bool, done func(ops.Plan, error)) {
		go func() {
			if _, _, creds, ok := h.dbMgr.get(sessionID); ok && opts.Password == "" {
				opts.Password = creds.Password
			} else if opts.Password == "" {
				opts.Password = h.resolveDBCredentials(opts.Profile, dbview.Credentials{}).Password
			}
			var plan ops.Plan
			var err error
			if restore {
				plan, err = ops.RestoreDatabasePlan(opts)
			} else {
				plan, err = ops.BackupDatabasePlan(opts)
			}
			h.updateDB(func() { done(plan, err) })
		}()
	}

	a.BuildDBCreatePlan = func(sessionID uint64, profile store.DatabaseProfile, dbName string, done func(ops.Plan, error)) {
		go func() {
			var creds dbview.Credentials
			if _, _, sc, ok := h.dbMgr.get(sessionID); ok {
				creds = sc
			} else {
				creds = h.resolveDBCredentials(profile, dbview.Credentials{})
			}
			plan, err := ops.CreateDatabasePlan(profile, creds, dbName)
			h.updateDB(func() { done(plan, err) })
		}()
	}

	a.BuildDBDropPlan = func(sessionID uint64, profile store.DatabaseProfile, dbName string, done func(ops.Plan, error)) {
		go func() {
			var creds dbview.Credentials
			if _, _, sc, ok := h.dbMgr.get(sessionID); ok {
				creds = sc
			} else {
				creds = h.resolveDBCredentials(profile, dbview.Credentials{})
			}
			plan, err := ops.DropDatabasePlan(profile, creds, dbName)
			h.updateDB(func() { done(plan, err) })
		}()
	}

	a.BuildRedisFlushPlan = func(sessionID uint64, profile store.DatabaseProfile, done func(ops.Plan, error)) {
		go func() {
			var creds dbview.Credentials
			if _, _, sc, ok := h.dbMgr.get(sessionID); ok {
				creds = sc
			} else {
				creds = h.resolveDBCredentials(profile, dbview.Credentials{})
			}
			plan, err := ops.FlushRedisDBPlan(profile, creds)
			h.updateDB(func() { done(plan, err) })
		}()
	}
}
