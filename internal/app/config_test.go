package kelm

import "testing"

func resetHooksConfigEnv(t *testing.T) {
	t.Helper()
	t.Setenv("HOOKS_ENABLED", "")
	t.Setenv("HOOKS_SERVICE_ACCOUNT_NAME", "")
	t.Setenv("HOOKS_RETRIES", "")
	t.Setenv("HOOKS_ACTIVE_DEADLINE_SECONDS", "")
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
		if config.ActiveDeadlineSeconds != defaultHookActiveDeadlineSeconds {
			t.Errorf("Expected default deadline %d, got %d", defaultHookActiveDeadlineSeconds, config.ActiveDeadlineSeconds)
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
		if config.ActiveDeadlineSeconds != 1800 {
			t.Errorf("Expected Job deadline 1800, got %d", config.ActiveDeadlineSeconds)
		}
	})

	t.Run("positive overrides", func(t *testing.T) {
		resetHooksConfigEnv(t)
		t.Setenv("HOOKS_ENABLED", "true")
		t.Setenv("HOOKS_SERVICE_ACCOUNT_NAME", "hook-runner")
		t.Setenv("HOOKS_RETRIES", "5")
		t.Setenv("HOOKS_ACTIVE_DEADLINE_SECONDS", "2400")
		config, err := getHooksConfig()
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		if config.Retries != 5 {
			t.Errorf("Expected 5 retries, got %d", config.Retries)
		}
		if config.ActiveDeadlineSeconds != 2400 {
			t.Errorf("Expected Job deadline 2400, got %d", config.ActiveDeadlineSeconds)
		}
	})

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

	for _, value := range []string{"0", "-1"} {
		t.Run("nonpositive deadline "+value, func(t *testing.T) {
			resetHooksConfigEnv(t)
			t.Setenv("HOOKS_ENABLED", "true")
			t.Setenv("HOOKS_SERVICE_ACCOUNT_NAME", "hook-runner")
			t.Setenv("HOOKS_ACTIVE_DEADLINE_SECONDS", value)
			if _, err := getHooksConfig(); err == nil {
				t.Fatal("Expected a nonpositive deadline to be rejected")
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
