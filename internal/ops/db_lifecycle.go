package ops

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/internal/store"
)

var validDBNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,62}$`)

// ValidDatabaseName reports whether name is a safe database identifier.
func ValidDatabaseName(name string) bool {
	return validDBNameRe.MatchString(name)
}

// BackupFormat chooses the output format for BackupDatabasePlan.
type BackupFormat string

const (
	BackupFormatCustom BackupFormat = "custom" // pg_dump -Fc (.dump)
	BackupFormatSQL    BackupFormat = "sql"    // plain .sql
	BackupFormatSQLite BackupFormat = "sqlite" // VACUUM INTO (.sqlite)
)

// BackupScope controls whether schema, data, or both are exported.
type BackupScope string

const (
	BackupScopeAll        BackupScope = "all"
	BackupScopeSchemaOnly BackupScope = "schema"
	BackupScopeDataOnly   BackupScope = "data"
)

// BackupOptions configures a database backup or restore plan.
type BackupOptions struct {
	Profile  store.DatabaseProfile
	Password string
	Database string // overrides Profile.DBName when non-empty
	Format   BackupFormat
	Scope    BackupScope
	Path     string
}

// CreateDatabasePlan builds a confirmed plan that creates a new database on
// PostgreSQL or MySQL/MariaDB.
func CreateDatabasePlan(profile store.DatabaseProfile, creds dbview.Credentials, dbName string) (Plan, error) {
	eng := dbview.NormalizeEngine(profile.Engine)
	if eng != dbview.EnginePostgres && eng != dbview.EngineMySQL && eng != dbview.EngineMariaDB {
		return Plan{}, fmt.Errorf("create database is supported for PostgreSQL, MySQL, and MariaDB")
	}
	dbName = strings.TrimSpace(dbName)
	if !ValidDatabaseName(dbName) {
		return Plan{}, fmt.Errorf("invalid database name %q (use letters, digits, _ or -)", dbName)
	}
	sqlStmt := "CREATE DATABASE " + dbview.QuoteIdent(eng, dbName)
	if eng == dbview.EngineMySQL || eng == dbview.EngineMariaDB {
		sqlStmt += " CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"
	}
	return Plan{
		Title:  fmt.Sprintf("Create database %s", dbName),
		Why:    fmt.Sprintf("Create a new database %q on %s.", dbName, profile.Name),
		Action: fmt.Sprintf("Create %s", dbName),
		Changes: []string{
			fmt.Sprintf("Create database %s on %s", dbName, profile.Name),
		},
		Steps: []Step{{
			Runs:    []string{"sql:", sqlStmt},
			Timeout: 30 * time.Second,
			Action: func(ctx context.Context, logf func(string, ...any)) error {
				p := profile
				p.ReadOnly = false
				if eng == dbview.EnginePostgres && p.DBName == "" {
					p.DBName = "postgres"
				}
				sess, err := dbview.Open(ctx, p, creds)
				if err != nil {
					return err
				}
				defer func() { _ = sess.Close() }()
				sqlSess, ok := sess.(dbview.SQLSession)
				if !ok {
					return fmt.Errorf("engine %s does not support SQL", eng)
				}
				sqlSess.SetReadOnly(false)
				logf("Executing: %s", sqlStmt)
				if _, err := sqlSess.RunQuery(ctx, sqlStmt, false); err != nil {
					return err
				}
				logf("Database %s created.", dbName)
				return nil
			},
		}},
	}, nil
}

// DropDatabasePlan builds a confirmed destructive plan that drops dbName.
func DropDatabasePlan(profile store.DatabaseProfile, creds dbview.Credentials, dbName string) (Plan, error) {
	eng := dbview.NormalizeEngine(profile.Engine)
	if eng != dbview.EnginePostgres && eng != dbview.EngineMySQL && eng != dbview.EngineMariaDB {
		return Plan{}, fmt.Errorf("drop database is supported for PostgreSQL, MySQL, and MariaDB")
	}
	dbName = strings.TrimSpace(dbName)
	if !ValidDatabaseName(dbName) {
		return Plan{}, fmt.Errorf("invalid database name %q", dbName)
	}
	if dbName == "postgres" || dbName == "mysql" || dbName == "information_schema" || dbName == "performance_schema" || dbName == "sys" {
		return Plan{}, fmt.Errorf("refusing to drop system database %q", dbName)
	}
	sqlStmt := "DROP DATABASE " + dbview.QuoteIdent(eng, dbName)
	return Plan{
		Title:  fmt.Sprintf("Drop database %s", dbName),
		Why:    fmt.Sprintf("Permanently remove database %q and all its tables from %s.", dbName, profile.Name),
		Action: fmt.Sprintf("Drop %s", dbName),
		Notes: []Note{{
			Title: "Irreversible action",
			Text:  fmt.Sprintf("All tables and data in %q will be deleted permanently. Make a backup first if you might need this data.", dbName),
			Tag:   "destructive",
		}},
		Changes: []string{
			fmt.Sprintf("Drop database %s on %s", dbName, profile.Name),
		},
		Steps: []Step{{
			Runs:    []string{"sql:", sqlStmt},
			Timeout: 30 * time.Second,
			Action: func(ctx context.Context, logf func(string, ...any)) error {
				p := profile
				p.ReadOnly = false
				// Connect to maintenance DB when dropping the currently selected PG database.
				if eng == dbview.EnginePostgres && p.DBName == dbName {
					p.DBName = "postgres"
				} else if (eng == dbview.EngineMySQL || eng == dbview.EngineMariaDB) && p.DBName == dbName {
					p.DBName = ""
				}
				sess, err := dbview.Open(ctx, p, creds)
				if err != nil {
					return err
				}
				defer func() { _ = sess.Close() }()
				sqlSess, ok := sess.(dbview.SQLSession)
				if !ok {
					return fmt.Errorf("engine %s does not support SQL", eng)
				}
				sqlSess.SetReadOnly(false)
				logf("Executing: %s", sqlStmt)
				if _, err := sqlSess.RunQuery(ctx, sqlStmt, false); err != nil {
					return err
				}
				logf("Database %s dropped.", dbName)
				return nil
			},
		}},
	}, nil
}

// FlushRedisDBPlan builds a confirmed destructive plan for Redis FLUSHDB.
func FlushRedisDBPlan(profile store.DatabaseProfile, creds dbview.Credentials) (Plan, error) {
	if dbview.NormalizeEngine(profile.Engine) != dbview.EngineRedis {
		return Plan{}, fmt.Errorf("FLUSHDB is only supported for Redis/Valkey")
	}
	label := fmt.Sprintf("db%d", profile.RedisDB)
	return Plan{
		Title:  fmt.Sprintf("Flush Redis %s", label),
		Why:    fmt.Sprintf("Delete all keys in %s on %s.", label, profile.Name),
		Action: "FlushDB",
		Notes: []Note{{
			Title: "Irreversible action",
			Text:  fmt.Sprintf("Every key in Redis %s will be removed immediately.", label),
			Tag:   "FLUSHDB",
		}},
		Changes: []string{
			fmt.Sprintf("FLUSHDB on %s (%s)", profile.Name, label),
		},
		Steps: []Step{{
			Runs:    []string{"redis:", "FLUSHDB", label},
			Timeout: 30 * time.Second,
			Action: func(ctx context.Context, logf func(string, ...any)) error {
				p := profile
				p.ReadOnly = false
				sess, err := dbview.Open(ctx, p, creds)
				if err != nil {
					return err
				}
				defer func() { _ = sess.Close() }()
				rs, ok := sess.(dbview.RedisSession)
				if !ok {
					return fmt.Errorf("expected Redis session")
				}
				rs.SetReadOnly(false)
				logf("Executing FLUSHDB on %s...", label)
				if err := rs.FlushDB(ctx); err != nil {
					return err
				}
				logf("Redis %s flushed.", label)
				return nil
			},
		}},
	}, nil
}

// BackupDatabasePlan builds a confirmed ops.Plan for pg_dump, mysqldump, or
// SQLite online backup (VACUUM INTO). Passwords are passed strictly via step.Env
// and never appear in argv or logs.
func BackupDatabasePlan(opts BackupOptions) (Plan, error) {
	eng := dbview.NormalizeEngine(opts.Profile.Engine)
	outPath := strings.TrimSpace(opts.Path)
	if outPath == "" {
		return Plan{}, fmt.Errorf("backup destination path is required")
	}
	if strings.HasPrefix(outPath, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			outPath = filepath.Join(home, outPath[2:])
		}
	}
	dbName := strings.TrimSpace(opts.Database)
	if dbName == "" {
		dbName = opts.Profile.DBName
	}

	switch eng {
	case dbview.EngineSQLite:
		src := strings.TrimSpace(opts.Profile.File)
		if src == "" {
			return Plan{}, fmt.Errorf("SQLite source file is empty")
		}
		return Plan{
			Title:  fmt.Sprintf("Backup SQLite %s", filepath.Base(src)),
			Why:    fmt.Sprintf("Create an online snapshot of %s using SQLite VACUUM INTO.", filepath.Base(src)),
			Action: "Create backup",
			Changes: []string{
				fmt.Sprintf("Write SQLite backup to %s", outPath),
			},
			Steps: []Step{{
				Runs:    []string{"sqlite", "VACUUM INTO", outPath},
				Timeout: 10 * time.Minute,
				Action: func(ctx context.Context, logf func(string, ...any)) error {
					if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
						return err
					}
					if _, err := os.Stat(outPath); err == nil {
						return fmt.Errorf("destination file already exists: %s", outPath)
					}
					db, err := sql.Open("sqlite", src+"?_pragma=busy_timeout(5000)")
					if err != nil {
						return err
					}
					defer func() { _ = db.Close() }()
					logf("Running VACUUM INTO %s ...", outPath)
					escaped := strings.ReplaceAll(outPath, "'", "''")
					if _, err := db.ExecContext(ctx, "VACUUM INTO '"+escaped+"'"); err != nil {
						return fmt.Errorf("SQLite VACUUM INTO: %w", err)
					}
					logf("Backup written to %s", outPath)
					return nil
				},
			}},
		}, nil

	case dbview.EnginePostgres:
		if dbName == "" {
			return Plan{}, fmt.Errorf("database name is required for pg_dump")
		}
		host := opts.Profile.Host
		if host == "" {
			host = "127.0.0.1"
		}
		port := opts.Profile.Port
		if port <= 0 {
			port = 5432
		}
		argv := []string{"pg_dump", "-h", host, "-p", strconv.Itoa(port)}
		if opts.Profile.User != "" {
			argv = append(argv, "-U", opts.Profile.User)
		}
		if opts.Format == BackupFormatSQL {
			argv = append(argv, "-Fp")
		} else {
			argv = append(argv, "-Fc")
		}
		switch opts.Scope {
		case BackupScopeSchemaOnly:
			argv = append(argv, "--schema-only")
		case BackupScopeDataOnly:
			argv = append(argv, "--data-only")
		}
		argv = append(argv, "-f", outPath, dbName)
		var env []string
		if opts.Password != "" {
			env = append(env, "PGPASSWORD="+opts.Password)
		}
		return Plan{
			Title:  fmt.Sprintf("Backup %s", dbName),
			Why:    fmt.Sprintf("Dump PostgreSQL database %q to %s via pg_dump.", dbName, outPath),
			Action: "Create backup",
			Notes: []Note{{
				Title: "Credentials safety",
				Text:  "Password is passed via PGPASSWORD environment variable only and never appears in command arguments or logs.",
				Tag:   "PGPASSWORD",
			}},
			Changes: []string{fmt.Sprintf("Write backup file %s", outPath)},
			Steps: []Step{
				{Mkdir: filepath.Dir(outPath)},
				{Argv: argv, Env: env, Timeout: 15 * time.Minute},
			},
		}, nil

	case dbview.EngineMySQL, dbview.EngineMariaDB:
		if dbName == "" {
			return Plan{}, fmt.Errorf("database name is required for mysqldump")
		}
		host := opts.Profile.Host
		if host == "" {
			host = "127.0.0.1"
		}
		port := opts.Profile.Port
		if port <= 0 {
			port = 3306
		}
		argv := []string{"mysqldump", "-h", host, "-P", strconv.Itoa(port), "--single-transaction"}
		if opts.Profile.User != "" {
			argv = append(argv, "-u", opts.Profile.User)
		}
		switch opts.Scope {
		case BackupScopeSchemaOnly:
			argv = append(argv, "--no-data")
		case BackupScopeDataOnly:
			argv = append(argv, "--no-create-info")
		}
		argv = append(argv, "--result-file="+outPath, dbName)
		var env []string
		if opts.Password != "" {
			env = append(env, "MYSQL_PWD="+opts.Password)
		}
		return Plan{
			Title:  fmt.Sprintf("Backup %s", dbName),
			Why:    fmt.Sprintf("Dump %s database %q to %s via mysqldump.", eng.DisplayName(), dbName, outPath),
			Action: "Create backup",
			Notes: []Note{{
				Title: "Credentials safety",
				Text:  "Password is passed via MYSQL_PWD environment variable only and never appears in command arguments or logs.",
				Tag:   "MYSQL_PWD",
			}},
			Changes: []string{fmt.Sprintf("Write backup file %s", outPath)},
			Steps: []Step{
				{Mkdir: filepath.Dir(outPath)},
				{Argv: argv, Env: env, Timeout: 15 * time.Minute},
			},
		}, nil

	default:
		return Plan{}, fmt.Errorf("backup is supported for PostgreSQL, MySQL/MariaDB, and SQLite")
	}
}

// RestoreDatabasePlan builds a confirmed plan that restores a database from a
// backup file with an explicit overwrite warning.
func RestoreDatabasePlan(opts BackupOptions) (Plan, error) {
	eng := dbview.NormalizeEngine(opts.Profile.Engine)
	inPath := strings.TrimSpace(opts.Path)
	if inPath == "" {
		return Plan{}, fmt.Errorf("backup file path is required")
	}
	if strings.HasPrefix(inPath, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			inPath = filepath.Join(home, inPath[2:])
		}
	}
	dbName := strings.TrimSpace(opts.Database)
	if dbName == "" {
		dbName = opts.Profile.DBName
	}

	overwriteNote := Note{
		Title: "Existing data may be overwritten",
		Text:  "Restoring a dump modifies or replaces existing objects and rows in the target database.",
		Tag:   "restore",
	}

	switch eng {
	case dbview.EngineSQLite:
		dst := strings.TrimSpace(opts.Profile.File)
		if dst == "" {
			return Plan{}, fmt.Errorf("SQLite target file is empty")
		}
		return Plan{
			Title:  fmt.Sprintf("Restore SQLite %s", filepath.Base(dst)),
			Why:    fmt.Sprintf("Replace %s with backup %s (keeping a .bak safety copy first).", filepath.Base(dst), filepath.Base(inPath)),
			Action: "Restore backup",
			Notes:  []Note{overwriteNote},
			Changes: []string{
				fmt.Sprintf("Save current copy to %s.bak", dst),
				fmt.Sprintf("Restore %s from %s", dst, inPath),
			},
			Steps: []Step{{
				Runs:    []string{"sqlite", "restore", inPath, "->", dst},
				Timeout: 5 * time.Minute,
				Action: func(_ context.Context, logf func(string, ...any)) error {
					if _, err := os.Stat(inPath); err != nil {
						return fmt.Errorf("source backup not found: %w", err)
					}
					bak := dst + ".bak"
					if _, err := os.Stat(dst); err == nil {
						logf("Creating safety copy %s", bak)
						if err := copyFileContents(dst, bak); err != nil {
							return fmt.Errorf("backup existing file: %w", err)
						}
					}
					logf("Restoring %s -> %s", inPath, dst)
					if err := copyFileContents(inPath, dst); err != nil {
						return fmt.Errorf("restore SQLite file: %w", err)
					}
					logf("SQLite database restored.")
					return nil
				},
			}},
		}, nil

	case dbview.EnginePostgres:
		if dbName == "" {
			return Plan{}, fmt.Errorf("target database name is required")
		}
		host := opts.Profile.Host
		if host == "" {
			host = "127.0.0.1"
		}
		port := opts.Profile.Port
		if port <= 0 {
			port = 5432
		}
		var argv []string
		if strings.HasSuffix(strings.ToLower(inPath), ".sql") {
			argv = []string{"psql", "-v", "ON_ERROR_STOP=1", "-h", host, "-p", strconv.Itoa(port)}
			if opts.Profile.User != "" {
				argv = append(argv, "-U", opts.Profile.User)
			}
			argv = append(argv, "-d", dbName, "-f", inPath)
		} else {
			argv = []string{"pg_restore", "--clean", "--if-exists", "-h", host, "-p", strconv.Itoa(port)}
			if opts.Profile.User != "" {
				argv = append(argv, "-U", opts.Profile.User)
			}
			argv = append(argv, "-d", dbName, inPath)
		}
		var env []string
		if opts.Password != "" {
			env = append(env, "PGPASSWORD="+opts.Password)
		}
		return Plan{
			Title:   fmt.Sprintf("Restore %s", dbName),
			Why:     fmt.Sprintf("Restore PostgreSQL database %q from %s.", dbName, filepath.Base(inPath)),
			Action:  "Restore backup",
			Notes:   []Note{overwriteNote},
			Changes: []string{fmt.Sprintf("Restore %s into database %s", inPath, dbName)},
			Steps:   []Step{{Argv: argv, Env: env, Timeout: 20 * time.Minute}},
		}, nil

	case dbview.EngineMySQL, dbview.EngineMariaDB:
		if dbName == "" {
			return Plan{}, fmt.Errorf("target database name is required")
		}
		host := opts.Profile.Host
		if host == "" {
			host = "127.0.0.1"
		}
		port := opts.Profile.Port
		if port <= 0 {
			port = 3306
		}
		argv := []string{"mysql", "-h", host, "-P", strconv.Itoa(port)}
		if opts.Profile.User != "" {
			argv = append(argv, "-u", opts.Profile.User)
		}
		argv = append(argv, dbName, "-e", "SOURCE "+inPath)
		var env []string
		if opts.Password != "" {
			env = append(env, "MYSQL_PWD="+opts.Password)
		}
		return Plan{
			Title:   fmt.Sprintf("Restore %s", dbName),
			Why:     fmt.Sprintf("Restore %s database %q from %s.", eng.DisplayName(), dbName, filepath.Base(inPath)),
			Action:  "Restore backup",
			Notes:   []Note{overwriteNote},
			Changes: []string{fmt.Sprintf("Restore %s into database %s", inPath, dbName)},
			Steps:   []Step{{Argv: argv, Env: env, Timeout: 20 * time.Minute}},
		}, nil

	default:
		return Plan{}, fmt.Errorf("restore is supported for PostgreSQL, MySQL/MariaDB, and SQLite")
	}
}

func copyFileContents(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
