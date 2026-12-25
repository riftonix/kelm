# Kelm

**Kelm** is a Kubernetes operator that deletes temporary test and preview environments when their time to live (TTL) expires.

![Kelm dashboard in Grafana](https://github.com/user-attachments/assets/f3fb97af-6279-4415-b693-80a00843a4da)

## Features

- **Namespace grouping:** Share one countdown across multiple namespaces using labels and annotations.
- **Kubernetes watch:** Kelm reacts to namespace changes and periodically resyncs timers with the cluster.
- **Removal hooks** *(experimental):* Run Kubernetes Jobs before and after cleanup.
- **Observability:** Track environments and removals with Prometheus metrics and the bundled Grafana dashboard.
- **Notifications:** Alert on expiring, stuck, or blocked environments via Prometheus or VictoriaMetrics rules and Alertmanager.

## Quick Start

Install the latest release, create a demo namespace with a 15-second TTL, and wait for Kelm to delete it:

```sh
helm upgrade --install kelm oci://ghcr.io/riftonix/charts/kelm -n kelm --create-namespace --wait
kubectl create namespace kelm-demo
kubectl label namespace kelm-demo kelm.riftonix.io/managed=true
kubectl annotate namespace kelm-demo kelm.riftonix.io/ttl.removal=15s
kubectl wait --for=delete namespace/kelm-demo --timeout=5m
```

For a complete walkthrough covering grouping, extending TTL, and verifying controller logs, see the [Getting Started guide](docs/tutorials/getting-started.md).

## Namespace Configuration

Only `kelm.riftonix.io/managed: "true"` is required. Without additional metadata, Kelm tracks the namespace as a standalone environment (`<namespace>:standalone`) using `DEFAULT_REMOVAL_TTL` (default `24h`) counted from its creation time.

Set optional [labels and annotations](docs/reference/labels-and-annotations.md) to customize `kelm.riftonix.io/ttl.removal`, group multiple namespaces under the same `kelm.riftonix.io/env.name`, or [extend the whole environment](docs/how-to/configure-managed-namespaces.md#extend-an-environment) with `kelm.riftonix.io/ttl.refreshed-at`.

## How It Works

```mermaid
flowchart TD
    A[Watch managed namespaces] --> B[Group by env.name]
    B --> C[Start one countdown per environment]
    C -->|Namespace changes or resync| B
    C -->|TTL expires| D[Run optional pre-hooks]
    D --> E[Delete target namespaces]
    E -->|Error or timeout| F[Schedule retry]
    F --> D
    E -->|All targets gone| G[Run optional post-hooks]
```

Kelm [calculates expiry](docs/explanation/ttl-and-env-grouping.md) by adding the longest TTL to the latest creation or update time in the group. See [Architecture](docs/explanation/architecture.md) for timer updates and deletion retries.

## Development

- [RiftOniX contributing guide](https://github.com/riftonix/.github/blob/master/CONTRIBUTING.md)
- [Run checks and build with Buildpacks](docs/how-to/develop.md)

## Documentation

- [All documentation with learning path](docs/README.md)
- [Deploy with Helm](docs/how-to/deploy-with-helm.md)
- [Configure managed namespaces](docs/how-to/configure-managed-namespaces.md)
- [Run removal hooks](docs/explanation/removal-hooks.md)
- [Monitor Kelm with Prometheus and Grafana](docs/reference/metrics.md)
- [Configure notifications with Alertmanager](docs/how-to/configure-notifications.md)

## License

This project is licensed under the terms of the [LICENSE](LICENSE) file.
