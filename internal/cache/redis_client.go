package cache

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/iodesk/VibesWAF/internal/config"
	"github.com/redis/go-redis/v9"
)

var ErrCacheDisabled = errors.New("cache disabled")

// opObserver receives the total duration and result of every Redis command this
// client runs. It is set by the process wiring (see main.go) and exists purely
// for measurement: the cache itself does not depend on it.
var opObserver atomic.Pointer[func(op string, d time.Duration, err error)]

// cmdObserver receives the command-only execution duration (after pool
// checkout), separate from total operation duration. Pool wait can be derived
// as total − command. Nil means no observer registered.
var cmdObserver atomic.Pointer[func(op string, cmdDuration time.Duration, err error)]

// SetOpObserver registers a callback invoked after every Redis command,
// including the health pings. Passing nil disables observation.
func SetOpObserver(fn func(op string, d time.Duration, err error)) {
	if fn == nil {
		opObserver.Store(nil)
		return
	}
	opObserver.Store(&fn)
}

// SetCmdObserver registers a callback invoked after each Redis command
// completes, with only the command-execution duration (pool checkout already
// done). Passing nil disables it.
func SetCmdObserver(fn func(op string, cmdDuration time.Duration, err error)) {
	if fn == nil {
		cmdObserver.Store(nil)
		return
	}
	cmdObserver.Store(&fn)
}

// observeRedisOp reports one command total duration. A Redis miss (redis.Nil)
// is a normal outcome, not an error, so it is reported as success.
func observeRedisOp(op string, start time.Time, err error) {
	fn := opObserver.Load()
	if fn == nil {
		return
	}
	if errors.Is(err, redis.Nil) {
		err = nil
	}
	(*fn)(op, time.Since(start), err)
}

// measureHook implements redis.Hook to record per-command execution duration
// (from after pool checkout to after the response is parsed). This is
// deliberately separate from observeRedisOp so the two durations can be
// compared to derive pool wait time.
type measureHook struct{}

func (measureHook) DialHook(next redis.DialHook) redis.DialHook {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		return next(ctx, network, addr)
	}
}

func (measureHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		start := time.Now()
		err := next(ctx, cmd)
		d := time.Since(start)
		fn := cmdObserver.Load()
		if fn != nil {
			reportErr := cmd.Err()
			if errors.Is(reportErr, redis.Nil) {
				reportErr = nil
			}
			(*fn)(cmd.Name(), d, reportErr)
		}
		return err
	}
}

func (measureHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		return next(ctx, cmds)
	}
}

type RedisClient struct {
	client              *redis.Client
	enabled             atomic.Bool
	mu                  sync.RWMutex
	stopCh              chan struct{}
	healthCheckInFlight atomic.Bool
	healthPing          func(context.Context) error
}

func NewDisabledClient() *RedisClient {
	rc := &RedisClient{stopCh: make(chan struct{})}
	rc.enabled.Store(false)
	return rc
}

func NewRedisClient(addr, password string) *RedisClient {
	opts := &redis.Options{
		Password:     password,
		DB:           0,
		DialTimeout:  2 * time.Second,
		ReadTimeout:  100 * time.Millisecond,
		WriteTimeout: 100 * time.Millisecond,
		PoolSize:     50,
		MinIdleConns: 5,
		PoolTimeout:  500 * time.Millisecond,
	}

	if strings.HasPrefix(addr, "/") || strings.HasSuffix(addr, ".sock") {
		opts.Network = "unix"
		opts.Addr = addr
	} else {
		opts.Addr = addr
	}

	client := redis.NewClient(opts)
	client.AddHook(measureHook{})

	rc := &RedisClient{
		client:     client,
		stopCh:     make(chan struct{}),
		healthPing: func(ctx context.Context) error { return client.Ping(ctx).Err() },
	}

	// Single ping attempt, reconnect loop handles retry
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	err := client.Ping(ctx).Err()
	cancel()
	observeRedisOp("ping_startup", start, err)

	if err == nil {
		rc.enabled.Store(true)
		config.GetAppConfig().LogStartup("Redis: ok")
	} else {
		config.GetAppConfig().LogWarn("[Redis] Unavailable at startup, will retry in background")
		go rc.reconnectLoop()
	}

	return rc
}

func (r *RedisClient) reconnectLoop() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.stopCh:
			return
		case <-ticker.C:
			start := time.Now()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			err := r.client.Ping(ctx).Err()
			cancel()
			observeRedisOp("ping_reconnect", start, err)

			if err == nil {
				r.enabled.Store(true)
				config.GetAppConfig().LogInfo("[Redis] Reconnected successfully")
				return
			}
		}
	}
}

func (r *RedisClient) IsEnabled() bool {
	return r.enabled.Load()
}

// PoolStatsSnapshot reports the go-redis connection pool counters.
// The mutex here guards the client pointer, not the enabled flag.
func (r *RedisClient) PoolStatsSnapshot() (map[string]uint64, error) {
	if !r.enabled.Load() {
		return nil, ErrCacheDisabled
	}

	r.mu.RLock()
	client := r.client
	r.mu.RUnlock()

	if client == nil {
		return nil, ErrCacheDisabled
	}

	stats := client.PoolStats()
	if stats == nil {
		return map[string]uint64{}, nil
	}

	return map[string]uint64{
		"total_conns": uint64(stats.TotalConns),
		"idle_conns":  uint64(stats.IdleConns),
		"stale_conns": uint64(stats.StaleConns),
		"hits":        uint64(stats.Hits),
		"misses":      uint64(stats.Misses),
		"timeouts":    uint64(stats.Timeouts),
	}, nil
}

func (r *RedisClient) Get(ctx context.Context, key string) (value string, err error) {
	if !r.enabled.Load() {
		return "", ErrCacheDisabled
	}

	start := time.Now()
	defer func() { observeRedisOp("get", start, err) }()

	value, err = r.client.Get(ctx, key).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		r.scheduleHealthCheck()
	}
	return value, err
}

func (r *RedisClient) Set(ctx context.Context, key string, value interface{}, ttl time.Duration) (err error) {
	if !r.enabled.Load() {
		return ErrCacheDisabled
	}

	start := time.Now()
	defer func() { observeRedisOp("set", start, err) }()

	err = r.client.Set(ctx, key, value, ttl).Err()
	if err != nil {
		r.scheduleHealthCheck()
	}
	return err
}

func (r *RedisClient) Del(ctx context.Context, keys ...string) (err error) {
	if !r.enabled.Load() {
		return ErrCacheDisabled
	}

	start := time.Now()
	defer func() { observeRedisOp("del", start, err) }()

	err = r.client.Del(ctx, keys...).Err()
	if err != nil {
		r.scheduleHealthCheck()
	}
	return err
}

func (r *RedisClient) Incr(ctx context.Context, key string, ttl time.Duration) (value int64, err error) {
	if !r.enabled.Load() {
		return 0, ErrCacheDisabled
	}

	start := time.Now()
	defer func() { observeRedisOp("incr", start, err) }()

	value, err = r.client.Incr(ctx, key).Result()
	if err != nil {
		r.scheduleHealthCheck()
		return 0, err
	}
	if value == 1 {
		r.client.Expire(ctx, key, ttl)
	}
	return value, nil
}

var incrWithCooldownScript = redis.NewScript(`
if redis.call("SET", KEYS[2], "1", "PX", ARGV[2], "NX") then
  local value = redis.call("INCR", KEYS[1])
  if value == 1 then
    redis.call("PEXPIRE", KEYS[1], ARGV[1])
  end
  return 1
end
return 0
`)

var getResetAndCountScript = redis.NewScript(`
local reset = redis.call("GET", KEYS[1])
if reset and reset ~= "" then
  redis.call("DEL", KEYS[1])
  return {"reset", reset}
end
local count = redis.call("GET", KEYS[2])
return {"ok", count or ""}
`)

func (r *RedisClient) IncrWithCooldown(ctx context.Context, counterKey, cooldownKey string, counterTTL, cooldown time.Duration) (allowed bool, err error) {
	if !r.enabled.Load() {
		return false, ErrCacheDisabled
	}

	start := time.Now()
	defer func() { observeRedisOp("incr_cooldown", start, err) }()

	result, err := incrWithCooldownScript.Run(
		ctx,
		r.client,
		[]string{counterKey, cooldownKey},
		counterTTL.Milliseconds(),
		cooldown.Milliseconds(),
	).Int64()
	if err != nil {
		r.scheduleHealthCheck()
		return false, err
	}
	return result == 1, nil
}

func (r *RedisClient) GetInt(ctx context.Context, key string) (value int64, err error) {
	if !r.enabled.Load() {
		return 0, ErrCacheDisabled
	}

	start := time.Now()
	defer func() { observeRedisOp("getint", start, err) }()

	value, err = r.client.Get(ctx, key).Int64()
	if err != nil {
		if !errors.Is(err, redis.Nil) {
			r.scheduleHealthCheck()
		}
		return 0, err
	}
	return value, nil
}

// GetResetAndCount atomically checks a reset-marker key and a counter key in
// one Lua round trip. It replaces the two sequential calls consumeResetReason
// (GET + DEL) and GetInt(counter).
//
// Returns:
//   - kind == "reset": a reset reason was found and consumed (DEL already done)
//   - kind == "ok":    no reset; count is the streak counter (empty = no history)
func (r *RedisClient) GetResetAndCount(ctx context.Context, resetKey, countKey string) (kind, value string, err error) {
	if !r.enabled.Load() {
		return "", "", ErrCacheDisabled
	}

	start := time.Now()
	defer func() { observeRedisOp("get_reset_count", start, err) }()

	raw, err := getResetAndCountScript.Run(ctx, r.client, []string{resetKey, countKey}).StringSlice()
	if err != nil {
		if !errors.Is(err, redis.Nil) {
			r.scheduleHealthCheck()
		}
		return "", "", err
	}
	if len(raw) != 2 {
		return "ok", "", nil
	}
	return raw[0], raw[1], nil
}

func (r *RedisClient) scheduleHealthCheck() {
	if !r.healthCheckInFlight.CompareAndSwap(false, true) {
		return
	}

	go func() {
		defer r.healthCheckInFlight.Store(false)

		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()

		ping := r.healthPing
		if ping == nil && r.client != nil {
			ping = func(ctx context.Context) error { return r.client.Ping(ctx).Err() }
		}
		if ping == nil {
			return
		}

		err := ping(ctx)
		observeRedisOp("ping_health", start, err)
		if err == nil {
			return
		}

		if r.enabled.Load() {
			r.enabled.Store(false)
			config.GetAppConfig().LogWarn("[Redis] Connection lost, disabling cache")
			if r.client != nil {
				go r.reconnectLoop()
			}
		}
	}()
}

func (r *RedisClient) Close() error {
	select {
	case <-r.stopCh:
	default:
		close(r.stopCh)
	}
	if r.client != nil {
		return r.client.Close()
	}
	return nil
}
