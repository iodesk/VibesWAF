package stream

import (
	"net"
	"testing"
	"time"

	"github.com/iodesk/VibesWAF/internal/domain/app"
)

func TestHandleTCPConnIPv6Upstream(t *testing.T) {
	listener, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	defer listener.Close()

	connected := make(chan struct{}, 1)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			select {
			case connected <- struct{}{}:
			default:
			}
			conn.Close()
		}
	}()

	upstreamPort := listener.Addr().(*net.TCPAddr).Port
	application := &app.App{Enabled: true, ID: "ipv6-app", Domain: "ipv6.local"}
	application.Config.Upstreams = []app.Upstream{{
		Scheme: "tcp", Host: "::1", Port: upstreamPort, Weight: 1, Enabled: true,
	}}

	proxy := NewProxy(nil, nil, nil)
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()

	done := make(chan struct{})
	go func() {
		proxy.handleTCPConn(application, serverConn)
		close(done)
	}()

	// Unblock readProxyProtocolHeader immediately: six non-"PROXY " bytes mean
	// plain TCP, so the test does not wait out the 3s PROXY-protocol peek.
	if _, err := clientConn.Write([]byte("hello!")); err != nil {
		t.Fatalf("write to client conn: %v", err)
	}

	select {
	case <-connected:
	case <-time.After(2 * time.Second):
		clientConn.Close()
		<-done
		t.Fatal("upstream never received a connection: IPv6 literal was not bracketed")
	}

	clientConn.Close()
	<-done
}
