package actions

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/services"
	"app/support/deepseek"
	"app/support/queue"
)

const (
	maxAgentSteps        = 15
	maxParallelPerOffice = 3
	queueCheckSeconds    = 15
	maxQueueChecks       = 240
)

type botTaskRow struct {
	ID             string  `db:"id"`
	WorkspaceID    string  `db:"workspace_id"`
	Title          string  `db:"title"`
	Body           string  `db:"body"`
	Status         string  `db:"status"`
	Depth          int     `db:"depth"`
	AssigneeBotID  *string `db:"assignee_bot_id"`
	CreatedByBotID *string `db:"created_by_bot_id"`
	ParentTaskID   *string `db:"parent_task_id"`
	Source         string  `db:"source"`
}

func ProcessBotJob(ctx context.Context, job queue.Job) (any, error) {
	taskID, _ := job.Data.V["taskId"].(string)
	if taskID == "" {
		return map[string]any{"skipped": "missing taskId"}, nil
	}
	tasks, err := db.Select[botTaskRow](ctx,
		`select id::text, workspace_id::text, title, body, status::text, depth,
		        assignee_bot_id::text, created_by_bot_id::text, parent_task_id::text, source::text
		 from tasks where id = cast(? as uuid)`,
		taskID,
	)
	if err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return map[string]any{"skipped": "task not found"}, nil
	}
	task := tasks[0]
	if task.Status != "backlog" && task.Status != "doing" && task.Status != "failed" {
		return map[string]any{"skipped": "task is " + task.Status}, nil
	}

	runID, alive, err := releaseStaleRuns(ctx, task.ID, job.ID)
	if err != nil {
		return nil, err
	}
	if alive != "" && alive != job.ID {
		return map[string]any{"skipped": "另一个运行正在处理这个任务"}, nil
	}
	if task.AssigneeBotID == nil {
		return finishTaskFailure(ctx, task, "", "", "这个任务还没有分配 Bot。", "error"), nil
	}

	if err := waitForFreeDesk(ctx, task.WorkspaceID, *task.AssigneeBotID, job.ID); err != nil {
		return nil, err
	}
	chat, err := LoadAgentContext(ctx, *task.AssigneeBotID, "")
	if err != nil {
		return nil, err
	}
	if chat == nil || chat.Bot.WorkspaceID != task.WorkspaceID {
		return finishTaskFailure(ctx, task, "", "", "负责这个任务的 Bot 已不存在。", "error"), nil
	}

	capCents, err := dailySpendCap(ctx, task.WorkspaceID)
	if err != nil {
		return nil, err
	}
	spentCents, err := spentToday(ctx, task.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if spentCents >= float64(capCents) {
		reason := fmt.Sprintf("今日费用上限（$%.2f）已达到，请在设置中提高上限或明天再试。", float64(capCents)/100)
		return finishTaskFailure(ctx, task, chat.Bot.ID, "", reason, "resting"), nil
	}

	if runID == "" {
		runID, err = db.SelectOne[string](ctx,
			`insert into runs (workspace_id, task_id, bot_id, job_id, status, started_at)
			 values (cast(? as uuid), cast(? as uuid), cast(? as uuid), ?, 'running', now())
			 returning id::text`,
			task.WorkspaceID, task.ID, chat.Bot.ID, job.ID,
		)
		if err != nil {
			if strings.Contains(err.Error(), "runs_one_active_per_task") {
				return map[string]any{"skipped": "already running"}, nil
			}
			return nil, err
		}
	}

	_, _ = db.Exec(ctx, `update tasks set status = 'doing' where id = cast(? as uuid)`, task.ID)
	_, _ = db.Exec(ctx,
		`update bots set status = 'working', status_detail = ?, last_active_at = now()
		 where id = cast(? as uuid)`,
		truncateRunes("正在处理“"+task.Title+"”", 280), chat.Bot.ID,
	)
	_ = logTaskActivity(ctx, task.WorkspaceID, chat.Bot.ID, task.ID, "run_started", "开始处理“"+task.Title+"”")

	createdBy := ""
	if task.CreatedByBotID != nil {
		names, _ := db.Select[string](ctx,
			`select name from bots where id = cast(? as uuid)`,
			*task.CreatedByBotID,
		)
		if len(names) > 0 {
			createdBy = names[0]
		}
	} else if task.Source == "routine" {
		createdBy = "你的例行任务（按计划自动运行）"
	}

	toolbox, err := buildAgentToolbox(ctx, chat, ToolContext{
		Mode:         "run",
		UserID:       chat.OwnerID,
		Source:       task.Source,
		ParentTaskID: task.ID,
		ParentDepth:  task.Depth,
		ParentSource: task.Source,
		TaskID:       task.ID,
		RunID:        runID,
		TaskTitle:    task.Title,
	})
	if err != nil {
		return nil, err
	}

	client := services.From(ctx).DeepSeek
	modelMessages := []deepseek.Message{
		{Role: "system", Content: BuildRunInstructions(chat, date.Now(ctx), task.Title, task.Body, task.Depth, createdBy)},
		{Role: "user", Content: "开始处理：" + task.Title},
	}
	finalText := ""
	steps := 0
	inputTokens := 0
	outputTokens := 0
	runCents := 0.0
	accessGrants := 0
	type handoffTarget struct {
		ID   string
		Name string
	}
	var handoff *handoffTarget
	abortedForSpend := false

	for round := 0; round < 3; round++ {
		grantsBefore := accessGrants
		for steps < maxAgentSteps {
			result, streamErr := client.StreamStep(
				ctx, chat.Bot.Model, modelMessages, toolbox.deepSeekTools(), nil, nil,
			)
			if streamErr != nil {
				if ctx.Err() != nil {
					return map[string]any{"status": "stopped"}, ctx.Err()
				}
				reason := friendlyAIError(streamErr)
				output := finishTaskFailureWithRun(ctx, task, chat.Bot.ID, runID, reason, "error")
				if isRetryableAIError(streamErr) {
					return output, streamErr
				}
				return output, nil
			}

			steps++
			inputTokens += result.Usage.PromptTokens
			outputTokens += result.Usage.CompletionTokens
			stepCents := estimateStepCostCents(chat.Bot.Model, result.Usage)
			runCents = round4(runCents + stepCents)
			spentCents += stepCents
			_, _ = db.Exec(ctx,
				`update runs set steps = ?, input_tokens = ?, output_tokens = ?, cost_cents = ?
				 where id = cast(? as uuid)`,
				steps, inputTokens, outputTokens, runCents, runID,
			)

			assistantMessage := deepseek.Message{Role: "assistant"}
			if result.Content != "" {
				assistantMessage.Content = result.Content
			}
			if len(result.ToolCalls) > 0 {
				assistantMessage.ToolCalls = result.ToolCalls
			}
			modelMessages = append(modelMessages, assistantMessage)
			finalText = result.Content
			if len(result.ToolCalls) == 0 {
				break
			}

			for _, call := range result.ToolCalls {
				args, parseErr := parseToolArguments(call.Function.Arguments)
				var output any
				var executeErr error
				if parseErr != nil {
					output = map[string]any{"ok": false, "error": "工具参数不是有效的 JSON。"}
				} else {
					output, executeErr = toolbox.execute(ctx, call.Function.Name, args)
				}
				if executeErr != nil {
					if ctx.Err() != nil {
						return map[string]any{"status": "stopped"}, ctx.Err()
					}
					output = map[string]any{"ok": false, "error": friendlyToolError(executeErr)}
				}

				if resultMap, ok := output.(map[string]any); ok {
					if granted, _ := resultMap["granted"].(bool); granted {
						accessGrants++
					}
					if targetID, _ := resultMap["handoffBotId"].(string); targetID != "" {
						targetName, _ := resultMap["handedOff"].(string)
						handoff = &handoffTarget{ID: targetID, Name: targetName}
					}
				}
				modelMessages = append(modelMessages, deepseek.Message{
					Role:       "tool",
					Name:       call.Function.Name,
					ToolCallID: call.ID,
					Content:    toolOutputJSON(output),
				})
				if summary := describeToolResult(call.Function.Name, args, output); summary != "" {
					_ = logTaskActivity(ctx, task.WorkspaceID, chat.Bot.ID, task.ID, "tool", summary)
				}
			}

			if spentCents >= float64(capCents) {
				abortedForSpend = true
				_ = logTaskActivity(ctx, task.WorkspaceID, chat.Bot.ID, task.ID, "spend_cap", "已停止：今日费用上限已达到")
				break
			}
			if handoff != nil || accessGrants > grantsBefore || steps >= maxAgentSteps {
				break
			}
		}

		if handoff != nil || abortedForSpend || accessGrants == grantsBefore || round >= 2 || steps >= maxAgentSteps {
			break
		}
		refreshed, err := buildAgentToolbox(ctx, chat, ToolContext{
			Mode: "run", UserID: chat.OwnerID, Source: task.Source,
			ParentTaskID: task.ID, ParentDepth: task.Depth, ParentSource: task.Source,
			TaskID: task.ID, RunID: runID, TaskTitle: task.Title,
		})
		if err == nil {
			toolbox = refreshed
		}
		modelMessages = append(modelMessages, deepseek.Message{
			Role: "user", Content: "权限已授予，应用工具已刷新，请继续处理任务。",
		})
	}

	if handoff != nil {
		return handoffTask(ctx, task, chat.Bot.ID, runID, job.ID, *handoff)
	}
	if abortedForSpend {
		output := finishTaskFailureWithRun(ctx, task, chat.Bot.ID, runID, "已停止：今日费用上限已达到。", "resting")
		return output, nil
	}

	report := strings.TrimSpace(finalText)
	if report == "" {
		report = "已完成。"
	}
	finished := map[string]any{"summary": report}
	err = db.Transaction(ctx, func(txCtx context.Context) error {
		if _, err := db.Exec(txCtx,
			`update runs set status = 'completed', ended_at = now() where id = cast(? as uuid)`,
			runID,
		); err != nil {
			return err
		}
		if _, err := db.Exec(txCtx,
			`update tasks set status = 'done', result = cast(? as jsonb) where id = cast(? as uuid)`,
			db.NewJSON(finished), task.ID,
		); err != nil {
			return err
		}
		if _, err := db.Exec(txCtx,
			`update bots set status = 'resting', status_detail = '休息中', last_active_at = now()
			 where id = cast(? as uuid)`,
			chat.Bot.ID,
		); err != nil {
			return err
		}
		if err := logTaskActivity(txCtx, task.WorkspaceID, chat.Bot.ID, task.ID, "run_finished", "完成“"+task.Title+"”"); err != nil {
			return err
		}
		if err := postTaskReport(txCtx, task.WorkspaceID, chat.Bot.ID, task.ID, runID,
			fmt.Sprintf("**已完成：%s**\n\n%s", task.Title, report)); err != nil {
			return err
		}
		return relayTaskReport(txCtx, task, chat.Bot.ID, runID,
			fmt.Sprintf("**%s 已完成：%s**\n\n%s", chat.Bot.Name, task.Title, report))
	})
	if err != nil {
		return nil, err
	}
	if task.Source == "telegram" || task.Source == "slack" {
		NotifyWorkspaceAsync(ctx, task.WorkspaceID,
			fmt.Sprintf("**已完成：%s**\n\n%s", task.Title, report), task.Source)
	}
	return map[string]any{"status": "done", "steps": steps, "costCents": runCents}, nil
}

func releaseStaleRuns(ctx context.Context, taskID, currentJobID string) (string, string, error) {
	rows, err := db.Select[struct {
		ID    string  `db:"id"`
		JobID *string `db:"job_id"`
	}](ctx,
		`select id::text, job_id from runs
		 where task_id = cast(? as uuid) and status in ('queued', 'running', 'waiting')`,
		taskID,
	)
	if err != nil {
		return "", "", err
	}
	runID := ""
	alive := ""
	for _, row := range rows {
		if row.JobID != nil && *row.JobID == currentJobID {
			runID = row.ID
			alive = currentJobID
			continue
		}
		_, _ = db.Exec(ctx,
			`update runs set status = 'failed', ended_at = now(),
			 error = 'Worker 意外停止，任务可以重试。'
			 where id = cast(? as uuid)`,
			row.ID,
		)
	}
	return runID, alive, nil
}

func waitForFreeDesk(ctx context.Context, workspaceID, botID, currentJobID string) error {
	for check := 0; check < maxQueueChecks; check++ {
		count, err := db.SelectOne[int](ctx,
			`select count(*)::int from runs
			 where workspace_id = cast(? as uuid)
			   and status = 'running'
			   and (job_id is null or job_id <> ?)
			   and started_at >= now() - interval '65 minutes'`,
			workspaceID, currentJobID,
		)
		if err != nil {
			return err
		}
		if count < maxParallelPerOffice {
			return nil
		}
		if check == 0 {
			_, _ = db.Exec(ctx,
				`update bots set status_detail = ?
				 where id = cast(? as uuid) and status = 'resting'`,
				fmt.Sprintf("排队中：已有 %d 个 Bot 在工作", maxParallelPerOffice), botID,
			)
		}
		timer := time.NewTimer(queueCheckSeconds * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return nil
}

func dailySpendCap(ctx context.Context, workspaceID string) (int, error) {
	values, err := db.Select[int](ctx,
		`select daily_spend_cap_cents from workspaces where id = cast(? as uuid)`,
		workspaceID,
	)
	if err != nil {
		return 0, err
	}
	if len(values) == 0 {
		return 500, nil
	}
	return values[0], nil
}

func spentToday(ctx context.Context, workspaceID string) (float64, error) {
	now := date.Now(ctx).UTC()
	since := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return db.SelectOne[float64](ctx,
		`select coalesce(sum(cost_cents), 0)::float8 from runs
		 where workspace_id = cast(? as uuid) and created_at >= ?`,
		workspaceID, since,
	)
}

func finishTaskFailure(ctx context.Context, task botTaskRow, botID, runID, reason, botStatus string) map[string]any {
	return finishTaskFailureWithRun(ctx, task, botID, runID, reason, botStatus)
}

func finishTaskFailureWithRun(ctx context.Context, task botTaskRow, botID, runID, reason, botStatus string) map[string]any {
	reason = truncateRunes(reason, 400)
	failed := map[string]any{"error": reason}
	if runID != "" {
		_, _ = db.Exec(ctx,
			`update runs set status = 'failed', ended_at = now(), error = ? where id = cast(? as uuid)`,
			truncateRunes(reason, 2000), runID,
		)
	}
	_, _ = db.Exec(ctx,
		`update tasks set status = 'failed', result = cast(? as jsonb) where id = cast(? as uuid)`,
		db.NewJSON(failed), task.ID,
	)
	if botID != "" {
		detail := "休息中"
		if botStatus == "error" {
			detail = truncateRunes("卡在“"+task.Title+"”", 280)
		}
		_, _ = db.Exec(ctx,
			`update bots set status = cast(? as bot_status), status_detail = ?, last_active_at = now()
			 where id = cast(? as uuid)`,
			botStatus, detail, botID,
		)
	}
	_ = logTaskActivity(ctx, task.WorkspaceID, botID, task.ID, "run_failed",
		truncateRunes(fmt.Sprintf("未能完成“%s”：%s", task.Title, reason), 480))
	if botID != "" {
		id := runID
		if id == "" {
			id = randomHex(6)
		}
		_ = postTaskReport(ctx, task.WorkspaceID, botID, task.ID, id,
			fmt.Sprintf("**未能完成：%s**\n\n%s\n\n可以在任务看板中重试。", task.Title, reason))
		_ = relayTaskReport(ctx, task, botID, id,
			fmt.Sprintf("**未能完成：%s**\n\n%s\n\n可以在任务看板中重试。", task.Title, reason))
	}
	return map[string]any{"status": "failed", "error": reason}
}

func handoffTask(ctx context.Context, task botTaskRow, botID, runID, jobID string, target struct {
	ID   string
	Name string
}) (any, error) {
	exists, err := db.Select[int](ctx,
		`select 1 from bots where id = cast(? as uuid) and workspace_id = cast(? as uuid)`,
		target.ID, task.WorkspaceID,
	)
	if err != nil {
		return nil, err
	}
	if len(exists) == 0 {
		return finishTaskFailureWithRun(ctx, task, botID, runID, target.Name+" 已不存在，无法移交任务。", "error"), nil
	}
	err = db.Transaction(ctx, func(txCtx context.Context) error {
		if _, err := db.Exec(txCtx,
			`update runs set status = 'completed', ended_at = now() where id = cast(? as uuid)`,
			runID,
		); err != nil {
			return err
		}
		if _, err := db.Exec(txCtx,
			`update tasks set status = 'backlog', assignee_bot_id = cast(? as uuid) where id = cast(? as uuid)`,
			target.ID, task.ID,
		); err != nil {
			return err
		}
		if _, err := db.Exec(txCtx,
			`update bots set status = 'resting', status_detail = '休息中', last_active_at = now()
			 where id = cast(? as uuid)`,
			botID,
		); err != nil {
			return err
		}
		return logTaskActivity(txCtx, task.WorkspaceID, botID, task.ID, "handoff",
			"已将“"+task.Title+"”交给 "+target.Name)
	})
	if err != nil {
		return nil, err
	}
	if _, err := EnqueueBotRun(ctx, TaskRef{
		ID: task.ID, WorkspaceID: task.WorkspaceID, AssigneeBotID: target.ID,
	}, "to-"+target.ID+"-"+runID); err != nil {
		return nil, err
	}
	return map[string]any{"status": "handed_off", "to": target.Name}, nil
}

func logTaskActivity(ctx context.Context, workspaceID, botID, taskID, activityType, summary string) error {
	var botArg any
	if botID != "" {
		botArg = botID
	}
	_, err := db.Exec(ctx,
		`insert into activity (workspace_id, bot_id, task_id, type, summary)
		 values (cast(? as uuid), cast(? as uuid), cast(? as uuid), ?, ?)`,
		workspaceID, botArg, taskID, activityType, truncateRunes(summary, 500),
	)
	return err
}

func postTaskReport(ctx context.Context, workspaceID, botID, taskID, runID, text string) error {
	messageID := replyMessageID(taskID, runID)
	parts := []map[string]any{{"type": "text", "text": text}}
	_, err := db.Exec(ctx,
		`insert into messages (workspace_id, bot_id, role, parts, channel, ui_id)
		 values (cast(? as uuid), cast(? as uuid), 'assistant', cast(? as jsonb), 'web', ?)
		 on conflict (bot_id, ui_id) where ui_id is not null do nothing`,
		workspaceID, botID, db.NewJSON(parts), messageID,
	)
	return err
}

func relayTaskReport(ctx context.Context, task botTaskRow, workerID, runID, text string) error {
	requesters := map[string]bool{}
	current := task
	for hops := 0; hops < 5; hops++ {
		if current.CreatedByBotID != nil && *current.CreatedByBotID != workerID {
			requesters[*current.CreatedByBotID] = true
		}
		if current.ParentTaskID == nil {
			break
		}
		parents, err := db.Select[botTaskRow](ctx,
			`select id::text, workspace_id::text, title, body, status::text, depth,
			        assignee_bot_id::text, created_by_bot_id::text, parent_task_id::text, source::text
			 from tasks where id = cast(? as uuid)`,
			*current.ParentTaskID,
		)
		if err != nil || len(parents) == 0 {
			break
		}
		current = parents[0]
	}
	for botID := range requesters {
		relayID := truncateRunes(botID, 4) + truncateFromEnd(runID, 8)
		if err := postTaskReport(ctx, task.WorkspaceID, botID, task.ID, relayID, text); err != nil {
			return err
		}
	}
	return nil
}

func replyMessageID(taskID, runID string) string {
	return truncateRunes("task-"+taskID+"-"+truncateFromEnd(runID, 12), 64)
}

func truncateFromEnd(value string, size int) string {
	runes := []rune(value)
	if len(runes) <= size {
		return value
	}
	return string(runes[len(runes)-size:])
}

func estimateStepCostCents(model string, usage deepseek.Usage) float64 {
	inputPrice := 0.28
	outputPrice := 0.42
	if model == "deepseek-reasoner" {
		inputPrice = 0.55
		outputPrice = 2.19
	}
	return ((float64(usage.PromptTokens)*inputPrice + float64(usage.CompletionTokens)*outputPrice) / 1_000_000) * 100
}

func round4(value float64) float64 {
	return math.Round(value*10000) / 10000
}

func isRetryableAIError(err error) bool {
	var apiErr *deepseek.APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status == http.StatusTooManyRequests || apiErr.Status >= 500
	}
	var netErr net.Error
	return errors.As(err, &netErr) ||
		strings.Contains(err.Error(), "connection refused") ||
		strings.Contains(err.Error(), "no such host") ||
		strings.Contains(err.Error(), "timeout")
}

func describeToolResult(name string, args, output any) string {
	result, _ := output.(map[string]any)
	switch name {
	case "create_task":
		if ok, _ := result["ok"].(bool); ok {
			return fmt.Sprintf("已将“%v”交给 %v", result["title"], result["assignee"])
		}
		return fmt.Sprintf("创建任务失败：%v", result["error"])
	case "update_notes":
		return "更新了笔记"
	case "read_notes":
		return "读取了笔记"
	case "list_tasks":
		return "检查了任务看板"
	case "ask_user":
		return "向你提问"
	case "request_app_access":
		return ""
	case "propose_routine":
		if ok, _ := result["ok"].(bool); ok {
			return fmt.Sprintf("提议了例行任务“%v”，等待你确认", result["proposed"])
		}
		return fmt.Sprintf("提议例行任务失败：%v", result["error"])
	case "run_code_task":
		if ok, _ := result["ok"].(bool); ok {
			if pr := result["prNumber"]; pr != nil {
				return fmt.Sprintf("代码运行完成，Pull Request #%v", pr)
			}
			return "代码运行完成，没有文件变更"
		}
		return fmt.Sprintf("代码运行失败：%v", result["error"])
	default:
		return "使用了 " + name
	}
}

func DispatchDueRoutines(ctx context.Context, now time.Time) (int, int, error) {
	type routineRow struct {
		ID          string    `db:"id"`
		WorkspaceID string    `db:"workspace_id"`
		BotID       string    `db:"bot_id"`
		Name        string    `db:"name"`
		Prompt      string    `db:"prompt"`
		Cron        string    `db:"cron"`
		TimeZone    string    `db:"timezone"`
		NextRunAt   time.Time `db:"next_run_at"`
	}
	due, err := db.Select[routineRow](ctx,
		`select id::text, workspace_id::text, bot_id::text, name, prompt, cron, timezone, next_run_at
		 from routines
		 where enabled = true and next_run_at <= ?
		 order by next_run_at asc limit 100`,
		now,
	)
	if err != nil {
		return 0, 0, err
	}
	started := 0
	for _, routine := range due {
		next, _ := NextRoutineTime(routine.Cron, routine.TimeZone, now)
		var nextValue any
		enabled := false
		if next != nil {
			nextValue = *next
			enabled = true
		}
		claimed, err := db.Select[string](ctx,
			`update routines
			 set next_run_at = ?, enabled = ?
			 where id = cast(? as uuid) and next_run_at = ?
			 returning id::text`,
			nextValue, enabled, routine.ID, routine.NextRunAt,
		)
		if err != nil {
			return len(due), started, err
		}
		if len(claimed) == 0 {
			continue
		}
		result, err := StartRoutineRun(ctx, RoutineRef{
			ID: routine.ID, WorkspaceID: routine.WorkspaceID, BotID: routine.BotID,
			Name: routine.Name, Prompt: routine.Prompt, Cron: routine.Cron, TimeZone: routine.TimeZone,
		}, now, fmt.Sprintf("routine-%s-%d", routine.ID, routine.NextRunAt.Unix()))
		if err != nil {
			return len(due), started, err
		}
		if result.OK {
			started++
		} else {
			_, _ = db.Exec(ctx,
				`insert into activity (workspace_id, bot_id, type, summary)
				 values (cast(? as uuid), cast(? as uuid), 'routine_skipped', ?)`,
				routine.WorkspaceID, routine.BotID,
				truncateRunes(fmt.Sprintf("skipped “%s” — %s", routine.Name, result.Reason), 500),
			)
		}
	}
	return len(due), started, nil
}
