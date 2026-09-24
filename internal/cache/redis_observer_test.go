package cache

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestScheduleHealthCheckDoesNotBlockAndCoalescesConcurrentErrors(t *testing.T) {
	client := NewDisabledClient()
	client.enabled.Store(true)

	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int64
	client.healthPing = func(context.Context) error {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-release
		return errors.New("redis unavailable")
	}

	begin := time.Now()
	for i := 0; i < 100; i++ {
		client.scheduleHealthCheck()
	}
	if elapsed := time.Since(begin); elapsed > 20*time.Millisecond {
		t.Fatalf("scheduling health checks blocked for %v", elapsed)
	}

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("health check did not start")
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("health ping calls = %d, want 1", got)
	}

	close(release)
	deadline := time.Now().Add(time.Second)
	for client.IsEnabled() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if client.IsEnabled() {
		t.Fatal("failed health check did not disable Redis")
	}
}

func TestScheduleHealthCheckAllowsAnotherCheckAfterCompletion(t *testing.T) {
	client := NewDisabledClient()
	client.enabled.Store(true)

	var calls atomic.Int64
	var completed sync.WaitGroup
	completed.Add(2)
	client.healthPing = func(context.Context) error {
		calls.Add(1)
		completed.Done()
		return nil
	}

	client.scheduleHealthCheck()
	deadline := time.Now().Add(time.Second)
	for client.healthCheckInFlight.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if client.healthCheckInFlight.Load() {
		t.Fatal("first health check did not complete")
	}
	client.scheduleHealthCheck()
	completed.Wait()

	if got := calls.Load(); got != 2 {
		t.Fatalf("health ping calls = %d, want 2", got)
	}
}

func TestObserveRedisOpReportsCommandsAndNormalisesMisses(t *testing.T) {
	type call struct {
		op  string
		err error
	}
	var got []call

	SetOpObserver(func(op string, d time.Duration, err error) {
		got = append(got, call{op: op, err: err})
	})
	defer SetOpObserver(nil)

	// A Redis miss is a normal cache outcome, not a failure.
	observeRedisOp("get", time.Now(), redis.Nil)
	observeRedisOp("set", time.Now(), errors.New("boom"))

	if len(got) != 2 {
		t.Fatalf("observer calls = %d, want 2", len(got))
	}
	if got[0].op != "get" || got[0].err != nil {
		t.Fatalf("first call = %+v, want get with nil error", got[0])
	}
	if got[1].op != "set" || got[1].err == nil {
		t.Fatalf("second call = %+v, want set with error", got[1])
	}
}

func TestObserveRedisOpWithoutObserverDoesNotPanic(t *testing.T) {
	SetOpObserver(nil)
	observeRedisOp("getint", time.Now(), errors.New("no observer"))
}

func TestPoolStatsSnapshotOnDisabledClient(t *testing.T) {
	client := NewDisabledClient()

	stats, err := client.PoolStatsSnapshot()
	if !errors.Is(err, ErrCacheDisabled) {
		t.Fatalf("error = %v, want ErrCacheDisabled", err)
	}
	if stats != nil {
		t.Fatalf("stats = %v, want nil", stats)
	}
}

func TestRedisClientGetIsDisabledWithoutConnection(t *testing.T) {
	client := NewDisabledClient()

	if _, err := client.Get(nil, "key"); !errors.Is(err, ErrCacheDisabled) { //nolint:staticcheck // nil ctx is never used when disabled
		t.Fatalf("Get error = %v, want ErrCacheDisabled", err)
	}
	if err := client.Set(nil, "key", "value", time.Second); !errors.Is(err, ErrCacheDisabled) { //nolint:staticcheck
		t.Fatalf("Set error = %v, want ErrCacheDisabled", err)
	}
	if _, err := client.IncrWithCooldown(nil, "a", "b", time.Second, time.Second); !errors.Is(err, ErrCacheDisabled) { //nolint:staticcheck
		t.Fatalf("IncrWithCooldown error = %v, want ErrCacheDisabled", err)
	}
}
