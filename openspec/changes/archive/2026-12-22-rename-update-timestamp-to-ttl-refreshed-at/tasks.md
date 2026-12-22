# Tasks

## 1. Support `kelm.riftonix.io/ttl.refreshed-at` with Deprecated `updateTimestamp` Fallback

- [x] 1.1 Define annotation key constants (`kelm.riftonix.io/ttl.refreshed-at` and deprecated `kelm.riftonix.io/updateTimestamp`) and update `handleNamespace` in `internal/app/envs.go` so `ttl.refreshed-at` takes precedence over `updateTimestamp`, rejects empty or non-RFC-3339 values without falling back, logs a deprecation warning when `updateTimestamp` is used or ignored alongside `ttl.refreshed-at`, and preserves zero `UpdateTimestamp` when both are absent; verify with `go test ./internal/app -run TestHandleNamespace`.
- [x] 1.2 Update `internal/app/envs_test.go` to use `kelm.riftonix.io/ttl.refreshed-at` in base helpers (`newBaseNamespace`, `makeNamespace`) and add unit tests covering valid/empty/malformed `ttl.refreshed-at`, valid/empty/malformed deprecated `updateTimestamp`, `ttl.refreshed-at` precedence when both annotations are present (including rejection of empty/malformed `ttl.refreshed-at` alongside valid `updateTimestamp`), deprecation warning log output, and mixed multi-namespace groups (`ttl.refreshed-at` + `updateTimestamp`); verify all tests pass with `go test -race ./internal/app`.
- [x] 1.3 Update `test/helm/templates/namespaces.yaml` to set `kelm.riftonix.io/ttl.refreshed-at` instead of `kelm.riftonix.io/updateTimestamp` and verify rendering via `helm template test/helm`.

## 2. Update Documentation for `kelm.riftonix.io/ttl.refreshed-at` and Runnable Examples

- [x] 2.1 Update `docs/reference/labels-and-annotations.md`, `README.md`, `docs/how-to/configure-managed-namespaces.md`, and `docs/explanation/ttl-and-env-grouping.md` to use `kelm.riftonix.io/ttl.refreshed-at` everywhere without mentioning `kelm.riftonix.io/updateTimestamp`; verify with `rg "updateTimestamp" README.md docs/ test/` that zero matches remain.
- [x] 2.2 Replace `helm install` with `helm upgrade --install` in `README.md`, `docs/tutorials/getting-started.md`, and `docs/how-to/deploy-with-helm.md`, and verify with `rg "helm install" README.md docs/` that zero matches remain.
- [x] 2.3 Update `docs/tutorials/getting-started.md` to use `kelm.riftonix.io/ttl.refreshed-at` computed dynamically via `$(date -u +%Y-%m-%dT%H:%M:%SZ)` in the namespace creation example (keeping a fixed RFC 3339 timestamp only as an inline comment), and verify the rendered shell snippet produces valid YAML with a current UTC timestamp.

## 3. Verification

- [x] 3.1 Run `gofmt -l internal cmd`, `go vet ./...`, and `go test -race ./...` and verify zero formatting diffs, zero vet issues, and all tests passing.

## Workflow follow-up

- Archive the change with `openspec archive rename-update-timestamp-to-ttl-refreshed-at` after implementation and review are complete.
- Verify the merged specs with `openspec validate --strict`.
