package handler

import (
	"fmt"

	"github.com/iodesk/VibesWAF/internal/domain/app"
)

// upstreamBaseURL returns scheme://host[:port] with the default port omitted,
// bracketing IPv6 literals so the authority parses as a URL.
func upstreamBaseURL(u app.Upstream) string {
	base := u.Scheme + "://" + u.HostForURL()
	if u.Port != 80 && u.Port != 443 {
		base += fmt.Sprintf(":%d", u.Port)
	}
	return base
}
