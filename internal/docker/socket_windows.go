//go:build windows

package docker

import "context"

func unixSocketPath(string) (string, bool) {
	return "", false
}

func socketGetJSON(context.Context, string, string, any) (int, error) {
	return 0, errSocketUnsupported
}

func isSocketPermissionDenied(error) bool {
	return false
}

func isSocketTransportError(error) bool {
	return false
}
