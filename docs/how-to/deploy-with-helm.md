# Deploy with Helm

Use this guide to install or configure Kelm through the published OCI Helm chart, which is repackaged onto `nxs-universal-chart` (`3.2.5`).

## Install with Defaults

Install the published OCI chart from GitHub Container Registry:

```sh
helm install kelm oci://ghcr.io/riftonix/charts/kelm --version 0.3.0
```

By default, `defaultImageTag` is empty and `deployments.controller.containers.kelm.imageTag` falls back to `Chart.appVersion` (`0.3.0`), with one controller replica, the `Recreate` Deployment strategy, and removal hooks disabled.

> **Local verification:** Because `deploy/helm/` stores only the overlay (`Chart.yaml`, `values.yaml`, and `dashboards/kelm.json`) without bundled templates, verify local edits through Dagger:
>
> ```sh
> dagger -m github.com/riftonix/daggerverse/scenarios/helm-ci@scenarios/helm-ci/v1.6.0 \
>   call --source=deploy/helm verify-chart \
>   --base-chart-oci-url=registry.nixys.io/nuc/nxs-universal-chart:3.2.5
> ```

## Set the Image Version

Override the container image tag via `defaultImageTag` (or directly on `deployments.controller.containers.kelm.imageTag`):

```sh
helm upgrade --install kelm oci://ghcr.io/riftonix/charts/kelm \
  --version 0.3.0 \
  --set defaultImageTag=0.3.0
```

## Configure Ignored Namespaces

Kelm skips ignored namespaces even when they contain Kelm labels. Override `IGNORED_NAMESPACES` directly in the container `env` map:

```sh
helm upgrade --install kelm oci://ghcr.io/riftonix/charts/kelm --version 0.3.0 \
  --set deployments.controller.containers.kelm.env.IGNORED_NAMESPACES="default,kube-system,kube-node-lease,kube-public,cert-manager"
```

## Configure Timing

```sh
helm upgrade --install kelm oci://ghcr.io/riftonix/charts/kelm --version 0.3.0 \
  --set deployments.controller.containers.kelm.env.RETRY_DELAY=30m \
  --set deployments.controller.containers.kelm.env.WATCH_RETRY_DELAY=10s \
  --set deployments.controller.containers.kelm.env.RESYNC_INTERVAL=5m
```

`RETRY_DELAY` applies only to namespace deletion. Hook retries and deadlines are configured separately.

## Configure Metrics, Probes, and Grafana Dashboard

The chart configures `/healthz` liveness and `/readyz` readiness probes on port `8081` (`health`) and exposes Prometheus metrics on port `9090` (`metrics`) with a `ClusterIP` `Service` (`services.metrics`).

### Enable VictoriaMetrics `VMServiceScrape` and Grafana Dashboard

```sh
helm upgrade --install kelm oci://ghcr.io/riftonix/charts/kelm --version 0.3.0 \
  --set nuc-victoria-metrics.enabled=true \
  --set generic.grafanaDashboard.enabled=true
```

### Enable Prometheus Operator `ServiceMonitor` and Grafana Dashboard

```sh
helm upgrade --install kelm oci://ghcr.io/riftonix/charts/kelm --version 0.3.0 \
  --set nuc-kube-prometheus-stack.enabled=true \
  --set nuc-kube-prometheus-stack.serviceMonitors.kelm.labels.release=kube-prometheus-stack \
  --set generic.grafanaDashboard.enabled=true
```

By default, `generic.grafanaDashboard.namespace` is `monitoring` and `generic.grafanaDashboard.folderAnnotation` is `Kelm`. Override `generic.grafanaDashboard.namespace=""` to create the dashboard `ConfigMap` in the release namespace instead.

### Scrape with Pod Annotations (Without Monitoring CRDs)

```sh
helm upgrade --install kelm oci://ghcr.io/riftonix/charts/kelm --version 0.3.0 \
  --set-string 'deployments.controller.podAnnotations.prometheus\.io/scrape=true' \
  --set-string 'deployments.controller.podAnnotations.prometheus\.io/port=9090' \
  --set-string 'deployments.controller.podAnnotations.prometheus\.io/path=/metrics'
```

### Reduce Cardinality or Disable Metrics

To keep low-cardinality operational metrics (Layer A) while disabling per-environment gauges (Layer B):

```sh
helm upgrade --install kelm oci://ghcr.io/riftonix/charts/kelm --version 0.3.0 \
  --set-string deployments.controller.containers.kelm.env.METRICS_PER_ENV_ENABLED=false
```

To disable the metrics server and `Service` completely while keeping Kubernetes health probes active on `:8081`:

```sh
helm upgrade --install kelm oci://ghcr.io/riftonix/charts/kelm --version 0.3.0 \
  --set services.metrics.disabled=true \
  --set-string deployments.controller.containers.kelm.env.METRICS_ENABLED=false
```

See [Metrics, Health Probes, and Grafana Dashboard](../reference/metrics.md) for all exported metrics, multi-cluster dashboard filtering, PromQL resource join prerequisites, and manual Grafana import instructions.

## Enable Removal Hooks

Removal hooks are experimental. Before enabling them:

1. Ensure the `kelm` namespace exists.
2. Create a dedicated runner ServiceAccount in `kelm`. Do not reuse the controller ServiceAccount.
3. Grant the runner only the permissions required by the hook commands.
4. Use RBAC and admission controls to restrict managed namespace creation and hook annotation writes to trusted deployment identities.

For example, with an existing runner named `zarf-cleanup`:

```sh
helm install kelm oci://ghcr.io/riftonix/charts/kelm --version 0.3.0 \
  --namespace kelm \
  --create-namespace \
  --set generic.hooksRbac.enabled=true \
  --set-string deployments.controller.containers.kelm.env.HOOKS_ENABLED=true \
  --set deployments.controller.containers.kelm.env.HOOKS_SERVICE_ACCOUNT_NAME=zarf-cleanup \
  --set-string deployments.controller.containers.kelm.env.HOOKS_RETRIES=3 \
  --set-string deployments.controller.containers.kelm.env.HOOKS_ACTIVE_DEADLINE_SECONDS=1800
```

Setting `generic.hooksRbac.enabled=true` creates a `Role` and `RoleBinding` (`kelm-hook-controller`) in `generic.hooksRbac.namespace` (default `kelm`) allowing the controller to `create` and `get` Jobs. The chart does not create the runner ServiceAccount or grant permissions to hook Pods.

Add hook annotations through [Configure Managed Namespaces](configure-managed-namespaces.md#configure-removal-hooks). If hooks are disabled, an environment with hook annotations is not deleted. Environments without hooks use ordinary namespace deletion.

## Migrate from 0.2.x to 0.3.0

Kelm `0.3.0` migrates the Helm chart to `nxs-universal-chart` `3.2.5`, which is a breaking change to `values.yaml` and resource naming (`kelm-controller`, `kelm-metrics`, `kelm-system:controller:namespace-controller`):

| Legacy `0.2.x` Value | `0.3.0` Equivalent |
|---|---|
| `image.tag` | `defaultImageTag` or `deployments.controller.containers.kelm.imageTag` |
| `microservice.envs.*` | `deployments.controller.containers.kelm.env.*` |
| `retryDelay` / `watchRetryDelay` / `resyncInterval` | `deployments.controller.containers.kelm.env.{RETRY_DELAY,WATCH_RETRY_DELAY,RESYNC_INTERVAL}` |
| `hooks.enabled` / `hooks.serviceAccountName` | `generic.hooksRbac.enabled` + `deployments.controller.containers.kelm.env.{HOOKS_ENABLED,HOOKS_SERVICE_ACCOUNT_NAME}` |
| `metrics.enabled` / `metrics.perEnvEnabled` | `services.metrics.disabled` + `deployments.controller.containers.kelm.env.{METRICS_ENABLED,METRICS_PER_ENV_ENABLED}` |
| `metrics.serviceMonitor.enabled` | `nuc-kube-prometheus-stack.enabled` (or `nuc-victoria-metrics.enabled` for VictoriaMetrics) |
| `metrics.grafanaDashboard.*` | `generic.grafanaDashboard.*` |

## Migrate to 0.2.0

Kelm 0.2.0 removes built-in Zarf cleanup, the `zarf` Helm values, `ZARF_ENABLED`, `ZARF_NAMESPACE`, and Zarf-specific RBAC. In-place `helm upgrade` from a release before 0.2.0 is unsupported.
