# Environment Variables

Kelm reads runtime configuration from environment variables. The Helm chart maps chart values to these variables.

| Variable | Default | Description |
|---|---|---|
| `IGNORED_NAMESPACES` | `default,kube-system,kube-node-lease,kube-public` | Comma-separated list of namespaces Kelm must ignore. Empty values fall back to defaults. |
| `HOOKS_ENABLED` | `false` | Enables experimental removal hooks when set to `true`. |
| `HOOKS_SERVICE_ACCOUNT_NAME` | `""` | Existing runner ServiceAccount in `kelm`. Required when hooks are enabled. |
| `HOOKS_RETRIES` | `3` | Retry budget for each hook Job. Must be a nonnegative integer. |
| `HOOKS_ACTIVE_DEADLINE_SECONDS` | `1800` | Deadline for each entire hook Job, including retries. Must be a positive integer. |
| `RETRY_DELAY` | `1h` | Delay before retrying a failed namespace deletion. Must be a positive Go duration. |
| `WATCH_RETRY_DELAY` | `10s` | Delay before reconnecting a failed or closed Kubernetes namespace watch. Must be a positive Go duration. |
| `RESYNC_INTERVAL` | `5m` | Interval for periodic resync of managed namespaces. Must be a positive Go duration. |

Invalid duration values are logged and replaced with defaults. Invalid hook retries or deadlines reject controller startup. An empty runner ServiceAccount also rejects startup when hooks are enabled.
