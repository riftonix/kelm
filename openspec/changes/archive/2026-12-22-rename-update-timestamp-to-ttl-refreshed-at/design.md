# Design: Rename updateTimestamp Annotation to ttl.refreshed-at

## Context

See `proposal.md` for motivation. In the current codebase, `kelm.riftonix.io/updateTimestamp` is read in only one place: `handleNamespace` in `internal/app/envs.go`. Downstream grouping (`updateRawEnv`), expiry calculation (`collectEnvsFromNamespaces`), structured logging (`logFields["UpdateTimestamp"]`), and Prometheus metrics operate solely on the parsed `time.Time` field `UpdateTimestamp` and do not inspect the annotation key directly.

## Goals / Non-Goals

### Goals

- Support `kelm.riftonix.io/ttl.refreshed-at` as the canonical optional RFC 3339 refresh timestamp annotation.
- Maintain full backward compatibility for `kelm.riftonix.io/updateTimestamp` with clear precedence rules and deprecation warnings.
- Establish dot-grouped `kebab-case` (`<domain>.<kebab-name>`) as the consistent annotation style across Kelm documentation and test fixtures.

### Non-Goals

- Removing support for `kelm.riftonix.io/updateTimestamp` in this change (removal is deferred to a future breaking release).
- Renaming internal Go struct fields (`RawEnvPart.UpdateTimestamp`, `RawEnv.UpdateTimestamp`, `Env.UpdateTimestamp`) or the `UpdateTimestamp` structured log field, to avoid unnecessary code and log-consumer churn.
- Adding new Prometheus metrics or Grafana panels specifically for deprecated annotation usage.

## Decisions

### Decision 1: Annotation Precedence and Validation Rules

Extract annotation key constants in `internal/app/envs.go`:
- `ttlRefreshedAtAnnotation = "kelm.riftonix.io/ttl.refreshed-at"`
- `deprecatedUpdateTimestampAnnotation = "kelm.riftonix.io/updateTimestamp"`

Resolve the refresh timestamp in `handleNamespace` using comma-ok map lookups:
1. Check `val, hasRefreshedAt := ns.Annotations[ttlRefreshedAtAnnotation]`:
   - If `hasRefreshedAt`:
     - Reject empty (`""`) or unparseable RFC 3339 values as an error (`invalid_annotations`) without falling back to `updateTimestamp`.
     - If `deprecatedUpdateTimestampAnnotation` is also present, emit a `logrus.Warningf` stating that `kelm.riftonix.io/updateTimestamp` is deprecated and ignored because `kelm.riftonix.io/ttl.refreshed-at` is set.
     - Use the parsed `ttl.refreshed-at` timestamp.
2. Otherwise, check `val, hasLegacy := ns.Annotations[deprecatedUpdateTimestampAnnotation]`:
   - If `hasLegacy`:
     - Reject empty (`""`) or unparseable RFC 3339 values as an error (`invalid_annotations`).
     - Emit a `logrus.Warningf` noting that `kelm.riftonix.io/updateTimestamp` is deprecated and operators should migrate to `kelm.riftonix.io/ttl.refreshed-at`.
     - Use the parsed `updateTimestamp` value.
3. If neither key is present, leave `UpdateTimestamp` as zero `time.Time{}` (so `timer.GetMaxTime(CreationTimestamp, UpdateTimestamp)` falls back to `CreationTimestamp`).

**Alternatives considered:**
- *Taking `max(ttl.refreshed-at, updateTimestamp)` when both are present:* Rejected because an operator migrating to `ttl.refreshed-at` could not intentionally set an earlier timestamp without first removing `updateTimestamp`, and it forces validating a deprecated key even after the namespace has migrated.
- *Silently falling back to `updateTimestamp` when `ttl.refreshed-at` is empty or malformed:* Rejected because it violates Kelm's explicit empty/malformed rejection contract and would mask broken CI templates.

### Decision 2: Keep Internal `UpdateTimestamp` Fields and Log Key Unchanged

`RawEnvPart.UpdateTimestamp`, `RawEnv.UpdateTimestamp`, `Env.UpdateTimestamp`, and `logFields["UpdateTimestamp"]` remain unchanged. Because both annotations populate the same `RawEnvPart.UpdateTimestamp` field, mixed multi-namespace groups (some namespaces using `ttl.refreshed-at`, others still using `updateTimestamp`) automatically work with `updateRawEnv`'s `timer.GetMaxTime` aggregation without changes to grouping or scheduling logic.

### Decision 3: Deprecation Warning Placement

Emit deprecation warnings directly via `logrus.Warningf` inside `handleNamespace` (matching existing warning patterns in `internal/app/envs.go`). No per-namespace deduplication state is added.

### Decision 4: User-Facing Documentation Cleanliness and Runnable Examples

- **Omit `kelm.riftonix.io/updateTimestamp` from `README.md` and `docs/**`:** Backward compatibility for `updateTimestamp` lives in the controller and OpenSpec contract (with runtime deprecation warnings), while user-facing docs present only the canonical `kelm.riftonix.io/ttl.refreshed-at` key so new users never copy the deprecated name.
- **Use `helm upgrade --install` in all Helm install snippets:** Update `README.md`, `docs/tutorials/getting-started.md`, and `docs/how-to/deploy-with-helm.md` so install examples are idempotent on re-runs.
- **Dynamic timestamp in `docs/tutorials/getting-started.md`:** Generate the tutorial manifest with a shell heredoc substituting `$(date -u +%Y-%m-%dT%H:%M:%SZ)` for `kelm.riftonix.io/ttl.refreshed-at` so the 30-minute removal countdown actually starts at execution time, placing a fixed RFC 3339 example (such as `"2026-05-13T10:00:00Z"`) only in a YAML comment.

## Risks / Trade-offs

- **Repeated deprecation warnings on resync:** Because `handleNamespace` runs on watch events and periodic resyncs (default `5m`), namespaces still using `kelm.riftonix.io/updateTimestamp` will log a warning on each resync. → Acceptable and helpful for surfacing remaining legacy namespaces; avoids introducing extra stateful tracking maps for a temporary deprecation period.
- **Ignored malformed legacy annotation when `ttl.refreshed-at` is valid:** If a namespace sets a valid `ttl.refreshed-at` alongside a stale/malformed `updateTimestamp`, Kelm logs a warning and schedules the namespace using `ttl.refreshed-at`. → Intentional trade-off so migrating to the canonical key immediately unblocks the namespace even if legacy tooling left stale data behind.

## Migration Plan

1. Deploy the controller release supporting `kelm.riftonix.io/ttl.refreshed-at` alongside deprecated `kelm.riftonix.io/updateTimestamp`.
2. Migrate CI/CD pipelines, Helm templates, and `kubectl annotate` scripts from `kelm.riftonix.io/updateTimestamp` to `kelm.riftonix.io/ttl.refreshed-at`.
3. Monitor controller logs for deprecation warnings referencing `kelm.riftonix.io/updateTimestamp` until zero warnings appear.
4. Remove `kelm.riftonix.io/updateTimestamp` support in a future breaking release.
