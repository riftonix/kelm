# Kelm

**Kelm** is a Kubernetes operator that deletes temporary test and preview environments when their time to live (TTL) expires.

![Kelm dashboard in Grafana](https://github.com/user-attachments/assets/f3fb97af-6279-4415-b693-80a00843a4da)

## Features

- **Namespace grouping:** Share one countdown across multiple namespaces using labels and annotations.
- **Kubernetes watch:** Kelm reacts to namespace changes and periodically resyncs timers with the cluster.
- **Removal hooks** *(experimental):* Run Kubernetes Jobs before and after cleanup.
- **Observability:** Track environments and removals with Prometheus metrics and the bundled Grafana dashboard.

## Getting Started

Install the latest release:

```sh
helm install kelm oci://ghcr.io/riftonix/charts/kelm -n kelm --create-namespace --wait
```

Create a managed namespace with a 15-second TTL:

```sh
kubectl create -f - <<EOF
apiVersion: v1
kind: Namespace
metadata:
  name: kelm-demo
  labels:
    kelm.riftonix.io/managed: "true"
    kelm.riftonix.io/env.name: "kelm-demo"
  annotations:
    kelm.riftonix.io/ttl.removal: "15s"
    kelm.riftonix.io/ttl.replenishRatio: "0.75"
    kelm.riftonix.io/ttl.notificationFactors: "[]"
    kelm.riftonix.io/updateTimestamp: "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
EOF
```

Wait for Kelm to delete the namespace:

```sh
kubectl wait --for=delete namespace/kelm-demo --timeout=5m
```

## Namespace Configuration

Set the [required labels and annotations](docs/reference/labels-and-annotations.md) on each namespace. Use the same `kelm.riftonix.io/env.name` to group them into one environment.

To [extend the whole environment](docs/how-to/configure-managed-namespaces.md#extend-an-environment), set `kelm.riftonix.io/updateTimestamp` on one member to the current time in RFC 3339 format before the TTL expires.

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

- [Deploy with Helm](docs/how-to/deploy-with-helm.md)
- [Configure managed namespaces](docs/how-to/configure-managed-namespaces.md)
- [Run removal hooks](docs/explanation/removal-hooks.md)
- [Monitor Kelm with Prometheus and Grafana](docs/reference/metrics.md)
- [All documentation](docs/README.md)

## License

This project is licensed under the terms of the [LICENSE](LICENSE) file.
