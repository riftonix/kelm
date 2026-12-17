# Deploy with Helm

Use this guide to install or configure Kelm through the bundled Helm chart.

## Install with Defaults

Install the published OCI chart from GitHub Container Registry:

```sh
helm install kelm oci://ghcr.io/riftonix/charts/kelm --version 0.2.3
```

Or install from a local repository checkout:

```sh
helm install kelm ./deploy/helm
```

By default, `image.tag` is empty and falls back to `Chart.appVersion` (`0.2.3`), with one controller replica, the `Recreate` Deployment strategy, and removal hooks disabled.

## Set the Image Version

For an existing 0.2.0+ installation, override the container image tag explicitly with:

```sh
helm upgrade --install kelm oci://ghcr.io/riftonix/charts/kelm \
  --version 0.2.3 \
  --set image.tag=0.2.3
```

This command is not a supported migration path from releases before 0.2.0. See [Migrate to 0.2.0](#migrate-to-020).

## Configure Ignored Namespaces

Kelm skips ignored namespaces even when they contain Kelm labels. The chart passes this list through `IGNORED_NAMESPACES`.

```sh
helm upgrade --install kelm ./deploy/helm \
  --set microservice.envs.IGNORED_NAMESPACES="default,kube-system,kube-node-lease,kube-public,cert-manager"
```

## Configure Timing

```sh
helm upgrade --install kelm ./deploy/helm \
  --set retryDelay=30m \
  --set watchRetryDelay=10s \
  --set resyncInterval=5m
```

`retryDelay` applies only to namespace deletion. Hook retries and deadlines are configured separately.

## Configure Metrics, Probes, and Grafana Dashboard

The chart always configures `/healthz` liveness and `/readyz` readiness probes on port `8081` (`health.port`) and exposes Prometheus metrics on port `9090` (`metrics.port`) with a `ClusterIP` `Service`.

### Enable Prometheus Operator ServiceMonitor and Grafana Dashboard

```sh
helm upgrade --install kelm ./deploy/helm \
  --set metrics.serviceMonitor.enabled=true \
  --set metrics.serviceMonitor.labels.release=kube-prometheus-stack \
  --set metrics.grafanaDashboard.enabled=true
```

### Scrape with Pod Annotations (Without Prometheus Operator)

```sh
helm upgrade --install kelm ./deploy/helm \
  --set-string 'metrics.podAnnotations.prometheus\.io/scrape=true' \
  --set-string 'metrics.podAnnotations.prometheus\.io/port=9090' \
  --set-string 'metrics.podAnnotations.prometheus\.io/path=/metrics'
```

### Reduce Cardinality or Disable Metrics

To keep low-cardinality operational metrics (Layer A) while disabling per-environment gauges (Layer B):

```sh
helm upgrade --install kelm ./deploy/helm \
  --set metrics.perEnvEnabled=false
```

To disable the metrics server and `Service` completely while keeping Kubernetes health probes active on `:8081`:

```sh
helm upgrade --install kelm ./deploy/helm \
  --set metrics.enabled=false
```

See [Metrics, Health Probes, and Grafana Dashboard](../reference/metrics.md) for all exported metrics, PromQL resource join prerequisites, and manual Grafana import instructions.

## Enable Removal Hooks

Removal hooks are experimental. Before enabling them:

1. Ensure the `kelm` namespace exists.
2. Create a dedicated runner ServiceAccount in `kelm`. Do not reuse the controller ServiceAccount.
3. Grant the runner only the permissions required by the hook commands.
4. Use RBAC and admission controls to restrict managed namespace creation and hook annotation writes to trusted deployment identities.

For example, with an existing runner named `zarf-cleanup`:

```sh
helm install kelm ./deploy/helm \
  --namespace kelm \
  --create-namespace \
  --set hooks.enabled=true \
  --set hooks.serviceAccountName=zarf-cleanup \
  --set hooks.retries=3 \
  --set hooks.activeDeadlineSeconds=1800
```

The chart creates a Role and RoleBinding that allow the controller to create and get Jobs in `kelm`. It does not create the runner ServiceAccount or grant permissions to hook Pods. Hook Jobs run in `kelm` and use the configured runner identity.

Add hook annotations through [Configure Managed Namespaces](configure-managed-namespaces.md#configure-removal-hooks). If hooks are disabled, an environment with hook annotations is not deleted. Environments without hooks use ordinary namespace deletion.

## Migrate to 0.2.0

Kelm 0.2.0 removes built-in Zarf cleanup, the `zarf` Helm values, `ZARF_ENABLED`, `ZARF_NAMESPACE`, and Zarf-specific RBAC. In-place `helm upgrade` from an older operator release is unsupported. In particular, an old Zarf-enabled ClusterRoleBinding cannot change its immutable `roleRef` to the ordinary namespace-controller role.

To migrate while preserving environment namespaces and any required Zarf cleanup:

1. Finish cleanup operations that require the old operator. Uninstall the old release without deleting managed namespaces, adjusting the release name and namespace if necessary:

   ```sh
   helm uninstall kelm
   ```

2. Before starting the new controller, add removal hooks to every existing environment that still needs package cleanup. For Zarf, configure a pre-removal `zarf package remove <package-name> --confirm` step with the concrete image and arguments used for that deployment. Configure `zarf tools registry prune --confirm` as a post-removal step only when the registry workflow requires it and tolerates concurrent pruning. Use the [Zarf hook example](configure-managed-namespaces.md#configure-removal-hooks).
3. Create and authorize the dedicated runner ServiceAccount in `kelm`, then install Kelm 0.2.0 as a new release with hooks enabled if any annotations remain.
4. Remove retired Zarf values from release configuration. Do not carry `zarf.enabled` or `zarf.namespace` into the new installation.

Kelm does not process expiration during the installation gap. Existing `zarf.dev/agent` and `zarf.dev/package.name` metadata alone has no effect in 0.2.0: environments without hook annotations are deleted directly without Zarf package removal or registry pruning.

See [Removal Hooks](../explanation/removal-hooks.md) for failure diagnostics and the retry, resync, and restart limitations before migrating production environments.
