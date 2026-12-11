package k8s

import (
	"context"
	"fmt"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// JobState is the observed state of a submitted Job.
type JobState string

const (
	JobComplete JobState = "complete"
	JobFailed   JobState = "failed"
	JobUnknown  JobState = "unknown"
)

// JobResult identifies a submitted Job and its observed state.
type JobResult struct {
	Name  string
	State JobState
}

// RunJob submits one Job and polls the returned name until it reaches a terminal state.
func RunJob(
	ctx context.Context,
	client kubernetes.Interface,
	job *batchv1.Job,
	pollingPeriod time.Duration,
) (JobResult, error) {
	created, err := client.BatchV1().Jobs(job.Namespace).Create(ctx, job, metav1.CreateOptions{})
	result := JobResult{State: JobUnknown}
	if created != nil {
		result.Name = created.Name
	}
	if err != nil {
		return result, fmt.Errorf("create job: %w", err)
	}
	if result.Name == "" {
		return result, fmt.Errorf("create job: response has an empty metadata.name")
	}
	if pollingPeriod <= 0 {
		return result, fmt.Errorf("poll job %q: polling period must be positive", result.Name)
	}

	ticker := time.NewTicker(pollingPeriod)
	defer ticker.Stop()

	for {
		if err := ctx.Err(); err != nil {
			return result, fmt.Errorf("wait for job %q: %w", result.Name, err)
		}

		current, err := client.BatchV1().Jobs(job.Namespace).Get(ctx, result.Name, metav1.GetOptions{})
		if err != nil {
			return result, fmt.Errorf("get job %q: %w", result.Name, err)
		}
		if err := ctx.Err(); err != nil {
			return result, fmt.Errorf("wait for job %q: %w", result.Name, err)
		}

		for _, condition := range current.Status.Conditions {
			if condition.Status != corev1.ConditionTrue {
				continue
			}
			switch condition.Type {
			case batchv1.JobComplete:
				result.State = JobComplete
				return result, nil
			case batchv1.JobFailed:
				result.State = JobFailed
				return result, fmt.Errorf(
					"job %q failed: reason=%q message=%q",
					result.Name,
					condition.Reason,
					condition.Message,
				)
			}
		}

		select {
		case <-ctx.Done():
			return result, fmt.Errorf("wait for job %q: %w", result.Name, ctx.Err())
		case <-ticker.C:
		}
	}
}
