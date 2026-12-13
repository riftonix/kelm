# Tasks

## 1. Flatten `internal/pkg/` and Fix `k8s` Finalize State Bug

- [x] 1.1 Move `internal/pkg/k8s`, `internal/pkg/logger`, and `internal/pkg/timer` to `internal/k8s`, `internal/logger`, and `internal/timer`, remove the empty `internal/pkg/` directory, and update all Go imports across `cmd/` and `internal/`. Verify `internal/pkg` no longer exists and `go test ./...` passes.
- [x] 1.2 Remove the unconditional `result.State = "error"` overwrite after the `NotFound` check in `internal/k8s/k8s.go` (`ForceDeleteNamespaces` `Finalize` path) and add a unit test in `internal/k8s/k8s_test.go` confirming `Finalize` returning `NotFound` yields `State == "deleted"`. Verify `go test -race ./internal/k8s/...` passes.

## 2. Prometheus Metrics Package (`internal/metrics`)

- [x] 2.1 Add `github.com/prometheus/client_golang` to `go.mod` / `go.sum` and implement `internal/metrics/metrics.go` with a dedicated `prometheus.NewRegistry()`, Go and Process collectors, all Layer A instruments (`kelm_build_info`, `kelm_active_removals`, `kelm_environment_removals_total`, `kelm_namespace_deletions_total`, `kelm_namespace_deletion_duration_seconds`, `kelm_hook_executions_total`, `kelm_hook_duration_seconds`, `kelm_watch_events_total`, `kelm_watch_reconnects_total`, `kelm_resync_runs_total`, `kelm_resync_duration_seconds`, `kelm_last_resync_timestamp_seconds`), nil-safe recording methods, and `Handler() http.Handler` via `promhttp.HandlerFor`. Verify unit tests in `internal/metrics/metrics_test.go` confirm registration, label sets, recorded values without panics, nil-safety, and HTTP scrape output via `httptest`.
- [x] 2.2 Implement `internal/metrics/collector.go` with a `sync.RWMutex`-protected live snapshot (`EnvSnapshot`, blocked counts by reason) and a custom pull-based `prometheus.Collector` emitting Layer A gauges (`kelm_managed_environments`, `kelm_managed_namespaces`, `kelm_blocked_environments{reason}`) and optional Layer B gauges (`kelm_environment_expiration_timestamp_seconds`, `kelm_environment_ttl_seconds`, `kelm_environment_namespaces`, `kelm_environment_info`, `kelm_environment_namespace_info`) controlled by `perEnvEnabled`. Verify unit tests cover Layer B enabled/disabled, immediate disappearance of removed environments on subsequent scrapes, and blocked-reason zeroing on resolution under `go test -race ./internal/metrics/...`.

## 3. Controller Integration (`internal/app`)

- [x] 3.1 Add `observabilityConfig` parsing and validation in `internal/app/config.go` for `HEALTH_ADDR` (default `:8081`), `METRICS_ENABLED` (default `true`), `METRICS_ADDR` (default `:9090`), and `METRICS_PER_ENV_ENABLED` (default `true`), rejecting invalid booleans, invalid addresses, and colliding health/metrics addresses when metrics are enabled. Add unit tests in `internal/app/config_test.go` and verify `go test -race ./internal/app -run Test.*Config`.
- [x] 3.2 Implement `internal/app/server.go` providing `HealthServer` (`/healthz`, `/readyz` backed by `atomic.Bool`) and a shared HTTP server lifecycle helper (used for both health probes and mounting `metrics.Handler()` on `/metrics`) with `ReadHeaderTimeout` and context-driven graceful shutdown. Verify unit tests in `internal/app/server_test.go` with `httptest` and live local listeners confirm `/healthz` (`200`), `/readyz` (`503` -> `200` -> `503`), `/metrics` (`200`), and clean shutdown under `go test -race ./internal/app -run Test.*Server`.
- [x] 3.3 Extend `Env` in `internal/app/envs.go` with `Ttl` (`time.Duration`) and `ExpiresAt` (`time.Time`) and return blocked-environment counts/reasons (`invalid_annotations`, `invalid_hooks`, `hooks_disabled`, `protected_namespace`, `no_targets`) alongside assembled environments. Add unit tests in `internal/app/envs_test.go` verifying `Ttl`, `ExpiresAt`, and blocked reasons, and run `go test -race ./internal/app -run Test.*Env`.
- [x] 3.4 Instrument `internal/app/kelm.go` and `internal/app/hook_jobs.go` with health/metrics servers, `signal.NotifyContext` graceful shutdown (replacing `select {}`), snapshot updates on startup/watch/resync/removal, and Layer A recording for watch events/reconnects, resync runs/duration/timestamp, active removals, namespace deletions/durations, environment removals, and hook executions/durations. Add unit tests in `internal/app/kelm_test.go` and `internal/app/hook_jobs_test.go` verifying metrics and graceful shutdown, and run `go test -race ./internal/app/...`.

## 4. Helm Chart, Grafana Dashboard, and Documentation

- [x] 4.1 Create the compact 16:9 Grafana dashboard at `deploy/helm/dashboards/kelm.json` with `datasource`/`namespace`/`env` variables, top KPI stat strip, full-width `Live Environments` table (remaining TTL, LCD progress bar, hooks, and PromQL `group_left(env)` CPU/RAM requests/limits/usage joins via `kelm_environment_namespace_info`), deletion and hook health charts, and a collapsed `Controller Internals` row. Verify with a JSON/PromQL validation script that the file parses cleanly and references only exported Kelm and standard `kube-state-metrics`/`cAdvisor` metric names.
- [x] 4.2 Update `deploy/helm/values.yaml` and `deploy/helm/templates/deployment.yaml` (always-on health port `8081` with `/healthz` liveness and `/readyz` readiness probes, `METRICS_*` env vars, conditional `metrics` port `9090`, and `podAnnotations`) and add standalone `deploy/helm/templates/service.yaml`, `deploy/helm/templates/servicemonitor.yaml`, and `deploy/helm/templates/grafana-dashboard-configmap.yaml` (reading `dashboards/kelm.json` with `grafana_dashboard: "1"`). Verify with `helm lint ./deploy/helm` and `helm template` across default values, `metrics.enabled=false`, and `metrics.serviceMonitor.enabled=true` + `metrics.grafanaDashboard.enabled=true`.
- [x] 4.3 Add `docs/reference/metrics.md` documenting Layer A and Layer B metrics, cardinality guidance, PromQL join prerequisites (`kube-state-metrics` and kubelet `cAdvisor`), and dashboard setup; update `docs/reference/environment-variables.md`, `docs/reference/helm-values.md`, `docs/how-to/deploy-with-helm.md`, `docs/README.md`, and `README.md`. Verify all documented env vars, Helm keys, metric names, and cross-links match the implementation.

## 5. Integration Verification

- [x] 5.1 Run `go test -race ./...`, `helm lint ./deploy/helm`, and `helm template` matrix checks, verifying zero test failures, zero data races, and clean chart renders.

## Estimated file impact

Paths are relative to the repository root.

| Step | Expected files | Estimated lines |
| --- | --- | --- |
| 1.1 | Move `internal/pkg/{k8s,logger,timer}` -> `internal/{k8s,logger,timer}`; edit imports in `cmd/kelm/main.go`, `internal/app/*.go` | ~10 import edits + directory moves |
| 1.2 | `internal/k8s/k8s.go`, `internal/k8s/k8s_test.go` | -1 Go + 25-35 tests |
| 2.1 | `go.mod`, `go.sum`, new `internal/metrics/metrics.go`, `internal/metrics/metrics_test.go` | 180-220 Go + 90-120 tests |
| 2.2 | New `internal/metrics/collector.go`, `internal/metrics/metrics_test.go` | 120-150 Go + 80-100 tests |
| 3.1 | `internal/app/config.go`, `internal/app/config_test.go` | 55-75 Go + 70-90 tests |
| 3.2 | New `internal/app/server.go`, `internal/app/server_test.go` | 65-90 Go + 60-80 tests |
| 3.3 | `internal/app/envs.go`, `internal/app/envs_test.go` | 45-65 Go + 50-70 tests |
| 3.4 | `internal/app/kelm.go`, `internal/app/kelm_test.go`, `internal/app/hook_jobs.go`, `internal/app/hook_jobs_test.go` | 110-150 Go + 140-190 tests |
| 4.1 | New `deploy/helm/dashboards/kelm.json` | 350-500 JSON |
| 4.2 | `deploy/helm/values.yaml`, `deploy/helm/templates/deployment.yaml`, new `service.yaml`, `servicemonitor.yaml`, `grafana-dashboard-configmap.yaml` | 140-185 YAML |
| 4.3 | New `docs/reference/metrics.md`; edit `docs/reference/{environment-variables,helm-values}.md`, `docs/how-to/deploy-with-helm.md`, `docs/README.md`, `README.md` | 160-230 Markdown |
| 5.1 | No additional files | 0 |
