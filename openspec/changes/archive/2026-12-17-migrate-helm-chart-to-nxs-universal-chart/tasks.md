## 1. Prerequisite: `riftonix/daggerverse` `scenarios/helm-ci/v1.6.0`

- [x] 1.1 Add optional `--base-chart-oci-url` parameter to `verify-chart` and `publish-chart` in `riftonix/daggerverse` (`scenarios/helm-ci`) implementing OCI base-chart pull, `Chart.yaml` metadata merge (preserving base `dependencies` and replacing/dropping identity and metadata fields from the overlay), deep `values.yaml` merge, and overlay file copy before lint/template/package/push.
- [x] 1.2 Rename `publish-chart`'s `--oci-url` parameter to `--target-oci-url` (normalizing optional `oci://` prefix on both `--base-chart-oci-url` and `--target-oci-url`) and tag `scenarios/helm-ci/v1.6.0`.

## 2. Migrate `deploy/helm/` to `nxs-universal-chart` 3.2.5 Overlay

- [x] 2.1 Remove all files under `deploy/helm/templates/`.
- [x] 2.2 Update `deploy/helm/Chart.yaml` (`version: 0.3.0`, `appVersion: 0.3.0`, standard metadata without custom repackage annotations).
- [x] 2.3 Rewrite `deploy/helm/values.yaml` for `nxs-universal-chart:3.2.5` (`nameOverride: kelm`, `defaultImage`/`defaultImageTag: ""`, `deployments.controller` with `imageTag: '{{ .Values.defaultImageTag | default .Chart.AppVersion }}'` and map `env`, `services.metrics`, `serviceAccount.controller` with `system:controller:namespace-controller` `clusterRole`, preconfigured disabled `nuc-victoria-metrics` `VMServiceScrape` and `nuc-kube-prometheus-stack` `ServiceMonitor` with `honorLabels: true`, and `extraDeploy` entries toggled by `generic.grafanaDashboard.enabled` and `generic.hooksRbac.enabled`).

## 3. Add Multi-Cluster `cluster` Filtering to Grafana Dashboard

- [x] 3.1 Add the `cluster` template variable (`includeAll: true`, `allValue: ".*"`, default `All`) to `deploy/helm/dashboards/kelm.json` and scope `namespace` and `env` variable queries with `cluster=~"$cluster"`.
- [x] 3.2 Propagate `cluster=~"$cluster"` across all panel PromQL queries and update joins to `on(cluster, namespace) group_left(env)` and `on(cluster, job, instance)`.
- [x] 3.3 Validate `deploy/helm/dashboards/kelm.json` parses cleanly and preserves Grafana `{{...}}` expressions when rendered via `extraDeploy.grafanaDashboard`.

## 4. Update CI Workflows, Version, Tests, and Verification

- [x] 4.1 Update `.github/workflows/ci.yaml` and `.github/workflows/publish.yaml` to pin `HELM_CI_SCENARIO` to `scenarios/helm-ci/v1.6.0`, add `BASE_CHART_URL` and Renovate-tracked `BASE_CHART_VERSION: 3.2.5`, pass `--base-chart-oci-url`, and switch `publish-chart` to `--target-oci-url`.
- [x] 4.2 Bump `internal/version/version.go` (`Current = "0.3.0"`) and run `go test ./...`.
- [x] 4.3 Verify repackaged chart with `dagger -m "$HELM_CI_SCENARIO" call --source=deploy/helm verify-chart --base-chart-oci-url=registry.nixys.io/nuc/nxs-universal-chart:3.2.5` and inspect rendered manifests across default values, tag overrides, `nuc-victoria-metrics.enabled=true`, `nuc-kube-prometheus-stack.enabled=true`, `generic.grafanaDashboard.enabled=true`, and `generic.hooksRbac.enabled=true`.

## 5. Documentation and Archive

- [x] 5.1 Update `README.md`, `docs/reference/helm-values.md`, `docs/reference/metrics.md`, and `docs/how-to/deploy-with-helm.md` for `0.3.0` `nxs-universal-chart` values, dual `VMServiceScrape`/`ServiceMonitor` support, `generic.grafanaDashboard`/`generic.hooksRbac`, and multi-cluster `cluster` dashboard filtering.
- [x] 5.2 Archive this OpenSpec change into `openspec/specs/`.
