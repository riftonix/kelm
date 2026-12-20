# TTL and Environment Grouping

Managed namespaces with the same `kelm.riftonix.io/env.name` share one countdown. Kelm adds the longest `ttl.removal` to the latest creation or `updateTimestamp` across the group. Those values can come from different namespaces.

```mermaid
flowchart LR
    A["API: updated 10:00, TTL 30m"] --> C["Latest activity: 10:00"]
    B["DB: updated 09:45, TTL 1h"] --> D["Longest TTL: 1h"]
    C --> E["Group expires at 11:00"]
    D --> E
```

Both namespaces existed before 09:45. [Updating either one](../how-to/configure-managed-namespaces.md#extend-an-environment) at 10:15 moves expiry to 11:15. Creating a third member at 10:15 with a 30-minute TTL has the same effect.

Each member needs [all required annotations](../reference/labels-and-annotations.md#annotations). `ttl.replenishRatio` and `ttl.notificationFactors` do not affect expiry. During discovery, Kelm skips members with invalid TTL metadata and can still schedule the rest of the group.

Kelm always excludes `kelm` from deletion. If a group containing `kelm` declares hooks, Kelm blocks the entire group.
