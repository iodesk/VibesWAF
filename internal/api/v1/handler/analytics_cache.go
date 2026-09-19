package handler

import (
	"context"
	"sync"
	"time"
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

func (c *analyticsCache[T]) get(ctx context.Context, key string, load func(context.Context) (T, error)) (T, error) {
	c.mu.Lock()
	if entry, ok := c.entries[key]; ok && time.Now().Before(entry.expiresAt) {
		c.mu.Unlock()
		return entry.value, nil
	}
	if call, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		return waitAnalyticsCacheCall(ctx, call)
	}

	call := &analyticsCacheCall[T]{done: make(chan struct{})}
	c.inflight[key] = call
	c.mu.Unlock()

	go c.load(key, call, load)
	return waitAnalyticsCacheCall(ctx, call)
}

func (c *analyticsCache[T]) load(key string, call *analyticsCacheCall[T], load func(context.Context) (T, error)) {
	call.value, call.err = load(context.Background())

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
