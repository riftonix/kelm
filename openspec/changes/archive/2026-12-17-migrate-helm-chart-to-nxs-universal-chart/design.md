# Design: Migrate Helm Chart to Repackaged `nxs-universal-chart` 3.2.5 and Add Multi-Cluster Dashboard Filtering

## Context

`kelm` currently ships a custom chart in `deploy/helm/` and verifies/publishes it via `github.com/riftonix/daggerverse/scenarios/helm-ci@scenarios/helm-ci/v1.5.0`. Maintaining bespoke templates duplicates workload, RBAC, and monitoring CRD support already provided by `registry.nixys.io/nuc/nxs-universal-chart:3.2.5` (which includes `nuc-common`, map-based container `env`, `nuc-victoria-metrics`, `nuc-kube-prometheus-stack`, and `extraDeploy`).

Inspecting and testing the actual `registry.nixys.io/nuc/nxs-universal-chart:3.2.5` package (`sha256:8086ffc052d4a9e816fcd4a999c2266f42332625f584eafe8f25be92f8027c5f`) confirmed the exact schema and template behaviors that drive the design decisions below.

## Goals / Non-Goals

### Goals

- Keep `deploy/helm/` free of custom Go templates (`Chart.yaml`, `values.yaml`, `dashboards/kelm.json` only) and repackage it onto `registry.nixys.io/nuc/nxs-universal-chart:3.2.5` in `scenarios/helm-ci/v1.6.0`.
- Pass all `nxs-universal-chart:3.2.5` `values.schema.json` checks and `helm lint --strict` / `helm template` checks on every PR.
- Keep `defaultImageTag` defaulting to `.Chart.AppVersion` without CI patching `values.yaml`.
- Support both `VMServiceScrape` and `ServiceMonitor` (both disabled by default, both with `honorLabels: true`), optional Grafana dashboard `ConfigMap` from `dashboards/kelm.json` (preserving `{{...}}` Grafana legend expressions), and optional hooks RBAC.
- Add backward-compatible multi-cluster `cluster` filtering to `deploy/helm/dashboards/kelm.json`.
- Align `internal/version/version.go` and `deploy/helm/Chart.yaml` at `0.3.0`.

### Non-Goals

- Changing the base `helm` module in `riftonix/daggerverse` (repackaging precedes linting/templating inside `scenarios/helm-ci`).
- Encoding repackaging metadata in `Chart.yaml` annotations.
- Supporting Helm-time `fail` checks for `hooks.serviceAccountName` (runtime validation in Go remains authoritative).
- Pruning unused `nuc-*` subcharts from `nxs-universal-chart` during repackaging (keeps `helm-ci` base-chart-agnostic).

## Decisions

### Decision 1: Explicit `--base-chart-oci-url` Repackaging and `--target-oci-url` in `scenarios/helm-ci/v1.6.0`

- **Contract for `riftonix/daggerverse` (`scenarios/helm-ci/v1.6.0`):**
  - `verify-chart` adds optional `--base-chart-oci-url` (string, default `""`).
  - `publish-chart` adds optional `--base-chart-oci-url` (string, default `""`) and renames `--oci-url` to `--target-oci-url`. Both flags normalize an optional `oci://` prefix (`TrimPrefix("oci://")`).
  - When `--base-chart-oci-url` is empty, existing behavior is unchanged.
  - When `--base-chart-oci-url` is set (e.g. `registry.nixys.io/nuc/nxs-universal-chart:3.2.5`):
    1. Parse OCI reference and explicit tag (`<ref>:<version>`). Reject missing tag/version.
    2. Run `helm pull oci://<ref> --version <version> --untar` into a clean working directory (`baseDir`).
    3. Merge `Chart.yaml`: start from `baseDir/Chart.yaml` (preserving `dependencies` and their `condition` toggles for bundled subcharts under `charts/`), and replace chart identity/metadata fields from `overlayDir/Chart.yaml` (`apiVersion`, `name`, `description`, `type`, `version`, `appVersion`, `home`, `icon`, `sources`, `keywords`, `maintainers`, `annotations`), dropping any of those fields absent from the overlay so the published chart does not inherit base-chart metadata (and missing required fields fail verification).
    4. Deep-merge `values.yaml`: `baseDir/values.yaml` merged with `overlayDir/values.yaml` (overlay wins on conflicts; nested maps merge recursively).
    5. Copy any remaining files/directories from `overlayDir` (such as `dashboards/kelm.json`) over `baseDir`.
    6. Execute the standard `verify-chart` (`helm lint`, `helm template`, optional `helm-unittest`) or `publish-chart` (`helm package`, `helm push` to `oci://<target-oci-url>`) pipeline on the merged directory.
- **Workflow pins & Renovate:**
  - `.github/workflows/ci.yaml` and `.github/workflows/publish.yaml` define:
    ```yaml
    # renovate: datasource=github-tags depName=riftonix/daggerverse versioning=semver extractVersion=^scenarios/helm-ci/v(?<version>.*)$
    HELM_CI_SCENARIO: github.com/riftonix/daggerverse/scenarios/helm-ci@scenarios/helm-ci/v1.6.0
    # renovate: datasource=docker depName=registry.nixys.io/nuc/nxs-universal-chart versioning=semver
    BASE_CHART_VERSION: 3.2.5
    BASE_CHART_URL: registry.nixys.io/nuc/nxs-universal-chart
    ```
  - This matches the existing regex manager in `renovate.json` with zero Renovate config changes.

### Decision 2: `deploy/helm/values.yaml` Mapping Verified Against `nxs-universal-chart:3.2.5`

Verified directly against `nxs-universal-chart:3.2.5` templates (`templates/_compat.tpl`, `templates/rbac/serviceaccount.yml`, `templates/misc/configmap.yml`, `templates/misc/extra.yml`) and `values.schema.json`:

1. **Image tag fallback via container `imageTag` templating:**
   - In `nxs-universal-chart:3.2.5`, `defaultImageTag` is not passed through `tpl`, whereas container-level `imageTag` IS rendered through `helpers.tplvalues.render` (`templates/_compat.tpl` `helpers.workloads.containerImage`).
   - Setting `defaultImage: ghcr.io/riftonix/kelm`, `defaultImageTag: ""`, and `deployments.controller.containers.kelm.imageTag: '{{ .Values.defaultImageTag | default .Chart.AppVersion }}'` passes `values.schema.json`, resolves to `ghcr.io/riftonix/kelm:<Chart.appVersion>` by default, and supports overrides via either `--set defaultImageTag=...` or `--set deployments.controller.containers.kelm.imageTag=...`.

2. **Workload (`deployments.controller`) and `env` map:**
   - `nameOverride: kelm` stabilizes `app.kubernetes.io/name: kelm` across release names.
   - `deployments.controller` uses `replicas: 1`, `strategy.type: Recreate`, `serviceAccountName: controller`, `containers` as a map (`containers.kelm`), ports `health` (`8081`) and `metrics` (`9090`), `livenessProbe` (`/healthz`), `readinessProbe` (`/readyz`), and `env` as a map (introduced in `nxs-universal-chart` `3.2.5`) containing all controller defaults (`IGNORED_NAMESPACES`, `HOOKS_*`, `RETRY_DELAY`, `WATCH_RETRY_DELAY`, `RESYNC_INTERVAL`, `HEALTH_ADDR`, `METRICS_*`).

3. **ServiceAccount and namespace-controller RBAC (`serviceAccount.controller`):**
   - `serviceAccount.controller.clusterRole.name: "system:controller:namespace-controller"` (without `rules`) natively renders a `ServiceAccount` (`<fullname>-controller`) and a `ClusterRoleBinding` (`<fullname>-system:controller:namespace-controller`) bound to the built-in `system:controller:namespace-controller` `ClusterRole`.
   - `deployments.controller.serviceAccountName: controller` automatically resolves to the generated `<fullname>-controller` ServiceAccount.

4. **Metrics Service and dual optional scraping (`services.metrics`, `nuc-victoria-metrics`, `nuc-kube-prometheus-stack`):**
   - `services.metrics` renders a `ClusterIP` Service on port `9090` (`metrics`) with `labels: { app.kubernetes.io/component: metrics }`.
   - Neither `nuc-victoria-metrics` nor `nuc-kube-prometheus-stack` runs `tpl` on `item.spec`, so both use static selector labels `app.kubernetes.io/name: kelm` + `app.kubernetes.io/component: metrics` (matching `services.metrics` within the release namespace, omitting `namespaceSelector`).
   - Both subcharts remain `enabled: false` by default and are preconfigured with `port: metrics`, `path: /metrics`, `interval: 30s`, and `honorLabels: true` (required for `kelm_environment_namespace_info` joins):
     - `nuc-victoria-metrics.vmServiceScrapes.kelm` -> `operator.victoriametrics.com/v1beta1` `VMServiceScrape`
     - `nuc-kube-prometheus-stack.serviceMonitors.kelm` (with `placeholder: null`) -> `monitoring.coreos.com/v1` `ServiceMonitor`

5. **Grafana dashboard `ConfigMap` and hooks RBAC via `extraDeploy`:**
   - `nxs-universal-chart`'s `configMaps` template runs `helpers.tplvalues.render` twice (once on the whole `data` map and again per string value) and attaches `helm.sh/hook` annotations by default. Running `tpl` twice would fail on the `{{...}}` Grafana legend expressions inside `dashboards/kelm.json`.
   - `extraDeploy` invokes `helpers.tplvalues.render` exactly once and does not attach Helm hook annotations. Placing `grafanaDashboard` and `hooksRbac` templates in `extraDeploy` and toggling them with `generic.grafanaDashboard.enabled: false` and `generic.hooksRbac.enabled: false` (allowed by `generic`'s `additionalProperties: true` in `values.schema.json`) preserves single-flag ergonomics, reads `dashboards/kelm.json` via `.Files.Get "dashboards/kelm.json"` without breaking `{{...}}`, and binds `hooksRbac` in `generic.hooksRbac.namespace` (default `kelm`) to the active controller ServiceAccount without Helm `fail` checks.

### Decision 3: Single- and Multi-Cluster Compatible `cluster` Filtering in `deploy/helm/dashboards/kelm.json`

- Add a `cluster` query variable immediately after `datasource`:
  - `name`: `cluster`, `label`: `Cluster`, `query`: `label_values(kelm_build_info, cluster)`, `includeAll: true`, `allValue: ".*"`, `multi: false`, `current`: `All` (`$__all`), `refresh: 2`, `sort: 1`.
- Scope dependent variables (`namespace`, `env`) and all panel metric selectors with `cluster=~"$cluster"`.
- Scope PromQL joins with `on(cluster, namespace) group_left(env)` (resource queries via `kelm_environment_namespace_info`) and `on(cluster, job, instance)` (controller runtime queries).
- Backward compatibility: in PromQL/MetricsQL, `{cluster=~".*"}` matches series without a `cluster` label (`""`), and `on(cluster, ...)` joins missing labels as `""` on both sides.

### Decision 4: Release Version `0.3.0`

- Bump `internal/version/version.go` (`Current = "0.3.0"`) and `deploy/helm/Chart.yaml` (`version: 0.3.0`, `appVersion: 0.3.0`) to signal the breaking `values.yaml` migration while preserving `TestHelmChartVersionsMatchCurrent`.

## Risks / Trade-offs

- **Breaking `values.yaml` interface (`0.2.x` -> `0.3.0`):** Mitigated by semantic minor bump in `0.x` (`0.3.0`) and updated Helm docs (`docs/reference/helm-values.md`, `docs/how-to/deploy-with-helm.md`).
- **Local `helm template ./deploy/helm` requires repackaging:** Because `deploy/helm/` no longer contains `templates/`, local rendering runs through `dagger -m "$HELM_CI_SCENARIO" call --source=deploy/helm verify-chart --base-chart-oci-url=...` (documented in `docs/how-to/deploy-with-helm.md`).
- **Base chart upgrades (`nxs-universal-chart`):** Renovate PRs bumping `BASE_CHART_VERSION` automatically trigger `verify-helm` on PR, catching schema or template regressions before merge.
- **External dependency ordering:** Implementation in `kelm` depends on releasing `riftonix/daggerverse` `scenarios/helm-ci/v1.6.0` first.
