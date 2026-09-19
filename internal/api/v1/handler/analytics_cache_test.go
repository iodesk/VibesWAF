package handler

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAnalyticsCacheReusesFreshValue(t *testing.T) {
	cache := newAnalyticsCache[string](time.Minute)
	var loads atomic.Int32
	load := func(context.Context) (string, error) {
		loads.Add(1)
		return "value", nil
	}

	first, err := cache.get(context.Background(), "30d:all", load)
	if err != nil || first != "value" {
		t.Fatalf("first get = %q, %v", first, err)
	}
	second, err := cache.get(context.Background(), "30d:all", load)
	if err != nil || second != "value" {
		t.Fatalf("second get = %q, %v", second, err)
	}
	if got := loads.Load(); got != 1 {
		t.Fatalf("loader calls = %d, want 1", got)
	}
}

func TestAnalyticsCacheCoalescesConcurrentMisses(t *testing.T) {
	cache := newAnalyticsCache[string](time.Minute)
	var loads atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	load := func(context.Context) (string, error) {
		if loads.Add(1) == 1 {
			close(started)
		}
		<-release
		return "shared", nil
	}

	const callers = 20
	results := make(chan string, callers)
	var wg sync.WaitGroup
	wg.Add(callers)
	for range callers {
		go func() {
			defer wg.Done()
			value, err := cache.get(context.Background(), "30d:all", load)
			if err != nil {
				results <- err.Error()
				return
			}
			results <- value
		}()
	}
	<-started
	close(release)
	wg.Wait()
	close(results)

	for result := range results {
		if result != "shared" {
			t.Fatalf("result = %q, want shared", result)
		}
	}
	if got := loads.Load(); got != 1 {
		t.Fatalf("loader calls = %d, want 1", got)
	}
}

func TestAnalyticsCacheSeparatesRangeAndAppKeys(t *testing.T) {
	cache := newAnalyticsCache[int](time.Minute)
	var loads atomic.Int32
	load := func(context.Context) (int, error) { return int(loads.Add(1)), nil }

	keys := []string{"1d:all", "7d:all", "7d:app-1"}
	for _, key := range keys {
		if _, err := cache.get(context.Background(), key, load); err != nil {
			t.Fatal(err)
		}
	}
	if got := loads.Load(); got != int32(len(keys)) {
		t.Fatalf("loader calls = %d, want %d", got, len(keys))
	}
}

func TestAnalyticsCacheCallerCanCancelWithoutStoppingSharedLoad(t *testing.T) {
	cache := newAnalyticsCache[string](time.Minute)
	started := make(chan struct{})
	release := make(chan struct{})
	load := func(context.Context) (string, error) {
		close(started)
		<-release
		return "ready", nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	firstDone := make(chan error, 1)
	go func() {
		_, err := cache.get(ctx, "30d:all", load)
		firstDone <- err
	}()
	<-started
	cancel()
	if err := <-firstDone; err != context.Canceled {
		t.Fatalf("first caller error = %v, want canceled", err)
	}

	secondDone := make(chan string, 1)
	go func() {
		value, err := cache.get(context.Background(), "30d:all", load)
		if err != nil {
			secondDone <- err.Error()
			return
		}
		secondDone <- value
	}()
	close(release)
	if got := <-secondDone; got != "ready" {
		t.Fatalf("second caller result = %q, want ready", got)
	}
}
