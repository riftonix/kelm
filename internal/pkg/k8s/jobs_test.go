package k8s

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestRunJobComplete(t *testing.T) {
	job := testJob()
	job.Status.Conditions = []batchv1.JobCondition{
		{Type: batchv1.JobComplete, Status: corev1.ConditionTrue},
	}
	client := newNamedJobClient("hook-complete-abc12")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	result, err := RunJob(ctx, client, job, time.Hour)
	if err != nil {
		t.Fatalf("RunJob returned an error: %v", err)
	}
	if result.Name != "hook-complete-abc12" || result.State != JobComplete {
		t.Fatalf("RunJob returned %+v, want the generated name and complete state", result)
	}
	assertJobActions(t, client, "create", "get")
}

func TestRunJobFailed(t *testing.T) {
	job := testJob()
	job.Status.Conditions = []batchv1.JobCondition{
		{
			Type:    batchv1.JobFailed,
			Status:  corev1.ConditionTrue,
			Reason:  "BackoffLimitExceeded",
			Message: "Job has reached the specified backoff limit",
		},
	}
	client := newNamedJobClient("hook-failed-abc12")

	result, err := RunJob(context.Background(), client, job, time.Hour)
	if err == nil {
		t.Fatal("RunJob returned no error for a failed Job")
	}
	if result.Name != "hook-failed-abc12" || result.State != JobFailed {
		t.Fatalf("RunJob returned %+v, want the generated name and failed state", result)
	}
	if !strings.Contains(err.Error(), "BackoffLimitExceeded") ||
		!strings.Contains(err.Error(), "Job has reached the specified backoff limit") {
		t.Fatalf("RunJob error %q does not contain the failure reason and message", err)
	}
	assertJobActions(t, client, "create", "get")
}

func TestRunJobCreateAmbiguity(t *testing.T) {
	createErr := errors.New("connection lost after request submission")
	tests := []struct {
		name     string
		created  *batchv1.Job
		wantName string
	}{
		{name: "unknown name"},
		{
			name:     "returned name is preserved",
			created:  &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "hook-ambiguous-abc12"}},
			wantName: "hook-ambiguous-abc12",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			client := fake.NewSimpleClientset()
			client.PrependReactor("create", "jobs", func(k8stesting.Action) (bool, runtime.Object, error) {
				if testCase.created == nil {
					return true, nil, createErr
				}
				return true, testCase.created, createErr
			})

			result, err := RunJob(context.Background(), client, testJob(), time.Millisecond)
			if !errors.Is(err, createErr) {
				t.Fatalf("RunJob error %v does not wrap the create error", err)
			}
			if result.Name != testCase.wantName || result.State != JobUnknown {
				t.Fatalf("RunJob returned %+v, want name %q and unknown state", result, testCase.wantName)
			}
			assertJobActions(t, client, "create")
		})
	}
}

func TestRunJobGetError(t *testing.T) {
	tests := []struct {
		name         string
		getErr       error
		wantNotFound bool
	}{
		{name: "API error", getErr: errors.New("temporary API failure")},
		{
			name:         "Job disappeared",
			getErr:       k8serrors.NewNotFound(batchv1.Resource("jobs"), "hook-get-abc12"),
			wantNotFound: true,
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			client := newNamedJobClient("hook-get-abc12")
			client.PrependReactor("get", "jobs", func(k8stesting.Action) (bool, runtime.Object, error) {
				return true, nil, testCase.getErr
			})

			result, err := RunJob(context.Background(), client, testJob(), time.Hour)
			if !errors.Is(err, testCase.getErr) {
				t.Fatalf("RunJob error %v does not wrap the get error", err)
			}
			if testCase.wantNotFound && !k8serrors.IsNotFound(err) {
				t.Fatalf("RunJob error %v is not recognized as NotFound", err)
			}
			if result.Name != "hook-get-abc12" || result.State != JobUnknown {
				t.Fatalf("RunJob returned %+v, want the generated name and unknown state", result)
			}
			assertJobActions(t, client, "create", "get")
		})
	}
}

func TestRunJobEmptyCreatedName(t *testing.T) {
	client := fake.NewSimpleClientset()
	client.PrependReactor("create", "jobs", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, &batchv1.Job{}, nil
	})

	result, err := RunJob(context.Background(), client, testJob(), time.Millisecond)
	if err == nil {
		t.Fatal("RunJob returned no error for an empty created name")
	}
	if result.Name != "" || result.State != JobUnknown {
		t.Fatalf("RunJob returned %+v, want an empty name and unknown state", result)
	}
	assertJobActions(t, client, "create")
}

func TestRunJobPendingIsBoundedByContext(t *testing.T) {
	client := newNamedJobClient("hook-pending-abc12")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()

	result, err := RunJob(ctx, client, testJob(), 10*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("RunJob error %v does not wrap context.DeadlineExceeded", err)
	}
	if result.Name != "hook-pending-abc12" || result.State != JobUnknown {
		t.Fatalf("RunJob returned %+v, want the generated name and unknown state", result)
	}

	getCalls := 0
	for _, action := range client.Actions() {
		if action.GetVerb() == "get" {
			getCalls++
		}
	}
	if getCalls < 1 || getCalls > 20 {
		t.Fatalf("RunJob made %d get calls, want bounded ticker-based polling", getCalls)
	}
}

func testJob() *batchv1.Job {
	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: "hook-",
			Namespace:    "test-namespace",
		},
	}
}

func newNamedJobClient(name string) *fake.Clientset {
	client := fake.NewSimpleClientset()
	client.PrependReactor("create", "jobs", func(action k8stesting.Action) (bool, runtime.Object, error) {
		job := action.(k8stesting.CreateAction).GetObject().(*batchv1.Job)
		job.Name = name
		return false, nil, nil
	})
	return client
}

func assertJobActions(t *testing.T, client *fake.Clientset, wantVerbs ...string) {
	t.Helper()
	actions := client.Actions()
	if len(actions) != len(wantVerbs) {
		t.Fatalf("Got %d client actions, want %d: %#v", len(actions), len(wantVerbs), actions)
	}
	for i, wantVerb := range wantVerbs {
		if actions[i].GetVerb() != wantVerb || actions[i].GetResource().Resource != "jobs" {
			t.Errorf("Action %d is %s %s, want %s jobs", i, actions[i].GetVerb(), actions[i].GetResource().Resource, wantVerb)
		}
	}
}
