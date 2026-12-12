# Operator Observability, Health Probes, and Grafana Dashboard

## Why

### Current Solution

Kelm exposes operational state only through container logs, runs without HTTP liveness or readiness probes, blocks indefinitely on `select {}` without graceful shutdown, and nests internal helper packages under `internal/pkg/`. Additionally, `internal/pkg/k8s/k8s.go` contains a state-reporting bug where a `NotFound` error during namespace finalization is overwritten with `"error"` instead of `"deleted"`.

### Business Problems

Cluster operators cannot see which preview environments are currently active, how much TTL remains, how much CPU/RAM each environment requests or consumes, whether environments are blocked by invalid annotations or disabled hooks, or how frequently namespace deletion falls back to forced finalizer removal. Without `/healthz` and `/readyz` endpoints, Kubernetes cannot detect wedged or uninitialized controller pods, and without structured Prometheus metrics, operators cannot alert on watch disconnects, stalled resyncs, or deletion failures.

## What Changes

### Scope

- Flatten `internal/pkg/{k8s,logger,timer}` to `internal/{k8s,logger,timer}` following Go module layout best practices, introduce `internal/metrics` for Prometheus metrics, and add health/metrics HTTP server lifecycle management in `internal/app`.
- Fix the `NamespaceDeleteResult.State` bug in `internal/k8s/k8s.go` where `NotFound` during `Finalize` is unconditionally overwritten with `"error"`.
- Replace `select {}` in `internal/app/kelm.go` with graceful shutdown via `signal.NotifyContext`, cancelling active countdown timers and shutting down HTTP servers cleanly on `SIGINT`/`SIGTERM`.
- Add an always-on health HTTP server (`HEALTH_ADDR`, default `:8081`) serving `GET /healthz` (liveness) and `GET /readyz` (readiness: `503` until initial discovery completes and during shutdown, `200` while watching).
- Add a separate Prometheus metrics HTTP server (`METRICS_ENABLED`, default `true`; `METRICS_ADDR`, default `:9090`) serving `GET /metrics` from a dedicated `prometheus.NewRegistry()` with Go and Process collectors and two metric layers:
  - **Layer A (low-cardinality operational metrics):** `kelm_managed_environments`, `kelm_managed_namespaces`, `kelm_active_removals`, `kelm_blocked_environments{reason}`, `kelm_environment_removals_total{result}`, `kelm_namespace_deletions_total{state}`, `kelm_namespace_deletion_duration_seconds{state}`, `kelm_hook_executions_total{phase, outcome}`, `kelm_hook_duration_seconds{phase}`, `kelm_watch_events_total{type}`, `kelm_watch_reconnects_total`, `kelm_resync_runs_total{result}`, `kelm_resync_duration_seconds`, `kelm_last_resync_timestamp_seconds`, and `kelm_build_info{version, hooks_enabled}`.
  - **Layer B (live per-environment metrics, gated by `METRICS_PER_ENV_ENABLED`, default `true`):** pull-based custom `prometheus.Collector` emitting `kelm_environment_expiration_timestamp_seconds{env}`, `kelm_environment_ttl_seconds{env}`, `kelm_environment_namespaces{env}`, `kelm_environment_info{env, has_pre_hooks, has_post_hooks}`, and `kelm_environment_namespace_info{env, namespace}` (for PromQL joins with `kube-state-metrics` and kubelet `cAdvisor` without expanding Kelm's RBAC).
- Update `deploy/helm/` with always-on `livenessProbe`/`readinessProbe` on the health port (`8081`), `metrics` configuration (`enabled`, `port: 9090`, `path`, `perEnvEnabled`, `podAnnotations`), a standalone `Service`, an optional Prometheus Operator `ServiceMonitor` (`metrics.serviceMonitor.enabled: false`), and an optional Grafana sidecar `ConfigMap` (`metrics.grafanaDashboard.enabled: false`) sourced from `deploy/helm/dashboards/kelm.json`.
- Ship a compact 16:9 Grafana dashboard (`deploy/helm/dashboards/kelm.json`) featuring KPI stat strip, live environments table (remaining TTL, progress bar, per-environment CPU/RAM requests/limits/usage via PromQL join, hooks), deletion and hook health charts, and a collapsed controller internals row.
- Document metrics, probes, environment variables, Helm values, and dashboard setup in `docs/reference/metrics.md`, `docs/reference/environment-variables.md`, `docs/reference/helm-values.md`, `docs/how-to/deploy-with-helm.md`, `docs/README.md`, and `README.md`.

### Non-Goals

- Expand Kelm's ClusterRole to read Pods or `metrics.k8s.io` directly (per-environment resource usage is computed in PromQL by joining `kelm_environment_namespace_info` with cluster `kube-state-metrics` and kubelet `cAdvisor` metrics).
- Add OpenTelemetry tracing, push-gateway metrics, or alerting rule CRDs (`PrometheusRule`) in this change.
- Change namespace TTL calculation, grouping semantics, or removal hook execution contracts.

## Capabilities

### New Capabilities

- `operator-observability`: Always-on health/readiness probes, graceful controller shutdown, two-layer Prometheus metrics (low-cardinality operational metrics and pull-based per-environment live metrics), Helm monitoring integration (`Service`, `ServiceMonitor`, optional Grafana sidecar `ConfigMap`), and a 16:9 Grafana dashboard.

### Modified Capabilities

None.

## Impact

### Users and Business Processes

- Cluster operators gain real-time visibility into active ephemeral environments, expiration countdowns, per-environment resource footprints, blocked configurations, forced finalizer removals, and hook execution health via Prometheus and Grafana.
- Kubernetes automatically monitors controller liveness and readiness on `:8081` regardless of whether Prometheus metrics are enabled.

### Systems and Components

- `internal/pkg/{k8s,logger,timer}` moves to `internal/{k8s,logger,timer}`; new `internal/metrics` package is added alongside `github.com/prometheus/client_golang` in `go.mod`.
- `internal/app` gains graceful shutdown, health/metrics server lifecycle, and metric instrumentation; `internal/k8s/k8s.go` fixes finalizer `NotFound` state reporting.
- `deploy/helm/` gains probes, `Service`, optional `ServiceMonitor`, optional Grafana dashboard `ConfigMap`, and `deploy/helm/dashboards/kelm.json`.

### Data and Integrations

- No Kubernetes RBAC changes are required; existing ClusterRoleBinding and optional hook Role remain unchanged.
- In-memory environment snapshot is served on scrape via a custom `prometheus.Collector`, preventing stale Prometheus series when ephemeral environments disappear.
