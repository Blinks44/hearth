package projects

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
	"go.yaml.in/yaml/v3"

	"github.com/Blinks44/hearth/internal/inventory"
)

// DatabaseReference keeps only a local database's kind and literal host ports.
// Connection strings, credentials and container environment never leave the reader.
type DatabaseReference struct {
	Kind, Service, File string
	Ports               []string
}

// SQLiteFile is a verified SQLite 3 database file discovered inside a project folder.
type SQLiteFile struct {
	Path    string
	RelPath string
	Size    int64
}

var sqliteMagic = []byte("SQLite format 3\x00")

var sqliteSkipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "target": true,
	"dist": true, "build": true, ".next": true, ".nuxt": true,
	".venv": true, "venv": true, "__pycache__": true, ".cache": true,
	".idea": true, ".vscode": true, ".gradle": true, "Pods": true,
	"DerivedData": true, "bin": true, "obj": true, ".terraform": true,
	".pnpm-store": true, ".yarn": true, ".turbo": true,
	".svelte-kit": true, ".parcel-cache": true, ".vite": true,
}

func readDatabases(p *Project) {
	readSQLiteFiles(p)
	seen := map[string]bool{}
	var composeFiles []string
	for _, file := range []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"} {
		seen[file] = true
		composeFiles = append(composeFiles, file)
	}
	for _, file := range p.Files {
		if IsComposeFile(file) && !seen[file] {
			seen[file] = true
			composeFiles = append(composeFiles, file)
		}
	}
	for _, file := range composeFiles {
		full := filepath.Join(p.Dir, file)
		info, err := os.Stat(full)
		if os.IsNotExist(err) || (err == nil && info.IsDir()) {
			continue
		}
		if err != nil {
			p.Errs = append(p.Errs, fmt.Errorf("read %s: %w", file, err))
			continue
		}
		data, err := os.ReadFile(full)
		if err != nil {
			p.Errs = append(p.Errs, fmt.Errorf("read %s: %w", file, err))
			continue
		}
		refs, err := composeDatabases(data)
		if err != nil {
			p.Errs = append(p.Errs, fmt.Errorf("read %s: invalid database configuration", file))
			continue
		}
		for _, ref := range refs {
			ref.File = file
			p.Databases = append(p.Databases, ref)
		}
	}
	envPath := filepath.Join(p.Dir, ".env")
	info, err := os.Stat(envPath)
	if os.IsNotExist(err) || (err == nil && info.IsDir()) {
		return
	}
	if err != nil {
		p.Errs = append(p.Errs, fmt.Errorf("read .env: %w", err))
		return
	}
	data, err := os.ReadFile(envPath)
	if err != nil {
		p.Errs = append(p.Errs, fmt.Errorf("read .env: %w", err))
		return
	}
	refs := envDatabases(string(data))
	clear(data)
	if len(refs) > 0 {
		p.Files = append(p.Files, ".env")
		p.Databases = append(p.Databases, refs...)
	}
}

func readSQLiteFiles(p *Project) {
	if p.Dir == "" {
		return
	}
	const (
		maxDepth   = 5
		maxEntries = 2000
		maxFound   = 25
	)
	entries := 0
	var out []SQLiteFile
	_ = filepath.WalkDir(p.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if path == p.Dir {
			return nil
		}
		entries++
		if entries > maxEntries || len(out) >= maxFound {
			return fs.SkipAll
		}
		rel, err := filepath.Rel(p.Dir, path)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		depth := strings.Count(relSlash, "/")
		if d.IsDir() {
			if depth >= maxDepth || sqliteSkipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if !hasSQLiteExt(d.Name()) {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() < int64(len(sqliteMagic)) {
			return nil
		}
		if !isSQLiteFile(path) {
			return nil
		}
		out = append(out, SQLiteFile{
			Path:    path,
			RelPath: relSlash,
			Size:    info.Size(),
		})
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].RelPath < out[j].RelPath })
	p.SQLiteFiles = out
}

func hasSQLiteExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".sqlite", ".sqlite3", ".db", ".db3", ".s3db":
		return true
	}
	return false
}

func isSQLiteFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close() //nolint:errcheck // read-only header check
	var hdr [16]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return false
	}
	return bytes.Equal(hdr[:], sqliteMagic)
}

func composeDatabases(data []byte) ([]DatabaseReference, error) {
	var cfg struct {
		Services map[string]struct {
			Image string
			Ports []any
		}
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(cfg.Services))
	for name := range cfg.Services {
		names = append(names, name)
	}
	sort.Strings(names)
	var out []DatabaseReference
	for _, name := range names {
		service := cfg.Services[name]
		kind := inventory.DatabaseKind(service.Image)
		if kind == "" {
			continue
		}
		ref := DatabaseReference{Kind: kind, Service: name}
		for _, raw := range service.Ports {
			var port string
			switch v := raw.(type) {
			case string:
				// Bare target ports request an ephemeral host port; do not guess it.
				v = strings.TrimSuffix(v, "/tcp")
				if strings.Contains(v, "/") {
					continue
				}
				parts := strings.Split(v, ":")
				if len(parts) > 1 {
					port = parts[len(parts)-2]
				}
			case map[string]any:
				if protocol, ok := v["protocol"]; ok && protocol != "tcp" {
					continue
				}
				if published, ok := v["published"]; ok {
					port = fmt.Sprint(published)
				}
			}
			// Compose often binds one port on 127.0.0.1 and on [::1].
			if validDatabasePort(port) && !slices.Contains(ref.Ports, port) {
				ref.Ports = append(ref.Ports, port)
			}
		}
		out = append(out, ref)
	}
	return out, nil
}

func envDatabases(data string) []DatabaseReference {
	trimmed := strings.TrimPrefix(data, "\ufeff")
	var out []DatabaseReference
	if parsed, err := godotenv.Unmarshal(trimmed); err == nil {
		for _, key := range slices.Sorted(maps.Keys(parsed)) {
			if !strings.HasSuffix(strings.ToUpper(strings.TrimSpace(key)), "URL") {
				continue
			}
			if ref, ok := parseDatabaseEnvURL(parsed[key]); ok {
				out = append(out, ref)
			}
		}
		clear(parsed)
		return out
	}
	sc := bufio.NewScanner(strings.NewReader(trimmed))
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(sc.Text()), "export "))
		if strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || !strings.HasSuffix(strings.ToUpper(strings.TrimSpace(key)), "URL") {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		if ref, ok := parseDatabaseEnvURL(value); ok {
			out = append(out, ref)
		}
	}
	return out
}

func parseDatabaseEnvURL(value string) (DatabaseReference, bool) {
	// Prisma's sqlserver://localhost:1433;database=app;user=sa keeps
	// its settings after the first semicolon.
	value, _, _ = strings.Cut(strings.TrimSpace(value), ";")
	u, err := url.Parse(value)
	if err != nil {
		return DatabaseReference{}, false
	}
	kind, port := "", ""
	switch u.Scheme {
	case "postgres", "postgresql":
		kind, port = "PostgreSQL", "5432"
	case "mysql":
		kind, port = "MySQL", "3306"
	case "redis", "rediss":
		kind, port = "Redis", "6379"
	case "mongodb":
		kind, port = "MongoDB", "27017"
	case "sqlserver", "mssql":
		kind, port = "SQL Server", "1433"
	default:
		return DatabaseReference{}, false
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return DatabaseReference{}, false
	}
	if u.Port() != "" {
		port = u.Port()
	}
	if !validDatabasePort(port) {
		return DatabaseReference{}, false
	}
	return DatabaseReference{Kind: kind, File: ".env", Ports: []string{port}}, true
}

func validDatabasePort(port string) bool {
	n, err := strconv.Atoi(port)
	return err == nil && n > 0 && n <= 65535
}
