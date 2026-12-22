package kelm

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"kelm/internal/metrics"
	"kelm/internal/timer"

	"github.com/sirupsen/logrus"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestHandleNamespace(t *testing.T) {
	validTimeParsed := time.Now().UTC().Truncate(time.Second)
	validTime := validTimeParsed.Format(time.RFC3339)

	captureWarnLogs := func(t *testing.T) *bytes.Buffer {
		t.Helper()
		var buf bytes.Buffer
		origOut := logrus.StandardLogger().Out
		origLevel := logrus.GetLevel()
		logrus.SetOutput(&buf)
		logrus.SetLevel(logrus.WarnLevel)
		t.Cleanup(func() {
			logrus.SetOutput(origOut)
			logrus.SetLevel(origLevel)
		})
		return &buf
	}

	newBaseNamespace := func() core.Namespace {
		return core.Namespace{
			ObjectMeta: meta.ObjectMeta{
				Name: "test-ns",
				Labels: map[string]string{
					"kelm.riftonix.io/managed":  "true",
					"kelm.riftonix.io/env.name": "env1",
				},
				Annotations: map[string]string{
					"kelm.riftonix.io/ttl.removal":      "1h",
					"kelm.riftonix.io/ttl.refreshed-at": validTime,
				},
				CreationTimestamp: meta.Time{Time: time.Now().Add(-2 * time.Hour)},
			},
		}
	}

	t.Run("valid namespace", func(t *testing.T) {
		resetRuntimeConfigEnv(t)
		logs := captureWarnLogs(t)
		namespace, err := handleNamespace(newBaseNamespace())
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		if namespace.Name != "test-ns" || namespace.EnvName != "env1" || namespace.Ttl != "1h" {
			t.Errorf("Unexpected RawEnvPart: %+v", namespace)
		}
		if !namespace.UpdateTimestamp.Equal(validTimeParsed) {
			t.Errorf("UpdateTimestamp = %v, want %v", namespace.UpdateTimestamp, validTimeParsed)
		}
		if logs.Len() != 0 {
			t.Errorf("Expected no deprecation warning for ttl.refreshed-at, got %q", logs.String())
		}
	})

	t.Run("minimal managed namespace uses defaults", func(t *testing.T) {
		resetRuntimeConfigEnv(t)
		ns := core.Namespace{
			ObjectMeta: meta.ObjectMeta{
				Name: "minimal-ns",
				Labels: map[string]string{
					"kelm.riftonix.io/managed": "true",
				},
				CreationTimestamp: meta.Time{Time: time.Now().Add(-time.Hour)},
			},
		}
		part, err := handleNamespace(ns)
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		if part.EnvName != "minimal-ns:standalone" {
			t.Errorf("EnvName = %q, want %q", part.EnvName, "minimal-ns:standalone")
		}
		if part.Ttl != "24h" {
			t.Errorf("Ttl = %q, want %q", part.Ttl, "24h")
		}
		if !part.UpdateTimestamp.IsZero() {
			t.Errorf("Expected zero UpdateTimestamp when omitted, got %v", part.UpdateTimestamp)
		}
	})

	t.Run("minimal managed namespace uses custom DEFAULT_REMOVAL_TTL", func(t *testing.T) {
		resetRuntimeConfigEnv(t)
		t.Setenv("DEFAULT_REMOVAL_TTL", "12h")
		ns := core.Namespace{
			ObjectMeta: meta.ObjectMeta{
				Name: "custom-default-ns",
				Labels: map[string]string{
					"kelm.riftonix.io/managed": "true",
				},
				CreationTimestamp: meta.Time{Time: time.Now().Add(-time.Hour)},
			},
		}
		part, err := handleNamespace(ns)
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		if part.Ttl != "12h" {
			t.Errorf("Ttl = %q, want %q", part.Ttl, "12h")
		}
	})

	t.Run("not managed", func(t *testing.T) {
		resetRuntimeConfigEnv(t)
		ns := newBaseNamespace()
		ns.Labels["kelm.riftonix.io/managed"] = "false"
		_, err := handleNamespace(ns)
		if err == nil || err.Error() == "" {
			t.Error("Expected error for not managed namespace")
		}
	})

	t.Run("missing managed label", func(t *testing.T) {
		resetRuntimeConfigEnv(t)
		ns := newBaseNamespace()
		delete(ns.Labels, "kelm.riftonix.io/managed")
		_, err := handleNamespace(ns)
		if err == nil || err.Error() == "" {
			t.Error("Expected error for missing managed label")
		}
	})

	t.Run("explicit empty env.name is rejected", func(t *testing.T) {
		resetRuntimeConfigEnv(t)
		ns := newBaseNamespace()
		ns.Labels["kelm.riftonix.io/env.name"] = ""
		_, err := handleNamespace(ns)
		if err == nil || err.Error() == "" {
			t.Error("Expected error for explicitly empty env.name")
		}
	})

	t.Run("explicit empty ttl.removal is rejected", func(t *testing.T) {
		resetRuntimeConfigEnv(t)
		ns := newBaseNamespace()
		ns.Annotations["kelm.riftonix.io/ttl.removal"] = ""
		_, err := handleNamespace(ns)
		if err == nil || err.Error() == "" {
			t.Error("Expected error for explicitly empty ttl.removal")
		}
	})

	t.Run("bad ttl.removal is rejected", func(t *testing.T) {
		resetRuntimeConfigEnv(t)
		ns := newBaseNamespace()
		ns.Annotations["kelm.riftonix.io/ttl.removal"] = "not-a-duration"
		_, err := handleNamespace(ns)
		if err == nil || err.Error() == "" {
			t.Error("Expected error for malformed ttl.removal")
		}
	})

	t.Run("explicit empty ttl.refreshed-at is rejected", func(t *testing.T) {
		resetRuntimeConfigEnv(t)
		ns := newBaseNamespace()
		ns.Annotations["kelm.riftonix.io/ttl.refreshed-at"] = ""
		_, err := handleNamespace(ns)
		if err == nil || err.Error() == "" {
			t.Error("Expected error for explicitly empty ttl.refreshed-at")
		}
	})

	t.Run("bad ttl.refreshed-at", func(t *testing.T) {
		resetRuntimeConfigEnv(t)
		ns := newBaseNamespace()
		ns.Annotations["kelm.riftonix.io/ttl.refreshed-at"] = "badtime"
		_, err := handleNamespace(ns)
		if err == nil || err.Error() == "" {
			t.Error("Expected error for bad ttl.refreshed-at")
		}
	})

	t.Run("deprecated updateTimestamp is accepted with warning", func(t *testing.T) {
		resetRuntimeConfigEnv(t)
		logs := captureWarnLogs(t)
		ns := newBaseNamespace()
		delete(ns.Annotations, "kelm.riftonix.io/ttl.refreshed-at")
		ns.Annotations["kelm.riftonix.io/updateTimestamp"] = validTime
		part, err := handleNamespace(ns)
		if err != nil {
			t.Fatalf("Expected no error for deprecated updateTimestamp, got %v", err)
		}
		if !part.UpdateTimestamp.Equal(validTimeParsed) {
			t.Errorf("UpdateTimestamp = %v, want %v", part.UpdateTimestamp, validTimeParsed)
		}
		if !strings.Contains(logs.String(), "kelm.riftonix.io/updateTimestamp") || !strings.Contains(logs.String(), "kelm.riftonix.io/ttl.refreshed-at") {
			t.Errorf("Expected deprecation warning referencing both annotations, got %q", logs.String())
		}
	})

	t.Run("explicit empty deprecated updateTimestamp is rejected", func(t *testing.T) {
		resetRuntimeConfigEnv(t)
		ns := newBaseNamespace()
		delete(ns.Annotations, "kelm.riftonix.io/ttl.refreshed-at")
		ns.Annotations["kelm.riftonix.io/updateTimestamp"] = ""
		_, err := handleNamespace(ns)
		if err == nil || err.Error() == "" {
			t.Error("Expected error for explicitly empty updateTimestamp")
		}
	})

	t.Run("bad deprecated updateTimestamp", func(t *testing.T) {
		resetRuntimeConfigEnv(t)
		ns := newBaseNamespace()
		delete(ns.Annotations, "kelm.riftonix.io/ttl.refreshed-at")
		ns.Annotations["kelm.riftonix.io/updateTimestamp"] = "badtime"
		_, err := handleNamespace(ns)
		if err == nil || err.Error() == "" {
			t.Error("Expected error for bad updateTimestamp")
		}
	})

	t.Run("ttl.refreshed-at takes precedence over deprecated updateTimestamp", func(t *testing.T) {
		resetRuntimeConfigEnv(t)
		logs := captureWarnLogs(t)
		earlier := validTimeParsed.Add(-30 * time.Minute)
		later := validTimeParsed.Add(30 * time.Minute)
		ns := newBaseNamespace()
		ns.Annotations["kelm.riftonix.io/ttl.refreshed-at"] = earlier.Format(time.RFC3339)
		ns.Annotations["kelm.riftonix.io/updateTimestamp"] = later.Format(time.RFC3339)
		part, err := handleNamespace(ns)
		if err != nil {
			t.Fatalf("Expected no error when both annotations are set, got %v", err)
		}
		if !part.UpdateTimestamp.Equal(earlier) {
			t.Errorf("UpdateTimestamp = %v, want ttl.refreshed-at %v", part.UpdateTimestamp, earlier)
		}
		if !strings.Contains(logs.String(), "deprecated and ignored") {
			t.Errorf("Expected warning that updateTimestamp is deprecated and ignored, got %q", logs.String())
		}
	})

	t.Run("empty ttl.refreshed-at does not fall back to valid updateTimestamp", func(t *testing.T) {
		resetRuntimeConfigEnv(t)
		ns := newBaseNamespace()
		ns.Annotations["kelm.riftonix.io/ttl.refreshed-at"] = ""
		ns.Annotations["kelm.riftonix.io/updateTimestamp"] = validTime
		_, err := handleNamespace(ns)
		if err == nil || err.Error() == "" {
			t.Error("Expected error for empty ttl.refreshed-at even when updateTimestamp is valid")
		}
	})

	t.Run("malformed ttl.refreshed-at does not fall back to valid updateTimestamp", func(t *testing.T) {
		resetRuntimeConfigEnv(t)
		ns := newBaseNamespace()
		ns.Annotations["kelm.riftonix.io/ttl.refreshed-at"] = "not-a-time"
		ns.Annotations["kelm.riftonix.io/updateTimestamp"] = validTime
		_, err := handleNamespace(ns)
		if err == nil || err.Error() == "" {
			t.Error("Expected error for malformed ttl.refreshed-at even when updateTimestamp is valid")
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
		Name:              "ns1",
		IsManaged:         true,
		EnvName:           "env1",
		Ttl:               "2h",
		NsData:            baseNamespace,
		CreationTimestamp: baseTime,
		UpdateTimestamp:   updateTime,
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
			Name:              "env1",
			Namespaces:        []core.Namespace{{ObjectMeta: meta.ObjectMeta{Name: "ns0"}}},
			Ttl:               "1h",
			CreationTimestamp: baseTime.Add(-1 * time.Hour),
			UpdateTimestamp:   updateTime.Add(-30 * time.Minute),
		}
		updatedRawEnv := updateRawEnv(existingRawEnv, part)
		if len(updatedRawEnv.Namespaces) != 2 {
			t.Errorf("Expected 2 Namespaces, got %d", len(updatedRawEnv.Namespaces))
		}
		if updatedRawEnv.Ttl != "2h" {
			t.Errorf("Expected Ttl '2h' (max), got %q", updatedRawEnv.Ttl)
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

func makeNamespace(name, envName, ttl, updateTimestamp string, creation time.Time, managed string) *core.Namespace {
	return &core.Namespace{
		ObjectMeta: meta.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				"kelm.riftonix.io/managed":  managed,
				"kelm.riftonix.io/env.name": envName,
			},
			Annotations: map[string]string{
				"kelm.riftonix.io/ttl.removal":      ttl,
				"kelm.riftonix.io/ttl.refreshed-at": updateTimestamp,
			},
			CreationTimestamp: meta.Time{Time: creation},
		},
	}
}

func makeStandaloneNamespace(name string, creation time.Time) *core.Namespace {
	return &core.Namespace{
		ObjectMeta: meta.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				"kelm.riftonix.io/managed": "true",
			},
			CreationTimestamp: meta.Time{Time: creation},
		},
	}
}

func makeZarfNamespace(name, envName, ttl, updateTimestamp string, creation time.Time, packageName string) *core.Namespace {
	ns := makeNamespace(name, envName, ttl, updateTimestamp, creation, "true")
	ns.Labels["zarf.dev/agent"] = "enabled"
	ns.Annotations["zarf.dev/package.name"] = packageName
	return ns
}

func TestGetEnvs(t *testing.T) {
	validTime := time.Now().UTC().Format(time.RFC3339)

	t.Run("single valid namespace", func(t *testing.T) {
		client := fake.NewSimpleClientset(
			makeNamespace("ns1", "env1", "1h", validTime, time.Now().Add(-2*time.Hour), "true"),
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
			makeNamespace("ns1", "env1", "1h", validTime, time.Now().Add(-2*time.Hour), "true"),
			makeNamespace("ns2", "env2", "2h", validTime, time.Now().Add(-1*time.Hour), "true"),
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
			makeNamespace("ns1", "env1", "1h", time.Now().UTC().Format(time.RFC3339), time.Now().Add(-2*time.Hour), "true"),
			makeNamespace("ns2", "env1", "2h", time.Now().UTC().Format(time.RFC3339), time.Now().Add(-1*time.Hour), "true"),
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
			makeNamespace("ns1", "env1", "bad", validTime, time.Now().Add(-2*time.Hour), "true"),
			makeNamespace("ns2", "env2", "2h", validTime, time.Now().Add(-1*time.Hour), "true"),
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
			makeZarfNamespace("ns1", "env1", "1h", validTime, time.Now().Add(-2*time.Hour), "my-pkg"),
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
				"ns1", "env1", "10h",
				now.Add(-time.Hour).Format(time.RFC3339), now.Add(-4*time.Hour), "true",
			),
			second: makeNamespace(
				"ns2", "env1", "10h",
				now.Add(-3*time.Hour).Format(time.RFC3339), now.Add(-2*time.Hour), "true",
			),
			expectedBase: now.Add(-time.Hour),
		},
		{
			name: "latest creation is later than latest update",
			first: makeNamespace(
				"ns1", "env1", "10h",
				now.Add(-5*time.Hour).Format(time.RFC3339), now.Add(-time.Hour), "true",
			),
			second: makeNamespace(
				"ns2", "env1", "10h",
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
			expected, err := timer.GetDuration(test.expectedBase, "10h")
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
		makeNamespace("ns1", "env1", "2h", updateTime.Format(time.RFC3339), creationTime, "true"),
		makeNamespace("ns2", "env1", "4h", now.Add(-1*time.Hour).Format(time.RFC3339), now.Add(-1*time.Hour), "true"),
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
			makeNamespace("good-ns", "good-env", "1h", validUpdate, now.Add(-time.Hour), "true"),
			makeNamespace("bad-ttl-ns", "bad-ttl-env", "not-a-duration", validUpdate, now.Add(-time.Hour), "true"),
			makeNamespace("missing-env-ns", "", "1h", validUpdate, now.Add(-time.Hour), "true"),
			hookedNamespace("bad-hooks-ns", "bad-hooks-env", "- name: [", ""),
			makeNamespace(kelmNamespace, "protected-env", "1h", validUpdate, now.Add(-time.Hour), "true"),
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
		wantMissingEnv := metrics.InvalidNamespaceSnapshot{EnvName: "missing-env-ns:standalone", Namespace: "missing-env-ns"}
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
			makeNamespace(kelmNamespace, "no-targets-env", "1h", validUpdate, now.Add(-time.Hour), "true"),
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

func TestCollectEnvsStandaloneIsolationAndDefaults(t *testing.T) {
	resetRuntimeConfigEnv(t)
	resetHooksConfigEnv(t)

	now := time.Now().UTC().Truncate(time.Second)
	standaloneCreated := now.Add(-2 * time.Hour)
	groupedUpdated := now.Add(-10 * time.Minute)

	standaloneNS := makeStandaloneNamespace("app1", standaloneCreated)
	groupedNS := makeNamespace("app2", "app1", "2h", groupedUpdated.Format(time.RFC3339), now.Add(-time.Hour), "true")
	badStandaloneNS := makeStandaloneNamespace("bad-standalone", standaloneCreated)
	badStandaloneNS.Annotations = map[string]string{"kelm.riftonix.io/ttl.removal": "not-a-duration"}

	client := fake.NewSimpleClientset(standaloneNS, groupedNS, badStandaloneNS)

	res, err := collectEnvs(client, labels.Set{"kelm.riftonix.io/managed": "true"})
	if err != nil {
		t.Fatalf("collectEnvs returned error: %v", err)
	}
	if len(res.Envs) != 2 {
		t.Fatalf("expected 2 independent envs (app1:standalone and app1), got %d: %+v", len(res.Envs), res.Envs)
	}

	standaloneEnv, ok := res.Envs["app1:standalone"]
	if !ok {
		t.Fatalf("expected app1:standalone env, got %+v", res.Envs)
	}
	if !slices.Equal(standaloneEnv.Namespaces, []string{"app1"}) {
		t.Errorf("standalone namespaces = %v, want [app1]", standaloneEnv.Namespaces)
	}
	if standaloneEnv.Ttl != 24*time.Hour {
		t.Errorf("standalone Ttl = %v, want 24h", standaloneEnv.Ttl)
	}
	wantExpiresAt := standaloneCreated.Add(24 * time.Hour)
	if !standaloneEnv.ExpiresAt.Equal(wantExpiresAt) {
		t.Errorf("standalone ExpiresAt = %v, want %v", standaloneEnv.ExpiresAt, wantExpiresAt)
	}

	groupedEnv, ok := res.Envs["app1"]
	if !ok {
		t.Fatalf("expected grouped env app1, got %+v", res.Envs)
	}
	if !slices.Equal(groupedEnv.Namespaces, []string{"app2"}) {
		t.Errorf("grouped namespaces = %v, want [app2]", groupedEnv.Namespaces)
	}

	wantInvalid := metrics.InvalidNamespaceSnapshot{EnvName: "bad-standalone:standalone", Namespace: "bad-standalone"}
	if got, ok := res.InvalidNamespaces["bad-standalone"]; !ok || got != wantInvalid {
		t.Errorf("InvalidNamespaces[bad-standalone] = %+v (ok=%v), want %+v", got, ok, wantInvalid)
	}
}

func TestCollectStandaloneEnv(t *testing.T) {
	resetRuntimeConfigEnv(t)
	resetHooksConfigEnv(t)
	now := time.Now().UTC().Truncate(time.Second)

	t.Run("active standalone namespace", func(t *testing.T) {
		ns := makeStandaloneNamespace("demo", now.Add(-30*time.Minute))
		ns.Annotations = map[string]string{"kelm.riftonix.io/ttl.removal": "1h"}
		client := fake.NewSimpleClientset(ns)

		res, err := collectStandaloneEnv(client, "demo")
		if err != nil {
			t.Fatalf("collectStandaloneEnv returned error: %v", err)
		}
		env, ok := res.Envs["demo:standalone"]
		if !ok {
			t.Fatalf("expected demo:standalone, got %+v", res.Envs)
		}
		if env.Ttl != time.Hour || !env.ExpiresAt.Equal(now.Add(30*time.Minute)) {
			t.Errorf("unexpected standalone env: %+v", env)
		}
	})

	t.Run("not found returns empty result", func(t *testing.T) {
		res, err := collectStandaloneEnv(fake.NewSimpleClientset(), "missing")
		if err != nil {
			t.Fatalf("collectStandaloneEnv returned error: %v", err)
		}
		if len(res.Envs) != 0 || len(res.BlockedEnvs) != 0 || len(res.InvalidNamespaces) != 0 {
			t.Errorf("expected empty result, got %+v", res)
		}
	})
}

func TestCollectEnvsMixedRefreshAnnotations(t *testing.T) {
	resetRuntimeConfigEnv(t)
	resetHooksConfigEnv(t)
	now := time.Now().UTC().Truncate(time.Second)
	created := now.Add(-3 * time.Hour)
	refreshedEarlier := now.Add(-45 * time.Minute)
	legacyLater := now.Add(-15 * time.Minute)

	nsNew := makeNamespace("mixed-new", "mixed-env", "30m", refreshedEarlier.Format(time.RFC3339), created, "true")
	nsLegacy := &core.Namespace{
		ObjectMeta: meta.ObjectMeta{
			Name: "mixed-legacy",
			Labels: map[string]string{
				"kelm.riftonix.io/managed":  "true",
				"kelm.riftonix.io/env.name": "mixed-env",
			},
			Annotations: map[string]string{
				"kelm.riftonix.io/ttl.removal":     "1h",
				"kelm.riftonix.io/updateTimestamp": legacyLater.Format(time.RFC3339),
			},
			CreationTimestamp: meta.Time{Time: created},
		},
	}

	res, err := collectEnvs(fake.NewSimpleClientset(nsNew, nsLegacy), labels.Set{"kelm.riftonix.io/managed": "true"})
	if err != nil {
		t.Fatalf("collectEnvs returned error: %v", err)
	}
	env, ok := res.Envs["mixed-env"]
	if !ok {
		t.Fatalf("expected mixed-env, got %+v", res.Envs)
	}
	wantExpiresAt := legacyLater.Add(time.Hour)
	if !env.ExpiresAt.Equal(wantExpiresAt) {
		t.Errorf("ExpiresAt = %v, want %v", env.ExpiresAt, wantExpiresAt)
	}
}
