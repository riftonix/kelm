# Reorganize Deploy Layout and Remove Obsolete Artifacts

## Why

### Current Solution

Kelm stores its Helm chart directly in a top-level `helm/` directory alongside a stale packaged archive (`kelm-0.1.2.tgz`) in the repository root and an obsolete `Makefile` wrapping legacy `ko build` commands. Meanwhile, `helm/Chart.yaml` and deployment documentation still report `0.2.0` as the default version while `internal/version/version.go` and `helm/values.yaml` are already on `0.2.2`.

### Business Problems

Placing Kubernetes deployment assets under a tool-specific top-level `helm/` folder diverges from Go repository layout conventions where deployment configurations live under `deploy/`. Retaining dead build tooling (`Makefile` superseded by Dagger CI/Publish workflows), stale `.tgz` chart archives, and mismatched version metadata adds noise and misleads contributors and operators.

## What Changes

### Scope

- Relocate the existing Helm chart directory from `helm/` to `deploy/helm/` and replace the private `common` library chart dependency (`oci://ghcr.io/riftonix/helm-shared/charts`) with self-contained templates (`_helpers.tpl`, `serviceaccount.yaml`, `deployment.yaml`), removing `dependencies`, `Chart.lock`, `charts/`, and `templates/resources.yaml` while preserving the `values.yaml` schema and Kubernetes resource/selector contract.
- Synchronize `deploy/helm/Chart.yaml` (`version: 0.2.2`, `appVersion: 0.2.2`, and chart description) and default image-tag references in `docs/how-to/deploy-with-helm.md` and `docs/reference/helm-values.md` with `internal/version/version.go` and `deploy/helm/values.yaml` (`0.2.2`), while preserving historical `Migrate to 0.2.0` sections.
- Remove the legacy packaged chart archive `kelm-0.1.2.tgz` from the repository root.
- Remove the obsolete `Makefile` containing unused `ko` build and release targets (superseded by `.github/workflows/ci.yaml` and `.github/workflows/publish.yaml` Dagger scenarios).
- Update deployment path references (`./helm` -> `./deploy/helm`) in `README.md`, `docs/tutorials/getting-started.md`, and `docs/how-to/deploy-with-helm.md`.

### Non-Goals

- Migrate to `nxs-universal-chart` or alter the Helm chart's `values.yaml` schema or Kubernetes RBAC/selector contract (deferred to a separate future change if needed).
- Change Go controller code, runtime behavior, or environment variable contracts.
- Modify or relocate `test/helm/` (the fixture chart for creating test managed namespaces).
- Modify `renovate.json` (Renovate's built-in `helmv3` and `helm-values` managers already discover `deploy/helm/Chart.yaml` and `deploy/helm/values.yaml` automatically).

## Capabilities

### New Capabilities

None (`skip_specs: true` - repository layout reorganization, dead-artifact cleanup, and metadata/documentation alignment with no runtime or values contract changes).

### Modified Capabilities

None.

## Impact

### Users and Business Processes

- Operators installing from a local checkout pass `./deploy/helm` instead of `./helm`. Existing Helm releases and `values.yaml` overrides remain fully compatible for in-place `helm upgrade`.
- Contributors have a clean Go-idiomatic `deploy/` root without obsolete `Makefile` (`ko`) targets or legacy `.tgz` archives.

### Systems and Components

- `helm/` moves to `deploy/helm/` as a self-contained chart with `Chart.yaml` `appVersion` aligned to `0.2.2` and no external `common` chart dependency.
- `kelm-0.1.2.tgz` and `Makefile` are deleted.
- `README.md` and `docs/` reflect `./deploy/helm` and default image tag `0.2.2`.

### Data and Integrations

- No runtime, Kubernetes API, or Renovate integration changes. Built-in Renovate `helmv3` and `helm-values` managers continue tracking `deploy/helm/Chart.yaml` and `deploy/helm/values.yaml`.
