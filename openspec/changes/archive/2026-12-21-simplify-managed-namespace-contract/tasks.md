## 1. Unified Fail-Fast Configuration (`DEFAULT_REMOVAL_TTL`, `DELETION_RETRY_DELAY`, `HOOKS_ACTIVE_DEADLINE`, and Startup Validation)

- [x] 1.1 Consolidate controller environment variable parsing in `internal/app/config.go` with unified fail-fast validation (empty/unset -> default; invalid -> error): add `DEFAULT_REMOVAL_TTL` (`24h`), rename `RETRY_DELAY` -> `DELETION_RETRY_DELAY` (`1h`), convert `DELETION_RETRY_DELAY`, `WATCH_RETRY_DELAY` (`10s`), `RESYNC_INTERVAL` (`5m`), `HOOKS_ENABLED` (strict `"true"`/`"false"`), and `IGNORED_NAMESPACES` (reject non-empty strings with no valid entries such as `", ,"`) to fail-fast validation, and wire all startup checks + startup logging in `internal/app/kelm.go`.
- [x] 1.2 Replace `HOOKS_ACTIVE_DEADLINE_SECONDS` with `HOOKS_ACTIVE_DEADLINE` (default `1800s`, fail-fast positive whole-second Go duration) in `internal/app/config.go` and `internal/app/hook_jobs.go`, and update/expand unit tests in `internal/app/config_test.go`, `internal/app/hook_jobs_test.go`, and `internal/app/kelm_test.go`.
- [x] 1.3 Update `deploy/helm/values.yaml` under `deployments.controller.containers.kelm.env` to add `DEFAULT_REMOVAL_TTL: "24h"`, replace `HOOKS_ACTIVE_DEADLINE_SECONDS: "1800"` with `HOOKS_ACTIVE_DEADLINE: "1800s"`, and rename `RETRY_DELAY: "1h"` to `DELETION_RETRY_DELAY: "1h"`.

## 2. Optional Namespace Metadata and Standalone Isolation

- [x] 2.1 Update `internal/app/envs.go` to:
  - assign `<namespace>:standalone` when `kelm.riftonix.io/env.name` is absent and reject explicitly present empty `env.name: ""`;
  - default missing `kelm.riftonix.io/ttl.removal` to `DEFAULT_REMOVAL_TTL` and reject explicitly present empty or invalid values;
  - allow missing `kelm.riftonix.io/updateTimestamp` (basing expiry on `CreationTimestamp` and omitting zero `UpdateTimestamp` from update logs) while rejecting explicitly present empty or invalid values;
  - update `invalidNamespaceSnapshot` fallback to `<namespace>:standalone`;
  - extract `collectEnvsFromNamespaces` and add `collectStandaloneEnv`.
- [x] 2.2 Update and add unit tests in `internal/app/envs_test.go` covering minimal managed namespaces (only `managed: "true"`), custom `DEFAULT_REMOVAL_TTL`, explicit empty-string rejection (`env.name`, `ttl.removal`, `updateTimestamp`), absent `updateTimestamp` expiry calculation, and standalone non-collision with an identically named `env.name` group.

## 3. Watch Reconciliation and Live Transitions

- [x] 3.1 Update `internal/app/kelm.go` with `reconcileEnv` (handling standalone via `collectStandaloneEnv` and grouped via `env.name` label selector) and `trackedNamespaceEnvs` membership tracking so standalone watch events (`Added`, `Modified`, `Deleted`), label removals, and live `standalone <-> grouped` transitions reconcile both previous and current environments immediately.
- [x] 3.2 Update and add unit tests in `internal/app/kelm_test.go` covering standalone watch lifecycle, live `standalone <-> grouped` transitions, invalid standalone namespace `kelm_blocked_environment_info` labels (`<namespace>:standalone`), and fail-fast startup on invalid `DEFAULT_REMOVAL_TTL`.

## 4. Documentation, README Quick Start, and Verification

- [x] 4.1 Replace `## Getting Started` in `README.md` with a 5-command `## Quick Start` (`helm install`, `kubectl create namespace`, `kubectl label ... kelm.riftonix.io/managed=true`, `kubectl annotate ... kelm.riftonix.io/ttl.removal=15s`, `kubectl wait --for=delete`) and add a link at the end to `docs/tutorials/getting-started.md`.
- [x] 4.2 Update `docs/tutorials/getting-started.md`, `docs/how-to/configure-managed-namespaces.md`, `docs/how-to/deploy-with-helm.md`, `docs/reference/labels-and-annotations.md`, `docs/reference/environment-variables.md`, `docs/reference/helm-values.md`, `docs/reference/metrics.md`, `docs/explanation/ttl-and-env-grouping.md`, `docs/explanation/architecture.md`, and `docs/explanation/removal-hooks.md` to reflect the simplified contract, `<namespace>:standalone`, `DEFAULT_REMOVAL_TTL`, `DELETION_RETRY_DELAY`, and `HOOKS_ACTIVE_DEADLINE`.
- [x] 4.3 Run `gofmt -l internal cmd`, `go vet ./...`, and `go test -race ./...`, verify all tests pass, and archive this OpenSpec change into `openspec/specs/`.
