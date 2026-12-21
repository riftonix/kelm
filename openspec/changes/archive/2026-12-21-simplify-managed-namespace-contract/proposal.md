# Simplify Managed Namespace Contract and Add Default Removal TTL

## Why

### Current Solution

Kelm currently requires every managed namespace to declare two labels (`kelm.riftonix.io/managed: "true"` and `kelm.riftonix.io/env.name`) and two annotations (`kelm.riftonix.io/ttl.removal` and `kelm.riftonix.io/updateTimestamp`). Omitting `env.name`, `ttl.removal`, or `updateTimestamp` rejects the namespace as `invalid_annotations` and prevents scheduling.

### Business Problems

- Opting a single temporary namespace into TTL cleanup requires boilerplate YAML with four metadata keys even when the user does not need multi-namespace grouping, a custom TTL, or a custom activity timestamp.
- Operators cannot define a cluster-wide default removal TTL for ephemeral namespaces.
- The `README.md` onboarding snippet has to construct a full multi-line manifest with an RFC 3339 timestamp instead of demonstrating a quick `kubectl` workflow.

## What Changes

### Goals

- Make `kelm.riftonix.io/managed: "true"` the sole required metadata key for Kelm to manage a namespace (namespaces without it continue to be ignored).
- Make `kelm.riftonix.io/env.name`, `kelm.riftonix.io/ttl.removal`, and `kelm.riftonix.io/updateTimestamp` optional when absent:
  - Missing `kelm.riftonix.io/env.name` treats the namespace as an isolated standalone environment identified as `<namespace>:standalone` so it never collides with or links to any grouped `kelm.riftonix.io/env.name`.
  - Missing `kelm.riftonix.io/ttl.removal` defaults to the configurable `DEFAULT_REMOVAL_TTL` environment variable (default `24h`, validated fail-fast on controller startup as a positive Go duration).
  - Missing `kelm.riftonix.io/updateTimestamp` bases expiry on the namespace's `CreationTimestamp` (or the latest group creation/update timestamp when grouped).
- Continue rejecting explicitly present empty values (`""`) and malformed values for `kelm.riftonix.io/env.name`, `kelm.riftonix.io/ttl.removal`, and `kelm.riftonix.io/updateTimestamp` as `invalid_annotations`.
- Reconcile standalone namespaces and live `standalone <-> grouped` label transitions immediately in the namespace watch loop without waiting for periodic resync.
- Rename `RETRY_DELAY` to `DELETION_RETRY_DELAY` (breaking change, no backwards compatibility) to clarify its purpose alongside `WATCH_RETRY_DELAY`.
- Replace `HOOKS_ACTIVE_DEADLINE_SECONDS` (`"1800"`) with `HOOKS_ACTIVE_DEADLINE` (`"1800s"`, breaking change, no backwards compatibility), accepting a positive Go duration that is a whole-second multiple (`>= 1s`, `d % time.Second == 0`) with fail-fast startup validation.
- Unify all controller environment variable validation under a single fail-fast startup contract (empty/unset uses the documented default; any invalid configured value fails controller startup immediately), covering `DELETION_RETRY_DELAY`, `WATCH_RETRY_DELAY`, `RESYNC_INTERVAL`, `DEFAULT_REMOVAL_TTL`, `HOOKS_ENABLED` (strict `"true"`/`"false"`), `HOOKS_ACTIVE_DEADLINE`, `HOOKS_RETRIES`, `HOOKS_SERVICE_ACCOUNT_NAME`, `IGNORED_NAMESPACES` (reject non-empty strings with no valid namespace entries such as `", ,"`), `HEALTH_ADDR`, and `METRICS_*`.
- Replace the `Getting Started` section in `README.md` with a concise 5-command `Quick Start` (`helm install`, `kubectl create namespace`, `kubectl label ... managed=true`, `kubectl annotate ... ttl.removal=15s`, `kubectl wait --for=delete`) followed by a link to the full `docs/tutorials/getting-started.md` guide, and update all affected documentation and Helm chart defaults.

### Scope

- **Controller configuration & discovery (`internal/app/`):**
  - Consolidate runtime environment variable validation in `internal/app/config.go` under one fail-fast startup contract (empty/unset -> default; invalid value -> startup error before connecting to Kubernetes):
    - Add `DEFAULT_REMOVAL_TTL` (`default: "24h"`, positive Go duration).
    - Rename `RETRY_DELAY` to `DELETION_RETRY_DELAY` (`default: "1h"`, positive Go duration) and convert `DELETION_RETRY_DELAY`, `WATCH_RETRY_DELAY` (`default: "10s"`), and `RESYNC_INTERVAL` (`default: "5m"`) from warn+fallback to fail-fast.
    - Make `HOOKS_ENABLED` strictly `"true"` or `"false"` via `parseStrictBoolEnv`.
    - Replace `HOOKS_ACTIVE_DEADLINE_SECONDS` with `HOOKS_ACTIVE_DEADLINE` (`default: "1800s"`, positive whole-second Go duration mapping losslessly to Kubernetes `Job.Spec.ActiveDeadlineSeconds`).
    - Validate `IGNORED_NAMESPACES` on startup so empty/unset uses defaults while non-empty values containing no valid namespace names (e.g. `", ,"`) fail startup.
  - Update `handleNamespace`, `invalidNamespaceSnapshot`, and discovery helpers in `internal/app/envs.go` to support absent optional metadata, `<namespace>:standalone` naming, and explicit empty-string rejection.
  - Update watch reconciliation in `internal/app/kelm.go` to handle standalone namespaces (without querying Kubernetes by `env.name` label selector) and track `namespace -> env` membership in memory so `standalone <-> grouped` transitions immediately reconcile both the previous and new environments.
  - Update and expand unit tests in `internal/app/config_test.go`, `internal/app/envs_test.go`, `internal/app/hook_jobs_test.go`, and `internal/app/kelm_test.go`.
- **Helm chart (`deploy/helm/values.yaml`):**
  - Add `DEFAULT_REMOVAL_TTL: "24h"`, rename `RETRY_DELAY` to `DELETION_RETRY_DELAY`, and replace `HOOKS_ACTIVE_DEADLINE_SECONDS: "1800"` with `HOOKS_ACTIVE_DEADLINE: "1800s"` under `deployments.controller.containers.kelm.env`.
- **Documentation (`README.md`, `docs/`):**
  - Replace `## Getting Started` in `README.md` with a 5-command `## Quick Start` linking to `docs/tutorials/getting-started.md`.
  - Update `docs/tutorials/getting-started.md`, `docs/how-to/configure-managed-namespaces.md`, `docs/how-to/deploy-with-helm.md`, `docs/reference/labels-and-annotations.md`, `docs/reference/environment-variables.md`, `docs/reference/helm-values.md`, `docs/reference/metrics.md`, `docs/explanation/ttl-and-env-grouping.md`, `docs/explanation/architecture.md`, and `docs/explanation/removal-hooks.md`.

### Non-Goals

- Changing `IGNORED_NAMESPACES` precedence or protected `kelm` namespace behavior.
- Removing or changing `scenario` in `internal/app/countdown.go`.
- Modifying Grafana dashboard JSON structure (`deploy/helm/dashboards/kelm.json` already handles `<namespace>:standalone` as a standard `env` label).

## Capabilities

### New Capabilities

- `managed-namespace-contract`: Define the minimal managed namespace metadata contract (`kelm.riftonix.io/managed: "true"` required; `env.name`, `ttl.removal`, and `updateTimestamp` optional when absent; explicit empty/malformed values rejected), deterministic `<namespace>:standalone` isolation, `DEFAULT_REMOVAL_TTL` configuration, and live watch reconciliation across standalone and grouped namespaces.

### Modified Capabilities

- `environment-removal-hooks`: Clarify that hook plans and expiry calculation apply equally to standalone environments (`<namespace>:standalone`) and namespaces omitting `kelm.riftonix.io/updateTimestamp`, and replace `HOOKS_ACTIVE_DEADLINE_SECONDS` with `HOOKS_ACTIVE_DEADLINE` (Go duration, default `1800s`).
- `operator-observability`: Clarify that Layer B per-environment metrics and `kelm_blocked_environment_info` use `<namespace>:standalone` for standalone namespaces and invalid managed namespaces without a non-empty `kelm.riftonix.io/env.name`.

## Impact

### Users and Business Processes

- Users can enable Kelm cleanup on any namespace with a single label (`kelm.riftonix.io/managed=true`) and opt into custom TTL, grouping, or update timestamps only when needed.
- Cluster operators gain a single `DEFAULT_REMOVAL_TTL` knob in Helm values and environment variables with fail-fast startup validation.
- Existing namespaces specifying `env.name`, `ttl.removal`, and `updateTimestamp` remain 100% compatible.

### Systems and Components

- `internal/app/config.go`, `internal/app/config_test.go`.
- `internal/app/envs.go`, `internal/app/envs_test.go`.
- `internal/app/hook_jobs.go`, `internal/app/hook_jobs_test.go`.
- `internal/app/kelm.go`, `internal/app/kelm_test.go`.
- `deploy/helm/values.yaml`.
- `README.md` and `docs/**`.
