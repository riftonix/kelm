## MODIFIED Requirements

### Requirement: Pull-based live per-environment metrics (Layer B)

When `METRICS_PER_ENV_ENABLED` is `true` (default), the controller SHALL emit pull-based live gauges from the in-memory snapshot: `kelm_environment_expiration_timestamp_seconds{env}`, `kelm_environment_ttl_seconds{env}`, `kelm_environment_namespaces{env}`, `kelm_environment_info`, `kelm_environment_namespace_info{env, namespace}`, and `kelm_blocked_environment_info{env, namespace, reason}`. Removed or resolved entries SHALL disappear on the next scrape.

#### Scenario: Active environment exposes expiration, TTL, hook flags, and namespace mapping

- **GIVEN** `METRICS_PER_ENV_ENABLED=true` and an active environment `preview-1` spans namespaces `preview-1-api` and `preview-1-db`
- **WHEN** `/metrics` is scraped
- **THEN** the scrape emits `kelm_environment_expiration_timestamp_seconds{env="preview-1"}`, `kelm_environment_ttl_seconds{env="preview-1"}`, `kelm_environment_namespaces{env="preview-1"} 2`, `kelm_environment_info{env="preview-1",...} 1`, and `kelm_environment_namespace_info` entries for both namespaces

#### Scenario: Blocked and invalid-annotation environments expose per-namespace blocked info

- **GIVEN** `METRICS_PER_ENV_ENABLED=true`, environment `broken-hooks` spanning `broken-hooks-api` is blocked with `invalid_hooks`, and managed namespace `bad-ttl-ns` (with `env.name="bad-ttl"`) fails annotation parsing
- **WHEN** `/metrics` is scraped, and later both issues are resolved
- **THEN** the first scrape emits `kelm_blocked_environment_info{env="broken-hooks",namespace="broken-hooks-api",reason="invalid_hooks"} 1` and `kelm_blocked_environment_info{env="bad-ttl",namespace="bad-ttl-ns",reason="invalid_annotations"} 1`, and the scrape after resolution omits both series

#### Scenario: Removed environment disappears on next scrape

- **GIVEN** environment `preview-1` was previously exported in Layer B and is subsequently deleted
- **WHEN** `/metrics` is scraped again
- **THEN** no `kelm_environment_*` series with `env="preview-1"` are present in the output

#### Scenario: Disabling per-environment metrics omits Layer B while preserving Layer A

- **GIVEN** `METRICS_ENABLED=true` and `METRICS_PER_ENV_ENABLED=false`
- **WHEN** `/metrics` is scraped with active and blocked environments present
- **THEN** `kelm_managed_environments`, `kelm_managed_namespaces`, and `kelm_blocked_environments` are exported while all `kelm_environment_*` and `kelm_blocked_environment_info` Layer B metrics are omitted

### Requirement: Single-screen 16:9 Grafana dashboard

The repository SHALL ship a valid 16:9 Grafana dashboard JSON at `deploy/helm/dashboards/kelm.json` with a KPI strip, a live environments table (top-sorted blocked rows with reason, uniform-height namespace lists with hover tooltip, TTL, and joined CPU/RAM/PVC), separate deletion and hook RED charts with symmetrical legends, and a collapsed controller internals row. Queries SHALL support multi-cluster `cluster` filtering and slash-delimited `byRegexp` overrides.

#### Scenario: Dashboard JSON is valid and references exported Kelm metrics

- **GIVEN** `deploy/helm/dashboards/kelm.json` is parsed as JSON
- **WHEN** validating its structure, overrides, and PromQL targets
- **THEN** the JSON is valid, includes `datasource`, `cluster`, `namespace`, and `env` variables, uses slash-delimited `byRegexp` matchers (`/.../`) including `unit: "bytes"` for RAM and PVC columns, displays namespace lists with hover tooltip without `Pre/Post Hooks` columns, surfaces `kelm_blocked_environment_info` rows at the top of the table, joins CPU/RAM/PVC via `on(cluster, namespace) group_left(env)`, separates deletion and hook panels with right-side table legends and `min: 0`, and marks controller internals as collapsed
