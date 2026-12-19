package kelm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kelm/internal/metrics"

	dto "github.com/prometheus/client_model/go"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func gatherMetricsMap(t *testing.T, m *metrics.Metrics) map[string]*dto.MetricFamily {
	t.Helper()
	families, err := m.Registry().Gather()
	if err != nil {
		t.Fatalf("failed to gather metrics: %v", err)
	}
	res := make(map[string]*dto.MetricFamily, len(families))
	for _, mf := range families {
		res[mf.GetName()] = mf
	}
	return res
}

func metricWithLabels(mf *dto.MetricFamily, want map[string]string) *dto.Metric {
	if mf == nil {
		return nil
	}
	for _, m := range mf.GetMetric() {
		if len(m.GetLabel()) != len(want) {
			continue
		}
		ok := true
		for _, lp := range m.GetLabel() {
			if v, exists := want[lp.GetName()]; !exists || v != lp.GetValue() {
				ok = false
				break
			}
		}
		if ok {
			return m
		}
	}
	return nil
}

func assertAppGauge(t *testing.T, families map[string]*dto.MetricFamily, name string, labels map[string]string, want float64) {
	t.Helper()
	metric := metricWithLabels(families[name], labels)
	if metric == nil {
		t.Fatalf("metric %q labels %v not found", name, labels)
	}
	if got := metric.GetGauge().GetValue(); got != want {
		t.Fatalf("gauge %q labels %v = %v, want %v", name, labels, got, want)
	}
}

func assertAppCounter(t *testing.T, families map[string]*dto.MetricFamily, name string, labels map[string]string, want float64) {
	t.Helper()
	metric := metricWithLabels(families[name], labels)
	if metric == nil {
		t.Fatalf("metric %q labels %v not found", name, labels)
	}
	if got := metric.GetCounter().GetValue(); got != want {
		t.Fatalf("counter %q labels %v = %v, want %v", name, labels, got, want)
	}
}

func TestMakeDeleteCallbackUsesOrdinaryNamespaceDeletion(t *testing.T) {
	client := fake.NewSimpleClientset()
	env := Env{Name: "legacy", Namespaces: []string{"legacy-ns"}}
	var countdowns []CountdownCancel

	makeDeleteCallback(client, &countdowns, env)(env.Namespaces)

	actions := client.Actions()
	if len(actions) != 1 {
		t.Fatalf("Expected only one namespace deletion, got %+v", actions)
	}
	deleteAction, ok := actions[0].(k8stesting.DeleteAction)
	if !ok || deleteAction.GetName() != "legacy-ns" || actions[0].GetResource().Resource != "namespaces" {
		t.Errorf("Expected an ordinary namespace deletion, got %+v", actions[0])
	}
}

func TestResyncCountdownsRecordsMetrics(t *testing.T) {
	resetHooksConfigEnv(t)
	now := time.Now().UTC().Truncate(time.Second)
	validUpdate := now.Add(-10 * time.Minute).Format(time.RFC3339)

	client := fake.NewSimpleClientset(
		makeNamespace("ns1", "env1", "2h", "1.5", `[0.5]`, validUpdate, now.Add(-time.Hour), "true"),
		hookedNamespace("blocked-ns", "blocked-env", validPreHooks, ""),
	)
	m := metrics.New(metrics.Options{Version: "0.2.2", HooksEnabled: false, PerEnvEnabled: true})
	var countdowns []CountdownCancel
	t.Cleanup(func() { cancelAllCountdowns(&countdowns) })

	resyncCountdownsWithMetrics(client, &countdowns, m)

	families := gatherMetricsMap(t, m)
	assertAppCounter(t, families, "kelm_resync_runs_total", map[string]string{"result": "success"}, 1)
	assertAppGauge(t, families, "kelm_managed_environments", nil, 1)
	assertAppGauge(t, families, "kelm_managed_namespaces", nil, 1)
	assertAppGauge(t, families, "kelm_blocked_environments", map[string]string{"reason": metrics.BlockedReasonHooksDisabled}, 1)
	assertAppGauge(t, families, "kelm_blocked_environment_info", map[string]string{
		"env":       "blocked-env",
		"namespace": "blocked-ns",
		"reason":    metrics.BlockedReasonHooksDisabled,
	}, 1)

	lastResync := metricWithLabels(families["kelm_last_resync_timestamp_seconds"], nil).GetGauge().GetValue()
	if lastResync <= 0 {
		t.Fatalf("expected positive kelm_last_resync_timestamp_seconds, got %v", lastResync)
	}

	// Failing resync increments error counter without overwriting last successful timestamp.
	errClient := &fake.Clientset{}
	errClient.PrependReactor("list", "namespaces", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("api unavailable")
	})
	resyncCountdownsWithMetrics(errClient, &countdowns, m)

	families = gatherMetricsMap(t, m)
	assertAppCounter(t, families, "kelm_resync_runs_total", map[string]string{"result": "error"}, 1)
	if got := metricWithLabels(families["kelm_last_resync_timestamp_seconds"], nil).GetGauge().GetValue(); got != lastResync {
		t.Fatalf("error resync overwrote last_resync_timestamp_seconds: got %v, want %v", got, lastResync)
	}
}

func TestHandleNamespaceEventUpdatesSnapshotAndBlockedState(t *testing.T) {
	resetHooksConfigEnv(t)
	now := time.Now().UTC().Truncate(time.Second)
	validUpdate := now.Add(-10 * time.Minute).Format(time.RFC3339)

	ns := makeNamespace("preview-1-api", "preview-1", "2h", "1.5", `[0.5]`, validUpdate, now.Add(-time.Hour), "true")
	client := fake.NewSimpleClientset(ns)
	m := metrics.New(metrics.Options{Version: "0.2.2", HooksEnabled: false, PerEnvEnabled: true})
	var countdowns []CountdownCancel
	t.Cleanup(func() { cancelAllCountdowns(&countdowns) })

	// 1. Valid namespace added -> appears in active snapshot.
	handleNamespaceEventWithMetrics(client, &countdowns, watch.Event{Type: watch.Added, Object: ns}, m)
	families := gatherMetricsMap(t, m)
	assertAppGauge(t, families, "kelm_managed_environments", nil, 1)
	assertAppGauge(t, families, "kelm_environment_namespaces", map[string]string{"env": "preview-1"}, 1)

	// 2. Invalid annotation watch event -> increments invalid_annotations and emits blocked env info.
	badNS := makeNamespace("broken-ns", "broken-env", "not-a-ttl", "1.5", `[0.5]`, validUpdate, now.Add(-time.Hour), "true")
	handleNamespaceEventWithMetrics(client, &countdowns, watch.Event{Type: watch.Modified, Object: badNS}, m)
	families = gatherMetricsMap(t, m)
	assertAppGauge(t, families, "kelm_blocked_environments", map[string]string{"reason": metrics.BlockedReasonInvalidAnnotations}, 1)
	assertAppGauge(t, families, "kelm_blocked_environment_info", map[string]string{
		"env":       "broken-env",
		"namespace": "broken-ns",
		"reason":    metrics.BlockedReasonInvalidAnnotations,
	}, 1)

	// 2b. Invalid managed namespace without env.name falls back to namespace name.
	noEnvLabelNS := makeNamespace("orphan-ns", "", "1h", "1.5", `[0.5]`, validUpdate, now.Add(-time.Hour), "true")
	handleNamespaceEventWithMetrics(client, &countdowns, watch.Event{Type: watch.Added, Object: noEnvLabelNS}, m)
	families = gatherMetricsMap(t, m)
	assertAppGauge(t, families, "kelm_blocked_environments", map[string]string{"reason": metrics.BlockedReasonInvalidAnnotations}, 2)
	assertAppGauge(t, families, "kelm_blocked_environment_info", map[string]string{
		"env":       "orphan-ns",
		"namespace": "orphan-ns",
		"reason":    metrics.BlockedReasonInvalidAnnotations,
	}, 1)

	// 3. Deleting both invalid namespaces clears invalid_annotations and removes their Layer B series.
	handleNamespaceEventWithMetrics(client, &countdowns, watch.Event{Type: watch.Deleted, Object: badNS}, m)
	handleNamespaceEventWithMetrics(client, &countdowns, watch.Event{Type: watch.Deleted, Object: noEnvLabelNS}, m)
	families = gatherMetricsMap(t, m)
	assertAppGauge(t, families, "kelm_blocked_environments", map[string]string{"reason": metrics.BlockedReasonInvalidAnnotations}, 0)
	if families["kelm_blocked_environment_info"] != nil {
		t.Fatalf("expected kelm_blocked_environment_info to disappear after invalid namespaces were deleted")
	}

	// 3b. Blocked environment added via watch emits per-namespace blocked info, and disappears when deleted.
	blockedNS := hookedNamespace("blocked-watch-ns", "blocked-watch-env", validPreHooks, "")
	if _, err := client.CoreV1().Namespaces().Create(context.Background(), blockedNS, meta.CreateOptions{}); err != nil {
		t.Fatalf("failed to create blocked ns in fake client: %v", err)
	}
	handleNamespaceEventWithMetrics(client, &countdowns, watch.Event{Type: watch.Added, Object: blockedNS}, m)
	families = gatherMetricsMap(t, m)
	assertAppGauge(t, families, "kelm_blocked_environments", map[string]string{"reason": metrics.BlockedReasonHooksDisabled}, 1)
	assertAppGauge(t, families, "kelm_blocked_environment_info", map[string]string{
		"env":       "blocked-watch-env",
		"namespace": "blocked-watch-ns",
		"reason":    metrics.BlockedReasonHooksDisabled,
	}, 1)

	if err := client.CoreV1().Namespaces().Delete(context.Background(), blockedNS.Name, meta.DeleteOptions{}); err != nil {
		t.Fatalf("failed to delete blocked ns from fake client: %v", err)
	}
	handleNamespaceEventWithMetrics(client, &countdowns, watch.Event{Type: watch.Deleted, Object: blockedNS}, m)
	families = gatherMetricsMap(t, m)
	assertAppGauge(t, families, "kelm_blocked_environments", map[string]string{"reason": metrics.BlockedReasonHooksDisabled}, 0)
	if families["kelm_blocked_environment_info"] != nil {
		t.Fatalf("expected kelm_blocked_environment_info to disappear after blocked env was deleted")
	}

	// 4. Removing preview-1-api from the cluster and firing Deleted removes preview-1 from snapshot.
	if err := client.CoreV1().Namespaces().Delete(context.Background(), ns.Name, meta.DeleteOptions{}); err != nil {
		t.Fatalf("failed to delete ns from fake client: %v", err)
	}
	handleNamespaceEventWithMetrics(client, &countdowns, watch.Event{Type: watch.Deleted, Object: ns}, m)
	families = gatherMetricsMap(t, m)
	assertAppGauge(t, families, "kelm_managed_environments", nil, 0)
	if families["kelm_environment_namespaces"] != nil {
		t.Fatalf("expected removed env Layer B series to disappear")
	}
}

func TestRunControllerLifecycleAndGracefulShutdown(t *testing.T) {
	resetHooksConfigEnv(t)
	t.Setenv("WATCH_RETRY_DELAY", "10ms")
	t.Setenv("RESYNC_INTERVAL", "1h")

	now := time.Now().UTC().Truncate(time.Second)
	validUpdate := now.Add(-10 * time.Minute).Format(time.RFC3339)
	initialNS := makeNamespace("preview-1-api", "preview-1", "2h", "1.5", `[0.5]`, validUpdate, now.Add(-time.Hour), "true")
	blockedNS := hookedNamespace("blocked-ns", "blocked-env", validPreHooks, "")

	client := fake.NewSimpleClientset(initialNS, blockedNS)

	// Gate the initial List so we can verify /readyz returns 503 before initial discovery completes.
	listStarted := make(chan struct{})
	releaseList := make(chan struct{})
	var listCount atomic.Int32
	client.PrependReactor("list", "namespaces", func(k8stesting.Action) (bool, runtime.Object, error) {
		if listCount.Add(1) == 1 {
			close(listStarted)
			<-releaseList
		}
		return false, nil, nil
	})

	watch1 := watch.NewFake()
	watch2 := watch.NewFake()
	watch2Started := make(chan struct{})
	var watchCount atomic.Int32
	client.PrependWatchReactor("namespaces", func(k8stesting.Action) (bool, watch.Interface, error) {
		switch watchCount.Add(1) {
		case 1:
			return true, watch1, nil
		default:
			if watchCount.Load() == 2 {
				close(watch2Started)
			}
			return true, watch2, nil
		}
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	type startedInfo struct {
		healthAddr  string
		metricsAddr string
		health      *HealthServer
	}
	startedCh := make(chan startedInfo, 1)
	runErrCh := make(chan error, 1)

	go func() {
		err := runController(ctx, client, observabilityConfig{
			HealthAddr:           "127.0.0.1:0",
			MetricsEnabled:       true,
			MetricsAddr:          "127.0.0.1:0",
			MetricsPerEnvEnabled: true,
		}, func(healthAddr, metricsAddr string, health *HealthServer, _ *metrics.Metrics) {
			startedCh <- startedInfo{healthAddr: healthAddr, metricsAddr: metricsAddr, health: health}
		})
		runErrCh <- err
	}()

	info := <-startedCh
	<-listStarted

	httpClient := &http.Client{
		Timeout:   2 * time.Second,
		Transport: http.DefaultTransport.(*http.Transport).Clone(),
	}
	t.Cleanup(httpClient.CloseIdleConnections)

	// Before initial discovery completes: /healthz=200, /readyz=503.
	resp, err := httpClient.Get("http://" + info.healthAddr + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz = %d, want 200", resp.StatusCode)
	}

	resp, err = httpClient.Get("http://" + info.healthAddr + "/readyz")
	if err != nil {
		t.Fatalf("GET /readyz before discovery failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz before discovery = %d, want 503", resp.StatusCode)
	}

	// Unblock initial discovery -> /readyz becomes 200.
	close(releaseList)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := httpClient.Get("http://" + info.healthAddr + "/readyz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !info.health.IsReady() {
		t.Fatal("expected controller to become ready after initial discovery")
	}

	// Deliver a watch event and trigger a watch reconnect.
	watch1.Add(initialNS)
	watch1.Stop()

	select {
	case <-watch2Started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for watch reconnect")
	}

	// Scrape /metrics and verify Layer A, Layer B, watch event, and watch reconnect metrics.
	resp, err = httpClient.Get("http://" + info.metricsAddr + "/metrics")
	if err != nil {
		t.Fatalf("GET /metrics failed: %v", err)
	}
	bodyBytes, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("reading /metrics body failed: %v", err)
	}
	body := string(bodyBytes)
	for _, want := range []string{
		"kelm_managed_environments 1",
		"kelm_managed_namespaces 1",
		`kelm_blocked_environments{reason="hooks_disabled"} 1`,
		`kelm_blocked_environment_info{env="blocked-env",namespace="blocked-ns",reason="hooks_disabled"} 1`,
		`kelm_environment_namespaces{env="preview-1"} 1`,
		`kelm_watch_events_total{type="ADDED"} 1`,
		"kelm_watch_reconnects_total 1",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("GET /metrics missing %q\n%s", want, body)
		}
	}

	// Trigger graceful shutdown via context cancellation.
	httpClient.CloseIdleConnections()
	cancel()
	select {
	case err := <-runErrCh:
		if err != nil {
			t.Fatalf("runController returned error on graceful shutdown: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for graceful shutdown")
	}
	if info.health.IsReady() {
		t.Error("expected readiness to be false after shutdown")
	}
}

func TestRunControllerMetricsDisabledKeepsHealthProbesActive(t *testing.T) {
	resetHooksConfigEnv(t)
	client := fake.NewSimpleClientset()
	fakeWatch := watch.NewFake()
	client.PrependWatchReactor("namespaces", func(k8stesting.Action) (bool, watch.Interface, error) {
		return true, fakeWatch, nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	type startedInfo struct {
		healthAddr  string
		metricsAddr string
		health      *HealthServer
	}
	startedCh := make(chan startedInfo, 1)
	runErrCh := make(chan error, 1)

	go func() {
		runErrCh <- runController(ctx, client, observabilityConfig{
			HealthAddr:     "127.0.0.1:0",
			MetricsEnabled: false,
		}, func(healthAddr, metricsAddr string, health *HealthServer, _ *metrics.Metrics) {
			startedCh <- startedInfo{healthAddr: healthAddr, metricsAddr: metricsAddr, health: health}
		})
	}()

	info := <-startedCh
	if info.metricsAddr != "" {
		t.Fatalf("expected no metrics listener when MetricsEnabled=false, got %q", info.metricsAddr)
	}

	httpClient := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(2 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		resp, err := httpClient.Get("http://" + info.healthAddr + "/readyz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				ready = true
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !ready {
		t.Fatal("expected /readyz to return 200 when MetricsEnabled=false")
	}

	cancel()
	select {
	case err := <-runErrCh:
		if err != nil {
			t.Fatalf("runController returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for shutdown")
	}
}
