package kelm

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

const (
	defaultHookRetries               int32 = 3
	defaultHookActiveDeadlineSeconds int64 = 1800

	defaultHealthAddr           = ":8081"
	defaultMetricsEnabled       = true
	defaultMetricsAddr          = ":9090"
	defaultMetricsPerEnvEnabled = true
)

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
