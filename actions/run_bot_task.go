package actions

import (
	"context"
	"time"

	"go.laravel.com/queue"
)

// RunBotTask runs one attempt of a background agent task on the framework queue.
type RunBotTask struct {
	TaskID       string `json:"taskId"`
	ResumeItemID string `json:"resumeItemId,omitempty"`
}

func (RunBotTask) JobName() string { return "agents.run" }

func (RunBotTask) JobOptions() queue.Options {
	return queue.Options{
		RetryFor:  2 * time.Hour,
		MaxErrors: 3,
		Backoff:   []time.Duration{10 * time.Second, time.Minute},
		Timeout:   45 * time.Minute,
	}
}

func (j RunBotTask) Handle(ctx context.Context) error {
	_, err := ProcessBotTask(ctx, j.TaskID, j.ResumeItemID)
	return err
}
