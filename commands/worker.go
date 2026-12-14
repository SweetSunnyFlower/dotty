package commands

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/date"

	"app/actions"
	"app/services"
	"app/support/queue"
)

type Worker struct{}

func (*Worker) Name() string        { return "worker" }
func (*Worker) Description() string { return "Process pg-boss Agent jobs and due routines" }
func (*Worker) LongRunning() bool   { return true }

func (*Worker) Run(ctx context.Context, c *console.Console) error {
	client := services.From(ctx).Queue
	if recovered, err := client.RecoverExpired(ctx, "bot-run"); err != nil {
		return err
	} else if recovered > 0 {
		slog.WarnContext(ctx, "recovered expired Agent jobs", "count", recovered)
	}
	slots := make(chan struct{}, 3)
	var running sync.WaitGroup
	poll := time.NewTicker(2 * time.Second)
	defer poll.Stop()
	routines := time.NewTicker(time.Minute)
	defer routines.Stop()
	lastRoutineCheck := time.Time{}

	runRoutines := func() {
		due, started, err := actions.DispatchDueRoutines(ctx, date.Now(ctx))
		if err != nil {
			if ctx.Err() == nil {
				slog.ErrorContext(ctx, "routine dispatch failed", "error", err)
			}
			return
		}
		lastRoutineCheck = time.Now()
		if due > 0 {
			slog.InfoContext(ctx, "routines dispatched", "due", due, "started", started)
		}
	}

	for {
		if ctx.Err() != nil {
			break
		}
		if lastRoutineCheck.IsZero() || time.Since(lastRoutineCheck) >= 55*time.Second {
			runRoutines()
		}

		for {
			select {
			case slots <- struct{}{}:
				job, err := client.Claim(ctx, "bot-run")
				if err != nil || job == nil {
					<-slots
					if err != nil && ctx.Err() == nil {
						slog.ErrorContext(ctx, "claim bot-run failed", "error", err)
					}
					goto claimed
				}
				running.Add(1)
				go func() {
					defer running.Done()
					defer func() { <-slots }()
					processJob(ctx, client, *job)
				}()
			default:
				goto claimed
			}
		}
	claimed:
		if job, err := client.Claim(ctx, "dispatch-routines"); err == nil && job != nil {
			processDispatchJob(ctx, client, *job)
		}

		select {
		case <-ctx.Done():
		case <-poll.C:
		case <-routines.C:
			runRoutines()
		}
	}
	running.Wait()
	return nil
}

func processJob(ctx context.Context, client *queue.Client, job queue.Job) {
	heartbeatCtx, stopHeartbeat := context.WithCancel(ctx)
	defer stopHeartbeat()
	go client.Heartbeat(heartbeatCtx, job)

	output, retryErr := actions.ProcessBotJob(ctx, job)
	stopHeartbeat()
	queueCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if retryErr != nil {
		if err := client.Fail(queueCtx, job, map[string]any{"error": retryErr.Error()}); err != nil {
			slog.ErrorContext(ctx, "queue retry failed", "job", job.ID, "error", err)
		}
		return
	}
	if err := client.Complete(queueCtx, job, output); err != nil {
		slog.ErrorContext(ctx, "queue complete failed", "job", job.ID, "error", err)
	}
}

func processDispatchJob(ctx context.Context, client *queue.Client, job queue.Job) {
	due, started, err := actions.DispatchDueRoutines(ctx, date.Now(ctx))
	queueCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err != nil {
		if retryErr := client.Fail(queueCtx, job, map[string]any{"error": err.Error()}); retryErr != nil {
			slog.ErrorContext(ctx, "dispatch failure could not be recorded", "error", retryErr)
		}
		return
	}
	if err := client.Complete(queueCtx, job, map[string]any{"due": due, "started": started}); err != nil {
		slog.ErrorContext(ctx, "dispatch completion could not be recorded", "error", err)
	}
}
