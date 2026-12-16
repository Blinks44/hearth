package inventory

import (
	"strings"
	"time"
)

// Database is an installed server or an existing Docker container. Port
// bindings are observed listeners/published ports, never assumed defaults.
type Database struct {
	Kind, Name, Version, Path, Source, Status, Service, Project string
	ContainerID                                                 string `json:",omitempty"`
	Ports                                                       []string
	// Autostart is whether the service starts with the system or at
	// login: "on", "off", or "" when not known.
	Autostart string
	// DataDir is the server's local data directory when discoverable without root.
	DataDir string `json:",omitempty"`
	// DataSize is the bounded read-only disk usage of DataDir in bytes.
	DataSize int64 `json:",omitempty"`
}

// SystemdAutostartUnit is the unit whose being enabled starts the
// service name with the system. Debian starts each PostgreSQL cluster,
// postgresql@17-main.service, through postgresql.service.
func SystemdAutostartUnit(name string) string {
	if strings.HasPrefix(name, "postgresql@") {
		return "postgresql.service"
	}
	return name
}

// DevService describes an auxiliary local dev service (Mailpit, MinIO, Meilisearch, RabbitMQ, NATS).
type DevService struct {
	ID          string // "mailpit", "minio", "meilisearch", "rabbitmq", "nats"
	Name        string
	Description string
	Status      string // "running", "stopped", "not-installed"
	Source      string // "docker", "brew", "binary", ""
	ContainerID string `json:",omitempty"`
	ServicePort string `json:",omitempty"`
	WebUIPort   string `json:",omitempty"`
	BinaryPath  string `json:",omitempty"`
}

// DatabaseState holds local servers, client-only commands, dev services, and observed TCP listeners.
type DatabaseState struct {
	Servers     []Database
	Clients     []Installation
	Listeners   []DatabaseListener
	DevServices []DevService `json:",omitempty"`
	Warnings    []string
}

// DatabaseListener is an observed TCP listener; no connection is made to it.
// Process and PID are empty when the system does not tell this user whose
// it is.
type DatabaseListener struct {
	Address, Port, Process, PID string
	// Path is the process' program; Dirs the folders it works in: its
	// working folder, or on Windows, which does not tell it, the absolute
	// paths in its command line.
	Path string   `json:",omitempty"`
	Dirs []string `json:",omitempty"`
	// Args holds secret-redacted command-line arguments when observable.
	Args []string `json:",omitempty"`
	// PPID is the parent process ID when observable.
	PPID string `json:",omitempty"`
	// ParentProcess is the parent process executable name when observable.
	ParentProcess string `json:",omitempty"`
	// PGID is the Unix process group ID when observable.
	PGID string `json:",omitempty"`
	// Ancestors lists higher ancestor PIDs when observable (e.g. Windows parent chain).
	Ancestors []string `json:",omitempty"`
	// RunnerPID is the highest owned dev-runner ancestor PID (e.g. pnpm, turbo,
	// composer, air, cargo) that launched this listener, when different from PID.
	RunnerPID string `json:",omitempty"`
	// RunnerGroupLeader reports that RunnerPID leads its own Unix process group
	// (PGID == RunnerPID), so signaling -RunnerPID stops the runner chain cleanly.
	RunnerGroupLeader bool `json:",omitempty"`
	// RunnerGroupPID is the highest owned dev-runner ancestor below RunnerPID
	// that leads its own Unix process group (PGID == PID), such as
	// @laravel/multiplex under composer or pnpm's sh -c script wrapper.
	RunnerGroupPID string `json:",omitempty"`
	// CPUPercent is instantaneous CPU usage percentage when observable.
	CPUPercent float64 `json:",omitempty"`
	// MemoryBytes is resident memory in bytes when observable.
	MemoryBytes int64 `json:",omitempty"`
	// StartedAt is the approximate process start time when observable.
	StartedAt time.Time `json:",omitzero"`
	// Own reports that the process runs as this user.
	Own bool `json:",omitempty"`
}

// DatabaseKind recognizes supported image and service names.
func DatabaseKind(name string) string {
	name = strings.ToLower(name)
	// Microsoft names its images by path: mcr.microsoft.com/mssql/server.
	if strings.Contains("/"+name, "/mssql/") || strings.HasPrefix(name, "mssql$") {
		return "SQL Server" // the image or a named instance's Windows service, MSSQL$SQLEXPRESS
	}
	name = name[strings.LastIndex(name, "/")+1:]
	name, _, _ = strings.Cut(name, "@sha256:") // postgres@sha256:…
	name, _, _ = strings.Cut(name, ":")
	name = strings.TrimSuffix(name, ".service")
	for _, spec := range []struct{ prefix, kind string }{
		{"postgresql", "PostgreSQL"}, {"postgres", "PostgreSQL"}, {"timescaledb", "PostgreSQL"}, {"cockroachdb", "PostgreSQL"}, {"cockroach", "PostgreSQL"},
		{"mariadb", "MariaDB"}, {"mysql", "MySQL"},
		{"redis", "Redis"}, {"valkey", "Redis"}, {"dragonflydb", "Redis"}, {"dragonfly", "Redis"},
		{"mongodb-community", "MongoDB"}, {"mongodb", "MongoDB"}, {"mongod", "MongoDB"}, {"mongo", "MongoDB"},
		{"mssql", "SQL Server"}, {"mssqlserver", "SQL Server"}, {"azure-sql-edge", "SQL Server"},
		{"clickhouse", "ClickHouse"},
		{"elasticsearch", "Elasticsearch"}, {"opensearch", "OpenSearch"},
	} {
		if name == spec.prefix || name == spec.prefix+"-server" || name == spec.prefix+"-ha" || name == spec.prefix+"-oss" {
			return spec.kind
		}
		rest, ok := strings.CutPrefix(name, spec.prefix)
		if ok && len(rest) > 0 {
			rest = strings.TrimLeft(rest, "@-")
			rest = strings.TrimPrefix(strings.TrimPrefix(rest, "x64-"), "x86-")
			if len(rest) > 0 && rest[0] >= '0' && rest[0] <= '9' {
				return spec.kind
			}
		}
	}
	return ""
}

// DatabaseServers combines local installations with containers of the selected local engine.
func DatabaseServers(s *Snapshot) []Database {
	var out []Database
	if st, ok := s.Tool("databases"); ok && st.Databases != nil {
		out = append(out, st.Databases.Servers...)
	}
	if st, ok := s.Tool("docker"); ok && st.Docker != nil {
		out = append(out, st.Docker.Databases...)
	}
	return out
}

// DevServiceIDFromImage recognizes curated auxiliary dev-service container images.
func DevServiceIDFromImage(image string) string {
	low := strings.ToLower(strings.TrimSpace(image))
	if low == "" {
		return ""
	}
	low, _, _ = strings.Cut(low, "@sha256:")
	low, _, _ = strings.Cut(low, ":")
	base := low[strings.LastIndex(low, "/")+1:]
	switch {
	case base == "mailpit" || strings.HasPrefix(base, "mailpit-"):
		return "mailpit"
	case base == "minio" || base == "rustfs":
		return "minio"
	case base == "meilisearch":
		return "meilisearch"
	case base == "rabbitmq" || strings.HasPrefix(base, "rabbitmq-"):
		return "rabbitmq"
	case base == "nats" || base == "nats-server":
		return "nats"
	}
	return ""
}

type devServiceDefault struct {
	id, name, desc, servicePort, webUIPort string
}

var devServiceDefaults = []devServiceDefault{
	{id: "mailpit", name: "Mailpit", desc: "SMTP & Email Web UI", servicePort: "1025", webUIPort: "8025"},
	{id: "minio", name: "MinIO", desc: "S3-compatible Object Storage", servicePort: "9000", webUIPort: "9001"},
	{id: "meilisearch", name: "Meilisearch", desc: "Local Full-Text Search", servicePort: "7700", webUIPort: "7700"},
	{id: "rabbitmq", name: "RabbitMQ", desc: "AMQP Message Broker", servicePort: "5672", webUIPort: "15672"},
	{id: "nats", name: "NATS", desc: "Pub/Sub & JetStream", servicePort: "4222", webUIPort: "8222"},
}

// ResolveDevServices merges local dev-service binaries/listeners with Docker
// dev-service containers and returns all curated services in catalog order.
func ResolveDevServices(s *Snapshot) []DevService {
	byID := make(map[string]DevService, len(devServiceDefaults))
	for _, def := range devServiceDefaults {
		byID[def.id] = DevService{
			ID:          def.id,
			Name:        def.name,
			Description: def.desc,
			Status:      "not-installed",
			ServicePort: def.servicePort,
			WebUIPort:   def.webUIPort,
		}
	}
	merge := func(item DevService) {
		cur, ok := byID[item.ID]
		if !ok {
			return
		}
		// Running beats stopped; stopped beats not-installed.
		rank := func(st string) int {
			switch st {
			case "running":
				return 3
			case "stopped":
				return 2
			default:
				return 1
			}
		}
		if rank(item.Status) > rank(cur.Status) || (rank(item.Status) == rank(cur.Status) && cur.Source == "" && item.Source != "") {
			if item.Name != "" {
				cur.Name = item.Name
			}
			cur.Status = item.Status
			if item.Source != "" {
				cur.Source = item.Source
			}
			if item.ContainerID != "" {
				cur.ContainerID = item.ContainerID
			}
			if item.BinaryPath != "" {
				cur.BinaryPath = item.BinaryPath
			}
			if item.ServicePort != "" {
				cur.ServicePort = item.ServicePort
			}
			if item.WebUIPort != "" {
				cur.WebUIPort = item.WebUIPort
			}
			byID[item.ID] = cur
		}
	}
	if s != nil {
		if st, ok := s.Tool("databases"); ok && st.Databases != nil {
			for _, svc := range st.Databases.DevServices {
				merge(svc)
			}
		}
		if st, ok := s.Tool("docker"); ok && st.Docker != nil {
			for _, svc := range st.Docker.DevServices {
				merge(svc)
			}
		}
	}
	out := make([]DevService, 0, len(devServiceDefaults))
	for _, def := range devServiceDefaults {
		out = append(out, byID[def.id])
	}
	return out
}
