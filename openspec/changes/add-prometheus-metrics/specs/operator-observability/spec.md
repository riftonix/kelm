# Operator Observability Specification

## Purpose

Expose controller liveness and readiness probes, graceful shutdown, two-layer Prometheus metrics (low-cardinality operational counters/histograms/gauges and pull-based per-environment live gauges), Helm monitoring integration, and a compact 16:9 Grafana dashboard.

## ADDED Requirements

### Requirement: Always-on health and readiness HTTP endpoints

The controller SHALL run an HTTP probe server on `HEALTH_ADDR` (default `:8081`) regardless of whether Prometheus metrics are enabled. It SHALL serve `GET /healthz` returning `200 OK` while the process is alive, and `GET /readyz` returning `503 Service Unavailable` until initial namespace discovery completes and during shutdown, and `200 OK` once ready.

#### Scenario: Health probes remain active when metrics are disabled

- **GIVEN** the controller starts with `METRICS_ENABLED=false` and default `HEALTH_ADDR`
- **WHEN** Kubernetes probes `GET /healthz` and `GET /readyz` on `:8081` after initial discovery succeeds
- **THEN** both endpoints return HTTP `200` and no metrics listener is bound on `:9090`

#### Scenario: Readiness transitions from unavailable to ready and back on shutdown

- **GIVEN** the health server has started before initial namespace discovery finishes
- **WHEN** `GET /readyz` is queried before discovery completes, after discovery completes, and after shutdown begins
- **THEN** `/readyz` returns `503` before discovery, `200` once initial discovery finishes, and `503` once graceful shutdown starts

### Requirement: Graceful controller shutdown

The controller SHALL listen for `SIGINT` and `SIGTERM`, mark readiness as unavailable, stop the namespace watch loop, cancel active countdown timers, and gracefully shut down its HTTP servers before exiting.

#### Scenario: Process receives SIGTERM

- **GIVEN** the controller is running with active environment countdowns and open HTTP servers
- **WHEN** the process receives `SIGTERM`
- **THEN** `/readyz` transitions to `503`, the watch context and countdown timers are cancelled, and the HTTP servers shut down cleanly

### Requirement: Dedicated Prometheus metrics HTTP endpoint

When `METRICS_ENABLED` is `true` (default), the controller SHALL run a separate HTTP server on `METRICS_ADDR` (default `:9090`) serving `GET /metrics` in Prometheus text format from a dedicated registry containing Go runtime metrics, process metrics, and `kelm_build_info{version, hooks_enabled}` set to `1`.

#### Scenario: Scraping /metrics exposes build info and runtime collectors

- **GIVEN** the controller runs with `METRICS_ENABLED=true` and `METRICS_ADDR=:9090`
- **WHEN** Prometheus scrapes `GET /metrics` on `:9090`
- **THEN** the response returns HTTP `200` containing `kelm_build_info`, `go_goroutines`, and `process_start_time_seconds`

#### Scenario: Invalid observability configuration fails startup

- **GIVEN** `METRICS_ENABLED` or `METRICS_PER_ENV_ENABLED` is set to a non-boolean value, or `HEALTH_ADDR`/`METRICS_ADDR` is invalid or collides with the other server address
- **WHEN** the controller validates its configuration on startup
- **THEN** startup fails with a descriptive configuration error

### Requirement: Low-cardinality operational state gauges (Layer A)

The controller SHALL expose low-cardinality operational gauges without `env` or `namespace` labels: `kelm_managed_environments`, `kelm_managed_namespaces`, `kelm_active_removals`, `kelm_blocked_environments{reason}`, and `kelm_last_resync_timestamp_seconds`. Blocked-environment counts SHALL reflect the current discovery state and return to `0` once an issue is resolved.

#### Scenario: Blocked environments are counted by reason without leaking stale values

- **GIVEN** a managed namespace group has invalid hooks or hooks annotations while `HOOKS_ENABLED=false`
- **WHEN** discovery runs and later the invalid group is fixed or removed
- **THEN** `kelm_blocked_environments{reason="..."}` reflects the current count during the failure and returns to `0` once resolved

### Requirement: Low-cardinality operational counters and histograms (Layer A)

The controller SHALL expose low-cardinality counters and histograms without `env` or `namespace` labels for removals (`kelm_environment_removals_total{result}`, `kelm_namespace_deletions_total{state}`, `kelm_namespace_deletion_duration_seconds{state}`), hooks (`kelm_hook_executions_total{phase, outcome}`, `kelm_hook_duration_seconds{phase}`), and controller loops (`kelm_watch_events_total{type}`, `kelm_watch_reconnects_total`, `kelm_resync_runs_total{result}`, `kelm_resync_duration_seconds`).

#### Scenario: Namespace deletion and environment removal outcomes update Layer A metrics

- **GIVEN** an expired environment completes pre-removal hooks, force-deletes a namespace, and completes post-removal hooks
- **WHEN** `/metrics` is scraped
- **THEN** `kelm_namespace_deletions_total{state="force-deleted"}`, `kelm_namespace_deletion_duration_seconds{state="force-deleted"}`, `kelm_hook_executions_total`, `kelm_hook_duration_seconds`, and `kelm_environment_removals_total{result="success"}` are incremented without carrying `env` or `namespace` labels

#### Scenario: Watch and resync activity updates controller health metrics

- **GIVEN** the namespace watch receives events, reconnects after a closed channel, and executes a periodic resync
- **WHEN** `/metrics` is scraped
- **THEN** `kelm_watch_events_total{type}`, `kelm_watch_reconnects_total`, `kelm_resync_runs_total{result}`, `kelm_resync_duration_seconds`, and `kelm_last_resync_timestamp_seconds` reflect the observed activity

### Requirement: Accurate namespace deletion state reporting during finalization

When a namespace disappears (`NotFound`) during the finalization fallback of forced deletion, the deletion result SHALL report state `"deleted"` rather than `"error"`.

#### Scenario: Namespace disappears before Finalize call completes

- **GIVEN** stage-1 deletion timed out and the subsequent `Finalize` call returns a Kubernetes `NotFound` error
- **WHEN** forced namespace deletion records the result and updates metrics
- **THEN** the result state is `"deleted"` and `kelm_namespace_deletions_total{state="deleted"}` is incremented rather than `state="error"`

### Requirement: Pull-based live per-environment metrics (Layer B)

When `METRICS_PER_ENV_ENABLED` is `true` (default), the controller SHALL emit live per-environment gauges on scrape from the current in-memory environment snapshot: `kelm_environment_expiration_timestamp_seconds{env}`, `kelm_environment_ttl_seconds{env}`, `kelm_environment_namespaces{env}`, `kelm_environment_info{env, has_pre_hooks, has_post_hooks}`, and `kelm_environment_namespace_info{env, namespace}`. Disappeared environments SHALL immediately stop appearing on subsequent scrapes.

#### Scenario: Active environment exposes expiration, TTL, hook flags, and namespace mapping

- **GIVEN** `METRICS_PER_ENV_ENABLED=true` and an active environment `preview-1` spans namespaces `preview-1-api` and `preview-1-db`
- **WHEN** `/metrics` is scraped
- **THEN** the scrape emits `kelm_environment_expiration_timestamp_seconds{env="preview-1"}`, `kelm_environment_ttl_seconds{env="preview-1"}`, `kelm_environment_namespaces{env="preview-1"} 2`, `kelm_environment_info{env="preview-1",...} 1`, and `kelm_environment_namespace_info` entries for both namespaces

#### Scenario: Removed environment disappears on next scrape

- **GIVEN** environment `preview-1` was previously exported in Layer B and is subsequently deleted
- **WHEN** `/metrics` is scraped again
- **THEN** no `kelm_environment_*` series with `env="preview-1"` are present in the output

#### Scenario: Disabling per-environment metrics omits Layer B while preserving Layer A

- **GIVEN** `METRICS_ENABLED=true` and `METRICS_PER_ENV_ENABLED=false`
- **WHEN** `/metrics` is scraped with active environments present
- **THEN** `kelm_managed_environments` and `kelm_managed_namespaces` are exported while all `kelm_environment_*` Layer B metrics are omitted

### Requirement: Helm health probes and metrics Service

The Helm chart under `deploy/helm/` SHALL always render `livenessProbe` (`/healthz`) and `readinessProbe` (`/readyz`) on the health container port (`health.port`, default `8081`). When `metrics.enabled` is `true`, the chart SHALL expose the `metrics` container port (`metrics.port`, default `9090`), support optional `metrics.podAnnotations`, and render a metrics `Service`.

#### Scenario: Default Helm render includes probes and metrics Service

- **GIVEN** `./deploy/helm` is rendered with default values
- **WHEN** inspecting the rendered manifests
- **THEN** the Deployment defines `livenessProbe` (`/healthz`) and `readinessProbe` (`/readyz`) on port `health` (`8081`), exposes port `metrics` (`9090`), and renders a `Service` targeting port `metrics`

#### Scenario: Disabling metrics omits metrics Service while preserving probes

- **GIVEN** `./deploy/helm` is rendered with `metrics.enabled=false`
- **WHEN** inspecting the rendered manifests
- **THEN** the Deployment retains `livenessProbe` and `readinessProbe` on port `health` (`8081`) and sets `METRICS_ENABLED="false"`, while no metrics `Service` or `ServiceMonitor` is rendered

### Requirement: Optional Helm ServiceMonitor and Grafana sidecar ConfigMap

The Helm chart under `deploy/helm/` SHALL keep `ServiceMonitor` (`metrics.serviceMonitor.enabled: false`) and Grafana sidecar dashboard `ConfigMap` (`metrics.grafanaDashboard.enabled: false`) disabled by default. When enabled, it SHALL render a `monitoring.coreos.com/v1` `ServiceMonitor` targeting port `metrics` and a `ConfigMap` labeled `grafana_dashboard: "1"` loaded from `deploy/helm/dashboards/kelm.json`.

#### Scenario: Default Helm render omits optional monitoring resources

- **GIVEN** `./deploy/helm` is rendered with default values
- **WHEN** inspecting the rendered manifests
- **THEN** neither a `ServiceMonitor` nor a Grafana dashboard `ConfigMap` is rendered

#### Scenario: Enabling ServiceMonitor and Grafana dashboard renders both resources

- **GIVEN** `./deploy/helm` is rendered with `metrics.serviceMonitor.enabled=true` and `metrics.grafanaDashboard.enabled=true`
- **WHEN** inspecting the rendered manifests
- **THEN** a `monitoring.coreos.com/v1` `ServiceMonitor` targeting port `metrics` and a `ConfigMap` labeled `grafana_dashboard: "1"` containing `kelm.json` are rendered

### Requirement: Single-screen 16:9 Grafana dashboard

The repository SHALL ship a valid Grafana dashboard JSON at `deploy/helm/dashboards/kelm.json` sized for a 16:9 viewport with a top KPI stat strip, a live environments table showing remaining TTL, TTL progress bar, hook status, and PromQL-joined per-environment CPU/RAM requests, limits, and actual usage (`kube-state-metrics` and kubelet `cAdvisor` via `kelm_environment_namespace_info`), deletion and hook health charts, and a collapsed controller internals row.

#### Scenario: Dashboard JSON is valid and references exported Kelm metrics

- **GIVEN** `deploy/helm/dashboards/kelm.json` is parsed as JSON
- **WHEN** validating its structure and PromQL targets
- **THEN** the JSON is valid, includes `datasource`, `namespace`, and `env` template variables, joins resource queries via `kelm_environment_namespace_info` with `group_left(env)`, and marks the controller internals row as collapsed
