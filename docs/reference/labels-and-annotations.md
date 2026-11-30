# Labels and Annotations

Kelm manages only namespaces that match the required Kelm contract.

## Labels

| Key | Required | Description |
|---|---:|---|
| `kelm.riftonix.io/managed` | yes | Must be set to `"true"` for Kelm to manage the namespace. |
| `kelm.riftonix.io/env.name` | yes | Environment group name. Namespaces with the same value are deleted together. |

Legacy `zarf.dev` labels do not select a special removal route in Kelm 0.2.0.

## Annotations

| Key | Required | Description |
|---|---:|---|
| `kelm.riftonix.io/ttl.removal` | yes | TTL before environment removal. Uses Go duration syntax such as `30m`, `1h`, or `24h`. |
| `kelm.riftonix.io/ttl.replenishRatio` | yes | Ratio used by Kelm when calculating replenishment behavior. Kelm stores the maximum value across the environment group. |
| `kelm.riftonix.io/ttl.notificationFactors` | yes | JSON array of notification factors. The current operator parses and stores the values, but notification delivery is not implemented. |
| `kelm.riftonix.io/updateTimestamp` | yes | Creation or update timestamp used to extend the environment lifetime. |
| `kelm.riftonix.io/hooks.pre` | no | Nonempty YAML list of experimental Jobs to run before namespace deletion. |
| `kelm.riftonix.io/hooks.post` | no | Nonempty YAML list of experimental Jobs to run after all target namespaces are gone. |

Legacy `zarf.dev/package.name` metadata is ignored without a removal hook declaration.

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

By default Kelm ignores:

- `default`
- `kube-system`
- `kube-node-lease`
- `kube-public`

Set `IGNORED_NAMESPACES` to override the list.

The `kelm` namespace is always excluded from ordinary deletion targets. A hooked environment containing `kelm` is rejected before target filtering so Kelm cannot partially delete that group.
