package kelm

import (
	"fmt"
	"os"
	"strconv"
)

const (
	defaultHookRetries               int32 = 3
	defaultHookActiveDeadlineSeconds int64 = 1800
)

type hooksConfig struct {
	Enabled               bool
	ServiceAccountName    string
	Retries               int32
	ActiveDeadlineSeconds int64
}

func getHooksConfig() (hooksConfig, error) {
	config := hooksConfig{
		Enabled:               os.Getenv("HOOKS_ENABLED") == "true",
		ServiceAccountName:    os.Getenv("HOOKS_SERVICE_ACCOUNT_NAME"),
		Retries:               defaultHookRetries,
		ActiveDeadlineSeconds: defaultHookActiveDeadlineSeconds,
	}

	if value := os.Getenv("HOOKS_RETRIES"); value != "" {
		retries, err := strconv.ParseInt(value, 10, 32)
		if err != nil {
			return hooksConfig{}, fmt.Errorf("invalid HOOKS_RETRIES %q: %w", value, err)
		}
		if retries < 0 {
			return hooksConfig{}, fmt.Errorf("invalid HOOKS_RETRIES %q: must be nonnegative", value)
		}
		config.Retries = int32(retries)
	}

	if value := os.Getenv("HOOKS_ACTIVE_DEADLINE_SECONDS"); value != "" {
		seconds, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return hooksConfig{}, fmt.Errorf("invalid HOOKS_ACTIVE_DEADLINE_SECONDS %q: %w", value, err)
		}
		if seconds <= 0 {
			return hooksConfig{}, fmt.Errorf("invalid HOOKS_ACTIVE_DEADLINE_SECONDS %q: must be positive", value)
		}
		config.ActiveDeadlineSeconds = seconds
	}

	if config.Enabled && config.ServiceAccountName == "" {
		return hooksConfig{}, fmt.Errorf("HOOKS_SERVICE_ACCOUNT_NAME must be set when hooks are enabled")
	}
	return config, nil
}
