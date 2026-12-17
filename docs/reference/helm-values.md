# Helm Values

## Image

| Value | Default | Description |
|---|---|---|
| `image.registry` | `ghcr.io` | Container registry. |
| `image.repository` | `riftonix/kelm` | Image repository. |
| `image.pullPolicy` | `IfNotPresent` | Kubernetes image pull policy. |
| `image.tag` | `""` | Image tag override; defaults to `Chart.appVersion` when empty. |

## Controller

| Value | Default | Description |
|---|---|---|
| `replicaCount` | `1` | Controller replica count. The experimental hook state is in memory and supports one replica. |
| `serviceAccount.create` | `true` | Create a controller ServiceAccount through the chart. |
| `serviceAccount.annotations` | `{}` | Controller ServiceAccount annotations. |
| `serviceAccount.name` | `""` | Existing controller ServiceAccount name or generated chart name. |

The Deployment uses the `Recreate` strategy so a replacement does not run concurrently with the old controller.

## Removal Hooks

| Value | Default | Description |
|---|---|---|
| `hooks.enabled` | `false` | Enable experimental removal hooks. Annotated groups are blocked while this is `false`. |
| `hooks.serviceAccountName` | `""` | Existing runner ServiceAccount in `kelm`. Required when hooks are enabled and must differ from the controller identity. |
| `hooks.retries` | `3` | Retry budget assigned to each hook Job through `backoffLimit`. Must be nonnegative. |
| `hooks.activeDeadlineSeconds` | `1800` | Deadline for each entire hook Job, including retries. Must be positive. |

The chart grants the controller only `create` and `get` on Jobs in `kelm`, and only when hooks are enabled. The runner ServiceAccount and its permissions are provided by the operator, not created by this chart.

## Timing

| Value | Default | Description |
|---|---|---|
| `retryDelay` | `1h` | Delay before retrying failed namespace deletion. |
| `watchRetryDelay` | `10s` | Delay before reconnecting a closed namespace watch. |
| `resyncInterval` | `5m` | Periodic full resync interval for managed namespaces. |

## Environment

| Value | Default | Description |
|---|---|---|
| `microservice.envs.IGNORED_NAMESPACES` | `default,kube-system,kube-node-lease,kube-public,cert-manager` | Comma-separated namespace ignore list passed to the operator. |

## Health Probes

| Value | Default | Description |
|---|---|---|
| `health.port` | `8081` | Container port used for `livenessProbe` (`/healthz`) and `readinessProbe` (`/readyz`). Always enabled regardless of `metrics.enabled`. |

## Metrics and Monitoring

| Value | Default | Description |
|---|---|---|
| `metrics.enabled` | `true` | Enable the Prometheus `/metrics` listener, container port, and metrics `Service`. |
| `metrics.port` | `9090` | Container and `Service` port for Prometheus scraping. |
| `metrics.path` | `/metrics` | Scrape path configured on the optional `ServiceMonitor`. |
| `metrics.perEnvEnabled` | `true` | Export pull-based per-environment Layer B metrics (`METRICS_PER_ENV_ENABLED`). |
| `metrics.podAnnotations` | `{}` | Optional pod template annotations (for example `prometheus.io/scrape`, `prometheus.io/port`, `prometheus.io/path`). |
| `metrics.service.type` | `ClusterIP` | Kubernetes `Service` type for the metrics endpoint. |
| `metrics.service.annotations` | `{}` | Optional annotations applied to the metrics `Service`. |
| `metrics.serviceMonitor.enabled` | `false` | Render a Prometheus Operator `monitoring.coreos.com/v1` `ServiceMonitor` (requires `metrics.enabled=true`). |
| `metrics.serviceMonitor.interval` | `30s` | Scrape interval for the `ServiceMonitor`. |
| `metrics.serviceMonitor.scrapeTimeout` | `""` | Optional scrape timeout for the `ServiceMonitor`. |
| `metrics.serviceMonitor.namespace` | `""` | Optional target namespace for the `ServiceMonitor` (defaults to release namespace). |
| `metrics.serviceMonitor.labels` | `{}` | Additional labels applied to the `ServiceMonitor` (for example `release: kube-prometheus-stack`). |
| `metrics.grafanaDashboard.enabled` | `false` | Render a Grafana sidecar `ConfigMap` containing `deploy/helm/dashboards/kelm.json`. |
| `metrics.grafanaDashboard.namespace` | `""` | Optional target namespace for the dashboard `ConfigMap` (defaults to release namespace). |
| `metrics.grafanaDashboard.folderAnnotation` | `""` | Optional `grafana_folder` annotation value for Grafana sidecar folder placement. |
| `metrics.grafanaDashboard.labels` | `{grafana_dashboard: "1"}` | Labels applied to the dashboard `ConfigMap` for Grafana sidecar auto-discovery. |

See [Metrics, Health Probes, and Grafana Dashboard](metrics.md) for the full metric reference and PromQL prerequisites.
