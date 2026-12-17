## ADDED Requirements

### Requirement: Optional Helm monitoring CRDs and Grafana sidecar ConfigMap via `nxs-universal-chart`
The repackaged `kelm` chart SHALL keep VictoriaMetrics `VMServiceScrape` (`nuc-victoria-metrics.enabled: false`), Prometheus Operator `ServiceMonitor` (`nuc-kube-prometheus-stack.enabled: false`), and Grafana sidecar dashboard `ConfigMap` (`generic.grafanaDashboard.enabled: false`) disabled by default. When enabled, it SHALL render:
- an `operator.victoriametrics.com/v1beta1` `VMServiceScrape` selecting the `kelm` metrics Service on port `metrics` (`/metrics`) with `honorLabels: true` when `nuc-victoria-metrics.enabled=true`;
- a `monitoring.coreos.com/v1` `ServiceMonitor` selecting the `kelm` metrics Service on port `metrics` (`/metrics`) with `honorLabels: true` when `nuc-kube-prometheus-stack.enabled=true`;
- a `ConfigMap` labeled `grafana_dashboard: "1"` containing `deploy/helm/dashboards/kelm.json` (rendered via `extraDeploy.grafanaDashboard` using `.Files.Get "dashboards/kelm.json"` without breaking Grafana `{{...}}` expressions) when `generic.grafanaDashboard.enabled=true`.

#### Scenario: Default repackaged Helm render omits optional monitoring resources
- **GIVEN** the repackaged chart is rendered with default values
- **WHEN** inspecting the rendered manifests
- **THEN** no `VMServiceScrape`, `ServiceMonitor`, or Grafana dashboard `ConfigMap` is rendered

#### Scenario: Enabling VictoriaMetrics scraping and Grafana dashboard renders both resources
- **GIVEN** the repackaged chart is rendered with `nuc-victoria-metrics.enabled=true` and `generic.grafanaDashboard.enabled=true`
- **WHEN** inspecting the rendered manifests
- **THEN** an `operator.victoriametrics.com/v1beta1` `VMServiceScrape` targeting port `metrics` with `honorLabels: true` and a `ConfigMap` labeled `grafana_dashboard: "1"` containing valid `kelm.json` JSON are rendered

#### Scenario: Enabling Prometheus Operator scraping renders ServiceMonitor with honorLabels
- **GIVEN** the repackaged chart is rendered with `nuc-kube-prometheus-stack.enabled=true`
- **WHEN** inspecting the rendered manifests
- **THEN** a `monitoring.coreos.com/v1` `ServiceMonitor` targeting port `metrics` with `honorLabels: true` is rendered

## MODIFIED Requirements

### Requirement: Helm health probes and metrics Service
The `deploy/helm/values.yaml` overlay for `nxs-universal-chart:3.2.5` SHALL configure `deployments.controller` with `livenessProbe` (`/healthz`) and `readinessProbe` (`/readyz`) on container port `health` (`8081`), container port `metrics` (`9090`), map-based `env` defaults (`HEALTH_ADDR=":8081"`, `METRICS_ENABLED="true"`, `METRICS_ADDR=":9090"`, `METRICS_PER_ENV_ENABLED="true"`), and a `services.metrics` `ClusterIP` Service exposing port `metrics` (`9090`).

#### Scenario: Default repackaged Helm render includes probes and metrics Service
- **GIVEN** the repackaged chart is rendered with default values
- **WHEN** inspecting the rendered manifests
- **THEN** the `Deployment` defines `livenessProbe` (`/healthz`) and `readinessProbe` (`/readyz`) on port `health` (`8081`), exposes port `metrics` (`9090`), and renders a `Service` targeting port `metrics`

#### Scenario: Disabling metrics Service and listener preserves health probes
- **GIVEN** the repackaged chart is rendered with `services.metrics.disabled=true` and `deployments.controller.containers.kelm.env.METRICS_ENABLED="false"`
- **WHEN** inspecting the rendered manifests
- **THEN** the `Deployment` retains `livenessProbe` and `readinessProbe` on port `health` (`8081`) and sets `METRICS_ENABLED="false"`, while no metrics `Service` is rendered

### Requirement: Single-screen 16:9 Grafana dashboard
The repository SHALL ship a valid 16:9 Grafana dashboard JSON at `deploy/helm/dashboards/kelm.json` with a KPI stat strip, a live environments table (TTL, hooks, and PromQL-joined CPU/RAM via `kelm_environment_namespace_info`), deletion and hook health charts, and a collapsed controller internals row. All queries SHALL support multi-cluster filtering via a `cluster` variable (`All` / `.*` by default) while staying compatible with single-cluster metrics.

#### Scenario: Dashboard JSON is valid and references exported Kelm metrics
- **GIVEN** `deploy/helm/dashboards/kelm.json` is parsed as JSON
- **WHEN** validating its structure and PromQL targets
- **THEN** the JSON is valid, includes `datasource`, `cluster`, `namespace`, and `env` template variables, filters metric selectors with `cluster=~"$cluster"`, joins resource queries via `kelm_environment_namespace_info` with `on(cluster, namespace) group_left(env)`, joins runtime queries with `on(cluster, job, instance)`, and marks the controller internals row as collapsed

## REMOVED Requirements

### Requirement: Optional Helm ServiceMonitor and Grafana sidecar ConfigMap
**Reason**: Superseded by `Optional Helm monitoring CRDs and Grafana sidecar ConfigMap via nxs-universal-chart`, which provides both `VMServiceScrape` and `ServiceMonitor` via `nxs-universal-chart` subcharts and loads `kelm.json` via `extraDeploy`.
**Migration**: Replace `metrics.serviceMonitor.*` with `nuc-kube-prometheus-stack.*` (or `nuc-victoria-metrics.*`) and `metrics.grafanaDashboard.*` with `generic.grafanaDashboard.*` when upgrading to chart `0.3.0`.
