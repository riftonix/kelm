package kelm

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"kelm/internal/metrics"
	"kelm/internal/timer"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestHandleNamespace(t *testing.T) {
	validTime := time.Now().UTC().Format(time.RFC3339)
	notificationFactors, _ := json.Marshal([]float64{0.5, 0.8})

	baseNamespace := core.Namespace{
		ObjectMeta: meta.ObjectMeta{
			Name: "test-ns",
			Labels: map[string]string{
				"kelm.riftonix.io/managed":  "true",
				"kelm.riftonix.io/env.name": "env1",
			},
			Annotations: map[string]string{
				"kelm.riftonix.io/ttl.removal":             "1h",
				"kelm.riftonix.io/ttl.replenishRatio":      "1.5",
				"kelm.riftonix.io/ttl.notificationFactors": string(notificationFactors),
				"kelm.riftonix.io/updateTimestamp":         validTime,
			},
			CreationTimestamp: meta.Time{Time: time.Now().Add(-2 * time.Hour)},
		},
	}

	t.Run("valid namespace", func(t *testing.T) {
		namespace, err := handleNamespace(baseNamespace)
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		if namespace.Name != "test-ns" || namespace.EnvName != "env1" || namespace.Ttl != "1h" {
			t.Errorf("Unexpected RawEnvPart: %+v", namespace)
		}
		if len(namespace.NotificationFactors) != 2 || namespace.NotificationFactors[0] != 0.5 {
			t.Errorf("Unexpected NotificationFactors: %+v", namespace.NotificationFactors)
		}
	})

	t.Run("not managed", func(t *testing.T) {
		ns := baseNamespace
		ns.Labels["kelm.riftonix.io/managed"] = "false"
		_, err := handleNamespace(ns)
		if err == nil || err.Error() == "" {
			t.Error("Expected error for not managed namespace")
		}
	})

	t.Run("missing env.name", func(t *testing.T) {
		ns := baseNamespace
		delete(ns.Labels, "kelm.riftonix.io/env.name")
		_, err := handleNamespace(ns)
		if err == nil || err.Error() == "" {
			t.Error("Expected error for missing env.name")
		}
	})

	t.Run("missing ttl", func(t *testing.T) {
		ns := baseNamespace
		delete(ns.Annotations, "kelm.riftonix.io/ttl.removal")
		_, err := handleNamespace(ns)
		if err == nil || err.Error() == "" {
			t.Error("Expected error for missing ttl.removal")
		}
	})

	t.Run("bad replenishRatio", func(t *testing.T) {
		ns := baseNamespace
		ns.Annotations["kelm.riftonix.io/ttl.replenishRatio"] = "bad"
		_, err := handleNamespace(ns)
		if err == nil || err.Error() == "" {
			t.Error("Expected error for bad replenishRatio")
		}
	})

	t.Run("bad notificationFactors", func(t *testing.T) {
		ns := baseNamespace
		ns.Annotations["kelm.riftonix.io/ttl.notificationFactors"] = "notjson"
		_, err := handleNamespace(ns)
		if err == nil || err.Error() == "" {
			t.Error("Expected error for bad notificationFactors")
		}
	})

	t.Run("bad updateTimestamp", func(t *testing.T) {
		ns := baseNamespace
		ns.Annotations["kelm.riftonix.io/updateTimestamp"] = "badtime"
		_, err := handleNamespace(ns)
		if err == nil || err.Error() == "" {
			t.Error("Expected error for bad updateTimestamp")
		}
	})
}

func TestUpdateRawEnv(t *testing.T) {
	// Prepare base RawEnv and RawEnvPart
	baseTime := time.Now().Add(-3 * time.Hour).UTC()
	updateTime := time.Now().Add(-1 * time.Hour).UTC()
	baseNamespace := core.Namespace{
		ObjectMeta: meta.ObjectMeta{
			Name:              "ns1",
			CreationTimestamp: meta.Time{Time: baseTime},
		},
	}
	part := RawEnvPart{
		Name:                "ns1",
		IsManaged:           true,
		EnvName:             "env1",
		Ttl:                 "2h",
		ReplenishRatio:      1.5,
		NotificationFactors: []float64{0.5, 0.8},
		NsData:              baseNamespace,
		CreationTimestamp:   baseTime,
		UpdateTimestamp:     updateTime,
	}

	t.Run("first update, empty RawEnv", func(t *testing.T) {
		var newRawEnv RawEnv
		updatedRawEnv := updateRawEnv(newRawEnv, part)
		if updatedRawEnv.Name != "env1" {
			t.Errorf("Expected Name 'env1', got %q", updatedRawEnv.Name)
		}
		if len(updatedRawEnv.Namespaces) != 1 || updatedRawEnv.Namespaces[0].Name != "ns1" {
			t.Errorf("Expected Namespaces with ns1, got %+v", updatedRawEnv.Namespaces)
		}
		if updatedRawEnv.Ttl != "2h" {
			t.Errorf("Expected Ttl '2h', got %q", updatedRawEnv.Ttl)
		}
		if updatedRawEnv.ReplenishRatio != 1.5 {
			t.Errorf("Expected ReplenishRatio 1.5, got %v", updatedRawEnv.ReplenishRatio)
		}
		if len(updatedRawEnv.NotificationFactors) != 2 {
			t.Errorf("Expected 2 NotificationFactors, got %d", len(updatedRawEnv.NotificationFactors))
		}
		if !updatedRawEnv.CreationTimestamp.Equal(baseTime) {
			t.Errorf("Expected CreationTimestamp %v, got %v", baseTime, updatedRawEnv.CreationTimestamp)
		}
		if !updatedRawEnv.UpdateTimestamp.Equal(updateTime) {
			t.Errorf("Expected UpdateTimestamp %v, got %v", updateTime, updatedRawEnv.UpdateTimestamp)
		}
	})

	t.Run("merge with existing RawEnv", func(t *testing.T) {
		// Existing env with different values
		existingRawEnv := RawEnv{
			Name:                "env1",
			Namespaces:          []core.Namespace{{ObjectMeta: meta.ObjectMeta{Name: "ns0"}}},
			Ttl:                 "1h",
			ReplenishRatio:      1.0,
			NotificationFactors: []float64{0.5, 0.9},
			CreationTimestamp:   baseTime.Add(-1 * time.Hour),
			UpdateTimestamp:     updateTime.Add(-30 * time.Minute),
		}
		updatedRawEnv := updateRawEnv(existingRawEnv, part)
		if len(updatedRawEnv.Namespaces) != 2 {
			t.Errorf("Expected 2 Namespaces, got %d", len(updatedRawEnv.Namespaces))
		}
		if updatedRawEnv.Ttl != "2h" {
			t.Errorf("Expected Ttl '2h' (max), got %q", updatedRawEnv.Ttl)
		}
		if updatedRawEnv.ReplenishRatio != 1.5 {
			t.Errorf("Expected ReplenishRatio 1.5 (max), got %v", updatedRawEnv.ReplenishRatio)
		}
		// NotificationFactors should be sorted and unique
		expectedFactors := []float64{0.5, 0.8, 0.9}
		if len(updatedRawEnv.NotificationFactors) != 3 {
			t.Errorf("Expected 3 NotificationFactors, got %d", len(updatedRawEnv.NotificationFactors))
		}
		for i, v := range expectedFactors {
			if updatedRawEnv.NotificationFactors[i] != v {
				t.Errorf("Expected NotificationFactors[%d]=%v, got %v", i, v, updatedRawEnv.NotificationFactors[i])
			}
		}
		// CreationTimestamp and UpdateTimestamp should be max of both
		if !updatedRawEnv.CreationTimestamp.Equal(baseTime) {
			t.Errorf("Expected CreationTimestamp %v, got %v", baseTime, updatedRawEnv.CreationTimestamp)
		}
		if !updatedRawEnv.UpdateTimestamp.Equal(updateTime) {
			t.Errorf("Expected UpdateTimestamp %v, got %v", updateTime, updatedRawEnv.UpdateTimestamp)
		}
	})
}

func makeNamespace(name, envName, ttl, replenishRatio, notificationFactors, updateTimestamp string, creation time.Time, managed string) *core.Namespace {
	return &core.Namespace{
		ObjectMeta: meta.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				"kelm.riftonix.io/managed":  managed,
				"kelm.riftonix.io/env.name": envName,
			},
			Annotations: map[string]string{
				"kelm.riftonix.io/ttl.removal":             ttl,
				"kelm.riftonix.io/ttl.replenishRatio":      replenishRatio,
				"kelm.riftonix.io/ttl.notificationFactors": notificationFactors,
				"kelm.riftonix.io/updateTimestamp":         updateTimestamp,
			},
			CreationTimestamp: meta.Time{Time: creation},
		},
	}
}

func makeZarfNamespace(name, envName, ttl, replenishRatio, notificationFactors, updateTimestamp string, creation time.Time, packageName string) *core.Namespace {
	ns := makeNamespace(name, envName, ttl, replenishRatio, notificationFactors, updateTimestamp, creation, "true")
	ns.Labels["zarf.dev/agent"] = "enabled"
	ns.Annotations["zarf.dev/package.name"] = packageName
	return ns
}

func TestGetEnvs(t *testing.T) {
	validTime := time.Now().UTC().Format(time.RFC3339)
	notificationFactors, _ := json.Marshal([]float64{0.5, 0.8})

	t.Run("single valid namespace", func(t *testing.T) {
		client := fake.NewSimpleClientset(
			makeNamespace("ns1", "env1", "1h", "1.5", string(notificationFactors), validTime, time.Now().Add(-2*time.Hour), "true"),
		)
		labelsSet := labels.Set{"kelm.riftonix.io/managed": "true"}
		envs, err := getEnvs(client, labelsSet)
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		if len(envs) != 1 {
			t.Fatalf("Expected 1 env, got %d", len(envs))
		}
		if envs["env1"].Name != "env1" {
			t.Errorf("Expected env name 'env1', got %s", envs["env1"].Name)
		}
		if len(envs["env1"].Namespaces) != 1 || envs["env1"].Namespaces[0] != "ns1" {
			t.Errorf("Expected namespace 'ns1', got %+v", envs["env1"].Namespaces)
		}
	})

	t.Run("multiple namespaces, different envs", func(t *testing.T) {
		client := fake.NewSimpleClientset(
			makeNamespace("ns1", "env1", "1h", "1.5", string(notificationFactors), validTime, time.Now().Add(-2*time.Hour), "true"),
			makeNamespace("ns2", "env2", "2h", "2.0", string(notificationFactors), validTime, time.Now().Add(-1*time.Hour), "true"),
		)
		labelsSet := labels.Set{"kelm.riftonix.io/managed": "true"}
		envs, err := getEnvs(client, labelsSet)
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		if len(envs) != 2 {
			t.Fatalf("Expected 2 envs, got %d", len(envs))
		}
		if envs["env1"].Name != "env1" || envs["env2"].Name != "env2" {
			t.Errorf("Unexpected env names: %+v", envs)
		}
	})

	t.Run("one env with two namespaces", func(t *testing.T) {
		client := fake.NewSimpleClientset(
			makeNamespace("ns1", "env1", "1h", "1.5", `[0.5,0.8]`, time.Now().UTC().Format(time.RFC3339), time.Now().Add(-2*time.Hour), "true"),
			makeNamespace("ns2", "env1", "2h", "2.0", `[0.5,0.8]`, time.Now().UTC().Format(time.RFC3339), time.Now().Add(-1*time.Hour), "true"),
		)
		labelsSet := labels.Set{"kelm.riftonix.io/managed": "true"}
		envs, err := getEnvs(client, labelsSet)
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		if len(envs) != 1 {
			t.Fatalf("Expected 1 env, got %d", len(envs))
		}
		env, ok := envs["env1"]
		if !ok {
			t.Fatalf("Expected env1 to be present, got %+v", envs)
		}
		if len(env.Namespaces) != 2 {
			t.Errorf("Expected 2 namespaces in env1, got %d: %+v", len(env.Namespaces), env.Namespaces)
		}
		nsMap := map[string]bool{}
		for _, ns := range env.Namespaces {
			nsMap[ns] = true
		}
		if !nsMap["ns1"] || !nsMap["ns2"] {
			t.Errorf("Expected namespaces ns1 and ns2, got %+v", env.Namespaces)
		}
	})

	t.Run("namespace with invalid annotation is skipped", func(t *testing.T) {
		client := fake.NewSimpleClientset(
			makeNamespace("ns1", "env1", "1h", "bad", string(notificationFactors), validTime, time.Now().Add(-2*time.Hour), "true"),
			makeNamespace("ns2", "env2", "2h", "2.0", string(notificationFactors), validTime, time.Now().Add(-1*time.Hour), "true"),
		)
		labelsSet := labels.Set{"kelm.riftonix.io/managed": "true"}
		envs, err := getEnvs(client, labelsSet)
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		if len(envs) != 1 {
			t.Fatalf("Expected 1 env, got %d", len(envs))
		}
		if _, ok := envs["env2"]; !ok {
			t.Errorf("Expected env2 to be present, got %+v", envs)
		}
	})

	t.Run("legacy Zarf metadata uses ordinary removal", func(t *testing.T) {
		t.Setenv("ZARF_ENABLED", "true")
		client := fake.NewSimpleClientset(
			makeZarfNamespace("ns1", "env1", "1h", "1.5", string(notificationFactors), validTime, time.Now().Add(-2*time.Hour), "my-pkg"),
		)
		envs, err := getEnvs(client, labels.Set{"kelm.riftonix.io/managed": "true"})
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		env, ok := envs["env1"]
		if !ok {
			t.Fatal("Expected env1 to be present")
		}
		if env.Hooks != nil {
			t.Error("Expected ordinary removal without a hook plan")
		}
	})

	t.Run("client returns error", func(t *testing.T) {
		// Use a fake client that returns error on List
		client := &fake.Clientset{}
		client.PrependReactor("list", "namespaces", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
			return true, nil, errors.New("list error")
		})
		labelsSet := labels.Set{"kelm.riftonix.io/managed": "true"}
		_, err := getEnvs(client, labelsSet)
		if err == nil {
			t.Fatal("Expected error from client, got nil")
		}
	})
}

func TestGetEnvsRemovalExpiryUsesLatestGroupActivity(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	tests := []struct {
		name         string
		first        *core.Namespace
		second       *core.Namespace
		expectedBase time.Time
	}{
		{
			name: "latest update is later than latest creation",
			first: makeNamespace(
				"ns1", "env1", "10h", "1.5", `[0.5]`,
				now.Add(-time.Hour).Format(time.RFC3339), now.Add(-4*time.Hour), "true",
			),
			second: makeNamespace(
				"ns2", "env1", "10h", "1.5", `[0.5]`,
				now.Add(-3*time.Hour).Format(time.RFC3339), now.Add(-2*time.Hour), "true",
			),
			expectedBase: now.Add(-time.Hour),
		},
		{
			name: "latest creation is later than latest update",
			first: makeNamespace(
				"ns1", "env1", "10h", "1.5", `[0.5]`,
				now.Add(-5*time.Hour).Format(time.RFC3339), now.Add(-time.Hour), "true",
			),
			second: makeNamespace(
				"ns2", "env1", "10h", "1.5", `[0.5]`,
				now.Add(-2*time.Hour).Format(time.RFC3339), now.Add(-3*time.Hour), "true",
			),
			expectedBase: now.Add(-time.Hour),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			envs, err := getEnvs(
				fake.NewSimpleClientset(test.first, test.second),
				labels.Set{"kelm.riftonix.io/managed": "true"},
			)
			if err != nil {
				t.Fatalf("Expected no error, got %v", err)
			}
			expected, err := timer.GetDuration(test.expectedBase, "10h", 1)
			if err != nil {
				t.Fatalf("Expected valid test TTL, got %v", err)
			}
			actual := envs["env1"].RemainingTtl
			delta := actual - expected
			if delta < 0 {
				delta = -delta
			}
			if delta > time.Second {
				t.Errorf("Expected remaining TTL %v from %v, got %v", expected, test.expectedBase, actual)
			}
		})
	}
}

func TestCollectEnvsPopulatesTTLAndExpiresAt(t *testing.T) {
	resetHooksConfigEnv(t)
	now := time.Now().UTC().Truncate(time.Second)
	updateTime := now.Add(-30 * time.Minute)
	creationTime := now.Add(-2 * time.Hour)

	client := fake.NewSimpleClientset(
		makeNamespace("ns1", "env1", "2h", "1.5", `[0.5]`, updateTime.Format(time.RFC3339), creationTime, "true"),
		makeNamespace("ns2", "env1", "4h", "1.5", `[0.5]`, now.Add(-1*time.Hour).Format(time.RFC3339), now.Add(-1*time.Hour), "true"),
	)

	res, err := collectEnvs(client, labels.Set{"kelm.riftonix.io/managed": "true"})
	if err != nil {
		t.Fatalf("collectEnvs returned error: %v", err)
	}
	env, ok := res.Envs["env1"]
	if !ok {
		t.Fatalf("expected env1 to be present")
	}
	if env.Ttl != 4*time.Hour {
		t.Errorf("env.Ttl = %v, want 4h", env.Ttl)
	}
	wantExpiresAt := updateTime.Add(4 * time.Hour)
	if !env.ExpiresAt.Equal(wantExpiresAt) {
		t.Errorf("env.ExpiresAt = %v, want %v", env.ExpiresAt, wantExpiresAt)
	}
	if len(res.BlockedEnvs) != 0 || len(res.InvalidNamespaces) != 0 {
		t.Errorf("expected no blocked envs or invalid namespaces, got blocked=%v invalid=%v", res.BlockedEnvs, res.InvalidNamespaces)
	}
}

func TestCollectEnvsReportsBlockedReasons(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	validUpdate := now.Add(-10 * time.Minute).Format(time.RFC3339)

	t.Run("invalid annotations, invalid hooks, and protected namespace", func(t *testing.T) {
		resetHooksConfigEnv(t)
		t.Setenv("HOOKS_ENABLED", "true")
		t.Setenv("HOOKS_SERVICE_ACCOUNT_NAME", "hook-runner")

		client := fake.NewSimpleClientset(
			makeNamespace("good-ns", "good-env", "1h", "1.5", `[0.5]`, validUpdate, now.Add(-time.Hour), "true"),
			makeNamespace("bad-ttl-ns", "bad-ttl-env", "not-a-duration", "1.5", `[0.5]`, validUpdate, now.Add(-time.Hour), "true"),
			makeNamespace("missing-env-ns", "", "1h", "1.5", `[0.5]`, validUpdate, now.Add(-time.Hour), "true"),
			hookedNamespace("bad-hooks-ns", "bad-hooks-env", "- name: [", ""),
			makeNamespace(kelmNamespace, "protected-env", "1h", "1.5", `[0.5]`, validUpdate, now.Add(-time.Hour), "true"),
			hookedNamespace("protected-member", "protected-env", validPreHooks, ""),
		)

		res, err := collectEnvs(client, labels.Set{"kelm.riftonix.io/managed": "true"})
		if err != nil {
			t.Fatalf("collectEnvs returned error: %v", err)
		}
		if _, ok := res.Envs["good-env"]; !ok {
			t.Errorf("expected good-env to be active")
		}
		wantBadTTL := metrics.InvalidNamespaceSnapshot{EnvName: "bad-ttl-env", Namespace: "bad-ttl-ns"}
		if got, ok := res.InvalidNamespaces["bad-ttl-ns"]; !ok || got != wantBadTTL {
			t.Errorf("InvalidNamespaces[bad-ttl-ns] = %+v (ok=%v), want %+v", got, ok, wantBadTTL)
		}
		wantMissingEnv := metrics.InvalidNamespaceSnapshot{EnvName: "missing-env-ns", Namespace: "missing-env-ns"}
		if got, ok := res.InvalidNamespaces["missing-env-ns"]; !ok || got != wantMissingEnv {
			t.Errorf("InvalidNamespaces[missing-env-ns] = %+v (ok=%v), want %+v", got, ok, wantMissingEnv)
		}
		gotBadHooks := res.BlockedEnvs["bad-hooks-env"]
		if gotBadHooks.Reason != metrics.BlockedReasonInvalidHooks || !slices.Equal(gotBadHooks.Namespaces, []string{"bad-hooks-ns"}) {
			t.Errorf("bad-hooks-env = %+v, want reason=%q namespaces=[bad-hooks-ns]", gotBadHooks, metrics.BlockedReasonInvalidHooks)
		}
		gotProtected := res.BlockedEnvs["protected-env"]
		if gotProtected.Reason != metrics.BlockedReasonProtectedNamespace || !slices.Equal(gotProtected.Namespaces, []string{kelmNamespace, "protected-member"}) {
			t.Errorf("protected-env = %+v, want reason=%q namespaces=[kelm protected-member]", gotProtected, metrics.BlockedReasonProtectedNamespace)
		}
	})

	t.Run("hooks disabled and no targets", func(t *testing.T) {
		resetHooksConfigEnv(t)
		client := fake.NewSimpleClientset(
			hookedNamespace("hooked-ns", "hooks-disabled-env", validPreHooks, ""),
			makeNamespace(kelmNamespace, "no-targets-env", "1h", "1.5", `[0.5]`, validUpdate, now.Add(-time.Hour), "true"),
		)

		res, err := collectEnvs(client, labels.Set{"kelm.riftonix.io/managed": "true"})
		if err != nil {
			t.Fatalf("collectEnvs returned error: %v", err)
		}
		gotHooksDisabled := res.BlockedEnvs["hooks-disabled-env"]
		if gotHooksDisabled.Reason != metrics.BlockedReasonHooksDisabled || !slices.Equal(gotHooksDisabled.Namespaces, []string{"hooked-ns"}) {
			t.Errorf("hooks-disabled-env = %+v, want reason=%q namespaces=[hooked-ns]", gotHooksDisabled, metrics.BlockedReasonHooksDisabled)
		}
		gotNoTargets := res.BlockedEnvs["no-targets-env"]
		if gotNoTargets.Reason != metrics.BlockedReasonNoTargets || !slices.Equal(gotNoTargets.Namespaces, []string{kelmNamespace}) {
			t.Errorf("no-targets-env = %+v, want reason=%q namespaces=[kelm]", gotNoTargets, metrics.BlockedReasonNoTargets)
		}
	})
}
