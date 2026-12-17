# helm-chart-ci-and-release Specification

## Purpose

Automated pull request verification of `deploy/helm`, coupled OCI chart publication to `oci://ghcr.io/riftonix/charts/kelm` on Go releases, `.Chart.AppVersion` image tag fallback, and automated Go/Helm version synchronization checks.

## Requirements

### Requirement: Pull requests verify the Helm chart through Helm CI
The `.github/workflows/ci.yaml` workflow SHALL verify `deploy/helm` on every pull request targeting `master` using a dedicated `verify-helm` job with one `dagger call` to `scenarios/helm-ci@scenarios/helm-ci/v1.5.0` (`verify-chart`), and the `ci-passed` aggregation job SHALL require both `verify` and `verify-helm` to succeed.

#### Scenario: Valid Helm chart passes PR verification
- **WHEN** a pull request is opened or updated against `master` with a valid `deploy/helm` chart
- **THEN** `verify-helm` SHALL run `dagger -m "$HELM_CI_SCENARIO" call --source=deploy/helm verify-chart`
- **AND** `ci-passed` SHALL succeed only when both `verify` and `verify-helm` succeed

#### Scenario: Invalid Helm chart fails PR verification
- **WHEN** a pull request introduces a lint or template error in `deploy/helm`
- **THEN** `verify-helm` SHALL fail
- **AND** `ci-passed` SHALL fail

### Requirement: Releases publish the Helm chart to GHCR OCI after Go publication
The `.github/workflows/publish.yaml` workflow SHALL publish `deploy/helm` to `oci://ghcr.io/riftonix/charts/kelm` (`--oci-url=ghcr.io/riftonix/charts`) on pushes to `master` affecting `internal/version/version.go` using a `publish-helm` job ordered after `publish` (`needs: publish`) with one `dagger call` to `scenarios/helm-ci@scenarios/helm-ci/v1.5.0` (`publish-chart --skip-git-tag`).

#### Scenario: Coupled Go and Helm release succeeds
- **GIVEN** a commit pushed to `master` updates `internal/version/version.go` and `deploy/helm/Chart.yaml` to a new version
- **WHEN** `.github/workflows/publish.yaml` runs
- **THEN** `publish` SHALL publish the container image, Git tag `v<version>`, and GitHub Release first
- **AND** `publish-helm` SHALL run only after `publish` succeeds and push the chart to `oci://ghcr.io/riftonix/charts/kelm:<version>` without creating a duplicate Git tag

#### Scenario: Failed Go release blocks Helm chart publication
- **WHEN** `publish` fails in `.github/workflows/publish.yaml`
- **THEN** `publish-helm` SHALL NOT run
- **AND** no chart referencing a missing container image SHALL be pushed

#### Scenario: Renovate tracks the Helm CI scenario pin
- **WHEN** `HELM_CI_SCENARIO` is configured in `.github/workflows/ci.yaml` and `.github/workflows/publish.yaml`
- **THEN** it SHALL include a `# renovate:` annotation compatible with `renovate.json`

### Requirement: Helm chart defaults image tag to Chart.appVersion
The `deploy/helm` chart SHALL set `image.tag` to `""` in `deploy/helm/values.yaml` and render `{{ .Values.image.tag | default .Chart.AppVersion }}` in `deploy/helm/templates/deployment.yaml`.

#### Scenario: Default render uses Chart.appVersion
- **WHEN** `deploy/helm` is rendered with default values
- **THEN** the controller container image SHALL resolve to `ghcr.io/riftonix/kelm:<Chart.appVersion>`

#### Scenario: Explicit image.tag overrides Chart.appVersion
- **WHEN** `deploy/helm` is rendered with `--set image.tag=custom-tag`
- **THEN** the controller container image SHALL resolve to `ghcr.io/riftonix/kelm:custom-tag`

### Requirement: Go and Helm chart versions stay synchronized
A Go unit test executed by `go test ./...` SHALL verify that `internal/version/version.go` (`version.Current`) equals both `version` and `appVersion` in `deploy/helm/Chart.yaml`.

#### Scenario: Matching versions pass test
- **GIVEN** `version.Current`, `Chart.yaml` `version`, and `Chart.yaml` `appVersion` all have the same SemVer value
- **WHEN** `go test ./...` runs
- **THEN** the version synchronization test SHALL pass

#### Scenario: Drifted Chart.yaml version fails test
- **GIVEN** `Chart.yaml` `version` or `appVersion` differs from `version.Current`
- **WHEN** `go test ./...` runs
- **THEN** the version synchronization test SHALL fail with a diagnostic naming the mismatched values
