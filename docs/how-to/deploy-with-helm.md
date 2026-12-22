# Deploy with Helm

## Install with Defaults

Helm selects the latest stable OCI chart. The controller image defaults to the chart's `appVersion`.

```sh
helm upgrade --install kelm oci://ghcr.io/riftonix/charts/kelm \
  --namespace kelm --create-namespace --wait
```

The chart runs one controller with `Recreate` and hooks disabled. For image overrides, see [Helm values](../reference/helm-values.md#image-and-naming).

`deploy/helm/` contains only the overlay. To verify local edits, use the Dagger command and variables from [`verify-helm` in CI](../../.github/workflows/ci.yaml).

The examples below are independent. Combine the flags you need or pass your existing values file with `-f` on each upgrade.

## Configure Ignored Namespaces

`IGNORED_NAMESPACES` replaces the full list. Escape commas so Helm passes one string. This example adds `monitoring` to the chart defaults:

```sh
helm upgrade kelm oci://ghcr.io/riftonix/charts/kelm --namespace kelm \
  --set-string 'deployments.controller.containers.kelm.env.IGNORED_NAMESPACES=default\,kube-system\,kube-node-lease\,kube-public\,cert-manager\,monitoring'
```

## Configure Timing

```sh
helm upgrade kelm oci://ghcr.io/riftonix/charts/kelm --namespace kelm \
  --set deployments.controller.containers.kelm.env.DEFAULT_REMOVAL_TTL=24h \
  --set deployments.controller.containers.kelm.env.DELETION_RETRY_DELAY=30m \
  --set deployments.controller.containers.kelm.env.WATCH_RETRY_DELAY=10s \
  --set deployments.controller.containers.kelm.env.RESYNC_INTERVAL=5m
```

`DEFAULT_REMOVAL_TTL` applies to managed namespaces that omit `kelm.riftonix.io/ttl.removal`. `DELETION_RETRY_DELAY` schedules another deletion attempt after a failed deletion. A [resync](../explanation/architecture.md#watch-and-resync) can trigger it sooner. Hook Jobs have their own retry budget.

## Configure Metrics, Probes, and Grafana Dashboard

Probes use `/healthz` and `/readyz` on port `8081`. The `kelm-metrics` Service exposes `/metrics` on port `9090`.

Choose the example for your monitoring operator. The chart creates the dashboard ConfigMap in `monitoring` by default. Ensure the namespace exists and the Grafana sidecar watches it, or set `generic.grafanaDashboard.namespace=""` to use the release namespace.

### Enable VictoriaMetrics `VMServiceScrape` and Grafana Dashboard

```sh
helm upgrade kelm oci://ghcr.io/riftonix/charts/kelm --namespace kelm \
  --set nuc-victoria-metrics.enabled=true \
  --set generic.grafanaDashboard.enabled=true
```

### Enable Prometheus Operator `ServiceMonitor` and Grafana Dashboard

```sh
helm upgrade kelm oci://ghcr.io/riftonix/charts/kelm --namespace kelm \
  --set nuc-kube-prometheus-stack.enabled=true \
  --set nuc-kube-prometheus-stack.serviceMonitors.kelm.labels.release=kube-prometheus-stack \
  --set generic.grafanaDashboard.enabled=true
```

Match the `release` label to your Prometheus selector.

### Scrape with Pod Annotations (Without Monitoring CRDs)

```sh
helm upgrade kelm oci://ghcr.io/riftonix/charts/kelm --namespace kelm \
  --set-string 'deployments.controller.podAnnotations.prometheus\.io/scrape=true' \
  --set-string 'deployments.controller.podAnnotations.prometheus\.io/port=9090' \
  --set-string 'deployments.controller.podAnnotations.prometheus\.io/path=/metrics'
```

### Reduce Cardinality or Disable Metrics

To keep low-cardinality operational metrics (Layer A) while disabling per-environment gauges (Layer B):

```sh
helm upgrade kelm oci://ghcr.io/riftonix/charts/kelm --namespace kelm \
  --set-string deployments.controller.containers.kelm.env.METRICS_PER_ENV_ENABLED=false
```

To disable the metrics server and `Service` completely while keeping Kubernetes health probes active on `:8081`:

```sh
helm upgrade kelm oci://ghcr.io/riftonix/charts/kelm --namespace kelm \
  --set services.metrics.disabled=true \
  --set-string deployments.controller.containers.kelm.env.METRICS_ENABLED=false
```

See the [metrics and dashboard reference](../reference/metrics.md) for PromQL and manual import.

## Enable Removal Hooks

Create a dedicated runner ServiceAccount in `kelm` (here `zarf-cleanup`) with only the permissions your commands need. Restrict managed namespace creation and hook annotation writes to trusted identities through RBAC and admission policy.

```sh
helm upgrade --install kelm oci://ghcr.io/riftonix/charts/kelm --namespace kelm \
  --set generic.hooksRbac.enabled=true \
  --set-string deployments.controller.containers.kelm.env.HOOKS_ENABLED=true \
  --set deployments.controller.containers.kelm.env.HOOKS_SERVICE_ACCOUNT_NAME=zarf-cleanup
```

`generic.hooksRbac.enabled` grants the controller `create` and `get` on Jobs in `kelm`. You manage the runner and its permissions separately.

Add [hook annotations](configure-managed-namespaces.md#configure-removal-hooks). While hooks are disabled, Kelm blocks removal of annotated groups.

## Migrate from the Standalone Chart

The switch to `nxs-universal-chart` changed resource names (`kelm-controller`, `kelm-metrics`, `kelm-system:controller:namespace-controller`). Translate your overrides before upgrading:

| Legacy value | Current equivalent |
|---|---|
| `image.tag` | `defaultImageTag` or `deployments.controller.containers.kelm.imageTag` |
| `microservice.envs.*` | `deployments.controller.containers.kelm.env.*` |
| `retryDelay` / `watchRetryDelay` / `resyncInterval` | `deployments.controller.containers.kelm.env.{DELETION_RETRY_DELAY,WATCH_RETRY_DELAY,RESYNC_INTERVAL}` |
| `hooks.enabled` / `hooks.serviceAccountName` | `generic.hooksRbac.enabled` + `deployments.controller.containers.kelm.env.{HOOKS_ENABLED,HOOKS_SERVICE_ACCOUNT_NAME}` |
| `hooks.retries` / `hooks.activeDeadlineSeconds` | `deployments.controller.containers.kelm.env.{HOOKS_RETRIES,HOOKS_ACTIVE_DEADLINE}` |
| `metrics.enabled` / `metrics.perEnvEnabled` | `services.metrics.disabled` + `deployments.controller.containers.kelm.env.{METRICS_ENABLED,METRICS_PER_ENV_ENABLED}` |
| `metrics.serviceMonitor.enabled` | `nuc-kube-prometheus-stack.enabled` (or `nuc-victoria-metrics.enabled` for VictoriaMetrics) |
| `metrics.grafanaDashboard.*` | `generic.grafanaDashboard.*` |

## Migrate from Built-in Zarf Cleanup

In-place upgrades from the Zarf-enabled operator are unsupported. Its ClusterRoleBinding has an immutable `roleRef`.

1. Finish pending cleanup and uninstall the old release. Keep the managed namespaces.
2. Remove `zarf` values, `ZARF_ENABLED` and `ZARF_NAMESPACE`. Add [Zarf hooks](configure-managed-namespaces.md#configure-removal-hooks) to existing environments that need cleanup.
3. [Install with hooks enabled](#enable-removal-hooks). Kelm ignores legacy Zarf metadata and no longer grants Zarf-specific RBAC.
