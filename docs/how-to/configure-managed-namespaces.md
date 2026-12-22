# Configure Managed Namespaces

Set `kelm.riftonix.io/managed: "true"` on **each** namespace you want Kelm to manage. `kelm.riftonix.io/env.name`, `kelm.riftonix.io/ttl.removal`, and `kelm.riftonix.io/ttl.refreshed-at` are optional when omitted, but explicitly empty (`""`) or malformed values are rejected.

## Manage a Single Namespace

A minimal managed namespace only needs the `managed` label. Kelm tracks it as `preview-app:standalone` using `DEFAULT_REMOVAL_TTL` (default `24h`) counted from the namespace creation timestamp:

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: preview-app
  labels:
    kelm.riftonix.io/managed: "true"
```

Add optional annotations to override the TTL or record an explicit activity timestamp (RFC 3339):

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: preview-app
  labels:
    kelm.riftonix.io/managed: "true"
  annotations:
    kelm.riftonix.io/ttl.removal: "1h"
    kelm.riftonix.io/ttl.refreshed-at: "2026-05-13T10:00:00Z"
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
    kelm.riftonix.io/ttl.refreshed-at: "2026-05-13T10:00:00Z"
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
    kelm.riftonix.io/ttl.refreshed-at: "2026-05-13T09:45:00Z"
```

Both namespaces use the longer TTL (`1h`). See [how Kelm calculates expiry](../explanation/ttl-and-env-grouping.md).

## Extend an Environment

Update one member before removal starts:

```sh
kubectl annotate namespace preview-app-api \
  kelm.riftonix.io/ttl.refreshed-at="$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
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
