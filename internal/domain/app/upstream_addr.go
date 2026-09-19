package app

import (
	"net"
	"strconv"
	"strings"
)

// Hostname returns the upstream host without surrounding brackets,
// so both "::1" and "[::1]" are accepted as an IPv6 literal.
func (u Upstream) Hostname() string {
	if len(u.Host) > 1 && u.Host[0] == '[' && u.Host[len(u.Host)-1] == ']' {
		return u.Host[1 : len(u.Host)-1]
	}
	return u.Host
}

// HostForURL returns the host as it must appear in a URL authority:
// IPv6 literals are bracketed, hostnames and IPv4 addresses are unchanged.
func (u Upstream) HostForURL() string {
	host := u.Hostname()
	if strings.Contains(host, ":") {
		return "[" + host + "]"
	}
	return host
}

// Addr returns host:port, bracketing the IPv6 literal form.
func (u Upstream) Addr() string {
	return net.JoinHostPort(u.Hostname(), strconv.Itoa(u.Port))
}
