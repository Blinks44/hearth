package dbview

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/store"
)

// Open establishes an on-demand database session for profile using creds.
// Callers must invoke Session.Close() when leaving the database view.
func Open(ctx context.Context, profile store.DatabaseProfile, creds Credentials) (Session, error) {
	eng := NormalizeEngine(profile.Engine)
	switch eng {
	case EngineSQLite:
		return openSQLite(ctx, profile)
	case EnginePostgres:
		return openPostgres(ctx, profile, creds)
	case EngineMySQL, EngineMariaDB:
		return openMySQL(ctx, eng, profile, creds)
	case EngineMSSQL:
		return openMSSQL(ctx, profile, creds)
	case EngineClickHouse:
		return openClickHouse(ctx, profile, creds)
	case EngineRedis:
		return openRedis(ctx, profile, creds)
	case EngineMongo:
		return openMongo(ctx, profile, creds)
	case EngineElastic, EngineOpenSearch, EngineMeilisearch:
		return openSearch(ctx, eng, profile, creds)
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnsupportedEngine, profile.Engine)
	}
}

// ProfileFromServer builds an ephemeral DatabaseProfile for a detected local or
// Docker database server so the user can open it in one click.
func ProfileFromServer(db inventory.Database, port, osUser string) (store.DatabaseProfile, bool) {
	eng := NormalizeEngine(db.Kind)
	if eng == "" {
		return store.DatabaseProfile{}, false
	}
	portNum, _ := strconv.Atoi(port)
	if portNum <= 0 {
		portNum = eng.DefaultPort()
	}
	name := strings.TrimSpace(db.Name)
	if db.Source == "docker" && name == "" {
		name = db.Kind
	}
	if db.Version != "" && !strings.Contains(name, db.Version) && db.Source != "docker" {
		name = strings.TrimSpace(name + " " + db.Version)
	}
	p := store.DatabaseProfile{
		ID:     "auto:" + string(eng) + ":" + db.Source + ":" + db.Name + ":" + strconv.Itoa(portNum),
		Name:   name,
		Engine: string(eng),
		Host:   "127.0.0.1",
		Port:   portNum,
		Env:    string(EnvLocal),
	}
	switch eng {
	case EnginePostgres:
		if db.Source == "brew" && osUser != "" {
			p.User = osUser
		} else {
			p.User = "postgres"
		}
		p.DBName = "postgres"
	case EngineMySQL, EngineMariaDB:
		p.User = "root"
	case EngineMSSQL:
		p.User = "sa"
		p.DBName = "master"
	case EngineClickHouse:
		p.User = "default"
		p.DBName = "default"
		p.ReadOnly = true
	case EngineRedis:
		p.RedisDB = 0
	case EngineMongo:
		p.DBName = "admin"
	}
	return p, true
}

// ProfileFromSQLite builds an ephemeral DatabaseProfile for a discovered SQLite file.
func ProfileFromSQLite(path string) store.DatabaseProfile {
	return store.DatabaseProfile{
		ID:     "sqlite:" + filepath.Clean(path),
		Name:   filepath.Base(path),
		Engine: string(EngineSQLite),
		File:   path,
		Env:    string(EnvLocal),
	}
}

// ProfileFromKubeForward builds a connection profile pre-filled from an active
// Kubernetes port-forward.
func ProfileFromKubeForward(kubeCtx, namespace, resource string, localPort, remotePort int) (store.DatabaseProfile, bool) {
	eng := guessEngineFromPortOrName(remotePort, resource)
	if eng == "" {
		return store.DatabaseProfile{}, false
	}
	p := store.DatabaseProfile{
		ID:          fmt.Sprintf("k8s:%s:%s:%s:%d", kubeCtx, namespace, resource, localPort),
		Name:        fmt.Sprintf("%s (%s)", resource, kubeCtx),
		Engine:      string(eng),
		Host:        "127.0.0.1",
		Port:        localPort,
		Env:         string(EnvStaging),
		ReadOnly:    true,
		KubeContext: kubeCtx,
	}
	switch eng {
	case EnginePostgres:
		p.User = "postgres"
		p.DBName = "postgres"
	case EngineMySQL, EngineMariaDB:
		p.User = "root"
	case EngineMSSQL:
		p.User = "sa"
		p.DBName = "master"
	case EngineClickHouse:
		p.User = "default"
		p.DBName = "default"
	}
	return p, true
}

func guessEngineFromPortOrName(port int, name string) Engine {
	switch port {
	case 5432:
		return EnginePostgres
	case 3306:
		return EngineMySQL
	case 1433:
		return EngineMSSQL
	case 8123, 9000:
		if strings.Contains(strings.ToLower(name), "clickhouse") || port == 8123 {
			return EngineClickHouse
		}
	case 6379:
		return EngineRedis
	case 27017:
		return EngineMongo
	case 9200:
		if strings.Contains(strings.ToLower(name), "opensearch") {
			return EngineOpenSearch
		}
		return EngineElastic
	case 7700:
		return EngineMeilisearch
	}
	low := strings.ToLower(name)
	switch {
	case strings.Contains(low, "postgres") || strings.Contains(low, "pg") || strings.Contains(low, "timescale") || strings.Contains(low, "cockroach"):
		return EnginePostgres
	case strings.Contains(low, "mariadb"):
		return EngineMariaDB
	case strings.Contains(low, "mysql"):
		return EngineMySQL
	case strings.Contains(low, "mssql") || strings.Contains(low, "sqlserver"):
		return EngineMSSQL
	case strings.Contains(low, "clickhouse"):
		return EngineClickHouse
	case strings.Contains(low, "redis") || strings.Contains(low, "valkey") || strings.Contains(low, "dragonfly"):
		return EngineRedis
	case strings.Contains(low, "mongo"):
		return EngineMongo
	case strings.Contains(low, "opensearch"):
		return EngineOpenSearch
	case strings.Contains(low, "elastic"):
		return EngineElastic
	case strings.Contains(low, "meili"):
		return EngineMeilisearch
	default:
		return ""
	}
}
