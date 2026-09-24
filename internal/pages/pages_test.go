package pages

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func challengeData(marker string) ChallengePageData {
	return ChallengePageData{
		ChallengeID: marker + "-challenge-id",
		Type:        "slider",
		Target:      37,
		MaxAttempts: 3,
		Timeout:     120,
		Host:        marker + ".example.test",
		Title:       marker + " title",
		Description: marker + " description",
		Footer:      marker + " footer",
		ShowRayID:   true,
		RayID:       marker + "-ray",
	}
}

// A reused buffer must never serve one request's page to another request: every
// per-request value (challenge id, slider target, ray id, host, per-app title)
// has to come from the current request only.
func TestChallengePageKeepsPerRequestValuesSeparate(t *testing.T) {
	first := httptest.NewRecorder()
	ServeChallengePage(first, challengeData("first"))

	second := httptest.NewRecorder()
	ServeChallengePage(second, challengeData("second"))

	firstBody := first.Body.String()
	secondBody := second.Body.String()

	if !strings.Contains(firstBody, "first-challenge-id") || !strings.Contains(firstBody, "first.example.test") {
		t.Fatalf("first response is missing its own values")
	}
	for _, leaked := range []string{"second-challenge-id", "second.example.test", "second-ray", "second title"} {
		if strings.Contains(firstBody, leaked) {
			t.Fatalf("first response contains %q", leaked)
		}
	}
	if !strings.Contains(secondBody, "second-challenge-id") || !strings.Contains(secondBody, "second.example.test") {
		t.Fatalf("second response is missing its own values")
	}
	for _, leaked := range []string{"first-challenge-id", "first.example.test", "first-ray", "first title"} {
		if strings.Contains(secondBody, leaked) {
			t.Fatalf("second response contains %q", leaked)
		}
	}
}

func TestChallengePageIsNotCacheableAndKeepsItsStatus(t *testing.T) {
	rec := httptest.NewRecorder()
	ServeChallengePage(rec, challengeData("cache"))

	if rec.Code != 403 {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, "no-store") {
		t.Fatalf("Cache-Control = %q", got)
	}
	if got := rec.Header().Get("Set-Cookie"); !strings.Contains(got, "checking=1") {
		t.Fatalf("Set-Cookie = %q", got)
	}
	if rec.Body.Len() < 1000 {
		t.Fatalf("challenge page body is only %d bytes", rec.Body.Len())
	}
}

func TestBlockedAndDefaultPagesRender(t *testing.T) {
	blocked := httptest.NewRecorder()
	ServeBlockedPage(blocked, "203.0.113.9", "block.example.test", "owasp_crs_rule:942100")
	if blocked.Code != 403 || !strings.Contains(blocked.Body.String(), "block.example.test") {
		t.Fatalf("blocked page: status=%d body=%d bytes", blocked.Code, blocked.Body.Len())
	}

	fallback := httptest.NewRecorder()
	ServeDefaultPage(fallback, "default.example.test")
	if fallback.Code != 200 || !strings.Contains(fallback.Body.String(), "default.example.test") {
		t.Fatalf("default page: status=%d body=%d bytes", fallback.Code, fallback.Body.Len())
	}
}

func TestReleaseDropsBufferContent(t *testing.T) {
	buf := takeRenderBuf(64)
	buf.WriteString("leftover page content")

	releaseRenderBuf(buf)

	again := takeRenderBuf(64)
	if again.Len() != 0 {
		t.Fatalf("reused buffer starts with %d bytes: %q", again.Len(), again.String())
	}
	releaseRenderBuf(again)
}

func TestReleaseDropsOversizedBuffers(t *testing.T) {
	buf := takeRenderBuf(renderBufMaxRetain + 1)
	if buf.Cap() <= renderBufMaxRetain {
		t.Fatalf("buffer capacity = %d", buf.Cap())
	}
	releaseRenderBuf(buf)

	fresh := takeRenderBuf(64)
	if fresh.Cap() > renderBufMaxRetain {
		t.Fatalf("oversized buffer was retained: capacity %d", fresh.Cap())
	}
	releaseRenderBuf(fresh)
}

// serveChallengePageAllocating is the previous implementation, kept here so the
// benchmark can compare it against the pooled one.
func serveChallengePageAllocating(w *httptest.ResponseRecorder, data ChallengePageData) {
	var buf bytes.Buffer
	if err := challengeTmpl.Execute(&buf, data); err != nil {
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(403)
	w.Write(buf.Bytes())
}

func BenchmarkChallengePageAllocating(b *testing.B) {
	data := challengeData("bench")
	rec := httptest.NewRecorder()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		rec.Body.Reset()
		serveChallengePageAllocating(rec, data)
	}
}

func BenchmarkChallengePagePooled(b *testing.B) {
	data := challengeData("bench")
	rec := httptest.NewRecorder()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		rec.Body.Reset()
		ServeChallengePage(rec, data)
	}
}

func ExampleChallengePageData() {
	data := challengeData("example")
	fmt.Println(data.Title, data.Host)
	// Output: example title example.example.test
}
