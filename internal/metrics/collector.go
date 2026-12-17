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

// BlockedEnvSnapshot captures a blocked environment group and its member
// namespaces for pull-based Prometheus collection.
type BlockedEnvSnapshot struct {
	Name       string
	Reason     string
	Namespaces []string
}

// InvalidNamespaceSnapshot captures a managed namespace rejected during
// annotation/label validation.
type InvalidNamespaceSnapshot struct {
	EnvName   string
	Namespace string
}

// Snapshot holds a full discovery view of active environments, blocked
// environments by reason, and namespaces rejected due to invalid annotations.
type Snapshot struct {
	Envs              map[string]EnvSnapshot
	BlockedEnvs       map[string]BlockedEnvSnapshot
	InvalidNamespaces map[string]InvalidNamespaceSnapshot
}

type snapshotCollector struct {
	perEnvEnabled bool

	mu                sync.RWMutex
	envs              map[string]EnvSnapshot
	blockedEnvs       map[string]BlockedEnvSnapshot
	invalidNamespaces map[string]InvalidNamespaceSnapshot

	managedEnvironmentsDesc *prometheus.Desc
	managedNamespacesDesc   *prometheus.Desc
	blockedEnvironmentsDesc *prometheus.Desc

	envExpirationTimestampDesc *prometheus.Desc
	envTTLSecondsDesc          *prometheus.Desc
	envNamespacesDesc          *prometheus.Desc
	envInfoDesc                *prometheus.Desc
	envNamespaceInfoDesc       *prometheus.Desc
	blockedEnvInfoDesc         *prometheus.Desc
}

func newSnapshotCollector(perEnvEnabled bool) *snapshotCollector {
	return &snapshotCollector{
		perEnvEnabled:     perEnvEnabled,
		envs:              make(map[string]EnvSnapshot),
		blockedEnvs:       make(map[string]BlockedEnvSnapshot),
		invalidNamespaces: make(map[string]InvalidNamespaceSnapshot),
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
		blockedEnvInfoDesc: prometheus.NewDesc(
			"kelm_blocked_environment_info",
			"Blocked environment or invalid managed namespace with its blocking reason for PromQL joins.",
			[]string{"env", "namespace", "reason"},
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

	blockedEnvs := make(map[string]BlockedEnvSnapshot, len(snapshot.BlockedEnvs))
	for envName, blocked := range snapshot.BlockedEnvs {
		if blocked.Name == "" {
			blocked.Name = envName
		}
		if blocked.Name == "" || !isKnownBlockedReason(blocked.Reason) {
			continue
		}
		if _, active := envs[blocked.Name]; active {
			continue
		}
		blockedEnvs[blocked.Name] = cloneBlockedEnvSnapshot(blocked)
	}

	invalidNamespaces := make(map[string]InvalidNamespaceSnapshot, len(snapshot.InvalidNamespaces))
	for ns, entry := range snapshot.InvalidNamespaces {
		if entry.Namespace == "" {
			entry.Namespace = ns
		}
		if entry.Namespace == "" {
			continue
		}
		if entry.EnvName == "" {
			entry.EnvName = entry.Namespace
		}
		invalidNamespaces[entry.Namespace] = entry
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

func (c *snapshotCollector) SetBlockedEnv(envName, reason string, namespaces []string) {
	if envName == "" || !isKnownBlockedReason(reason) {
		return
	}
	cloned := cloneBlockedEnvSnapshot(BlockedEnvSnapshot{
		Name:       envName,
		Reason:     reason,
		Namespaces: namespaces,
	})

	c.mu.Lock()
	delete(c.envs, envName)
	c.blockedEnvs[envName] = cloned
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

func (c *snapshotCollector) SetInvalidNamespace(envName, namespace string) {
	if namespace == "" {
		return
	}
	if envName == "" {
		envName = namespace
	}

	c.mu.Lock()
	c.invalidNamespaces[namespace] = InvalidNamespaceSnapshot{
		EnvName:   envName,
		Namespace: namespace,
	}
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
		ch <- c.blockedEnvInfoDesc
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

	var (
		blockedEnvs       []BlockedEnvSnapshot
		invalidNamespaces []InvalidNamespaceSnapshot
	)
	if c.perEnvEnabled {
		blockedEnvs = make([]BlockedEnvSnapshot, 0, len(c.blockedEnvs))
		invalidNamespaces = make([]InvalidNamespaceSnapshot, 0, len(c.invalidNamespaces))
		for _, entry := range c.invalidNamespaces {
			invalidNamespaces = append(invalidNamespaces, entry)
		}
	}
	for _, blocked := range c.blockedEnvs {
		if _, ok := blockedCounts[blocked.Reason]; ok {
			blockedCounts[blocked.Reason]++
		}
		if c.perEnvEnabled {
			blockedEnvs = append(blockedEnvs, cloneBlockedEnvSnapshot(blocked))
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

	type blockedSeriesKey struct {
		env       string
		namespace string
		reason    string
	}
	seenBlocked := make(map[blockedSeriesKey]struct{}, len(blockedEnvs)+len(invalidNamespaces))
	emitBlocked := func(envName, namespace, reason string) {
		key := blockedSeriesKey{env: envName, namespace: namespace, reason: reason}
		if _, exists := seenBlocked[key]; exists {
			return
		}
		seenBlocked[key] = struct{}{}
		ch <- prometheus.MustNewConstMetric(
			c.blockedEnvInfoDesc,
			prometheus.GaugeValue,
			1,
			envName,
			namespace,
			reason,
		)
	}

	for _, blocked := range blockedEnvs {
		if len(blocked.Namespaces) == 0 {
			emitBlocked(blocked.Name, "", blocked.Reason)
			continue
		}
		for _, ns := range blocked.Namespaces {
			emitBlocked(blocked.Name, ns, blocked.Reason)
		}
	}
	for _, entry := range invalidNamespaces {
		emitBlocked(entry.EnvName, entry.Namespace, BlockedReasonInvalidAnnotations)
	}
}

func cloneBlockedEnvSnapshot(blocked BlockedEnvSnapshot) BlockedEnvSnapshot {
	cloned := blocked
	if len(blocked.Namespaces) == 0 {
		cloned.Namespaces = nil
		return cloned
	}
	unique := make([]string, 0, len(blocked.Namespaces))
	for _, ns := range blocked.Namespaces {
		if ns == "" {
			continue
		}
		unique = append(unique, ns)
	}
	if len(unique) == 0 {
		cloned.Namespaces = nil
		return cloned
	}
	slices.Sort(unique)
	cloned.Namespaces = slices.Compact(unique)
	return cloned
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
