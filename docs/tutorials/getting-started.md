# Getting Started

This tutorial deploys Kelm with Helm and configures one managed namespace.

## Prerequisites

- A Kubernetes cluster.
- `kubectl` configured for the target cluster.
- Helm.

## Deploy Kelm

Install the latest stable chart and wait for the controller:

```sh
helm install kelm oci://ghcr.io/riftonix/charts/kelm \
  --namespace kelm --create-namespace --wait
```

## Create a Managed Namespace

Only `kelm.riftonix.io/managed: "true"` is required (which defaults to `DEFAULT_REMOVAL_TTL`, `24h`, counted from namespace creation time as `<namespace>:standalone`). Save this as `namespace.yaml` to also set an explicit environment name, a 30-minute TTL, and an update timestamp. Use a new, disposable namespace: Kelm will delete it and its contents after 30 minutes.

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: app1-test
  labels:
    kelm.riftonix.io/managed: "true"
    kelm.riftonix.io/env.name: "app1-test"
  annotations:
    kelm.riftonix.io/ttl.removal: "30m"
    kelm.riftonix.io/updateTimestamp: "2026-05-13T10:00:00Z"
```

Create it:

```sh
kubectl create -f namespace.yaml
```

## Verify the Operator

Look for `Env 'app1-test' updated` and `RemainingTtl` in the controller logs:

```sh
kubectl logs --namespace kelm deployment/kelm-controller
```

## Extend the Lifetime

Before the timer expires, set `updateTimestamp` to the current UTC time:

```sh
kubectl annotate namespace app1-test \
  kelm.riftonix.io/updateTimestamp="$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
  --overwrite
```

Kelm counts another 30 minutes from the update. For [grouped namespaces](../how-to/configure-managed-namespaces.md#group-multiple-namespaces), one update extends the whole group.
