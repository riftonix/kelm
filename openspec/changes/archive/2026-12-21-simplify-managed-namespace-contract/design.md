# Design: Simplify Managed Namespace Contract and Add Default Removal TTL

## Context

`handleNamespace` (`internal/app/envs.go`) currently rejects any managed namespace missing `kelm.riftonix.io/env.name`, `kelm.riftonix.io/ttl.removal`, or `kelm.riftonix.io/updateTimestamp`. Furthermore, the namespace watch handler (`internal/app/kelm.go`) always reloads an environment by listing namespaces with label selector `kelm.riftonix.io/managed=true,kelm.riftonix.io/env.name=<envName>`. That selector cannot find namespaces that omit `kelm.riftonix.io/env.name`, and it cannot detect when a namespace moves between standalone mode and a named group until the next periodic resync.

## Goals / Non-Goals

### Goals

- Require only `kelm.riftonix.io/managed: "true"` for a namespace to be managed by Kelm.
- Isolate namespaces without `kelm.riftonix.io/env.name` so they can never accidentally merge with a grouped environment whose `env.name` happens to equal the namespace name.
- Provide `DEFAULT_REMOVAL_TTL` (default `24h`) and align all controller environment variables under one consistent fail-fast startup validation contract (empty/unset -> default; any invalid value -> startup failure), including renaming `RETRY_DELAY` -> `DELETION_RETRY_DELAY` and replacing `HOOKS_ACTIVE_DEADLINE_SECONDS` (`"1800"`) -> `HOOKS_ACTIVE_DEADLINE` (`"1800s"`).
- Treat explicitly present empty values (`""`) and malformed values for `env.name`, `ttl.removal`, and `updateTimestamp` as `invalid_annotations`.
- Keep watch reconciliation immediate for standalone namespaces and for live `standalone <-> grouped` label changes.
- Streamline `README.md` with a 5-command `Quick Start` and link to `docs/tutorials/getting-started.md`.

### Non-Goals

- Changing `IGNORED_NAMESPACES` or `kelm` protected namespace rules.
- Altering Prometheus metric schemas or Grafana dashboard queries.
- Rejecting existing non-positive `ttl.removal` annotations beyond current `time.ParseDuration` checks (only `DEFAULT_REMOVAL_TTL` requires a strictly positive duration).

## Decisions

### Decision 1: Deterministic Standalone Environment Identifier (`<namespace>:standalone`)

- When `kelm.riftonix.io/env.name` is absent (`!ok`), assign `EnvName = ns.Name + ":standalone"`.
- Rationale:
  - Kubernetes forbids `:` in label values (`[A-Za-z0-9-_.]`), so `<namespace>:standalone` is mathematically guaranteed never to collide with any valid `kelm.riftonix.io/env.name`.
  - Namespace names are unique within a cluster, so two standalone namespaces never collide with each other.
  - The identifier is 100% deterministic across watch events, resyncs, and controller restarts — preventing Prometheus cardinality churn, preserving `cancelCountdownsForEnv` / `activeRemovals` keys, and working cleanly in `fake.Clientset` tests where `ns.UID` is empty.
  - `:` has no special regex meaning in PromQL/RE2 and renders cleanly in Grafana's `Live Environments` table (`Environment` column) and `$env` template variable without dashboard changes.
- `invalidNamespaceSnapshot(ns)` also falls back to `ns.Name + ":standalone"` when `kelm.riftonix.io/env.name` is missing or empty, so a broken standalone namespace keeps the same `env` label once fixed.

### Decision 2: Distinguishing Absent Metadata vs Present Empty Values

- Use Go map comma-ok lookups (`val, ok := ...`) in `handleNamespace`:
  - `kelm.riftonix.io/env.name`:
    - `ok && val == ""` -> return error (`invalid_annotations`).
    - `ok && val != ""` -> grouped environment (`EnvName = val`).
    - `!ok` -> standalone environment (`EnvName = ns.Name + ":standalone"`).
  - `kelm.riftonix.io/ttl.removal`:
    - `ok && val == ""` -> return error (`invalid_annotations`).
    - `ok` -> parse via `time.ParseDuration(val)`; parse failure returns error (`invalid_annotations`).
    - `!ok` -> use configured `DEFAULT_REMOVAL_TTL`.
  - `kelm.riftonix.io/updateTimestamp`:
    - `ok && val == ""` -> return error (`invalid_annotations`).
    - `ok` -> parse via `timer.ParseTime(val)`; parse failure returns error (`invalid_annotations`).
    - `!ok` -> leave `UpdateTimestamp` as zero `time.Time{}`.
- Expiry calculation already uses `timer.GetMaxTime(rawEnv.CreationTimestamp, rawEnv.UpdateTimestamp)`, so a zero `UpdateTimestamp` naturally falls back to `CreationTimestamp` (and in multi-namespace groups, any member's valid `updateTimestamp` or later `CreationTimestamp` still wins).
- Omit `"UpdateTimestamp"` from structured `Env '<name>' updated` log fields when `env.UpdateTimestamp.IsZero()` so logs do not print `0001-01-01 00:00:00 +0000 UTC`.

### Decision 3: Unified Fail-Fast Startup Configuration

Consolidate startup configuration validation in `internal/app/config.go` so every controller environment variable follows one predictable rule: **unset or `""` uses the documented default; any invalid configured value fails startup immediately before connecting to Kubernetes or starting HTTP servers** (while invalid per-namespace labels/annotations remain isolated as `invalid_annotations` without crashing the controller).

- **Positive Go durations** (`parsePositiveDurationEnv(name, defaultVal)`):
  - `DEFAULT_REMOVAL_TTL` (default `24h`, string helper preserving `"24h"` when unset and trimmed env string when set).
  - `DELETION_RETRY_DELAY` (renamed from `RETRY_DELAY`, default `1h`, no backwards compatibility).
  - `WATCH_RETRY_DELAY` (default `10s`).
  - `RESYNC_INTERVAL` (default `5m`).
  - Reject unparseable durations or values `<= 0` at startup instead of logging a warning and falling back.
- **Whole-second positive Go duration (`HOOKS_ACTIVE_DEADLINE`):**
  - Replace `HOOKS_ACTIVE_DEADLINE_SECONDS` with `HOOKS_ACTIVE_DEADLINE` (default `1800s` = `30 * time.Minute`, no backwards compatibility).
  - Parse via `time.ParseDuration` in `getHooksConfig()`, rejecting values `< time.Second` or `d % time.Second != 0` so `int64(d / time.Second)` maps losslessly to Kubernetes `Job.Spec.ActiveDeadlineSeconds` and matches `context.WithTimeout` in `hook_jobs.go`.
- **Strict booleans (`parseStrictBoolEnv`):**
  - Apply `parseStrictBoolEnv` to `HOOKS_ENABLED` (default `false`) in addition to `METRICS_ENABLED` and `METRICS_PER_ENV_ENABLED`, rejecting non-boolean strings such as `"TRUE"`, `"yes"`, or `"1"`.
- **`IGNORED_NAMESPACES`:**
  - Unset or `""` -> built-in default (`default,kube-system,kube-node-lease,kube-public`).
  - Non-empty value containing only commas/whitespace (zero non-empty entries, e.g. `", ,"`) -> fail-fast startup error instead of silently falling back to defaults.
  - Validate in `runController()` / `Init()` startup config check (replacing silent package-level `init` fallback) and update `ignoredNamespaces` from the validated list.
- Validate `getObservabilityConfig()`, `getHooksConfig()`, and runtime timing/ignore config in `Init()` / `runController()` before building the Kubernetes client or binding HTTP servers, and log `Default removal TTL`, `Deletion retry delay`, `Watch retry delay`, `Resync interval`, and `Ignoring namespaces` on startup.
- Update `deploy/helm/values.yaml` under `deployments.controller.containers.kelm.env` to add `DEFAULT_REMOVAL_TTL: "24h"`, set `HOOKS_ACTIVE_DEADLINE: "1800s"`, and set `DELETION_RETRY_DELAY: "1h"`.

### Decision 4: Watch Reconciliation for Standalone Namespaces and Live Transitions

- Split `collectEnvs` (`internal/app/envs.go`) into:
  - `collectEnvsFromNamespaces(namespaces []core.Namespace) (envCollectionResult, error)` — shared grouping, hook, target, and TTL builder.
  - `collectEnvs(client, labelsSet)` — lists by label selector and delegates to `collectEnvsFromNamespaces`.
  - `collectStandaloneEnv(client, namespaceName)` — calls `Namespaces().Get(namespaceName)`; returns an empty result on `NotFound`, otherwise delegates `[]core.Namespace{*ns}` to `collectEnvsFromNamespaces`. If the namespace now carries an `env.name` or is no longer managed, `res.Envs[standaloneEnvName]` will naturally be absent, allowing cleanup.
- Extract `reconcileEnv(client, countdowns, envName, m)` in `internal/app/kelm.go`:
  - Cancels existing countdowns for `envName`.
  - Calls `collectStandaloneEnv` when `isStandaloneEnvName(envName)` is true, or `collectEnvs` with `kelm.riftonix.io/managed=true,kelm.riftonix.io/env.name=<envName>` otherwise.
  - Upserts active env + starts countdown, sets blocked env, or deletes env from metrics snapshot.
- Track active/blocked `namespace -> envName` membership in a mutex-protected map (`trackedNamespaceEnvs`) in `internal/app/kelm.go`:
  - Replaced atomically on startup and on every periodic resync (`replaceTrackedNamespaceEnvs`).
  - Updated on every watch event and cleared when `makeDeleteCallbackWithMetrics` finishes removing an environment.
  - When a watch event changes a namespace's `envName` (`standalone <-> grouped` or `groupA -> groupB`), `handleNamespaceEventWithMetrics` reconciles **both** `prevEnvName` and the new `envName` immediately so no stale timer or duplicate Grafana row persists until resync.
  - When a `watch.Deleted` event arrives for a namespace whose `handleNamespace` now fails (e.g. `kelm.riftonix.io/managed` label was removed), reconciling `prevEnvName` immediately cancels its countdown and removes it from metrics.
  - Preserve existing behavior for invalid `Added`/`Modified` events: invalid annotations report `invalid_annotations` without cancelling an already-running countdown.

### Decision 5: README `Quick Start` and Documentation Updates

- Replace `## Getting Started` in `README.md` with `## Quick Start` presenting five sequential commands:
  1. `helm install kelm oci://ghcr.io/riftonix/charts/kelm -n kelm --create-namespace --wait`
  2. `kubectl create namespace kelm-demo`
  3. `kubectl label namespace kelm-demo kelm.riftonix.io/managed=true`
  4. `kubectl annotate namespace kelm-demo kelm.riftonix.io/ttl.removal=15s`
  5. `kubectl wait --for=delete namespace/kelm-demo --timeout=5m`
- End the `Quick Start` section with a link to `docs/tutorials/getting-started.md` for the full walkthrough (grouping, extending TTL via `updateTimestamp`, and inspecting controller logs).
- Update `docs/` pages to reflect the simplified contract (`managed: "true"` as the only required key), `<namespace>:standalone`, `DEFAULT_REMOVAL_TTL`, and empty-value rejection.

## Risks / Trade-offs

- **Standalone `env` label suffix (`:standalone`):** Slightly longer than bare `ns.Name`, but eliminates any chance of collision with explicit `env.name` labels and makes standalone namespaces immediately recognizable in logs and Grafana.
- **In-memory `trackedNamespaceEnvs` map:** Mirrors existing package-level state (`deletingNamespaces`, `activeRemovals`) in `kelm.go`; must be reset cleanly in `runController` and `resyncCountdownsWithMetrics` (and cleared appropriately in unit tests) to prevent cross-test bleed.
