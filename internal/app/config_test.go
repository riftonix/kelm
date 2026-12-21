package kelm

import (
	"slices"
	"testing"
	"time"
)

func resetRuntimeConfigEnv(t *testing.T) {
	t.Helper()
	t.Setenv("DEFAULT_REMOVAL_TTL", "")
	t.Setenv("DELETION_RETRY_DELAY", "")
	t.Setenv("WATCH_RETRY_DELAY", "")
	t.Setenv("RESYNC_INTERVAL", "")
	t.Setenv("IGNORED_NAMESPACES", "")
	t.Cleanup(func() {
		setIgnoredNamespaces(defaultIgnoredNamespaces)
	})
}

func TestGetRuntimeConfig(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		resetRuntimeConfigEnv(t)
		cfg, err := getRuntimeConfig()
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		if cfg.DefaultRemovalTTL != 24*time.Hour || cfg.DefaultRemovalTTLValue != "24h" {
			t.Errorf("DefaultRemovalTTL = (%v, %q), want (24h, \"24h\")", cfg.DefaultRemovalTTL, cfg.DefaultRemovalTTLValue)
		}
		if cfg.DeletionRetryDelay != time.Hour {
			t.Errorf("DeletionRetryDelay = %v, want 1h", cfg.DeletionRetryDelay)
		}
		if cfg.WatchRetryDelay != 10*time.Second {
			t.Errorf("WatchRetryDelay = %v, want 10s", cfg.WatchRetryDelay)
		}
		if cfg.ResyncInterval != 5*time.Minute {
			t.Errorf("ResyncInterval = %v, want 5m", cfg.ResyncInterval)
		}
		wantIgnored := []string{"default", "kube-system", "kube-node-lease", "kube-public"}
		if !slices.Equal(cfg.IgnoredNamespaces, wantIgnored) {
			t.Errorf("IgnoredNamespaces = %v, want %v", cfg.IgnoredNamespaces, wantIgnored)
		}
	})

	t.Run("valid overrides", func(t *testing.T) {
		resetRuntimeConfigEnv(t)
		t.Setenv("DEFAULT_REMOVAL_TTL", "12h")
		t.Setenv("DELETION_RETRY_DELAY", "30m")
		t.Setenv("WATCH_RETRY_DELAY", "5s")
		t.Setenv("RESYNC_INTERVAL", "2m")
		t.Setenv("IGNORED_NAMESPACES", "default, kube-system, monitoring ")
		cfg, err := getRuntimeConfig()
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		if cfg.DefaultRemovalTTL != 12*time.Hour || cfg.DefaultRemovalTTLValue != "12h" {
			t.Errorf("DefaultRemovalTTL = (%v, %q), want (12h, \"12h\")", cfg.DefaultRemovalTTL, cfg.DefaultRemovalTTLValue)
		}
		if cfg.DeletionRetryDelay != 30*time.Minute {
			t.Errorf("DeletionRetryDelay = %v, want 30m", cfg.DeletionRetryDelay)
		}
		if cfg.WatchRetryDelay != 5*time.Second {
			t.Errorf("WatchRetryDelay = %v, want 5s", cfg.WatchRetryDelay)
		}
		if cfg.ResyncInterval != 2*time.Minute {
			t.Errorf("ResyncInterval = %v, want 2m", cfg.ResyncInterval)
		}
		wantIgnored := []string{"default", "kube-system", "monitoring"}
		if !slices.Equal(cfg.IgnoredNamespaces, wantIgnored) {
			t.Errorf("IgnoredNamespaces = %v, want %v", cfg.IgnoredNamespaces, wantIgnored)
		}
	})

	for _, tc := range []struct {
		name  string
		key   string
		value string
	}{
		{name: "invalid DEFAULT_REMOVAL_TTL", key: "DEFAULT_REMOVAL_TTL", value: "24"},
		{name: "zero DEFAULT_REMOVAL_TTL", key: "DEFAULT_REMOVAL_TTL", value: "0s"},
		{name: "negative DEFAULT_REMOVAL_TTL", key: "DEFAULT_REMOVAL_TTL", value: "-1h"},
		{name: "invalid DELETION_RETRY_DELAY", key: "DELETION_RETRY_DELAY", value: "not-a-duration"},
		{name: "zero DELETION_RETRY_DELAY", key: "DELETION_RETRY_DELAY", value: "0s"},
		{name: "negative DELETION_RETRY_DELAY", key: "DELETION_RETRY_DELAY", value: "-5s"},
		{name: "invalid WATCH_RETRY_DELAY", key: "WATCH_RETRY_DELAY", value: "bad"},
		{name: "zero WATCH_RETRY_DELAY", key: "WATCH_RETRY_DELAY", value: "0s"},
		{name: "negative WATCH_RETRY_DELAY", key: "WATCH_RETRY_DELAY", value: "-1s"},
		{name: "invalid RESYNC_INTERVAL", key: "RESYNC_INTERVAL", value: "bad"},
		{name: "zero RESYNC_INTERVAL", key: "RESYNC_INTERVAL", value: "0s"},
		{name: "negative RESYNC_INTERVAL", key: "RESYNC_INTERVAL", value: "-5m"},
		{name: "commas only IGNORED_NAMESPACES", key: "IGNORED_NAMESPACES", value: ", ,"},
		{name: "spaces only IGNORED_NAMESPACES", key: "IGNORED_NAMESPACES", value: "   "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetRuntimeConfigEnv(t)
			t.Setenv(tc.key, tc.value)
			if _, err := getRuntimeConfig(); err == nil {
				t.Fatalf("Expected error for %s=%q, got nil", tc.key, tc.value)
			}
		})
	}
}

func resetHooksConfigEnv(t *testing.T) {
	t.Helper()
	t.Setenv("HOOKS_ENABLED", "")
	t.Setenv("HOOKS_SERVICE_ACCOUNT_NAME", "")
	t.Setenv("HOOKS_RETRIES", "")
	t.Setenv("HOOKS_ACTIVE_DEADLINE", "")
}

func TestGetHooksConfig(t *testing.T) {
	t.Run("disabled by default", func(t *testing.T) {
		resetHooksConfigEnv(t)
		config, err := getHooksConfig()
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		if config.Enabled {
			t.Error("Expected hooks to be disabled")
		}
		if config.ActiveDeadline != defaultHookActiveDeadline {
			t.Errorf("Expected default deadline %v, got %v", defaultHookActiveDeadline, config.ActiveDeadline)
		}
	})

	t.Run("enabled with defaults", func(t *testing.T) {
		resetHooksConfigEnv(t)
		t.Setenv("HOOKS_ENABLED", "true")
		t.Setenv("HOOKS_SERVICE_ACCOUNT_NAME", "hook-runner")
		config, err := getHooksConfig()
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		if !config.Enabled {
			t.Error("Expected hooks to be enabled")
		}
		if config.Retries != 3 {
			t.Errorf("Expected 3 retries, got %d", config.Retries)
		}
		if config.ActiveDeadline != 1800*time.Second {
			t.Errorf("Expected Job deadline 1800s, got %v", config.ActiveDeadline)
		}
	})

	t.Run("positive overrides", func(t *testing.T) {
		resetHooksConfigEnv(t)
		t.Setenv("HOOKS_ENABLED", "true")
		t.Setenv("HOOKS_SERVICE_ACCOUNT_NAME", "hook-runner")
		t.Setenv("HOOKS_RETRIES", "5")
		t.Setenv("HOOKS_ACTIVE_DEADLINE", "40m")
		config, err := getHooksConfig()
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		if config.Retries != 5 {
			t.Errorf("Expected 5 retries, got %d", config.Retries)
		}
		if config.ActiveDeadline != 2400*time.Second {
			t.Errorf("Expected Job deadline 2400s, got %v", config.ActiveDeadline)
		}
	})

	for _, value := range []string{"yes", "1", "TRUE", "False"} {
		t.Run("non-boolean HOOKS_ENABLED "+value, func(t *testing.T) {
			resetHooksConfigEnv(t)
			t.Setenv("HOOKS_ENABLED", value)
			if _, err := getHooksConfig(); err == nil {
				t.Fatalf("Expected error for HOOKS_ENABLED=%q, got nil", value)
			}
		})
	}

	t.Run("enabled requires runner identity", func(t *testing.T) {
		resetHooksConfigEnv(t)
		t.Setenv("HOOKS_ENABLED", "true")
		if _, err := getHooksConfig(); err == nil {
			t.Fatal("Expected an empty runner identity to be rejected")
		}
	})

	t.Run("negative retries", func(t *testing.T) {
		resetHooksConfigEnv(t)
		t.Setenv("HOOKS_RETRIES", "-1")
		if _, err := getHooksConfig(); err == nil {
			t.Fatal("Expected negative retries to be rejected")
		}
	})

	for _, value := range []string{"1800", "0s", "-5s", "500ms", "1500ms", "bad"} {
		t.Run("invalid deadline "+value, func(t *testing.T) {
			resetHooksConfigEnv(t)
			t.Setenv("HOOKS_ENABLED", "true")
			t.Setenv("HOOKS_SERVICE_ACCOUNT_NAME", "hook-runner")
			t.Setenv("HOOKS_ACTIVE_DEADLINE", value)
			if _, err := getHooksConfig(); err == nil {
				t.Fatalf("Expected invalid deadline %q to be rejected", value)
			}
		})
	}
}

func resetObservabilityConfigEnv(t *testing.T) {
	t.Helper()
	t.Setenv("HEALTH_ADDR", "")
	t.Setenv("METRICS_ENABLED", "")
	t.Setenv("METRICS_ADDR", "")
	t.Setenv("METRICS_PER_ENV_ENABLED", "")
}

func TestGetObservabilityConfig(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		resetObservabilityConfigEnv(t)
		cfg, err := getObservabilityConfig()
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		if cfg.HealthAddr != ":8081" {
			t.Errorf("HealthAddr = %q, want :8081", cfg.HealthAddr)
		}
		if !cfg.MetricsEnabled {
			t.Error("Expected MetricsEnabled=true by default")
		}
		if cfg.MetricsAddr != ":9090" {
			t.Errorf("MetricsAddr = %q, want :9090", cfg.MetricsAddr)
		}
		if !cfg.MetricsPerEnvEnabled {
			t.Error("Expected MetricsPerEnvEnabled=true by default")
		}
	})

	t.Run("valid overrides", func(t *testing.T) {
		resetObservabilityConfigEnv(t)
		t.Setenv("HEALTH_ADDR", "127.0.0.1:18081")
		t.Setenv("METRICS_ENABLED", "true")
		t.Setenv("METRICS_ADDR", "127.0.0.1:19090")
		t.Setenv("METRICS_PER_ENV_ENABLED", "false")
		cfg, err := getObservabilityConfig()
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		if cfg.HealthAddr != "127.0.0.1:18081" || cfg.MetricsAddr != "127.0.0.1:19090" || !cfg.MetricsEnabled || cfg.MetricsPerEnvEnabled {
			t.Errorf("Unexpected config: %+v", cfg)
		}
	})

	t.Run("colliding addresses allowed when metrics disabled", func(t *testing.T) {
		resetObservabilityConfigEnv(t)
		t.Setenv("HEALTH_ADDR", ":8081")
		t.Setenv("METRICS_ENABLED", "false")
		t.Setenv("METRICS_ADDR", ":8081")
		cfg, err := getObservabilityConfig()
		if err != nil {
			t.Fatalf("Expected no error when metrics are disabled, got %v", err)
		}
		if cfg.MetricsEnabled {
			t.Error("Expected MetricsEnabled=false")
		}
	})

	for _, tc := range []struct {
		name string
		env  map[string]string
	}{
		{name: "invalid METRICS_ENABLED", env: map[string]string{"METRICS_ENABLED": "yes"}},
		{name: "invalid METRICS_ENABLED numeric", env: map[string]string{"METRICS_ENABLED": "1"}},
		{name: "invalid METRICS_PER_ENV_ENABLED", env: map[string]string{"METRICS_PER_ENV_ENABLED": "nope"}},
		{name: "invalid HEALTH_ADDR missing port", env: map[string]string{"HEALTH_ADDR": "8081"}},
		{name: "invalid HEALTH_ADDR zero port", env: map[string]string{"HEALTH_ADDR": ":0"}},
		{name: "invalid HEALTH_ADDR out of range port", env: map[string]string{"HEALTH_ADDR": ":70000"}},
		{name: "invalid METRICS_ADDR non-numeric port", env: map[string]string{"METRICS_ADDR": ":abc"}},
		{name: "colliding exact addresses", env: map[string]string{"HEALTH_ADDR": ":9090", "METRICS_ADDR": ":9090"}},
		{name: "colliding wildcard addresses", env: map[string]string{"HEALTH_ADDR": ":9090", "METRICS_ADDR": "0.0.0.0:9090"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetObservabilityConfigEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if _, err := getObservabilityConfig(); err == nil {
				t.Fatalf("Expected error for %s, got nil", tc.name)
			}
		})
	}
}
