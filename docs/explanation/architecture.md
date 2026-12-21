# Architecture

Kelm groups namespaces labeled `kelm.riftonix.io/managed=true` by `kelm.riftonix.io/env.name`, or tracks them individually as `<namespace>:standalone` when `env.name` is omitted. Each environment has one [expiry time](ttl-and-env-grouping.md).

```mermaid
flowchart TD
    A[Watch managed namespaces] --> B[Group by env.name]
    B --> C[Start one countdown per environment]
    C -->|Namespace changes or resync| B
    C -->|TTL expires| D[Run optional pre-hooks]
    D --> E[Delete target namespaces]
    E -->|Error or timeout| F[Schedule retry]
    F --> D
    E -->|All targets gone| G[Run optional post-hooks]
```

## Watch and Resync

Kelm uses in-cluster credentials when available and falls back to the local kubeconfig.

```mermaid
flowchart LR
    A[Valid watch event] --> B[Reload one group]
    C[Startup or resync] --> D[Reload all groups]
    B --> E{Eligible for removal?}
    D --> E
    E -->|Yes| F[Recalculate countdown]
    E -->|No| G[Report blocking reason]
```

Kelm ignores events for targets it is removing. Invalid TTL metadata does not cancel an existing countdown. A successful resync rebuilds all timers and catches changes missed by the watch.

## Deletion

Kelm deletes namespaces one at a time within each group and checks every five seconds whether each target is gone.

```mermaid
flowchart TD
    A[Request deletion] --> B{Gone within one minute?}
    B -->|Yes| C[Target removed]
    B -->|No| D[Attempt finalization]
    D --> E{Gone within another minute?}
    E -->|Yes| C
    E -->|No| F[Record timeout]
```

`NotFound` counts as success. On timeout or other errors, Kelm skips [post-hooks](removal-hooks.md) and schedules a group retry with `DELETION_RETRY_DELAY`. A resync can replace that timer and retry an expired group sooner.

Independent groups can run concurrently. An in-memory guard prevents overlapping removals of the same group within one process. The chart uses one replica and `Recreate` to keep a single scheduler.
