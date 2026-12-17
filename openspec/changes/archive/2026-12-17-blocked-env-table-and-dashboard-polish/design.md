# Design: Expose Per-Environment Blocked Info Metric and Polish Grafana Dashboard

## Context

`snapshotCollector` (`internal/metrics/collector.go`) already tracks active environments (`envs`), blocked environment groups (`blockedEnvs map[string]string`), and managed namespaces failing annotation parsing (`invalidNamespaces map[string]struct{}`) in memory on every discovery/watch update. However, `Collect()` currently only emits Layer A aggregate counts (`kelm_blocked_environments{reason}`), leaving Layer B blind to blocked or invalid environments.

In addition, live testing of `deploy/helm/dashboards/kelm.json` on Grafana 13.3 revealed that Grafana's `stringToJsRegex` wraps `byRegexp` patterns lacking leading `/` in `^...$`, breaking `"^RAM "`, `"^CPU "`, `"^hook "`, and `"^resync "` overrides. Operational review against Google SRE / Grafana best practices also identified actionable improvements for the table and bottom charts.

## Goals / Non-Goals

### Goals

- Export `kelm_blocked_environment_info{env, namespace, reason} 1` from `snapshotCollector` when `METRICS_PER_ENV_ENABLED=true`, using the same pull-based lifecycle as `kelm_environment_namespace_info{env, namespace}` (zero stale series after resolution).
- Preserve `honorLabels: true` compatibility so `namespace` holds the managed namespace name and can join cleanly with `kube-state-metrics` and `cAdvisor` CPU/RAM metrics.
- Pin blocked/invalid environments to the top of the `Live Environments` table while retaining a clean bold numeric `Blocked / Invalid` KPI card.
- Keep `Live Environments` rows visually uniform (single-line `Namespaces` list with cell `inspect: true`, no `Pre/Post Hooks` columns) and split the bottom timeseries into symmetrical RED-aligned panels.

### Non-Goals

- Adding `env` or `namespace` labels to Layer A metrics (`kelm_blocked_environments{reason}` stays bounded to the 5 known reasons).
- Introducing VictoriaMetrics-only MetricsQL functions in `kelm.json` (all PromQL must remain standard Prometheus-compatible).

## Decisions

### Decision 1: Layer B `kelm_blocked_environment_info{env, namespace, reason}`

- Extend `metrics.Snapshot` with structured blocked entries:
  - `BlockedEnvSnapshot`: `{ Name string, Reason string, Namespaces []string }` (sorted, deduplicated) replacing `map[string]string` (or stored alongside helper methods `SetBlockedEnv(envName, reason string, namespaces []string)`).
  - `InvalidNamespaceSnapshot`: `{ EnvName string, Namespace string }` for managed namespaces rejected during `handleNamespace(ns)` (`EnvName` populated from `ns.Labels["kelm.riftonix.io/env.name"]` when non-empty, falling back to `ns.Name`).
- In `snapshotCollector.Collect()`:
  - Layer A (`kelm_blocked_environments{reason}`) continues emitting exact aggregate counts across all 5 known reasons unchanged.
  - When `perEnvEnabled` is `true`, emit `kelm_blocked_environment_info{env, namespace, reason} 1`:
    - For each blocked env in `c.blockedEnvs`: emit one series per namespace in `Namespaces` (or a single series with `namespace=""` if `Namespaces` is empty).
    - For each invalid namespace in `c.invalidNamespaces`: emit one series with `env=entry.EnvName`, `namespace=entry.Namespace`, `reason="invalid_annotations"`.
  - When `perEnvEnabled` is `false`, omit `kelm_blocked_environment_info` along with all other Layer B metrics.
- Cardinality impact: `1` series per blocked `(env, namespace)` while currently broken; vanishes on the very next scrape once fixed or deleted.

### Decision 2: Top-Sorted Blocked Rows and Uniform Table Layout in `kelm.json`

- **Top KPI (`Blocked / Invalid`)**: Keep `sum(kelm_blocked_environments{cluster=~"$cluster", namespace=~"$namespace"})` with `textMode: "value"` so it renders as a large bold red (`>=1`) or green (`0`) number.
- **Namespace list & symmetry**:
  - Replace `kelm_environment_namespaces` count with a union of active and blocked namespace info:
    `max by (env, namespace) (kelm_environment_namespace_info{cluster=~"$cluster", env=~"$env"} or label_replace(kelm_blocked_environment_info{cluster=~"$cluster", env=~"$env"}, "dummy", "", "", ""))` (or simply `max by (env, namespace) (kelm_environment_namespace_info{...} or max by (env, namespace) (kelm_blocked_environment_info{...}))`).
  - Use Grafana `merge` -> `groupBy` (`env` grouped, `namespace` aggregated via `allValues`, numeric fields via `firstNotNull`, blocked `reason` via `firstNotNull`) -> `organize`.
  - Remove `Pre Hooks` and `Post Hooks` columns.
  - Configure `Namespaces` column with `custom.cellOptions: { type: "auto", wrapText: false }`, `custom.inspect: false`, and compact flexible `custom.minWidth` floors (`Environment: 110`, `Namespaces: 120`, `Time Remaining: 105`, `TTL Remaining %: 115`, `CPU*: 68`, `RAM*/PVC*: 74`) without rigid `custom.width` so rows stay uniform height and the table dynamically stretches to 100% width without horizontal scrolling.
  - Display actual `CPU Use`, `RAM Use`, and `PVC Use` values directly in the table, colored dynamically via hidden `custom.styleField` (`cpu_style`, `ram_style`, `pvc_style` hidden with `custom.hideFrom.viz: true`) against `(limit > 0) or (request > 0)` (`< 75%` or unbounded: green `#73BF69`, `75–90%`: yellow `#FADE2A`, `>= 90%`: red `#F2495C`).
- **Surfacing blocked environments at the top**:
  - In `TimeRemaining`, union active remaining seconds with a sentinel negative value for blocked environments (e.g., `-1` from `kelm_blocked_environment_info * 0 - 1`). Because the table sorts by `Time Remaining` ascending (`desc: false`), all blocked/invalid environments automatically appear first.
  - Add a `Status` / `Reason` column (or value mapping on negative `Time Remaining` -> `"BLOCKED"` in red) displaying the concrete `reason` (`invalid_annotations`, `invalid_hooks`, `hooks_disabled`, `protected_namespace`, `no_targets`) for blocked rows and `Active` (or `-`) for healthy rows.
  - Update the `$env` template variable query to include both active and blocked environments:
    `label_values(kelm_environment_info{cluster=~"$cluster", namespace=~"$namespace"}, env)` or union via `kelm_blocked_environment_info`.
  - Join CPU/RAM queries against `max by (cluster, namespace, env) (kelm_environment_namespace_info{...} or max by (cluster, namespace, env) (kelm_blocked_environment_info{...}))` so blocked environments still report live cluster resource usage.

### Decision 3: Fix `byRegexp` Overrides and Align Bottom RED Panels

- Wrap all `byRegexp` override options in explicit `/.../` delimiters:
  - `/^v/` (Version & Uptime)
  - `/^(Value #)?CPU/` (`unit: "short"`, `decimals: 2`)
  - `/^(Value #)?(RAM|PVC)/` (`unit: "bytes"` -> dynamic `MiB`/`GiB`, width `95`)
  - `/^deletion p/` and `/ p95$/` (right-axis latency lines in seconds)
  - `/^resync (success|error)$/` (right-axis resync run counts)
- Split bottom panels cleanly by domain with `min: 0`, `> 0` filtering on `increase(...)` bar series (avoiding zero-count `Last *` noise), and identical right-side table legends (`displayMode: "table"`, `placement: "right"`, `calcs: ["max", "lastNotNull"]` — mathematically valid for both counts and latency quantiles):
  - Panel 8 (left): **Namespace Deletions & Duration** (stacked `{{state}}` bars + `deletion p95` line on right axis).
  - Panel 9 (right): **Removal Hooks & Duration** (`hook {{phase}}/{{outcome}}` bars + `hook {{phase}} p95` lines on right axis).
- Set default dashboard time window to `now-1h` (KPI `Deleted 24h` retains explicit `[24h]`).

## Risks / Trade-offs

- **Mixed active + blocked rows in one table:** Using `-1` as the sentinel `Time Remaining` for blocked environments requires a Grafana value mapping (`range: -inf..0` -> `Blocked` in red) so `-1 s` is never shown literally, while ensuring overdue active environments (still deleting) vs blocked environments remain distinguishable via the `Status` / `Reason` column.
- **Label `namespace` on `kelm_blocked_environment_info`:** Just like `kelm_environment_namespace_info`, it relies on `honorLabels: true` in `VMServiceScrape` / `ServiceMonitor` (already enabled by default in the chart) so the managed namespace label is preserved rather than overwritten by the controller's release namespace.
