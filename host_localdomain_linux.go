//go:build linux

package main

import "github.com/Blinks44/hearth/internal/localproxy"

// localDomainProxyPorts picks loopback listener ports for Linux.
// When standard ports are enabled and the binary has cap_net_bind_service,
// Hearth binds 80/443 directly; otherwise it falls back to 18080/18443.
func localDomainProxyPorts(standard, standardReady, _, _ bool) (httpPort, httpsPort int, displayStandard, enableDNS bool) {
	if standard && standardReady {
		return localproxy.StandardHTTPPort, localproxy.StandardHTTPSPort, true, false
	}
	return localproxy.DefaultHTTPPort, localproxy.DefaultHTTPSPort, false, false
}
