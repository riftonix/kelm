# Environment Variables

Kelm reads runtime configuration from environment variables. The Helm chart maps chart values to these variables.

| Variable | Default | Description |
|---|---|---|
| `IGNORED_NAMESPACES` | `default,kube-system,kube-node-lease,kube-public` | Comma-separated list of namespaces Kelm must ignore, even if `kelm.riftonix.io/managed: "true"` is set. Unset or `""` uses defaults; non-empty values containing no valid namespace names (e.g. `", ,"`) fail startup. |
| `DEFAULT_REMOVAL_TTL` | `24h` | Positive Go duration used when a managed namespace omits `kelm.riftonix.io/ttl.removal`. |
| `HOOKS_ENABLED` | `false` | Enables experimental removal hooks (`true` or `false`). |
| `HOOKS_SERVICE_ACCOUNT_NAME` | `""` | Existing runner ServiceAccount in `kelm`. Required when hooks are enabled. |
| `HOOKS_RETRIES` | `3` | Retry budget for each hook Job. Must be a nonnegative integer. |
| `HOOKS_ACTIVE_DEADLINE` | `1800s` | Deadline for each entire hook Job, including retries. Must be a positive Go duration that is a whole-second multiple (`>= 1s`). |
| `DELETION_RETRY_DELAY` | `1h` | Positive Go duration for the deletion retry timer. A [resync](../explanation/architecture.md#watch-and-resync) can trigger an earlier attempt. |
| `WATCH_RETRY_DELAY` | `10s` | Delay before reconnecting a failed or closed Kubernetes namespace watch. Must be a positive Go duration. |
| `RESYNC_INTERVAL` | `5m` | Interval for periodic resync of managed namespaces. Must be a positive Go duration. |
| `HEALTH_ADDR` | `:8081` | Listen address (`host:port`) for the always-on `/healthz` and `/readyz` HTTP server. |
| `METRICS_ENABLED` | `true` | Enables the Prometheus `/metrics` HTTP server (`true` or `false`). |
| `METRICS_ADDR` | `:9090` | Listen address (`host:port`) for the Prometheus `/metrics` HTTP server. Must not collide with `HEALTH_ADDR` when `METRICS_ENABLED=true`. |
| `METRICS_PER_ENV_ENABLED` | `true` | Enables pull-based per-environment Layer B metrics (`true` or `false`). |

All environment variables use fail-fast startup validation: unset or empty (`""`) values use the documented default (except `HOOKS_SERVICE_ACCOUNT_NAME`, which is required when `HOOKS_ENABLED=true`), and any invalid value rejects controller startup with a descriptive configuration error. See [Metrics, Health Probes, and Grafana Dashboard](metrics.md) for exported metrics and endpoints.
