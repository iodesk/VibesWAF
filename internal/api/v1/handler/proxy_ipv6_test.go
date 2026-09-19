package handler

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/iodesk/VibesWAF/internal/domain/app"
)

// ipv6Upstream serves handler on [::1] and returns the upstream entry plus its
// base URL (http://[::1]:port) so tests can assert on absolute upstream links.
func ipv6Upstream(t *testing.T, handler http.Handler) (app.Upstream, string) {
	t.Helper()

	listener, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}

	server := httptest.NewUnstartedServer(handler)
	server.Listener.Close()
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)

	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse upstream url: %v", err)
	}
	host, portStr, err := net.SplitHostPort(parsed.Host)
	if err != nil {
		t.Fatalf("split host/port: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}
	if host != "::1" {
		t.Fatalf("upstream host = %q, want the IPv6 literal ::1", host)
	}

	upstream := app.Upstream{Scheme: "http", Host: host, Port: port, Weight: 1, Enabled: true}
	return upstream, "http://" + net.JoinHostPort(host, strconv.Itoa(port))
}

func TestProxyToUpstreamIPv6Upstream(t *testing.T) {
	upstream, _ := ipv6Upstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ipv6-upstream-body"))
	}))

	h := &WAFHandler{appConfig: nopAppConfig{}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "http://example.com/", nil)

	h.proxyToUpstream(rec, req, &app.App{}, upstream, "1.2.3.4")

	body, _ := io.ReadAll(rec.Result().Body)
	t.Logf("HTTP path through IPv6 upstream: status=%d body=%q", rec.Code, string(body))
	if string(body) != "ipv6-upstream-body" {
		t.Fatalf("body = %q, want the upstream payload (dial to an IPv6 literal must succeed)", body)
	}
}

func TestProxyToUpstreamStripsIPv6LocationPrefix(t *testing.T) {
	var base string
	upstream, base := ipv6Upstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", base+"/internal/real")
		w.WriteHeader(http.StatusFound)
	}))

	application := &app.App{
		Config: app.AppConfig{
			Advanced: app.AdvancedConfig{UpstreamPath: "/internal"},
		},
	}

	h := &WAFHandler{appConfig: nopAppConfig{}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "http://example.com/", nil)

	h.proxyToUpstream(rec, req, application, upstream, "1.2.3.4")

	if got := rec.Header().Get("Location"); got != "/real" {
		t.Fatalf("Location = %q, want /real (absolute IPv6 upstream URL must be stripped)", got)
	}
}

func TestProxyWebSocketIPv6Upstream(t *testing.T) {
	upstream, _ := ipv6Upstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("upgrade-refused"))
	}))

	h := &WAFHandler{appConfig: nopAppConfig{}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "http://example.com/ws", nil)

	h.proxyWebSocket(rec, req, nil, upstream, "1.2.3.4")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 — 502 means the dial to the IPv6 literal failed", rec.Code)
	}
	if body := rec.Body.String(); body != "upgrade-refused" {
		t.Fatalf("body = %q, want the upstream response body", body)
	}
}
