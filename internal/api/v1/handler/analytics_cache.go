package handler

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/iodesk/VibesWAF/internal/perf"
)

type analyticsCacheEntry[T any] struct {
	value     T
	expiresAt time.Time
}

type analyticsCacheCall[T any] struct {
	done  chan struct{}
	value T
	err   error
}

type analyticsCache[T any] struct {
	mu       sync.Mutex
	ttl      time.Duration
	entries  map[string]analyticsCacheEntry[T]
	inflight map[string]*analyticsCacheCall[T]
}

func newAnalyticsCache[T any](ttl time.Duration) *analyticsCache[T] {
	return &analyticsCache[T]{
		ttl:      ttl,
		entries:  make(map[string]analyticsCacheEntry[T]),
		inflight: make(map[string]*analyticsCacheCall[T]),
	}
}

// get is the unnamed variant, used by callers that do not report telemetry.
func (c *analyticsCache[T]) get(ctx context.Context, key string, load func(context.Context) (T, error)) (T, error) {
	return c.getNamed(ctx, "", key, load)
}

// getNamed behaves like get and also reports cache hits, misses and load
// duration to the performance collector under the given name. The name is a
// label for observation only: it never takes part in the cache key.
func (c *analyticsCache[T]) getNamed(ctx context.Context, name, key string, load func(context.Context) (T, error)) (T, error) {
	c.mu.Lock()
	if entry, ok := c.entries[key]; ok && time.Now().Before(entry.expiresAt) {
		c.mu.Unlock()
		observeCacheLookup(name, key, perf.StatusHit, 0)
		return entry.value, nil
	}
	if call, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		return waitAnalyticsCacheCall(ctx, call)
	}

	call := &analyticsCacheCall[T]{done: make(chan struct{})}
	c.inflight[key] = call
	c.mu.Unlock()

	go c.loadNamed(key, call, name, load)
	return waitAnalyticsCacheCall(ctx, call)
}

// observeCacheLookup records one cache observation when a name is set.
func observeCacheLookup(name, key, status string, duration time.Duration) {
	if name == "" {
		return
	}
	rangeParam, appID, _ := strings.Cut(key, ":")
	perf.ObserveQuery(perf.QuerySample{
		Name:       name,
		Source:     perf.SourceCache,
		Range:      rangeParam,
		AppID:      appID,
		Status:     status,
		DurationUS: duration.Microseconds(),
	})
}

func (c *analyticsCache[T]) loadNamed(key string, call *analyticsCacheCall[T], name string, load func(context.Context) (T, error)) {
	started := time.Now()
	call.value, call.err = load(context.Background())
	duration := time.Since(started)

	status := perf.StatusMiss
	if call.err != nil {
		status = perf.StatusError
	}
	observeCacheLookup(name, key, status, duration)

	c.mu.Lock()
	if call.err == nil {
		c.entries[key] = analyticsCacheEntry[T]{value: call.value, expiresAt: time.Now().Add(c.ttl)}
	}
	delete(c.inflight, key)
	close(call.done)
	c.mu.Unlock()
}

func waitAnalyticsCacheCall[T any](ctx context.Context, call *analyticsCacheCall[T]) (T, error) {
	select {
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	case <-call.done:
		return call.value, call.err
	}
}
