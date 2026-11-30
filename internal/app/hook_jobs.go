package kelm

import (
	"context"
	"time"

	"kelm/internal/pkg/k8s"

	"github.com/sirupsen/logrus"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

const (
	hookJobGenerateName                  = "kelm-hook-"
	hookJobTTLSecondsAfterFinished int32 = 259200
	hookJobPollingPeriod                 = time.Second
)

func newHookJob(step HookStep, config hooksConfig) *batch.Job {
	backoffLimit := config.Retries
	activeDeadlineSeconds := config.ActiveDeadlineSeconds
	ttlSecondsAfterFinished := hookJobTTLSecondsAfterFinished
	return &batch.Job{
		ObjectMeta: meta.ObjectMeta{
			Namespace:    kelmNamespace,
			GenerateName: hookJobGenerateName,
		},
		Spec: batch.JobSpec{
			BackoffLimit:            &backoffLimit,
			ActiveDeadlineSeconds:   &activeDeadlineSeconds,
			TTLSecondsAfterFinished: &ttlSecondsAfterFinished,
			Template: core.PodTemplateSpec{
				Spec: core.PodSpec{
					ServiceAccountName: config.ServiceAccountName,
					RestartPolicy:      core.RestartPolicyNever,
					Containers: []core.Container{
						{
							Name:    "hook",
							Image:   step.Image,
							Command: step.Command,
							Args:    step.Args,
						},
					},
				},
			},
		},
	}
}

func runHookPhase(client kubernetes.Interface, envName, phase string, steps []HookStep, config hooksConfig) {
	for _, step := range steps {
		job := newHookJob(step, config)
		ctx, cancel := context.WithTimeout(
			context.Background(),
			time.Duration(config.ActiveDeadlineSeconds)*time.Second,
		)
		result, err := k8s.RunJob(ctx, client, job, hookJobPollingPeriod)
		cancel()

		fields := logrus.Fields{
			"environment": envName,
			"phase":       phase,
			"step":        step.Name,
			"job":         result.Name,
			"outcome":     result.State,
		}
		if err != nil {
			logrus.WithFields(fields).Errorf("Removal hook did not complete successfully: %v", err)
			return
		}
		logrus.WithFields(fields).Info("Removal hook completed")
	}
}
