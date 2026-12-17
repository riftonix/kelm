# Kelm

**Kelm** is a Kubernetes operator for automated lifecycle management of namespaces. It monitors namespaces labeled as managed, applies time-to-live (TTL) policies, and automatically deletes or notifies about namespaces when their TTL expires. The operator is designed for ephemeral environments, such as test or preview environments, to ensure resources are cleaned up efficiently.

## Features

- **Automatic Namespace Cleanup:** Deletes managed namespaces after a configurable TTL.
- **Namespace group support (enviroments):** Easily manage ttl, when your app need more than 1 namespace
- **Webooks support:** No constant polling, kelm reacts only to webhooks
- **Kubernetes Native:** Integrates with Kubernetes using standard labels and annotations.
- **Removal hooks** *(experimental):* Run deployment-defined Kubernetes Jobs before and after environment removal.
- **Observability & Probes:** Exposes always-on `/healthz` & `/readyz` probes (`:8081`), two-layer Prometheus `/metrics` (`:9090`), optional VictoriaMetrics `VMServiceScrape` and Prometheus `ServiceMonitor`, and a bundled multi-cluster 16:9 Grafana dashboard.

## Getting Started

### Prerequisites

- Go 1.24+
- Access to a Kubernetes cluster (with `kubectl` configured)
- [Helm](https://helm.sh/) (for Helm-based deployment)

### Build and Run Locally

Clone the repository and build the operator:

```sh
git clone https://github.com/your-org/kelm.git
cd kelm
go build -o kelm ./cmd
```

Run the operator (requires access to your kubeconfig):

```sh
./kelm
```

### Deploy with Helm

Install the published OCI chart from GitHub Container Registry (repackaged onto `nxs-universal-chart` `3.2.5`):

```sh
helm install kelm oci://ghcr.io/riftonix/charts/kelm --version 0.3.0
```

By default, `defaultImageTag` is empty and `deployments.controller.containers.kelm.imageTag` falls back to `Chart.appVersion`. Because `deploy/helm/` stores only the overlay (`Chart.yaml`, `values.yaml`, and `dashboards/kelm.json`), install from the published OCI chart or verify locally via Dagger. See the [Helm deployment guide](docs/how-to/deploy-with-helm.md) for values, hooks, observability, and migration details.

## Namespace Configuration

Namespaces are managed by labeling them with `kelm.riftonix.io/managed: "true"` and providing TTL and notification settings via annotations.

Example configuration (`test/helm/values.yaml`):

```yaml
namespaces:
  - name: app1-test
    labels:
      kelm.riftonix.io/managed: "true"
      kelm.riftonix.io/env.name: "test"
    annotations:
      kelm.riftonix.io/ttl.removal: "30m"
      kelm.riftonix.io/ttl.replenishRatio: "0.75"
      kelm.riftonix.io/ttl.notificationFactors: "[0.5,0.8,0.9]"
      kelm.riftonix.io/updateTimestamp: "2025-11-27T10:42:54Z"
```
- **kelm.riftonix.io/managed:** Set to true, if you want to manage namespace.
- **kelm.riftonix.io/env.name:"** Your env name. You can set same name on multiple namespaces and kelm ensures that the namespaces are removed at the same time.
- **kelm.riftonix.io/ttl.removal:** TTL before namespace removal (e.g., "30s", "1h").
- **kelm.riftonix.io/ttl.replenishRatio:** Ratio for TTL replenishment on activity.
- **kelm.riftonix.io/ttl.notificationFactors:** [Currently not supported] When to send notifications before deletion (as fractions of TTL).
- **kelm.riftonix.io/updateTimestamp:** Set your creation/update time. In this way, you can extend the lifespan of the environment.

## Removal Hooks *(experimental)*

Kelm can run deployment-defined commands as Kubernetes Jobs before and after removing an expired environment. The commands and image references are saved in namespace annotations at deployment time; Kelm does not interpret their purpose or substitute variables.

> **This feature is experimental.** The annotation contract and behavior may change in future releases. Hooks are disabled by default.

### Enable Hooks

Create a dedicated runner ServiceAccount in the `kelm` namespace, grant it the permissions required by the hook commands, then enable hooks and the hooks RBAC:

```sh
helm install kelm oci://ghcr.io/riftonix/charts/kelm --version 0.3.0 \
  --namespace kelm --create-namespace \
  --set generic.hooksRbac.enabled=true \
  --set-string deployments.controller.containers.kelm.env.HOOKS_ENABLED=true \
  --set deployments.controller.containers.kelm.env.HOOKS_SERVICE_ACCOUNT_NAME=zarf-cleanup
```

The runner must be different from the controller ServiceAccount. Only trusted deployment identities may be allowed to create managed namespaces or change `kelm.riftonix.io/hooks.pre` and `kelm.riftonix.io/hooks.post`: these annotations can execute container images and commands with the runner's permissions. Use cluster RBAC and admission policy to restrict writes.

### Configuration

All controller environment variables live under `deployments.controller.containers.kelm.env` (map-based override):

| Env var | Default | Description |
|---|---|---|
| `HOOKS_ENABLED` | `"false"` | Enable experimental Job hooks. An annotated environment is not deleted while hooks are disabled. |
| `HOOKS_SERVICE_ACCOUNT_NAME` | `""` | Existing runner ServiceAccount in `kelm`. Required when hooks are enabled. |
| `HOOKS_RETRIES` | `"3"` | Kubernetes Job retry budget for each step. |
| `HOOKS_ACTIVE_DEADLINE_SECONDS` | `"1800"` | Deadline for the whole Job, including retries. |
| `RETRY_DELAY` | `"1h"` | Retry interval after a failed namespace deletion. |
| `WATCH_RETRY_DELAY` | `"10s"` | Delay before reconnecting a closed namespace watch. |
| `RESYNC_INTERVAL` | `"5m"` | Interval for periodic managed namespace resync. |
| `HEALTH_ADDR` | `":8081"` | Always-on HTTP address for `/healthz` and `/readyz` probes. |
| `METRICS_ENABLED` | `"true"` | Enable the Prometheus `/metrics` listener. |
| `METRICS_ADDR` | `":9090"` | HTTP address for Prometheus `/metrics` scraping. |
| `METRICS_PER_ENV_ENABLED` | `"true"` | Enable pull-based per-environment Layer B metrics. |

See [Helm Values](docs/reference/helm-values.md) for the full `nxs-universal-chart` values reference (including `nuc-victoria-metrics`, `nuc-kube-prometheus-stack`, `generic.grafanaDashboard`, and `generic.hooksRbac`).

Pre-removal steps run in declaration order, followed by the existing namespace deletion path. Post-removal steps run only after all target namespaces are gone. A failed or uncertain step skips the rest of its phase; pre-removal failure does not prevent namespace deletion. Independent environment groups can run hooks concurrently.

Hook progress is kept only in memory. A deletion retry or controller restart can repeat pre-removal hooks. Pending post-removal hooks are lost after restart, and can also be lost when resync rebuilds a partially deleted group whose remaining namespaces no longer declare them. Hook commands must tolerate repetition and must not rely on pending post-removal execution.

See [Removal Hooks](docs/explanation/removal-hooks.md) for diagnostics, failure behavior, name-reuse risks, and the full contract.

### Migrating to 0.2.0

Kelm 0.2.0 removes built-in Zarf cleanup, its configuration, and its RBAC. In-place `helm upgrade` from a previous operator release is unsupported. The old Zarf-enabled ClusterRoleBinding also has an immutable `roleRef`.

1. Finish any cleanup that requires the old operator, then uninstall it without deleting managed environment namespaces:

   ```sh
   helm uninstall kelm
   ```

2. Before starting 0.2.0, add hook annotations to existing environments that still need cleanup. To preserve Zarf package removal, save the package-specific `zarf package remove` command as a pre-removal step and any required registry pruning as a post-removal step. Use the concrete Zarf image and arguments matching each deployment, and configure a suitable runner. Follow the [namespace hook example](docs/how-to/configure-managed-namespaces.md#configure-removal-hooks).
3. Install Kelm 0.2.0 as a new release with the required hook settings.

Existing Zarf labels and annotations are not removal instructions for 0.2.0. Environments without hook annotations receive ordinary namespace deletion without package removal or registry pruning.

## How It Works

1. The operator watches for namespaces labeled as managed.
2. For each namespace group (environment), it starts a countdown from the later of the group's latest creation and update timestamps plus the maximum removal TTL.
3. When TTL expires, Kelm runs any enabled pre-removal Jobs, force-deletes the target namespaces, and runs post-removal Jobs after all targets are gone.
4. The operator continuously watches for changes and recalculates timers as needed.

## Development

Dependencies are managed with Go modules. See [`go.mod`](go.mod) for details.

Run tests with:

```sh
go test ./...
```

## Documentation

Detailed documentation is available in [`docs/`](docs/README.md), including [Metrics, Health Probes, and Grafana Dashboard](docs/reference/metrics.md).

## License

This project is licensed under the terms of the [LICENSE](LICENSE) file.
