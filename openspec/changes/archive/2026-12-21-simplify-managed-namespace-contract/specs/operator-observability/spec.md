## MODIFIED Requirements

### Requirement: Pull-based live per-environment metrics (Layer B)

When `METRICS_PER_ENV_ENABLED` is `true` (default), the controller SHALL emit pull-based live gauges (`kelm_environment_expiration_timestamp_seconds{env}`, `kelm_environment_ttl_seconds{env}`, `kelm_environment_namespaces{env}`, `kelm_environment_info`, `kelm_environment_namespace_info{env, namespace}`, `kelm_blocked_environment_info{env, namespace, reason}`), using `<namespace>:standalone` as `env` when `env.name` is missing or empty. Removed or resolved entries SHALL disappear on the next scrape.

#### Scenario: Active environment exposes expiration, TTL, hook flags, and namespace mapping

- **GIVEN** `METRICS_PER_ENV_ENABLED=true` and an active environment `preview-1` spans namespaces `preview-1-api` and `preview-1-db`
- **WHEN** `/metrics` is scraped
- **THEN** the scrape emits `kelm_environment_expiration_timestamp_seconds{env="preview-1"}`, `kelm_environment_ttl_seconds{env="preview-1"}`, `kelm_environment_namespaces{env="preview-1"} 2`, `kelm_environment_info{env="preview-1",...} 1`, and `kelm_environment_namespace_info` entries for both namespaces

#### Scenario: Active standalone namespace uses standalone env label

- **GIVEN** `METRICS_PER_ENV_ENABLED=true` and a managed namespace `demo` omits `kelm.riftonix.io/env.name`
- **WHEN** `/metrics` is scraped
- **THEN** the scrape emits `kelm_environment_namespaces{env="demo:standalone"} 1` and `kelm_environment_namespace_info{env="demo:standalone",namespace="demo"} 1`

#### Scenario: Blocked and invalid-annotation environments expose per-namespace blocked info

- **GIVEN** `METRICS_PER_ENV_ENABLED=true`, environment `broken-hooks` spanning `broken-hooks-api` is blocked with `invalid_hooks`, managed namespace `bad-ttl-ns` (with `env.name="bad-ttl"`) fails annotation parsing, and managed namespace `bad-standalone-ns` (without `env.name`) fails annotation parsing
- **WHEN** `/metrics` is scraped, and later all issues are resolved
- **THEN** the first scrape emits `kelm_blocked_environment_info{env="broken-hooks",namespace="broken-hooks-api",reason="invalid_hooks"} 1`, `kelm_blocked_environment_info{env="bad-ttl",namespace="bad-ttl-ns",reason="invalid_annotations"} 1`, and `kelm_blocked_environment_info{env="bad-standalone-ns:standalone",namespace="bad-standalone-ns",reason="invalid_annotations"} 1`, and the scrape after resolution omits those series

#### Scenario: Removed environment disappears on next scrape

- **GIVEN** environment `preview-1` was previously exported in Layer B and is subsequently deleted
- **WHEN** `/metrics` is scraped again
- **THEN** no `kelm_environment_*` series with `env="preview-1"` are present in the output

#### Scenario: Disabling per-environment metrics omits Layer B while preserving Layer A

- **GIVEN** `METRICS_ENABLED=true` and `METRICS_PER_ENV_ENABLED=false`
- **WHEN** `/metrics` is scraped with active and blocked environments present
- **THEN** `kelm_managed_environments`, `kelm_managed_namespaces`, and `kelm_blocked_environments` are exported while all `kelm_environment_*` and `kelm_blocked_environment_info` Layer B metrics are omitted
