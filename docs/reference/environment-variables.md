# Environment Variables

Kelm reads runtime configuration from environment variables. The Helm chart maps chart values to these variables.

| Variable | Default | Description |
|---|---|---|
| `IGNORED_NAMESPACES` | `default,kube-system,kube-node-lease,kube-public` | Comma-separated list of namespaces Kelm must ignore. Empty values fall back to defaults. |
| `HOOKS_ENABLED` | `false` | Enables experimental removal hooks when set to `true`. |
| `HOOKS_SERVICE_ACCOUNT_NAME` | `""` | Existing runner ServiceAccount in `kelm`. Required when hooks are enabled. |
| `HOOKS_RETRIES` | `3` | Retry budget for each hook Job. Must be a nonnegative integer. |
| `HOOKS_ACTIVE_DEADLINE_SECONDS` | `1800` | Deadline for each entire hook Job, including retries. Must be a positive integer. |
| `RETRY_DELAY` | `1h` | Positive Go duration for the deletion retry timer. A [resync](../explanation/architecture.md#watch-and-resync) can trigger an earlier attempt. |
| `WATCH_RETRY_DELAY` | `10s` | Delay before reconnecting a failed or closed Kubernetes namespace watch. Must be a positive Go duration. |
| `RESYNC_INTERVAL` | `5m` | Interval for periodic resync of managed namespaces. Must be a positive Go duration. |
| `HEALTH_ADDR` | `:8081` | Listen address (`host:port`) for the always-on `/healthz` and `/readyz` HTTP server. |
| `METRICS_ENABLED` | `true` | Enables the Prometheus `/metrics` HTTP server (`true` or `false`). |
| `METRICS_ADDR` | `:9090` | Listen address (`host:port`) for the Prometheus `/metrics` HTTP server. Must not collide with `HEALTH_ADDR` when `METRICS_ENABLED=true`. |
| `METRICS_PER_ENV_ENABLED` | `true` | Enables pull-based per-environment Layer B metrics (`true` or `false`). |

Invalid duration values are logged and replaced with defaults. Invalid hook retries or deadlines reject controller startup, as does an empty runner ServiceAccount when hooks are enabled. Invalid boolean values, malformed `HEALTH_ADDR`/`METRICS_ADDR` addresses, or colliding health and metrics addresses when `METRICS_ENABLED=true` also reject controller startup. See [Metrics, Health Probes, and Grafana Dashboard](metrics.md) for exported metrics and endpoints.
