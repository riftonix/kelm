# Kelm Documentation

Use this documentation to deploy Kelm, configure managed namespaces, and understand the operator behavior.

## Learning Path

If you are new to Kelm, read the docs in this order:

1. [Getting Started](tutorials/getting-started.md) - deploy Kelm and manage your first namespace.
2. [Configure Managed Namespaces](how-to/configure-managed-namespaces.md) - define TTL, environment grouping, and lifetime extension.
3. [Labels and Annotations](reference/labels-and-annotations.md) - check the exact namespace contract.
4. [Architecture](explanation/architecture.md) - understand watches, resync, grouping, and deletion behavior.
5. [Removal Hooks](explanation/removal-hooks.md) - understand the experimental Job contract, failure behavior, and migration from built-in Zarf cleanup.
6. [Metrics, Health Probes, and Grafana Dashboard](reference/metrics.md) - monitor active environments, TTLs, deletions, hooks, and controller health with Prometheus and Grafana.
7. [Configure Notifications with Alertmanager](how-to/configure-notifications.md) - send alerts for expiring, stuck, or blocked environments via Prometheus or VictoriaMetrics rules.

## Documentation Sections

- [Tutorials](tutorials/getting-started.md): guided first steps.
- How-to guides: [deploy with Helm](how-to/deploy-with-helm.md), [configure managed namespaces](how-to/configure-managed-namespaces.md), [configure notifications](how-to/configure-notifications.md), or [run checks and build with Buildpacks](how-to/develop.md).
- [Reference](reference/labels-and-annotations.md): labels, annotations, [metrics](reference/metrics.md), [Helm values](reference/helm-values.md), and [environment variables](reference/environment-variables.md).
- Explanation: [control loop](explanation/architecture.md), [TTL and environment grouping](explanation/ttl-and-env-grouping.md), [removal hooks](explanation/removal-hooks.md).
