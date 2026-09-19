package app

import "testing"

func TestUpstreamAddr(t *testing.T) {
	cases := []struct {
		name string
		host string
		port int
		addr string
		url  string
		tls  string
	}{
		{name: "hostname", host: "backend.internal", port: 8080, addr: "backend.internal:8080", url: "backend.internal", tls: "backend.internal"},
		{name: "ipv4", host: "10.0.0.7", port: 443, addr: "10.0.0.7:443", url: "10.0.0.7", tls: "10.0.0.7"},
		{name: "ipv6", host: "::1", port: 8080, addr: "[::1]:8080", url: "[::1]", tls: "::1"},
		{name: "ipv6 full", host: "2001:db8::7", port: 9000, addr: "[2001:db8::7]:9000", url: "[2001:db8::7]", tls: "2001:db8::7"},
		{name: "ipv6 bracketed", host: "[::1]", port: 8080, addr: "[::1]:8080", url: "[::1]", tls: "::1"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := Upstream{Host: tc.host, Port: tc.port}

			if got := u.Addr(); got != tc.addr {
				t.Errorf("Addr() = %q, want %q", got, tc.addr)
			}
			if got := u.HostForURL(); got != tc.url {
				t.Errorf("HostForURL() = %q, want %q", got, tc.url)
			}
			if got := u.Hostname(); got != tc.tls {
				t.Errorf("Hostname() = %q, want %q", got, tc.tls)
			}
		})
	}
}
