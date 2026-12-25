# Configure Notifications with Alertmanager

Kelm does not ship a built-in notification sender. Instead, you can send notifications to Slack, Telegram, email, or webhooks by evaluating Prometheus or VictoriaMetrics alert rules against Kelm's `/metrics` endpoint and routing alerts through Alertmanager.

```mermaid
flowchart LR
    A["Kelm (/metrics)"] --> B["Prometheus / VictoriaMetrics (Alert Rules)"]
    B --> C["Alertmanager (Routing & Receivers)"]
    C --> D["Slack / Telegram / Email / Webhook"]
```

## Prerequisites

- Kelm metrics enabled (`METRICS_ENABLED=true` and `METRICS_PER_ENV_ENABLED=true`, both enabled by default).
- Scraping configured with `honorLabels: true` using [VictoriaMetrics `VMServiceScrape` or Prometheus Operator `ServiceMonitor`](deploy-with-helm.md#configure-metrics-probes-and-grafana-dashboard).
- Prometheus with Alertmanager, or VictoriaMetrics (`vmalert`) with Alertmanager.

## 1. Create Alerting Rules

Apply a `PrometheusRule` covering the most common notification scenarios:

- **Expiring soon:** warns 1 hour before TTL expiry (skipping environments whose total TTL is 1 hour or shorter to avoid immediate noise).
- **Deletion stuck:** alerts when an environment remains active past its expiry time.
- **Blocked environment:** alerts when invalid annotations, hook errors, or disabled hooks block removal.
- **Deletion or hook failures:** alerts when namespace deletions time out/error or removal hook Jobs fail.

```yaml
apiVersion: monitoring.coreos.com/v1
kind: PrometheusRule
metadata:
  name: kelm-notifications
  namespace: monitoring
spec:
  groups:
    - name: kelm.notifications
      interval: 30s
      rules:
        - alert: KelmEnvironmentExpiringSoon
          expr: |
            (kelm_environment_expiration_timestamp_seconds - time()) < 3600
            and
            (kelm_environment_expiration_timestamp_seconds - time()) > 0
            and
            kelm_environment_ttl_seconds > 3600
          for: 1m
          labels:
            severity: info
            source: kelm
          annotations:
            summary: "Environment {{ $labels.env }} expires in less than 1h"
            description: "Environment {{ $labels.env }} will be removed in {{ $value | humanizeDuration }}. Update kelm.riftonix.io/ttl.refreshed-at to extend it."

        - alert: KelmEnvironmentDeletionStuck
          expr: (kelm_environment_expiration_timestamp_seconds - time()) < 0
          for: 15m
          labels:
            severity: warning
            source: kelm
          annotations:
            summary: "Environment {{ $labels.env }} deletion is stuck"
            description: "Environment {{ $labels.env }} passed its TTL expiration more than 15m ago and has not finished deleting."

        - alert: KelmEnvironmentBlocked
          expr: kelm_blocked_environment_info == 1
          for: 5m
          labels:
            severity: warning
            source: kelm
          annotations:
            summary: "Environment {{ $labels.env }} is blocked ({{ $labels.reason }})"
            description: "Namespace {{ $labels.namespace }} in environment {{ $labels.env }} cannot be scheduled for removal: {{ $labels.reason }}."

        - alert: KelmNamespaceDeletionFailed
          expr: increase(kelm_namespace_deletions_total{state=~"timeout|error"}[15m]) > 0
          labels:
            severity: warning
            source: kelm
          annotations:
            summary: "Kelm failed to delete one or more namespaces"
            description: "Namespace deletion recorded timeout or error outcomes in the last 15m. Check kelm-controller logs."

        - alert: KelmHookExecutionFailed
          expr: increase(kelm_hook_executions_total{outcome=~"failed|unknown"}[15m]) > 0
          labels:
            severity: warning
            source: kelm
          annotations:
            summary: "Kelm removal hook failed ({{ $labels.phase }})"
            description: "A {{ $labels.phase }}-removal hook finished with outcome {{ $labels.outcome }} in the last 15m. Check kelm-controller logs and hook Jobs."
```

For VictoriaMetrics, keep the same `spec.groups` block and change the header to `apiVersion: operator.victoriametrics.com/v1beta1` and `kind: VMRule`.

## 2. Configure Alertmanager Routing

Route Kelm alerts to your notification channel in Alertmanager. Grouping by `alertname` and `env` keeps messages scoped to a single environment, and `send_resolved: false` on expiry warnings avoids sending a misleading "resolved" message when the environment is deleted:

```yaml
route:
  routes:
    - matchers:
        - source="kelm"
        - alertname="KelmEnvironmentExpiringSoon"
      group_by: ["alertname", "env"]
      group_wait: 30s
      repeat_interval: 2h
      receiver: kelm-notifications-no-resolve
    - matchers:
        - source="kelm"
      group_by: ["alertname", "env", "reason"]
      group_wait: 30s
      repeat_interval: 4h
      receiver: kelm-notifications

receivers:
  - name: kelm-notifications-no-resolve
    slack_configs:
      - channel: "#preview-envs"
        send_resolved: false
        title: "{{ .CommonAnnotations.summary }}"
        text: "{{ .CommonAnnotations.description }}"
  - name: kelm-notifications
    slack_configs:
      - channel: "#preview-envs"
        send_resolved: true
        title: "{{ .CommonAnnotations.summary }}"
        text: "{{ .CommonAnnotations.description }}"
```

Replace `slack_configs` with any Alertmanager receiver (`telegram_configs`, `email_configs`, `webhook_configs`, and others).

## 3. Route by Team or Owner Label (Optional)

Kelm does not export custom namespace labels directly on its metrics. If `kube-state-metrics` runs in your cluster with namespace labels exposed (for example, `--metric-labels-allowlist=namespaces=[team]`), join `kelm_environment_namespace_info` with `kube_namespace_labels` to attach `label_team` to the alert:

```promql
(
  max by (env) (kelm_environment_expiration_timestamp_seconds - time()) < 3600
  and
  max by (env) (kelm_environment_expiration_timestamp_seconds - time()) > 0
  and
  max by (env) (kelm_environment_ttl_seconds) > 3600
)
* on(env) group_right()
max by (env, label_team) (
  kelm_environment_namespace_info
  * on(namespace) group_left(label_team)
  kube_namespace_labels
)
```

In multi-cluster setups, preserve `cluster` in `by (cluster, env)` and match `on(cluster, namespace)` and `on(cluster, env)`. Then add Alertmanager child routes matching `label_team="platform"`, `label_team="payments"`, and so on.

## Limitations and Alternatives

- **No exact post-deletion event in metrics:** Layer B metrics (`kelm_environment_*`) disappear as soon as an environment is removed, and Layer A counters (`kelm_environment_removals_total`) intentionally omit `env` and `namespace` labels to keep cardinality bounded. Alertmanager therefore works best for pre-expiration warnings, stuck removals, blocked environments, and controller errors.
- **Exact deletion webhooks:** If you need a one-shot webhook call right before or after namespace deletion, use [removal hooks](../explanation/removal-hooks.md) (`kelm.riftonix.io/hooks.pre` and `kelm.riftonix.io/hooks.post`).
- **Per-environment metrics required:** If you disable Layer B with `METRICS_PER_ENV_ENABLED=false`, only cluster-wide operational alerts (`KelmNamespaceDeletionFailed`, `KelmHookExecutionFailed`) remain available. See the [metrics reference](../reference/metrics.md) for all exported series.
