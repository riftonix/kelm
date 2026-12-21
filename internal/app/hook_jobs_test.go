package kelm

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"kelm/internal/metrics"

	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func configureHookExecution(t *testing.T) {
	t.Helper()
	resetHooksConfigEnv(t)
	t.Setenv("HOOKS_ENABLED", "true")
	t.Setenv("HOOKS_SERVICE_ACCOUNT_NAME", "hook-runner")
	t.Setenv("DELETION_RETRY_DELAY", "1h")
}

func testHookStep(name string) HookStep {
	return HookStep{
		Name:    name,
		Image:   "example.com/" + name + ":v1",
		Command: []string{"/" + name},
		Args:    []string{"--confirm"},
	}
}

func newTerminalHookClient(conditionType batch.JobConditionType, objects ...runtime.Object) *fake.Clientset {
	client := fake.NewSimpleClientset(objects...)
	var sequence atomic.Int32
	client.PrependReactor("create", "jobs", func(action k8stesting.Action) (bool, runtime.Object, error) {
		job := action.(k8stesting.CreateAction).GetObject().(*batch.Job)
		job.Name = fmt.Sprintf("kelm-hook-%d", sequence.Add(1))
		job.Status.Conditions = []batch.JobCondition{
			{
				Type:    conditionType,
				Status:  core.ConditionTrue,
				Reason:  "TestTerminalCondition",
				Message: "terminal condition set by the fake client",
			},
		}
		return false, nil, nil
	})
	return client
}

func createdHookJobs(t *testing.T, client *fake.Clientset) []*batch.Job {
	t.Helper()
	var jobs []*batch.Job
	for _, action := range client.Actions() {
		if action.GetVerb() != "create" || action.GetResource().Resource != "jobs" {
			continue
		}
		job, ok := action.(k8stesting.CreateAction).GetObject().(*batch.Job)
		if !ok {
			t.Fatalf("Expected a Job create action, got %T", action.(k8stesting.CreateAction).GetObject())
		}
		jobs = append(jobs, job)
	}
	return jobs
}

func hasNamespaceDeletion(client *fake.Clientset, namespace string) bool {
	for _, action := range client.Actions() {
		if action.GetVerb() == "delete" && action.GetResource().Resource == "namespaces" &&
			action.(k8stesting.DeleteAction).GetName() == namespace {
			return true
		}
	}
	return false
}

func TestMakeDeleteCallbackCreatesJobWithExpectedFields(t *testing.T) {
	configureHookExecution(t)
	client := newTerminalHookClient(batch.JobComplete)
	step := testHookStep("cleanup")
	env := Env{
		Name:       "env1",
		Namespaces: []string{"target"},
		Hooks:      &HookPlan{Pre: []HookStep{step}},
	}
	var countdowns []CountdownCancel
	makeDeleteCallback(client, &countdowns, env)(env.Namespaces)

	jobs := createdHookJobs(t, client)
	if len(jobs) != 1 {
		t.Fatalf("Expected one Job, got %d", len(jobs))
	}
	job := jobs[0]

	if job.Namespace != kelmNamespace || job.GenerateName == "" {
		t.Errorf("Expected generated Job identity in %q, got %+v", kelmNamespace, job.ObjectMeta)
	}
	if job.Spec.BackoffLimit == nil || *job.Spec.BackoffLimit != 3 {
		t.Errorf("Expected backoff limit 3, got %v", job.Spec.BackoffLimit)
	}
	if job.Spec.ActiveDeadlineSeconds == nil || *job.Spec.ActiveDeadlineSeconds != 1800 {
		t.Errorf("Expected active deadline 1800, got %v", job.Spec.ActiveDeadlineSeconds)
	}
	if job.Spec.TTLSecondsAfterFinished == nil || *job.Spec.TTLSecondsAfterFinished != 259200 {
		t.Errorf("Expected three-day cleanup TTL, got %v", job.Spec.TTLSecondsAfterFinished)
	}
	podSpec := job.Spec.Template.Spec
	if podSpec.ServiceAccountName != "hook-runner" || podSpec.RestartPolicy != core.RestartPolicyNever {
		t.Errorf("Unexpected hook Pod identity or restart policy: %+v", podSpec)
	}
	if len(podSpec.Containers) != 1 {
		t.Fatalf("Expected one hook container, got %+v", podSpec.Containers)
	}
	container := podSpec.Containers[0]
	if container.Image != step.Image || len(container.Command) != 1 || container.Command[0] != "/cleanup" ||
		len(container.Args) != 1 || container.Args[0] != "--confirm" {
		t.Errorf("Expected the saved command without substitution, got %+v", container)
	}
}

func TestMakeDeleteCallbackUsesCustomHooksActiveDeadline(t *testing.T) {
	configureHookExecution(t)
	t.Setenv("HOOKS_ACTIVE_DEADLINE", "40m")
	client := newTerminalHookClient(batch.JobComplete)
	env := Env{
		Name:       "env1",
		Namespaces: []string{"target"},
		Hooks:      &HookPlan{Pre: []HookStep{testHookStep("cleanup")}},
	}
	var countdowns []CountdownCancel
	makeDeleteCallback(client, &countdowns, env)(env.Namespaces)

	jobs := createdHookJobs(t, client)
	if len(jobs) != 1 {
		t.Fatalf("Expected one Job, got %d", len(jobs))
	}
	if jobs[0].Spec.ActiveDeadlineSeconds == nil || *jobs[0].Spec.ActiveDeadlineSeconds != 2400 {
		t.Errorf("Expected active deadline 2400, got %v", jobs[0].Spec.ActiveDeadlineSeconds)
	}
}

func TestMakeDeleteCallbackRunsOrderedHookPhases(t *testing.T) {
	configureHookExecution(t)
	client := newTerminalHookClient(batch.JobComplete)
	env := Env{
		Name:       "env1",
		Namespaces: []string{"target"},
		Hooks: &HookPlan{
			Pre:  []HookStep{testHookStep("pre1"), testHookStep("pre2")},
			Post: []HookStep{testHookStep("post1"), testHookStep("post2")},
		},
	}
	var countdowns []CountdownCancel

	makeDeleteCallback(client, &countdowns, env)(env.Namespaces)

	jobs := createdHookJobs(t, client)
	if len(jobs) != 4 {
		t.Fatalf("Expected four Jobs, got %d", len(jobs))
	}
	for index, name := range []string{"pre1", "pre2", "post1", "post2"} {
		if got := jobs[index].Spec.Template.Spec.Containers[0].Name; got != "hook" {
			t.Errorf("Unexpected container name %q", got)
		}
		if got := jobs[index].Spec.Template.Spec.Containers[0].Command[0]; got != "/"+name {
			t.Errorf("Job %d runs %q, expected %q", index, got, "/"+name)
		}
	}

	actions := client.Actions()
	deletionIndex := -1
	postIndex := -1
	for index, action := range actions {
		if action.GetVerb() == "delete" && action.GetResource().Resource == "namespaces" {
			deletionIndex = index
		}
		if action.GetVerb() == "create" && action.GetResource().Resource == "jobs" {
			job := action.(k8stesting.CreateAction).GetObject().(*batch.Job)
			if job.Spec.Template.Spec.Containers[0].Command[0] == "/post1" {
				postIndex = index
			}
		}
	}
	if deletionIndex == -1 || postIndex == -1 || deletionIndex > postIndex {
		t.Errorf("Expected post hooks after namespace deletion, actions: %+v", actions)
	}
}

func TestMakeDeleteCallbackSkipsRemainingPhaseAfterFailure(t *testing.T) {
	for _, phase := range []string{"pre", "post"} {
		for _, ambiguous := range []bool{false, true} {
			name := phase + " terminal failure"
			if ambiguous {
				name = phase + " ambiguous create"
			}
			t.Run(name, func(t *testing.T) {
				configureHookExecution(t)
				var client *fake.Clientset
				if ambiguous {
					client = fake.NewSimpleClientset()
					client.PrependReactor("create", "jobs", func(k8stesting.Action) (bool, runtime.Object, error) {
						return true, nil, errors.New("creation result is unknown")
					})
				} else {
					client = newTerminalHookClient(batch.JobFailed)
				}

				plan := &HookPlan{}
				steps := []HookStep{testHookStep("first"), testHookStep("must-not-run")}
				if phase == "pre" {
					plan.Pre = steps
				} else {
					plan.Post = steps
				}
				env := Env{Name: "env1", Namespaces: []string{"target"}, Hooks: plan}
				var countdowns []CountdownCancel

				makeDeleteCallback(client, &countdowns, env)(env.Namespaces)

				jobs := createdHookJobs(t, client)
				if len(jobs) != 1 || jobs[0].Spec.Template.Spec.Containers[0].Command[0] != "/first" {
					t.Errorf("Expected only the first step to run, got %+v", jobs)
				}
				if !hasNamespaceDeletion(client, "target") {
					t.Error("Expected namespace deletion to follow the single failure mode")
				}
				getJobs := 0
				for _, action := range client.Actions() {
					if action.GetVerb() == "get" && action.GetResource().Resource == "jobs" {
						getJobs++
					}
				}
				if ambiguous && getJobs != 0 {
					t.Error("Expected no result lookup after an ambiguous create response")
				}
				if !ambiguous && getJobs != 1 {
					t.Errorf("Expected one terminal result lookup, got %d", getJobs)
				}
			})
		}
	}
}

func TestMakeDeleteCallbackRepeatsPreHooksOnDeletionRetry(t *testing.T) {
	configureHookExecution(t)
	client := newTerminalHookClient(batch.JobComplete)
	client.PrependReactor("delete", "namespaces", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("namespace is still terminating")
	})
	env := Env{
		Name:       "env1",
		Namespaces: []string{"target"},
		Hooks: &HookPlan{
			Pre:  []HookStep{testHookStep("pre")},
			Post: []HookStep{testHookStep("post")},
		},
	}
	var countdowns []CountdownCancel
	t.Cleanup(func() { cancelAllCountdowns(&countdowns) })
	callback := makeDeleteCallback(client, &countdowns, env)

	callback(env.Namespaces)
	callback(env.Namespaces)

	jobs := createdHookJobs(t, client)
	if len(jobs) != 2 {
		t.Fatalf("Expected pre hook on both deletion attempts, got %d Jobs", len(jobs))
	}
	for _, job := range jobs {
		if got := job.Spec.Template.Spec.Containers[0].Command[0]; got != "/pre" {
			t.Errorf("Expected only pre hooks before failed deletion, got %q", got)
		}
	}
	if len(countdowns) != 2 {
		t.Errorf("Expected two scheduled deletion retries, got %d", len(countdowns))
	}
}

func TestRemovalCallbackPreventsSameGroupOverlapOnly(t *testing.T) {
	configureHookExecution(t)
	firstClient := newTerminalHookClient(batch.JobComplete)
	var firstJobCreations atomic.Int32
	firstClient.PrependReactor("create", "jobs", func(k8stesting.Action) (bool, runtime.Object, error) {
		firstJobCreations.Add(1)
		return false, nil, nil
	})
	firstJobStarted := make(chan struct{})
	releaseFirstJob := make(chan struct{})
	var startedOnce sync.Once
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseFirstJob) }) }
	t.Cleanup(release)
	firstClient.PrependReactor("get", "jobs", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if action.(k8stesting.GetAction).GetName() == "kelm-hook-1" {
			startedOnce.Do(func() { close(firstJobStarted) })
			<-releaseFirstJob
		}
		return false, nil, nil
	})

	first := Env{
		Name:       "first",
		Namespaces: []string{"first-target"},
		Hooks:      &HookPlan{Pre: []HookStep{testHookStep("first-pre")}},
	}
	second := Env{
		Name:       "second",
		Namespaces: []string{"second-target"},
		Hooks:      &HookPlan{Pre: []HookStep{testHookStep("second-pre")}},
	}
	var countdowns []CountdownCancel
	firstCallback := makeDeleteCallback(firstClient, &countdowns, first)
	firstDone := make(chan struct{})
	go func() {
		firstCallback(first.Namespaces)
		close(firstDone)
	}()
	select {
	case <-firstJobStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("Timed out waiting for the first hook")
	}

	firstCallback(first.Namespaces)
	if got := firstJobCreations.Load(); got != 1 {
		t.Fatalf("Expected overlapping callback for the same group to be skipped, got %d Jobs", got)
	}

	secondClient := newTerminalHookClient(batch.JobComplete)
	secondDone := make(chan struct{})
	go func() {
		makeDeleteCallback(secondClient, &countdowns, second)(second.Namespaces)
		close(secondDone)
	}()
	select {
	case <-secondDone:
	case <-time.After(2 * time.Second):
		t.Fatal("An independent group waited for the first group's hook")
	}
	if !hasNamespaceDeletion(secondClient, "second-target") {
		t.Error("Expected the independent group to proceed")
	}
	if jobs := createdHookJobs(t, secondClient); len(jobs) != 1 {
		t.Errorf("Expected one Job for the independent group, got %d", len(jobs))
	}

	release()
	select {
	case <-firstDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Timed out waiting for the first callback to finish")
	}
}

func TestResyncDoesNotRestoreLostPostHook(t *testing.T) {
	configureHookExecution(t)
	now := time.Now().UTC()
	remaining := makeNamespace("remaining", "env1", "1h", now.Add(-2*time.Hour).Format(time.RFC3339), now.Add(-2*time.Hour), "true")
	client := newTerminalHookClient(batch.JobComplete, remaining)
	var deletionAttempts atomic.Int32
	client.PrependReactor("delete", "namespaces", func(action k8stesting.Action) (bool, runtime.Object, error) {
		name := action.(k8stesting.DeleteAction).GetName()
		if name == "remaining" && deletionAttempts.Add(1) == 1 {
			return true, nil, errors.New("remaining namespace needs another attempt")
		}
		return true, nil, kerrors.NewNotFound(core.Resource("namespaces"), name)
	})
	env := Env{
		Name:       "env1",
		Namespaces: []string{"removed-declaration", "remaining"},
		Hooks:      &HookPlan{Post: []HookStep{testHookStep("lost-post")}},
	}
	var countdowns []CountdownCancel
	t.Cleanup(func() { cancelAllCountdowns(&countdowns) })
	makeDeleteCallback(client, &countdowns, env)(env.Namespaces)
	client.ClearActions()

	resyncCountdowns(client, &countdowns)
	deadline := time.Now().Add(2 * time.Second)
	for !hasNamespaceDeletion(client, "remaining") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !hasNamespaceDeletion(client, "remaining") {
		t.Fatal("Expected resync to delete the remaining namespace")
	}
	if jobs := createdHookJobs(t, client); len(jobs) != 0 {
		t.Errorf("Expected the disappeared post declaration to stay lost, got %+v", jobs)
	}
}

func TestMakeDeleteCallbackRecordsHookAndDeletionMetrics(t *testing.T) {
	configureHookExecution(t)
	client := newTerminalHookClient(batch.JobComplete)
	m := metrics.New(metrics.Options{Version: "0.2.2", HooksEnabled: true, PerEnvEnabled: true})

	env := Env{
		Name:       "env1",
		Namespaces: []string{"target"},
		Ttl:        time.Hour,
		ExpiresAt:  time.Now().UTC(),
		Hooks: &HookPlan{
			Pre:  []HookStep{testHookStep("pre1")},
			Post: []HookStep{testHookStep("post1")},
		},
	}
	m.UpsertEnv(env.toMetricsSnapshot())

	var countdowns []CountdownCancel
	makeDeleteCallbackWithMetrics(client, &countdowns, env, m)(env.Namespaces)

	families := gatherMetricsMap(t, m)
	assertAppGauge(t, families, "kelm_active_removals", nil, 0)
	assertAppGauge(t, families, "kelm_managed_environments", nil, 0)
	assertAppCounter(t, families, "kelm_environment_removals_total", map[string]string{"result": metrics.RemovalResultSuccess}, 1)
	assertAppCounter(t, families, "kelm_namespace_deletions_total", map[string]string{"state": "not-found"}, 1)
	assertAppCounter(t, families, "kelm_hook_executions_total", map[string]string{"phase": "pre", "outcome": "complete"}, 1)
	assertAppCounter(t, families, "kelm_hook_executions_total", map[string]string{"phase": "post", "outcome": "complete"}, 1)

	if h := metricWithLabels(families["kelm_hook_duration_seconds"], map[string]string{"phase": "pre"}); h == nil || h.GetHistogram().GetSampleCount() != 1 {
		t.Fatalf("expected 1 pre hook duration sample, got %v", h)
	}
	if h := metricWithLabels(families["kelm_hook_duration_seconds"], map[string]string{"phase": "post"}); h == nil || h.GetHistogram().GetSampleCount() != 1 {
		t.Fatalf("expected 1 post hook duration sample, got %v", h)
	}
	if h := metricWithLabels(families["kelm_namespace_deletion_duration_seconds"], map[string]string{"state": "not-found"}); h == nil || h.GetHistogram().GetSampleCount() != 1 {
		t.Fatalf("expected 1 namespace deletion duration sample, got %v", h)
	}
}

func TestMakeDeleteCallbackRecordsHookFailureUnknownBlockedAndRetryMetrics(t *testing.T) {
	t.Run("failed hook and retry scheduled", func(t *testing.T) {
		configureHookExecution(t)
		client := newTerminalHookClient(batch.JobFailed)
		client.PrependReactor("delete", "namespaces", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, errors.New("delete failed")
		})
		m := metrics.New(metrics.Options{Version: "0.2.2", HooksEnabled: true, PerEnvEnabled: false})
		env := Env{
			Name:       "env-retry",
			Namespaces: []string{"target"},
			Hooks:      &HookPlan{Pre: []HookStep{testHookStep("pre")}},
		}
		var countdowns []CountdownCancel
		t.Cleanup(func() { cancelAllCountdowns(&countdowns) })

		makeDeleteCallbackWithMetrics(client, &countdowns, env, m)(env.Namespaces)

		families := gatherMetricsMap(t, m)
		assertAppCounter(t, families, "kelm_hook_executions_total", map[string]string{"phase": "pre", "outcome": "failed"}, 1)
		assertAppCounter(t, families, "kelm_namespace_deletions_total", map[string]string{"state": "error"}, 1)
		assertAppCounter(t, families, "kelm_environment_removals_total", map[string]string{"result": metrics.RemovalResultRetryScheduled}, 1)
	})

	t.Run("ambiguous hook create records unknown outcome", func(t *testing.T) {
		configureHookExecution(t)
		client := fake.NewSimpleClientset()
		client.PrependReactor("create", "jobs", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, errors.New("ambiguous create")
		})
		m := metrics.New(metrics.Options{Version: "0.2.2", HooksEnabled: true, PerEnvEnabled: false})
		env := Env{
			Name:       "env-unknown",
			Namespaces: []string{"target"},
			Hooks:      &HookPlan{Pre: []HookStep{testHookStep("pre")}},
		}
		var countdowns []CountdownCancel
		makeDeleteCallbackWithMetrics(client, &countdowns, env, m)(env.Namespaces)

		families := gatherMetricsMap(t, m)
		assertAppCounter(t, families, "kelm_hook_executions_total", map[string]string{"phase": "pre", "outcome": "unknown"}, 1)
	})

	t.Run("hooks disabled records blocked removal", func(t *testing.T) {
		resetHooksConfigEnv(t)
		client := fake.NewSimpleClientset()
		m := metrics.New(metrics.Options{Version: "0.2.2", HooksEnabled: false, PerEnvEnabled: false})
		env := Env{
			Name:       "env-blocked",
			Namespaces: []string{"target"},
			Hooks:      &HookPlan{Pre: []HookStep{testHookStep("pre")}},
		}
		var countdowns []CountdownCancel
		makeDeleteCallbackWithMetrics(client, &countdowns, env, m)(env.Namespaces)

		families := gatherMetricsMap(t, m)
		assertAppCounter(t, families, "kelm_environment_removals_total", map[string]string{"result": metrics.RemovalResultBlocked}, 1)
		assertAppGauge(t, families, "kelm_active_removals", nil, 0)
	})
}
