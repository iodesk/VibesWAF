package logger

import (
	"testing"
)

const minMemoryBudget = 268435456

func settingInt64(t *testing.T, opts map[string]any, key string) int64 {
	t.Helper()

	raw, ok := opts[key]
	if !ok {
		t.Fatalf("setting %q is missing: wide pipeline_trace aggregations (30d score distribution) fail with ClickHouse code 241 on the server default budget", key)
	}

	switch v := raw.(type) {
	case int:
		return int64(v)
	case int64:
		return v
	case uint64:
		return int64(v)
	case uint32:
		return int64(v)
	default:
		t.Fatalf("setting %q has unexpected type %T", key, raw)
		return 0
	}
}

func TestChOptionsMemoryBudget(t *testing.T) {
	opts := chOptions("clickhouse.example:9000", "wafer", "wafer", "secret")

	if got := settingInt64(t, opts.Settings, "max_memory_usage"); got < minMemoryBudget {
		t.Fatalf("max_memory_usage = %d, want at least %d", got, minMemoryBudget)
	}

	if got := settingInt64(t, opts.Settings, "max_execution_time"); got != 60 {
		t.Fatalf("max_execution_time = %d, want 60", got)
	}
}

func TestChOptionsConnectionIdentity(t *testing.T) {
	opts := chOptions("clickhouse.example:9000", "wafer", "wafer", "secret")

	if len(opts.Addr) != 1 || opts.Addr[0] != "clickhouse.example:9000" {
		t.Fatalf("Addr = %v", opts.Addr)
	}
	if opts.Auth.Database != "wafer" || opts.Auth.Username != "wafer" || opts.Auth.Password != "secret" {
		t.Fatalf("Auth = %+v", opts.Auth)
	}
}
