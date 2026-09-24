package cache

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/iodesk/VibesWAF/internal/pipeline"
)

func TestDecisionCacheKeyUsesSHA256AndFieldBoundaries(t *testing.T) {
	cache := &DecisionCache{}
	first := &pipeline.Context{
		AppID:    "app",
		ClientIP: "1.2.3.4",
		Normalized: pipeline.NormalizedRequest{
			UA:     "ab",
			Method: "c",
			Path:   "/path",
			Query:  "x=1",
		},
	}
	second := &pipeline.Context{
		AppID:    "app",
		ClientIP: "1.2.3.4",
		Normalized: pipeline.NormalizedRequest{
			UA:     "a",
			Method: "bc",
			Path:   "/path",
			Query:  "x=1",
		},
	}

	firstKey := cache.generateKey(first)
	secondKey := cache.generateKey(second)
	if firstKey == secondKey {
		t.Fatal("cache key must preserve field boundaries")
	}
	if !strings.HasPrefix(firstKey, "waf:decision:v2:") {
		t.Fatalf("key prefix = %q, want versioned SHA-256 prefix", firstKey)
	}
	if len(strings.TrimPrefix(firstKey, "waf:decision:v2:")) != 64 {
		t.Fatalf("digest must contain 64 hexadecimal SHA-256 characters: %q", firstKey)
	}
}

func TestDecisionCacheKeyIsDeterministic(t *testing.T) {
	cache := &DecisionCache{}
	ctx := &pipeline.Context{
		Request:  httptest.NewRequest("GET", "http://example.com/path?x=1", nil),
		AppID:    "app",
		ClientIP: "1.2.3.4",
		Normalized: pipeline.NormalizedRequest{
			UA:     "ua",
			Method: "GET",
			Path:   "/path",
			Query:  "x=1",
		},
	}

	if got, want := cache.generateKey(ctx), cache.generateKey(ctx); got != want {
		t.Fatalf("generateKey is not deterministic: %q != %q", got, want)
	}
}

func TestDcL1KnownMissSkipsExpired(t *testing.T) {
	c := newDcL1()
	defer c.stop()

	key := "waf:decision:v2:abc"

	if c.knownMiss(key) {
		t.Fatal("fresh key must not be a known-miss")
	}

	c.markMiss(key)
	if !c.knownMiss(key) {
		t.Fatal("key must be a known-miss immediately after markMiss")
	}

	c.invalidate(key)
	if c.knownMiss(key) {
		t.Fatal("key must not be a known-miss after invalidate")
	}
}

func TestDcL1MarkMissThenInvalidateThenMarkAgain(t *testing.T) {
	c := newDcL1()
	defer c.stop()

	key := "waf:decision:v2:xyz"

	c.markMiss(key)
	c.invalidate(key)
	c.markMiss(key)

	if !c.knownMiss(key) {
		t.Fatal("key must be a known-miss after second markMiss")
	}
}

func TestDcL1ShardingDoesNotCollide(t *testing.T) {
	c := newDcL1()
	defer c.stop()

	keys := []string{
		"waf:decision:v2:aaa",
		"waf:decision:v2:bbb",
		"waf:decision:v2:ccc",
	}

	c.markMiss(keys[0])
	c.markMiss(keys[1])

	if !c.knownMiss(keys[0]) || !c.knownMiss(keys[1]) {
		t.Fatal("marked keys must be known-miss")
	}
	if c.knownMiss(keys[2]) {
		t.Fatal("unmarked key must not be known-miss")
	}

	c.invalidate(keys[0])
	if c.knownMiss(keys[0]) {
		t.Fatal("invalidated key must not be known-miss")
	}
	if !c.knownMiss(keys[1]) {
		t.Fatal("other key must still be known-miss after unrelated invalidate")
	}
}
