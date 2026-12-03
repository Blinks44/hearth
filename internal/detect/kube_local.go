package detect

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

const localClusterProbeTimeout = 3 * time.Second

// detectLocalKubeClusters discovers existing local Kubernetes clusters across
// minikube, k3d, Colima, OrbStack, and Docker Desktop without creating or mutating anything.
func detectLocalKubeClusters(ctx context.Context, r run.Runner, env sysenv.Env, home string, tools []inventory.Installation, contexts []inventory.KubeContext) []inventory.LocalKubeCluster {
	var out []inventory.LocalKubeCluster
	findTool := func(name string) (string, bool) {
		for _, t := range tools {
			if t.Tool == name && t.Path != "" {
				return t.Path, true
			}
		}
		return "", false
	}
	hasContext := func(name string) bool {
		return slices.ContainsFunc(contexts, func(c inventory.KubeContext) bool {
			return !c.Shadowed && c.Name == name
		})
	}

	if k3dPath, ok := findTool("k3d"); ok {
		out = append(out, detectK3dClusters(ctx, r, env, k3dPath)...)
	}
	if mkPath, ok := findTool("minikube"); ok {
		if _, err := os.Stat(filepath.Join(home, ".minikube", "profiles")); err == nil {
			out = append(out, detectMinikubeClusters(ctx, r, env, mkPath)...)
		}
	}
	if colimaPath, ok := findTool("colima"); ok {
		if _, err := os.Stat(filepath.Join(home, ".colima")); err == nil {
			out = append(out, detectColimaClusters(ctx, r, env, colimaPath, contexts)...)
		}
	}
	if hasContext("orbstack") {
		status := "unknown"
		if orbPath, ok := findTool("orbctl"); ok {
			res, err := r.Run(ctx, run.Cmd{Args: []string{orbPath, "status"}, Env: env, Timeout: 2 * time.Second})
			if err == nil && res.ExitCode == 0 {
				low := strings.ToLower(string(res.Stdout))
				switch {
				case strings.Contains(low, "running"):
					status = "running"
				case strings.Contains(low, "stopped"):
					status = "stopped"
				}
			}
		}
		out = append(out, inventory.LocalKubeCluster{
			Engine:  "orbstack",
			Name:    "orbstack",
			Context: "orbstack",
			Status:  status,
			Nodes:   1,
		})
	}
	if hasContext("docker-desktop") {
		out = append(out, inventory.LocalKubeCluster{
			Engine:  "docker-desktop",
			Name:    "docker-desktop",
			Context: "docker-desktop",
			Status:  "unknown",
			Nodes:   1,
		})
	}
	return out
}

func detectK3dClusters(ctx context.Context, r run.Runner, env sysenv.Env, bin string) []inventory.LocalKubeCluster {
	res, err := r.Run(ctx, run.Cmd{Args: []string{bin, "cluster", "list", "-o", "json"}, Env: env, Timeout: localClusterProbeTimeout})
	if err != nil || res.ExitCode != 0 {
		return nil
	}
	var items []struct {
		Name           string `json:"name"`
		ServersCount   int    `json:"serversCount"`
		ServersRunning int    `json:"serversRunning"`
		AgentsCount    int    `json:"agentsCount"`
		AgentsRunning  int    `json:"agentsRunning"`
	}
	if err := json.Unmarshal(res.Stdout, &items); err != nil {
		return nil
	}
	var out []inventory.LocalKubeCluster
	for _, item := range items {
		if item.Name == "" {
			continue
		}
		total := item.ServersCount + item.AgentsCount
		running := item.ServersRunning + item.AgentsRunning
		status := "stopped"
		if running > 0 && running >= total {
			status = "running"
		} else if running > 0 {
			status = "partial"
		}
		out = append(out, inventory.LocalKubeCluster{
			Engine:  "k3d",
			Name:    item.Name,
			Context: "k3d-" + item.Name,
			Status:  status,
			Nodes:   total,
			Running: running,
		})
	}
	return out
}

func detectMinikubeClusters(ctx context.Context, r run.Runner, env sysenv.Env, bin string) []inventory.LocalKubeCluster {
	res, err := r.Run(ctx, run.Cmd{Args: []string{bin, "profile", "list", "-o", "json"}, Env: env, Timeout: localClusterProbeTimeout})
	if err != nil || res.ExitCode != 0 {
		return nil
	}
	var doc struct {
		Valid []struct {
			Name   string `json:"Name"`
			Status string `json:"Status"`
			Config struct {
				KubernetesConfig struct {
					KubernetesVersion string `json:"KubernetesVersion"`
				} `json:"KubernetesConfig"`
				Nodes []struct{} `json:"Nodes"`
			} `json:"Config"`
		} `json:"valid"`
	}
	if err := json.Unmarshal(res.Stdout, &doc); err != nil {
		return nil
	}
	var out []inventory.LocalKubeCluster
	for _, p := range doc.Valid {
		if p.Name == "" {
			continue
		}
		status := "stopped"
		if strings.EqualFold(p.Status, "running") || strings.EqualFold(p.Status, "ok") {
			status = "running"
		}
		nodes := max(len(p.Config.Nodes), 1)
		running := 0
		if status == "running" {
			running = nodes
		}
		out = append(out, inventory.LocalKubeCluster{
			Engine:  "minikube",
			Name:    p.Name,
			Context: p.Name,
			Status:  status,
			Version: p.Config.KubernetesConfig.KubernetesVersion,
			Nodes:   nodes,
			Running: running,
		})
	}
	return out
}

func detectColimaClusters(ctx context.Context, r run.Runner, env sysenv.Env, bin string, contexts []inventory.KubeContext) []inventory.LocalKubeCluster {
	res, err := r.Run(ctx, run.Cmd{Args: []string{bin, "list", "--json"}, Env: env, Timeout: localClusterProbeTimeout})
	if err != nil || res.ExitCode != 0 {
		return nil
	}
	var out []inventory.LocalKubeCluster
	sc := bufio.NewScanner(bytes.NewReader(res.Stdout))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var item struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Kubernetes bool   `json:"kubernetes"`
		}
		if err := json.Unmarshal([]byte(line), &item); err != nil || item.Name == "" {
			continue
		}
		ctxName := "colima"
		if item.Name != "default" {
			ctxName = "colima-" + item.Name
		}
		hasCtx := slices.ContainsFunc(contexts, func(c inventory.KubeContext) bool {
			return !c.Shadowed && c.Name == ctxName
		})
		if !item.Kubernetes && !hasCtx {
			continue
		}
		status := "stopped"
		running := 0
		if strings.EqualFold(item.Status, "running") {
			status = "running"
			running = 1
		}
		out = append(out, inventory.LocalKubeCluster{
			Engine:  "colima",
			Name:    item.Name,
			Context: ctxName,
			Status:  status,
			Nodes:   1,
			Running: running,
		})
	}
	return out
}
