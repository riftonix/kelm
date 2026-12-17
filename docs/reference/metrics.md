# Metrics, Health Probes, and Grafana Dashboard

Kelm exposes two separate HTTP endpoints:

- **Health probe server** (`HEALTH_ADDR`, default `:8081`, always on):
  - `GET /healthz` — returns `200 OK` while the controller process is running.
  - `GET /readyz` — returns `503 Service Unavailable` during startup and graceful shutdown, and `200 OK` once initial namespace discovery completes.
- **Prometheus metrics server** (`METRICS_ADDR`, default `:9090`, controlled by `METRICS_ENABLED`, default `true`):
  - `GET /metrics` — exports metrics from a dedicated Prometheus registry containing Go runtime collectors (`go_*`), process collectors (`process_*`), and Kelm's two metric layers.

Health probes stay active even when `METRICS_ENABLED=false`.

## Layer A: Low-Cardinality Operational Metrics

Layer A metrics never carry `env` or `namespace` labels, keeping cardinality bounded regardless of how many ephemeral environments are created and deleted over time.

| Metric | Type | Labels | Description |
|---|---|---|---|
| `kelm_build_info` | Gauge | `version`, `hooks_enabled` | Always `1`; reports controller version and whether removal hooks are enabled. |
| `kelm_managed_environments` | Gauge | — | Current number of active managed environments. |
| `kelm_managed_namespaces` | Gauge | — | Current number of namespaces across active managed environments. |
| `kelm_active_removals` | Gauge | — | Number of environment removals currently in progress. |
| `kelm_blocked_environments` | Gauge | `reason` | Current count of blocked environments or invalid managed namespaces. Always exported for all five reasons (`invalid_annotations`, `invalid_hooks`, `hooks_disabled`, `protected_namespace`, `no_targets`), returning to `0` once resolved. |
| `kelm_environment_removals_total` | Counter | `result` | Total environment removal attempts by outcome (`success`, `retry_scheduled`, `blocked`). |
| `kelm_namespace_deletions_total` | Counter | `state` | Total namespace deletion attempts by resulting state (`deleted`, `force-deleted`, `not-found`, `timeout`, `error`). |
| `kelm_namespace_deletion_duration_seconds` | Histogram | `state` | Duration of namespace deletion attempts in seconds. |
| `kelm_hook_executions_total` | Counter | `phase`, `outcome` | Total removal hook Job executions by phase (`pre`, `post`) and normalized outcome (`complete`, `failed`, `unknown`). |
| `kelm_hook_duration_seconds` | Histogram | `phase` | Duration of removal hook step executions in seconds. |
| `kelm_watch_events_total` | Counter | `type` | Total Kubernetes namespace watch events received by event type (`ADDED`, `MODIFIED`, `DELETED`, etc.). |
| `kelm_watch_reconnects_total` | Counter | — | Total Kubernetes namespace watch reconnect attempts. |
| `kelm_resync_runs_total` | Counter | `result` | Total periodic namespace resync runs (`success`, `error`). |
| `kelm_resync_duration_seconds` | Histogram | — | Duration of periodic namespace resync runs in seconds. |
| `kelm_last_resync_timestamp_seconds` | Gauge | — | Unix timestamp of the last successful periodic namespace resync. |

## Layer B: Live Per-Environment Metrics

When `METRICS_PER_ENV_ENABLED=true` (default), Kelm serves live per-environment gauges on each scrape via a pull-based custom `prometheus.Collector` backed by the controller's in-memory snapshot. Deleted environments disappear immediately on the next scrape without leaving stale Prometheus series.

| Metric | Type | Labels | Description |
|---|---|---|---|
| `kelm_environment_expiration_timestamp_seconds` | Gauge | `env` | Unix timestamp when the environment TTL expires. |
| `kelm_environment_ttl_seconds` | Gauge | `env` | Configured TTL duration of the environment in seconds. |
| `kelm_environment_namespaces` | Gauge | `env` | Number of removable namespaces belonging to the environment. |
| `kelm_environment_info` | Gauge | `env`, `has_pre_hooks`, `has_post_hooks` | Always `1`; exposes hook presence flags per active environment. |
| `kelm_environment_namespace_info` | Gauge | `env`, `namespace` | Always `1`; maps each active environment to its managed namespaces for PromQL joins. |
| `kelm_blocked_environment_info` | Gauge | `env`, `namespace`, `reason` | Always `1`; maps each blocked environment member namespace (or invalid managed namespace with `reason="invalid_annotations"` and `env` falling back to the namespace name when `kelm.riftonix.io/env.name` is missing) to its blocking reason. Disappears immediately on the next scrape once resolved. |

### Cardinality Guidance

Each active environment produces `4 + N` active time series in Layer B (where `N` is the number of namespaces in the environment). Each currently blocked environment or invalid managed namespace adds `1` series per affected `(env, namespace)` pair via `kelm_blocked_environment_info`. Because Layer B uses pull-based collection, completed or resolved entries never accumulate dead series in Kelm.

In clusters with thousands of concurrent environments where per-environment series are unnecessary, set `METRICS_PER_ENV_ENABLED=false` (Helm value `deployments.controller.containers.kelm.env.METRICS_PER_ENV_ENABLED="false"`). All Layer A operational metrics remain available.

## Per-Environment Resource Usage via PromQL Joins

Kelm intentionally does not expand its Kubernetes RBAC to read Pods or `metrics.k8s.io`. Instead, `kelm_environment_namespace_info{env, namespace}` and `kelm_blocked_environment_info{env, namespace, reason}` enable PromQL joins with standard cluster metrics for both active and blocked environments:

- **`kube-state-metrics`**: `kube_pod_container_resource_requests`, `kube_pod_container_resource_limits`, and `kube_persistentvolumeclaim_resource_requests_storage_bytes`
- **kubelet `cAdvisor` / volume stats**: `container_cpu_usage_seconds_total`, `container_memory_working_set_bytes`, and `kubelet_volume_stats_used_bytes`

Example query for per-environment memory usage (single- and multi-cluster compatible):

```promql
sum by (env) (
  container_memory_working_set_bytes{cluster=~"$cluster", container!="", container!="POD"}
  * on(cluster, namespace) group_left(env)
  (
    max by (cluster, namespace, env) (kelm_environment_namespace_info{cluster=~"$cluster"})
    or
    max by (cluster, namespace, env) (kelm_blocked_environment_info{cluster=~"$cluster", namespace!=""})
  )
)
```

> **Scrape configuration note:** Both `kelm_environment_namespace_info` and `kelm_blocked_environment_info` emit a `namespace` label containing the managed environment's namespace name. Both the Helm chart's VictoriaMetrics `VMServiceScrape` (`nuc-victoria-metrics`) and Prometheus Operator `ServiceMonitor` (`nuc-kube-prometheus-stack`) preconfigure `honorLabels: true` so the scraper preserves that label for `on(cluster, namespace)` joins while still tagging all other Kelm metrics with the controller's namespace. If you configure scraping manually, enable `honor_labels: true` on the Kelm scrape job.

If a cluster does not scrape `kube-state-metrics` or `cAdvisor`, the CPU/RAM/PVC columns in the Grafana Live Environments table gracefully display `-` while all Kelm-native panels continue working normally.

## Grafana Dashboard Setup

The repository ships a compact 16:9 Grafana dashboard at [`deploy/helm/dashboards/kelm.json`](../../deploy/helm/dashboards/kelm.json) (default time range `now-1h`) containing:

- **Template Variables**: `datasource`, `cluster` (`All` / `.*` by default, backward-compatible with single-cluster setups that omit a `cluster` label), `namespace`, and `env` (covering both active and blocked environments).
- **KPI Stat Strip**: active environments, managed namespaces, active removals, bold numeric blocked/invalid count, 24h deletions & success rate, and controller version & uptime.
- **Live Environments Table**: blocked/invalid environments pinned to the top with their concrete blocking `Status` reason (`invalid_annotations`, `invalid_hooks`, `hooks_disabled`, `protected_namespace`, `no_targets`), active environments sorted by remaining TTL, uniform single-line `Namespaces` lists, LCD TTL remaining progress bar, and PromQL-joined CPU/RAM/PVC requests, limits, and dynamically threshold-colored usage.
- **Namespace Deletions & Duration** and **Removal Hooks & Duration**: separate RED panels (`min: 0`, right-side table legends) pairing stacked event bars with `p95` duration lines.
- **Controller Internals** *(collapsed by default)*: watch events & reconnects, resync health & duration, and Go runtime / controller resource usage.

### Option 1: Automatic Sidecar Provisioning via Helm

Enable the dashboard `ConfigMap` (labeled `grafana_dashboard: "1"`, default namespace `monitoring`, folder `Kelm`) alongside either VictoriaMetrics `VMServiceScrape` or Prometheus Operator `ServiceMonitor`:

```sh
# VictoriaMetrics Operator
helm upgrade --install kelm oci://ghcr.io/riftonix/charts/kelm --version 0.3.1 \
  --set nuc-victoria-metrics.enabled=true \
  --set generic.grafanaDashboard.enabled=true

# Prometheus Operator
helm upgrade --install kelm oci://ghcr.io/riftonix/charts/kelm --version 0.3.1 \
  --set nuc-kube-prometheus-stack.enabled=true \
  --set generic.grafanaDashboard.enabled=true
```

### Option 2: Manual Import

Import `deploy/helm/dashboards/kelm.json` directly through **Grafana → Dashboards → Import** and select your Prometheus datasource.
