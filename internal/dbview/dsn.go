package dbview

import (
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Blinks44/hearth/internal/store"
)

// ParseDSN parses a database connection URL (postgres://, mysql://, redis://,
// sqlite://, or a local .sqlite/.db path) into a DatabaseProfile plus any
// extracted password (returned separately so it never enters the profile struct).
func ParseDSN(raw string) (profile store.DatabaseProfile, password string, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return profile, "", fmt.Errorf("empty connection string")
	}

	// Plain local SQLite file path.
	if !strings.Contains(s, "://") {
		low := strings.ToLower(s)
		if strings.HasSuffix(low, ".sqlite") || strings.HasSuffix(low, ".sqlite3") || strings.HasSuffix(low, ".db") || strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~/") {
			profile = store.DatabaseProfile{
				Name:   filepath.Base(s),
				Engine: string(EngineSQLite),
				File:   s,
				Env:    string(EnvLocal),
			}
			return profile, "", nil
		}
		return profile, "", fmt.Errorf("missing URL scheme (expected postgres://, mysql://, redis://, or sqlite://)")
	}

	u, err := url.Parse(s)
	if err != nil {
		return profile, "", fmt.Errorf("parse connection URL: %w", err)
	}

	scheme := strings.ToLower(u.Scheme)
	var eng Engine
	switch scheme {
	case "postgres", "postgresql":
		eng = EnginePostgres
	case "mysql":
		eng = EngineMySQL
	case "mariadb":
		eng = EngineMariaDB
	case "sqlserver", "mssql":
		eng = EngineMSSQL
	case "clickhouse", "clickhouses":
		eng = EngineClickHouse
	case "redis", "rediss":
		eng = EngineRedis
	case "mongodb", "mongodb+srv":
		eng = EngineMongo
	case "elasticsearch", "elastic":
		eng = EngineElastic
	case "opensearch":
		eng = EngineOpenSearch
	case "meilisearch", "meili":
		eng = EngineMeilisearch
	case "http", "https":
		// Infer search or ClickHouse engine from common HTTP ports when pasted as a URL.
		switch u.Port() {
		case "8123", "8443":
			eng = EngineClickHouse
		case "7700":
			eng = EngineMeilisearch
		case "9200":
			if strings.Contains(strings.ToLower(u.Hostname()), "opensearch") {
				eng = EngineOpenSearch
			} else {
				eng = EngineElastic
			}
		default:
			return profile, "", fmt.Errorf("cannot infer engine from %s:// URL (use clickhouse://, elasticsearch://, opensearch://, or meilisearch://)", u.Scheme)
		}
	case "sqlite", "sqlite3":
		eng = EngineSQLite
	default:
		return profile, "", fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}

	profile.Engine = string(eng)
	if eng == EngineSQLite {
		file := u.Path
		if u.Host != "" {
			file = filepath.Join(u.Host, file)
		} else if len(file) >= 3 && file[0] == '/' && file[2] == ':' && ((file[1] >= 'A' && file[1] <= 'Z') || (file[1] >= 'a' && file[1] <= 'z')) {
			file = file[1:]
		}
		file = filepath.FromSlash(file)
		profile.File = file
		profile.Name = filepath.Base(file)
		profile.Env = string(EnvLocal)
		return profile, "", nil
	}

	profile.Host = u.Hostname()
	if profile.Host == "" {
		profile.Host = "localhost"
	}
	if p := u.Port(); p != "" {
		portNum, convErr := strconv.Atoi(p)
		if convErr != nil || portNum <= 0 || portNum > 65535 {
			return profile, "", fmt.Errorf("invalid port %q", p)
		}
		profile.Port = portNum
	} else {
		profile.Port = eng.DefaultPort()
	}

	if u.User != nil {
		profile.User = u.User.Username()
		if pw, ok := u.User.Password(); ok {
			password = pw
		}
	}

	dbPath := strings.TrimPrefix(u.Path, "/")
	if eng == EngineRedis {
		if dbPath != "" {
			if idx, convErr := strconv.Atoi(dbPath); convErr == nil && idx >= 0 {
				profile.RedisDB = idx
			}
		}
		if scheme == "rediss" {
			profile.TLSMode = string(TLSRequired)
		}
	} else {
		profile.DBName = dbPath
	}

	q := u.Query()
	if eng == EngineMSSQL && profile.DBName == "" {
		if db := q.Get("database"); db != "" {
			profile.DBName = db
		}
	}
	if scheme == "https" || scheme == "clickhouses" || scheme == "mongodb+srv" {
		profile.TLSMode = string(TLSRequired)
	}
	switch strings.ToLower(q.Get("encrypt")) {
	case "disable", "false":
		profile.TLSMode = string(TLSOff)
	case "true":
		profile.TLSMode = string(TLSRequired)
	}
	switch strings.ToLower(q.Get("sslmode")) {
	case "disable":
		profile.TLSMode = string(TLSOff)
	case "prefer", "allow":
		profile.TLSMode = string(TLSPreferred)
	case "require":
		profile.TLSMode = string(TLSRequired)
	case "verify-ca", "verify-full":
		profile.TLSMode = string(TLSVerifyCA)
	}
	switch strings.ToLower(q.Get("tls")) {
	case "false":
		profile.TLSMode = string(TLSOff)
	case "preferred":
		profile.TLSMode = string(TLSPreferred)
	case "true", "skip-verify":
		profile.TLSMode = string(TLSRequired)
	}
	if ca := q.Get("sslrootcert"); ca != "" {
		profile.TLSCAPath = ca
		if profile.TLSMode == "" {
			profile.TLSMode = string(TLSVerifyCA)
		}
	}

	if IsLocalHost(profile.Host) {
		profile.Env = string(EnvLocal)
		if eng == EngineClickHouse {
			profile.ReadOnly = true
		}
	} else {
		profile.Env = string(EnvProd)
		profile.ReadOnly = true
	}

	if profile.DBName != "" {
		profile.Name = profile.Host + "/" + profile.DBName
	} else {
		profile.Name = profile.Host
	}
	return profile, password, nil
}

// FormatDSN builds a clean, password-free DSN string for display or clipboard copy.
func FormatDSN(p store.DatabaseProfile) string {
	eng := NormalizeEngine(p.Engine)
	if eng == EngineSQLite {
		return p.File
	}
	host := p.Host
	if host == "" {
		host = "localhost"
	}
	port := p.Port
	if port == 0 {
		port = eng.DefaultPort()
	}
	hostPort := host
	if port > 0 {
		hostPort = net.JoinHostPort(host, strconv.Itoa(port))
	}
	var scheme string
	switch eng {
	case EnginePostgres:
		scheme = "postgresql"
	case EngineMySQL, EngineMariaDB:
		scheme = "mysql"
	case EngineMSSQL:
		scheme = "sqlserver"
	case EngineClickHouse:
		if p.TLSMode == string(TLSRequired) || p.TLSMode == string(TLSVerifyCA) {
			scheme = "https"
		} else {
			scheme = "http"
		}
	case EngineRedis:
		if p.TLSMode == string(TLSRequired) || p.TLSMode == string(TLSVerifyCA) {
			scheme = "rediss"
		} else {
			scheme = "redis"
		}
	case EngineMongo:
		scheme = "mongodb"
	case EngineElastic, EngineOpenSearch, EngineMeilisearch:
		if p.TLSMode == string(TLSRequired) || p.TLSMode == string(TLSVerifyCA) {
			scheme = "https"
		} else {
			scheme = "http"
		}
	default:
		return hostPort
	}
	u := url.URL{
		Scheme: scheme,
		Host:   hostPort,
	}
	if p.User != "" {
		u.User = url.User(p.User)
	}
	if eng == EngineRedis {
		if p.RedisDB > 0 {
			u.Path = "/" + strconv.Itoa(p.RedisDB)
		}
	} else if p.DBName != "" {
		u.Path = "/" + p.DBName
	}
	return u.String()
}
