package actions

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/robfig/cron/v3"
	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/services"
	"app/support/queue"
)

type TaskRef struct {
	ID            string
	WorkspaceID   string
	AssigneeBotID string
}

func EnqueueBotRun(ctx context.Context, task TaskRef, attempt string) (string, error) {
	if _, err := uuid.Parse(task.ID); err != nil {
		return "", fmt.Errorf("任务 ID 无效")
	}
	key := "task-" + task.ID
	if attempt != "" {
		key += "-" + attempt
	}
	return services.From(ctx).Queue.Enqueue(ctx, "bot-run", map[string]any{
		"taskId": task.ID,
	}, queue.Options{
		IdempotencyKey: key,
		GroupID:        task.AssigneeBotID,
	})
}

func EnqueueEngineeringRun(ctx context.Context, payload map[string]any, key string) (string, error) {
	return services.From(ctx).Queue.Enqueue(ctx, "engineering-run", payload, queue.Options{
		IdempotencyKey: key,
		GroupID:        fmt.Sprint(payload["botId"]),
	})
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

func StartRoutineRun(ctx context.Context, routine RoutineRef, now time.Time, attemptSuffix string) (RoutineRunResult, error) {
	open, err := db.Select[int](ctx,
		`select 1 from tasks
		 where routine_id = cast(? as uuid)
		   and status in ('backlog', 'doing', 'waiting_on_me')
		 limit 1`,
		routine.ID,
	)
	if err != nil {
		return RoutineRunResult{}, err
	}
	if len(open) > 0 {
		return RoutineRunResult{Reason: "上一次运行仍在进行"}, nil
	}

	capRows, err := db.Select[int](ctx,
		`select daily_task_cap from workspaces where id = cast(? as uuid)`,
		routine.WorkspaceID,
	)
	if err != nil {
		return RoutineRunResult{}, err
	}
	dailyCap := 50
	if len(capRows) > 0 {
		dailyCap = capRows[0]
	}
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	count, err := db.SelectOne[int](ctx,
		`select count(*)::int from tasks
		 where workspace_id = cast(? as uuid) and created_at >= ?`,
		routine.WorkspaceID, startOfDay,
	)
	if err != nil {
		return RoutineRunResult{}, err
	}
	if count >= dailyCap {
		return RoutineRunResult{Reason: fmt.Sprintf("今日任务上限（%d）已达到", dailyCap)}, nil
	}

	title := truncateRunes(routine.Name+" · "+routineRunLabel(routine, now), 200)
	taskID, err := db.SelectOne[string](ctx,
		`insert into tasks (
		   workspace_id, title, body, status, assignee_bot_id, source, routine_id
		 ) values (
		   cast(? as uuid), ?, ?, 'backlog', cast(? as uuid), 'routine', cast(? as uuid)
		 ) returning id::text`,
		routine.WorkspaceID, title, routine.Prompt, routine.BotID, routine.ID,
	)
	if err != nil {
		return RoutineRunResult{}, err
	}

	attempt := fmt.Sprintf("routine-%s-%d", routine.ID, now.UnixNano())
	if attemptSuffix != "" {
		attempt = attemptSuffix
	}
	jobID, err := EnqueueBotRun(ctx, TaskRef{
		ID:            taskID,
		WorkspaceID:   routine.WorkspaceID,
		AssigneeBotID: routine.BotID,
	}, attempt)
	return RoutineRunResult{
		OK:      true,
		TaskID:  taskID,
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

func RetryTask(ctx context.Context, taskID string) (bool, error) {
	rows, err := db.Select[struct {
		ID            string  `db:"id"`
		WorkspaceID   string  `db:"workspace_id"`
		Status        string  `db:"status"`
		AssigneeBotID *string `db:"assignee_bot_id"`
	}](ctx,
		`select id::text, workspace_id::text, status::text, assignee_bot_id::text
		 from tasks where id = cast(? as uuid)`,
		taskID,
	)
	if err != nil {
		return false, err
	}
	if len(rows) == 0 {
		return false, fmt.Errorf("任务不存在，或者你没有访问权限。")
	}
	task := rows[0]
	if task.Status != "failed" && task.Status != "backlog" && task.Status != "doing" {
		return false, fmt.Errorf("只有失败、等待中或卡住的任务可以重新启动。")
	}
	if task.AssigneeBotID == nil {
		return false, fmt.Errorf("请先为任务指定一个 Bot。")
	}

	active, err := db.Select[struct {
		ID    string  `db:"id"`
		JobID *string `db:"job_id"`
	}](ctx,
		`select id::text, job_id from runs
		 where task_id = cast(? as uuid) and status in ('queued', 'running', 'waiting')`,
		task.ID,
	)
	if err != nil {
		return false, err
	}
	for _, run := range active {
		if run.JobID != nil {
			jobs, err := db.Select[string](ctx,
				`select id::text from pgboss.job
				 where id = cast(? as uuid) and state = 'active'`,
				*run.JobID,
			)
			if err == nil && len(jobs) > 0 {
				return false, fmt.Errorf("这个任务仍在处理中，请稍等。")
			}
		}
		_, _ = db.Exec(ctx,
			`update runs set status = 'failed', ended_at = now(),
			 error = 'Worker 意外停止，任务可以重试。'
			 where id = cast(? as uuid) and status in ('queued', 'running', 'waiting')`,
			run.ID,
		)
	}
	if _, err := db.Exec(ctx,
		`update tasks set status = 'backlog', result = null where id = cast(? as uuid)`,
		task.ID,
	); err != nil {
		return false, err
	}

	digest := sha1.Sum([]byte(fmt.Sprintf("%s:%d", task.ID, date.Now(ctx).UnixNano())))
	attempt := "retry-" + hex.EncodeToString(digest[:])[:12]
	jobID, err := EnqueueBotRun(ctx, TaskRef{
		ID:            task.ID,
		WorkspaceID:   task.WorkspaceID,
		AssigneeBotID: *task.AssigneeBotID,
	}, attempt)
	if err != nil {
		return false, err
	}
	return jobID != "", nil
}
