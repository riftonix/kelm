package kelm

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"kelm/internal/metrics"
	"kelm/internal/timer"

	"github.com/sirupsen/logrus"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/kubernetes"
)

// 1 RawEnvPart = 1 namespace
type RawEnvPart struct {
	Name                string
	IsManaged           bool
	EnvName             string
	Ttl                 string
	ReplenishRatio      float64
	NotificationFactors []float64
	NsData              core.Namespace
	CreationTimestamp   time.Time
	UpdateTimestamp     time.Time
}

// 1 RawEnv = n namespaces
type RawEnv struct {
	Name                string
	Namespaces          []core.Namespace
	Ttl                 string `default:"0s"`
	ReplenishRatio      float64
	NotificationFactors []float64
	CreationTimestamp   time.Time
	UpdateTimestamp     time.Time
	hookDeclarations    []hookDeclaration
}

// 1 RawEnv = 1 Env; Env - resulted entity, needs for kelm.go
type Env struct {
	Name                      string
	Namespaces                []string
	Ttl                       time.Duration
	ExpiresAt                 time.Time
	RemainingTtl              time.Duration
	ReplenishRatio            float64
	RemainingNotificationsTtl []time.Duration
	CreationTimestamp         time.Time
	UpdateTimestamp           time.Time
	Hooks                     *HookPlan
}

func (e Env) toMetricsSnapshot() metrics.EnvSnapshot {
	return metrics.EnvSnapshot{
		Name:         e.Name,
		Namespaces:   e.Namespaces,
		TTLSeconds:   e.Ttl.Seconds(),
		ExpiresAt:    e.ExpiresAt,
		HasPreHooks:  e.Hooks != nil && len(e.Hooks.Pre) > 0,
		HasPostHooks: e.Hooks != nil && len(e.Hooks.Post) > 0,
	}
}

type envCollectionResult struct {
	Envs              map[string]Env
	BlockedEnvs       map[string]metrics.BlockedEnvSnapshot
	InvalidNamespaces map[string]metrics.InvalidNamespaceSnapshot
}

func (r envCollectionResult) toMetricsSnapshot() metrics.Snapshot {
	envs := make(map[string]metrics.EnvSnapshot, len(r.Envs))
	for name, env := range r.Envs {
		envs[name] = env.toMetricsSnapshot()
	}
	return metrics.Snapshot{
		Envs:              envs,
		BlockedEnvs:       r.BlockedEnvs,
		InvalidNamespaces: r.InvalidNamespaces,
	}
}

func invalidNamespaceSnapshot(ns core.Namespace) metrics.InvalidNamespaceSnapshot {
	envName := ns.Labels["kelm.riftonix.io/env.name"]
	if envName == "" {
		envName = ns.Name
	}
	return metrics.InvalidNamespaceSnapshot{
		EnvName:   envName,
		Namespace: ns.Name,
	}
}

func rawEnvNamespaceNames(rawEnv RawEnv) []string {
	names := make([]string, 0, len(rawEnv.Namespaces))
	for _, ns := range rawEnv.Namespaces {
		names = append(names, ns.Name)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func blockedEnvSnapshot(rawEnv RawEnv, reason string) metrics.BlockedEnvSnapshot {
	return metrics.BlockedEnvSnapshot{
		Name:       rawEnv.Name,
		Reason:     reason,
		Namespaces: rawEnvNamespaceNames(rawEnv),
	}
}

func getIgnoredNamespaces() []string {
	ignoredNamespaces := os.Getenv("IGNORED_NAMESPACES")
	defaultIgnoredNamespaces := []string{"default", "kube-system", "kube-node-lease", "kube-public"}
	if ignoredNamespaces == "" {
		return defaultIgnoredNamespaces
	}
	parts := strings.Split(ignoredNamespaces, ",")
	var result []string
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			result = append(result, trimmed)
		}
	}
	if len(result) == 0 {
		return defaultIgnoredNamespaces
	}
	return result
}

var ignoredNamespaces = getIgnoredNamespaces()

const kelmNamespace = "kelm"

func isIgnoredNamespace(name string) bool {
	return slices.Contains(ignoredNamespaces, name)
}

func handleNamespace(ns core.Namespace) (RawEnvPart, error) {
	if isIgnoredNamespace(ns.Name) {
		return RawEnvPart{}, fmt.Errorf("namespace %s is in ignored list", ns.Name)
	}
	isManaged := ns.Labels["kelm.riftonix.io/managed"]
	envName := ns.Labels["kelm.riftonix.io/env.name"]
	ttl := ns.Annotations["kelm.riftonix.io/ttl.removal"]
	replenishRatio := ns.Annotations["kelm.riftonix.io/ttl.replenishRatio"]
	notificationFactors := ns.Annotations["kelm.riftonix.io/ttl.notificationFactors"]
	updateTimestamp := ns.Annotations["kelm.riftonix.io/updateTimestamp"]
	var rawEnvPart RawEnvPart
	if isManaged != "true" {
		return rawEnvPart, fmt.Errorf("namespace %s label kelm.riftonix.io/managed is not true", ns.Name)
	}
	if envName == "" {
		return rawEnvPart, fmt.Errorf("namespace %s has empty label kelm.riftonix.io/env.name", ns.Name)
	}
	if ttl == "" {
		return rawEnvPart, fmt.Errorf("namespace %s has empty annotation kelm.riftonix.io/ttl.removal", ns.Name)
	}
	if _, err := time.ParseDuration(ttl); err != nil {
		return rawEnvPart, fmt.Errorf("failed to parse namespace %s annotation kelm.riftonix.io/ttl.removal '%s': %w", ns.Name, ttl, err)
	}
	if replenishRatio == "" {
		return rawEnvPart, fmt.Errorf("namespace %s has empty annotation kelm.riftonix.io/ttl.replenishRatio", ns.Name)
	}
	parsedReplenishRatio, err := strconv.ParseFloat(replenishRatio, 64)
	if err != nil {
		return rawEnvPart, fmt.Errorf("failed to parse namespace %s annotation kelm.riftonix.io/ttl.replenishRatio '%s': %w", ns.Name, replenishRatio, err)
	}
	if notificationFactors == "" {
		return rawEnvPart, fmt.Errorf("namespace %s has empty annotation kelm.riftonix.io/ttl.notificationFactors", ns.Name)
	}
	if updateTimestamp == "" {
		return rawEnvPart, fmt.Errorf("namespace %s has empty annotation kelm.riftonix.io/updateTimestamp", ns.Name)
	}
	parsedUpdateTimestamp, err := timer.ParseTime(updateTimestamp)
	if err != nil {
		return rawEnvPart, fmt.Errorf("failed to parse namespace %s annotation kelm.riftonix.io/updateTimestamp '%s': %w", ns.Name, updateTimestamp, err)
	}
	var unmarshaledNotificationFactors []float64
	err = json.Unmarshal([]byte(notificationFactors), &unmarshaledNotificationFactors)
	if err != nil {
		return rawEnvPart, fmt.Errorf("failed to parse namespace %s annotation kelm.riftonix.io/ttl.notificationFactors '%s': %w", ns.Name, notificationFactors, err)
	}
	rawEnvPart.Name = ns.Name
	rawEnvPart.IsManaged = true
	rawEnvPart.EnvName = envName
	rawEnvPart.Ttl = ttl
	rawEnvPart.ReplenishRatio = parsedReplenishRatio
	rawEnvPart.NotificationFactors = unmarshaledNotificationFactors
	rawEnvPart.NsData = ns
	rawEnvPart.CreationTimestamp = ns.CreationTimestamp.Time.UTC()
	rawEnvPart.UpdateTimestamp = parsedUpdateTimestamp
	return rawEnvPart, nil
}

func updateRawEnv(rawEnv RawEnv, rawEnvPart RawEnvPart) RawEnv {
	var err error
	rawEnv.Name = rawEnvPart.EnvName
	rawEnv.Namespaces = append(rawEnv.Namespaces, rawEnvPart.NsData)
	if rawEnv.Ttl == "" {
		rawEnv.Ttl = "0s" // Default value
	}
	rawEnv.Ttl, err = timer.GetMaxDuration(rawEnv.Ttl, rawEnvPart.Ttl)
	if err != nil {
		// You should not see this log, rawEnvPart already validated
		logrus.Warningf("Ttl in %s has bad format '%s': %v", rawEnvPart.Name, rawEnvPart.Ttl, err)
	}
	rawEnv.ReplenishRatio = max(rawEnv.ReplenishRatio, rawEnvPart.ReplenishRatio)
	rawEnv.NotificationFactors = append(rawEnv.NotificationFactors, rawEnvPart.NotificationFactors...)
	slices.Sort(rawEnv.NotificationFactors)
	rawEnv.NotificationFactors = slices.Compact(rawEnv.NotificationFactors)
	rawEnv.CreationTimestamp = timer.GetMaxTime(rawEnv.CreationTimestamp, rawEnvPart.CreationTimestamp)
	rawEnv.UpdateTimestamp = timer.GetMaxTime(rawEnv.UpdateTimestamp, rawEnvPart.UpdateTimestamp)
	for _, phase := range []string{"pre", "post"} {
		annotation := hookAnnotationPrefix + phase
		if value, ok := rawEnvPart.NsData.Annotations[annotation]; ok {
			rawEnv.hookDeclarations = append(rawEnv.hookDeclarations, hookDeclaration{
				namespace: rawEnvPart.Name,
				phase:     phase,
				value:     value,
			})
		}
	}
	return rawEnv
}

func selectRemovalTargets(rawEnv RawEnv, plan *HookPlan, config hooksConfig) ([]string, string, error) {
	if plan != nil && !config.Enabled {
		return nil, metrics.BlockedReasonHooksDisabled, fmt.Errorf("env %q declares hooks while HOOKS_ENABLED=false", rawEnv.Name)
	}

	allNamespaces := make([]string, 0, len(rawEnv.Namespaces))
	for _, ns := range rawEnv.Namespaces {
		allNamespaces = append(allNamespaces, ns.Name)
	}
	if plan != nil && slices.Contains(allNamespaces, kelmNamespace) {
		return nil, metrics.BlockedReasonProtectedNamespace, fmt.Errorf("env %q declares hooks and contains protected namespace %q", rawEnv.Name, kelmNamespace)
	}

	targets := make([]string, 0, len(allNamespaces))
	for _, namespace := range allNamespaces {
		if namespace != kelmNamespace {
			targets = append(targets, namespace)
		}
	}
	return targets, "", nil
}

func getEnvs(client kubernetes.Interface, labelsSet labels.Set) (map[string]Env, error) {
	result, err := collectEnvs(client, labelsSet)
	if err != nil {
		return nil, err
	}
	return result.Envs, nil
}

func collectEnvs(client kubernetes.Interface, labelsSet labels.Set) (envCollectionResult, error) {
	filter := meta.ListOptions{
		LabelSelector: labels.SelectorFromSet(labelsSet).String(),
	}
	logrus.Debug("Gathering namespaces...")
	namespaces, err := client.CoreV1().Namespaces().List(context.Background(), filter)
	if err != nil {
		return envCollectionResult{}, err
	}
	result := envCollectionResult{
		Envs:              make(map[string]Env),
		BlockedEnvs:       make(map[string]metrics.BlockedEnvSnapshot),
		InvalidNamespaces: make(map[string]metrics.InvalidNamespaceSnapshot),
	}
	rawEnvs := make(map[string]RawEnv)
	for _, ns := range namespaces.Items {
		rawEnvPart, err := handleNamespace(ns)
		if err != nil {
			logrus.Warningf("%v", err)
			if !isIgnoredNamespace(ns.Name) && ns.Labels["kelm.riftonix.io/managed"] == "true" {
				result.InvalidNamespaces[ns.Name] = invalidNamespaceSnapshot(ns)
			}
			continue
		}
		rawEnvs[rawEnvPart.EnvName] = updateRawEnv(rawEnvs[rawEnvPart.EnvName], rawEnvPart)
	}
	config, err := getHooksConfig()
	if err != nil {
		return envCollectionResult{}, err
	}
	for _, rawEnv := range rawEnvs {
		hookPlan, err := decodeHookPlan(rawEnv.hookDeclarations)
		if err != nil {
			logrus.Errorf("Invalid hooks for env %q: %v", rawEnv.Name, err)
			result.BlockedEnvs[rawEnv.Name] = blockedEnvSnapshot(rawEnv, metrics.BlockedReasonInvalidHooks)
			continue
		}
		targets, blockedReason, err := selectRemovalTargets(rawEnv, hookPlan, config)
		if err != nil {
			logrus.Errorf("Cannot schedule removal: %v", err)
			result.BlockedEnvs[rawEnv.Name] = blockedEnvSnapshot(rawEnv, blockedReason)
			continue
		}
		if len(targets) == 0 {
			logrus.Warnf("Env %q has no removable namespaces", rawEnv.Name)
			result.BlockedEnvs[rawEnv.Name] = blockedEnvSnapshot(rawEnv, metrics.BlockedReasonNoTargets)
			continue
		}

		ttlDuration, err := time.ParseDuration(rawEnv.Ttl)
		if err != nil {
			logrus.Warningf("Failed to parse annotations in %s: %v\n", rawEnv.Name, err)
			result.BlockedEnvs[rawEnv.Name] = blockedEnvSnapshot(rawEnv, metrics.BlockedReasonInvalidAnnotations)
			continue
		}

		env := Env{
			Name:       rawEnv.Name,
			Namespaces: targets,
			Ttl:        ttlDuration,
			Hooks:      hookPlan,
		}
		removalBase := timer.GetMaxTime(rawEnv.CreationTimestamp, rawEnv.UpdateTimestamp)
		env.ExpiresAt = removalBase.UTC().Add(ttlDuration)
		env.RemainingTtl, err = timer.GetDuration(removalBase, rawEnv.Ttl, 1)
		if err != nil {
			// You should not see this log, rawEnvPart already validated
			logrus.Warningf("Failed to parse annotations in %s: %v\n", rawEnv.Name, err)
			result.BlockedEnvs[rawEnv.Name] = blockedEnvSnapshot(rawEnv, metrics.BlockedReasonInvalidAnnotations)
			continue
		}
		env.ReplenishRatio = rawEnv.ReplenishRatio
		for _, factor := range rawEnv.NotificationFactors {
			remainingNotificationTtl, err := timer.GetDuration(rawEnv.CreationTimestamp, rawEnv.Ttl, factor)
			if err != nil {
				logrus.Warningf("Failed to parse annotations in %s: %v", rawEnv.Name, err)
				continue
			}
			env.RemainingNotificationsTtl = append(env.RemainingNotificationsTtl, remainingNotificationTtl)
		}
		env.CreationTimestamp = rawEnv.CreationTimestamp
		env.UpdateTimestamp = rawEnv.UpdateTimestamp
		logrus.WithFields(logrus.Fields{
			"Namespaces":                env.Namespaces,
			"RemainingTtl":              env.RemainingTtl,
			"ReplenishRatio":            env.ReplenishRatio,
			"RemainingNotificationsTtl": env.RemainingNotificationsTtl,
			"CreationTimestamp":         env.CreationTimestamp,
			"UpdateTimestamp":           env.UpdateTimestamp,
		}).Infof("Env '%s' updated", env.Name)
		result.Envs[rawEnv.Name] = env
	}
	return result, nil
}
