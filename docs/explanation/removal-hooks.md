# Removal Hooks

Deployment CI can save cleanup commands in `kelm.riftonix.io/hooks.pre` and `kelm.riftonix.io/hooks.post`. Kelm runs them as written, without variable substitution. Hooks are experimental and disabled by default.

## Declaration and Trust Boundary

Declare each phase once per group or repeat identical [steps](../reference/labels-and-annotations.md#hook-step-schema) in the same order. Invalid or conflicting declarations block the group, as do hook annotations while hooks are disabled.

Only trusted identities should create managed namespaces or edit hooks. They can run arbitrary commands as the dedicated runner ServiceAccount in `kelm`. Limit its permissions to cleanup tasks. The chart's optional hook RBAC grants the controller only `create` and `get` on Jobs.

## Execution and Failure Behavior

```mermaid
flowchart TD
    A[Group expires] --> B[Run pre-hooks in order, if any]
    B -->|Success, failure or unknown| C[Delete target namespaces]
    C --> D{All targets gone?}
    D -->|No| E[Schedule a deletion retry]
    E -->|Retry| B
    D -->|Yes| F[Run post-hooks in order, if any]
    F --> G[Finish removal]
```

Each step creates one Job in `kelm` with `restartPolicy: Never`. `HOOKS_RETRIES` sets `backoffLimit` (default `3`). `HOOKS_ACTIVE_DEADLINE_SECONDS` limits the whole Job, including retries (default `1800` seconds).

Kelm polls for `Complete=True` or `Failed=True`. If a step fails or its outcome is uncertain, Kelm logs the result and skips the rest of that phase. It never submits a replacement Job in the same attempt. A failed pre-hook still leads to deletion. A failed post-hook cannot undo it.

## Retries and Restarts

- Make pre-hooks safe to repeat. A deletion retry or restart can run them again. Other groups may run hooks against shared resources concurrently.
- Track required cleanup externally. Kelm keeps progress in memory. Restarting after deletion loses pending post-hooks. A resync after partial deletion also loses hooks declared only on a removed member.
- Wait for removal to finish before reusing namespace names. Deletion and finalization can affect a replacement with the same name.

## Diagnostics

Controller logs identify the environment, phase, step, Job name when available, outcome and failure reason. Kelm omits the full annotation and command arguments.

```sh
kubectl describe job <job-name> --namespace kelm
kubectl logs job/<job-name> --namespace kelm
```

Kelm sets `ttlSecondsAfterFinished: 259200` (three days). Log retention varies by cluster. Kelm provides no built-in alerts or manual retry interface.

For legacy deployments, see [Migrate from Built-in Zarf Cleanup](../how-to/deploy-with-helm.md#migrate-from-built-in-zarf-cleanup) and the [Zarf hook example](../how-to/configure-managed-namespaces.md#configure-removal-hooks).
