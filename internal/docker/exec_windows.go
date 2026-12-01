//go:build windows

package docker

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/Microsoft/go-winio"
)

func dialDockerEndpoint(ctx context.Context, endpoint string) (net.Conn, error) {
	if pipePath, ok := npipePath(endpoint); ok {
		return winio.DialPipeContext(ctx, pipePath)
	}
	if host, ok := tcpEndpointHost(endpoint); ok {
		dialer := &net.Dialer{Timeout: 5 * time.Second}
		return dialer.DialContext(ctx, "tcp", host)
	}
	return nil, fmt.Errorf("docker exec: unsupported endpoint %q", endpoint)
}

func npipePath(endpoint string) (string, bool) {
	switch {
	case strings.HasPrefix(endpoint, "npipe://"):
		raw := strings.TrimPrefix(endpoint, "npipe://")
		raw = strings.ReplaceAll(raw, "/", `\`)
		if strings.HasPrefix(raw, `\\`) {
			return raw, true
		}
		return `\` + raw, true
	case strings.HasPrefix(endpoint, `\\.\pipe\`):
		return endpoint, true
	default:
		return "", false
	}
}

func tcpEndpointHost(endpoint string) (string, bool) {
	if !strings.HasPrefix(endpoint, "tcp://") && !strings.HasPrefix(endpoint, "http://") {
		return "", false
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return "", false
	}
	return u.Host, true
}
