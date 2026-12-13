# Operator Observability, Health Probes, and Grafana Dashboard Design

## Glossary and References

### References

- [Go module layout guidelines](https://go.dev/doc/modules/layout)
- [Prometheus Go client library](https://github.com/prometheus/client_golang)
- [Kelm architecture explanation](../../../docs/explanation/architecture.md)
- [Kelm standalone Helm chart](../../../deploy/helm/Chart.yaml)

## Context

See `proposal.md` for motivation. Kelm currently organizes helper packages under `internal/pkg/{k8s,logger,timer}` and runs a single-process controller in `internal/app/kelm.go` that ends with `select {}`. It has no HTTP listeners, no Kubernetes probes, no Prometheus dependency in `go.mod`, and no visibility into blocked environments beyond log lines in `internal/app/envs.go`.

In `internal/pkg/k8s/k8s.go` (lines 102-108), an unconditional `result.State = "error"` overwrites `result.State = "deleted"` when `Finalize` returns `NotFound`. Fixing this before instrumenting `NamespaceDeleteResult.State` ensures deletion error counters remain accurate.

## Goals / Non-Goals

### Goals

- Flatten `internal/pkg/*` into `internal/*` (`internal/k8s`, `internal/logger`, `internal/timer`, `internal/metrics`).
- Separate health probes (`:8081`, always on) from Prometheus metrics (`:9090`, opt-out via `METRICS_ENABLED`) and add clean signal-driven shutdown.
- Keep Layer A Prometheus counters/histograms strictly low-cardinality while serving live per-environment state (Layer B) through a pull-based custom `prometheus.Collector` with zero stale series.
- Enable per-environment CPU/RAM requests, limits, and actual usage in Grafana without expanding Kelm's Kubernetes RBAC.
- Provide optional Prometheus Operator `ServiceMonitor` and Grafana sidecar `ConfigMap` (`grafana_dashboard: "1"`) in the standalone Helm chart.

### Non-Goals

- Read Pods or `metrics.k8s.io` from inside Kelm.
- Ship `PrometheusRule` alerts, OpenTelemetry traces, or multi-replica leader election.
- Modify TTL calculation or removal hook execution semantics.

## Architecture and Component Boundaries

### Package Layout

```text
cmd/kelm/
  main.go
internal/
  app/
    config.go         # hooksConfig + observabilityConfig (HEALTH_ADDR, METRICS_*)
    countdown.go
    envs.go           # Env.Ttl, Env.ExpiresAt, envCollectionResult (envs + blocked counts)
    hook_jobs.go      # hook execution metrics
    hooks.go
    kelm.go           # signal.NotifyContext, health & metrics server lifecycle, watch/resync/removal metrics
    server.go         # HealthServer (/healthz, /readyz) and shared HTTP server lifecycle for health & metrics
  k8s/                # moved from internal/pkg/k8s (+ Finalize NotFound fix)
  logger/             # moved from internal/pkg/logger
  metrics/            # new package
    metrics.go        # Registry, Go/Process collectors, Layer A instruments, recorder API, Handler()
    collector.go      # Thread-safe live snapshot + custom prometheus.Collector (Layer A gauges + Layer B)
    metrics_test.go
  timer/              # moved from internal/pkg/timer
  version/
deploy/helm/
  dashboards/
    kelm.json         # Compact 16:9 Grafana dashboard
  templates/
    _helpers.tpl
    clusterrolebinding.yaml
    deployment.yaml
    grafana-dashboard-configmap.yaml
    hooks-rbac.yaml
    service.yaml
    serviceaccount.yaml
    servicemonitor.yaml
  values.yaml
```

### Runtime Data Flow

```text
SIGINT / SIGTERM --> signal.NotifyContext(ctx)
  ├── HealthServer (:8081, always on)
  │     ├── GET /healthz  --> 200 OK
  │     └── GET /readyz   --> 503 (boot/shutdown) | 200 (after initial getEnvs)
  ├── MetricsServer (:9090, when METRICS_ENABLED=true)
  │     └── GET /metrics  --> Registry (Go + Process + Layer A + LiveSnapshotCollector)
  └── Controller loop (Init -> getEnvs -> WatchWithContext(ctx) + resync + countdowns)
        ├── updates LiveSnapshot (envs + blocked reasons) on Init, event, resync, removal
        └── records Layer A counters/histograms/active_removals
```

## Component Changes

### 1. Package Flattening and `k8s` Bugfix

- Move `internal/pkg/k8s`, `internal/pkg/logger`, and `internal/pkg/timer` to `internal/k8s`, `internal/logger`, and `internal/timer` and update all imports across `cmd/` and `internal/`.
- Delete the stray `result.State = "error"` line in `internal/k8s/k8s.go` right after the `errors.IsNotFound(err)` branch inside `Finalize`, and add a regression unit test in `internal/k8s/k8s_test.go`.

### 2. `internal/metrics` Package

- **`metrics.go`**:
  - Uses `prometheus.NewRegistry()` (never `prometheus.DefaultRegisterer`), registering `collectors.NewGoCollector()` and `collectors.NewProcessCollector(collectors.ProcessCollectorOpts{})` so unit tests stay isolated and `go_goroutines` / `process_start_time_seconds` are exported.
  - Defines Layer A instruments:
    - `kelm_build_info{version, hooks_enabled}` (Gauge, value `1`)
    - `kelm_active_removals` (Gauge)
    - `kelm_environment_removals_total{result}` (Counter; `result` in `success`, `retry_scheduled`, `blocked`)
    - `kelm_namespace_deletions_total{state}` (Counter; `state` in `deleted`, `force-deleted`, `not-found`, `timeout`, `error`)
    - `kelm_namespace_deletion_duration_seconds{state}` (Histogram; buckets suitable for namespace deletion, e.g., `0.5, 1, 2, 5, 10, 20, 30, 60, 120`)
    - `kelm_hook_executions_total{phase, outcome}` (Counter; `phase` in `pre`, `post`; `outcome` normalized to `complete`, `failed`, `unknown`)
    - `kelm_hook_duration_seconds{phase}` (Histogram; buckets e.g. `1, 5, 15, 30, 60, 120, 300, 600, 1800`)
    - `kelm_watch_events_total{type}` (Counter; `type` = `string(event.Type)`)
    - `kelm_watch_reconnects_total` (Counter)
    - `kelm_resync_runs_total{result}` (Counter; `result` in `success`, `error`)
    - `kelm_resync_duration_seconds` (Histogram)
    - `kelm_last_resync_timestamp_seconds` (Gauge)
  - Nil-safe recorder methods (`if m == nil { return }`) so existing unit tests and disabled-metrics mode require zero boilerplate.
  - Exposes `Handler() http.Handler` backed by `promhttp.HandlerFor(registry, promhttp.HandlerOpts{})` so `internal/app` can mount Prometheus scraping onto its metrics HTTP server without `internal/metrics` owning HTTP server lifecycle or health probes.
- **`collector.go`**:
  - Holds `sync.RWMutex`-protected live snapshot:
    - `envs map[string]EnvSnapshot` (`Name`, `Namespaces []string`, `TTLSeconds float64`, `ExpiresAt time.Time`, `HasPreHooks bool`, `HasPostHooks bool`)
    - `blocked map[string]int` keyed by fixed reason set (`invalid_annotations`, `invalid_hooks`, `hooks_disabled`, `protected_namespace`, `no_targets`)
  - Supports atomic `ReplaceAll(envs, blocked)` (used on `Init` and `resyncCountdowns`), `UpsertEnv(env)` / `DeleteEnv(envName)` (used on watch events and completed removals), and `SetBlockedReasonDelta` / per-env blocked map (`blockedByEnv map[string]string` + `invalidNamespaceNames map[string]struct{}`) so both full resyncs and single-env watch updates keep `kelm_blocked_environments{reason}` accurate with zero drift!
  - On `Collect(ch chan<- prometheus.Metric)`:
    - Always emits Layer A snapshot gauges: `kelm_managed_environments`, `kelm_managed_namespaces`, and `kelm_blocked_environments{reason}` (for all five known reasons so Prometheus always sees `0` instead of missing series).
    - When `perEnvEnabled` is `true`, also emits Layer B gauges:
      - `kelm_environment_expiration_timestamp_seconds{env}` (`float64(snap.ExpiresAt.Unix())`)
      - `kelm_environment_ttl_seconds{env}` (`snap.TTLSeconds`)
      - `kelm_environment_namespaces{env}` (`float64(len(snap.Namespaces))`)
      - `kelm_environment_info{env, has_pre_hooks, has_post_hooks}` (`1`)
      - `kelm_environment_namespace_info{env, namespace}` (`1`, one per namespace in `snap.Namespaces`)

### 3. Controller Integration (`internal/app`)

- **`server.go`**:
  - `HealthServer`: `atomic.Bool` `ready`; `GET /healthz` returns `200 ok`; `GET /readyz` returns `200 ok` when `ready.Load()` is true else `503 not ready`.
  - Shared HTTP server runner used for both the always-on health listener (`:8081`) and the optional metrics listener (`:9090`, mounting `metrics.Handler()` on `/metrics`).
  - Configures `ReadHeaderTimeout` (e.g., `5s`) and shuts down gracefully with a bounded shutdown timeout (`5s`) when `ctx` is cancelled.

- **`config.go`**:
  - Add `observabilityConfig`:
    - `HealthAddr string` from `HEALTH_ADDR` (default `":8081"`)
    - `MetricsEnabled bool` from `METRICS_ENABLED` (default `true`)
    - `MetricsAddr string` from `METRICS_ADDR` (default `":9090"`)
    - `MetricsPerEnvEnabled bool` from `METRICS_PER_ENV_ENABLED` (default `true`)
  - Validate boolean values (`"true"`/`"false"` when non-empty), non-empty valid `host:port` addresses via `net.SplitHostPort`, and reject colliding `HEALTH_ADDR == METRICS_ADDR` when metrics are enabled.
- **`envs.go`**:
  - Extend `Env` with `Ttl time.Duration` and `ExpiresAt time.Time` (`removalBase.Add(ttlDuration)`).
  - Add `envSnapshotResult` (or `collectEnvs`) returning both active `map[string]Env` and blocked counts/entries (`invalid_annotations`, `invalid_hooks`, `hooks_disabled`, `protected_namespace`, `no_targets`) so `Init`, `handleNamespaceEvent`, and `resyncCountdowns` update the snapshot accurately without changing `getEnvs` call sites that only need `envs`.
- **`kelm.go`**:
  - In `Init()`: parse observability config, initialize `HealthServer` (`ready = false`) and optional `Metrics` + `MetricsServer`, set up `ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)`, start HTTP servers in goroutines (fail fast on bind error), run initial `collectEnvs`, populate snapshot and start countdowns, set `health.SetReady(true)`, run `WatchWithContext(ctx, ...)`, and on `<-ctx.Done()` set `health.SetReady(false)`, cancel all countdowns, and wait for HTTP server graceful shutdown.
  - Instrument:
    - `WatchWithContext`: watch start errors / closed channel -> `RecordWatchReconnect()`; events -> `RecordWatchEvent(string(event.Type))`.
    - `resyncCountdowns`: duration + `success`/`error` + `last_resync_timestamp_seconds` + `ReplaceAll`.
    - `handleNamespaceEvent`: `UpsertEnv` / `DeleteEnv` and blocked-state update.
    - `makeDeleteCallback`: `IncActiveRemovals()` / `DecActiveRemovals()`, blocked hook config/disabled -> `RecordEnvironmentRemoval("blocked")`, each `NamespaceDeleteResult` -> `RecordNamespaceDeletion(r.State, r.Duration)`, retry -> `RecordEnvironmentRemoval("retry_scheduled")`, success -> `DeleteEnv(env.Name)` + `RecordEnvironmentRemoval("success")`.
- **`hook_jobs.go`**:
  - Measure step duration (`time.Since(start)`), map outcome (`"complete"`, `"failed"`, or `"unknown"` for any ambiguous/api/missing state), and call `RecordHookExecution(phase, outcome, duration)`.

### 4. Helm Chart (`deploy/helm/`)

- **`values.yaml`** additions:
  ```yaml
  health:
    port: 8081

  metrics:
    enabled: true
    port: 9090
    path: /metrics
    perEnvEnabled: true
    podAnnotations: {}
    service:
      type: ClusterIP
      annotations: {}
    serviceMonitor:
      enabled: false
      interval: 30s
      scrapeTimeout: ""
      namespace: ""
      labels: {}
    grafanaDashboard:
      enabled: false
      namespace: ""
      folderAnnotation: ""
      labels:
        grafana_dashboard: "1"
  ```
- **`templates/deployment.yaml`**:
  - Always expose container port `health` (`{{ .Values.health.port }}`), env `HEALTH_ADDR: ":{{ .Values.health.port }}"`, and `livenessProbe` (`/healthz`) + `readinessProbe` (`/readyz`) targeting port `health`.
  - Always pass `METRICS_ENABLED`, `METRICS_ADDR`, and `METRICS_PER_ENV_ENABLED`.
  - When `metrics.enabled` is true, expose container port `metrics` (`{{ .Values.metrics.port }}`).
  - Render `podAnnotations` from `.Values.metrics.podAnnotations` when non-empty (enabling non-Operator `prometheus.io/scrape` setups).
- **`templates/service.yaml`**: rendered when `metrics.enabled` is true; exposes port `metrics`.
- **`templates/servicemonitor.yaml`**: rendered when `metrics.enabled && metrics.serviceMonitor.enabled`; `monitoring.coreos.com/v1` `ServiceMonitor` selecting the metrics `Service` on port `metrics`.
- **`templates/grafana-dashboard-configmap.yaml`**: rendered when `metrics.grafanaDashboard.enabled`; creates `ConfigMap` named `{{ include "kelm.fullname" . }}-dashboard` with `.Values.metrics.grafanaDashboard.labels` (default `grafana_dashboard: "1"`), optional `grafana_folder` annotation, and `data.kelm.json: {{ .Files.Get "dashboards/kelm.json" | toJson }}` (or indented block scalar `|-`).

### 5. 16:9 Grafana Dashboard (`deploy/helm/dashboards/kelm.json`)

- **Template variables:** `datasource` (Prometheus), `namespace` (controller namespace), `env` (multi-value + All, sourced from `label_values(kelm_environment_info, env)`).
- **Grid layout (24 columns, fits 16:9 without vertical scroll):**
  1. **Row 1 (y=0, h=3) - KPI Stat Strip (6 stat panels, 4 cols each):**
     - Active Environments (`kelm_managed_environments`)
     - Managed Namespaces (`kelm_managed_namespaces`)
     - Active Removals (`kelm_active_removals`)
     - Blocked / Invalid (`sum(kelm_blocked_environments)`, green `0` / red `>0`)
     - Deleted 24h & Success Rate (`sum(increase(kelm_namespace_deletions_total{state=~"deleted|force-deleted"}[24h]))`)
     - Version & Uptime (`time() - process_start_time_seconds` + `kelm_build_info`)
  2. **Row 2 (y=3, h=10) - Live Environments Table (24 cols):**
     - Columns: `Environment`, `Namespaces` (`kelm_environment_namespaces`), `Time Remaining` (`kelm_environment_expiration_timestamp_seconds - time()`, duration format, sorted ascending, thresholds `<900s` red / `<3600s` yellow / `>=3600s` green), `TTL Remaining %` (`clamp_min((kelm_environment_expiration_timestamp_seconds - time()) / kelm_environment_ttl_seconds, 0)`, LCD gauge progress bar), `CPU Req / Lim / Use` and `RAM Req / Lim / Use` (via `* on(namespace) group_left(env) kelm_environment_namespace_info` joined against `kube_pod_container_resource_{requests,limits}`, `container_cpu_usage_seconds_total`, and `container_memory_working_set_bytes`), `Hooks` (`has_pre_hooks` / `has_post_hooks` from `kelm_environment_info`).
  3. **Row 3 (y=13, h=6) - Deletion & Hooks Health (2 panels, 12 cols each):**
     - Left: Namespace Deletions by State (stacked bar, `sum by (state) (increase(kelm_namespace_deletions_total[$__rate_interval]))`).
     - Right: Deletion Duration p50/p95/p99 (`histogram_quantile`) & Hook Executions by phase/outcome.
  4. **Row 4 (y=19, collapsed: true) - Controller Internals:**
     - Watch events/s by `type` + watch reconnects (`kelm_watch_events_total`, `kelm_watch_reconnects_total`).
     - Time since last resync (`time() - kelm_last_resync_timestamp_seconds`) + resync duration.
     - Go goroutines (`go_goroutines`), controller CPU & memory (`process_resident_memory_bytes`, `rate(process_cpu_seconds_total[5m])`).

## Decisions

### Decision: Separate health (`:8081`) and metrics (`:9090`) HTTP servers

- **Chosen:** Two independent listeners (Option A), matching `controller-runtime` / `kubebuilder` conventions.
- **Rationale:** Guarantees Kubernetes liveness and readiness probes always work even when `METRICS_ENABLED=false`, isolates kubelet probe traffic from Prometheus scrape `Service`/NetworkPolicy exposure, and keeps endpoint responsibilities clean.
- **Alternative considered:** Single HTTP server on `:9090` conditionally registering `/metrics`. Rejected to preserve clean port isolation and independent probe lifecycle.

### Decision: Pull-based custom `prometheus.Collector` for live environment state

- **Chosen:** Compute Layer A live gauges and Layer B per-environment gauges on scrape from a `sync.RWMutex`-guarded in-memory snapshot.
- **Rationale:** Eliminates stale Prometheus series for deleted ephemeral environments without error-prone manual `DeleteLabelValues` tracking, avoids background ticker loops (Grafana computes remaining time from `expiration_timestamp - time()`), and allows instant toggling via `METRICS_PER_ENV_ENABLED`.
- **Alternative considered:** `GaugeVec` updated imperatively on events. Rejected due to risk of leaked series across resyncs and watch disconnects.

### Decision: Compute per-environment CPU/RAM footprint via PromQL join on `kelm_environment_namespace_info`

- **Chosen:** Export `kelm_environment_namespace_info{env, namespace} = 1` in Layer B and join with cluster `kube-state-metrics` and kubelet `cAdvisor` metrics in Grafana.
- **Rationale:** Keeps Kelm's RBAC strictly least-privilege (no cluster-wide Pod or `metrics.k8s.io` read access) and avoids duplicating cluster monitoring agents. Degrades gracefully to empty resource cells if a cluster lacks `kube-state-metrics` or `cAdvisor` scraping.
- **Alternative considered:** Querying Pods and `metrics.k8s.io` directly inside Kelm. Rejected because it requires breaking RBAC expansion and adds API server load.

### Decision: Store dashboard JSON at `deploy/helm/dashboards/kelm.json`

- **Chosen:** Single canonical file inside the chart directory, loaded by `grafana-dashboard-configmap.yaml` via `.Files.Get "dashboards/kelm.json"` when `metrics.grafanaDashboard.enabled=true`.
- **Rationale:** Avoids maintaining two copies of the JSON while enabling zero-touch Grafana sidecar auto-discovery (`grafana_dashboard: "1"`) and still keeping the raw JSON easy to import manually.

## Risks / Trade-offs

- **Cardinality of Layer B in clusters with thousands of concurrent environments** -> Each active environment creates 4 series plus 1 series per namespace. Mitigation: `METRICS_PER_ENV_ENABLED=false` disables Layer B completely while preserving all Layer A operational metrics; pull-based collection prevents dead-series accumulation after deletion.
- **Missing `kube-state-metrics` or kubelet `cAdvisor` scrape in minimal clusters** -> Resource columns in the Live Environments table show empty (`-`). Mitigation: document these optional cluster prerequisites in `docs/reference/metrics.md`; all Kelm-native panels continue operating normally.
- **Port collision if operator sets `HEALTH_ADDR` equal to `METRICS_ADDR`** -> Prevented by explicit startup validation in `internal/app/config.go`.

## Migration Plan

### Rollout

Backward-compatible in-place `helm upgrade --install kelm ./deploy/helm`:

- No RBAC changes, no selector changes, and no breaking `values.yaml` changes.
- Liveness/readiness probes (`:8081`) and metrics (`:9090` + `Service`) activate cleanly on upgrade; `ServiceMonitor` and Grafana sidecar `ConfigMap` remain opt-in (`false` by default).

### Rollback

`helm rollback kelm` restores the previous Deployment without touching managed namespaces.

## Verification

- Run `go test -race ./...` covering `internal/k8s` (`Finalize` `NotFound` fix), `internal/metrics` (Layer A, Layer B toggle, disappearance of deleted env series, `Handler()` `/metrics`), and `internal/app` (config validation, `/healthz`, `/readyz`, HTTP server graceful shutdown, controller shutdown, watch/resync/deletion/hook instrumentation).
- Validate `deploy/helm/dashboards/kelm.json` is valid JSON referencing the exact exported metric names.
- Run `helm lint ./deploy/helm` and `helm template` across 3 matrices: default values, `metrics.enabled=false`, and `metrics.serviceMonitor.enabled=true` + `metrics.grafanaDashboard.enabled=true` + `metrics.podAnnotations`.
