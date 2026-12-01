package docker

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Blinks44/hearth/internal/run"
)

var errSocketUnsupported = errors.New("docker unix socket transport unavailable")

// ContainerSummary holds the non-secret fields returned by container listing
// for database, port-binding, compose, and kind detection.
type ContainerSummary struct {
	ID, Name, Image, State, Status, Ports      string
	Project, ConfigFiles, Service, ComposeName string
	Kind, Role                                 string
}

func canUseUnixSocket(r run.Runner, endpoint string) bool {
	if !run.IsExec(r) {
		return false
	}
	_, ok := unixSocketPath(endpoint)
	return ok
}

// ProbeVersion queries a local Docker socket over HTTP when running with real
// OS execution against a unix:// endpoint, returning the server version and
// whether the socket refused access with permission denied. ok is false when
// the caller should fall back to CLI probing (for example with run.Fake or
// non-Unix endpoints).
func ProbeVersionSocket(ctx context.Context, r run.Runner, endpoint string) (version string, denied, handled bool) {
	if !canUseUnixSocket(r, endpoint) {
		return "", false, false
	}
	return probeVersionUnix(ctx, endpoint)
}

func probeVersionUnix(ctx context.Context, endpoint string) (version string, denied, handled bool) {
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var resp struct {
		Version string `json:"Version"`
	}
	status, err := socketGetJSON(probeCtx, endpoint, "/version", &resp)
	if err == nil && status == http.StatusOK && resp.Version != "" {
		return resp.Version, false, true
	}
	if isSocketPermissionDenied(err) {
		return "", true, true
	}
	if isSocketTransportError(err) {
		return "", false, true
	}
	return "", false, false
}

func readEngineSocket(ctx context.Context, endpoint string) (Engine, error, bool) {
	readCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var in info
	status, err := socketGetJSON(readCtx, endpoint, "/info", &in)
	if err != nil {
		if isSocketTransportError(err) {
			return Engine{}, &Error{Text: err.Error()}, true
		}
		return Engine{}, nil, false
	}
	if status != http.StatusOK {
		return Engine{}, nil, false
	}
	if len(in.ServerErrors) > 0 {
		return Engine{}, &Error{Text: strings.TrimSpace(in.ServerErrors[0])}, true
	}
	if in.ServerVersion == "" {
		return Engine{}, errors.New("docker info: no engine in the answer"), true
	}
	return Engine{
		Taken: time.Now(), Version: in.ServerVersion, OS: in.OperatingSystem, Arch: in.Architecture,
		CPUs: in.NCPU, Memory: in.MemTotal, Containers: in.Containers, Running: in.ContainersRunning,
		Paused: in.ContainersPaused, Stopped: in.ContainersStopped, Images: in.Images,
	}, nil, true
}

type apiContainerListItem struct {
	ID     string            `json:"Id"`
	Names  []string          `json:"Names"`
	Image  string            `json:"Image"`
	State  string            `json:"State"`
	Status string            `json:"Status"`
	Labels map[string]string `json:"Labels"`
	Ports  []apiPort         `json:"Ports"`
}

type apiPort struct {
	IP          string `json:"IP"`
	PrivatePort uint16 `json:"PrivatePort"`
	PublicPort  uint16 `json:"PublicPort"`
	Type        string `json:"Type"`
}

func formatAPIPorts(ports []apiPort) string {
	if len(ports) == 0 {
		return ""
	}
	parts := make([]string, 0, len(ports))
	for _, p := range ports {
		proto := p.Type
		if proto == "" {
			proto = "tcp"
		}
		if p.PublicPort > 0 {
			ip := p.IP
			if strings.Contains(ip, ":") && !strings.HasPrefix(ip, "[") {
				ip = "[" + ip + "]"
			}
			parts = append(parts, fmt.Sprintf("%s:%d->%d/%s", ip, p.PublicPort, p.PrivatePort, proto))
			continue
		}
		if p.PrivatePort > 0 {
			parts = append(parts, fmt.Sprintf("%d/%s", p.PrivatePort, proto))
		}
	}
	return strings.Join(parts, ", ")
}

// ListContainerSummariesSocket lists containers directly from a local unix://
// Docker socket when r is a real OS runner. handled is false when the caller
// should use the CLI path instead.
func ListContainerSummariesSocket(ctx context.Context, r run.Runner, endpoint string, all bool) ([]ContainerSummary, error, bool) {
	if !canUseUnixSocket(r, endpoint) {
		return nil, nil, false
	}
	return listContainerSummariesUnix(ctx, endpoint, all)
}

func listContainerSummariesUnix(ctx context.Context, endpoint string, all bool) ([]ContainerSummary, error, bool) {
	listCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	path := "/containers/json"
	if all {
		path = "/containers/json?all=1"
	}
	var items []apiContainerListItem
	status, err := socketGetJSON(listCtx, endpoint, path, &items)
	if err != nil {
		if isSocketTransportError(err) {
			return nil, err, true
		}
		return nil, nil, false
	}
	if status != http.StatusOK {
		return nil, nil, false
	}
	out := make([]ContainerSummary, 0, len(items))
	for _, item := range items {
		name := ""
		if len(item.Names) > 0 {
			name = strings.TrimPrefix(item.Names[0], "/")
		}
		out = append(out, ContainerSummary{
			ID:          item.ID,
			Name:        name,
			Image:       item.Image,
			State:       item.State,
			Status:      item.Status,
			Ports:       formatAPIPorts(item.Ports),
			Project:     item.Labels["com.docker.compose.project.working_dir"],
			ConfigFiles: item.Labels["com.docker.compose.project.config_files"],
			Service:     item.Labels["com.docker.compose.service"],
			ComposeName: item.Labels["com.docker.compose.project"],
			Kind:        item.Labels["io.x-k8s.kind.cluster"],
			Role:        item.Labels["io.x-k8s.kind.role"],
		})
	}
	return out, nil, true
}

type apiContainerInspect struct {
	ID     string `json:"Id"`
	Name   string `json:"Name"`
	Image  string `json:"Image"`
	Config struct {
		Image  string            `json:"Image"`
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
	State struct {
		Status    string    `json:"Status"`
		Error     string    `json:"Error"`
		ExitCode  int       `json:"ExitCode"`
		OOMKilled bool      `json:"OOMKilled"`
		StartedAt time.Time `json:"StartedAt"`
		Health    *struct {
			Status string `json:"Status"`
		} `json:"Health"`
	} `json:"State"`
	RestartCount int `json:"RestartCount"`
	Mounts       []struct {
		Type string `json:"Type"`
		Name string `json:"Name"`
	} `json:"Mounts"`
	NetworkSettings struct {
		Networks map[string]struct {
			NetworkID string `json:"NetworkID"`
		} `json:"Networks"`
	} `json:"NetworkSettings"`
	HostConfig struct {
		PortBindings map[string][]struct {
			HostPort string `json:"HostPort"`
		} `json:"PortBindings"`
	} `json:"HostConfig"`
}

func (a apiContainerInspect) toContainer() Container {
	var c Container
	c.ID = a.ID
	c.Name = strings.TrimPrefix(a.Name, "/")
	c.Image = a.Config.Image
	c.ImageID = a.Image
	c.Kind = a.Config.Labels["io.x-k8s.kind.cluster"]
	c.Compose = ComposeProject{
		Name:  a.Config.Labels["com.docker.compose.project"],
		Dir:   a.Config.Labels["com.docker.compose.project.working_dir"],
		Files: a.Config.Labels["com.docker.compose.project.config_files"],
	}
	c.State.Status = a.State.Status
	c.State.Error = a.State.Error
	c.State.ExitCode = a.State.ExitCode
	c.State.OOMKilled = a.State.OOMKilled
	c.State.StartedAt = a.State.StartedAt
	if a.State.Health != nil {
		c.State.Health = &struct{ Status string }{Status: a.State.Health.Status}
	}
	c.RestartCount = a.RestartCount
	if len(a.Mounts) > 0 {
		c.Mounts = make([]struct{ Type, Name string }, len(a.Mounts))
		for i, m := range a.Mounts {
			c.Mounts[i] = struct{ Type, Name string }{Type: m.Type, Name: m.Name}
		}
	}
	if len(a.NetworkSettings.Networks) > 0 {
		c.Networks = make(map[string]struct{ NetworkID string }, len(a.NetworkSettings.Networks))
		for k, v := range a.NetworkSettings.Networks {
			c.Networks[k] = struct{ NetworkID string }{NetworkID: v.NetworkID}
		}
	}
	return c
}

func inspectContainersSocket(ctx context.Context, endpoint string, ids []string) ([]Container, error, bool) {
	for _, id := range ids {
		if !ContainerID(id) {
			return nil, fmt.Errorf("docker inspect: invalid container ID %q", id), true
		}
	}
	if len(ids) == 0 {
		return nil, nil, true
	}
	inspectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	type result struct {
		c       Container
		present bool
		err     error
		handled bool
	}
	results := make([]result, len(ids))
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			var raw apiContainerInspect
			status, err := socketGetJSON(inspectCtx, endpoint, "/containers/"+url.PathEscape(id)+"/json", &raw)
			if err != nil {
				if isSocketTransportError(err) {
					results[i] = result{err: fmt.Errorf("docker inspect: %w", err), handled: true}
					return
				}
				return
			}
			if status == http.StatusNotFound {
				results[i] = result{handled: true}
				return
			}
			if status != http.StatusOK {
				return
			}
			results[i] = result{c: raw.toContainer(), present: true, handled: true}
		})
	}
	wg.Wait()
	out := make([]Container, 0, len(ids))
	for _, res := range results {
		if !res.handled {
			return nil, nil, false
		}
		if res.err != nil {
			return nil, res.err, true
		}
		if res.present {
			out = append(out, res.c)
		}
	}
	return out, nil, true
}

// ContainerPortBindingsSocket reads HostConfig.PortBindings for a single
// container directly from a local unix:// socket when r is a real OS runner.
func ContainerPortBindingsSocket(ctx context.Context, r run.Runner, endpoint, id string) ([]string, bool, bool) {
	if !canUseUnixSocket(r, endpoint) {
		return nil, false, false
	}
	return containerPortBindingsUnix(ctx, endpoint, id)
}

func containerPortBindingsUnix(ctx context.Context, endpoint, id string) ([]string, bool, bool) {
	inspectCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var raw apiContainerInspect
	status, err := socketGetJSON(inspectCtx, endpoint, "/containers/"+url.PathEscape(id)+"/json", &raw)
	if err != nil {
		if isSocketTransportError(err) {
			return nil, false, true
		}
		return nil, false, false
	}
	if status != http.StatusOK {
		return nil, false, false
	}
	var out []string
	for target, rows := range raw.HostConfig.PortBindings {
		if !strings.HasSuffix(target, "/tcp") {
			continue
		}
		for _, row := range rows {
			if row.HostPort != "" && row.HostPort != "0" && !slices.Contains(out, row.HostPort) {
				out = append(out, row.HostPort)
			}
		}
	}
	return out, true, true
}

type apiImageInspect struct {
	ID           string    `json:"Id"`
	RepoTags     []string  `json:"RepoTags"`
	RepoDigests  []string  `json:"RepoDigests"`
	Architecture string    `json:"Architecture"`
	OS           string    `json:"Os"`
	Size         int64     `json:"Size"`
	Created      time.Time `json:"Created"`
}

func inspectImagesSocket(ctx context.Context, endpoint string, ids []string) ([]Image, error, bool) {
	for _, id := range ids {
		if !ImageID(id) {
			return nil, fmt.Errorf("docker image inspect: invalid image ID %q", id), true
		}
	}
	if len(ids) == 0 {
		return nil, nil, true
	}
	inspectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	type result struct {
		img     Image
		present bool
		err     error
		handled bool
	}
	results := make([]result, len(ids))
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			var raw apiImageInspect
			status, err := socketGetJSON(inspectCtx, endpoint, "/images/"+url.PathEscape(id)+"/json", &raw)
			if err != nil {
				if isSocketTransportError(err) {
					results[i] = result{err: fmt.Errorf("docker image inspect: %w", err), handled: true}
					return
				}
				return
			}
			if status == http.StatusNotFound {
				results[i] = result{handled: true}
				return
			}
			if status != http.StatusOK {
				return
			}
			img := Image{
				ID:           raw.ID,
				RepoTags:     raw.RepoTags,
				RepoDigests:  raw.RepoDigests,
				Architecture: raw.Architecture,
				OS:           raw.OS,
				Size:         raw.Size,
				Created:      raw.Created,
			}
			slices.Sort(img.RepoTags)
			slices.Sort(img.RepoDigests)
			results[i] = result{img: img, present: true, handled: true}
		})
	}
	wg.Wait()
	out := make([]Image, 0, len(ids))
	for _, res := range results {
		if !res.handled {
			return nil, nil, false
		}
		if res.err != nil {
			return nil, res.err, true
		}
		if res.present {
			out = append(out, res.img)
		}
	}
	return out, nil, true
}

func readContainersSocket(ctx context.Context, endpoint string) ([]Container, error, bool) {
	rows, err, handled := listContainerSummariesUnix(ctx, endpoint, true)
	if !handled {
		return nil, nil, false
	}
	if err != nil {
		return nil, fmt.Errorf("docker ps: %w", err), true
	}
	ids := make([]string, 0, len(rows))
	ports := make(map[string]string, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
		ports[row.ID] = row.Ports
	}
	containers, err, handled := inspectContainersSocket(ctx, endpoint, ids)
	if !handled {
		return nil, nil, false
	}
	if err != nil {
		return nil, err, true
	}
	for i := range containers {
		containers[i].Ports = ports[containers[i].ID]
	}
	return containers, nil, true
}
