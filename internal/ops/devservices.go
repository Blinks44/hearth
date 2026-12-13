package ops

import (
	"fmt"
	"slices"
	"time"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
)

// DevServiceSpec defines a curated auxiliary local dev service shown beside
// databases (Mailpit, MinIO, Meilisearch, RabbitMQ, NATS).
type DevServiceSpec struct {
	ID            string
	Name          string
	Summary       string
	Image         string
	ContainerName string
	BrewFormula   string
	BinaryNames   []string
	ServicePort   string
	WebUIPort     string
	WebUIPath     string
	DockerArgs    []string // extra docker run flags (ports, env, cmd)
	EnvSnippet    string
}

// DevServiceCatalog lists the curated local dev services in display order.
var DevServiceCatalog = []DevServiceSpec{
	{
		ID:            "mailpit",
		Name:          "Mailpit",
		Summary:       "SMTP & Email Web UI",
		Image:         "axllent/mailpit:latest",
		ContainerName: "hearth-mailpit",
		BrewFormula:   "mailpit",
		BinaryNames:   []string{"mailpit"},
		ServicePort:   "1025",
		WebUIPort:     "8025",
		DockerArgs:    []string{"-p", "1025:1025", "-p", "8025:8025"},
		EnvSnippet:    "SMTP_HOST=127.0.0.1\nSMTP_PORT=1025\nMAIL_UI=http://localhost:8025",
	},
	{
		ID:            "minio",
		Name:          "MinIO",
		Summary:       "S3-compatible Object Storage",
		Image:         "minio/minio:latest",
		ContainerName: "hearth-minio",
		BrewFormula:   "minio",
		BinaryNames:   []string{"minio", "rustfs"},
		ServicePort:   "9000",
		WebUIPort:     "9001",
		DockerArgs: []string{
			"-p", "9000:9000", "-p", "9001:9001",
			"-e", "MINIO_ROOT_USER=minioadmin",
			"-e", "MINIO_ROOT_PASSWORD=minioadmin",
		},
		EnvSnippet: "S3_ENDPOINT=http://127.0.0.1:9000\nAWS_ACCESS_KEY_ID=minioadmin\nAWS_SECRET_ACCESS_KEY=minioadmin\nS3_CONSOLE=http://localhost:9001",
	},
	{
		ID:            "meilisearch",
		Name:          "Meilisearch",
		Summary:       "Local Full-Text Search",
		Image:         "getmeili/meilisearch:latest",
		ContainerName: "hearth-meilisearch",
		BrewFormula:   "meilisearch",
		BinaryNames:   []string{"meilisearch"},
		ServicePort:   "7700",
		WebUIPort:     "7700",
		DockerArgs:    []string{"-p", "7700:7700", "-e", "MEILI_ENV=development"},
		EnvSnippet:    "MEILISEARCH_HOST=http://127.0.0.1:7700",
	},
	{
		ID:            "rabbitmq",
		Name:          "RabbitMQ",
		Summary:       "AMQP Message Broker",
		Image:         "rabbitmq:3-management",
		ContainerName: "hearth-rabbitmq",
		BrewFormula:   "rabbitmq",
		BinaryNames:   []string{"rabbitmq-server"},
		ServicePort:   "5672",
		WebUIPort:     "15672",
		DockerArgs:    []string{"-p", "5672:5672", "-p", "15672:15672"},
		EnvSnippet:    "AMQP_URL=amqp://guest:guest@127.0.0.1:5672\nRABBITMQ_UI=http://localhost:15672",
	},
	{
		ID:            "nats",
		Name:          "NATS",
		Summary:       "Pub/Sub & JetStream Messaging",
		Image:         "nats:latest",
		ContainerName: "hearth-nats",
		BrewFormula:   "nats-server",
		BinaryNames:   []string{"nats-server"},
		ServicePort:   "4222",
		WebUIPort:     "8222",
		DockerArgs:    []string{"-p", "4222:4222", "-p", "8222:8222"},
		EnvSnippet:    "NATS_URL=nats://127.0.0.1:4222\nNATS_MONITOR=http://localhost:8222",
	},
}

// FindDevServiceSpec returns the catalog entry for id.
func FindDevServiceSpec(id string) (DevServiceSpec, bool) {
	i := slices.IndexFunc(DevServiceCatalog, func(s DevServiceSpec) bool { return s.ID == id })
	if i < 0 {
		return DevServiceSpec{}, false
	}
	return DevServiceCatalog[i], true
}

// DevServiceWebURL returns the local Web UI URL for svc, or "" when none.
func DevServiceWebURL(svc inventory.DevService) string {
	port := svc.WebUIPort
	if port == "" {
		if spec, ok := FindDevServiceSpec(svc.ID); ok {
			port = spec.WebUIPort
		}
	}
	if port == "" {
		return ""
	}
	return "http://localhost:" + port
}

// StartDevServiceDockerPlan creates a confirmed ops.Plan that launches a local
// dev service container on the selected local Docker socket.
func StartDevServiceDockerPlan(target docker.Target, id string) (Plan, error) {
	spec, ok := FindDevServiceSpec(id)
	if !ok {
		return Plan{}, fmt.Errorf("unknown dev service %q", id)
	}
	if target.Docker == "" || target.Endpoint == "" {
		return Plan{}, fmt.Errorf("no local Docker engine is active")
	}
	argv := []string{
		target.Docker, "--host", target.Endpoint,
		"run", "-d",
		"--name", spec.ContainerName,
		"--restart", "unless-stopped",
	}
	argv = append(argv, spec.DockerArgs...)
	argv = append(argv, spec.Image)
	switch spec.ID {
	case "minio":
		argv = append(argv, "server", "/data", "--console-address", ":9001")
	case "nats":
		argv = append(argv, "-js", "-m", "8222")
	}
	return Plan{
		Title:  fmt.Sprintf("Start %s in Docker", spec.Name),
		Why:    fmt.Sprintf("Run %s (%s) locally as Docker container %s.", spec.Name, spec.Summary, spec.ContainerName),
		Action: fmt.Sprintf("Start %s", spec.Name),
		Changes: []string{
			fmt.Sprintf("Pull (if needed) and start container %s (%s)", spec.ContainerName, spec.Image),
		},
		Steps: []Step{{
			Argv:    argv,
			Env:     []string{"DOCKER_CONTEXT="},
			Timeout: 5 * time.Minute,
		}},
	}, nil
}

// InstallDevServiceBrewPlan builds a Homebrew install plan for a dev service on macOS.
func InstallDevServiceBrewPlan(id string) (Plan, error) {
	spec, ok := FindDevServiceSpec(id)
	if !ok || spec.BrewFormula == "" {
		return Plan{}, fmt.Errorf("no Homebrew formula for %q", id)
	}
	return Plan{
		Title:  fmt.Sprintf("Install %s via Homebrew", spec.Name),
		Why:    fmt.Sprintf("Install %s (%s) using Homebrew.", spec.Name, spec.Summary),
		Action: fmt.Sprintf("Install %s", spec.Name),
		Changes: []string{
			fmt.Sprintf("Install Homebrew formula %s", spec.BrewFormula),
		},
		Steps: []Step{{
			Argv:    []string{"brew", "install", spec.BrewFormula},
			Env:     []string{"HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ANALYTICS=1"},
			Timeout: 10 * time.Minute,
		}},
	}, nil
}
