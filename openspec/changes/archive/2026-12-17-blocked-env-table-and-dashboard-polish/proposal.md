# Expose Per-Environment Blocked Info Metric and Polish Grafana Dashboard

## Why

### Current Solution

Kelm exports aggregate blocked counts via Layer A `kelm_blocked_environments{reason}`, while Layer B (`METRICS_PER_ENV_ENABLED=true`) only emits live series for valid active environments (`kelm_environment_*`). In `deploy/helm/dashboards/kelm.json`, the top `Blocked / Invalid` KPI shows a red count without identifying *which* environment or namespace is blocked, several `byRegexp` overrides omit `/.../` delimiters (causing `RAM Req`/`RAM Lim`/`RAM Use` to display raw bytes instead of `MiB`/`GiB`), the `Live Environments` table shows namespace counts and `Pre/Post Hooks` flags instead of actual namespace names, and the bottom charts mix deletion latency with hook counts using asymmetrical legends.

### Business Problems

- On-call engineers seeing `Blocked / Invalid > 0` cannot tell from the dashboard which namespace or environment is broken or why, failing the "3 AM on-call test" and forcing controller log inspection.
- `RAM Req`, `RAM Lim`, and `RAM Use` render unformatted byte integers in Grafana due to unslashed `byRegexp` patterns (`"^RAM "`).
- Viewing namespace counts instead of actual namespace names adds friction when investigating multi-namespace preview environments, while `Pre/Post Hooks` columns add visual clutter and mixed deletion/hook panels reduce readability.

## What Changes

### Goals

- Export pull-based Layer B `kelm_blocked_environment_info{env, namespace, reason}` (`1`) when `METRICS_PER_ENV_ENABLED=true`, covering both blocked environment groups and managed namespaces with invalid annotations, disappearing immediately once resolved.
- Update `deploy/helm/dashboards/kelm.json` to:
  - surface blocked/invalid environments at the top of the `Live Environments` table with their affected namespaces, reason, and resource usage while keeping the top `Blocked / Invalid` KPI as a bold single number;
  - replace the namespace count column with the list of actual namespaces (uniform single-line row height with hover tooltip), add `PVC Req` / `PVC Use` storage columns (`kube-state-metrics` + `kubelet` volume stats), and remove `Pre/Post Hooks` columns;
  - fix all `byRegexp` override patterns to use `/.../` regex syntax so RAM and PVC columns render dynamically in `bytes` (`MiB`/`GiB`) and CPU renders with 2 decimals;
  - separate bottom panels cleanly into `Namespace Deletions & Duration` and `Removal Hooks & Duration` with `min: 0`, symmetrical right-side table legends, `Controller Internals` bottom table legends (`h: 10`), and default `now-1h` range.

### Scope

- **`internal/app/` and `internal/metrics/`:**
  - Retain member namespaces alongside blocked reason in discovery snapshots (`BlockedEnvSnapshot` / `InvalidNamespaceSnapshot`, preserving `kelm.riftonix.io/env.name` with fallback to namespace name).
  - Emit `kelm_blocked_environment_info{env, namespace, reason} 1` in `snapshotCollector.Collect` when `perEnvEnabled` is `true`, and omit it when `perEnvEnabled` is `false`.
  - Add unit tests covering active, blocked, invalid-annotation, resolved, and `METRICS_PER_ENV_ENABLED=false` states.
- **`deploy/helm/dashboards/kelm.json`:**
  - Apply the table, KPI, `byRegexp`, and bottom-panel improvements verified against live Grafana (`13.x`) + VictoriaMetrics.
- **Documentation (`docs/reference/metrics.md`):**
  - Document `kelm_blocked_environment_info{env, namespace, reason}` in the Layer B reference and cardinality guidance.

### Non-Goals

- Changing Layer A `kelm_blocked_environments{reason}` semantics or adding `env`/`namespace` labels to Layer A counters/histograms.
- Changing namespace reconciliation, TTL computation, or hook execution logic.
- Performing implementation or version release in this spec-only step (implementation follows once `kelm.json` polish is finalized).

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `operator-observability`: Add pull-based Layer B `kelm_blocked_environment_info{env, namespace, reason}` metric and update the bundled 16:9 Grafana dashboard layout, regex overrides, namespace list display, and top-sorted blocked rows.

## Impact

### Users and Business Processes

- Operators immediately see *which* ephemeral environment or namespace is blocked and *why* at the top of the `Live Environments` table (including how much CPU/RAM it continues to consume), while keeping the top KPI strip clean and scannable.
- All RAM, CPU, deletion, and hook visualizations render with proper units and symmetrical layout in Grafana.

### Systems and Components

- `internal/metrics/collector.go`, `internal/metrics/metrics.go`, `internal/metrics/metrics_test.go`.
- `internal/app/envs.go`, `internal/app/kelm.go`, `internal/app/envs_test.go`, `internal/app/kelm_test.go`.
- `deploy/helm/dashboards/kelm.json`.
- `docs/reference/metrics.md`.
