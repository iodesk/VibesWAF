# Features

## Reverse Proxy

- OpenResty TLS termination
- HTTP/1.1, HTTP/2
- WebSocket support
- TCP/UDP stream proxy

## SSL

- Auto provisioning via ACME (per-domain)
- Wildcard certificates (DNS-01 / persist TXT)
- Per-app manual certificate selection (`ssl_mode`/`ssl_cert_domain` in `AppConfig`): reuse an existing certificate (e.g. a wildcard) for a subdomain without requesting a new one; the engine links the app domain to the chosen cert directory and skips issuance

## Protection

- OWASP CRS (Coraza)
- Custom security rules
- IP reputation
- Bot detection
- Rate limiting
- Flood protection
- Protocol anomaly detection
- Challenge page

## Scoring Engine

- Multi-stage scoring
- Trusted history
- Stable session detection
- Challenge trust levels
- Decision cache

## Observability

- ClickHouse analytics
- Pipeline trace
- Threat intelligence
- Per-stage metrics
- Async logging

## Performance

- Atomic config cache
- Transport pooling
- Buffer pooling
- Lock-free hot path
- Sharded flood protection
