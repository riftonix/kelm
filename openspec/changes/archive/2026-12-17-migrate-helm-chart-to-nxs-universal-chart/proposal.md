# Migrate Helm Chart to Repackaged `nxs-universal-chart` 3.2.5 and Add Multi-Cluster Dashboard Filtering

## Why

### Current Solution

`kelm` maintains a custom standalone Helm chart under `deploy/helm/templates/` (Deployment, Service, ServiceAccount, ClusterRoleBinding, hooks Role/RoleBinding, Prometheus `ServiceMonitor`, and Grafana dashboard `ConfigMap`). Every new Kubernetes or observability feature (such as VictoriaMetrics `VMServiceScrape`, pod security contexts, affinity/tolerations, PDBs, or GitOps annotations) requires writing and maintaining bespoke Go templates inside `kelm`. Meanwhile, `deploy/helm/dashboards/kelm.json` lacks a `cluster` selector for centralized multi-cluster monitoring backends.

### Business Problems

- Maintaining custom Helm templates in `kelm` duplicates mature workload, RBAC, and monitoring CRD templating already solved by `nxs-universal-chart` (`registry.nixys.io/nuc/nxs-universal-chart:3.2.5`).
- Clusters running VictoriaMetrics Operator (`VMServiceScrape`) cannot enable chart-managed scraping alongside Prometheus Operator (`ServiceMonitor`) without adding and maintaining more custom templates.
- Centralized multi-cluster Grafana instances mix series across clusters because `deploy/helm/dashboards/kelm.json` lacks a `cluster` template variable and cluster-scoped PromQL joins.

## What Changes

### Goals

- Replace all custom templates in `deploy/helm/templates/` with a thin overlay (`deploy/helm/Chart.yaml`, `deploy/helm/values.yaml`, and `deploy/helm/dashboards/kelm.json`) repackaged at CI/release time onto `registry.nixys.io/nuc/nxs-universal-chart:3.2.5`.
- Extend `riftonix/daggerverse` (`scenarios/helm-ci/v1.6.0`) so `verify-chart` and `publish-chart` accept `--base-chart-oci-url` (triggering overlay repackaging before lint/template/package/push) and rename `--oci-url` to `--target-oci-url` on `publish-chart`.
- Preconfigure both optional VictoriaMetrics (`nuc-victoria-metrics` `VMServiceScrape`, `honorLabels: true`) and Prometheus Operator (`nuc-kube-prometheus-stack` `ServiceMonitor`, `honorLabels: true`), disabled by default, plus optional `extraDeploy` resources for the Grafana dashboard `ConfigMap` (`dashboards/kelm.json`) and removal-hooks RBAC (without Helm `fail` guards).
- Preserve `.Chart.AppVersion` image-tag fallback directly in `deploy/helm/values.yaml` via `nxs-universal-chart` container `imageTag` templating (`{{ .Values.defaultImageTag | default .Chart.AppVersion }}`).
- Add a multi-cluster `cluster` template variable (`All` / `.*` by default, backward-compatible with single-cluster metrics) to `deploy/helm/dashboards/kelm.json`.
- Release breaking chart version `0.3.0` (`internal/version/version.go` and `deploy/helm/Chart.yaml`) and update documentation.

### Scope

- **External dependency (`riftonix/daggerverse` `scenarios/helm-ci/v1.6.0`):**
  - Add optional `--base-chart-oci-url` parameter to `verify-chart` and `publish-chart` (when provided, pull the base OCI chart, merge `Chart.yaml` metadata while preserving base `dependencies`, deep-merge `values.yaml`, copy additional overlay files such as `dashboards/kelm.json`, and run normal lint/template/package/push on the repackaged chart).
  - Rename `publish-chart`'s `--oci-url` parameter to `--target-oci-url` (accepting OCI URLs with or without `oci://`).
- **`deploy/helm/`:**
  - Remove `deploy/helm/templates/` completely.
  - Keep `deploy/helm/Chart.yaml` clean without custom repackage annotations; bump `version` and `appVersion` to `0.3.0`.
  - Rewrite `deploy/helm/values.yaml` for `nxs-universal-chart:3.2.5` (`deployments.controller` with map-based `env`, `services.metrics`, `serviceAccount.controller` + `ClusterRoleBinding`, preconfigured disabled `nuc-victoria-metrics` and `nuc-kube-prometheus-stack`, and `extraDeploy` entries toggled via `generic.grafanaDashboard.enabled` and `generic.hooksRbac.enabled`).
  - Update `deploy/helm/dashboards/kelm.json` with `cluster` variable and cluster-scoped PromQL selectors and joins.
- **CI workflows:**
  - Update `.github/workflows/ci.yaml` and `.github/workflows/publish.yaml` to pin `HELM_CI_SCENARIO` (`scenarios/helm-ci/v1.6.0`), `BASE_CHART_URL`, and `BASE_CHART_VERSION: 3.2.5` (with `# renovate:` compatible with existing `renovate.json`), passing `--base-chart-oci-url` and `--target-oci-url`.
- **Release & Documentation:**
  - Bump `internal/version/version.go` (`Current = "0.3.0"`) so `go test ./...` version sync passes.
  - Update `README.md`, `docs/reference/helm-values.md`, `docs/reference/metrics.md`, and `docs/how-to/deploy-with-helm.md`.

### Non-Goals

- Modifying the base `helm` Dagger module in `riftonix/daggerverse` (repackaging happens first in `scenarios/helm-ci`, so `templates/` always exists when lint/template run).
- Storing custom repackaging metadata in `Chart.yaml` annotations.
- Preserving backward compatibility with pre-`0.3.0` custom `values.yaml` keys (`metrics.*`, `hooks.*`, `microservice.envs`, `image.*`) or Helm-time `fail` checks for `hooks.serviceAccountName`.
- Changing Go controller runtime behavior, metrics schema, or RBAC permissions.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `helm-chart-ci-and-release`: Repackage `deploy/helm` onto `registry.nixys.io/nuc/nxs-universal-chart:3.2.5` via `scenarios/helm-ci/v1.6.0` (`--base-chart-oci-url`, `--target-oci-url`), resolve default image tag via `nxs-universal-chart` container `imageTag` templating, and track `BASE_CHART_VERSION` with Renovate.
- `operator-observability`: Configure probes, metrics Service, optional `VMServiceScrape` (`nuc-victoria-metrics`), optional `ServiceMonitor` (`nuc-kube-prometheus-stack`), and optional Grafana dashboard `ConfigMap` (`extraDeploy` + `dashboards/kelm.json`) through `nxs-universal-chart` values, and add multi-cluster `cluster` filtering to `kelm.json`.
- `environment-removal-hooks`: Configure hook enablement via `deployments.controller.containers.kelm.env.HOOKS_ENABLED` and optional hooks RBAC via `generic.hooksRbac.enabled` without Helm-time `fail` checks.

## Impact

### Users and Business Processes

- **Breaking `values.yaml` change (`0.3.0`):** Operators upgrading from `0.2.x` must migrate Helm overrides to `nxs-universal-chart` structure (`deployments.controller`, `services.metrics`, `nuc-victoria-metrics`, `nuc-kube-prometheus-stack`, `generic.grafanaDashboard`, `generic.hooksRbac`).
- Operators gain full `nxs-universal-chart` capabilities (native `VMServiceScrape` and `ServiceMonitor`, `securityContext`, `affinity`, `tolerations`, `PDB`, GitOps labels/annotations, `extraDeploy`) with zero custom templates to maintain in `kelm`.
- Multi-cluster Grafana setups can filter `kelm-overview` by `cluster` while single-cluster setups continue working out of the box with `cluster=All`.

### Systems and Components

- External prerequisite: `riftonix/daggerverse` release `scenarios/helm-ci/v1.6.0`.
- `deploy/helm/Chart.yaml`, `deploy/helm/values.yaml`, `deploy/helm/dashboards/kelm.json`, removal of `deploy/helm/templates/`.
- `.github/workflows/ci.yaml`, `.github/workflows/publish.yaml`.
- `internal/version/version.go`.
- `README.md`, `docs/reference/helm-values.md`, `docs/reference/metrics.md`, `docs/how-to/deploy-with-helm.md`.
