# Reorganize Deploy Layout Design

## Glossary and References

### References

- [Kelm Helm deployment guide](../../../docs/how-to/deploy-with-helm.md)
- [Kelm Helm values reference](../../../docs/reference/helm-values.md)
- [Dagger CI workflow](../../../.github/workflows/ci.yaml) and [Publish workflow](../../../.github/workflows/publish.yaml)
- [Renovate configuration](../../../renovate.json)

## Context

See `proposal.md` for motivation. The repository currently keeps the Kelm Helm chart at `helm/`, a stale archive `kelm-0.1.2.tgz` in the root, and an unreferenced `Makefile` with `ko build` targets while CI and release publishing already run via Dagger (`github.com/riftonix/daggerverse/scenarios/go-ci`). `internal/version/version.go` and `helm/values.yaml` specify version `0.2.2`, whereas `helm/Chart.yaml` (`appVersion: 0.2.0`) and `docs/` still state `0.2.0` as the default tag.

## Goals / Non-Goals

### Goals

- Establish a Go-idiomatic `deploy/` directory containing `deploy/helm/` without breaking existing Helm releases or `values.yaml` contracts.
- Remove dead artifacts (`kelm-0.1.2.tgz` and `Makefile`).
- Align `deploy/helm/Chart.yaml` `appVersion` and documented default image tags with `0.2.2`.

### Non-Goals

- Replace the custom Helm chart with `nxs-universal-chart` or modify `values.yaml` keys, RBAC semantics, or Deployment selector labels.
- Touch `test/helm/`, Go source code, `.github/workflows/`, or `renovate.json`.

## Architecture and Component Boundaries

### Repository Layout

```text
kelm/
  cmd/kelm/
  deploy/
    helm/
      Chart.yaml          # Standalone chart, appVersion aligned to 0.2.2, no dependencies
      templates/
        _helpers.tpl
        clusterrolebinding.yaml
        deployment.yaml
        hooks-rbac.yaml
        serviceaccount.yaml
      values.yaml
  docs/
  internal/
  openspec/
  test/helm/              # Unchanged test namespace fixture chart
```

Removed paths:

- `helm/` (moved to `deploy/helm/`)
- `kelm-0.1.2.tgz`
- `Makefile`

## Component Changes

### Helm Chart Relocation, Standalone Templates, and Version Alignment

- Move `helm/` to `deploy/helm/` and drop the `common` library chart dependency (`Chart.yaml` `dependencies`, `Chart.lock`, `charts/common-2.4.0.tgz`, and `templates/resources.yaml`).
- Add self-contained `templates/_helpers.tpl`, `templates/serviceaccount.yaml`, and `templates/deployment.yaml`, and switch `clusterrolebinding.yaml` and `hooks-rbac.yaml` from `common.serviceAccountName` to `kelm.serviceAccountName`, keeping identical `values.yaml` keys and Deployment `selector.matchLabels` (`app.kubernetes.io/name`, `app.kubernetes.io/instance`).
- Update `deploy/helm/Chart.yaml` `version` and `appVersion` from `0.2.0` to `0.2.2` (matching `internal/version/version.go` and `deploy/helm/values.yaml`) and replace the placeholder chart description with a Kelm-specific summary.

### Repository Cleanup

- Delete `kelm-0.1.2.tgz` from the repository root.
- Delete `Makefile` (confirmed unreferenced in workflows, docs, and source files).

### Documentation Updates

- Replace `./helm` with `./deploy/helm` in `README.md`, `docs/tutorials/getting-started.md`, and `docs/how-to/deploy-with-helm.md`.
- Update default image tag mentions (`0.2.0` -> `0.2.2`) in `docs/how-to/deploy-with-helm.md` (default release summary and `Set the Image Version` example) and `docs/reference/helm-values.md` (`image.tag` default row).
- Keep historical `Migrate to 0.2.0` sections in `README.md` and `docs/how-to/deploy-with-helm.md` intact because `0.2.0` is the release that retired built-in Zarf cleanup.

## Decisions

### Decision: Move `helm/` intact to `deploy/helm/` and defer `nxs-universal-chart` migration

- **Chosen:** Keep the existing Helm chart and relocate it to `deploy/helm/`.
- **Rationale:** Achieves Go-idiomatic deployment layout and repository cleanup immediately with zero breaking changes to existing releases, `values.yaml` overrides, or Renovate discovery (`helmv3` and `helm-values` built-in managers automatically scan `deploy/helm/`). Migration to `nxs-universal-chart` remains cleanly separable into its own future change.
- **Alternative considered:** Migrating to values-only `nxs-universal-chart` in the same change. Deferred to keep this step low-risk and non-breaking.

### Decision: Remove `common` library chart dependency with self-contained templates

- **Chosen:** Replace `common.*` template calls with local `_helpers.tpl`, `serviceaccount.yaml`, and `deployment.yaml` and remove `dependencies`, `Chart.lock`, and `charts/`.
- **Rationale:** `.gitignore` excludes `*.tgz`, so `charts/common-2.4.0.tgz` was never committed and required `helm dependency build` against `oci://ghcr.io/riftonix/helm-shared/charts` on fresh clones. Inlining standard Helm helpers makes `./deploy/helm` work cleanly offline with `helm lint` and `helm template` while preserving in-place upgrade compatibility.

### Decision: Remove `Makefile` and `kelm-0.1.2.tgz`

- **Chosen:** Delete both files.
- **Rationale:** `Makefile` only wraps retired `ko build` commands superseded by Dagger in `.github/workflows/`. `kelm-0.1.2.tgz` is an outdated binary archive predating `0.2.x`.

## Risks / Trade-offs

- **Local scripts or bookmarks referencing `./helm`** -> Operators running commands from memory or external scripts targeting `./helm` will get a path-not-found error until updated to `./deploy/helm`. Mitigation: update all repository documentation and verify no `./helm` references remain in active docs.

## Migration Plan

### Rollout

Existing Kubernetes releases can upgrade in place by pointing Helm at the new local path:

```sh
helm upgrade --install kelm ./deploy/helm
```

No resource names, selectors, RBAC bindings, or values keys change.

### Rollback

Revert the git commit to restore `helm/`, `kelm-0.1.2.tgz`, and `Makefile`.

## Verification

- Render the relocated chart locally with default values (`helm template kelm ./deploy/helm`) and with hooks enabled (`helm template kelm ./deploy/helm --namespace kelm --set hooks.enabled=true --set hooks.serviceAccountName=zarf-cleanup`), verifying identical Kubernetes manifests and `image: ghcr.io/riftonix/kelm:0.2.2`.
- Verify `helm/`, `kelm-0.1.2.tgz`, and `Makefile` are absent, `test/helm/` is untouched, and no stale `./helm` references remain in `README.md` or `docs/`.
- Run `go test ./...` to confirm no regressions.
