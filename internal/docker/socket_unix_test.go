//go:build !windows

package docker

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/run"
)

func startFakeDockerSocket(t *testing.T, handler http.Handler) string {
	t.Helper()
	// macOS caps sockaddr_un.sun_path at 104 bytes; t.TempDir() under /var/folders can exceed it.
	dir, err := os.MkdirTemp("/tmp", "hd-")
	if err != nil {
		t.Fatalf("mkdirtemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	srv := &http.Server{Handler: handler}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
	})
	return "unix://" + sock
}

func TestCanUseUnixSocket(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		runner   run.Runner
		endpoint string
		want     bool
	}{
		{name: "exec unix socket", runner: run.Exec{}, endpoint: "unix:///var/run/docker.sock", want: true},
		{name: "dedup exec unix socket", runner: run.NewDedup(run.Exec{}), endpoint: "unix:///tmp/colima.sock", want: true},
		{name: "fake runner", runner: &run.Fake{}, endpoint: "unix:///var/run/docker.sock", want: false},
		{name: "remote tcp", runner: run.Exec{}, endpoint: "tcp://10.0.0.1:2375", want: false},
		{name: "remote ssh", runner: run.Exec{}, endpoint: "ssh://host", want: false},
		{name: "windows npipe", runner: run.Exec{}, endpoint: "npipe:////./pipe/docker_engine", want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := canUseUnixSocket(tc.runner, tc.endpoint); got != tc.want {
				t.Errorf("canUseUnixSocket = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDockerUnixSocketEndpoints(t *testing.T) {
	idA := strings.Repeat("a", 64)
	idB := strings.Repeat("b", 64)
	imgA := "sha256:" + strings.Repeat("1", 64)
	imgMissing := "sha256:" + strings.Repeat("2", 64)

	mux := http.NewServeMux()
	mux.HandleFunc("/version", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"Version": "27.5.1"})
	})
	mux.HandleFunc("/info", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ServerVersion":     "27.5.1",
			"OperatingSystem":   "Ubuntu 24.04",
			"Architecture":      "aarch64",
			"NCPU":              4,
			"MemTotal":          8326258688,
			"Containers":        2,
			"ContainersRunning": 1,
			"ContainersStopped": 1,
			"Images":            5,
		})
	})
	mux.HandleFunc("/containers/json", func(w http.ResponseWriter, r *http.Request) {
		items := []map[string]any{
			{
				"Id":    idA,
				"Names": []string{"/web"},
				"Image": "nginx:latest",
				"State": "running",
				"Labels": map[string]string{
					"com.docker.compose.project":              "shop",
					"com.docker.compose.project.working_dir":  "/work/shop",
					"com.docker.compose.project.config_files": "/work/shop/compose.yaml",
					"com.docker.compose.service":              "web",
				},
				"Ports": []map[string]any{
					{"IP": "0.0.0.0", "PrivatePort": 80, "PublicPort": 8080, "Type": "tcp"},
					{"IP": "::", "PrivatePort": 80, "PublicPort": 8080, "Type": "tcp"},
					{"PrivatePort": 443, "Type": "tcp"},
				},
			},
		}
		if r.URL.Query().Get("all") == "1" {
			items = append(items, map[string]any{
				"Id":    idB,
				"Names": []string{"/gone"},
				"Image": "postgres:16",
				"State": "exited",
			})
		}
		_ = json.NewEncoder(w).Encode(items)
	})
	mux.HandleFunc("/containers/"+idA+"/json", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Id":    idA,
			"Name":  "/web",
			"Image": imgA,
			"Config": map[string]any{
				"Image": "nginx:latest",
				"Labels": map[string]string{
					"com.docker.compose.project":             "shop",
					"com.docker.compose.project.working_dir": "/work/shop",
				},
			},
			"State": map[string]any{
				"Status":    "running",
				"ExitCode":  0,
				"StartedAt": "2026-11-20T05:04:35.612936585Z",
				"Health":    map[string]string{"Status": "healthy"},
			},
			"RestartCount": 1,
			"Mounts":       []map[string]string{{"Type": "volume", "Name": "data"}},
			"NetworkSettings": map[string]any{
				"Networks": map[string]any{"bridge": map[string]string{"NetworkID": "net1"}},
			},
			"HostConfig": map[string]any{
				"PortBindings": map[string]any{
					"5432/tcp": []map[string]string{{"HostPort": "5432"}, {"HostPort": "0"}},
					"53/udp":   []map[string]string{{"HostPort": "5353"}},
				},
			},
		})
	})
	mux.HandleFunc("/containers/"+idB+"/json", func(w http.ResponseWriter, _ *http.Request) {
		http.NotFound(w, nil)
	})
	mux.HandleFunc("/images/"+imgA+"/json", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Id":           imgA,
			"RepoTags":     []string{"nginx:latest", "nginx:1.27"},
			"RepoDigests":  []string{"nginx@sha256:abc"},
			"Architecture": "amd64",
			"Os":           "linux",
			"Size":         1024,
			"Created":      "2026-11-20T05:04:35Z",
		})
	})
	mux.HandleFunc("/images/"+imgMissing+"/json", func(w http.ResponseWriter, _ *http.Request) {
		http.NotFound(w, nil)
	})

	endpoint := startFakeDockerSocket(t, mux)
	ctx := t.Context()

	t.Run("probeVersionUnix", func(t *testing.T) {
		ver, denied, handled := probeVersionUnix(ctx, endpoint)
		if !handled || denied || ver != "27.5.1" {
			t.Fatalf("got (%q, %v, %v), want (27.5.1, false, true)", ver, denied, handled)
		}
	})

	t.Run("probeVersionUnix missing socket", func(t *testing.T) {
		missing := "unix://" + filepath.Join(t.TempDir(), "missing.sock")
		ver, denied, handled := probeVersionUnix(ctx, missing)
		if !handled || denied || ver != "" {
			t.Fatalf("missing socket = (%q, %v, %v), want (\"\", false, true)", ver, denied, handled)
		}
	})

	t.Run("readEngineSocket", func(t *testing.T) {
		engine, err, handled := readEngineSocket(ctx, endpoint)
		if !handled || err != nil {
			t.Fatalf("readEngineSocket = (%+v, %v, %v)", engine, err, handled)
		}
		if engine.Version != "27.5.1" || engine.Running != 1 || engine.Containers != 2 || engine.CPUs != 4 {
			t.Fatalf("unexpected engine: %+v", engine)
		}
	})

	t.Run("listContainerSummariesUnix", func(t *testing.T) {
		running, err, handled := listContainerSummariesUnix(ctx, endpoint, false)
		if !handled || err != nil || len(running) != 1 {
			t.Fatalf("running = %+v, err=%v, handled=%v", running, err, handled)
		}
		if running[0].Name != "web" || running[0].Project != "/work/shop" || running[0].Ports != "0.0.0.0:8080->80/tcp, [::]:8080->80/tcp, 443/tcp" {
			t.Fatalf("unexpected summary: %+v", running[0])
		}
		all, err, handled := listContainerSummariesUnix(ctx, endpoint, true)
		if !handled || err != nil || len(all) != 2 {
			t.Fatalf("all = %+v, err=%v, handled=%v", all, err, handled)
		}
	})

	t.Run("readContainersSocket skips 404 vanished container", func(t *testing.T) {
		items, err, handled := readContainersSocket(ctx, endpoint)
		if !handled || err != nil || len(items) != 1 {
			t.Fatalf("items = %+v, err=%v, handled=%v", items, err, handled)
		}
		c := items[0]
		if c.Name != "web" || c.Compose.Name != "shop" || c.State.Health == nil || c.State.Health.Status != "healthy" || !strings.Contains(c.Ports, "8080") {
			t.Fatalf("unexpected container: %+v", c)
		}
	})

	t.Run("containerPortBindingsUnix", func(t *testing.T) {
		ports, ok, handled := containerPortBindingsUnix(ctx, endpoint, idA)
		if !handled || !ok || len(ports) != 1 || ports[0] != "5432" {
			t.Fatalf("ports = (%v, %v, %v), want ([5432], true, true)", ports, ok, handled)
		}
	})

	t.Run("inspectImagesSocket sorts tags and skips 404", func(t *testing.T) {
		imgs, err, handled := inspectImagesSocket(ctx, endpoint, []string{imgA, imgMissing})
		if !handled || err != nil || len(imgs) != 1 {
			t.Fatalf("imgs = %+v, err=%v, handled=%v", imgs, err, handled)
		}
		if imgs[0].Architecture != "amd64" || len(imgs[0].RepoTags) != 2 || imgs[0].RepoTags[0] != "nginx:1.27" {
			t.Fatalf("unexpected image: %+v", imgs[0])
		}
	})
}
