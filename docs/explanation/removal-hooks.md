# Removal Hooks

Removal hooks are an experimental Kelm 0.2.0 feature. They let deployment CI save version-specific commands with an environment so later cleanup does not depend on the controller's current tool integrations.

Hooks are best effort. Kelm does not persist removal progress, provide a configurable failure policy, or interpret tool-specific output.

## Declaration and Trust Boundary

The optional `kelm.riftonix.io/hooks.pre` and `kelm.riftonix.io/hooks.post` annotations contain nonempty YAML lists. Each step has a unique `name` within its phase, an `image`, and a nonempty `command`; `args` is optional. Kelm executes the saved strings without template substitution or variable resolution.

Only the four step fields are accepted. A declaration cannot select a namespace, ServiceAccount, Pod security context, or other Job settings. Jobs always run in `kelm` with the operator-provided runner ServiceAccount.

This restricted schema does not make hook authors harmless. They still choose executable images and commands, so the runner's identity is effectively available to anyone who can change these annotations. Cluster policy must restrict namespace creation and hook annotation writes to trusted deployment identities. Keep runner permissions separate from the controller and limited to the required cleanup operations.

A phase declared on one member applies once to the whole environment. Identical repeated declarations are accepted, including declarations that differ only by omitted versus empty `args`. Different steps, changed step order, duplicate names, malformed YAML, and unknown fields block the whole group before any Job or deletion starts.

See [Hook Step Schema](../reference/labels-and-annotations.md#hook-step-schema) and the [Zarf hook example](../how-to/configure-managed-namespaces.md#configure-removal-hooks).

## Execution and Failure Behavior

Each step creates one Kubernetes Job with:

- `restartPolicy: Never`.
- A `backoffLimit` from `hooks.retries`, which defaults to `3`.
- An `activeDeadlineSeconds` from `hooks.activeDeadlineSeconds`, which defaults to `1800` for the whole Job including retries.
- `ttlSecondsAfterFinished: 259200`, which asks Kubernetes to clean up the Job three days after completion.

Kelm polls the returned Job name for `Complete=True` or `Failed=True` with a bounded context. It creates no replacement for an ambiguous submission or an unreadable result within that attempt.

The removal sequence is:

1. Run pre-removal steps in list order.
2. Run the existing namespace deletion helper for all targets.
3. If every target is gone, run post-removal steps in list order.

After terminal failure or an uncertain outcome, Kelm logs the outcome and skips the remaining steps in that phase. A failed pre-removal phase still proceeds to namespace deletion. If any namespace needs another deletion attempt, post-removal steps do not run and the retry starts again with pre-removal. A failed post-removal phase cannot restore namespaces that are already gone.

Kelm logs the environment, phase, step, Job name when known, outcome, and reason. It does not log the full annotation body or command arguments. While Jobs and Pods remain available, inspect their status and logs in `kelm`, for example:

```sh
kubectl describe job <job-name> --namespace kelm
kubectl logs job/<job-name> --namespace kelm
```

Actual log availability depends on Kubernetes Job cleanup and cluster log retention. Kelm 0.2.0 does not provide alerts or a separate retry interface for terminal hook failures.

## Concurrency and Name Reuse

Different environment groups can execute hooks and deletion concurrently. Only callbacks for the same group are prevented from overlapping within one controller process. Registry pruning or other shared-resource hooks must tolerate concurrent invocation by separate groups and by deployment workflows.

Namespace deletion and finalization target names, not unique historical instances. Reusing a namespace name during cleanup can cause deletion or finalizer changes to affect its replacement. Deployment automation must not recreate a target name until its environment removal has finished.

## Retry, Resync, and Restart Limitations

Hook commands must tolerate repetition. A namespace deletion retry runs the callback from the beginning and repeats pre-removal steps. A controller restart can do the same when the remaining namespaces still declare those steps.

Pending post-removal work is not durable:

- After target namespaces are gone, a controller restart cannot reconstruct or resume their post-removal plan.
- Without a restart, resync after partial deletion rebuilds the plan from remaining namespaces. If the only member declaring a post-removal phase has disappeared, that phase is lost and the remaining targets are still deleted.

Do not use a post-removal hook as the only record of required cleanup. The deployment system must be able to detect and recover an incomplete external cleanup workflow.

## Migration from Built-in Zarf Cleanup

Kelm 0.2.0 no longer runs Zarf through its Go API, prunes the registry itself, reads Zarf package state, or grants broad Zarf-specific controller permissions. Legacy `zarf.dev/agent` and `zarf.dev/package.name` metadata is ignored.

To preserve Zarf cleanup, save a concrete `zarf package remove` command as a pre-removal hook and any required `zarf tools registry prune` command as a post-removal hook. Match the image and package arguments to the deployment, and make already-removed packages count as success through a version-specific wrapper if necessary.

In-place upgrade from an older operator is unsupported. Uninstall the old operator before installing 0.2.0, and add hooks to existing environments before starting the new controller. Follow [Migrate to 0.2.0](../how-to/deploy-with-helm.md#migrate-to-020).
