package stream

import (
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/iodesk/VibesWAF/internal/domain/app"
	"github.com/iodesk/VibesWAF/internal/domain/ip_access"
	"github.com/iodesk/VibesWAF/internal/logger"
)

type recordingLogger struct {
	entries []logger.LogEntry
}

func (r *recordingLogger) Log(entry logger.LogEntry) {
	r.entries = append(r.entries, entry)
}

type fakeIPChecker struct {
	rule *ip_access.IPAccessRule
	err  error
}

func (f fakeIPChecker) CheckIP(appID string, ip string) (*ip_access.IPAccessRule, error) {
	return f.rule, f.err
}

type streamTraceJSON struct {
	Phase    string `json:"phase"`
	Decision string `json:"decision"`
	Request  *struct {
		IP   string `json:"ip"`
		Host string `json:"host"`
		Path string `json:"path"`
	} `json:"request"`
	Stages []struct {
		Stage    string `json:"stage"`
		Result   string `json:"result"`
		Reason   string `json:"reason"`
		RuleID   string `json:"rule_id"`
		Evidence any    `json:"evidence"`
	} `json:"stages"`
}

func runStreamConn(t *testing.T, proxy *Proxy, application *app.App, firstWrite string) {
	t.Helper()

	clientConn, serverConn := net.Pipe()
	done := make(chan struct{})
	go func() {
		proxy.handleTCPConn(application, serverConn)
		close(done)
	}()

	if _, err := clientConn.Write([]byte(firstWrite)); err != nil {
		t.Fatalf("write to client conn: %v", err)
	}
	clientConn.Close()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("handleTCPConn did not finish")
	}
}

func TestStreamTraceBlockedByIPRule(t *testing.T) {
	rec := &recordingLogger{}
	proxy := NewProxy(fakeIPChecker{rule: &ip_access.IPAccessRule{ID: 7, Action: "block", IPRange: "1.2.3.0/24"}}, rec, nil)
	application := &app.App{Enabled: true, ID: "trace-block", Domain: "stream.local"}

	runStreamConn(t, proxy, application, "PROXY TCP4 1.2.3.4 5.6.7.8 1111 2222\r\n")

	if len(rec.entries) != 1 {
		t.Fatalf("expected exactly one log entry, got %d", len(rec.entries))
	}
	entry := rec.entries[0]
	if entry.Action != "block" || entry.Reason != "ip_access" {
		t.Fatalf("action/reason changed: %s/%s", entry.Action, entry.Reason)
	}
	if entry.PipelineTrace == "" {
		t.Fatal("PipelineTrace is empty for a blocked stream session")
	}
	t.Logf("log row: action=%s reason=%s trace=%s", entry.Action, entry.Reason, entry.PipelineTrace)

	var trace streamTraceJSON
	if err := json.Unmarshal([]byte(entry.PipelineTrace), &trace); err != nil {
		t.Fatalf("PipelineTrace is not valid JSON: %v", err)
	}
	if trace.Phase != "stream" || trace.Decision != "block" {
		t.Fatalf("phase/decision wrong: %s/%s", trace.Phase, trace.Decision)
	}
	if trace.Request == nil || trace.Request.IP != "1.2.3.4" || trace.Request.Path != "stream_tcp" {
		t.Fatalf("request metadata wrong: %+v", trace.Request)
	}
	if len(trace.Stages) != 1 {
		t.Fatalf("expected one stage, got %d", len(trace.Stages))
	}
	if trace.Stages[0].Stage != "ip_access_rule" || trace.Stages[0].Result != "BLOCK" || trace.Stages[0].RuleID != "7" {
		t.Fatalf("ip_access stage wrong: %+v", trace.Stages[0])
	}
}

func TestStreamTraceUnderAttackUsesOwnStage(t *testing.T) {
	rec := &recordingLogger{}
	proxy := NewProxy(nil, rec, nil)
	application := &app.App{Enabled: true, ID: "trace-under-attack", Domain: "stream.local", UnderAttackMode: true}

	runStreamConn(t, proxy, application, "PROXY TCP4 1.2.3.4 5.6.7.8 1111 2222\r\n")

	if len(rec.entries) != 1 {
		t.Fatalf("expected exactly one log entry, got %d", len(rec.entries))
	}
	var trace streamTraceJSON
	if err := json.Unmarshal([]byte(rec.entries[0].PipelineTrace), &trace); err != nil {
		t.Fatalf("PipelineTrace is not valid JSON: %v", err)
	}
	if len(trace.Stages) != 1 || trace.Stages[0].Stage != "under_attack" || trace.Stages[0].Reason != "under_attack_mode" {
		t.Fatalf("under_attack stage wrong: %+v", trace.Stages)
	}
}

func TestStreamTraceAllowedContainsUpstreamStage(t *testing.T) {
	upstream, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen upstream: %v", err)
	}
	defer upstream.Close()

	go func() {
		for {
			conn, err := upstream.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()

	application := &app.App{Enabled: true, ID: "trace-allow", Domain: "stream.local"}
	application.Config.Upstreams = []app.Upstream{{
		Scheme: "tcp", Host: "127.0.0.1", Port: upstream.Addr().(*net.TCPAddr).Port, Weight: 1, Enabled: true,
	}}

	rec := &recordingLogger{}
	proxy := NewProxy(nil, rec, nil)

	runStreamConn(t, proxy, application, "PROXY TCP4 9.9.9.9 5.6.7.8 1111 2222\r\nhello")

	if len(rec.entries) != 1 {
		t.Fatalf("expected exactly one log entry, got %d", len(rec.entries))
	}
	entry := rec.entries[0]
	if entry.Action != "allow" || entry.Reason != "stream_tcp" {
		t.Fatalf("action/reason changed: %s/%s", entry.Action, entry.Reason)
	}

	var trace streamTraceJSON
	if err := json.Unmarshal([]byte(entry.PipelineTrace), &trace); err != nil {
		t.Fatalf("PipelineTrace is not valid JSON: %v", err)
	}
	if trace.Decision != "allow" || len(trace.Stages) != 2 {
		t.Fatalf("expected allow with two stages, got %s with %d", trace.Decision, len(trace.Stages))
	}
	if trace.Stages[0].Stage != "ip_access_rule" || trace.Stages[0].Result != "PASS" {
		t.Fatalf("ip_access stage wrong: %+v", trace.Stages[0])
	}
	if trace.Stages[1].Stage != "upstream" || trace.Stages[1].Result != "PASS" {
		t.Fatalf("upstream stage wrong: %+v", trace.Stages[1])
	}
}

func TestStreamTraceUpstreamUnreachableIsRecorded(t *testing.T) {
	dead, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := dead.Addr().(*net.TCPAddr).Port
	dead.Close()

	application := &app.App{Enabled: true, ID: "trace-dead", Domain: "stream.local"}
	application.Config.Upstreams = []app.Upstream{{
		Scheme: "tcp", Host: "127.0.0.1", Port: port, Weight: 1, Enabled: true,
	}}

	rec := &recordingLogger{}
	proxy := NewProxy(nil, rec, nil)

	runStreamConn(t, proxy, application, "PROXY TCP4 9.9.9.9 5.6.7.8 1111 2222\r\n")

	if len(rec.entries) != 1 {
		t.Fatalf("expected exactly one log entry, got %d", len(rec.entries))
	}
	if rec.entries[0].Action != "block" || rec.entries[0].Reason != "upstream_unreachable" {
		t.Fatalf("action/reason changed: %s/%s", rec.entries[0].Action, rec.entries[0].Reason)
	}

	var trace streamTraceJSON
	if err := json.Unmarshal([]byte(rec.entries[0].PipelineTrace), &trace); err != nil {
		t.Fatalf("PipelineTrace is not valid JSON: %v", err)
	}
	if len(trace.Stages) != 2 || trace.Stages[1].Stage != "upstream" || trace.Stages[1].Result != "BLOCK" {
		t.Fatalf("upstream failure stage wrong: %+v", trace.Stages)
	}
}

func TestStreamTraceCheckerErrorAllowsAndRecords(t *testing.T) {
	upstream, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen upstream: %v", err)
	}
	defer upstream.Close()

	go func() {
		for {
			conn, err := upstream.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()

	application := &app.App{Enabled: true, ID: "trace-err", Domain: "stream.local"}
	application.Config.Upstreams = []app.Upstream{{
		Scheme: "tcp", Host: "127.0.0.1", Port: upstream.Addr().(*net.TCPAddr).Port, Weight: 1, Enabled: true,
	}}

	rec := &recordingLogger{}
	proxy := NewProxy(fakeIPChecker{err: errors.New("checker down")}, rec, nil)

	runStreamConn(t, proxy, application, "PROXY TCP4 1.2.3.4 5.6.7.8 1111 2222\r\nhello")

	if len(rec.entries) != 1 {
		t.Fatalf("expected exactly one log entry, got %d", len(rec.entries))
	}
	if rec.entries[0].Action != "allow" {
		t.Fatalf("checker error must not block a stream session, got %s/%s", rec.entries[0].Action, rec.entries[0].Reason)
	}
	var trace streamTraceJSON
	if err := json.Unmarshal([]byte(rec.entries[0].PipelineTrace), &trace); err != nil {
		t.Fatalf("PipelineTrace is not valid JSON: %v", err)
	}
	if trace.Stages[0].Stage != "ip_access_rule" || trace.Stages[0].Result != "ERROR" {
		t.Fatalf("expected ERROR ip_access stage, got %+v", trace.Stages[0])
	}
}

type fakeLimiter struct {
	result   LimitResult
	gotProto string
	gotAppID string
}

func (f *fakeLimiter) CheckStreamLimit(appID, clientIP, proto string) LimitResult {
	f.gotProto = proto
	f.gotAppID = appID
	return f.result
}

func startFakeUpstream(t *testing.T) int {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen upstream: %v", err)
	}
	t.Cleanup(func() { listener.Close() })

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()

	return listener.Addr().(*net.TCPAddr).Port
}

func TestStreamLimitPenaltyBlocksSession(t *testing.T) {
	lim := &fakeLimiter{result: LimitResult{Checked: true, Stage: "flood", Reason: "flood_penalty_active"}}
	rec := &recordingLogger{}
	proxy := NewProxy(nil, rec, nil)
	proxy.SetSessionLimiter(lim)
	application := &app.App{Enabled: true, ID: "trace-penalty", Domain: "stream.local"}

	runStreamConn(t, proxy, application, "PROXY TCP4 1.2.3.4 5.6.7.8 1111 2222\r\n")

	if len(rec.entries) != 1 {
		t.Fatalf("expected exactly one log entry, got %d", len(rec.entries))
	}
	if rec.entries[0].Action != "block" || rec.entries[0].Reason != "flood_penalty_active" {
		t.Fatalf("penalty block not recorded: %s/%s", rec.entries[0].Action, rec.entries[0].Reason)
	}

	var trace streamTraceJSON
	if err := json.Unmarshal([]byte(rec.entries[0].PipelineTrace), &trace); err != nil {
		t.Fatalf("PipelineTrace is not valid JSON: %v", err)
	}
	if len(trace.Stages) != 2 {
		t.Fatalf("expected two stages, got %d", len(trace.Stages))
	}
	if trace.Stages[1].Stage != "flood" || trace.Stages[1].Result != "BLOCK" {
		t.Fatalf("penalty stage wrong: %+v", trace.Stages[1])
	}
	if lim.gotProto != "stream_tcp" || lim.gotAppID != "trace-penalty" {
		t.Fatalf("limiter called with wrong identity: proto=%s app=%s", lim.gotProto, lim.gotAppID)
	}
}

func TestStreamLimitRateLimitBlocksSession(t *testing.T) {
	lim := &fakeLimiter{result: LimitResult{Checked: true, Reason: "rate_limit_exceeded"}}
	rec := &recordingLogger{}
	proxy := NewProxy(nil, rec, nil)
	proxy.SetSessionLimiter(lim)
	application := &app.App{Enabled: true, ID: "trace-rate", Domain: "stream.local"}

	runStreamConn(t, proxy, application, "PROXY TCP4 1.2.3.4 5.6.7.8 1111 2222\r\n")

	if len(rec.entries) != 1 {
		t.Fatalf("expected exactly one log entry, got %d", len(rec.entries))
	}
	if rec.entries[0].Action != "block" || rec.entries[0].Reason != "rate_limit_exceeded" {
		t.Fatalf("rate limit block not recorded: %s/%s", rec.entries[0].Action, rec.entries[0].Reason)
	}

	var trace streamTraceJSON
	if err := json.Unmarshal([]byte(rec.entries[0].PipelineTrace), &trace); err != nil {
		t.Fatalf("PipelineTrace is not valid JSON: %v", err)
	}
	if len(trace.Stages) != 2 {
		t.Fatalf("expected two stages, got %d", len(trace.Stages))
	}
	if trace.Stages[1].Stage != "rate_limit" || trace.Stages[1].Result != "BLOCK" {
		t.Fatalf("rate_limit stage wrong: %+v", trace.Stages[1])
	}
	if lim.gotProto != "stream_tcp" {
		t.Fatalf("limiter proto = %s, want stream_tcp", lim.gotProto)
	}
}

func TestStreamLimitDisabledAddsNoStages(t *testing.T) {
	port := startFakeUpstream(t)

	application := &app.App{Enabled: true, ID: "trace-disabled", Domain: "stream.local"}
	application.Config.Upstreams = []app.Upstream{{
		Scheme: "tcp", Host: "127.0.0.1", Port: port, Weight: 1, Enabled: true,
	}}

	rec := &recordingLogger{}
	proxy := NewProxy(nil, rec, nil)
	proxy.SetSessionLimiter(&fakeLimiter{})

	runStreamConn(t, proxy, application, "PROXY TCP4 1.2.3.4 5.6.7.8 1111 2222\r\nhello")

	if len(rec.entries) != 1 {
		t.Fatalf("expected exactly one log entry, got %d", len(rec.entries))
	}
	if rec.entries[0].Action != "allow" {
		t.Fatalf("disabled limiter must not block, got %s/%s", rec.entries[0].Action, rec.entries[0].Reason)
	}

	var trace streamTraceJSON
	if err := json.Unmarshal([]byte(rec.entries[0].PipelineTrace), &trace); err != nil {
		t.Fatalf("PipelineTrace is not valid JSON: %v", err)
	}
	if len(trace.Stages) != 2 {
		t.Fatalf("disabled limiter must not add stages, got %d", len(trace.Stages))
	}
	if trace.Stages[0].Stage != "ip_access_rule" || trace.Stages[1].Stage != "upstream" {
		t.Fatalf("unexpected stages: %+v", trace.Stages)
	}
}
