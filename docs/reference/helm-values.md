# Helm Values

The [published chart](../how-to/deploy-with-helm.md) combines [`nxs-universal-chart`](https://github.com/nixys/nxs-universal-chart) with [Kelm defaults](../../deploy/helm/values.yaml). To see all available values, run `helm show values oci://ghcr.io/riftonix/charts/kelm`.

## Image and Naming

| Value | Default | Description |
|---|---|---|
| `nameOverride` | `kelm` | Application name used in labels (`app.kubernetes.io/name: kelm`) and resource names. |
| `defaultImage` | `ghcr.io/riftonix/kelm` | Default container image repository. |
| `defaultImageTag` | `""` | Global image tag override; when empty, `deployments.controller.containers.kelm.imageTag` falls back to `Chart.appVersion`. |
| `defaultImagePullPolicy` | `IfNotPresent` | Default Kubernetes image pull policy. |
| `deployments.controller.containers.kelm.image` | `ghcr.io/riftonix/kelm` | Controller container image repository. |
| `deployments.controller.containers.kelm.imageTag` | `{{ .Values.defaultImageTag \| default .Chart.AppVersion }}` | Controller image tag template; override either this field or `defaultImageTag`. |

## Controller and RBAC

| Value | Default | Description |
|---|---|---|
| `deployments.controller.replicas` | `1` | Controller replica count. Experimental hook state is in memory and supports one replica. |
| `deployments.controller.strategy.type` | `Recreate` | Ensures a replacement pod does not run concurrently with the previous controller. |
| `deployments.controller.serviceAccountName` | `controller` | References `serviceAccount.controller` (resolved to `<fullname>-controller`) or an external ServiceAccount name. |
| `serviceAccount.controller.clusterRole.name` | `system:controller:namespace-controller` | Built-in `ClusterRole` bound to the controller ServiceAccount via `ClusterRoleBinding`. |
| `generic.hooksRbac.enabled` | `false` | Render the optional `Role` and `RoleBinding` (`kelm-hook-controller`) granting `batch/jobs` `create` and `get` to the controller ServiceAccount via `extraDeploy.hooksRbac`. |
| `generic.hooksRbac.namespace` | `kelm` | Target namespace for the hooks `Role` and `RoleBinding` (falls back to `.Release.Namespace` if empty). |

The runner ServiceAccount used by hook Jobs and its permissions are provided by the operator, not created by this chart.

## Controller Environment (`deployments.controller.containers.kelm.env`)

Override individual `env` keys or set them to `null` to remove them.

| Key | Default | Description |
|---|---|---|
| `IGNORED_NAMESPACES` | `default, kube-system, kube-node-lease, kube-public, cert-manager` | Comma-separated namespace ignore list passed to the operator. |
| `DEFAULT_REMOVAL_TTL` | `"24h"` | Default removal TTL applied when a managed namespace omits `kelm.riftonix.io/ttl.removal`. Must be a positive Go duration. |
| `HOOKS_ENABLED` | `"false"` | Enable experimental removal hooks (`"true"` or `"false"`). Annotated groups are blocked while `"false"`. |
| `HOOKS_SERVICE_ACCOUNT_NAME` | `""` | Existing runner ServiceAccount in `kelm`. Required at runtime when hooks are enabled and must differ from the controller identity. |
| `HOOKS_RETRIES` | `"3"` | Retry budget assigned to each hook Job through `backoffLimit`. Must be nonnegative. |
| `HOOKS_ACTIVE_DEADLINE` | `"1800s"` | Deadline for each entire hook Job, including retries. Must be a positive whole-second Go duration (`>= 1s`). |
| `DELETION_RETRY_DELAY` | `"1h"` | Deletion retry timer. Must be a positive Go duration. A resync can trigger an earlier attempt. |
| `WATCH_RETRY_DELAY` | `"10s"` | Delay before reconnecting a closed namespace watch. Must be a positive Go duration. |
| `RESYNC_INTERVAL` | `"5m"` | Periodic full resync interval for managed namespaces. Must be a positive Go duration. |
| `HEALTH_ADDR` | `":8081"` | Always-on HTTP probe listener address for `/healthz` and `/readyz`. |
| `METRICS_ENABLED` | `"true"` | Enable the Prometheus `/metrics` listener. |
| `METRICS_ADDR` | `":9090"` | Prometheus `/metrics` listener address. |
| `METRICS_PER_ENV_ENABLED` | `"true"` | Export pull-based per-environment Layer B metrics. |

## Health Probes and Metrics Service

`deployments.controller.containers.kelm` exposes container ports `health` (`8081`, with `/healthz` liveness and `/readyz` readiness probes) and `metrics` (`9090`).

| Value | Default | Description |
|---|---|---|
| `services.metrics.disabled` | `false` (omitted) | Set `true` to omit the metrics `Service`. |
| `services.metrics.type` | `ClusterIP` | Kubernetes `Service` type for the metrics endpoint. |
| `services.metrics.labels` | `{app.kubernetes.io/component: metrics}` | Labels applied to the metrics `Service` (matched by `VMServiceScrape` and `ServiceMonitor`). |
| `services.metrics.ports[0]` | `name: metrics`, `port: 9090`, `targetPort: metrics` | Service port exposing `/metrics`. |
| `deployments.controller.podAnnotations` | `{}` | Optional pod template annotations (for example `prometheus.io/scrape`, `prometheus.io/port`, `prometheus.io/path`). |

## Monitoring CRDs and Grafana Dashboard

Both VictoriaMetrics Operator (`nuc-victoria-metrics`) and Prometheus Operator (`nuc-kube-prometheus-stack`) subcharts are disabled by default and preconfigured with `honorLabels: true` (required for `kelm_environment_namespace_info` joins).

| Value | Default | Description |
|---|---|---|
| `nuc-victoria-metrics.enabled` | `false` | Enable rendering of `operator.victoriametrics.com/v1beta1` `VMServiceScrape` (`nuc-victoria-metrics.vmServiceScrapes.kelm`). |
| `nuc-victoria-metrics.vmServiceScrapes.kelm` | Preconfigured (`port: metrics`, `path: /metrics`, `interval: 30s`, `honorLabels: true`) | `VMServiceScrape` targeting `app.kubernetes.io/name: kelm`, `app.kubernetes.io/component: metrics`. |
| `nuc-kube-prometheus-stack.enabled` | `false` | Enable rendering of `monitoring.coreos.com/v1` `ServiceMonitor` (`nuc-kube-prometheus-stack.serviceMonitors.kelm`). |
| `nuc-kube-prometheus-stack.serviceMonitors.kelm` | Preconfigured (`port: metrics`, `path: /metrics`, `interval: 30s`, `honorLabels: true`) | `ServiceMonitor` targeting `app.kubernetes.io/name: kelm`, `app.kubernetes.io/component: metrics`. |
| `generic.grafanaDashboard.enabled` | `false` | Render a Grafana sidecar `ConfigMap` containing `deploy/helm/dashboards/kelm.json` via `extraDeploy.grafanaDashboard`. |
| `generic.grafanaDashboard.namespace` | `monitoring` | Target namespace for the dashboard `ConfigMap` (set `""` to use `.Release.Namespace`). |
| `generic.grafanaDashboard.folderAnnotation` | `Kelm` | `grafana_folder` annotation value for Grafana sidecar folder placement (set `""` to omit). |
| `generic.grafanaDashboard.labels` | `{grafana_dashboard: "1"}` | Labels applied to the dashboard `ConfigMap` for Grafana sidecar auto-discovery. |

See [Metrics, Health Probes, and Grafana Dashboard](metrics.md) for the full metric reference, multi-cluster dashboard filtering, and PromQL prerequisites.
