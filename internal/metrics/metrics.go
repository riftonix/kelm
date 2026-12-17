package metrics

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const (
	RemovalResultSuccess        = "success"
	RemovalResultRetryScheduled = "retry_scheduled"
	RemovalResultBlocked        = "blocked"

	HookPhasePre  = "pre"
	HookPhasePost = "post"

	HookOutcomeComplete = "complete"
	HookOutcomeFailed   = "failed"
	HookOutcomeUnknown  = "unknown"

	ResyncResultSuccess = "success"
	ResyncResultError   = "error"

	BlockedReasonInvalidAnnotations = "invalid_annotations"
	BlockedReasonInvalidHooks       = "invalid_hooks"
	BlockedReasonHooksDisabled      = "hooks_disabled"
	BlockedReasonProtectedNamespace = "protected_namespace"
	BlockedReasonNoTargets          = "no_targets"
)

var (
	namespaceDeletionBuckets = []float64{0.5, 1, 2, 5, 10, 20, 30, 60, 120}
	hookDurationBuckets      = []float64{1, 5, 15, 30, 60, 120, 300, 600, 1800}
	resyncDurationBuckets    = []float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30}
)

// Options configures a Metrics instance.
type Options struct {
	Version       string
	HooksEnabled  bool
	PerEnvEnabled bool
}

// Metrics holds the dedicated Prometheus registry, Layer A instruments, and
// the pull-based live snapshot collector. All recording and snapshot mutation
// methods are nil-safe so disabled-metrics mode and unit tests require no guards.
type Metrics struct {
	registry  *prometheus.Registry
	collector *snapshotCollector

	buildInfo                *prometheus.GaugeVec
	activeRemovals           prometheus.Gauge
	environmentRemovalsTotal *prometheus.CounterVec
	namespaceDeletionsTotal  *prometheus.CounterVec
	namespaceDeletionDurSec  *prometheus.HistogramVec
	hookExecutionsTotal      *prometheus.CounterVec
	hookDurationSec          *prometheus.HistogramVec
	watchEventsTotal         *prometheus.CounterVec
	watchReconnectsTotal     prometheus.Counter
	resyncRunsTotal          *prometheus.CounterVec
	resyncDurationSec        prometheus.Histogram
	lastResyncTimestampSec   prometheus.Gauge
}

// New creates a Metrics instance backed by a dedicated Prometheus registry.
func New(opts Options) *Metrics {
	reg := prometheus.NewRegistry()

	collector := newSnapshotCollector(opts.PerEnvEnabled)

	m := &Metrics{
		registry:  reg,
		collector: collector,
		buildInfo: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "kelm_build_info",
			Help: "Build and runtime configuration information for the Kelm controller.",
		}, []string{"version", "hooks_enabled"}),
		activeRemovals: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "kelm_active_removals",
			Help: "Number of environment removals currently in progress.",
		}),
		environmentRemovalsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "kelm_environment_removals_total",
			Help: "Total number of environment removal attempts by result.",
		}, []string{"result"}),
		namespaceDeletionsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "kelm_namespace_deletions_total",
			Help: "Total number of namespace deletion attempts by resulting state.",
		}, []string{"state"}),
		namespaceDeletionDurSec: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "kelm_namespace_deletion_duration_seconds",
			Help:    "Duration of namespace deletion attempts in seconds by resulting state.",
			Buckets: namespaceDeletionBuckets,
		}, []string{"state"}),
		hookExecutionsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "kelm_hook_executions_total",
			Help: "Total number of removal hook executions by phase and outcome.",
		}, []string{"phase", "outcome"}),
		hookDurationSec: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "kelm_hook_duration_seconds",
			Help:    "Duration of removal hook step executions in seconds by phase.",
			Buckets: hookDurationBuckets,
		}, []string{"phase"}),
		watchEventsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "kelm_watch_events_total",
			Help: "Total number of Kubernetes namespace watch events received by event type.",
		}, []string{"type"}),
		watchReconnectsTotal: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "kelm_watch_reconnects_total",
			Help: "Total number of Kubernetes namespace watch reconnect attempts.",
		}),
		resyncRunsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "kelm_resync_runs_total",
			Help: "Total number of periodic namespace resync runs by result.",
		}, []string{"result"}),
		resyncDurationSec: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "kelm_resync_duration_seconds",
			Help:    "Duration of periodic namespace resync runs in seconds.",
			Buckets: resyncDurationBuckets,
		}),
		lastResyncTimestampSec: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "kelm_last_resync_timestamp_seconds",
			Help: "Unix timestamp of the last successful namespace resync.",
		}),
	}

	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.buildInfo,
		m.activeRemovals,
		m.environmentRemovalsTotal,
		m.namespaceDeletionsTotal,
		m.namespaceDeletionDurSec,
		m.hookExecutionsTotal,
		m.hookDurationSec,
		m.watchEventsTotal,
		m.watchReconnectsTotal,
		m.resyncRunsTotal,
		m.resyncDurationSec,
		m.lastResyncTimestampSec,
		collector,
	)

	m.buildInfo.WithLabelValues(opts.Version, strconv.FormatBool(opts.HooksEnabled)).Set(1)

	return m
}

// Registry returns the dedicated Prometheus registry.
func (m *Metrics) Registry() *prometheus.Registry {
	if m == nil {
		return nil
	}
	return m.registry
}

// Handler returns an http.Handler serving Prometheus metrics from this registry.
func (m *Metrics) Handler() http.Handler {
	if m == nil {
		return http.NotFoundHandler()
	}
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

func (m *Metrics) IncActiveRemovals() {
	if m == nil {
		return
	}
	m.activeRemovals.Inc()
}

func (m *Metrics) DecActiveRemovals() {
	if m == nil {
		return
	}
	m.activeRemovals.Dec()
}

func (m *Metrics) RecordEnvironmentRemoval(result string) {
	if m == nil {
		return
	}
	m.environmentRemovalsTotal.WithLabelValues(result).Inc()
}

func (m *Metrics) RecordNamespaceDeletion(state string, duration time.Duration) {
	if m == nil {
		return
	}
	m.namespaceDeletionsTotal.WithLabelValues(state).Inc()
	m.namespaceDeletionDurSec.WithLabelValues(state).Observe(nonNegativeSeconds(duration))
}

func (m *Metrics) RecordHookExecution(phase, outcome string, duration time.Duration) {
	if m == nil {
		return
	}
	normalizedOutcome := normalizeHookOutcome(outcome)
	m.hookExecutionsTotal.WithLabelValues(phase, normalizedOutcome).Inc()
	m.hookDurationSec.WithLabelValues(phase).Observe(nonNegativeSeconds(duration))
}

func (m *Metrics) RecordWatchEvent(eventType string) {
	if m == nil {
		return
	}
	m.watchEventsTotal.WithLabelValues(eventType).Inc()
}

func (m *Metrics) RecordWatchReconnect() {
	if m == nil {
		return
	}
	m.watchReconnectsTotal.Inc()
}

func (m *Metrics) RecordResync(result string, duration time.Duration, finishedAt time.Time) {
	if m == nil {
		return
	}
	m.resyncRunsTotal.WithLabelValues(result).Inc()
	m.resyncDurationSec.Observe(nonNegativeSeconds(duration))
	if result == ResyncResultSuccess {
		if finishedAt.IsZero() {
			finishedAt = time.Now()
		}
		m.lastResyncTimestampSec.Set(float64(finishedAt.UnixNano()) / 1e9)
	}
}

func (m *Metrics) ReplaceSnapshot(snapshot Snapshot) {
	if m == nil {
		return
	}
	m.collector.ReplaceAll(snapshot)
}

func (m *Metrics) UpsertEnv(env EnvSnapshot) {
	if m == nil {
		return
	}
	m.collector.UpsertEnv(env)
}

func (m *Metrics) DeleteEnv(envName string) {
	if m == nil {
		return
	}
	m.collector.DeleteEnv(envName)
}

func (m *Metrics) SetBlockedEnv(envName, reason string, namespaces []string) {
	if m == nil {
		return
	}
	m.collector.SetBlockedEnv(envName, reason, namespaces)
}

func (m *Metrics) ClearBlockedEnv(envName string) {
	if m == nil {
		return
	}
	m.collector.ClearBlockedEnv(envName)
}

func (m *Metrics) SetInvalidNamespace(envName, namespace string) {
	if m == nil {
		return
	}
	m.collector.SetInvalidNamespace(envName, namespace)
}

func (m *Metrics) ClearInvalidNamespace(namespace string) {
	if m == nil {
		return
	}
	m.collector.ClearInvalidNamespace(namespace)
}

func normalizeHookOutcome(outcome string) string {
	switch outcome {
	case HookOutcomeComplete, HookOutcomeFailed:
		return outcome
	default:
		return HookOutcomeUnknown
	}
}

func nonNegativeSeconds(d time.Duration) float64 {
	if d < 0 {
		return 0
	}
	return d.Seconds()
}
