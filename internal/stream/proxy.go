package stream

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/iodesk/VibesWAF/internal/config"
	"github.com/iodesk/VibesWAF/internal/domain/app"
	"github.com/iodesk/VibesWAF/internal/domain/ip_access"
	"github.com/iodesk/VibesWAF/internal/logger"
	"github.com/iodesk/VibesWAF/internal/pipeline"
)

type IPChecker interface {
	CheckIP(appID string, ip string) (*ip_access.IPAccessRule, error)
}

type Logger interface {
	Log(entry logger.LogEntry)
}

type GeoLookup interface {
	Lookup(ip string) (*GeoResult, error)
}

type LimitResult struct {
	Allowed bool
	Checked bool
	Stage   string
	Reason  string
}

type SessionLimiter interface {
	CheckStreamLimit(appID, clientIP, proto string) LimitResult
}

type GeoResult struct {
	Country     string
	CountryCode string
	ASN         uint
	ASNOrg      string
}

type Proxy struct {
	ipChecker IPChecker
	logger    Logger
	geo       GeoLookup
	limiter   SessionLimiter
	appCfg    *config.AppConfig
	listeners map[string]net.Listener
	udpConns  map[string]*net.UDPConn
	mu        sync.Mutex
	stopCh    chan struct{}
}

func (p *Proxy) SetSessionLimiter(limiter SessionLimiter) {
	p.limiter = limiter
}

func NewProxy(ipChecker IPChecker, log Logger, geo GeoLookup) *Proxy {
	return &Proxy{
		ipChecker: ipChecker,
		logger:    log,
		geo:       geo,
		appCfg:    config.GetAppConfig(),
		listeners: make(map[string]net.Listener),
		udpConns:  make(map[string]*net.UDPConn),
		stopCh:    make(chan struct{}),
	}
}

func (p *Proxy) StartForApp(a *app.App) error {
	if !a.IsStream() {
		return nil
	}

	scheme := a.StreamScheme()
	listenAddr := fmt.Sprintf(":%d", a.Config.BackendPort)

	switch scheme {
	case "tcp":
		return p.startTCP(a, listenAddr)
	case "udp":
		return p.startUDP(a, listenAddr)
	}
	return nil
}

func (p *Proxy) StopForApp(appID string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if ln, ok := p.listeners[appID]; ok {
		ln.Close()
		delete(p.listeners, appID)
		p.appCfg.LogInfo("[STREAM] Stopped TCP listener for app=%s", appID)
	}

	if conn, ok := p.udpConns[appID]; ok {
		conn.Close()
		delete(p.udpConns, appID)
		p.appCfg.LogInfo("[STREAM] Stopped UDP listener for app=%s", appID)
	}
}

func (p *Proxy) Close() {
	close(p.stopCh)
	p.mu.Lock()
	defer p.mu.Unlock()

	for id, ln := range p.listeners {
		ln.Close()
		delete(p.listeners, id)
	}
	for id, conn := range p.udpConns {
		conn.Close()
		delete(p.udpConns, id)
	}
}

func (p *Proxy) startTCP(a *app.App, listenAddr string) error {
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return fmt.Errorf("failed to listen tcp %s: %w", listenAddr, err)
	}

	p.mu.Lock()
	p.listeners[a.ID] = ln
	p.mu.Unlock()

	p.appCfg.LogInfo("[STREAM] TCP listening on %s for app=%s (backend port)", listenAddr, a.ID)

	go p.acceptTCP(a, ln)
	return nil
}

func (p *Proxy) acceptTCP(a *app.App, ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-p.stopCh:
				return
			default:
			}
			if opErr, ok := err.(*net.OpError); ok && opErr.Err.Error() == "use of closed network connection" {
				return
			}
			p.appCfg.LogError("[STREAM] TCP accept error app=%s: %v", a.ID, err)
			continue
		}

		go p.handleTCPConn(a, conn)
	}
}

func (p *Proxy) handleTCPConn(a *app.App, clientConn net.Conn) {
	defer clientConn.Close()

	if !a.Serving() {
		p.appCfg.LogInfo("[STREAM] Refused connection for disabled app=%s", a.ID)
		return
	}

	startTime := time.Now()

	clientIP, readConn, isProxy := readProxyProtocolHeader(clientConn)
	if !isProxy {
		clientIP = extractIP(clientConn.RemoteAddr().String())
		readConn = clientConn
	}

	trace := newStreamTrace("stream_tcp", a.Domain, clientIP)

	allowed, accessStage := p.checkAccess(a, clientIP)
	trace.Stages = append(trace.Stages, accessStage)
	if !allowed {
		p.appCfg.LogInfo("[STREAM] TCP blocked ip=%s app=%s", clientIP, a.ID)
		p.logStream(a.ID, clientIP, a.Domain, "block", "ip_access", 0, startTime, trace)
		return
	}

	limitAllowed, limitReason := p.checkSessionLimits(trace, a.ID, clientIP, traceProto(trace))
	if !limitAllowed {
		p.appCfg.LogInfo("[STREAM] TCP blocked ip=%s app=%s reason=%s", clientIP, a.ID, limitReason)
		p.logStream(a.ID, clientIP, a.Domain, "block", limitReason, 0, startTime, trace)
		return
	}

	upstream := a.PickUpstream(clientIP)
	if upstream == nil {
		trace.Stages = append(trace.Stages, pipeline.StageTrace{Stage: "upstream", Result: "BLOCK", Reason: "no_upstream"})
		p.appCfg.LogWarn("[STREAM] No upstream available app=%s", a.ID)
		p.logStream(a.ID, clientIP, a.Domain, "block", "no_upstream", 0, startTime, trace)
		return
	}

	targetAddr := upstream.Addr()
	dialStart := time.Now()
	upstreamConn, err := net.DialTimeout("tcp", targetAddr, 5*time.Second)
	dialMs := int(time.Since(dialStart).Milliseconds())
	if err != nil {
		trace.Stages = append(trace.Stages, pipeline.StageTrace{Stage: "upstream", Result: "BLOCK", Reason: "upstream_unreachable", Evidence: map[string]any{"target": targetAddr, "dial_ms": dialMs, "error": err.Error()}})
		p.appCfg.LogError("[STREAM] TCP dial upstream failed app=%s target=%s: %v", a.ID, targetAddr, err)
		p.logStream(a.ID, clientIP, a.Domain, "block", "upstream_unreachable", 0, startTime, trace)
		return
	}
	trace.Stages = append(trace.Stages, pipeline.StageTrace{Stage: "upstream", Result: "PASS", Reason: "connected", Evidence: map[string]any{"target": targetAddr, "dial_ms": dialMs}})
	defer upstreamConn.Close()

	p.appCfg.LogDebug("[STREAM] TCP connected ip=%s -> %s app=%s", clientIP, targetAddr, a.ID)

	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		io.Copy(upstreamConn, readConn)
		if tc, ok := upstreamConn.(*net.TCPConn); ok {
			tc.CloseWrite()
		}
	}()

	go func() {
		defer wg.Done()
		io.Copy(clientConn, upstreamConn)
		if tc, ok := clientConn.(*net.TCPConn); ok {
			tc.CloseWrite()
		}
	}()

	wg.Wait()

	totalLatency := int(time.Since(startTime).Milliseconds())
	p.logStream(a.ID, clientIP, a.Domain, "allow", "stream_tcp", totalLatency, startTime, trace)
}

func (p *Proxy) startUDP(a *app.App, listenAddr string) error {
	addr, err := net.ResolveUDPAddr("udp", listenAddr)
	if err != nil {
		return fmt.Errorf("failed to resolve udp addr %s: %w", listenAddr, err)
	}

	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		return fmt.Errorf("failed to listen udp %s: %w", listenAddr, err)
	}

	p.mu.Lock()
	p.udpConns[a.ID] = conn
	p.mu.Unlock()

	p.appCfg.LogInfo("[STREAM] UDP listening on %s for app=%s (backend port)", listenAddr, a.ID)

	go p.handleUDP(a, conn)
	return nil
}

func (p *Proxy) handleUDP(a *app.App, serverConn *net.UDPConn) {
	buf := make([]byte, 65535)
	sessions := &sync.Map{}

	if !a.Serving() {
		p.appCfg.LogInfo("[STREAM] Ignoring packets for disabled app=%s", a.ID)
		return
	}

	for {
		n, clientAddr, err := serverConn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-p.stopCh:
				return
			default:
			}
			p.appCfg.LogError("[STREAM] UDP read error app=%s: %v", a.ID, err)
			continue
		}

		clientIP := clientAddr.IP.String()

		trace := newStreamTrace("stream_udp", a.Domain, clientIP)

		allowed, accessStage := p.checkAccess(a, clientIP)
		trace.Stages = append(trace.Stages, accessStage)
		if !allowed {
			p.appCfg.LogInfo("[STREAM] UDP blocked ip=%s app=%s", clientIP, a.ID)
			p.logStream(a.ID, clientIP, a.Domain, "block", "ip_access", 0, time.Now(), trace)
			continue
		}

		upstream := a.PickUpstream(clientIP)
		if upstream == nil {
			continue
		}

		targetAddr := upstream.Addr()
		sessionKey := clientAddr.String()

		val, loaded := sessions.LoadOrStore(sessionKey, nil)
		if !loaded {
			limitAllowed, limitReason := p.checkSessionLimits(trace, a.ID, clientIP, traceProto(trace))
			if !limitAllowed {
				sessions.Delete(sessionKey)
				p.appCfg.LogInfo("[STREAM] UDP blocked ip=%s app=%s reason=%s", clientIP, a.ID, limitReason)
				p.logStream(a.ID, clientIP, a.Domain, "block", limitReason, 0, time.Now(), trace)
				continue
			}

			upstreamAddr, err := net.ResolveUDPAddr("udp", targetAddr)
			if err != nil {
				sessions.Delete(sessionKey)
				continue
			}
			dialStart := time.Now()
			upstreamConn, err := net.DialUDP("udp", nil, upstreamAddr)
			dialMs := int(time.Since(dialStart).Milliseconds())
			if err != nil {
				sessions.Delete(sessionKey)
				continue
			}
			sessions.Store(sessionKey, upstreamConn)

			trace.Stages = append(trace.Stages, pipeline.StageTrace{Stage: "upstream", Result: "PASS", Reason: "connected", Evidence: map[string]any{"target": targetAddr, "dial_ms": dialMs}})
			p.logStream(a.ID, clientIP, a.Domain, "allow", "stream_udp", 0, time.Now(), trace)

			go func(uc *net.UDPConn, ca *net.UDPAddr) {
				defer uc.Close()
				defer sessions.Delete(sessionKey)
				reply := make([]byte, 65535)
				uc.SetReadDeadline(time.Now().Add(30 * time.Second))
				for {
					rn, err := uc.Read(reply)
					if err != nil {
						return
					}
					serverConn.WriteToUDP(reply[:rn], ca)
					uc.SetReadDeadline(time.Now().Add(30 * time.Second))
				}
			}(upstreamConn, clientAddr)

			val = upstreamConn
		}

		if upstreamConn, ok := val.(*net.UDPConn); ok && upstreamConn != nil {
			upstreamConn.Write(buf[:n])
		}
	}
}

func (p *Proxy) checkSessionLimits(trace *pipeline.PipelineTrace, appID, clientIP, proto string) (bool, string) {
	if p.limiter == nil {
		return true, ""
	}

	res := p.limiter.CheckStreamLimit(appID, clientIP, proto)
	if !res.Checked {
		return true, ""
	}

	stage := res.Stage
	if stage == "" {
		stage = "rate_limit"
	}

	if !res.Allowed {
		trace.Stages = append(trace.Stages, pipeline.StageTrace{Stage: stage, Result: "BLOCK", Reason: res.Reason})
		return false, res.Reason
	}

	trace.Stages = append(trace.Stages, pipeline.StageTrace{Stage: stage, Result: "PASS"})
	return true, ""
}

func (p *Proxy) checkAccess(a *app.App, clientIP string) (bool, pipeline.StageTrace) {
	if a.UnderAttackMode {
		return false, pipeline.StageTrace{Stage: "under_attack", Result: "BLOCK", Reason: "under_attack_mode"}
	}

	if p.ipChecker != nil {
		rule, err := p.ipChecker.CheckIP(a.ID, clientIP)
		if err != nil {
			return true, pipeline.StageTrace{Stage: "ip_access_rule", Result: "ERROR", Reason: err.Error()}
		}
		if rule != nil && rule.Action == "block" {
			reason := rule.Description
			if reason == "" {
				reason = "ip_rule_block"
			}
			evidence := map[string]any{
				"matched_rule": rule.Description,
				"ip_range":     rule.IPRange,
				"action":       rule.Action,
			}
			return false, pipeline.StageTrace{Stage: "ip_access_rule", Result: "BLOCK", Reason: reason, RuleID: fmt.Sprint(rule.ID), Evidence: evidence}
		}
	}

	return true, pipeline.StageTrace{Stage: "ip_access_rule", Result: "PASS", Reason: "no_block_rule"}
}

func traceProto(trace *pipeline.PipelineTrace) string {
	if trace != nil && trace.Request != nil {
		return trace.Request.Path
	}
	return "stream_tcp"
}

func newStreamTrace(proto, host, clientIP string) *pipeline.PipelineTrace {
	trace := pipeline.NewPipelineTrace()
	trace.Phase = "stream"
	trace.Request = &pipeline.RequestMetadata{IP: clientIP, Host: host, Path: proto}
	return trace
}

func serializeStreamTrace(trace *pipeline.PipelineTrace, decision string) string {
	if trace == nil {
		return ""
	}
	trace.Decision = decision
	b, err := json.Marshal(trace)
	if err != nil {
		return ""
	}
	return string(b)
}

func (p *Proxy) logStream(appID, clientIP, host, action, reason string, latency int, startTime time.Time, trace *pipeline.PipelineTrace) {
	if p.logger == nil {
		return
	}

	entry := logger.LogEntry{
		TS:      startTime,
		IP:      clientIP,
		Host:    host,
		Path:    "stream",
		Action:  action,
		Reason:  reason,
		Status:  0,
		Latency: latency,
		AppID:   appID,
	}

	if p.geo != nil {
		if geoResult, err := p.geo.Lookup(clientIP); err == nil {
			entry.Country = geoResult.CountryCode
			entry.ASN = uint32(geoResult.ASN)
			entry.ASNOrg = geoResult.ASNOrg
		}
	}

	entry.PipelineTrace = serializeStreamTrace(trace, action)

	p.logger.Log(entry)
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	return c.r.Read(p)
}

func extractIP(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return host
}

func readProxyProtocolHeader(conn net.Conn) (string, net.Conn, bool) {
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	defer conn.SetReadDeadline(time.Time{})

	br := bufio.NewReaderSize(conn, 128)
	prefix, err := br.Peek(6)
	if err != nil {
		return "", conn, false
	}

	if string(prefix) != "PROXY " {
		return "", conn, false
	}

	line, err := br.ReadString('\n')
	if err != nil {
		return "", conn, false
	}

	line = strings.TrimRight(line, "\r\n")
	parts := strings.Fields(line)
	if len(parts) < 3 {
		return "", conn, false
	}

	return parts[2], &bufferedConn{Conn: conn, r: br}, true
}
