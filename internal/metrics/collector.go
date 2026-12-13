package metrics

import (
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

var knownBlockedReasons = []string{
	BlockedReasonInvalidAnnotations,
	BlockedReasonInvalidHooks,
	BlockedReasonHooksDisabled,
	BlockedReasonProtectedNamespace,
	BlockedReasonNoTargets,
}

// EnvSnapshot captures the live state of a single managed environment for
// pull-based Prometheus collection.
type EnvSnapshot struct {
	Name         string
	Namespaces   []string
	TTLSeconds   float64
	ExpiresAt    time.Time
	HasPreHooks  bool
	HasPostHooks bool
}

// Snapshot holds a full discovery view of active environments, blocked
// environments by reason, and namespaces rejected due to invalid annotations.
type Snapshot struct {
	Envs              map[string]EnvSnapshot
	BlockedEnvs       map[string]string
	InvalidNamespaces map[string]struct{}
}

type snapshotCollector struct {
	perEnvEnabled bool

	mu                sync.RWMutex
	envs              map[string]EnvSnapshot
	blockedEnvs       map[string]string
	invalidNamespaces map[string]struct{}

	managedEnvironmentsDesc *prometheus.Desc
	managedNamespacesDesc   *prometheus.Desc
	blockedEnvironmentsDesc *prometheus.Desc

	envExpirationTimestampDesc *prometheus.Desc
	envTTLSecondsDesc          *prometheus.Desc
	envNamespacesDesc          *prometheus.Desc
	envInfoDesc                *prometheus.Desc
	envNamespaceInfoDesc       *prometheus.Desc
}

func newSnapshotCollector(perEnvEnabled bool) *snapshotCollector {
	return &snapshotCollector{
		perEnvEnabled:     perEnvEnabled,
		envs:              make(map[string]EnvSnapshot),
		blockedEnvs:       make(map[string]string),
		invalidNamespaces: make(map[string]struct{}),
		managedEnvironmentsDesc: prometheus.NewDesc(
			"kelm_managed_environments",
			"Current number of active managed environments.",
			nil,
			nil,
		),
		managedNamespacesDesc: prometheus.NewDesc(
			"kelm_managed_namespaces",
			"Current number of namespaces across active managed environments.",
			nil,
			nil,
		),
		blockedEnvironmentsDesc: prometheus.NewDesc(
			"kelm_blocked_environments",
			"Current number of blocked environments or invalid managed namespaces by reason.",
			[]string{"reason"},
			nil,
		),
		envExpirationTimestampDesc: prometheus.NewDesc(
			"kelm_environment_expiration_timestamp_seconds",
			"Unix timestamp when the environment TTL expires.",
			[]string{"env"},
			nil,
		),
		envTTLSecondsDesc: prometheus.NewDesc(
			"kelm_environment_ttl_seconds",
			"Configured TTL duration of the environment in seconds.",
			[]string{"env"},
			nil,
		),
		envNamespacesDesc: prometheus.NewDesc(
			"kelm_environment_namespaces",
			"Number of removable namespaces belonging to the environment.",
			[]string{"env"},
			nil,
		),
		envInfoDesc: prometheus.NewDesc(
			"kelm_environment_info",
			"Metadata about an active managed environment.",
			[]string{"env", "has_pre_hooks", "has_post_hooks"},
			nil,
		),
		envNamespaceInfoDesc: prometheus.NewDesc(
			"kelm_environment_namespace_info",
			"Mapping of active managed environment to each of its namespaces for PromQL joins.",
			[]string{"env", "namespace"},
			nil,
		),
	}
}

func (c *snapshotCollector) ReplaceAll(snapshot Snapshot) {
	envs := make(map[string]EnvSnapshot, len(snapshot.Envs))
	for name, env := range snapshot.Envs {
		if env.Name == "" {
			env.Name = name
		}
		envs[env.Name] = cloneEnvSnapshot(env)
	}

	blockedEnvs := make(map[string]string, len(snapshot.BlockedEnvs))
	for envName, reason := range snapshot.BlockedEnvs {
		if envName == "" || !isKnownBlockedReason(reason) {
			continue
		}
		if _, active := envs[envName]; active {
			continue
		}
		blockedEnvs[envName] = reason
	}

	invalidNamespaces := make(map[string]struct{}, len(snapshot.InvalidNamespaces))
	for ns := range snapshot.InvalidNamespaces {
		if ns == "" {
			continue
		}
		invalidNamespaces[ns] = struct{}{}
	}

	c.mu.Lock()
	c.envs = envs
	c.blockedEnvs = blockedEnvs
	c.invalidNamespaces = invalidNamespaces
	c.mu.Unlock()
}

func (c *snapshotCollector) UpsertEnv(env EnvSnapshot) {
	if env.Name == "" {
		return
	}
	cloned := cloneEnvSnapshot(env)

	c.mu.Lock()
	c.envs[cloned.Name] = cloned
	delete(c.blockedEnvs, cloned.Name)
	c.mu.Unlock()
}

func (c *snapshotCollector) DeleteEnv(envName string) {
	if envName == "" {
		return
	}

	c.mu.Lock()
	delete(c.envs, envName)
	delete(c.blockedEnvs, envName)
	c.mu.Unlock()
}

func (c *snapshotCollector) SetBlockedEnv(envName, reason string) {
	if envName == "" || !isKnownBlockedReason(reason) {
		return
	}

	c.mu.Lock()
	delete(c.envs, envName)
	c.blockedEnvs[envName] = reason
	c.mu.Unlock()
}

func (c *snapshotCollector) ClearBlockedEnv(envName string) {
	if envName == "" {
		return
	}

	c.mu.Lock()
	delete(c.blockedEnvs, envName)
	c.mu.Unlock()
}

func (c *snapshotCollector) SetInvalidNamespace(namespace string) {
	if namespace == "" {
		return
	}

	c.mu.Lock()
	c.invalidNamespaces[namespace] = struct{}{}
	c.mu.Unlock()
}

func (c *snapshotCollector) ClearInvalidNamespace(namespace string) {
	if namespace == "" {
		return
	}

	c.mu.Lock()
	delete(c.invalidNamespaces, namespace)
	c.mu.Unlock()
}

func (c *snapshotCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.managedEnvironmentsDesc
	ch <- c.managedNamespacesDesc
	ch <- c.blockedEnvironmentsDesc

	if c.perEnvEnabled {
		ch <- c.envExpirationTimestampDesc
		ch <- c.envTTLSecondsDesc
		ch <- c.envNamespacesDesc
		ch <- c.envInfoDesc
		ch <- c.envNamespaceInfoDesc
	}
}

func (c *snapshotCollector) Collect(ch chan<- prometheus.Metric) {
	c.mu.RLock()
	envs := make([]EnvSnapshot, 0, len(c.envs))
	totalNamespaces := 0
	for _, env := range c.envs {
		cloned := cloneEnvSnapshot(env)
		totalNamespaces += len(cloned.Namespaces)
		envs = append(envs, cloned)
	}

	blockedCounts := make(map[string]int, len(knownBlockedReasons))
	for _, reason := range knownBlockedReasons {
		blockedCounts[reason] = 0
	}
	blockedCounts[BlockedReasonInvalidAnnotations] += len(c.invalidNamespaces)
	for _, reason := range c.blockedEnvs {
		if _, ok := blockedCounts[reason]; ok {
			blockedCounts[reason]++
		}
	}
	c.mu.RUnlock()

	ch <- prometheus.MustNewConstMetric(
		c.managedEnvironmentsDesc,
		prometheus.GaugeValue,
		float64(len(envs)),
	)
	ch <- prometheus.MustNewConstMetric(
		c.managedNamespacesDesc,
		prometheus.GaugeValue,
		float64(totalNamespaces),
	)
	for _, reason := range knownBlockedReasons {
		ch <- prometheus.MustNewConstMetric(
			c.blockedEnvironmentsDesc,
			prometheus.GaugeValue,
			float64(blockedCounts[reason]),
			reason,
		)
	}

	if !c.perEnvEnabled {
		return
	}

	for _, env := range envs {
		ch <- prometheus.MustNewConstMetric(
			c.envExpirationTimestampDesc,
			prometheus.GaugeValue,
			float64(env.ExpiresAt.Unix()),
			env.Name,
		)
		ch <- prometheus.MustNewConstMetric(
			c.envTTLSecondsDesc,
			prometheus.GaugeValue,
			env.TTLSeconds,
			env.Name,
		)
		ch <- prometheus.MustNewConstMetric(
			c.envNamespacesDesc,
			prometheus.GaugeValue,
			float64(len(env.Namespaces)),
			env.Name,
		)
		ch <- prometheus.MustNewConstMetric(
			c.envInfoDesc,
			prometheus.GaugeValue,
			1,
			env.Name,
			strconv.FormatBool(env.HasPreHooks),
			strconv.FormatBool(env.HasPostHooks),
		)
		for _, ns := range env.Namespaces {
			ch <- prometheus.MustNewConstMetric(
				c.envNamespaceInfoDesc,
				prometheus.GaugeValue,
				1,
				env.Name,
				ns,
			)
		}
	}
}

func cloneEnvSnapshot(env EnvSnapshot) EnvSnapshot {
	cloned := env
	if len(env.Namespaces) == 0 {
		cloned.Namespaces = nil
		return cloned
	}
	unique := make([]string, 0, len(env.Namespaces))
	seen := make(map[string]struct{}, len(env.Namespaces))
	for _, ns := range env.Namespaces {
		if _, exists := seen[ns]; exists {
			continue
		}
		seen[ns] = struct{}{}
		unique = append(unique, ns)
	}
	cloned.Namespaces = unique
	return cloned
}

func isKnownBlockedReason(reason string) bool {
	return slices.Contains(knownBlockedReasons, reason)
}
