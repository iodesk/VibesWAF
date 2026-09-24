package perf

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestObserveRedisOpAggregatesAndClassifies(t *testing.T) {
	c := testCollector()

	c.ObserveRedisOp("get", 150*time.Microsecond, nil)
	c.ObserveRedisOp("get", 30*time.Millisecond, nil)
	c.ObserveRedisOp("get", 5*time.Millisecond, context.DeadlineExceeded)
	c.ObserveRedisOp("getint", 5*time.Millisecond, errors.New("connection reset by peer"))

	stats := c.RedisStats()
	if stats.Collected != 2 {
		t.Fatalf("collected = %d, want 2", stats.Collected)
	}

	byOp := map[string]RedisOpSummary{}
	for _, op := range stats.Ops {
		byOp[op.Op] = op
	}

	get, ok := byOp["get"]
	if !ok {
		t.Fatalf("get summary missing: %+v", stats.Ops)
	}
	if get.Calls != 3 {
		t.Fatalf("get calls = %d, want 3", get.Calls)
	}
	if get.Errors != 1 || get.Timeouts != 1 {
		t.Fatalf("get errors/timeouts = %d/%d, want 1/1 (timeout counts as error)", get.Errors, get.Timeouts)
	}
	if get.MaxUS < 30000 || get.MaxUS > 31000 {
		t.Fatalf("get max = %dus, want ~30000", get.MaxUS)
	}

	getint, ok := byOp["getint"]
	if !ok {
		t.Fatalf("getint summary missing: %+v", stats.Ops)
	}
	if getint.Errors != 1 || getint.Timeouts != 0 {
		t.Fatalf("getint errors/timeouts = %d/%d, want 1/0", getint.Errors, getint.Timeouts)
	}
	if getint.LastError == "" {
		t.Fatal("getint last error was not recorded")
	}
}

func TestRedisPercentilesNeverExceedObservedMaximum(t *testing.T) {
	c := testCollector()
	c.ObserveRedisOp("ping_health", 173*time.Millisecond, context.DeadlineExceeded)

	stats := c.RedisStats()
	if len(stats.Ops) != 1 {
		t.Fatalf("ops = %d, want 1", len(stats.Ops))
	}
	op := stats.Ops[0]
	if op.P50US > op.MaxUS || op.P95US > op.MaxUS {
		t.Fatalf("percentiles exceed observed max: p50=%d p95=%d max=%d", op.P50US, op.P95US, op.MaxUS)
	}
}

func TestRedisSlowOpsRingKeepsOnlySlowOnes(t *testing.T) {
	c := testCollector()

	c.ObserveRedisOp("get", 100*time.Microsecond, nil) // below the floor
	for i := 0; i < defaultSlowRedisOps+4; i++ {
		c.ObserveRedisOp("set", 9*time.Millisecond, nil)
	}

	slow := c.RedisSlowOps()
	if len(slow) != defaultSlowRedisOps {
		t.Fatalf("slow ops = %d, want %d", len(slow), defaultSlowRedisOps)
	}
	if slow[0].Op != "set" || slow[0].DurationUS != 9000 {
		t.Fatalf("newest slow op = %+v", slow[0])
	}
}

func TestRedisStatsUsesPoolAndEnabledProviders(t *testing.T) {
	c := testCollector()
	c.SetRedisEnabledProvider(func() bool { return true })
	c.SetPoolProvider(func() (map[string]uint64, error) {
		return map[string]uint64{"total_conns": 12, "idle_conns": 11, "stale_conns": 0}, nil
	})

	stats := c.RedisStats()
	if !stats.Enabled {
		t.Fatal("enabled provider not used")
	}
	if stats.Pool["total_conns"] != 12 || stats.Pool["idle_conns"] != 11 {
		t.Fatalf("pool = %+v", stats.Pool)
	}
}

func TestRedisStatsReportsPoolError(t *testing.T) {
	c := testCollector()
	c.SetPoolProvider(func() (map[string]uint64, error) {
		return nil, errors.New("cache disabled")
	})

	if stats := c.RedisStats(); stats.PoolErr != "cache disabled" {
		t.Fatalf("pool error = %q", stats.PoolErr)
	}
}

func TestRedisStatsIgnoredWhenDisabled(t *testing.T) {
	c := New() // disabled
	c.ObserveRedisOp("get", 50*time.Millisecond, nil)

	if stats := c.RedisStats(); stats.Collected != 0 || len(stats.SlowOps) != 0 {
		t.Fatalf("disabled collector recorded redis ops: %+v", stats)
	}
}
