package kelm

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"kelm/internal/k8s"
	"kelm/internal/metrics"
	"kelm/internal/version"

	"github.com/sirupsen/logrus"
	core "k8s.io/api/core/v1"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

type CountdownCancel struct {
	envName string
	ttl     int
	cancel  context.CancelFunc
}

// Set for tracking namespaces being deleted by operator
var deletingNamespaces = make(map[string]struct{})
var deletingNamespacesMu sync.RWMutex
var countdownsMu sync.Mutex
var activeRemovals = make(map[string]struct{})
var activeRemovalsMu sync.Mutex
var trackedNamespaceEnvs = make(map[string]string)
var trackedNamespaceEnvsMu sync.RWMutex

func getDeletionRetryDelay() time.Duration {
	d, err := parsePositiveDurationEnv("DELETION_RETRY_DELAY", defaultDeletionRetryDelay)
	if err != nil {
		return defaultDeletionRetryDelay
	}
	return d
}

func getWatchRetryDelay() time.Duration {
	d, err := parsePositiveDurationEnv("WATCH_RETRY_DELAY", defaultWatchRetryDelay)
	if err != nil {
		return defaultWatchRetryDelay
	}
	return d
}

func getResyncInterval() time.Duration {
	d, err := parsePositiveDurationEnv("RESYNC_INTERVAL", defaultResyncInterval)
	if err != nil {
		return defaultResyncInterval
	}
	return d
}

func Init() {
	obsCfg, err := getObservabilityConfig()
	if err != nil {
		logrus.Errorf("Invalid observability configuration: %v", err)
		os.Exit(1)
	}
	if _, err := getRuntimeConfig(); err != nil {
		logrus.Errorf("Invalid runtime configuration: %v", err)
		os.Exit(1)
	}
	if _, err := getHooksConfig(); err != nil {
		logrus.Errorf("Invalid hooks configuration: %v", err)
		os.Exit(1)
	}

	var config *rest.Config

	// Try in-cluster config first
	config, err = rest.InClusterConfig()
	if err != nil {
		// Fallback to kubeconfig file (for local dev)
		config, err = clientcmd.BuildConfigFromFlags("", clientcmd.RecommendedHomeFile)
		if err != nil {
			logrus.Errorf("Failed to build kubeconfig: %v\n", err)
			os.Exit(1)
		}
	}
	client, err := kubernetes.NewForConfig(config)
	if err != nil {
		logrus.Errorf("Failed to create clientset: %v\n", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := runController(ctx, client, obsCfg, nil); err != nil {
		logrus.Errorf("Operator stopped with error: %v", err)
		os.Exit(1)
	}
}

type controllerStartedHook func(healthAddr, metricsAddr string, health *HealthServer, m *metrics.Metrics)

func runController(
	ctx context.Context,
	client kubernetes.Interface,
	obsCfg observabilityConfig,
	onStarted controllerStartedHook,
) error {
	runtimeCfg, err := getRuntimeConfig()
	if err != nil {
		return fmt.Errorf("invalid runtime configuration: %w", err)
	}
	hooksCfg, err := getHooksConfig()
	if err != nil {
		return fmt.Errorf("invalid hooks configuration: %w", err)
	}
	setIgnoredNamespaces(runtimeCfg.IgnoredNamespaces)

	health := newHealthServer()
	serverCtx, cancelServers := context.WithCancel(context.Background())

	healthSrv, err := startHTTPServer(serverCtx, "health", obsCfg.HealthAddr, health.Handler())
	if err != nil {
		cancelServers()
		return err
	}

	var (
		m          *metrics.Metrics
		metricsSrv *managedHTTPServer
	)
	if obsCfg.MetricsEnabled {
		m = metrics.New(metrics.Options{
			Version:       version.Current,
			HooksEnabled:  hooksCfg.Enabled,
			PerEnvEnabled: obsCfg.MetricsPerEnvEnabled,
		})
		metricsSrv, err = startHTTPServer(serverCtx, "metrics", obsCfg.MetricsAddr, newMetricsMux(m.Handler()))
		if err != nil {
			cancelServers()
			_ = healthSrv.Wait()
			return err
		}
	}

	shutdownServers := func() error {
		health.SetReady(false)
		cancelServers()
		healthErr := healthSrv.Wait()
		metricsErr := metricsSrv.Wait()
		if healthErr != nil {
			return healthErr
		}
		return metricsErr
	}

	if onStarted != nil {
		onStarted(healthSrv.Addr(), metricsSrv.Addr(), health, m)
	}

	logrus.Info("Operator launched")
	logrus.Infof("Ignoring namespaces: %s", runtimeCfg.IgnoredNamespaces)
	logrus.Infof("Default removal TTL: %v", runtimeCfg.DefaultRemovalTTL)
	logrus.Infof("Hooks enabled: %v", hooksCfg.Enabled)
	logrus.Infof("Health server listening on %s", healthSrv.Addr())
	if obsCfg.MetricsEnabled {
		logrus.Infof("Metrics server listening on %s (per-env: %v)", metricsSrv.Addr(), obsCfg.MetricsPerEnvEnabled)
	} else {
		logrus.Info("Metrics server disabled")
	}
	logrus.Infof("Deletion retry delay: %v", runtimeCfg.DeletionRetryDelay)
	logrus.Infof("Watch retry delay: %v", runtimeCfg.WatchRetryDelay)
	logrus.Infof("Resync interval: %v", runtimeCfg.ResyncInterval)

	initial, err := collectEnvs(client, labels.Set{"kelm.riftonix.io/managed": "true"})
	if err != nil {
		_ = shutdownServers()
		return fmt.Errorf("failed to get namespaces: %w", err)
	}

	m.ReplaceSnapshot(initial.toMetricsSnapshot())
	replaceTrackedNamespaceEnvs(initial)

	countdowns := make([]CountdownCancel, 0, len(initial.Envs))
	for _, env := range initial.Envs {
		startCountdownWithMetrics(client, &countdowns, env, int(env.RemainingTtl.Seconds()), m)
	}

	if ctx.Err() == nil {
		health.SetReady(true)
	}

	watchWithMetrics(ctx, client, &countdowns, m)

	logrus.Info("Shutting down operator")
	health.SetReady(false)
	cancelAllCountdowns(&countdowns)
	return shutdownServers()
}

func Watch(client kubernetes.Interface, countdowns *[]CountdownCancel) {
	WatchWithContext(context.Background(), client, countdowns)
}

func WatchWithContext(ctx context.Context, client kubernetes.Interface, countdowns *[]CountdownCancel) {
	watchWithMetrics(ctx, client, countdowns, nil)
}

func watchWithMetrics(ctx context.Context, client kubernetes.Interface, countdowns *[]CountdownCancel, m *metrics.Metrics) {
	resyncTicker := time.NewTicker(getResyncInterval())
	defer resyncTicker.Stop()

	for {
		if err := ctx.Err(); err != nil {
			logrus.Infof("Stopping namespace watch: %v", err)
			return
		}

		watchInterface, err := client.CoreV1().Namespaces().Watch(ctx, meta.ListOptions{
			LabelSelector: "kelm.riftonix.io/managed=true",
		})
		if err != nil {
			logrus.Errorf("Failed to start watch: %v", err)
			if ctx.Err() == nil {
				m.RecordWatchReconnect()
			}
			waitForWatchRetry(ctx)
			continue
		}

		logrus.Debug("Namespace watch started")
		watchClosed := false
		for !watchClosed {
			select {
			case <-ctx.Done():
				watchInterface.Stop()
				logrus.Infof("Stopping namespace watch: %v", ctx.Err())
				return
			case <-resyncTicker.C:
				resyncCountdownsWithMetrics(client, countdowns, m)
			case event, ok := <-watchInterface.ResultChan():
				if !ok {
					watchClosed = true
					logrus.Warn("Namespace watch channel closed, reconnecting")
					if ctx.Err() == nil {
						m.RecordWatchReconnect()
					}
					continue
				}
				m.RecordWatchEvent(string(event.Type))
				handleNamespaceEventWithMetrics(client, countdowns, event, m)
			}
		}
		watchInterface.Stop()
		waitForWatchRetry(ctx)
	}
}

func handleNamespaceEvent(client kubernetes.Interface, countdowns *[]CountdownCancel, event watch.Event) {
	handleNamespaceEventWithMetrics(client, countdowns, event, nil)
}

func handleNamespaceEventWithMetrics(client kubernetes.Interface, countdowns *[]CountdownCancel, event watch.Event, m *metrics.Metrics) {
	ns, ok := event.Object.(*core.Namespace)
	if !ok {
		logrus.Warnf("Unexpected object type in watch event %s", event.Type)
		return
	}
	// Ignore events for namespaces being deleted by operator
	if isNamespaceDeleting(ns.Name) {
		logrus.Debugf("Ignoring event %s for namespace %s (deletion in progress)", event.Type, ns.Name)
		return
	}
	prevEnvName, hadPrevEnv := getTrackedNamespaceEnv(ns.Name)
	if event.Type == watch.Deleted {
		m.ClearInvalidNamespace(ns.Name)
		deleteTrackedNamespaceEnv(ns.Name)
	}
	namespace, err := handleNamespace(*ns)
	if err != nil && !kerrors.IsNotFound(err) {
		logrus.Warningf("%v", err)
		if event.Type == watch.Deleted {
			if hadPrevEnv {
				reconcileEnv(client, countdowns, prevEnvName, m)
			}
			return
		}
		if !isIgnoredNamespace(ns.Name) && ns.Labels["kelm.riftonix.io/managed"] == "true" {
			inv := invalidNamespaceSnapshot(*ns)
			m.SetInvalidNamespace(inv.EnvName, inv.Namespace)
		}
		return
	}
	m.ClearInvalidNamespace(ns.Name)
	envName := namespace.EnvName
	logrus.Infof("Event %s for namespace %s with env=%s", event.Type, ns.Name, envName)

	if event.Type == watch.Deleted {
		deleteTrackedNamespaceEnv(ns.Name)
	} else {
		setTrackedNamespaceEnv(ns.Name, envName)
	}

	if hadPrevEnv && prevEnvName != envName {
		reconcileEnv(client, countdowns, prevEnvName, m)
	}
	reconcileEnv(client, countdowns, envName, m)
}

func reconcileEnv(client kubernetes.Interface, countdowns *[]CountdownCancel, envName string, m *metrics.Metrics) {
	cancelCountdownsForEnv(countdowns, envName)

	var (
		res envCollectionResult
		err error
	)
	if isStandaloneEnvName(envName) {
		res, err = collectStandaloneEnv(client, standaloneNamespaceName(envName))
	} else {
		res, err = collectEnvs(client, labels.Set{
			"kelm.riftonix.io/managed":  "true",
			"kelm.riftonix.io/env.name": envName,
		})
	}
	if kerrors.IsNotFound(err) {
		m.DeleteEnv(envName)
		logrus.Infof("Env '%s' was empty and removed", envName)
		return
	}
	if err != nil {
		logrus.Errorf("Failed to get namespaces for env=%s: %v", envName, err)
		return
	}

	for _, badNs := range res.InvalidNamespaces {
		m.SetInvalidNamespace(badNs.EnvName, badNs.Namespace)
	}

	if env, ok := res.Envs[envName]; ok {
		for _, ns := range env.Namespaces {
			setTrackedNamespaceEnv(ns, envName)
		}
		m.UpsertEnv(env.toMetricsSnapshot())
		startCountdownWithMetrics(client, countdowns, env, int(env.RemainingTtl.Seconds()), m)
		return
	}
	if blockedEnv, blocked := res.BlockedEnvs[envName]; blocked {
		for _, ns := range blockedEnv.Namespaces {
			setTrackedNamespaceEnv(ns, envName)
		}
		m.SetBlockedEnv(blockedEnv.Name, blockedEnv.Reason, blockedEnv.Namespaces)
		return
	}
	m.DeleteEnv(envName)
}

func waitForWatchRetry(ctx context.Context) {
	delay := getWatchRetryDelay()
	select {
	case <-ctx.Done():
	case <-time.After(delay):
	}
}

func resyncCountdowns(client kubernetes.Interface, countdowns *[]CountdownCancel) {
	resyncCountdownsWithMetrics(client, countdowns, nil)
}

func resyncCountdownsWithMetrics(client kubernetes.Interface, countdowns *[]CountdownCancel, m *metrics.Metrics) {
	logrus.Debug("Resyncing namespace countdowns")
	start := time.Now()
	res, err := collectEnvs(client, labels.Set{"kelm.riftonix.io/managed": "true"})
	if err != nil {
		logrus.Errorf("Failed to resync namespaces: %v", err)
		m.RecordResync(metrics.ResyncResultError, time.Since(start), time.Now())
		return
	}
	cancelAllCountdowns(countdowns)
	m.ReplaceSnapshot(res.toMetricsSnapshot())
	replaceTrackedNamespaceEnvs(res)
	for _, env := range res.Envs {
		startCountdownWithMetrics(client, countdowns, env, int(env.RemainingTtl.Seconds()), m)
	}
	m.RecordResync(metrics.ResyncResultSuccess, time.Since(start), time.Now())
}

// startCountdown registers and launches a deletion countdown for the given env.
func startCountdown(client kubernetes.Interface, countdowns *[]CountdownCancel, env Env, ttlSeconds int) {
	startCountdownWithMetrics(client, countdowns, env, ttlSeconds, nil)
}

func startCountdownWithMetrics(client kubernetes.Interface, countdowns *[]CountdownCancel, env Env, ttlSeconds int, m *metrics.Metrics) {
	ctx, cancel := context.WithCancel(context.Background())
	countdownsMu.Lock()
	*countdowns = append(*countdowns, CountdownCancel{
		envName: env.Name,
		cancel:  cancel,
		ttl:     ttlSeconds,
	})
	countdownsMu.Unlock()
	go CreateCountdown(ctx, env, ttlSeconds, "removal", makeDeleteCallbackWithMetrics(client, countdowns, env, m))
}

func cancelCountdownsForEnv(countdowns *[]CountdownCancel, envName string) {
	countdownsMu.Lock()
	defer countdownsMu.Unlock()

	filtered := (*countdowns)[:0]
	for _, cd := range *countdowns {
		if cd.envName == envName {
			cd.cancel()
			continue
		}
		filtered = append(filtered, cd)
	}
	*countdowns = filtered
}

func cancelAllCountdowns(countdowns *[]CountdownCancel) {
	countdownsMu.Lock()
	defer countdownsMu.Unlock()

	for _, cd := range *countdowns {
		cd.cancel()
	}
	*countdowns = (*countdowns)[:0]
}

// makeDeleteCallback builds the deletion callback for an env.
// Namespace deletion failures are retried after DELETION_RETRY_DELAY.
func makeDeleteCallback(client kubernetes.Interface, countdowns *[]CountdownCancel, env Env) DeleteNamespacesCallback {
	return makeDeleteCallbackWithMetrics(client, countdowns, env, nil)
}

func makeDeleteCallbackWithMetrics(client kubernetes.Interface, countdowns *[]CountdownCancel, env Env, m *metrics.Metrics) DeleteNamespacesCallback {
	return func(namespaces []string) {
		if !beginEnvironmentRemoval(env.Name) {
			logrus.Debugf("Removal for env %q is already running", env.Name)
			return
		}
		m.IncActiveRemovals()
		defer func() {
			m.DecActiveRemovals()
			endEnvironmentRemoval(env.Name)
		}()

		var config hooksConfig
		if env.Hooks != nil {
			var err error
			config, err = getHooksConfig()
			if err != nil {
				logrus.Errorf("Cannot remove env %q: invalid hooks configuration: %v", env.Name, err)
				m.RecordEnvironmentRemoval(metrics.RemovalResultBlocked)
				return
			}
			if !config.Enabled {
				logrus.Errorf("Cannot remove env %q: hooks are disabled", env.Name)
				m.RecordEnvironmentRemoval(metrics.RemovalResultBlocked)
				return
			}
		}

		for _, ns := range namespaces {
			markNamespaceDeleting(ns)
		}
		defer func() {
			for _, ns := range namespaces {
				unmarkNamespaceDeleting(ns)
			}
		}()

		if env.Hooks != nil {
			runHookPhaseWithMetrics(client, env.Name, metrics.HookPhasePre, env.Hooks.Pre, config, m)
		}
		results := k8s.ForceDeleteNamespaces(client, namespaces, time.Minute, 5*time.Second)
		for _, r := range results {
			m.RecordNamespaceDeletion(r.State, r.Duration)
		}
		if hasFailedDeletions(results) {
			m.RecordEnvironmentRemoval(metrics.RemovalResultRetryScheduled)
			scheduleRetryWithMetrics(client, countdowns, env, m)
			return
		}
		if env.Hooks != nil {
			runHookPhaseWithMetrics(client, env.Name, metrics.HookPhasePost, env.Hooks.Post, config, m)
		}
		m.DeleteEnv(env.Name)
		deleteTrackedNamespaceEnvsForEnv(namespaces, env.Name)
		m.RecordEnvironmentRemoval(metrics.RemovalResultSuccess)
	}
}

func beginEnvironmentRemoval(envName string) bool {
	activeRemovalsMu.Lock()
	defer activeRemovalsMu.Unlock()
	if _, active := activeRemovals[envName]; active {
		return false
	}
	activeRemovals[envName] = struct{}{}
	return true
}

func endEnvironmentRemoval(envName string) {
	activeRemovalsMu.Lock()
	defer activeRemovalsMu.Unlock()
	delete(activeRemovals, envName)
}

func markNamespaceDeleting(namespace string) {
	deletingNamespacesMu.Lock()
	defer deletingNamespacesMu.Unlock()
	deletingNamespaces[namespace] = struct{}{}
}

func unmarkNamespaceDeleting(namespace string) {
	deletingNamespacesMu.Lock()
	defer deletingNamespacesMu.Unlock()
	delete(deletingNamespaces, namespace)
}

func isNamespaceDeleting(namespace string) bool {
	deletingNamespacesMu.RLock()
	defer deletingNamespacesMu.RUnlock()
	_, exists := deletingNamespaces[namespace]
	return exists
}

func resetTrackedNamespaceEnvs() {
	trackedNamespaceEnvsMu.Lock()
	trackedNamespaceEnvs = make(map[string]string)
	trackedNamespaceEnvsMu.Unlock()
}

func replaceTrackedNamespaceEnvs(res envCollectionResult) {
	tracked := make(map[string]string)
	for envName, env := range res.Envs {
		for _, ns := range env.Namespaces {
			tracked[ns] = envName
		}
	}
	for envName, blocked := range res.BlockedEnvs {
		for _, ns := range blocked.Namespaces {
			tracked[ns] = envName
		}
	}
	trackedNamespaceEnvsMu.Lock()
	trackedNamespaceEnvs = tracked
	trackedNamespaceEnvsMu.Unlock()
}

func getTrackedNamespaceEnv(namespace string) (string, bool) {
	trackedNamespaceEnvsMu.RLock()
	defer trackedNamespaceEnvsMu.RUnlock()
	envName, ok := trackedNamespaceEnvs[namespace]
	return envName, ok
}

func setTrackedNamespaceEnv(namespace, envName string) {
	trackedNamespaceEnvsMu.Lock()
	trackedNamespaceEnvs[namespace] = envName
	trackedNamespaceEnvsMu.Unlock()
}

func deleteTrackedNamespaceEnv(namespace string) {
	trackedNamespaceEnvsMu.Lock()
	delete(trackedNamespaceEnvs, namespace)
	trackedNamespaceEnvsMu.Unlock()
}

func deleteTrackedNamespaceEnvsForEnv(namespaces []string, envName string) {
	trackedNamespaceEnvsMu.Lock()
	defer trackedNamespaceEnvsMu.Unlock()
	for _, ns := range namespaces {
		if trackedNamespaceEnvs[ns] == envName {
			delete(trackedNamespaceEnvs, ns)
		}
	}
}

func scheduleRetry(client kubernetes.Interface, countdowns *[]CountdownCancel, env Env) {
	scheduleRetryWithMetrics(client, countdowns, env, nil)
}

func scheduleRetryWithMetrics(client kubernetes.Interface, countdowns *[]CountdownCancel, env Env, m *metrics.Metrics) {
	delay := getDeletionRetryDelay()
	logrus.Infof("Scheduling retry deletion for env '%s' in %v", env.Name, delay)
	startCountdownWithMetrics(client, countdowns, env, int(delay.Seconds()), m)
}

func hasFailedDeletions(results []k8s.NamespaceDeleteResult) bool {
	for _, r := range results {
		if r.State == "timeout" || r.State == "error" {
			return true
		}
	}
	return false
}
