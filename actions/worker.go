package actions

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	laravelqueue "go.laravel.com/queue"

	"app/models"
	"app/services"
	"app/support/deepseek"
)

const (
	maxAgentSteps        = 15
	maxParallelPerOffice = 3
	queueCheckSeconds    = 15
	agentDeskLockTTL     = time.Hour
)

type botTaskRow = models.Task

func ProcessBotTask(ctx context.Context, taskID, resumeItemID string) (any, error) {
	jobID := string(laravelqueue.AttemptOf(ctx).ID())
	if taskID == "" {
		return map[string]any{"skipped": "missing taskId"}, nil
	}
	task, err := model.Find[models.Task](ctx, taskID)
	if err != nil {
		if db.IsNotFound(err) {
			return map[string]any{"skipped": "task not found"}, nil
		}
		return nil, err
	}
	if resumeItemID == "" {
		if task.Status != "backlog" && task.Status != "doing" && task.Status != "failed" {
			return map[string]any{"skipped": "task is " + task.Status}, nil
		}
	} else if task.Status != "waiting_on_me" && task.Status != "doing" {
		return map[string]any{"skipped": "task is " + task.Status}, nil
	}

	runID, err := activeRunIDForJob(ctx, task.ID, jobID)
	if err != nil {
		return nil, err
	}
	var resumeItem *resumeInboxItem
	if resumeItemID != "" {
		loaded, loadErr := loadResumeInboxItem(ctx, resumeItemID)
		if loadErr != nil {
			return nil, loadErr
		}
		resumeItem = &loaded
		if loaded.RunID != nil {
			runID = *loaded.RunID
		}
	}
	if runID == "" {
		active, lookupErr := activeRunForTask(ctx, task.ID)
		if lookupErr != nil {
			return nil, lookupErr
		}
		if active != nil {
			return map[string]any{"skipped": "另一个运行正在处理这个任务"}, nil
		}
	}
	if task.AssigneeBotID == nil {
		return finishTaskFailure(ctx, task, "", runID, "这个任务还没有分配 Bot。", "error"), nil
	}

	deskLock := cache.Lock("agent-desk:"+*task.AssigneeBotID, agentDeskLockTTL)
	acquired, err := deskLock.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	if !acquired {
		_, _ = model.Query[models.Bot]().
			WhereEq("id", *task.AssigneeBotID).
			WhereEq("status", "resting").
			Update(ctx, db.Values{"status_detail": "排队中：正在处理其他任务"})
		BroadcastWorkspaceChange(ctx, task.WorkspaceID, "bots", "updated", task.AssigneeBotID, &task.ID)
		return map[string]any{"status": "queued"}, laravelqueue.Release(queueCheckSeconds * time.Second)
	}
	defer func() {
		_, _ = deskLock.Release(context.WithoutCancel(ctx))
	}()

	if err := waitForFreeDesk(ctx, task.WorkspaceID, *task.AssigneeBotID); err != nil {
		return nil, err
	}
	chat, err := LoadAgentContext(ctx, *task.AssigneeBotID, "")
	if err != nil {
		return nil, err
	}
	if chat == nil || chat.Bot.WorkspaceID != task.WorkspaceID {
		return finishTaskFailure(ctx, task, "", runID, "负责这个任务的 Bot 已不存在。", "error"), nil
	}

	usage, err := DailyUsageForWorkspace(ctx, task.WorkspaceID, date.Now(ctx))
	if err != nil {
		return nil, err
	}
	capCents := usage.SpendCapCents
	spentCents := usage.SpentCents
	if resumeItemID == "" && spentCents >= float64(capCents) {
		reason := fmt.Sprintf("今日费用上限（$%.2f）已达到，请在设置中提高上限或明天再试。", float64(capCents)/100)
		return finishTaskFailure(ctx, task, chat.Bot.ID, runID, reason, "resting"), nil
	}

	if runID == "" {
		startedAt := date.Now(ctx)
		run := models.Run{
			WorkspaceID: task.WorkspaceID, TaskID: &task.ID, BotID: &chat.Bot.ID,
			JobID: &jobID, Status: "running", StartedAt: &startedAt,
		}
		err = model.Create(ctx, &run)
		runID = run.ID
		if err != nil {
			if db.IsUniqueViolation(err) {
				return map[string]any{"skipped": "already running"}, nil
			}
			return nil, err
		}
	}

	if _, err := model.Query[models.Run]().WhereEq("id", runID).Update(ctx, db.Values{
		"status": "running", "job_id": jobID, "error": nil, "ended_at": nil,
	}); err != nil {
		return nil, err
	}
	if _, err := model.Query[models.Task]().WhereEq("id", task.ID).Update(ctx, db.Values{"status": "doing"}); err != nil {
		return nil, err
	}
	if _, err := model.Query[models.Bot]().WhereEq("id", chat.Bot.ID).Update(ctx, db.Values{
		"status": "working", "status_detail": truncateRunes("正在处理“"+task.Title+"”", 280), "last_active_at": date.Now(ctx),
	}); err != nil {
		return nil, err
	}
	BroadcastWorkspaceChange(ctx, task.WorkspaceID, "tasks", "updated", &chat.Bot.ID, &task.ID)

	toolCtx := ToolContext{
		Mode:         "run",
		UserID:       chat.OwnerID,
		Source:       task.Source,
		ParentTaskID: task.ID,
		ParentDepth:  task.Depth,
		ParentSource: task.Source,
		TaskID:       task.ID,
		RunID:        runID,
		TaskTitle:    task.Title,
	}
	var toolbox *agentToolbox
	var state agentRunState
	if resumeItemID != "" {
		loaded, err := loadAgentRunState(ctx, runID)
		if err != nil {
			return nil, err
		}
		state = *loaded
		item := *resumeItem
		if item.Status == "pending" {
			return nil, errors.New("后台任务仍在等待用户处理")
		}
		if state.PendingItemID != "" && state.PendingItemID != item.ID {
			return nil, errors.New("后台任务的续跑事项不匹配")
		}
		refreshed, err := LoadAgentContext(ctx, *task.AssigneeBotID, "")
		if err != nil {
			return nil, err
		}
		if refreshed == nil || refreshed.Bot.WorkspaceID != task.WorkspaceID {
			return finishTaskFailure(ctx, task, "", runID, "负责这个任务的 Bot 已不存在。", "error"), nil
		}
		chat = refreshed
		toolbox, err = buildAgentToolbox(ctx, chat, toolCtx)
		if err != nil {
			return nil, err
		}
		suspended, err := resumePendingAgentCall(ctx, toolbox, &state, chat, task, item)
		if err != nil {
			return nil, err
		}
		if suspended != nil {
			output, _, err := persistAgentSuspension(ctx, runID, &state, suspended)
			if err == nil {
				BroadcastWorkspaceChange(ctx, task.WorkspaceID, "inbox_items", "created", &chat.Bot.ID, &task.ID)
			}
			return output, err
		}
		_ = logTaskActivity(ctx, task.WorkspaceID, chat.Bot.ID, task.ID, "run_resumed", "继续处理“"+task.Title+"”")
	} else {
		createdBy := ""
		if task.CreatedByBotID != nil {
			if creator, lookupErr := model.Find[models.Bot](ctx, *task.CreatedByBotID); lookupErr == nil {
				createdBy = creator.Name
			}
		} else if task.Source == "routine" {
			createdBy = "你的例行任务（按计划自动运行）"
		}
		state = agentRunState{
			Messages: []deepseek.Message{
				{Role: "system", Content: BuildRunInstructions(chat, date.Now(ctx), task.Title, task.Body, task.Depth, createdBy)},
				{Role: "user", Content: "开始处理：" + task.Title},
			},
		}
		toolbox, err = buildAgentToolbox(ctx, chat, toolCtx)
		if err != nil {
			return nil, err
		}
		_ = logTaskActivity(ctx, task.WorkspaceID, chat.Bot.ID, task.ID, "run_started", "开始处理“"+task.Title+"”")
	}
	if state.Handoff != nil {
		return handoffTask(ctx, task, chat.Bot.ID, runID, jobID, *state.Handoff)
	}

	client := services.From(ctx).DeepSeek
	for state.Round < 3 {
		grantsBefore := state.AccessGrants
		for state.Steps < maxAgentSteps {
			usage, err := DailyUsageForWorkspace(ctx, task.WorkspaceID, date.Now(ctx))
			if err != nil {
				return nil, err
			}
			capCents = usage.SpendCapCents
			spentCents = usage.SpentCents
			if spentCents >= float64(capCents) {
				state.AbortedForSpend = true
				_ = logTaskActivity(ctx, task.WorkspaceID, chat.Bot.ID, task.ID, "spend_cap", "已停止：今日费用上限已达到")
				break
			}

			result, streamErr := client.StreamStep(
				ctx, chat.Bot.Model, state.Messages, toolbox.deepSeekTools(), nil, nil,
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

			state.Steps++
			state.InputTokens += result.Usage.PromptTokens
			state.OutputTokens += result.Usage.CompletionTokens
			stepCents := estimateStepCostCents(chat.Bot.Model, result.Usage)
			state.RunCents = round4(state.RunCents + stepCents)
			spentCents = round4(spentCents + stepCents)
			if err := recordAIUsage(ctx, task.WorkspaceID, usageKindRun, runID,
				fmt.Sprintf("run:%s:%d", runID, state.Steps), chat.Bot.Model, result.Usage, stepCents); err != nil {
				return nil, err
			}
			if _, err := model.Query[models.Run]().WhereEq("id", runID).Update(ctx, db.Values{
				"steps": state.Steps, "input_tokens": state.InputTokens, "output_tokens": state.OutputTokens,
				"cost_cents": state.RunCents, "status": "running", "job_id": jobID,
			}); err != nil {
				return nil, err
			}

			assistantMessage := deepseek.Message{Role: "assistant"}
			if result.Content != "" {
				assistantMessage.Content = result.Content
			}
			if len(result.ToolCalls) > 0 {
				assistantMessage.ToolCalls = result.ToolCalls
			}
			state.Messages = append(state.Messages, assistantMessage)
			state.FinalText = result.Content
			if len(result.ToolCalls) == 0 {
				break
			}

			suspended, err := runAgentToolCalls(ctx, toolbox, &state, chat, task, result.ToolCalls)
			if err != nil {
				if ctx.Err() != nil {
					return map[string]any{"status": "stopped"}, ctx.Err()
				}
				return nil, err
			}
			if suspended != nil {
				output, _, err := persistAgentSuspension(ctx, runID, &state, suspended)
				if err == nil {
					BroadcastWorkspaceChange(ctx, task.WorkspaceID, "inbox_items", "created", &chat.Bot.ID, &task.ID)
				}
				return output, err
			}

			if spentCents >= float64(capCents) {
				state.AbortedForSpend = true
				_ = logTaskActivity(ctx, task.WorkspaceID, chat.Bot.ID, task.ID, "spend_cap", "已停止：今日费用上限已达到")
				break
			}
			if state.Handoff != nil || state.AccessGrants > grantsBefore || state.Steps >= maxAgentSteps {
				break
			}
		}

		if state.Handoff != nil || state.AbortedForSpend || state.AccessGrants == grantsBefore || state.Round >= 2 || state.Steps >= maxAgentSteps {
			break
		}
		state.Round++
		refreshed, err := buildAgentToolbox(ctx, chat, toolCtx)
		if err == nil {
			toolbox = refreshed
		}
		state.Messages = append(state.Messages, deepseek.Message{
			Role: "user", Content: "权限已授予，应用工具已刷新，请继续处理任务。",
		})
	}

	if state.Handoff != nil {
		return handoffTask(ctx, task, chat.Bot.ID, runID, jobID, *state.Handoff)
	}
	if state.AbortedForSpend {
		output := finishTaskFailureWithRun(ctx, task, chat.Bot.ID, runID, "已停止：今日费用上限已达到。", "resting")
		return output, nil
	}

	report := strings.TrimSpace(state.FinalText)
	if report == "" {
		report = "已完成。"
	}
	finished := map[string]any{"summary": report}
	err = db.Transaction(ctx, func(txCtx context.Context) error {
		if _, err := model.Query[models.Run]().WhereEq("id", runID).Update(txCtx, db.Values{
			"status": "completed", "ended_at": date.Now(txCtx), "agent_state": nil,
		}); err != nil {
			return err
		}
		if _, err := model.Query[models.Task]().WhereEq("id", task.ID).Update(txCtx, db.Values{
			"status": "done", "result": db.NewJSON(finished),
		}); err != nil {
			return err
		}
		if _, err := model.Query[models.Bot]().WhereEq("id", chat.Bot.ID).Update(txCtx, db.Values{
			"status": "resting", "status_detail": "休息中", "last_active_at": date.Now(txCtx),
		}); err != nil {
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
	NotifyTaskCompletedAsync(ctx, task.WorkspaceID, task.ID, chat.Bot.Name, task.Title, report)
	return map[string]any{"status": "done", "steps": state.Steps, "costCents": state.RunCents}, nil
}

func activeRunIDForJob(ctx context.Context, taskID, currentJobID string) (string, error) {
	if currentJobID == "" {
		return "", nil
	}
	rows, err := model.Query[models.Run]().
		WhereEq("task_id", taskID).
		WhereIn("status", []string{"queued", "running", "waiting"}).
		Get(ctx)
	if err != nil {
		return "", err
	}
	for _, row := range rows {
		if row.JobID != nil && *row.JobID == currentJobID {
			return row.ID, nil
		}
	}
	return "", nil
}

func waitForFreeDesk(ctx context.Context, workspaceID, botID string) error {
	count, err := model.Query[models.Run]().
		WhereEq("workspace_id", workspaceID).
		WhereEq("status", "running").
		WhereGe("started_at", date.Now(ctx).Add(-65*time.Minute)).
		Count(ctx)
	if err != nil {
		return err
	}
	if count < maxParallelPerOffice {
		return nil
	}
	_, _ = model.Query[models.Bot]().
		WhereEq("id", botID).
		WhereEq("status", "resting").
		Update(ctx, db.Values{"status_detail": fmt.Sprintf("排队中：已有 %d 个 Bot 在工作", maxParallelPerOffice)})
	BroadcastWorkspaceChange(ctx, workspaceID, "bots", "updated", &botID, nil)
	return laravelqueue.Release(queueCheckSeconds * time.Second)
}

func finishTaskFailure(ctx context.Context, task botTaskRow, botID, runID, reason, botStatus string) map[string]any {
	return finishTaskFailureWithRun(ctx, task, botID, runID, reason, botStatus)
}

func finishTaskFailureWithRun(ctx context.Context, task botTaskRow, botID, runID, reason, botStatus string) map[string]any {
	reason = truncateRunes(reason, 400)
	failed := map[string]any{"error": reason}
	if runID != "" {
		_, _ = model.Query[models.Run]().WhereEq("id", runID).Update(ctx, db.Values{
			"status": "failed", "ended_at": date.Now(ctx), "error": truncateRunes(reason, 2000), "agent_state": nil,
		})
	}
	_, _ = model.Query[models.Task]().WhereEq("id", task.ID).Update(ctx, db.Values{
		"status": "failed", "result": db.NewJSON(failed),
	})
	if botID != "" {
		detail := "休息中"
		if botStatus == "error" {
			detail = truncateRunes("卡在“"+task.Title+"”", 280)
		}
		_, _ = model.Query[models.Bot]().WhereEq("id", botID).Update(ctx, db.Values{
			"status": botStatus, "status_detail": detail, "last_active_at": date.Now(ctx),
		})
		BroadcastWorkspaceChange(ctx, task.WorkspaceID, "tasks", "failed", &botID, &task.ID)
	} else {
		BroadcastWorkspaceChange(ctx, task.WorkspaceID, "tasks", "failed", nil, &task.ID)
	}
	_ = logTaskActivity(ctx, task.WorkspaceID, botID, task.ID, "run_failed",
		truncateRunes(fmt.Sprintf("未能完成“%s”：%s", task.Title, reason), 480))
	if botID != "" {
		id := runID
		if id == "" {
			id = randomHex(ctx, 6)
		}
		_ = postTaskReport(ctx, task.WorkspaceID, botID, task.ID, id,
			fmt.Sprintf("**未能完成：%s**\n\n%s\n\n可以在任务看板中重试。", task.Title, reason))
		_ = relayTaskReport(ctx, task, botID, id,
			fmt.Sprintf("**未能完成：%s**\n\n%s\n\n可以在任务看板中重试。", task.Title, reason))
	}
	return map[string]any{"status": "failed", "error": reason}
}

func handoffTask(ctx context.Context, task botTaskRow, botID, runID, jobID string, target agentHandoff) (any, error) {
	targetBot, err := model.Find[models.Bot](ctx, target.ID)
	if err != nil {
		if db.IsNotFound(err) {
			return finishTaskFailureWithRun(ctx, task, botID, runID, target.Name+" 已不存在，无法移交任务。", "error"), nil
		}
		return nil, err
	}
	if targetBot.WorkspaceID != task.WorkspaceID {
		return finishTaskFailureWithRun(ctx, task, botID, runID, target.Name+" 已不存在，无法移交任务。", "error"), nil
	}
	err = db.Transaction(ctx, func(txCtx context.Context) error {
		if _, err := model.Query[models.Run]().WhereEq("id", runID).Update(txCtx, db.Values{
			"status": "completed", "ended_at": date.Now(txCtx), "agent_state": nil,
		}); err != nil {
			return err
		}
		if _, err := model.Query[models.Task]().WhereEq("id", task.ID).Update(txCtx, db.Values{
			"status": "backlog", "assignee_bot_id": target.ID,
		}); err != nil {
			return err
		}
		if _, err := model.Query[models.Bot]().WhereEq("id", botID).Update(txCtx, db.Values{
			"status": "resting", "status_detail": "休息中", "last_active_at": date.Now(txCtx),
		}); err != nil {
			return err
		}
		return logTaskActivity(txCtx, task.WorkspaceID, botID, task.ID, "handoff",
			"已将“"+task.Title+"”交给 "+target.Name)
	})
	if err != nil {
		return nil, err
	}
	BroadcastWorkspaceChange(ctx, task.WorkspaceID, "tasks", "handed_off", &target.ID, &task.ID)
	if _, err := EnqueueBotRun(ctx, TaskRef{
		ID: task.ID, WorkspaceID: task.WorkspaceID, AssigneeBotID: target.ID,
	}); err != nil {
		return nil, err
	}
	return map[string]any{"status": "handed_off", "to": target.Name}, nil
}

func logTaskActivity(ctx context.Context, workspaceID, botID, taskID, activityType, summary string) error {
	var botArg *string
	if botID != "" {
		botArg = &botID
	}
	var taskArg *string
	if taskID != "" {
		taskArg = &taskID
	}
	err := model.Create(ctx, &models.Activity{
		WorkspaceID: workspaceID, BotID: botArg, TaskID: taskArg,
		Type: activityType, Summary: truncateRunes(summary, 500),
	})
	if err == nil {
		BroadcastWorkspaceChange(ctx, workspaceID, "activities", "created", botArg, taskArg)
	}
	return err
}

func postTaskReport(ctx context.Context, workspaceID, botID, taskID, runID, text string) error {
	messageID := replyMessageID(taskID, runID)
	parts := []map[string]any{{"type": "text", "text": text}}
	inserted, err := db.Table("messages").InsertOrIgnore(ctx, db.Values{
		"workspace_id": workspaceID, "bot_id": botID, "role": "assistant",
		"parts": db.NewJSON(parts), "channel": "web", "ui_id": messageID,
	})
	if err == nil && inserted > 0 {
		id := botID
		taskIDValue := taskID
		BroadcastWorkspaceChange(ctx, workspaceID, "messages", "created", &id, &taskIDValue)
	}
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
		parent, err := model.Find[models.Task](ctx, *current.ParentTaskID)
		if err != nil {
			break
		}
		current = parent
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
		return "发起了应用权限申请"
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
	case "run_sandbox_task":
		if ok, _ := result["ok"].(bool); ok {
			if count, _ := result["fileCount"].(int); count > 0 {
				return fmt.Sprintf("沙箱执行完成，生成或修改了 %d 个文件", count)
			}
			return "沙箱执行完成"
		}
		return fmt.Sprintf("沙箱执行失败：%v", result["error"])
	default:
		return "使用了 " + name
	}
}

func DispatchDueRoutines(ctx context.Context, now time.Time) (int, int, error) {
	due, err := model.Query[models.Routine]().
		WhereEq("enabled", true).
		WhereNotNull("next_run_at").
		WhereLe("next_run_at", now).
		Oldest("next_run_at").
		Limit(100).
		Get(ctx)
	if err != nil {
		return 0, 0, err
	}
	started := 0
	for _, routine := range due {
		next, _ := NextRoutineTime(routine.Cron, routine.Timezone, now)
		var nextValue any
		enabled := false
		if next != nil {
			nextValue = *next
			enabled = true
		}
		claimed, err := model.Query[models.Routine]().
			WhereEq("id", routine.ID).
			WhereEq("next_run_at", *routine.NextRunAt).
			Update(ctx, db.Values{"next_run_at": nextValue, "enabled": enabled})
		if err != nil {
			return len(due), started, err
		}
		if claimed == 0 {
			continue
		}
		botID := routine.BotID
		BroadcastWorkspaceChange(ctx, routine.WorkspaceID, "routines", "updated", &botID, nil)
		result, err := StartRoutineRun(ctx, RoutineRef{
			ID: routine.ID, WorkspaceID: routine.WorkspaceID, BotID: routine.BotID,
			Name: routine.Name, Prompt: routine.Prompt, Cron: routine.Cron, TimeZone: routine.Timezone,
		}, now)
		if err != nil {
			return len(due), started, err
		}
		if result.OK {
			started++
		} else {
			_ = model.Create(ctx, &models.Activity{
				WorkspaceID: routine.WorkspaceID, BotID: &routine.BotID, Type: "routine_skipped",
				Summary: truncateRunes(fmt.Sprintf("skipped “%s” — %s", routine.Name, result.Reason), 500),
			})
			BroadcastWorkspaceChange(ctx, routine.WorkspaceID, "activities", "created", &botID, nil)
		}
	}
	return len(due), started, nil
}
