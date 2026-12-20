# Configure Managed Namespaces

Set both labels and all four required annotations on **each** namespace. Use an RFC 3339 timestamp for `updateTimestamp`.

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

Use the same `kelm.riftonix.io/env.name` to share one countdown:

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: preview-app-api
  labels:
    kelm.riftonix.io/managed: "true"
    kelm.riftonix.io/env.name: "preview-app"
  annotations:
    kelm.riftonix.io/ttl.removal: "30m"
    kelm.riftonix.io/ttl.replenishRatio: "0.75"
    kelm.riftonix.io/ttl.notificationFactors: "[]"
    kelm.riftonix.io/updateTimestamp: "2026-05-13T10:00:00Z"
---
apiVersion: v1
kind: Namespace
metadata:
  name: preview-app-db
  labels:
    kelm.riftonix.io/managed: "true"
    kelm.riftonix.io/env.name: "preview-app"
  annotations:
    kelm.riftonix.io/ttl.removal: "1h"
    kelm.riftonix.io/ttl.replenishRatio: "0.75"
    kelm.riftonix.io/ttl.notificationFactors: "[]"
    kelm.riftonix.io/updateTimestamp: "2026-05-13T09:45:00Z"
```

Both namespaces use the longer TTL (`1h`). See [how Kelm calculates expiry](../explanation/ttl-and-env-grouping.md).

## Extend an Environment

Update one member before removal starts:

```sh
kubectl annotate namespace preview-app-api \
  kelm.riftonix.io/updateTimestamp="$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
  --overwrite
```

## Configure Removal Hooks

Removal hooks are experimental and disabled by default. First [enable hooks and configure a runner](deploy-with-helm.md#enable-removal-hooks). Then add `kelm.riftonix.io/hooks.pre`, `kelm.riftonix.io/hooks.post`, or both to a managed namespace.

For Zarf cleanup, have CI replace `<tag>` with the tag used for deployment and set the package name. Kelm runs the saved commands literally.

```yaml
metadata:
  annotations:
    kelm.riftonix.io/hooks.pre: |
      - name: zarf-remove
        image: ghcr.io/zarf-dev/zarf/agent:<tag>
        command: ["/zarf"]
        args: ["package", "remove", "preview-app", "--confirm"]
    kelm.riftonix.io/hooks.post: |
      - name: zarf-prune
        image: ghcr.io/zarf-dev/zarf/agent:<tag>
        command: ["/zarf"]
        args: ["tools", "registry", "prune", "--confirm"]
```

Add `--namespace` only if deployment used that override. If needed, use a wrapper that treats an already removed package as success. The distroless agent image has no shell.

Declare each phase on one member or repeat it identically. Malformed or conflicting hooks block the group. Restrict annotation writes to trusted identities: they can run commands with the runner's permissions.

Make commands safe to repeat. A failed pre-hook still allows deletion, and pending post-hooks can be lost. See the [step schema](../reference/labels-and-annotations.md#hook-step-schema) and [execution flow](../explanation/removal-hooks.md).
