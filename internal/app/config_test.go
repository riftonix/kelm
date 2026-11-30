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
