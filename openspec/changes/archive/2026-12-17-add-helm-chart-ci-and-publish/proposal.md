# Add Helm Chart CI Verification, OCI Publication, and Version Alignment

## Why

### Current Solution

`kelm` ships a standalone Helm chart at `deploy/helm`, but `.github/workflows/ci.yaml` only verifies the Go application (`scenarios/go-ci` `verify-app`) and `.github/workflows/publish.yaml` only publishes the Go container image (`ghcr.io/riftonix/kelm:<version>`) and GitHub Release binaries (`scenarios/go-ci` `publish`). In addition, `deploy/helm/values.yaml` hardcodes `image.tag` separately from `deploy/helm/Chart.yaml` (`appVersion`), creating an extra version pin that drifts after releases and triggers post-release Renovate PRs, and nothing checks that `internal/version/version.go` and `deploy/helm/Chart.yaml` stay in sync.

### Business Problems

- Broken Helm templates, lint errors, or invalid values in `deploy/helm` can merge to `master` undetected.
- Operators cannot install `kelm` from a versioned OCI Helm chart (`oci://ghcr.io/riftonix/charts/kelm`) published alongside each operator release.
- Keeping `internal/version/version.go`, `deploy/helm/Chart.yaml` (`version`, `appVersion`), and `deploy/helm/values.yaml` (`image.tag`) manually synchronized across every release is error-prone.

## What Changes

### Goals

- Verify `deploy/helm` on every pull request in `.github/workflows/ci.yaml` via one `dagger call` to `scenarios/helm-ci@scenarios/helm-ci/v1.5.0` (`verify-chart`), gating `ci-passed` on both Go and Helm verification.
- Publish `deploy/helm` to `oci://ghcr.io/riftonix/charts/kelm` (`--oci-url=ghcr.io/riftonix/charts`) alongside each Go application release in `.github/workflows/publish.yaml` via one `dagger call` to `scenarios/helm-ci@scenarios/helm-ci/v1.5.0` (`publish-chart --skip-git-tag`), ordered after Go publication (`needs: publish`).
- Eliminate `image.tag` duplication in `deploy/helm/values.yaml` by defaulting to `.Chart.AppVersion` in `deploy/helm/templates/deployment.yaml`.
- Enforce that `internal/version/version.go` (`version.Current`) matches `deploy/helm/Chart.yaml` (`version` and `appVersion`) via a Go test executed during `verify-app`.

### Scope

- **`.github/workflows/ci.yaml`:**
  - Pin `HELM_CI_SCENARIO: github.com/riftonix/daggerverse/scenarios/helm-ci@scenarios/helm-ci/v1.5.0` with a `# renovate:` annotation matching `renovate.json`.
  - Add a `verify-helm` job running one `dagger -m "$HELM_CI_SCENARIO" call --source=deploy/helm verify-chart`.
  - Update `ci-passed` `needs` and result check to require both `verify` and `verify-helm` to succeed.
- **`.github/workflows/publish.yaml`:**
  - Keep `on.push.paths: [internal/version/version.go]` so the Helm chart always releases together with the Go application under the same version and Git tag `v<version>`.
  - Pin `HELM_CI_SCENARIO` with a `# renovate:` annotation.
  - Add a `publish-helm` job with `needs: publish` running one `dagger -m "$HELM_CI_SCENARIO" call --source=. publish-chart --chart-source=deploy/helm --oci-url=ghcr.io/riftonix/charts --skip-git-tag --registry-address=ghcr.io --registry-login="$GITHUB_ACTOR" --registry-password=env://GITHUB_TOKEN`.
- **`deploy/helm/`:**
  - Set `image.tag: ""` in `deploy/helm/values.yaml`.
  - Update `deploy/helm/templates/deployment.yaml` to render `{{ .Values.image.tag | default .Chart.AppVersion }}`.
- **Version consistency test:**
  - Add a Go unit test checking that `internal/version/version.go` (`version.Current`) equals both `version` and `appVersion` in `deploy/helm/Chart.yaml`.
- **Documentation:**
  - Update `docs/reference/helm-values.md`, `docs/how-to/deploy-with-helm.md`, and `README.md` to document `image.tag` defaulting to `Chart.appVersion` and OCI installation from `oci://ghcr.io/riftonix/charts/kelm`.

### Non-Goals

- Supporting independent Helm-only releases decoupled from `internal/version/version.go` (chart and Go versions are intentionally coupled 1:1).
- Publishing charts under `ghcr.io/riftonix/helm-shared/...` (avoids GHCR cross-repository `GITHUB_TOKEN` restrictions and misleading package naming).
- Writing Helm unittest suites in this change (`verify-chart` automatically picks up `deploy/helm/tests/**/*_test.ya?ml` once added later).

## Capabilities

### New Capabilities

- `helm-chart-ci-and-release`: Automated PR verification of `deploy/helm`, coupled OCI chart publication to `oci://ghcr.io/riftonix/charts/kelm` on Go releases, `.Chart.AppVersion` image tag fallback, and automated version parity checks.

### Modified Capabilities

None.

## Impact

### Users and Business Processes

- Cluster operators can install and upgrade Kelm directly from `oci://ghcr.io/riftonix/charts/kelm --version <version>` without cloning the repository, while local `helm install kelm ./deploy/helm` continues to work with the matching `Chart.appVersion` image tag.
- Release commits only need to update `internal/version/version.go` and `deploy/helm/Chart.yaml` (`version` and `appVersion`), verified automatically on every PR.

### Systems and Components

- `.github/workflows/ci.yaml`, `.github/workflows/publish.yaml`.
- `deploy/helm/values.yaml`, `deploy/helm/templates/deployment.yaml`.
- Version parity Go test (for example `internal/version/version_test.go`).
- `README.md`, `docs/how-to/deploy-with-helm.md`, `docs/reference/helm-values.md`.
- Depends on `riftonix/daggerverse#171` releasing `scenarios/helm-ci/v1.5.0`.
