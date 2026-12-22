# Rename updateTimestamp Annotation to ttl.refreshed-at

## Why

`kelm.riftonix.io/updateTimestamp` is the only metadata key in Kelm that uses `camelCase` and sits outside a dotted functional namespace, whereas all other annotations use dot-grouped `kebab-case` (`kelm.riftonix.io/ttl.removal`, `kelm.riftonix.io/hooks.pre`, `kelm.riftonix.io/hooks.post`). Renaming it to `kelm.riftonix.io/ttl.refreshed-at` aligns every annotation with dot-grouped `kebab-case`, groups TTL lifecycle metadata under `kelm.riftonix.io/ttl.*`, and clearly communicates that the timestamp refreshes the TTL countdown, while preserving full backward compatibility for existing namespaces still using `kelm.riftonix.io/updateTimestamp`.

## What Changes

- Introduce `kelm.riftonix.io/ttl.refreshed-at` as the canonical optional RFC 3339 timestamp annotation for refreshing an environment's TTL countdown.
- Keep `kelm.riftonix.io/updateTimestamp` supported as a deprecated alias for backward compatibility:
  - When `kelm.riftonix.io/ttl.refreshed-at` is present, Kelm parses and uses it with precedence over `kelm.riftonix.io/updateTimestamp`. If `kelm.riftonix.io/ttl.refreshed-at` is empty (`""`) or non-RFC-3339, Kelm rejects the namespace as `invalid_annotations` without falling back to `kelm.riftonix.io/updateTimestamp`.
  - When both annotations are present and `kelm.riftonix.io/ttl.refreshed-at` is valid, Kelm uses `kelm.riftonix.io/ttl.refreshed-at` and logs a deprecation warning noting that `kelm.riftonix.io/updateTimestamp` is deprecated and ignored.
  - When only `kelm.riftonix.io/updateTimestamp` is present, Kelm validates and applies it identically to `kelm.riftonix.io/ttl.refreshed-at` (rejecting empty or non-RFC-3339 values as `invalid_annotations`) and logs a deprecation warning directing operators to migrate to `kelm.riftonix.io/ttl.refreshed-at`.
  - When neither annotation is present, Kelm continues to base removal expiry on `CreationTimestamp` (or the latest group creation/refresh timestamp across grouped namespaces).
  - Multi-namespace groups containing a mix of `kelm.riftonix.io/ttl.refreshed-at` and deprecated `kelm.riftonix.io/updateTimestamp` calculate expiry from the latest timestamp across all members.
- Update the test Helm template (`test/helm/templates/namespaces.yaml`) and unit tests (`internal/app/envs_test.go`) to use `kelm.riftonix.io/ttl.refreshed-at` as the primary annotation while testing deprecated `kelm.riftonix.io/updateTimestamp` compatibility.
- Update user-facing documentation (`README.md` and `docs/**`):
  - Use `kelm.riftonix.io/ttl.refreshed-at` everywhere and omit `kelm.riftonix.io/updateTimestamp` from user-facing documentation completely.
  - Replace `helm install` examples with `helm upgrade --install` across `README.md`, `docs/tutorials/getting-started.md`, and `docs/how-to/deploy-with-helm.md`.
  - Update `docs/tutorials/getting-started.md` to compute `kelm.riftonix.io/ttl.refreshed-at` dynamically using the current UTC time (keeping a fixed RFC 3339 timestamp only as an inline comment example).

## Capabilities

### New Capabilities

<!-- None -->

### Modified Capabilities

- `managed-namespace-contract`: Adopt `kelm.riftonix.io/ttl.refreshed-at` as the primary optional TTL refresh timestamp annotation, keep `kelm.riftonix.io/updateTimestamp` as a deprecated backward-compatible alias with lower precedence and deprecation warnings, and preserve strict empty/malformed value rejection.
- `environment-removal-hooks`: Update the removal expiry calculation requirement to reference `kelm.riftonix.io/ttl.refreshed-at` (and its deprecated alias `kelm.riftonix.io/updateTimestamp`).

## Impact

- **Controller code:** `internal/app/envs.go` (`handleNamespace` annotation constants, resolution logic, and deprecation warning). Internal Go struct fields (`UpdateTimestamp`) and structured log field `UpdateTimestamp` remain unchanged to avoid unnecessary log-schema churn.
- **Tests and fixtures:** `internal/app/envs_test.go`, `test/helm/templates/namespaces.yaml`.
- **Documentation:** `README.md`, `docs/reference/labels-and-annotations.md`, `docs/how-to/configure-managed-namespaces.md`, `docs/how-to/deploy-with-helm.md`, `docs/tutorials/getting-started.md`, `docs/explanation/ttl-and-env-grouping.md`.
- **Backward compatibility:** Non-breaking change; existing namespaces declaring `kelm.riftonix.io/updateTimestamp` continue to work without modification while emitting deprecation warnings.
