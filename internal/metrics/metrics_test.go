package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	dto "github.com/prometheus/client_model/go"
)

func gatherByName(t *testing.T, m *Metrics) map[string]*dto.MetricFamily {
	t.Helper()
	families, err := m.Registry().Gather()
	if err != nil {
		t.Fatalf("failed to gather metrics: %v", err)
	}
	byName := make(map[string]*dto.MetricFamily, len(families))
	for _, mf := range families {
		byName[mf.GetName()] = mf
	}
	return byName
}

func findMetric(mf *dto.MetricFamily, wantLabels map[string]string) *dto.Metric {
	if mf == nil {
		return nil
	}
	for _, metric := range mf.GetMetric() {
		if len(metric.GetLabel()) != len(wantLabels) {
			continue
		}
		matched := true
		for _, lp := range metric.GetLabel() {
			if want, ok := wantLabels[lp.GetName()]; !ok || want != lp.GetValue() {
				matched = false
				break
			}
		}
		if matched {
			return metric
		}
	}
	return nil
}

func assertGauge(t *testing.T, families map[string]*dto.MetricFamily, name string, labels map[string]string, want float64) {
	t.Helper()
	mf := families[name]
	if mf == nil {
		t.Fatalf("metric %q not found", name)
	}
	metric := findMetric(mf, labels)
	if metric == nil {
		t.Fatalf("metric %q with labels %v not found", name, labels)
	}
	if got := metric.GetGauge().GetValue(); got != want {
		t.Fatalf("metric %q labels %v = %v, want %v", name, labels, got, want)
	}
}

func assertCounter(t *testing.T, families map[string]*dto.MetricFamily, name string, labels map[string]string, want float64) {
	t.Helper()
	mf := families[name]
	if mf == nil {
		t.Fatalf("metric %q not found", name)
	}
	metric := findMetric(mf, labels)
	if metric == nil {
		t.Fatalf("metric %q with labels %v not found", name, labels)
	}
	if got := metric.GetCounter().GetValue(); got != want {
		t.Fatalf("metric %q labels %v = %v, want %v", name, labels, got, want)
	}
}

func assertHistogram(t *testing.T, families map[string]*dto.MetricFamily, name string, labels map[string]string, wantCount uint64, wantSum float64) {
	t.Helper()
	mf := families[name]
	if mf == nil {
		t.Fatalf("metric %q not found", name)
	}
	metric := findMetric(mf, labels)
	if metric == nil {
		t.Fatalf("metric %q with labels %v not found", name, labels)
	}
	h := metric.GetHistogram()
	if got := h.GetSampleCount(); got != wantCount {
		t.Fatalf("histogram %q labels %v sample count = %d, want %d", name, labels, got, wantCount)
	}
	if got := h.GetSampleSum(); got != wantSum {
		t.Fatalf("histogram %q labels %v sample sum = %v, want %v", name, labels, got, wantSum)
	}
}

func TestMetricsRegistrationBuildInfoAndHandler(t *testing.T) {
	m1 := New(Options{Version: "0.2.2", HooksEnabled: true, PerEnvEnabled: true})
	// Creating a second instance proves dedicated registries are used.
	m2 := New(Options{Version: "0.2.3", HooksEnabled: false, PerEnvEnabled: false})

	f1 := gatherByName(t, m1)
	assertGauge(t, f1, "kelm_build_info", map[string]string{
		"version":       "0.2.2",
		"hooks_enabled": "true",
	}, 1)

	if f1["go_goroutines"] == nil {
		t.Fatalf("expected go_goroutines to be registered")
	}
	if f1["process_start_time_seconds"] == nil {
		t.Fatalf("expected process_start_time_seconds to be registered")
	}

	f2 := gatherByName(t, m2)
	assertGauge(t, f2, "kelm_build_info", map[string]string{
		"version":       "0.2.3",
		"hooks_enabled": "false",
	}, 1)

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	m1.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	for _, expected := range []string{
		`kelm_build_info{hooks_enabled="true",version="0.2.2"} 1`,
		"go_goroutines",
		"process_start_time_seconds",
		"kelm_managed_environments 0",
		"kelm_managed_namespaces 0",
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("GET /metrics body missing %q", expected)
		}
	}
}

func TestMetricsLayerARecording(t *testing.T) {
	m := New(Options{Version: "0.2.2", HooksEnabled: true, PerEnvEnabled: false})

	m.IncActiveRemovals()
	m.IncActiveRemovals()
	m.DecActiveRemovals()

	m.RecordEnvironmentRemoval(RemovalResultSuccess)
	m.RecordEnvironmentRemoval(RemovalResultRetryScheduled)
	m.RecordEnvironmentRemoval(RemovalResultBlocked)

	m.RecordNamespaceDeletion("force-deleted", 12*time.Second)
	m.RecordNamespaceDeletion("deleted", -5*time.Second) // negative duration clamped to 0

	m.RecordHookExecution(HookPhasePre, HookOutcomeComplete, 4*time.Second)
	m.RecordHookExecution(HookPhasePre, "unexpected-state", 2*time.Second)
	m.RecordHookExecution(HookPhasePost, HookOutcomeFailed, 10*time.Second)

	m.RecordWatchEvent("ADDED")
	m.RecordWatchEvent("ADDED")
	m.RecordWatchEvent("MODIFIED")
	m.RecordWatchReconnect()
	m.RecordWatchReconnect()

	tsSuccess := time.Unix(1700000100, 0).UTC()
	m.RecordResync(ResyncResultSuccess, 250*time.Millisecond, tsSuccess)
	m.RecordResync(ResyncResultError, 500*time.Millisecond, time.Unix(1700000999, 0).UTC())

	families := gatherByName(t, m)

	assertGauge(t, families, "kelm_active_removals", nil, 1)
	assertCounter(t, families, "kelm_environment_removals_total", map[string]string{"result": "success"}, 1)
	assertCounter(t, families, "kelm_environment_removals_total", map[string]string{"result": "retry_scheduled"}, 1)
	assertCounter(t, families, "kelm_environment_removals_total", map[string]string{"result": "blocked"}, 1)

	assertCounter(t, families, "kelm_namespace_deletions_total", map[string]string{"state": "force-deleted"}, 1)
	assertHistogram(t, families, "kelm_namespace_deletion_duration_seconds", map[string]string{"state": "force-deleted"}, 1, 12)
	assertCounter(t, families, "kelm_namespace_deletions_total", map[string]string{"state": "deleted"}, 1)
	assertHistogram(t, families, "kelm_namespace_deletion_duration_seconds", map[string]string{"state": "deleted"}, 1, 0)

	assertCounter(t, families, "kelm_hook_executions_total", map[string]string{"phase": "pre", "outcome": "complete"}, 1)
	assertCounter(t, families, "kelm_hook_executions_total", map[string]string{"phase": "pre", "outcome": "unknown"}, 1)
	assertCounter(t, families, "kelm_hook_executions_total", map[string]string{"phase": "post", "outcome": "failed"}, 1)
	assertHistogram(t, families, "kelm_hook_duration_seconds", map[string]string{"phase": "pre"}, 2, 6)
	assertHistogram(t, families, "kelm_hook_duration_seconds", map[string]string{"phase": "post"}, 1, 10)

	assertCounter(t, families, "kelm_watch_events_total", map[string]string{"type": "ADDED"}, 2)
	assertCounter(t, families, "kelm_watch_events_total", map[string]string{"type": "MODIFIED"}, 1)
	assertCounter(t, families, "kelm_watch_reconnects_total", nil, 2)

	assertCounter(t, families, "kelm_resync_runs_total", map[string]string{"result": "success"}, 1)
	assertCounter(t, families, "kelm_resync_runs_total", map[string]string{"result": "error"}, 1)
	assertHistogram(t, families, "kelm_resync_duration_seconds", nil, 2, 0.75)
	// Error resync must not overwrite the last successful resync timestamp.
	assertGauge(t, families, "kelm_last_resync_timestamp_seconds", nil, float64(tsSuccess.Unix()))

	// Verify Layer A metrics never carry env or namespace labels.
	for name, mf := range families {
		if !strings.HasPrefix(name, "kelm_") {
			continue
		}
		for _, metric := range mf.GetMetric() {
			for _, lp := range metric.GetLabel() {
				if lp.GetName() == "env" || lp.GetName() == "namespace" {
					t.Errorf("Layer A metric %q unexpectedly has label %q", name, lp.GetName())
				}
			}
		}
	}
}

func TestMetricsNilSafety(t *testing.T) {
	var m *Metrics

	if m.Registry() != nil {
		t.Fatalf("expected nil registry for nil Metrics")
	}

	m.IncActiveRemovals()
	m.DecActiveRemovals()
	m.RecordEnvironmentRemoval(RemovalResultSuccess)
	m.RecordNamespaceDeletion("deleted", time.Second)
	m.RecordHookExecution(HookPhasePre, HookOutcomeComplete, time.Second)
	m.RecordWatchEvent("ADDED")
	m.RecordWatchReconnect()
	m.RecordResync(ResyncResultSuccess, time.Second, time.Now())
	m.ReplaceSnapshot(Snapshot{})
	m.UpsertEnv(EnvSnapshot{Name: "preview-1"})
	m.DeleteEnv("preview-1")
	m.SetBlockedEnv("preview-1", BlockedReasonHooksDisabled, []string{"preview-1-api"})
	m.ClearBlockedEnv("preview-1")
	m.SetInvalidNamespace("broken-env", "broken-ns")
	m.ClearInvalidNamespace("broken-ns")

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("nil Metrics Handler() status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestSnapshotCollectorLayerBEnabledAndRemoval(t *testing.T) {
	m := New(Options{Version: "0.2.2", HooksEnabled: true, PerEnvEnabled: true})

	exp1 := time.Unix(1700010000, 0).UTC()
	exp2 := time.Unix(1700020000, 0).UTC()
	nsSlice := []string{"preview-1-api", "preview-1-db", "preview-1-api"} // duplicate deduplicated

	m.ReplaceSnapshot(Snapshot{
		Envs: map[string]EnvSnapshot{
			"preview-1": {
				Name:         "preview-1",
				Namespaces:   nsSlice,
				TTLSeconds:   3600,
				ExpiresAt:    exp1,
				HasPreHooks:  true,
				HasPostHooks: false,
			},
			"preview-2": {
				Name:         "preview-2",
				Namespaces:   []string{"preview-2-web"},
				TTLSeconds:   7200,
				ExpiresAt:    exp2,
				HasPreHooks:  false,
				HasPostHooks: true,
			},
		},
	})

	// Mutate caller slice to verify snapshot made a defensive copy.
	nsSlice[0] = "mutated-ns"

	families := gatherByName(t, m)
	assertGauge(t, families, "kelm_managed_environments", nil, 2)
	assertGauge(t, families, "kelm_managed_namespaces", nil, 3)

	assertGauge(t, families, "kelm_environment_expiration_timestamp_seconds", map[string]string{"env": "preview-1"}, float64(exp1.Unix()))
	assertGauge(t, families, "kelm_environment_ttl_seconds", map[string]string{"env": "preview-1"}, 3600)
	assertGauge(t, families, "kelm_environment_namespaces", map[string]string{"env": "preview-1"}, 2)
	assertGauge(t, families, "kelm_environment_info", map[string]string{
		"env":            "preview-1",
		"has_pre_hooks":  "true",
		"has_post_hooks": "false",
	}, 1)
	assertGauge(t, families, "kelm_environment_namespace_info", map[string]string{
		"env":       "preview-1",
		"namespace": "preview-1-api",
	}, 1)
	assertGauge(t, families, "kelm_environment_namespace_info", map[string]string{
		"env":       "preview-1",
		"namespace": "preview-1-db",
	}, 1)

	// Delete preview-1 and verify all its Layer B series disappear immediately on next scrape.
	m.DeleteEnv("preview-1")

	families = gatherByName(t, m)
	assertGauge(t, families, "kelm_managed_environments", nil, 1)
	assertGauge(t, families, "kelm_managed_namespaces", nil, 1)

	for _, name := range []string{
		"kelm_environment_expiration_timestamp_seconds",
		"kelm_environment_ttl_seconds",
		"kelm_environment_namespaces",
		"kelm_environment_info",
		"kelm_environment_namespace_info",
	} {
		mf := families[name]
		if mf == nil {
			t.Fatalf("expected metric %q to still exist for preview-2", name)
		}
		for _, metric := range mf.GetMetric() {
			for _, lp := range metric.GetLabel() {
				if lp.GetName() == "env" && lp.GetValue() == "preview-1" {
					t.Fatalf("stale Layer B series found for removed env preview-1 in %q", name)
				}
			}
		}
	}
}

func TestSnapshotCollectorLayerBDisabled(t *testing.T) {
	m := New(Options{Version: "0.2.2", HooksEnabled: false, PerEnvEnabled: false})

	m.UpsertEnv(EnvSnapshot{
		Name:       "preview-1",
		Namespaces: []string{"preview-1-api", "preview-1-db"},
		TTLSeconds: 3600,
		ExpiresAt:  time.Unix(1700010000, 0).UTC(),
	})
	m.SetBlockedEnv("blocked-1", BlockedReasonInvalidHooks, []string{"blocked-1-api"})
	m.SetInvalidNamespace("bad-ttl", "bad-ttl-ns")

	families := gatherByName(t, m)
	assertGauge(t, families, "kelm_managed_environments", nil, 1)
	assertGauge(t, families, "kelm_managed_namespaces", nil, 2)
	assertGauge(t, families, "kelm_blocked_environments", map[string]string{"reason": BlockedReasonInvalidHooks}, 1)
	assertGauge(t, families, "kelm_blocked_environments", map[string]string{"reason": BlockedReasonInvalidAnnotations}, 1)

	for _, layerBName := range []string{
		"kelm_environment_expiration_timestamp_seconds",
		"kelm_environment_ttl_seconds",
		"kelm_environment_namespaces",
		"kelm_environment_info",
		"kelm_environment_namespace_info",
		"kelm_blocked_environment_info",
	} {
		if families[layerBName] != nil {
			t.Fatalf("expected Layer B metric %q to be omitted when PerEnvEnabled=false", layerBName)
		}
	}
}

func TestSnapshotCollectorBlockedReasonsAndZeroing(t *testing.T) {
	m := New(Options{Version: "0.2.2", HooksEnabled: false, PerEnvEnabled: true})

	// Initial empty snapshot still emits 0 for all five known reasons.
	families := gatherByName(t, m)
	for _, reason := range knownBlockedReasons {
		assertGauge(t, families, "kelm_blocked_environments", map[string]string{"reason": reason}, 0)
	}

	// Populate all five blocked reasons via ReplaceSnapshot.
	blockedHookNamespaces := []string{"env-bad-hooks-db", "env-bad-hooks-api", "env-bad-hooks-api"}
	m.ReplaceSnapshot(Snapshot{
		BlockedEnvs: map[string]BlockedEnvSnapshot{
			"env-bad-hooks": {
				Name:       "env-bad-hooks",
				Reason:     BlockedReasonInvalidHooks,
				Namespaces: blockedHookNamespaces,
			},
			"env-hooks-off-1": {
				Name:       "env-hooks-off-1",
				Reason:     BlockedReasonHooksDisabled,
				Namespaces: []string{"env-hooks-off-1-ns"},
			},
			"env-hooks-off-2": {
				Name:       "env-hooks-off-2",
				Reason:     BlockedReasonHooksDisabled,
				Namespaces: []string{"env-hooks-off-2-ns"},
			},
			"env-protected-ns": {
				Name:       "env-protected-ns",
				Reason:     BlockedReasonProtectedNamespace,
				Namespaces: []string{"kelm", "env-protected-app"},
			},
			"env-empty": {
				Name:   "env-empty",
				Reason: BlockedReasonNoTargets,
			},
		},
		InvalidNamespaces: map[string]InvalidNamespaceSnapshot{
			"broken-ns-1": {EnvName: "broken-env-1", Namespace: "broken-ns-1"},
			"broken-ns-2": {Namespace: "broken-ns-2"}, // empty EnvName falls back to Namespace
		},
	})
	// Mutate caller slice to verify defensive copy.
	blockedHookNamespaces[0] = "mutated-ns"

	families = gatherByName(t, m)
	assertGauge(t, families, "kelm_blocked_environments", map[string]string{"reason": BlockedReasonInvalidAnnotations}, 2)
	assertGauge(t, families, "kelm_blocked_environments", map[string]string{"reason": BlockedReasonInvalidHooks}, 1)
	assertGauge(t, families, "kelm_blocked_environments", map[string]string{"reason": BlockedReasonHooksDisabled}, 2)
	assertGauge(t, families, "kelm_blocked_environments", map[string]string{"reason": BlockedReasonProtectedNamespace}, 1)
	assertGauge(t, families, "kelm_blocked_environments", map[string]string{"reason": BlockedReasonNoTargets}, 1)

	assertGauge(t, families, "kelm_blocked_environment_info", map[string]string{
		"env":       "env-bad-hooks",
		"namespace": "env-bad-hooks-api",
		"reason":    BlockedReasonInvalidHooks,
	}, 1)
	assertGauge(t, families, "kelm_blocked_environment_info", map[string]string{
		"env":       "env-bad-hooks",
		"namespace": "env-bad-hooks-db",
		"reason":    BlockedReasonInvalidHooks,
	}, 1)
	assertGauge(t, families, "kelm_blocked_environment_info", map[string]string{
		"env":       "env-hooks-off-1",
		"namespace": "env-hooks-off-1-ns",
		"reason":    BlockedReasonHooksDisabled,
	}, 1)
	assertGauge(t, families, "kelm_blocked_environment_info", map[string]string{
		"env":       "env-protected-ns",
		"namespace": "kelm",
		"reason":    BlockedReasonProtectedNamespace,
	}, 1)
	assertGauge(t, families, "kelm_blocked_environment_info", map[string]string{
		"env":       "env-protected-ns",
		"namespace": "env-protected-app",
		"reason":    BlockedReasonProtectedNamespace,
	}, 1)
	assertGauge(t, families, "kelm_blocked_environment_info", map[string]string{
		"env":       "env-empty",
		"namespace": "",
		"reason":    BlockedReasonNoTargets,
	}, 1)
	assertGauge(t, families, "kelm_blocked_environment_info", map[string]string{
		"env":       "broken-env-1",
		"namespace": "broken-ns-1",
		"reason":    BlockedReasonInvalidAnnotations,
	}, 1)
	assertGauge(t, families, "kelm_blocked_environment_info", map[string]string{
		"env":       "broken-ns-2",
		"namespace": "broken-ns-2",
		"reason":    BlockedReasonInvalidAnnotations,
	}, 1)

	// Upserting a previously blocked env clears its blocked status automatically.
	m.UpsertEnv(EnvSnapshot{
		Name:       "env-bad-hooks",
		Namespaces: []string{"env-bad-hooks-app"},
		TTLSeconds: 600,
		ExpiresAt:  time.Unix(1700005000, 0).UTC(),
	})
	m.ClearInvalidNamespace("broken-ns-1")
	m.ClearInvalidNamespace("broken-ns-2")
	m.DeleteEnv("env-hooks-off-1")
	m.ClearBlockedEnv("env-hooks-off-2")
	m.DeleteEnv("env-protected-ns")
	m.DeleteEnv("env-empty")

	families = gatherByName(t, m)
	assertGauge(t, families, "kelm_managed_environments", nil, 1)
	for _, reason := range knownBlockedReasons {
		assertGauge(t, families, "kelm_blocked_environments", map[string]string{"reason": reason}, 0)
	}
	if families["kelm_blocked_environment_info"] != nil {
		t.Fatalf("expected kelm_blocked_environment_info to be omitted once all blocked entries are resolved")
	}

	// Moving an active env to blocked removes it from active envs and emits blocked info.
	m.SetBlockedEnv("env-bad-hooks", BlockedReasonHooksDisabled, []string{"env-bad-hooks-app"})
	families = gatherByName(t, m)
	assertGauge(t, families, "kelm_managed_environments", nil, 0)
	assertGauge(t, families, "kelm_blocked_environments", map[string]string{"reason": BlockedReasonHooksDisabled}, 1)
	assertGauge(t, families, "kelm_blocked_environment_info", map[string]string{
		"env":       "env-bad-hooks",
		"namespace": "env-bad-hooks-app",
		"reason":    BlockedReasonHooksDisabled,
	}, 1)
}

func TestSnapshotCollectorConcurrentAccess(t *testing.T) {
	m := New(Options{Version: "0.2.2", HooksEnabled: true, PerEnvEnabled: true})

	var wg sync.WaitGroup
	for i := range 4 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for range 50 {
				m.UpsertEnv(EnvSnapshot{
					Name:       "preview-1",
					Namespaces: []string{"ns-a", "ns-b"},
					TTLSeconds: 1800,
					ExpiresAt:  time.Now().Add(time.Minute),
				})
				m.SetBlockedEnv("preview-2", BlockedReasonHooksDisabled, []string{"preview-2-ns"})
				m.SetInvalidNamespace("bad-env", "bad-ns")
				m.ClearInvalidNamespace("bad-ns")
				m.DeleteEnv("preview-2")
				if id == 0 {
					m.ReplaceSnapshot(Snapshot{
						Envs: map[string]EnvSnapshot{
							"preview-1": {
								Name:       "preview-1",
								Namespaces: []string{"ns-a"},
								TTLSeconds: 1800,
								ExpiresAt:  time.Now().Add(time.Minute),
							},
						},
					})
				}
			}
		}(i)
	}

	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
				rec := httptest.NewRecorder()
				m.Handler().ServeHTTP(rec, req)
				if rec.Code != http.StatusOK {
					t.Errorf("concurrent scrape status = %d, want %d", rec.Code, http.StatusOK)
				}
			}
		}()
	}

	wg.Wait()
}
