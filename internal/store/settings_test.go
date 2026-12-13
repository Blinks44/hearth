package store

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSettingsRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "userData") // not made yet
	got, err := LoadSettings(dir)
	if err != nil || !reflect.DeepEqual(got, DefaultSettings()) {
		t.Fatalf("no file: %+v, %v; want the defaults", got, err)
	}
	shop, admin := filepath.Join(dir, "shop"), filepath.Join(dir, "admin")
	want := Settings{
		Format: settingsFormat, Theme: "dark", VersionLists: false,
		StartHidden: true, CleanupStaleDays: 60, CleanupMinMB: 50,
		CleanupExclude:      []string{"/Users/me/archive"},
		OverviewPinnedTools: []string{"docker", "node"},
		UpdatesPinned:       []string{"tool:node@22", "pkg:brew:ripgrep"},
		UpdatesIgnored:      []string{"tool:go@1.27.5"},
		LocalDomainZone:     "test",
		LocalProxyStandard:  true,
		LocalDomainRoutes: []LocalDomainRoute{
			{ProjectPath: shop, Slug: "shop", Enabled: true, TargetKind: "script", TargetName: "dev"},
			{ProjectPath: admin, Slug: "admin", Enabled: false, TargetKind: "port", TargetPort: 3001},
		},
		ProjectWorkspaces: []ProjectWorkspace{
			{
				ProjectPath:        shop,
				DBService:          "postgresql@16",
				DBSource:           "brew",
				ComposeEnabled:     true,
				ComposeProfile:     "dev",
				WaitPorts:          []int{5432, 6379},
				WaitTimeoutSec:     30,
				Scripts:            []string{"dev", "worker"},
				LocalDomainEnabled: true,
			},
		},
		Projects: []Project{{Path: shop, Kube: &KubeLink{Context: "kind-shop", Namespace: "shop"}}, {Path: admin}},
		DBPinnedTables: map[string][]string{
			"staging-planeta/planetadb_test": {"users", "orders"},
		},
		DBSQLHistory: map[string][]string{
			"staging-planeta/planetadb_test": {"SELECT * FROM users LIMIT 10;"},
		},
	}
	for range 2 { // the second save replaces the first
		if err := SaveSettings(dir, want); err != nil {
			t.Fatal(err)
		}
	}
	if got, err = LoadSettings(dir); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("dir holds %d files, want the settings alone", len(entries))
	}
}

func TestLoadSettings(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		want    Settings
		wantErr string // the file is then moved aside
	}{
		{
			name: "missing fields keep the defaults",
			file: `{"format": 1, "projects": [{"path": "/p"}]}`,
			want: Settings{Format: 1, Theme: "system", VersionLists: true, Projects: []Project{{Path: filepath.FromSlash("/p")}}},
		},
		{
			name: "older format",
			file: `{"theme": "light"}`,
			want: Settings{Format: 1, Theme: "light", VersionLists: true},
		},
		{
			name: "byte order mark",
			file: "\ufeff" + `{"format": 1, "theme": "dark"}`,
			want: Settings{Format: 1, Theme: "dark", VersionLists: true},
		},
		{
			name:    "broken",
			file:    `{"theme": "light",`,
			want:    DefaultSettings(),
			wantErr: "unexpected end of JSON input",
		},
		{
			name:    "newer format",
			file:    `{"format": 2, "theme": "light"}`,
			want:    DefaultSettings(),
			wantErr: "format 2 is newer than 1",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, settingsFile)
			if err := os.WriteFile(path, []byte(tt.file), 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := LoadSettings(dir)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
			if tt.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err %v, want one with %q", err, tt.wantErr)
			}
			if kept, _ := os.ReadFile(path + ".bad"); string(kept) != tt.file {
				t.Errorf("settings.json.bad holds %q, want the old file", kept)
			}
			// Saving now does not lose the old file.
			if err := SaveSettings(dir, got); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(path + ".bad"); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestHearthMCPSettings(t *testing.T) {
	var cfg HearthMCPSettings
	if !cfg.IsEnabled() || !cfg.DockerEnabled() || !cfg.KubernetesEnabled() || cfg.EnabledCount() != 6 {
		t.Fatalf("unexpected defaults: enabled=%v docker=%v kube=%v count=%d", cfg.IsEnabled(), cfg.DockerEnabled(), cfg.KubernetesEnabled(), cfg.EnabledCount())
	}
	cfg.SetDocker(false)
	cfg.SetKubernetes(false)
	if cfg.DockerEnabled() || cfg.KubernetesEnabled() || cfg.EnabledCount() != 4 {
		t.Fatalf("unexpected toggled state: docker=%v kube=%v count=%d", cfg.DockerEnabled(), cfg.KubernetesEnabled(), cfg.EnabledCount())
	}

	cfg.SetKubeContextAllowed("corp-staging", true)
	cfg.SetKubeContextAllowed("corp-staging", true)
	cfg.SetKubeContextAllowed("kind-dev", true)
	if !cfg.IsKubeContextAllowed("corp-staging") || !cfg.IsKubeContextAllowed("kind-dev") || len(cfg.AllowedKubeContexts) != 2 {
		t.Fatalf("unexpected allowed contexts: %v", cfg.AllowedKubeContexts)
	}
	cp := cfg.Clone()
	cp.SetKubeContextAllowed("corp-staging", false)
	if !cfg.IsKubeContextAllowed("corp-staging") || cp.IsKubeContextAllowed("corp-staging") {
		t.Fatalf("Clone aliased AllowedKubeContexts: orig=%v clone=%v", cfg.AllowedKubeContexts, cp.AllowedKubeContexts)
	}
}

func TestWelcomeDone(t *testing.T) {
	dir := t.TempDir()
	s, err := LoadSettings(dir)
	if err != nil || s.WelcomeDone {
		t.Fatalf("new profile: done=%v, err=%v", s.WelcomeDone, err)
	}
	// Legacy profile without welcomeDone must also show the 1.5 onboarding once.
	if err := WriteFile(dir, settingsFile, []byte(`{"format":1,"theme":"dark"}`)); err != nil {
		t.Fatal(err)
	}
	legacy, err := LoadSettings(dir)
	if err != nil || legacy.WelcomeDone || legacy.Theme != "dark" {
		t.Fatalf("legacy profile: done=%v, theme=%q, err=%v", legacy.WelcomeDone, legacy.Theme, err)
	}
	legacy.WelcomeDone = true
	if err := SaveSettings(dir, legacy); err != nil {
		t.Fatal(err)
	}
	got, err := LoadSettings(dir)
	if err != nil || !got.WelcomeDone {
		t.Fatalf("saved done=true: got %v, err=%v", got.WelcomeDone, err)
	}
}
