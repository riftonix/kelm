# Labels and Annotations

Kelm manages only namespaces that match the required Kelm contract.

## Labels

| Key | Required | Description |
|---|---:|---|
| `kelm.riftonix.io/managed` | yes | Must be set to `"true"` for Kelm to manage the namespace. |
| `kelm.riftonix.io/env.name` | yes | Environment group name. Namespaces with the same value are deleted together. |

## Annotations

| Key | Required | Description |
|---|---:|---|
| `kelm.riftonix.io/ttl.removal` | yes | TTL before environment removal. Uses Go duration syntax such as `30m`, `1h`, or `24h`. |
| `kelm.riftonix.io/ttl.replenishRatio` | yes | Number. Kelm records the group maximum but does not use it to extend TTL. |
| `kelm.riftonix.io/ttl.notificationFactors` | yes | JSON array of numbers, e.g. `[]`. Kelm merges, sorts and deduplicates the factors but sends no notifications. |
| `kelm.riftonix.io/updateTimestamp` | yes | RFC 3339 timestamp, e.g. `2026-05-13T10:00:00Z`. A later update extends the group lifetime. |
| `kelm.riftonix.io/hooks.pre` | no | Nonempty YAML list of experimental Jobs to run before namespace deletion. |
| `kelm.riftonix.io/hooks.post` | no | Nonempty YAML list of experimental Jobs to run after all target namespaces are gone. |

Kelm ignores legacy `zarf.dev` metadata. See [TTL and Environment Grouping](../explanation/ttl-and-env-grouping.md) for the expiry calculation.

## Hook Step Schema

Each entry in a hook list supports only these fields:

| Field | Required | Description |
|---|---:|---|
| `name` | yes | Step name used in diagnostics. Must be unique within its phase. |
| `image` | yes | Concrete container image tag or digest saved by deployment CI. |
| `command` | yes | Nonempty string array containing the container command. |
| `args` | no | String array passed to the command. Omitted, `null`, and empty values are equivalent. |

Steps retain their list order. A phase can be declared on one group member or repeated identically on multiple members. Malformed declarations, unknown fields, duplicate step names, and conflicting declarations block the whole environment before any Job or namespace deletion starts. Fields such as `serviceAccountName`, `securityContext`, or Job namespace overrides are rejected.

Hook annotations contain executable content. Restrict namespace creation and changes to these annotations to trusted deployment identities using cluster RBAC and admission controls. The configured runner ServiceAccount determines the permissions of every hook Pod.

See [Configure Removal Hooks](../how-to/configure-managed-namespaces.md#configure-removal-hooks) for an example and [Removal Hooks](../explanation/removal-hooks.md) for execution behavior.

## Ignored and Protected Namespaces

The controller ignores `default`, `kube-system`, `kube-node-lease` and `kube-public` by default. The Helm chart also excludes `cert-manager`. [Set `IGNORED_NAMESPACES`](../how-to/deploy-with-helm.md#configure-ignored-namespaces) to replace the list.

The `kelm` namespace is always excluded from ordinary deletion targets. A hooked environment containing `kelm` is rejected before target filtering so Kelm cannot partially delete that group.
