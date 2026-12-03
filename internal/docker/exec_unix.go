//go:build !windows

package docker

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

func dialDockerEndpoint(ctx context.Context, endpoint string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if sockPath, ok := unixSocketPath(endpoint); ok {
		return dialer.DialContext(ctx, "unix", sockPath)
	}
	if host, ok := tcpEndpointHost(endpoint); ok {
		return dialer.DialContext(ctx, "tcp", host)
	}
	return nil, fmt.Errorf("docker exec: unsupported endpoint %q", endpoint)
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
