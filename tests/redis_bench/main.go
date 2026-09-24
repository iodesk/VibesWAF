// Standalone Redis benchmark — runs outside VibesWAF's pipeline, wrapper, and
// observer machinery. Purpose: isolate whether go-redis v9 on this machine
// produces the same P95/max latency as redis-benchmark, or whether VibesWAF
// adds overhead on top.
//
// Usage (on the VPS):
//
//	go run ./tests/redis_bench/ \
//	  -addr /var/run/redis/redis.sock \
//	  -concurrency 100 \
//	  -ops 10000
//
// Compare the output against:
//
//	redis-benchmark -s /var/run/redis/redis.sock -t get -c 100 -n 10000
package main

import (
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

func main() {
	addr := flag.String("addr", "/var/run/redis/redis.sock", "Redis address (unix socket path or host:port)")
	pass := flag.String("pass", "", "Redis password")
	concurrency := flag.Int("concurrency", 100, "Number of concurrent goroutines")
	ops := flag.Int("ops", 10000, "Total number of GET operations")
	key := flag.String("key", "bench:probe", "Key to GET (must exist or redis.Nil is fine)")
	flag.Parse()

	opts := &redis.Options{
		Password:     *pass,
		DB:           0,
		DialTimeout:  2 * time.Second,
		ReadTimeout:  100 * time.Millisecond,
		WriteTimeout: 100 * time.Millisecond,
		PoolSize:     50,
		MinIdleConns: 5,
		PoolTimeout:  500 * time.Millisecond,
	}
	if strings.HasPrefix(*addr, "/") || strings.HasSuffix(*addr, ".sock") {
		opts.Network = "unix"
		opts.Addr = *addr
	} else {
		opts.Addr = *addr
	}

	client := redis.NewClient(opts)
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	if err := client.Ping(ctx).Err(); err != nil {
		fmt.Fprintf(os.Stderr, "ping failed: %v\n", err)
		os.Exit(1)
	}
	cancel()

	fmt.Printf("Connected to %s\n", *addr)
	fmt.Printf("Concurrency: %d  Ops: %d  Key: %s\n\n", *concurrency, *ops, *key)

	perGoroutine := *ops / *concurrency
	total := perGoroutine * *concurrency

	latencies := make([]int64, total)
	var idx atomic.Int64
	var errors atomic.Int64

	var wg sync.WaitGroup
	start := time.Now()

	for i := 0; i < *concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < perGoroutine; j++ {
				t0 := time.Now()
				rctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
				_, err := client.Get(rctx, *key).Result()
				cancel()
				us := time.Since(t0).Microseconds()

				slot := idx.Add(1) - 1
				latencies[slot] = us
				if err != nil && err != redis.Nil {
					errors.Add(1)
				}
			}
		}()
	}

	wg.Wait()
	elapsed := time.Since(start)

	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })

	p := func(pct float64) float64 {
		if len(latencies) == 0 {
			return 0
		}
		idx := int(math.Ceil(float64(len(latencies))*pct/100)) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(latencies) {
			idx = len(latencies) - 1
		}
		return float64(latencies[idx]) / 1000.0
	}

	var sum int64
	for _, v := range latencies {
		sum += v
	}
	avg := float64(sum) / float64(len(latencies)) / 1000.0

	throughput := float64(total) / elapsed.Seconds()

	fmt.Printf("Results (%d ops, %.2fs elapsed)\n", total, elapsed.Seconds())
	fmt.Printf("  Throughput:  %.0f ops/s\n", throughput)
	fmt.Printf("  Avg:         %.3f ms\n", avg)
	fmt.Printf("  P50:         %.3f ms\n", p(50))
	fmt.Printf("  P90:         %.3f ms\n", p(90))
	fmt.Printf("  P95:         %.3f ms\n", p(95))
	fmt.Printf("  P99:         %.3f ms\n", p(99))
	fmt.Printf("  Max:         %.3f ms\n", p(100))
	fmt.Printf("  Errors:      %d\n", errors.Load())
}
