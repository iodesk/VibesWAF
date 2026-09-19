package handler

import (
	"net/http"
	"testing"

	"github.com/iodesk/VibesWAF/internal/domain/app"
)

func TestUpstreamBaseURL(t *testing.T) {
	cases := []struct {
		name   string
		host   string
		port   int
		scheme string
		want   string
	}{
		{name: "hostname default port", host: "backend.internal", port: 80, scheme: "http", want: "http://backend.internal"},
		{name: "hostname tls default port", host: "backend.internal", port: 443, scheme: "https", want: "https://backend.internal"},
		{name: "hostname custom port", host: "backend.internal", port: 8080, scheme: "http", want: "http://backend.internal:8080"},
		{name: "ipv4", host: "10.0.0.7", port: 8080, scheme: "http", want: "http://10.0.0.7:8080"},
		{name: "ipv6 literal", host: "::1", port: 8080, scheme: "http", want: "http://[::1]:8080"},
		{name: "ipv6 literal bracketed", host: "[::1]", port: 8080, scheme: "http", want: "http://[::1]:8080"},
		{name: "ipv6 full", host: "2001:db8::7", port: 443, scheme: "https", want: "https://[2001:db8::7]"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := app.Upstream{Scheme: tc.scheme, Host: tc.host, Port: tc.port}
			got := upstreamBaseURL(u)
			if got != tc.want {
				t.Fatalf("upstreamBaseURL(%+v) = %q, want %q", u, got, tc.want)
			}
			if _, err := http.NewRequest("GET", got+"/", nil); err != nil {
				t.Fatalf("upstreamBaseURL(%+v) = %q, not a parseable URL: %v", u, got, err)
			}
		})
	}
}
