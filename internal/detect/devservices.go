package detect

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/sysenv"
)

type devServiceProbe struct {
	id          string
	name        string
	binaries    []string
	processes   []string
	servicePort string
	webUIPort   string
}

var devServiceProbes = []devServiceProbe{
	{
		id:          "mailpit",
		name:        "Mailpit",
		binaries:    []string{"mailpit"},
		processes:   []string{"mailpit"},
		servicePort: "1025",
		webUIPort:   "8025",
	},
	{
		id:          "minio",
		name:        "MinIO",
		binaries:    []string{"minio", "rustfs"},
		processes:   []string{"minio", "rustfs"},
		servicePort: "9000",
		webUIPort:   "9001",
	},
	{
		id:          "meilisearch",
		name:        "Meilisearch",
		binaries:    []string{"meilisearch"},
		processes:   []string{"meilisearch"},
		servicePort: "7700",
		webUIPort:   "7700",
	},
	{
		id:          "rabbitmq",
		name:        "RabbitMQ",
		binaries:    []string{"rabbitmq-server"},
		processes:   []string{"beam.smp", "rabbitmq-server", "erl"},
		servicePort: "5672",
		webUIPort:   "15672",
	},
	{
		id:          "nats",
		name:        "NATS",
		binaries:    []string{"nats-server"},
		processes:   []string{"nats-server"},
		servicePort: "4222",
		webUIPort:   "8222",
	},
}

// detectLocalDevServices discovers installed binaries and active TCP listeners
// for auxiliary dev services without executing or connecting to them.
func detectLocalDevServices(term, gui sysenv.Env, d *inventory.DatabaseState) {
	if d == nil {
		return
	}
	for _, spec := range devServiceProbes {
		svc := inventory.DevService{
			ID:          spec.id,
			Name:        spec.name,
			Status:      "not-installed",
			ServicePort: spec.servicePort,
			WebUIPort:   spec.webUIPort,
		}
		for _, bin := range spec.binaries {
			f := newFinder(bin, term)
			f.lookPath(bin, term, gui)
			if len(f.ins) > 0 {
				in := f.ins[0]
				svc.BinaryPath = in.RealPath
				if svc.BinaryPath == "" {
					svc.BinaryPath = in.Path
				}
				svc.Source = in.Source.Manager
				if svc.Source == "" {
					svc.Source = "binary"
				}
				svc.Status = "stopped"
				if bin == "rustfs" {
					svc.Name = "RustFS"
				}
				break
			}
		}
		for _, l := range d.Listeners {
			proc := strings.ToLower(strings.TrimSuffix(filepath.Base(l.Process), ".exe"))
			matchedProc := proc != "" && slices.Contains(spec.processes, proc)
			// RabbitMQ runs on Erlang's beam.smp, so require its port to avoid false positives.
			if spec.id == "rabbitmq" && (proc == "beam.smp" || proc == "erl") {
				matchedProc = l.Port == "5672" || l.Port == "15672"
			}
			matchedPath := svc.BinaryPath != "" && l.Path != "" && filepath.Clean(l.Path) == filepath.Clean(svc.BinaryPath)
			if matchedProc || matchedPath {
				svc.Status = "running"
				if svc.Source == "" {
					svc.Source = "binary"
				}
				if l.Port == spec.webUIPort || (spec.id == "mailpit" && l.Port == "8025") {
					svc.WebUIPort = l.Port
				} else if l.Port != "" && l.Port != spec.webUIPort {
					svc.ServicePort = l.Port
				}
			}
		}
		if svc.Status != "not-installed" {
			d.DevServices = append(d.DevServices, svc)
		}
	}
}

func dockerDevServiceFromRow(id, name, image, state string, ports []string) (inventory.DevService, bool) {
	svcID := inventory.DevServiceIDFromImage(image)
	if svcID == "" {
		return inventory.DevService{}, false
	}
	status := "stopped"
	if state == "running" {
		status = "running"
	}
	svc := inventory.DevService{
		ID:          svcID,
		Status:      status,
		Source:      "docker",
		ContainerID: id,
	}
	for _, spec := range devServiceProbes {
		if spec.id != svcID {
			continue
		}
		svc.Name = spec.name
		svc.ServicePort = spec.servicePort
		svc.WebUIPort = spec.webUIPort
		if slices.Contains(ports, spec.webUIPort) {
			svc.WebUIPort = spec.webUIPort
		}
		if slices.Contains(ports, spec.servicePort) {
			svc.ServicePort = spec.servicePort
		} else if len(ports) > 0 && ports[0] != svc.WebUIPort {
			svc.ServicePort = ports[0]
		}
		break
	}
	if strings.Contains(strings.ToLower(image), "rustfs") {
		svc.Name = "RustFS"
	}
	_ = name
	return svc, true
}
