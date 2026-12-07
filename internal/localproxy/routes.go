// Package localproxy runs Hearth's loopback-only HTTP/HTTPS reverse proxy and
// optional loopback UDP DNS responder for *.test domains.
package localproxy

import (
	"fmt"
	"strings"
)

const (
	// DefaultHTTPPort is the unprivileged loopback HTTP port used by default.
	DefaultHTTPPort = 18080
	// DefaultHTTPSPort is the unprivileged loopback HTTPS port used by default.
	DefaultHTTPSPort = 18443
	// StandardHTTPPort is the standard HTTP port (80).
	StandardHTTPPort = 80
	// StandardHTTPSPort is the standard HTTPS port (443).
	StandardHTTPSPort = 443
	// DefaultDNSPort is the loopback UDP port used for macOS /etc/resolver/test.
	DefaultDNSPort = 15353

	ZoneLocalhost = "localhost"
	ZoneTest      = "test"
)

// Route maps a local hostname (<Slug>.<Zone>) to a loopback target port.
type Route struct {
	Slug        string
	Zone        string
	ProjectPath string
	ProjectName string
	// TargetPort is the local TCP port on 127.0.0.1 to proxy to. Zero means the
	// target service is currently stopped; the proxy renders a helpful error page.
	TargetPort  int
	TargetLabel string
}

// Host returns the normalized lowercase hostname for this route.
func (r Route) Host() string {
	return Host(r.Slug, r.Zone)
}

// NormalizeZone returns "test" if zone is "test", otherwise "localhost".
func NormalizeZone(zone string) string {
	if strings.EqualFold(strings.TrimSpace(zone), ZoneTest) {
		return ZoneTest
	}
	return ZoneLocalhost
}

// Slugify converts a project or service name into a safe RFC 1123 DNS label.
func Slugify(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	prevDash := false
	for _, r := range name {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		case !prevDash && b.Len() > 0:
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= 63 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "app"
	}
	return out
}

// Host builds the lowercase hostname "<slug>.<zone>".
func Host(slug, zone string) string {
	return Slugify(slug) + "." + NormalizeZone(zone)
}

// FormatURL formats the user-facing HTTPS URL for a route.
// When displayStandard is true or httpsPort is 443, the port suffix is omitted.
func FormatURL(slug, zone string, httpsPort int, displayStandard bool) string {
	h := Host(slug, zone)
	if displayStandard || httpsPort == StandardHTTPSPort {
		return "https://" + h
	}
	if httpsPort <= 0 {
		httpsPort = DefaultHTTPSPort
	}
	return fmt.Sprintf("https://%s:%d", h, httpsPort)
}
