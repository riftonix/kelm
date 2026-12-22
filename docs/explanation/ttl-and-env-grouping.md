# TTL and Environment Grouping

Managed namespaces with the same `kelm.riftonix.io/env.name` share one countdown. Managed namespaces without `kelm.riftonix.io/env.name` are tracked individually as `<namespace>:standalone` and are never linked with any other namespace, even if another namespace declares `env.name` equal to that namespace name.

Kelm adds the longest `ttl.removal` (defaulting to `DEFAULT_REMOVAL_TTL`, `24h`, for members that omit the annotation) to the latest creation time or `ttl.refreshed-at` across the environment. Those values can come from different namespaces.

```mermaid
flowchart LR
    A["API: updated 10:00, TTL 30m"] --> C["Latest activity: 10:00"]
    B["DB: updated 09:45, TTL 1h"] --> D["Longest TTL: 1h"]
    C --> E["Group expires at 11:00"]
    D --> E
```

Both namespaces existed before 09:45. [Updating either one](../how-to/configure-managed-namespaces.md#extend-an-environment) at 10:15 moves expiry to 11:15. Creating a third member at 10:15 with a 30-minute TTL has the same effect.

Only `kelm.riftonix.io/managed: "true"` is [required](../reference/labels-and-annotations.md#labels). Explicitly empty (`""`) or malformed optional metadata is still invalid: during discovery, Kelm skips invalid members and can still schedule the rest of the group.

Kelm always excludes `kelm` from deletion. If a group containing `kelm` declares hooks, Kelm blocks the entire group.
