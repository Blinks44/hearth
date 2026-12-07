package projects

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectDatabases(t *testing.T) {
	dir := t.TempDir()
	compose := `services:
  pg:
    image: postgres:16
    ports: ["127.0.0.1:5433:5432", "5432", "${PORT}:5432"]
    environment:
      POSTGRES_PASSWORD: compose-secret
  cache:
    image: redis:7
    ports:
      - target: 6379
        published: "6380"
        protocol: tcp
  exporter:
    image: postgres-exporter:latest
`
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(compose), 0600); err != nil {
		t.Fatal(err)
	}
	env := "DATABASE_URL=postgres://user:env-secret@localhost:5433/db?token=secret\nREDIS_URL=redis://user:pass@remote.example:6379\nAPI_URL=https://localhost:443\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(env), 0600); err != nil {
		t.Fatal(err)
	}
	p := Read(dir)
	if len(p.Errs) > 0 || len(p.Databases) != 3 {
		t.Fatalf("%+v errs=%v", p.Databases, p.Errs)
	}
	if p.Databases[0].Service != "cache" || strings.Join(p.Databases[0].Ports, ",") != "6380" || strings.Join(p.Databases[1].Ports, ",") != "5433" {
		t.Fatal(p.Databases)
	}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"compose-secret", "env-secret", "remote.example", "token=secret"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("leaked %s", secret)
		}
	}
}

func TestComposeDatabasePorts(t *testing.T) {
	for _, tc := range []struct{ name, ports, want string }{{"udp", `["5432:5432/udp"]`, ""}, {"long udp", `[{target: 5432, published: 5433, protocol: udp}]`, ""}, {"range", `["5432-5433:5432-5433"]`, ""}, {"ipv6", `["[::1]:5433:5432"]`, "5433"}, {"both loopbacks", `["127.0.0.1:5433:5432", "[::1]:5433:5432"]`, "5433"}, {"ephemeral", `[5432]`, ""}} {
		t.Run(tc.name, func(t *testing.T) {
			refs, err := composeDatabases([]byte("services:\n  db:\n    image: postgres:16\n    ports: " + tc.ports))
			if err != nil || len(refs) != 1 || strings.Join(refs[0].Ports, ",") != tc.want {
				t.Fatalf("%+v %v", refs, err)
			}
		})
	}
}

func TestEnvDatabases(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{"MONGO_URL=mongodb://app:secret@127.0.0.1/app", "MongoDB 27017"},
		{"MONGO_URL=mongodb+srv://app:secret@cluster.example/app", ""},
		{"DATABASE_URL=sqlserver://localhost:1434;database=app;user=sa;password=secret", "SQL Server 1434"},
		{"DATABASE_URL=sqlserver://localhost;database=app", "SQL Server 1433"},
		{"export DATABASE_URL=\"postgres://app:pass@localhost:5435/db\" # local pg", "PostgreSQL 5435"},
		{"REDIS_URL='redis://127.0.0.1:6381/0' # cache", "Redis 6381"},
	} {
		refs := envDatabases(tc.line)
		got := ""
		if len(refs) == 1 {
			got = refs[0].Kind + " " + strings.Join(refs[0].Ports, ",")
		}
		if got != tc.want {
			t.Errorf("%s: %q, want %q", tc.line, got, tc.want)
		}
	}
}

func TestReadDatabasesIgnoresEmptyEnvAndDirs(t *testing.T) {
	t.Run("env without db urls not in Files", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("APP_ENV=dev\nAPI_URL=https://example.com\n"), 0600); err != nil {
			t.Fatal(err)
		}
		p := Read(dir)
		if len(p.Errs) != 0 || len(p.Databases) != 0 || len(p.Files) != 0 {
			t.Fatalf("got files=%q dbs=%+v errs=%v", p.Files, p.Databases, p.Errs)
		}
	})
	t.Run("directory named .env or compose.yaml skipped", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, ".env"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(dir, "compose.yaml"), 0755); err != nil {
			t.Fatal(err)
		}
		p := Read(dir)
		if len(p.Errs) != 0 || len(p.Databases) != 0 || len(p.Files) != 0 {
			t.Fatalf("got files=%q dbs=%+v errs=%v", p.Files, p.Databases, p.Errs)
		}
	})
}

func TestReadExtraComposeFiles(t *testing.T) {
	dir := t.TempDir()
	base := "services:\n  db:\n    image: postgres:16\n    ports: [\"5432:5432\"]\n"
	dev := "services:\n  cache:\n    image: redis:7\n    ports: [\"6379:6379\"]\n"
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(base), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.dev.yaml"), []byte(dev), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.override.yaml"), []byte("services: {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "random.yaml"), []byte("foo: bar\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := Read(dir)
	if len(p.Errs) != 0 {
		t.Fatalf("unexpected errs: %v", p.Errs)
	}
	for _, want := range []string{"compose.yaml", "compose.dev.yaml", "compose.override.yaml"} {
		if !strings.Contains(strings.Join(p.Files, ","), want) {
			t.Errorf("missing %q in Files=%v", want, p.Files)
		}
	}
	if strings.Contains(strings.Join(p.Files, ","), "random.yaml") {
		t.Errorf("random.yaml should not be treated as compose file: %v", p.Files)
	}
	if len(p.Databases) != 2 {
		t.Fatalf("expected 2 databases across compose.yaml and compose.dev.yaml, got %+v", p.Databases)
	}
	if !IsComposeFile("docker-compose.prod.yml") || IsComposeFile("notes.yml") {
		t.Fatalf("IsComposeFile mismatch")
	}
	if !IsComposeOverride("compose.override.yaml") || IsComposeOverride("compose.dev.yaml") {
		t.Fatalf("IsComposeOverride mismatch")
	}
}

func TestReadSQLiteFiles(t *testing.T) {
	dir := t.TempDir()
	valid := append([]byte("SQLite format 3\x00"), make([]byte, 128)...)
	for _, rel := range []string{"prisma/dev.db", "data/notes.sqlite3"} {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, valid, 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Non-SQLite .db file (e.g., Thumbs.db) must be rejected by header check.
	if err := os.WriteFile(filepath.Join(dir, "Thumbs.db"), []byte("not a sqlite database file at all"), 0600); err != nil {
		t.Fatal(err)
	}
	// SQLite files inside dependency/store caches must be skipped.
	for _, skipped := range []string{
		filepath.Join(dir, "node_modules", "pkg", "cache.sqlite"),
		filepath.Join(dir, ".pnpm-store", "v11", "index.db"),
	} {
		if err := os.MkdirAll(filepath.Dir(skipped), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(skipped, valid, 0600); err != nil {
			t.Fatal(err)
		}
	}

	p := Read(dir)
	if len(p.SQLiteFiles) != 2 {
		t.Fatalf("expected 2 verified SQLite files, got %+v", p.SQLiteFiles)
	}
	if p.SQLiteFiles[0].RelPath != "data/notes.sqlite3" || p.SQLiteFiles[1].RelPath != "prisma/dev.db" {
		t.Fatalf("unexpected SQLiteFiles order/paths: %+v", p.SQLiteFiles)
	}
	if p.SQLiteFiles[0].Size != int64(len(valid)) {
		t.Fatalf("unexpected size %d, want %d", p.SQLiteFiles[0].Size, len(valid))
	}
}
