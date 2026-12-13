//go:build windows

package main

import "github.com/Blinks44/hearth/internal/localproxy"

// localDomainProxyPorts picks loopback listener ports for Windows.
// Windows permits unprivileged processes to bind 127.0.0.1:80/443 directly.
func localDomainProxyPorts(standard, _, _, _ bool) (httpPort, httpsPort int, displayStandard, enableDNS bool) {
	if standard {
		return localproxy.StandardHTTPPort, localproxy.StandardHTTPSPort, true, false
	}
	return localproxy.DefaultHTTPPort, localproxy.DefaultHTTPSPort, false, false
}
