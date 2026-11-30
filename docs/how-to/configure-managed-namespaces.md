# Configure Managed Namespaces

Use labels and annotations to opt a namespace into Kelm management.

## Manage a Single Namespace

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: preview-app
  labels:
    kelm.riftonix.io/managed: "true"
    kelm.riftonix.io/env.name: "preview-app"
  annotations:
    kelm.riftonix.io/ttl.removal: "1h"
    kelm.riftonix.io/ttl.replenishRatio: "0.75"
    kelm.riftonix.io/ttl.notificationFactors: "[0.5,0.8,0.9]"
    kelm.riftonix.io/updateTimestamp: "2026-05-13T10:00:00Z"
```

## Group Multiple Namespaces

Set the same `kelm.riftonix.io/env.name` on every namespace that belongs to the same ephemeral environment:

```yaml
metadata:
  name: preview-app-api
  labels:
    kelm.riftonix.io/managed: "true"
    kelm.riftonix.io/env.name: "preview-app"
```

```yaml
metadata:
  name: preview-app-db
  labels:
    kelm.riftonix.io/managed: "true"
    kelm.riftonix.io/env.name: "preview-app"
```

Kelm deletes all namespaces in the group together.

## Extend an Environment

Update the timestamp on one or more namespaces in the group:

```sh
kubectl annotate namespace preview-app-api \
  kelm.riftonix.io/updateTimestamp="$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
  --overwrite
```

Kelm uses the maximum `updateTimestamp` across the environment group.

## Configure Removal Hooks

Removal hooks are experimental and disabled by default. First [enable hooks and configure a runner](deploy-with-helm.md#enable-removal-hooks). Then add `kelm.riftonix.io/hooks.pre`, `kelm.riftonix.io/hooks.post`, or both to a managed namespace.

The following example preserves Zarf cleanup for `preview-app`. Deployment CI must select the concrete image version and package arguments when it writes the annotations:

```yaml
metadata:
  annotations:
    kelm.riftonix.io/hooks.pre: |
      - name: zarf-remove
        image: ghcr.io/zarf-dev/zarf/agent:v1.0.1
        command: ["/zarf"]
        args: ["package", "remove", "preview-app", "--confirm"]
    kelm.riftonix.io/hooks.post: |
      - name: zarf-prune
        image: ghcr.io/zarf-dev/zarf/agent:v1.0.1
        command: ["/zarf"]
        args: ["tools", "registry", "prune", "--confirm"]
```

Use the image version or digest that matches the deployed package. Add `--namespace` to `zarf package remove` only when the package was deployed with that override. The Zarf agent image is distroless; if cleanup requires a shell or other utilities, supply a compatible runner image and command instead.

A phase declared on one member applies once to the whole group. Repeating it on other members is allowed only when the decoded steps are identical, including their order. Kelm rejects unknown fields and conflicting or malformed declarations without deleting any group member.

Pre-removal commands run in list order before the existing namespace deletion path. Post-removal commands run only after every target namespace is gone. A failed or uncertain step skips the rest of its phase; pre-removal failure still proceeds to namespace deletion. A namespace deletion retry repeats pre-removal steps, and a restart or resync can lose pending post-removal steps. Commands must therefore be retry-safe and repeat-safe.

These annotations execute images and commands with the configured runner's permissions. Use RBAC and admission controls to ensure only trusted deployment identities can create managed namespaces or modify hook annotations, and use a dedicated runner ServiceAccount rather than the controller identity.

See [Hook Step Schema](../reference/labels-and-annotations.md#hook-step-schema) for the exact fields and [Removal Hooks](../explanation/removal-hooks.md) for operational limitations.

