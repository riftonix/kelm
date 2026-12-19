# Kelm

**Kelm** is a Kubernetes operator for automated lifecycle management of namespaces. It monitors namespaces labeled as managed, applies time-to-live (TTL) policies, and automatically deletes or notifies about namespaces when their TTL expires. The operator is designed for ephemeral environments, such as test or preview environments, to ensure resources are cleaned up efficiently.

![Kelm dashboard in Grafana](https://github.com/user-attachments/assets/f3fb97af-6279-4415-b693-80a00843a4da)

## Features

- **Automatic Namespace Cleanup:** Deletes managed namespaces after a configurable TTL.
- **Namespace group support (enviroments):** Easily manage ttl, when your app need more than 1 namespace
- **Webooks support:** No constant polling, kelm reacts only to webhooks
- **Kubernetes Native:** Integrates with Kubernetes using standard labels and annotations.
- **Removal hooks** *(experimental):* Run deployment-defined Kubernetes Jobs before and after environment removal.
- **Observability:** Exposes Prometheus-compatible metrics for scraping.

## Getting Started

Install the latest release:

```sh
helm install kelm oci://ghcr.io/riftonix/charts/kelm -n kelm --create-namespace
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

## How It Works

1. The operator watches for namespaces labeled as managed.
2. For each namespace group (environment), it starts a countdown from the later of the group's latest creation and update timestamps plus the maximum removal TTL.
3. When TTL expires, Kelm runs any enabled pre-removal Jobs, force-deletes the target namespaces, and runs post-removal Jobs after all targets are gone.
4. The operator continuously watches for changes and recalculates timers as needed.

## Development

- [RiftOniX contributing guide](https://github.com/riftonix/.github/blob/master/CONTRIBUTING.md)
- [Run checks and build with Buildpacks](docs/how-to/develop.md)

## Documentation

[`docs/`](docs/README.md)

## License

This project is licensed under the terms of the [LICENSE](LICENSE) file.
