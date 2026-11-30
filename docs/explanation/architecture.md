# Architecture

Kelm is a Kubernetes operator for lifecycle management of ephemeral namespace groups.

## Control Loop

At startup Kelm creates a Kubernetes client from in-cluster configuration. If that fails, it falls back to the local kubeconfig file for development.

Kelm then lists namespaces with:

```text
kelm.riftonix.io/managed=true
```

Each valid namespace is converted into an environment part. Parts with the same `kelm.riftonix.io/env.name` are merged into one environment group.

## Environment Grouping

An environment group can contain one or more namespaces. Kelm derives group-level values from the namespace set:

- TTL is the maximum `kelm.riftonix.io/ttl.removal` value.
- Replenish ratio is the maximum `kelm.riftonix.io/ttl.replenishRatio` value.
- Creation timestamp is the latest namespace creation timestamp.
- Update timestamp is the latest `kelm.riftonix.io/updateTimestamp` value.
- Notification factors are merged, sorted, and deduplicated.
- Removal hooks are decoded from all members and must be identical when repeated.

The countdown is started for the environment group, not for each namespace independently. Removal expiry uses the later of the group's creation and update timestamps plus the maximum removal TTL.

Malformed or conflicting hook declarations block the entire group. Hook annotations on a group are also blocked while hooks are disabled. Ordinary groups exclude the protected `kelm` namespace; a hooked group containing `kelm` is rejected before target filtering.

## Watch and Resync

Kelm watches namespace events filtered by `kelm.riftonix.io/managed=true`.

When a namespace event arrives, Kelm cancels the existing countdown for that environment group, reads the current namespace state for the group, and starts a new countdown.

Kelm also runs a periodic resync. The resync cancels all countdowns, reads all managed namespaces again, and recreates countdowns from current cluster state. An in-memory per-group guard prevents the new timer from starting a callback that overlaps an active removal. Different groups do not share this execution lock and can proceed concurrently.

Resync rebuilds hook plans only from declarations that still exist. If partial deletion removed the only member declaring a post-removal phase, a resync before the deletion retry does not restore that phase.

## Deletion

When a countdown expires, Kelm runs the following sequence:

1. Execute pre-removal hook Jobs in declaration order when a plan is present.
2. Force-delete every target namespace through the existing namespace deletion helper, including its finalizer-removal fallback.
3. If deletion times out or returns an error, schedule another countdown using `RETRY_DELAY` and skip post-removal hooks.
4. After all targets are gone, execute post-removal hook Jobs in declaration order.

Namespaces currently being deleted are tracked in memory so watch events from operator-driven deletion do not immediately restart countdowns. A retry invokes the callback from the beginning and can repeat pre-removal hooks.

A failed or uncertain hook skips the rest of its phase. Pre-removal failure does not block namespace deletion. Post-removal failure is logged after the environment is already gone.

## Removal Hook State

Hook Jobs run in `kelm` with a dedicated runner ServiceAccount. The controller has only Job `create` and `get` permissions there. Job progress is not persisted by Kelm, and the chart runs one controller replica with `Recreate` to avoid two active in-memory schedulers.

After a controller restart, Kelm builds new plans from namespaces that still exist. It does not restore pending post-removal work after the target namespaces are gone. Previously executed pre-removal commands can run again.

See [Removal Hooks](removal-hooks.md) for failure diagnostics and operational risks.
