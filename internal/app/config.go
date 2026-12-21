package kelm

import (
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	defaultRemovalTTLValue = "24h"
	defaultRemovalTTL      = 24 * time.Hour

	defaultDeletionRetryDelay = time.Hour
	defaultWatchRetryDelay    = 10 * time.Second
	defaultResyncInterval     = 5 * time.Minute

	defaultHookRetries        int32         = 3
	defaultHookActiveDeadline time.Duration = 1800 * time.Second

	defaultHealthAddr           = ":8081"
	defaultMetricsEnabled       = true
	defaultMetricsAddr          = ":9090"
	defaultMetricsPerEnvEnabled = true
)

var defaultIgnoredNamespaces = []string{"default", "kube-system", "kube-node-lease", "kube-public"}

type runtimeConfig struct {
	DefaultRemovalTTL      time.Duration
	DefaultRemovalTTLValue string
	DeletionRetryDelay     time.Duration
	WatchRetryDelay        time.Duration
	ResyncInterval         time.Duration
	IgnoredNamespaces      []string
}

func getRuntimeConfig() (runtimeConfig, error) {
	defaultTTL, defaultTTLValue, err := getDefaultRemovalTTL()
	if err != nil {
		return runtimeConfig{}, err
	}

	deletionRetryDelay, err := parsePositiveDurationEnv("DELETION_RETRY_DELAY", defaultDeletionRetryDelay)
	if err != nil {
		return runtimeConfig{}, err
	}

	watchRetryDelay, err := parsePositiveDurationEnv("WATCH_RETRY_DELAY", defaultWatchRetryDelay)
	if err != nil {
		return runtimeConfig{}, err
	}

	resyncInterval, err := parsePositiveDurationEnv("RESYNC_INTERVAL", defaultResyncInterval)
	if err != nil {
		return runtimeConfig{}, err
	}

	ignored, err := parseIgnoredNamespaces()
	if err != nil {
		return runtimeConfig{}, err
	}

	return runtimeConfig{
		DefaultRemovalTTL:      defaultTTL,
		DefaultRemovalTTLValue: defaultTTLValue,
		DeletionRetryDelay:     deletionRetryDelay,
		WatchRetryDelay:        watchRetryDelay,
		ResyncInterval:         resyncInterval,
		IgnoredNamespaces:      ignored,
	}, nil
}

func getDefaultRemovalTTL() (time.Duration, string, error) {
	value := os.Getenv("DEFAULT_REMOVAL_TTL")
	if value == "" {
		return defaultRemovalTTL, defaultRemovalTTLValue, nil
	}
	d, err := parsePositiveDurationEnv("DEFAULT_REMOVAL_TTL", defaultRemovalTTL)
	if err != nil {
		return 0, "", err
	}
	return d, value, nil
}

func parsePositiveDurationEnv(name string, defaultValue time.Duration) (time.Duration, error) {
	value := os.Getenv(name)
	if value == "" {
		return defaultValue, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: %w", name, value, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("invalid %s %q: duration must be positive", name, value)
	}
	return d, nil
}

func parseIgnoredNamespaces() ([]string, error) {
	raw := os.Getenv("IGNORED_NAMESPACES")
	if raw == "" {
		return slices.Clone(defaultIgnoredNamespaces), nil
	}
	parts := strings.Split(raw, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			result = append(result, trimmed)
		}
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("invalid IGNORED_NAMESPACES %q: must contain at least one namespace name", raw)
	}
	return result, nil
}

type observabilityConfig struct {
	HealthAddr           string
	MetricsEnabled       bool
	MetricsAddr          string
	MetricsPerEnvEnabled bool
}

func getObservabilityConfig() (observabilityConfig, error) {
	healthAddr := defaultHealthAddr
	if value := strings.TrimSpace(os.Getenv("HEALTH_ADDR")); value != "" {
		healthAddr = value
	}
	if err := validateListenAddr("HEALTH_ADDR", healthAddr); err != nil {
		return observabilityConfig{}, err
	}

	metricsEnabled, err := parseStrictBoolEnv("METRICS_ENABLED", defaultMetricsEnabled)
	if err != nil {
		return observabilityConfig{}, err
	}

	metricsAddr := defaultMetricsAddr
	if value := strings.TrimSpace(os.Getenv("METRICS_ADDR")); value != "" {
		metricsAddr = value
	}
	if err := validateListenAddr("METRICS_ADDR", metricsAddr); err != nil {
		return observabilityConfig{}, err
	}

	metricsPerEnvEnabled, err := parseStrictBoolEnv("METRICS_PER_ENV_ENABLED", defaultMetricsPerEnvEnabled)
	if err != nil {
		return observabilityConfig{}, err
	}

	if metricsEnabled && addressesCollide(healthAddr, metricsAddr) {
		return observabilityConfig{}, fmt.Errorf("HEALTH_ADDR (%q) and METRICS_ADDR (%q) must not collide when METRICS_ENABLED=true", healthAddr, metricsAddr)
	}

	return observabilityConfig{
		HealthAddr:           healthAddr,
		MetricsEnabled:       metricsEnabled,
		MetricsAddr:          metricsAddr,
		MetricsPerEnvEnabled: metricsPerEnvEnabled,
	}, nil
}

func parseStrictBoolEnv(name string, defaultValue bool) (bool, error) {
	value := os.Getenv(name)
	if value == "" {
		return defaultValue, nil
	}
	switch value {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, fmt.Errorf("invalid %s %q: must be \"true\" or \"false\"", name, value)
	}
}

func validateListenAddr(name, addr string) error {
	_, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid %s %q: %w", name, addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid %s %q: port must be between 1 and 65535", name, addr)
	}
	return nil
}

func addressesCollide(a, b string) bool {
	hostA, portA, errA := net.SplitHostPort(a)
	hostB, portB, errB := net.SplitHostPort(b)
	if errA != nil || errB != nil {
		return a == b
	}
	if portA != portB {
		return false
	}
	return normalizeWildcardHost(hostA) == normalizeWildcardHost(hostB)
}

func normalizeWildcardHost(host string) string {
	switch host {
	case "", "0.0.0.0", "::":
		return ""
	default:
		return host
	}
}

type hooksConfig struct {
	Enabled            bool
	ServiceAccountName string
	Retries            int32
	ActiveDeadline     time.Duration
}

func getHooksConfig() (hooksConfig, error) {
	enabled, err := parseStrictBoolEnv("HOOKS_ENABLED", false)
	if err != nil {
		return hooksConfig{}, err
	}

	config := hooksConfig{
		Enabled:            enabled,
		ServiceAccountName: os.Getenv("HOOKS_SERVICE_ACCOUNT_NAME"),
		Retries:            defaultHookRetries,
		ActiveDeadline:     defaultHookActiveDeadline,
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

	if value := os.Getenv("HOOKS_ACTIVE_DEADLINE"); value != "" {
		deadline, err := time.ParseDuration(value)
		if err != nil {
			return hooksConfig{}, fmt.Errorf("invalid HOOKS_ACTIVE_DEADLINE %q: %w", value, err)
		}
		if deadline < time.Second {
			return hooksConfig{}, fmt.Errorf("invalid HOOKS_ACTIVE_DEADLINE %q: must be at least 1s", value)
		}
		if deadline%time.Second != 0 {
			return hooksConfig{}, fmt.Errorf("invalid HOOKS_ACTIVE_DEADLINE %q: must be a whole number of seconds", value)
		}
		config.ActiveDeadline = deadline
	}

	if config.Enabled && config.ServiceAccountName == "" {
		return hooksConfig{}, fmt.Errorf("HOOKS_SERVICE_ACCOUNT_NAME must be set when hooks are enabled")
	}
	return config, nil
}
