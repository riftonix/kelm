# Helm Values

## Image

| Value | Default | Description |
|---|---|---|
| `image.registry` | `ghcr.io` | Container registry. |
| `image.repository` | `riftonix/kelm` | Image repository. |
| `image.pullPolicy` | `IfNotPresent` | Kubernetes image pull policy. |
| `image.tag` | `0.2.0` | Image tag. |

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
