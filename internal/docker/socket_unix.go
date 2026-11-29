//go:build !windows

package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	maxSocketResponseBytes = 16 << 20
	maxSocketClients       = 16
)

var (
	socketClientsMu sync.Mutex
	socketClients   = map[string]*http.Client{}
)

func unixSocketPath(endpoint string) (string, bool) {
	if !strings.HasPrefix(endpoint, "unix:///") {
		return "", false
	}
	return strings.TrimPrefix(endpoint, "unix://"), true
}

func socketClient(sockPath string) *http.Client {
	socketClientsMu.Lock()
	defer socketClientsMu.Unlock()
	if client, ok := socketClients[sockPath]; ok {
		return client
	}
	if len(socketClients) >= maxSocketClients {
		for k, old := range socketClients {
			if tr, ok := old.Transport.(*http.Transport); ok {
				tr.CloseIdleConnections()
			}
			delete(socketClients, k)
		}
	}
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	client := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, "unix", sockPath)
			},
			MaxIdleConns:        8,
			MaxIdleConnsPerHost: 8,
			IdleConnTimeout:     30 * time.Second,
			DisableCompression:  true,
		},
	}
	socketClients[sockPath] = client
	return client
}

func socketGetJSON(ctx context.Context, endpoint, path string, out any) (int, error) {
	sockPath, ok := unixSocketPath(endpoint)
	if !ok {
		return 0, errSocketUnsupported
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker"+path, nil)
	if err != nil {
		return 0, fmt.Errorf("docker socket request %s: %w", path, err)
	}
	resp, err := socketClient(sockPath).Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSocketResponseBytes+1))
	if err != nil {
		return resp.StatusCode, fmt.Errorf("docker socket read %s: %w", path, err)
	}
	if len(body) > maxSocketResponseBytes {
		return resp.StatusCode, fmt.Errorf("docker socket %s: response too large", path)
	}
	if resp.StatusCode == http.StatusOK && out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return resp.StatusCode, fmt.Errorf("docker socket decode %s: %w", path, err)
		}
	}
	return resp.StatusCode, nil
}

func isSocketPermissionDenied(err error) bool {
	return errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM)
}

func isSocketTransportError(err error) bool {
	if err == nil {
		return false
	}
	if isSocketPermissionDenied(err) || errors.Is(err, os.ErrNotExist) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	var opErr *net.OpError
	return errors.As(err, &opErr)
}
