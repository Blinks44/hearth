//go:build darwin

package main

import "github.com/Blinks44/hearth/internal/localproxy"

// localDomainProxyPorts picks loopback listener ports for macOS.
// macOS uses pf to redirect 80/443 -> 18080/18443 so Hearth never needs root
// privileges to bind sockets. The embedded *.test DNS responder runs only when
// the user selected .test and /etc/resolver/test is installed.
func localDomainProxyPorts(standard, standardReady, testZone, testZoneReady bool) (httpPort, httpsPort int, displayStandard, enableDNS bool) {
	return localproxy.DefaultHTTPPort, localproxy.DefaultHTTPSPort, standard && standardReady, testZone && testZoneReady
}
