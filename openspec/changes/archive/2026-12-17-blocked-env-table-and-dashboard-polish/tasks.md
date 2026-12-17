## 1. Snapshot and Layer B Metric (`kelm_blocked_environment_info`)

- [x] 1.1 Extend `metrics.Snapshot` and `snapshotCollector` in `internal/metrics/collector.go` / `internal/metrics/metrics.go` to store blocked environment member namespaces (`BlockedEnvSnapshot`) and invalid managed namespace metadata (`InvalidNamespaceSnapshot`: `EnvName` with namespace fallback, `Namespace`).
- [x] 1.2 Emit `kelm_blocked_environment_info{env, namespace, reason} 1` in `snapshotCollector.Collect()` when `perEnvEnabled` is `true`, and omit it when `perEnvEnabled` is `false`.
- [x] 1.3 Update `internal/app/envs.go` and `internal/app/kelm.go` to populate blocked member namespaces and invalid namespace `env.name` labels in discovery snapshots and watch updates.
- [x] 1.4 Add and update unit tests in `internal/metrics/metrics_test.go`, `internal/app/envs_test.go`, and `internal/app/kelm_test.go` verifying `kelm_blocked_environment_info` emission, resolution cleanup, and `METRICS_PER_ENV_ENABLED=false` suppression; run `go test ./...`.

## 2. Grafana Dashboard Polish (`deploy/helm/dashboards/kelm.json`)

- [x] 2.1 Sync the finalized `kelm.json` fixes into `deploy/helm/dashboards/kelm.json` (`/.../` `byRegexp` overrides, bold numeric `Blocked / Invalid` KPI, `Namespaces` list via `groupBy` `allValues` with uniform single-line height and native overflow hover, `PVC Req`/`PVC Use` columns in dynamic `bytes`, dynamic `custom.styleField` 75%/90% coloring on `CPU Use`/`RAM Use`/`PVC Use` with `(limit > 0) or (request > 0)` fallback and hidden style columns via `custom.hideFrom.viz: true`, flexible `custom.minWidth` full-width layout without horizontal scroll, removed `Pre/Post Hooks` columns, split `Namespace Deletions & Duration` and `Removal Hooks & Duration` panels with `> 0` bar filters, `min: 0`, and right-side `["max", "lastNotNull"]` table legends, `Controller Internals` bottom table legends with `h: 10`, and `now-1h` default range).
- [x] 2.2 Integrate `kelm_blocked_environment_info` into the `Live Environments` table so blocked/invalid environments sort to the top with their reason, namespaces, and joined CPU/RAM/PVC usage.
- [x] 2.3 Validate `deploy/helm/dashboards/kelm.json` JSON syntax, PromQL queries, and Helm chart rendering (`helm lint --strict ./deploy/helm`).

## 3. Documentation and Archive

- [x] 3.1 Document `kelm_blocked_environment_info{env, namespace, reason}` and updated dashboard panels in `docs/reference/metrics.md`.
- [x] 3.2 Bump `internal/version/version.go` and `deploy/helm/Chart.yaml` when ready to release, verify `go test ./...`, and archive this OpenSpec change into `openspec/specs/operator-observability/spec.md`.
