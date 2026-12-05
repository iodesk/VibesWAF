# Changelog

## [1.0.12] - 2026-12-05
### Changed
- Applications can select an existing SSL certificate (e.g. a wildcard) instead of requesting a new one per subdomain: `ssl_mode` (`auto`/`manual`) and `ssl_cert_domain` in the app config, stored inside the `apps.config` JSON column (no migration needed). (`internal/domain/app/app.go`)
- Application form gains an **SSL Certificate** section with an Auto/Manual switch and a certificate picker fed by the existing certificate list; any certificate can be selected (wildcard, `default`, other zones), validation only requires the certificate to exist. (`frontend/src/pages/applications/tabs/BasicTab.tsx`, `internal/domain/app/app.go`)
- Manual SSL mode links the app domain to the chosen certificate directory in `CERT_DIR` (symlink, with a file-copy fallback) and skips ACME issuance for both HTTP and stream apps; the stream nginx conf resolves `ssl_certificate` from the selected cert. (`internal/service/certificate_service.go`, `internal/stream/nginx.go`, `internal/service/app_service.go`)
- Stream app updates regenerate the nginx stream conf so a changed certificate selection takes effect. (`internal/service/app_service.go`)
- Manual certificate selection is validated server-side (record + files on disk) before the app is created or updated. (`internal/domain/app/app.go`, `internal/service/app_service.go`)
### Fixed
- Deleting a certificate (single or bulk) now removes the certificate files from `CERT_DIR` regardless of whether acme.sh is installed; previously the file removal was gated on a non-nil ACME service, so with ACME unavailable only the database row was deleted. (`internal/service/certificate_service.go`)
- Certificate deletion also removes manual per-app cert links that pointed at the deleted certificate, and now also deletes acme.sh's internal per-domain data including the `_ecc` variant directory, so re-issuing a deleted domain no longer hits "already issued". (`internal/service/certificate_service.go`, `internal/acme/service.go`)
- Switching an app to a manual certificate now replaces a stale per-domain cert directory (left behind by a failed auto-issue, which blocked the manual link and left the app on the default certificate) with the link to the selected certificate. (`internal/service/certificate_service.go`)
- Selecting a certificate whose domain is the app's own domain no longer produces a self-referencing cert link that destroyed the real certificate directory; it now removes any stale self link and leaves the real directory alone. (`internal/service/certificate_service.go`)

## [1.0.11] - 2026-09-20

### Changed

- Performance page gains a **Log delivery** card and `GET /api/v1/performance/logger`: buffer queued/capacity, dropped entries, lost entries, failed and retried batches. (`internal/perf/logger.go`, `internal/api/v1/handler/performance_handler.go`, `frontend/src/pages/system/Performance.tsx`)
- New **System → Performance** page backed by a collect-only `internal/perf` package: pipeline stage timings (wrapped at assembly, handlers untouched), query and decision-cache telemetry, Redis command telemetry and host/process samples, plus a `reset window` button. (`internal/perf/**`, `frontend/src/pages/system/Performance.tsx`, `frontend/src/hooks/performance/usePerformance.ts`)
- `GET /api/v1/performance/{engine,queries,redis,host}` and `POST /api/v1/performance/reset` serve the collected measurements; requests whose engine time crosses 10ms keep their full per-stage breakdown so a stall can be attributed to a stage. (`internal/api/v1/handler/performance_handler.go`, `internal/api/v1/router.go`)
- Redis is instrumented at the client: every command — including the health pings that run in the request path — reports client-side duration, timeout/error status and the go-redis pool counters, which separates "Redis is slow" from "this process was not running". (`internal/cache/redis_client.go`, `internal/perf/redis.go`)
- Host samples carry Go scheduler latency (`/sched/latencies:seconds`) and this process's own CPU, and are persisted to the ClickHouse `perf_sample` table (30-day TTL). (`internal/perf/{host,sched,flush}.go`, `internal/logger/perf_sample.go`, `internal/migration/init_clickhouse.sql`)

### Performance

- `trusted_history_scorer` and `stable_session_scorer` Redis calls now carry a 10ms deadline via `context.WithTimeout`, so a stalled Redis cannot block the request past one scheduling quantum. (`internal/pipeline/handlers/{trusted_history_scorer,stable_session_scorer}.go`)
- Challenge and custom-rule requests skip the decision cache entirely when a prior handler already issued a `HardDecision`, eliminating the Redis burst seen during flood floods. (`internal/pipeline/handlers/cache_check_handler.go`)
- Challenge, blocked and default pages render into a reused buffer instead of a new one per response: the challenge page no longer allocates its ~11KB body plus the buffer growth, cutting allocation from 29.6KB to 0.5KB per rendered page. (`internal/pages/pages.go`)
- Dashboard analytics cache TTL raised from 30s to 90s, covering the frontend's 60s polling interval so a poll is usually served from cache instead of re-reading millions of rows inside the WAF process. (`internal/api/v1/handler/analytics_handler.go`)
- `/performance/stats` and `/cache/stats` are polled every 15s instead of every 5s. (`frontend/src/hooks/performance/usePerformance.ts`, `frontend/src/hooks/cache/useCacheStats.ts`)

### Internal

- The ClickHouse log writer retries a failed batch once after reconnecting and counts what it lost, so an overloaded writer no longer loses data silently. (`internal/logger/worker.go`)
- Stage percentiles are interpolated inside their histogram bucket with 250µs steps between 0.5ms and 5ms; reporting bucket upper bounds made a 2.05ms median read as 5.0ms. (`internal/perf/collector.go`)
- Collection is measurement only: no file under `internal/pipeline/` changed, handlers are wrapped instead of modified, and handler order and returned errors pass through untouched.
- Collection cost stays bounded: per-stage aggregates are atomics with no per-request allocation, and the measured overhead is ~130ns and 4 allocations per request (1384ns/op collecting off vs 1514ns/op collecting on).
- Verified: `internal/perf`, `internal/cache` and `internal/logger` unit tests including wrapper transparency against the real `pipeline.New`, percentile accuracy on uniform data, `/proc` parsers, sink retry and bounds, race-clean, `make verify`, `tsc && vite build`.

## [1.0.10] - 2026-09-11

### Changed

- IPv6-literal upstreams work end to end: addresses are built through `app.Upstream` (`Hostname()`, `HostForURL()`, `Addr()`) instead of string concatenation, so the stream TCP/UDP proxies, the WebSocket dial, the HTTP proxy target and transport pool key, absolute `Location` rewriting and health checks all bracket correctly. (`internal/domain/app/upstream_addr.go`, `internal/stream/proxy.go`, `internal/api/v1/handler/{waf_handler,upstream_url}.go`, `internal/service/health_check_service.go`)
- Stream apps (TCP/UDP) no longer reuse the HTTP behaviour: sessions log a pipeline trace holding the checks that actually ran (`ip_access_rule`, `under_attack`, `upstream`), the log viewer shows `n/a (stream)` for JA4/JA4H and maps the stream stage labels, and `stream_tcp`/`stream_udp` have their own rate-limit profiles counted per app+IP, disabled by default, leaving HTTP limiting untouched. (`internal/stream/proxy.go`, `internal/service/rate_limit_service.go`, `internal/model/settings.go`, `internal/api/v1/handler/rate_limit_handler.go`, `frontend/src/pages/{monitoring/Logs,security/RateLimiter}.tsx`)
- Trusted history is class-aware, tolerance-based and dashboard-configurable: only violation-free requests extend a clean streak, violations are tallied per class (WAF rules, protocol anomaly, bot header signals) against their own thresholds and ignore rules (rule id `920280`, category `protocol_enforcement`, severity floor), the trust TTLs and cooldown come from config instead of constants, stored scoring config is merged over current defaults on read, and the log viewer reports `VIOLATION`/`RESET` per violated class instead of a bare status. (`internal/pipeline/handlers/{trusted_history_scorer,trusted_history_violations,stable_session_scorer,timing,trust_scorer}.go`, `internal/model/scoring.go`, `internal/repository/settings_repository.go`, `frontend/src/pages/{security/ScoringEngine,monitoring/Logs}.tsx`)
- The frontend theme is a single token layer: the light theme was rebuilt on the Cloudflare palette (`#FBFBFB` page, `#FFFFFF` card, `#E5E5E5` borders, `#1B1B1B` text), dark mode gained explicit `success`/`warning`/`danger` values, the chart and map palettes moved into `--color-chart-*`/`--color-map-*` behind one `useChartTheme()` hook, the bug that made every `--color-*` consumer emit an invalid `var()` was fixed, and 326 status-colour classes, 607 arbitrary font sizes and 56 arbitrary spacing values now come from semantic tokens and named scale steps. (`frontend/src/index.css`, `frontend/src/lib/chartTheme.ts`, `frontend/src/**/*.tsx`)
- Typography and colour follow one rule each: Tailwind's built-in type scale only (no local or arbitrary sizes), no all-caps display text, bold reserved for labels/titles/stat values with medium elsewhere, one label and one badge size, a shared dense table header, button labels taken from tokens on a `--color-primary-strong` background, and readable muted/sidebar text in dark mode. (`frontend/src/index.css`, `frontend/src/components/ui/{badge,button,label,table}.tsx`, `frontend/src/**/*.tsx`)
- Branding is shared: one `LogoMark` (white shield with a cut-out `VW`) serves the sidebar, the mobile header, Login and Setup, drives the regenerated `favicon.svg`/`favicon.png`, and the sidebar lost its extra sub-title. (`frontend/src/components/shared/LogoMark.tsx`, `frontend/public/favicon.{svg,png}`, `frontend/src/App.tsx`, `frontend/src/pages/auth/{Login,Setup}.tsx`)
- The Applications list became a compact table (Mode, Upstreams, Health, Status, Under Attack, Actions) with a pulsing health dot driven by the live snapshot instead of the stored row (`Upstream.Healthy` was dropped by `omitempty`), a full-width layout that fits a long domain list on one screen, and an `enabled` switch in its own `Status` column backed by `PUT /api/v1/apps/{id}/enabled` and `App.Serving()`: a disabled app behaves like an unregistered domain for HTTP, TCP, UDP and health checks, and the response DTO now carries the flag so the switch reflects reality. (`frontend/src/pages/applications/Applications.tsx`, `frontend/src/components/ui/switch.tsx`, `internal/domain/app/app.go`, `internal/service/app_service.go`, `internal/api/v1/dto/app_dto.go`, `internal/api/v1/handler/{app_handler,waf_handler}.go`, `internal/stream/proxy.go`, `internal/migration/init_postgres.sql`)
- The risk score left `pipeline_trace` for its own `score` column (`-1` when the request was never scored), which the distribution query reads instead of running four JSON functions per row, and `local_latency` (total − engine − upstream) was added so the log drawer explains requests the WAF answers itself; existing rows were backfilled for both, and the Threat Intelligence memory-limit failure that returned silent zeros for 7d/30d was fixed with a larger ClickHouse budget plus logged errors. (`internal/migration/init_clickhouse.sql`, `internal/logger/{clickhouse,worker}.go`, `internal/api/v1/handler/{waf_handler,analytics_handler,log_handler}.go`, `frontend/src/pages/monitoring/Logs.tsx`)
- Dashboard chrome was simplified: sidebar text uses the interface foreground in both themes with the active item as the only highlight, every dashboard shadow was dropped in favour of the 1px border, and the pipeline-trace drawer, score scale and SSL/Challenged panels were rebuilt on the real configuration and the shared table conventions (case-normalised labels throughout, including the Threat Intelligence risk badge and the `ua_match` column). (`frontend/src/index.css`, `frontend/src/App.tsx`, `frontend/src/pages/{dashboard/Dashboard,security/SSLManager,security/Challenged,monitoring/{Logs,Fingerprints,ThreatIntelligence}}.tsx`, `frontend/src/components/{shared/PerformanceMetrics,ssl/CertificateTable}.tsx`)

### Performance

- Dashboard and log loading read far less from the database: the four dashboard endpoints cache in process for 30 seconds by endpoint + range + app with concurrent misses coalesced into one query, insights aggregate all six dimensions in a single `GROUPING SETS` scan (30d insight row reads −83.3%, whole dashboard −61.8% at unchanged response parity), Security Logs page through a keyset cursor over a new UUIDv7 `event_id` at 50 rows per page instead of 100 rows plus a total count, page loading is section-scoped instead of blocking the whole page, and every dashboard query is traced with its duration, rows/bytes read and errors and inherits the HTTP request context. (`internal/api/v1/handler/{analytics_cache,dashboard_insights_query,analytics_handler,analytics_observability,log_handler,log_cursor}.go`, `internal/logger/{clickhouse,worker}.go`, `internal/migration/init_clickhouse.sql`, `frontend/src/hooks/logs/useLogs.ts`, `frontend/src/pages/{dashboard/Dashboard,monitoring/Logs}.tsx`)

### Internal

- Added regression tests for upstream address formatting and IPv6 dialing/proxying, stream traces and stream limiters, trusted-history policy, merging and violation visibility, the analytics cache, the log keyset cursor, the `enabled` response field and the ClickHouse connection options. (`internal/**/*_test.go`)
- `const Version = "1.0.10"` in `internal/config/app_config.go`.


## [1.0.9] - 2026-09-05

### Security

- WAF body inspection is now memory-bounded: at most 128KB (`maxBodyInspectionBytes`) is buffered for CRS, and the inspected prefix is replayed ahead of the unread remainder so the full payload is still forwarded. Previously the entire body was read into memory (uploads were a DoS vector). (`internal/waf/coraza_engine.go`)
- Chunked requests (unknown length) are now inspected; previously `ContentLength > 0` skipped them, letting a chunked payload bypass CRS entirely. (`internal/waf/coraza_engine.go`)
- Challenge cookie validation accepts only the current 3-part format with a full 64-character HMAC-SHA256 signature; legacy two-part cookies and 32-character truncated signatures are rejected, closing a downgrade path to trust level 0. (`internal/pipeline/handlers/challenge_validator.go`)
- Challenge cookies with a timestamp beyond 60s in the future are rejected. (`internal/pipeline/handlers/challenge_validator.go`)
- TLS 1.0/1.1 is now scored for any client through the new `ja4_old_tls` rule, not only when the User-Agent claims a browser, giving a second layer if the TLS policy is loosened. (`internal/pipeline/handlers/protocol_anomaly_handler.go`, `internal/model/settings.go`)
- Stored protocol anomaly config is merged with current defaults on read, so newly added rules take effect without a dashboard save (an explicit 0 still disables a rule). (`internal/model/settings.go`, `internal/repository/settings_repository.go`)
- Baseline security headers (`X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`, plus `Strict-Transport-Security` on TLS) are now applied to every proxied response, overriding weaker upstream values; per-app `add_headers` still win. CSP/COOP/Permissions-Policy are intentionally left to per-app config because safe values are application specific. (`internal/api/v1/handler/security_headers.go`, `internal/api/v1/handler/waf_handler.go`)
- Slider challenge target now drawn from `crypto/rand` with rejection sampling instead of unseeded `math/rand`, removing the predictable-target bypass. (`internal/challenge/slider.go`)
- Challenge generation failure (entropy unavailable) now aborts with HTTP 503 instead of serving a predictable challenge. (`internal/challenge/store.go`, `internal/pipeline/handlers/challenge_handler.go`)
- Trusted history counter now enforces a per-IP cooldown via atomic Redis Lua (`SET NX PX` + `INCR`), so a request burst can no longer inflate the clean-request counter toward the trust threshold. (`internal/cache/redis_client.go`, `internal/pipeline/handlers/trusted_history_scorer.go`)
- WebSocket upgrades are now rate limited per app+IP before tunneling, reusing the dashboard basic rate-limit budget; disabled config skips limiting, invalid config fails closed with HTTP 429. (`internal/ratelimit/websocket.go`, `internal/api/v1/handler/waf_handler.go`, `internal/api/v1/router.go`)
- Decision cache key switched from FNV-64a over concatenated fields to length-prefixed SHA-256 under a `waf:decision:v2:` prefix, eliminating collision and field-boundary ambiguity that could replay another client's cached decision. (`internal/cache/decision_cache.go`)
- Fix JA4H UA hash mismatch bug: `extractUAHashFromJA4H` incorrectly compared header names hash (JA4H B segment) against UA value hash, causing always-mismatch display. Renamed to `extractHeaderHashFromJA4H` and implemented real UA consistency tracking. (`internal/pipeline/handlers/protocol_anomaly_handler.go`)
- Fix upstream timeout architecture: replace summed `http.Client.Timeout` (connect + read + send = 125s default) with per-phase Transport timeouts (`DialContext`, `TLSHandshakeTimeout`, `ResponseHeaderTimeout`). Connect, read, and send timeouts are now independently enforced. (`internal/transport/proxy_transport.go`)

### Changed

- Fix Threat Category Trend returning near-empty data for 7d and 30d: the summary endpoint streamed raw log rows with `LIMIT 20000` and no `ORDER BY`, so ClickHouse returned the oldest rows in the window and every recent bucket plotted as zero (7d showed 93 of 10,491 scoring events). The trend, the score distribution and the category share are now aggregated in ClickHouse (`GROUP BY` bucket with `countIf`/`sum`), removing both the row cap and the ordering bias. (`internal/api/v1/handler/analytics_handler.go`)
- Fix the summary time window covering one more period than there are chart buckets, which silently dropped the oldest bucket for every range. The window is now derived from the bucket count. (`internal/api/v1/handler/analytics_handler.go`)
- Fix `normalizeCategory` never matching the `owasp_crs` prefix: it compared an 8-character slice against the 9-character literal `owasp_crs`, so that branch could never be true. (`internal/api/v1/handler/analytics_handler.go`)
- Protocol Anomaly dashboard lists the new "Old TLS (Any Client)" rule so it can be tuned or disabled. (`frontend/src/pages/security/AnomalyBehavior.tsx`)
- Stable session scorer now stores and compares UA hash as 4th field (`ja4|headerHash|fingerprint|uaHash`); UA mismatch detected when same IP changes User-Agent mid-session. (`internal/pipeline/handlers/stable_session_scorer.go`)
- Trace `RequestMetadata` fields renamed: `ja4h_ua_hash` → `ja4h_header_hash`, `actual_ua_hash` → `ua_hash`, added `prev_ua_hash`. (`internal/pipeline/trace.go`, `internal/pipeline/context.go`)
- Frontend fingerprint section labels corrected: "JA4H UA" → "JA4H Header", "Actual UA" → "UA Hash", added "Prev UA" display for UA change detection. (`frontend/src/pages/monitoring/Logs.tsx`)
- Default `ConnectTimeout` changed from 30s to 5s in `DefaultAppConfig()` to match `GetClient` fallback. (`internal/domain/app/app.go`)
- Transport pool key now includes timeout values — different timeout configs for the same upstream get isolated connection pools. (`internal/transport/proxy_transport.go`)
- `http.Client.Timeout` now calculated as `connectTimeout + max(readTimeout, sendTimeout)` instead of `connectTimeout + readTimeout + sendTimeout`. (`internal/transport/proxy_transport.go`)

### Performance

- Add `net.Dialer.KeepAlive: 30s` to transport for better connection reuse. (`internal/transport/proxy_transport.go`)

### Internal

- Repository line endings unified to LF (`* text=auto eol=lf` in `.gitattributes`); 208 files converted, including 4 that mixed CRLF and LF inside one file. `gofmt -l` went from 79 flagged files to 0 — the noise was line endings, not formatting.
- Applied `gofmt -w` repository-wide (alignment, import grouping, doc-comment reindentation). Verified cosmetic: the Go token stream is identical before and after for all 160 files.
- Added `Makefile` with `build`, `test`, `fmt`, `fmt-check` and `verify` targets so the formatting gate is one command instead of tribal knowledge.
- `const Version = "1.0.9"` in `internal/config/app_config.go`.
- Added regression tests: body inspection bound and full-payload replay against real Coraza/CRS, chunked-body inspection, challenge cookie downgrade/expiry/skew rejection, UA-independent old-TLS scoring, security header baseline with per-app override through the real proxy path, secure slider target, versioned decision cache key, WebSocket upgrade limiter, and trusted history cooldown, plus the threat summary trend grid and its SQL predicates. (`internal/api/v1/handler/analytics_trend_test.go`, `internal/waf/coraza_engine_test.go`, `internal/waf/coraza_body_test.go`, `internal/pipeline/handlers/challenge_validator_test.go`, `internal/pipeline/handlers/protocol_anomaly_test.go`, `internal/model/settings_test.go`, `internal/api/v1/handler/security_headers_test.go`, `internal/api/v1/handler/proxy_security_headers_test.go`, `internal/challenge/slider_test.go`, `internal/cache/decision_cache_test.go`, `internal/ratelimit/websocket_test.go`, `internal/pipeline/handlers/trusted_history_scorer_test.go`)
- Timeout defaults extracted to package constants (`defaultConnectTimeout`, `defaultReadTimeout`, `defaultSendTimeout`). (`internal/transport/proxy_transport.go`)

## [1.0.8] - 2026-09-02

### Changed

- Wildcard SSL certificate support with two methods: DNS Persist (manual TXT once) and DNS Cloudflare (fully automatic). (`internal/acme/service.go`, `internal/service/certificate_service.go`)
- SSL Manager: radio button to select wildcard method (Persist or DNS). (`frontend/src/pages/security/SSLManager.tsx`)
- Certificate table shows wildcard method + status badges with "Try" button for failed/pending certs. (`frontend/src/components/ssl/CertificateTable.tsx`)
- Nginx `ssl_dynamic_certificate_wildcard` enabled for automatic wildcard cert matching. (`config/nginx.conf`)
- Backend API: 4 endpoints for wildcard lifecycle (enable with method, verify, issue, disable). (`internal/api/v1/handler/certificate_handler.go`, `internal/api/v1/router.go`)
- DB: added `wildcard_enabled`, `wildcard_status`, `wildcard_method`, `persist_txt_value` columns to certificates table. (`internal/migration/init_postgres.sql`)
- Domain validation: only `*.domain.com` or `*.sub.domain.com` accepted for wildcards.
#
- Fingerprint page: enriched table with Top User Agent, Unique IPs, Last Seen columns; click row to open detail side drawer (matching PipelineDrawer UX) with full breakdown (JA4H, HTTP Fingerprint, UA Match, top UAs/paths/IPs/hosts, first/last seen). (`frontend/src/pages/monitoring/Fingerprints.tsx`)
- Fingerprint backend: main query now returns top 1 UA, uniqExact IPs, max(ts) per JA4; new detail endpoint `GET /api/v1/analytics/fingerprints/:ja4` with groupArray breakdown. (`internal/api/v1/handler/fingerprint_handler.go`)
- Fingerprint pagination limit raised from 30 to 100. (`internal/api/v1/handler/fingerprint_handler.go`)
- Fingerprint export updated with new fields (unique_ips, top_ua, last_seen). (`internal/api/v1/handler/fingerprint_handler.go`)

### Security

- Fix fingerprint query silent fail: ClickHouse Go driver cannot scan `Array(Nullable(String))` from `topK()`, replaced with scalar `any(ua)` for main/export queries and `groupArray()` for detail endpoint. (`internal/api/v1/handler/fingerprint_handler.go`)
- Fix fingerprint query silent fail: `max(ts)` returns `DateTime64(3)` but struct expected `string`; cast via `toString()` in SQL. (`internal/api/v1/handler/fingerprint_handler.go`)
- Fix fingerprint detail query full table scan: moved `WHERE` clause inside inner subquery to filter before aggregation. (`internal/api/v1/handler/fingerprint_handler.go`)
- Fix fingerprint detail 404: replaced ClickHouse named parameter `{ja4:String}` with positional `?` to match driver usage pattern. (`internal/api/v1/handler/fingerprint_handler.go`)

## [1.0.7] - 2026-09-01

### Security

- Stream proxy now writes ClickHouse logs for all L4 TCP/UDP traffic (IP, host, action, reason, latency, geo enrichment). (`internal/stream/proxy.go`, `main.go`)
- Stream proxy reads PROXY protocol header from nginx to log real client IP; graceful fallback to `conn.RemoteAddr()` when PROXY protocol not present. (`internal/stream/proxy.go`)
- Nginx stream config generation now includes `proxy_protocol on` in server block (not upstream block). (`internal/stream/nginx.go`)
- `GenerateConf` skips regeneration if conf file already exists — existing config is single source of truth. (`internal/stream/nginx.go`)
- Backend rejects enabling Under Attack mode for TCP/UDP (stream) applications — returns 400 with descriptive error. (`internal/api/v1/handler/app_handler.go`)
- Frontend disables Under Attack toggle for stream apps with tooltip explaining the restriction. (`frontend/src/pages/applications/Applications.tsx`)

### Changed

- Fix JA4 fingerprint not populating: added debug logging for `ja4.compute()` and `ja4.get()` failures in nginx.conf. (`config/nginx.conf`)
- JA4 Fingerprint page: global all-time unique JA4 list with count, paginated (30/page), search filter. (`frontend/src/pages/monitoring/Fingerprints.tsx`, `internal/api/v1/handler/fingerprint_handler.go`)
- JA4 Fingerprint export: CSV and JSON download buttons on Fingerprints page. (`internal/api/v1/handler/fingerprint_handler.go`, `frontend/src/pages/monitoring/Fingerprints.tsx`)
- Bot Detector: merged single and bulk add into one "Add" dialog with textarea (one pattern per line); removed separate Bulk Add button. (`frontend/src/pages/security/BotDetector.tsx`)
- Bot Detector: added bulk edit patterns (Type, Score, Verify IP, Status) with per-field apply toggle for selected items. (`frontend/src/pages/security/BotDetector.tsx`, `internal/api/v1/handler/bot_pattern_handler.go`)
- Bot Detector: select all checkbox now selects all filtered patterns across all pages, not just current page. (`frontend/src/pages/security/BotDetector.tsx`)

### Internal

- Pipeline trace `RequestMetadata` (JA4, JA4H, UA hash, fingerprint) now populated after Phase 2 handlers run instead of before; previously these fields were always empty in ClickHouse traces. (`internal/pipeline/pipeline.go`, `internal/pipeline/context.go`)
- Extracted `populateRequestMetadata()` helper to eliminate duplicate trace population logic between `Execute()` and `ExecuteWebSocketChecks()`. (`internal/pipeline/context.go`)

### Performance

- `RequestMetadata` allocation deferred until after Phase 2; hard-decision fast path skips allocation entirely when Phase 1 exits early. (`internal/pipeline/pipeline.go`)

## [1.0.6] - 2026-08-10

### Performance

- IPAccess: preload all rules into memory at startup with atomic swap; eliminates PostgreSQL query per request on hot path. (`internal/service/ip_access_service.go`, `internal/repository/ip_access_repository.go`)
- MaxMind: changed Lookup() from exclusive Lock to RLock; ASN/datacenter maps are now read-only during request processing, eliminating concurrent request serialization. (`internal/service/maxmind_service.go`)
- RateLimiter: sharded into 256 partitions with per-shard mutex; evictOldest() now scans only the target shard (~2K entries) instead of global 500K map. (`internal/ratelimit/token_bucket.go`)
- Bot fingerprint: pre-sorted static header list eliminates per-request sort; replaced SHA-256 with FNV-64a for faster hashing. (`internal/bot/fingerprint.go`)
- RiskScore: replaced ByCategory map with fixed CategoryScores struct; eliminates map allocation per request. (`internal/pipeline/risk_score.go`, `internal/pipeline/pipeline.go`, `internal/pipeline/decision_engine.go`)
- Decision.Metadata: lazy initialization (nil by default); eliminates map allocation per decision. (`internal/pipeline/decision.go`)
- WAF_SECRET: cached at startup in ChallengeValidator struct; eliminates os.Getenv syscall per cookie validation. (`internal/pipeline/handlers/challenge_validator.go`)
- enrichTraceWithWeights: replaced 2 map allocations with inline switch; zero allocation for trace weight enrichment. (`internal/pipeline/pipeline.go`)
- ChallengeValidator: HMAC hasher pooled via sync.Pool; eliminates hash allocation per cookie verification. (`internal/pipeline/handlers/challenge_validator.go`)
- Decision cache key: replaced SHA-256 with FNV-64a; eliminates heavy hash allocation per cache lookup. (`internal/cache/decision_cache.go`)
- Flood shardFor: inline FNV-1a replaces hash/fnv.New32a() allocation; zero-alloc shard selection. (`internal/ratelimit/flood.go`)
- RateLimiter GenerateKey: replaced SHA-256 with FNV-64a for internal key hashing. (`internal/ratelimit/key.go`)
- IP Reputation: replaced linear CIDR scan with prefix trie (bit-level); lookup is now O(k) where k=prefix length (max 32 for IPv4, 128 for IPv6) regardless of entry count. (`internal/service/ip_trie.go`, `internal/service/ip_reputation_service.go`)
- Bot UA detection: pre-indexed known bot patterns at load time; `isKnownBotUA()` now iterates only enabled good_bot/bad_bot patterns instead of all patterns. (`internal/service/bot_detection_service.go`)

### Internal

- ClickHouse auto-reconnects every 5s when down; worker retries connection until healthy, then re-runs idempotent migration. (`internal/logger/worker.go`, `internal/logger/clickhouse.go`, `main.go`)

### Changed

- Migrated from OpenResty to pure nginx: JA4/JA4S/JA4H computed by native nginx module instead of Lua (`resty.ja4`/`resty.ja4h`); dynamic certs via `ssl_dynamic_certificate_*` directives instead of `ssl_certificate_by_lua_file`; `X-JA4`/`X-JA4H` still forwarded so Go backend is unchanged. (`config/nginx.conf.SELF`)
- JA4H forwarded with `ja4h_` prefix (`proxy_set_header X-JA4H "ja4h_$http_ja4h"`) so Go parser (`extractUAHashFromJA4H`) keeps working without code changes. (`config/nginx.conf.SELF`)
- Flood exclude: basic flood protector now skips counting requests matching configured file extensions or path prefixes. (`internal/model/settings.go`, `internal/pipeline/handlers/flood_handler.go`)
- Rate Limiter dashboard: added Exclude section with CRUD for extensions and paths. (`frontend/src/pages/security/RateLimiter.tsx`)
- Default exclude extensions: `.js`, `.css`, `.png`, `.jpg`, `.jpeg`, `.gif`, `.svg`, `.ico`, `.woff`, `.woff2`, `.webp`, `.map`. (`internal/migration/init_postgres.sql`)
- Bot DNS Verification: added global enable/disable toggle in Bot Detector dashboard settings. When disabled, good bot IP verification via DNS is skipped entirely. (`internal/model/settings.go`, `internal/service/bot_detection_service.go`, `frontend/src/pages/security/BotDetector.tsx`, `frontend/src/lib/api/types.ts`)

### Internal

- `const Version = "1.0.6"` in `internal/config/app_config.go`.

## [1.0.5] - 2026-07-07

### Internal

- HTTP fingerprint upgraded from SHA-1 to SHA-256, now includes JA4, JA4H, HTTP version, TLS version, and ALPN. (`internal/bot/fingerprint.go`)

### Changed

- Performance stats now show last-known P50/P95/P99 when window is empty instead of blank dash. (`internal/metrics/performance.go`)
- Demo banner now sticky top, full width, shows "Point your domain to IP: x.x.x.x" via `SERVER_IP` env. (`frontend/src/App.tsx`)
- Login page shows demo credentials (`DEMO_USER`/`DEMO_PASS`) when demo mode active. (`frontend/src/pages/auth/Login.tsx`)
- Added `DEMO_USER`, `DEMO_PASS`, `SERVER_IP` env vars to `.env`, `.env.demo`, `.env.example`. (`internal/config/app_config.go`)
- Health endpoint returns `demo_user`, `demo_pass`, `server_ip` when demo mode enabled. (`internal/api/v1/handler/health_handler.go`)
- DemoContext exposes `demoUser`, `demoPass`, `serverIP` from health response. (`frontend/src/contexts/DemoContext.tsx`)
- Domain-level `root_redirect` added — 302 redirect / to custom path (e.g. auto-login URL). (`internal/domain/app/app.go`, `internal/api/v1/handler/waf_handler.go`, `frontend/src/lib/api/types.ts`, `frontend/src/pages/applications/tabs/BasicTab.tsx`)
- `upstream_tls_sni` added to Advanced config — override TLS ServerName (SNI) for upstream HTTPS connections. Pool key includes SNI to prevent transport reuse conflicts. (`internal/domain/app/app.go`, `internal/transport/proxy_transport.go`, `internal/api/v1/handler/waf_handler.go`, `frontend/src/lib/api/types.ts`, `frontend/src/pages/applications/tabs/AdvancedTab.tsx`)
- CreateApp now syncs existing filesystem cert to DB or creates pending cert record and auto-issues via LE; no more manual sync needed for certs to appear in panel. (`internal/service/app_service.go`, `internal/service/certificate_service.go`, `main.go`)
- PerformanceMetrics shown always (no `return null` when empty); fallback `—` when no traffic data. (`frontend/src/components/shared/PerformanceMetrics.tsx`)
- Error toast on AppForm/Applications now shows actual API error message instead of generic fallback. (`frontend/src/pages/applications/AppForm.tsx`, `frontend/src/pages/applications/Applications.tsx`)
- SSL CertificateTable and SSLManager now show toast notifications on success/error instead of silent console.error. (`frontend/src/components/ssl/CertificateTable.tsx`, `frontend/src/pages/security/SSLManager.tsx`)

### Security

- Demo mode now blocks update/delete of immortal domain (`DEMO_DOMAIN_IMO`) via API guard in `AppService`. (`internal/service/app_service.go`)

### Internal

- Drop erroneous unique constraint `ip_access_rules_ip_range_key` on `ip_access_rules.ip_range` — app-level overlap check in service already prevents duplicates. (`internal/migration/init_postgres.sql`, `migrations/init_postgres.sql`)

---

## [1.0.4] - 2026-07-01

### Security

- SSL renew now forces re-issue via `--force` flag; previously `IssueAsync` skipped renewal if cert files existed on disk. (`internal/acme/service.go`, `internal/service/certificate_service.go`)

### Changed

- Added `POST /api/v1/certificates` endpoint to issue SSL certificates for new domains manually from the dashboard. (`internal/api/v1/handler/certificate_handler.go`, `internal/api/v1/router.go`, `internal/service/certificate_service.go`, `internal/api/v1/dto/certificate_dto.go`)
- SSL Manager: added "Add Domain" button that opens a dialog to issue a new Let's Encrypt certificate via acme.sh. (`frontend/src/pages/security/SSLManager.tsx`, `frontend/src/hooks/ssl/useSSLActions.ts`, `frontend/src/lib/api/client.ts`)
- ACME worker now serial (queue-based) so port 8080 is never contended; multiple renew/issue requests queue instead of erroring. (`internal/acme/service.go`)
- SSL auto-poll: frontend polls every 5s while any certificate is pending, stops after all resolved. (`frontend/src/hooks/ssl/useSSLCertificates.ts`)
- Bulk renew: "Renew Selected" button when certificates are selected in table. (`frontend/src/components/ssl/CertificateTable.tsx`)

### Internal

- Added `RenewAsync` method to `acme.Service` that calls `--issue --force`; `IssueAsync` retains original skip-if-exists behavior for auto-provisioning. (`internal/acme/service.go`)
- Added `IssueDomain(domain, appID)` to `CertificateService` creating a pending DB record then async-issuing. (`internal/service/certificate_service.go`)
- Added `IssueCertificateRequest` DTO. (`internal/api/v1/dto/certificate_dto.go`)
- Added `certificates.issue` to API client. (`frontend/src/lib/api/client.ts`)
- Certificate status auto-updated after async issue/renew via onComplete callback. (`internal/acme/service.go`, `internal/service/certificate_service.go`)
- Fixed `toCertificateInfo` marking pending certs as `IsExpiringSoon`. (`internal/service/certificate_service.go`)
- Fixed `CertificateDetailsDialog` using manual overlay instead of `DialogContent` component. (`frontend/src/components/ssl/CertificateDetailsDialog.tsx`)
- `const Version = "1.0.4"` in `internal/config/app_config.go`.

### Performance

- ACME serial worker avoids port 8080 contention; queue-based dedup prevents duplicate work. (`internal/acme/service.go`)

---

### Changed

- API `/api/v1/*` restricted to dashboard host only; requests from WAF-proxied domains go to WAF pipeline. CORS headers removed, no longer needed. (`internal/api/v1/router.go`)
- Removed `CORS_ALLOW_ORIGIN`, `CORS_ALLOW_METHODS`, `CORS_ALLOW_HEADERS`, `CORS_MAX_AGE` env vars. (`.env.example`, `.env`)
- Added demo mode: `DEMO=true` enables a shared demo instance where global config (bot, WAF, scoring, rate limit, protocol anomaly, IP reputation, certificates) is locked with a `403 Restrict Demo Only` response on any write attempt. (`internal/api/v1/handler/`)
- Demo mode exposes `demo` flag in `/health` response; frontend shows an amber banner when active. (`internal/api/v1/handler/health_handler.go`, `frontend/src/contexts/DemoContext.tsx`, `frontend/src/App.tsx`)
- Per-app config (domain, security rules, advanced settings, IP access rules) remains fully editable in demo mode.
- Auto-reset cron deletes all non-immortal apps and certificates on a configurable interval (`DEMO_AUTO_DEL` hours, 0 = disabled). Immortal domain set via `DEMO_DOMAIN_IMO`. ClickHouse analytics are never deleted. (`internal/service/demo_service.go`)
- First run seeds the immortal demo domain with a default app config if it does not exist. (`internal/service/demo_service.go`)
- All frontend API calls now use `apiBase` from `src/lib/api/client.ts` as single source of truth; removed inline `VITE_API_BASE_URL` fallbacks across 7 files. (`src/lib/api/client.ts`, `src/hooks/*`, `src/contexts/AuthContext.tsx`, `src/pages/auth/Setup.tsx`, `src/lib/field-metadata.ts`)

### Internal

- Embed frontend `dist/` into Go binary via `ui.go` at root; `//go:embed frontend/dist` reads build output directly without a copy step. (`ui.go`, `internal/api/v1/router.go`)
- Dashboard subdomain routing via `DASHBOARD_HOST` env var; loopback access always works as fallback. (`internal/api/v1/router.go`, `internal/config/app_config.go`)
- `deploy.sh` builds frontend with `VITE_API_BASE_URL=""` then `go build` embeds it directly. (`config/deploy.sh`)
- `frontend/dist/` excluded from git; embedded at compile time from source tree. (`.gitignore`)
- Added `DEMO`, `DEMO_DOMAIN_IMO`, `DEMO_AUTO_DEL` env vars to `.env` and `.env.example`.
- Added `DemoMode`, `DemoDomain`, `ResetIntervalH` fields to `AppConfig`; added `parseNonNegativeInt` helper. (`internal/config/app_config.go`)
- Added `DemoService` with scheduler goroutine and `DeleteAllExcept` repo methods. (`internal/service/demo_service.go`, `internal/repository/app_repository.go`, `internal/repository/certificate_repository.go`)
- Added `SettingsRepository.Update` generic key-value write for `last_demo_reset` tracking. (`internal/repository/settings_repository.go`)
- Added `DefaultAppConfig()` to `internal/domain/app/app.go` for seeding.
- `const Version = "1.0.4"` in `internal/config/app_config.go`.

---

## [1.0.3] - 2026-06-30

### Changed

- Enhanced pipeline trace with structured evidence for fingerprinting. Added `RequestMetadata` (ip, method, path, host, user_agent, ja4, ja4h, ja4h_ua_hash, actual_ua_hash, ua_match, http_fingerprint) to trace root. Each stage now captures structured evidence: BotDetection (signals array), WAF (matched rules with ID/category/severity), ProtocolAnomaly (violations array with type/score/detail), IPAccess (matched_rule, ip_range, action), CustomRules (id, name, action, scope), DecisionCache (action, source, reason). (`internal/pipeline/trace.go`, `internal/pipeline/pipeline.go`, handlers/)
- Frontend pipeline trace UI now shows only `reason` field; full JSON with `reason` + `evidence` available in Raw JSON toggle. (`frontend/src/pages/monitoring/Logs.tsx`)
- Added `FingerprintSection` to pipeline trace UI showing JA4, JA4H, JA4H_UA_Hash, ActualUA_Hash, and UA_Match comparison for admin observation. (`frontend/src/pages/monitoring/Logs.tsx`)
- Enhanced stable session scorer with IP+JA4+fingerprint matching. Stored format: `ja4|ja4h_ua_hash|fingerprint`. Evidence now includes `ja4_match`, `ja4h_match`, `fp_match` booleans. (`internal/pipeline/handlers/stable_session_scorer.go`)

### Internal

- `const Version = "1.0.3"` in `internal/config/app_config.go`.

---

## [1.0.2] - 2026-06-13

### Security

- Fix last remaining `{{.ObfKey}}` / `{{.ObfTarget}}` references in challenge HTML template that broke challenge page rendering (500 error).

### Changed

- Challenge-passed users now respect custom rule `skip` actions (skip_modules) so WAF bypass on known paths still works after solving a slider challenge. Previously the entire rules engine was skipped when a challenge cookie was present. (`internal/pipeline/handlers/rules_engine_handler.go`)
- Add `AUTO_MIGRATE` env flag (defaults to true). Set to false to skip automatic DB migration at startup.
- Fix PostgreSQL migration: `ADD CONSTRAINT IF NOT EXISTS` replaced with `DO $ ... EXCEPTION WHEN duplicate_table` blocks (PG compatible syntax).
- Fix performance percentile all showing identical values: wrong nearest-rank formula (N-1 instead of N), O(n^2) bubble sort blocking writers under read lock, and microsecond truncation losing sub-ms precision. (internal/metrics/performance.go)
- Fix percentile nearest-rank formula: replaced floor truncation with ceil-based index to avoid P95/P99 always returning the max value on small sample sizes. (internal/metrics/performance.go)
- Remove per-app security overrides (WAF/Bot/RateLimit profiles). Superseded by Security Rules (block/allow/challenge/skip per-app) and IP Access Rules (hard decision early-exit). (internal/domain/app/app.go, internal/model/app.go, internal/service/rate_limit_service.go, internal/config/postgres.go, frontend/src/)
- Render ChallengeConfig fields (Title, Description, Footer, CustomHTML, ShowRayID) from DB on challenge page instead of hardcoded text. (internal/pages/challenge.html, internal/pages/pages.go, internal/pipeline/handlers/challenge_handler.go)

### Internal

- `const Version = "1.0.2"` in `internal/config/app_config.go`.

---

## [1.0.1] - 2026-06-13

### Security

- Fix auth middleware X-User-ID header producing garbage via `string(rune(id))` -> `strconv.Itoa`.
- Add per-app trusted proxy CIDR configuration (`AdvancedConfig.TrustedProxies`) with right-to-left X-Forwarded-For walking.
- Close IP spoofing on dashboard API rate limiter via `TRUSTED_PROXIES` env var.
- Remove insecure inline IP extraction in challenge validator; now uses `ctx.ClientIP`.
- Fix race condition in `.env` write during setup (mutex + `0600` permissions).
- Remove XOR obfuscation from slider challenge; trajectory analysis unchanged.
- Use full 256-bit HMAC signature in challenge cookies with 32-char backward compat.
- Set session cookie `SameSite=Lax`.
- Cap regex cache at 500 entries with LRU eviction.
- Raise default bcrypt cost 10->12, fix `BCRYPT_COST` parsing bug.

### Changed

- Challenge cookie format check now accepts 2-part and 3-part cookies.
- `handleWAFVerify` IP extraction prioritises `CF-Connecting-IP`.
- Health endpoint returns version and identifies as `VibesWAF`.
- Frontend: Trusted Proxies section (textarea, one CIDR per line) in Advanced tab.

### Internal

- `ExtractClientIP()` / `ExtractClientIPStatic()` on `app.App`.

## [1.0.8] - 2026-09-01

### Changed

- Stream (TCP/UDP) apps now route through Go backend instead of direct nginx-to-upstream. Client → Nginx (port 10000-19999) → Go (port 40000-49999) → upstream. (`internal/stream/nginx.go`, `internal/stream/proxy.go`)
- Stream nginx config: added `ja4_stream_enable on`, per-app SSL certs, and `proxy_pass` to internal Go backend. (`internal/stream/nginx.go`)
- Added `BackendPort` field to AppConfig for Go internal listener port (40000-49999). (`internal/domain/app/app.go`)
- Added `StreamConfig` field to AppConfig for custom nginx stream directives. (`internal/domain/app/app.go`)
- Stream apps: auto-resolve both ListenPort (10000-19999) and BackendPort (40000-49999) with conflict detection. (`internal/service/app_service.go`)
- Frontend BasicTab: Stream apps now show Listen Port + Backend Port fields and a custom nginx config textarea. (`frontend/src/pages/applications/tabs/BasicTab.tsx`)

- Stream config files use default cert fallback when domain cert not yet issued, allowing nginx to start before ACME completes. (`internal/stream/nginx.go`)
- Removed `nginx -t` from stream setup — Go process runs non-root and can't test. Manual test on server instead. (`internal/service/app_service.go`)
- Stream apps now auto-issue ACME cert via certService after nginx conf + Go proxy start. (`internal/service/app_service.go`)
- Fixed STREAM_CONF_DIR default from `/etc/openresty/stream.d` to `/etc/nginx/stream.d`. Added `NGINX_BIN` env var for nginx path. (`internal/stream/nginx.go`, `.env.example`)
