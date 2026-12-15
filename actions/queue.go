package actions

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/robfig/cron/v3"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/models"
)

type TaskRef struct {
	ID            string
	WorkspaceID   string
	AssigneeBotID string
}

func EnqueueBotRun(ctx context.Context, task TaskRef) (string, error) {
	if _, err := uuid.Parse(task.ID); err != nil {
		return "", fmt.Errorf("任务 ID 无效")
	}
	active, err := activeRunForTask(ctx, task.ID)
	if err != nil {
		return "", err
	}
	if active != nil {
		if active.Status == "queued" && active.JobID != nil && *active.JobID != "" {
			return *active.JobID, nil
		}
		return "", fmt.Errorf("任务已经在处理中或等待处理")
	}

	var jobID, runID string
	err = db.Transaction(ctx, func(txCtx context.Context) error {
		var botID *string
		if task.AssigneeBotID != "" {
			value := task.AssigneeBotID
			botID = &value
		}
		run := models.Run{
			WorkspaceID: task.WorkspaceID, TaskID: &task.ID, BotID: botID, Status: "queued",
		}
		if err := model.Create(txCtx, &run); err != nil {
			return err
		}
		runID = run.ID
		dispatched, err := queue.Dispatch(txCtx, RunBotTask{TaskID: task.ID})
		if err != nil {
			return err
		}
		jobID = string(dispatched)
		_, err = model.Query[models.Run]().WhereEq("id", run.ID).Update(txCtx, db.Values{"job_id": jobID})
		return err
	})
	if err != nil && runID != "" {
		_, _ = model.Query[models.Run]().
			WhereEq("id", runID).
			WhereEq("status", "queued").
			Update(context.WithoutCancel(ctx), db.Values{
				"status": "failed", "ended_at": date.Now(ctx), "error": "无法加入后台队列",
			})
		return "", err
	}
	return jobID, nil
}

func EnqueueBotResume(ctx context.Context, task TaskRef, itemID string) (string, error) {
	jobID, err := queue.Dispatch(ctx, RunBotTask{TaskID: task.ID, ResumeItemID: itemID})
	return string(jobID), err
}

func activeRunForTask(ctx context.Context, taskID string) (*models.Run, error) {
	runs, err := model.Query[models.Run]().
		WhereEq("task_id", taskID).
		WhereIn("status", []string{"queued", "running", "waiting"}).
		Latest("created_at").
		Limit(1).
		Get(ctx)
	if err != nil {
		return nil, err
	}
	if len(runs) == 0 {
		return nil, nil
	}
	return &runs[0], nil
}

type RoutineRef struct {
	ID          string
	WorkspaceID string
	BotID       string
	Name        string
	Prompt      string
	Cron        string
	TimeZone    string
}

type RoutineRunResult struct {
	OK      bool
	TaskID  string
	Started bool
	Reason  string
}

func StartRoutineRun(ctx context.Context, routine RoutineRef, now time.Time) (RoutineRunResult, error) {
	open, err := model.Query[models.Task]().
		WhereEq("routine_id", routine.ID).
		WhereIn("status", []string{"backlog", "doing", "waiting_on_me"}).
		Exists(ctx)
	if err != nil {
		return RoutineRunResult{}, err
	}
	if open {
		return RoutineRunResult{Reason: "上一次运行仍在进行"}, nil
	}

	usage, err := DailyUsageForWorkspace(ctx, routine.WorkspaceID, now)
	if err != nil {
		return RoutineRunResult{}, err
	}
	dailyCap := usage.DailyTaskCap
	count, err := model.Query[models.Task]().
		WhereEq("workspace_id", routine.WorkspaceID).
		WhereGe("created_at", usage.Since).
		Count(ctx)
	if err != nil {
		return RoutineRunResult{}, err
	}
	if count >= dailyCap {
		return RoutineRunResult{Reason: fmt.Sprintf("今日任务上限（%d）已达到", dailyCap)}, nil
	}

	title := truncateRunes(routine.Name+" · "+routineRunLabel(routine, now), 200)
	botID := routine.BotID
	routineID := routine.ID
	task := models.Task{
		WorkspaceID: routine.WorkspaceID, Title: title, Body: routine.Prompt, Status: "backlog",
		AssigneeBotID: &botID, Source: "routine", RoutineID: &routineID,
	}
	if err := model.Create(ctx, &task); err != nil {
		return RoutineRunResult{}, err
	}
	BroadcastWorkspaceChange(ctx, routine.WorkspaceID, "tasks", "created", &botID, &task.ID)

	jobID, err := EnqueueBotRun(ctx, TaskRef{
		ID:            task.ID,
		WorkspaceID:   routine.WorkspaceID,
		AssigneeBotID: routine.BotID,
	})
	return RoutineRunResult{
		OK:      true,
		TaskID:  task.ID,
		Started: err == nil && jobID != "",
	}, nil
}

func routineRunLabel(routine RoutineRef, now time.Time) string {
	location, err := time.LoadLocation(routine.TimeZone)
	if err != nil {
		location = time.Local
	}
	local := now.In(location)
	label := fmt.Sprintf("%d月%d日 %s", int(local.Month()), local.Day(), chineseWeekday(local.Weekday()))
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	if schedule, err := parser.Parse("CRON_TZ=" + routine.TimeZone + " " + routine.Cron); err == nil {
		fields := strings.Fields(routine.Cron)
		if len(fields) == 5 {
			hourly := fields[1] == "*" || strings.HasPrefix(fields[1], "*/") || routine.Cron == "* * * * *"
			_ = schedule
			if hourly || fields[2] != "*" || fields[3] != "*" {
				label += " " + local.Format("15:04")
			}
		}
	}
	return label
}

func chineseWeekday(day time.Weekday) string {
	return [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[day]
}

func NextRoutineTime(expression, timeZone string, after time.Time) (*time.Time, error) {
	if _, err := time.LoadLocation(timeZone); err != nil {
		return nil, err
	}
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	schedule, err := parser.Parse("CRON_TZ=" + timeZone + " " + expression)
	if err != nil {
		return nil, err
	}
	next := schedule.Next(after)
	return &next, nil
}

func RoutineNextRun(ctx context.Context, enabled bool, expression, timeZone string) (*time.Time, error) {
	if !enabled {
		return nil, nil
	}
	return NextRoutineTime(expression, timeZone, date.Now(ctx))
}

func RetryTask(ctx context.Context, taskID string) (bool, error) {
	if _, err := uuid.Parse(taskID); err != nil {
		return false, &db.NotFoundError{Table: "tasks"}
	}
	task, err := model.Find[models.Task](ctx, taskID)
	if err != nil {
		return false, err
	}
	if _, err := AuthorizeWorkspace(ctx, task.WorkspaceID); err != nil {
		return false, err
	}
	if task.Status != "failed" && task.Status != "backlog" && task.Status != "doing" && task.Status != "done" {
		return false, fmt.Errorf("只有失败、已完成、等待中或卡住的任务可以重新启动。")
	}
	if task.AssigneeBotID == nil {
		return false, fmt.Errorf("请先为任务指定一个 Bot。")
	}

	active, err := activeRunForTask(ctx, task.ID)
	if err != nil {
		return false, err
	}
	if active != nil {
		return false, fmt.Errorf("任务已经在队列中或正在处理中，请稍候。")
	}
	if err := model.Update(ctx, &task, db.Values{"status": "backlog", "result": nil}); err != nil {
		return false, err
	}
	BroadcastWorkspaceChange(ctx, task.WorkspaceID, "tasks", "updated", task.AssigneeBotID, &task.ID)

	jobID, err := EnqueueBotRun(ctx, TaskRef{
		ID:            task.ID,
		WorkspaceID:   task.WorkspaceID,
		AssigneeBotID: *task.AssigneeBotID,
	})
	if err != nil {
		return false, err
	}
	return jobID != "", nil
}
