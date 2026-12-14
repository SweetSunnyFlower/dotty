package actions

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"go.laravel.com/date"
	"go.laravel.com/db"
)

type ToolContext struct {
	Mode         string
	UserID       string
	Source       string
	ParentTaskID string
	ParentDepth  int
	ParentSource string
	TaskID       string
	RunID        string
	TaskTitle    string
}

type ToolSpec struct {
	Name        string
	Description string
	Parameters  map[string]any
}

type AgentTool struct {
	Spec    ToolSpec
	Execute func(context.Context, map[string]any) (any, error)
}

func BuildNativeTools(chat *AgentContext, tc ToolContext) []AgentTool {
	bot := chat.Bot
	has := func(key string) bool {
		if bot.Role == "head" {
			return true
		}
		for _, item := range bot.ToolKeys {
			if item == key {
				return true
			}
		}
		return false
	}

	tools := []AgentTool{
		{
			Spec: ToolSpec{
				Name:        "list_tasks",
				Description: "列出未完成任务。总控 Bot 能看到整个办公室，其他 Bot 只能看到自己的工作。",
				Parameters:  objectSchema(map[string]any{}, nil),
			},
			Execute: func(ctx context.Context, _ map[string]any) (any, error) {
				tasks, err := loadOpenTasks(ctx, bot.WorkspaceID, bot.ID, bot.Role == "head")
				if err != nil {
					return nil, err
				}
				views := make([]map[string]any, 0, len(tasks))
				for _, task := range tasks {
					views = append(views, map[string]any{
						"id": task.ID, "title": task.Title, "status": task.Status,
						"assigneeBotId": task.AssigneeBotID, "updatedAt": task.UpdatedAt,
					})
				}
				return map[string]any{"tasks": views}, nil
			},
		},
		{
			Spec: ToolSpec{
				Name: "create_task",
				Description: func() string {
					if canDelegate(bot) {
						return "在任务看板创建任务，并按准确名称分派给 Bot。所有真正需要执行的工作都使用它。"
					}
					return "在任务看板为自己创建任务。所有真正需要执行的工作都使用它。"
				}(),
				Parameters: objectSchema(map[string]any{
					"title":    map[string]any{"type": "string", "minLength": 3, "maxLength": 200, "description": "简短明确的任务标题"},
					"details":  map[string]any{"type": "string", "maxLength": 4000, "description": "完成标准、限制条件和相关链接"},
					"assignee": map[string]any{"type": "string", "description": "负责 Bot 的准确名称，默认是你自己"},
				}, []string{"title"}),
			},
			Execute: func(ctx context.Context, args map[string]any) (any, error) {
				return createAgentTask(ctx, chat, tc, args)
			},
		},
	}

	if has("notes.read") {
		tools = append(tools, AgentTool{
			Spec: ToolSpec{
				Name:        "read_notes",
				Description: "读取你的笔记，用于跨对话记忆。",
				Parameters:  objectSchema(map[string]any{}, nil),
			},
			Execute: func(ctx context.Context, _ map[string]any) (any, error) {
				notes, err := db.Select[string](ctx,
					`select content from bot_notes where bot_id = cast(? as uuid)`,
					bot.ID,
				)
				if err != nil {
					return nil, err
				}
				if len(notes) == 0 {
					return map[string]any{"notes": ""}, nil
				}
				return map[string]any{"notes": notes[0]}, nil
			},
		})
	}
	if has("notes.write") {
		tools = append(tools, AgentTool{
			Spec: ToolSpec{
				Name:        "update_notes",
				Description: "用新版本替换你的笔记。保持简短，并保留之前仍有用的事实。",
				Parameters: objectSchema(map[string]any{
					"content": map[string]any{"type": "string", "maxLength": 20000},
				}, []string{"content"}),
			},
			Execute: func(ctx context.Context, args map[string]any) (any, error) {
				content := stringArg(args, "content")
				if utf8.RuneCountInString(content) > 20000 {
					return map[string]any{"ok": false, "error": "笔记不能超过 20,000 个字符。"}, nil
				}
				_, err := db.Exec(ctx,
					`insert into bot_notes (workspace_id, bot_id, content)
					 values (cast(? as uuid), cast(? as uuid), ?)
					 on conflict (bot_id) do update set content = excluded.content, updated_at = now()`,
					bot.WorkspaceID, bot.ID, content,
				)
				if err != nil {
					return map[string]any{"ok": false, "error": "保存笔记失败，请重试。"}, nil
				}
				return map[string]any{"ok": true}, nil
			},
		})
	}

	if bot.Role == "head" {
		tools = append(tools, AgentTool{
			Spec: ToolSpec{
				Name: "propose_routine",
				Description: "提议例行任务：让某个 Bot 按计划定期执行工作，每次运行都会生成任务。" +
					"提议会进入“待我处理”，用户批准后才创建，并可在批准时修改。",
				Parameters: objectSchema(map[string]any{
					"name":     map[string]any{"type": "string", "minLength": 1, "maxLength": 80, "description": "简短名称，例如“每日早报”"},
					"bot":      map[string]any{"type": "string", "minLength": 1, "description": "负责执行的 Bot 准确名称，通常是执行 Bot"},
					"cron":     map[string]any{"type": "string", "minLength": 9, "maxLength": 100, "description": "用户本地时间的 5 段 cron：分 时 日 月 星期"},
					"timezone": map[string]any{"type": "string", "maxLength": 64, "description": "IANA 时区；省略时使用用户时区"},
					"prompt":   map[string]any{"type": "string", "minLength": 3, "maxLength": 4000, "description": "Bot 每次运行要完成的工作"},
				}, []string{"name", "bot", "cron", "prompt"}),
			},
			Execute: func(ctx context.Context, args map[string]any) (any, error) {
				return proposeRoutineTool(ctx, chat, tc, args)
			},
		})
	}

	if tc.Mode == "run" {
		tools = append(tools, AgentTool{
			Spec: ToolSpec{
				Name:        "ask_user",
				Description: "向用户提问并等待答复（会显示在“待我处理”）。只有确实无法继续时才使用。",
				Parameters: objectSchema(map[string]any{
					"question": map[string]any{"type": "string", "minLength": 3, "maxLength": 200, "description": "一句简短、具体的问题"},
					"context":  map[string]any{"type": "string", "maxLength": 1000, "description": "提问原因或可选方案"},
				}, []string{"question"}),
			},
			Execute: func(ctx context.Context, args map[string]any) (any, error) {
				return askUserTool(ctx, chat, tc, stringArg(args, "question"), stringArg(args, "context"))
			},
		})
	}
	return appendCapabilityTools(tools, chat, tc)
}

func createAgentTask(ctx context.Context, chat *AgentContext, tc ToolContext, args map[string]any) (any, error) {
	title := strings.TrimSpace(stringArg(args, "title"))
	if utf8.RuneCountInString(title) < 3 || utf8.RuneCountInString(title) > 200 {
		return map[string]any{"ok": false, "error": "任务标题需要 3 到 200 个字符。"}, nil
	}
	details := strings.TrimSpace(stringArg(args, "details"))
	if utf8.RuneCountInString(details) > 4000 {
		return map[string]any{"ok": false, "error": "任务详情不能超过 4,000 个字符。"}, nil
	}
	assignee := strings.TrimSpace(stringArg(args, "assignee"))
	target := chat.Bot
	if assignee != "" {
		found := false
		for _, candidate := range chat.Bots {
			if strings.EqualFold(candidate.Name, assignee) {
				target = AgentBot{
					ID: candidate.ID, WorkspaceID: chat.Bot.WorkspaceID,
					DepartmentID: candidate.DepartmentID, Role: candidate.Role,
					Name: candidate.Name,
				}
				found = true
				break
			}
		}
		if !found {
			names := make([]string, 0, len(chat.Bots))
			for _, candidate := range chat.Bots {
				names = append(names, candidate.Name)
			}
			return map[string]any{
				"ok":    false,
				"error": fmt.Sprintf("找不到名为“%s”的 Bot。可选 Bot：%s", assignee, strings.Join(names, "、")),
			}, nil
		}
	}
	if target.ID != chat.Bot.ID && !canDelegate(chat.Bot) {
		return map[string]any{"ok": false, "error": "你只能为自己创建任务。"}, nil
	}

	now := date.Now(ctx)
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	count, err := db.SelectOne[int](ctx,
		`select count(*)::int from tasks
		 where workspace_id = cast(? as uuid) and created_at >= ?`,
		chat.Bot.WorkspaceID, startOfDay,
	)
	if err != nil {
		return nil, err
	}
	if count >= chat.DailyTaskCap {
		return map[string]any{"ok": false, "error": fmt.Sprintf("今天的任务上限（%d）已经达到。", chat.DailyTaskCap)}, nil
	}

	depth := 0
	if tc.ParentTaskID != "" {
		depth = tc.ParentDepth + 1
	}
	if depth > 3 {
		return map[string]any{"ok": false, "error": "任务最多只能向下分派 3 层，这部分请自己完成。"}, nil
	}
	var parentTask any
	if tc.ParentTaskID != "" {
		parentTask = tc.ParentTaskID
	}
	source := tc.Source
	if tc.ParentTaskID != "" {
		source = "bot"
		if tc.ParentSource == "telegram" || tc.ParentSource == "slack" {
			source = tc.ParentSource
		}
	}
	if source == "" {
		source = "web"
	}

	taskID, err := db.SelectOne[string](ctx,
		`insert into tasks (
		   workspace_id, title, body, status, assignee_bot_id, created_by_bot_id,
		   source, parent_task_id, depth
		 ) values (
		   cast(? as uuid), ?, ?, 'backlog', cast(? as uuid), cast(? as uuid),
		   cast(? as task_source), cast(? as uuid), ?
		 ) returning id::text`,
		chat.Bot.WorkspaceID, title, details, target.ID, chat.Bot.ID, source, parentTask, depth,
	)
	if err != nil {
		return map[string]any{"ok": false, "error": "创建任务失败，请重试。"}, nil
	}

	started := false
	if _, err := EnqueueBotRun(ctx, TaskRef{
		ID: taskID, WorkspaceID: chat.Bot.WorkspaceID, AssigneeBotID: target.ID,
	}, ""); err == nil {
		started = true
	}
	return map[string]any{
		"ok": true, "taskId": taskID, "title": title, "assignee": target.Name, "started": started,
	}, nil
}

func proposeRoutineTool(ctx context.Context, chat *AgentContext, tc ToolContext, args map[string]any) (any, error) {
	name := strings.TrimSpace(stringArg(args, "name"))
	botName := strings.TrimSpace(stringArg(args, "bot"))
	cronText := strings.Join(strings.Fields(strings.TrimSpace(stringArg(args, "cron"))), " ")
	timeZone := strings.TrimSpace(stringArg(args, "timezone"))
	if timeZone == "" {
		timeZone = chat.TimeZone
	}
	prompt := strings.TrimSpace(stringArg(args, "prompt"))
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return map[string]any{"ok": false, "error": "例行任务名称需要 1 到 80 个字符。"}, nil
	}
	if utf8.RuneCountInString(prompt) < 3 || utf8.RuneCountInString(prompt) > 4000 {
		return map[string]any{"ok": false, "error": "请说明 Bot 每次要做什么，最多 4,000 个字符。"}, nil
	}
	if len(strings.Fields(cronText)) != 5 {
		return map[string]any{"ok": false, "error": "请使用 5 段 cron 格式。"}, nil
	}
	var target *AgentBotRef
	for index := range chat.Bots {
		if strings.EqualFold(chat.Bots[index].Name, botName) {
			target = &chat.Bots[index]
			break
		}
	}
	if target == nil {
		names := make([]string, 0, len(chat.Bots))
		for _, candidate := range chat.Bots {
			names = append(names, candidate.Name)
		}
		return map[string]any{
			"ok": false, "error": fmt.Sprintf("找不到名为“%s”的 Bot。可选 Bot：%s", botName, strings.Join(names, "、")),
		}, nil
	}
	next, err := NextRoutineTime(cronText, timeZone, date.Now(ctx))
	if err != nil || next == nil {
		return map[string]any{"ok": false, "error": "这个计划之后不会再运行。"}, nil
	}

	input := map[string]any{
		"name": name, "bot": target.Name, "cron": cronText, "timezone": timeZone, "prompt": prompt,
	}
	schedule := routineDescription(cronText)
	preview := map[string]any{
		"text": fmt.Sprintf("%s · %s (%s)", target.Name, schedule, timeZone),
		"calls": []map[string]any{{
			"tool": "propose_routine", "app": "Dotty", "label": "添加例行任务", "args": input,
		}},
	}
	var taskID any
	if tc.TaskID != "" {
		taskID = tc.TaskID
	}
	var runID any
	if tc.RunID != "" {
		runID = tc.RunID
	}
	itemID, err := db.SelectOne[string](ctx,
		`insert into inbox_items (
		   workspace_id, bot_id, task_id, run_id, kind, action, tool_key, title, preview, input
		 ) values (
		   cast(? as uuid), cast(? as uuid), cast(? as uuid), cast(? as uuid),
		   'approval', 'create_routine', 'propose_routine', ?, cast(? as jsonb), cast(? as jsonb)
		 ) returning id::text`,
		chat.Bot.WorkspaceID, chat.Bot.ID, taskID, runID,
		truncateRunes("新建例行任务："+name, 200), db.NewJSON(preview), db.NewJSON(input),
	)
	if err != nil {
		return map[string]any{"ok": false, "error": "暂时无法把提议放进“待我处理”。"}, nil
	}
	NotifyInboxItemAsync(ctx, itemID)
	return map[string]any{
		"ok":       true,
		"proposed": name,
		"schedule": preview["text"],
		"note":     "提议已经放入“待我处理”。用户批准后才会创建例行任务；请告诉用户正在等待确认，不要说已经创建。",
	}, nil
}

func askUserTool(ctx context.Context, chat *AgentContext, tc ToolContext, question, details string) (any, error) {
	question = strings.TrimSpace(question)
	details = strings.TrimSpace(details)
	if utf8.RuneCountInString(question) < 3 || utf8.RuneCountInString(question) > 200 {
		return map[string]any{"answered": false, "note": "问题需要 3 到 200 个字符。"}, nil
	}
	if utf8.RuneCountInString(details) > 1000 {
		details = truncateRunes(details, 1000)
	}
	token := uuid.NewString()
	preview := map[string]any{"text": details}
	var itemID string
	err := db.Transaction(ctx, func(txCtx context.Context) error {
		created, err := db.SelectOne[string](txCtx,
			`insert into inbox_items (
			   workspace_id, bot_id, task_id, run_id, kind, title, preview, waitpoint_token_id
			 ) values (
			   cast(? as uuid), cast(? as uuid), cast(? as uuid), cast(? as uuid),
			   'question', ?, cast(? as jsonb), ?
			 ) returning id::text`,
			chat.Bot.WorkspaceID, chat.Bot.ID, tc.TaskID, tc.RunID,
			truncateRunes(question, 200), db.NewJSON(preview), token,
		)
		if err != nil {
			return err
		}
		itemID = created
		if _, err := db.Exec(txCtx,
			`update tasks set status = 'waiting_on_me' where id = cast(? as uuid)`,
			tc.TaskID,
		); err != nil {
			return err
		}
		if _, err := db.Exec(txCtx,
			`update runs set status = 'waiting' where id = cast(? as uuid)`,
			tc.RunID,
		); err != nil {
			return err
		}
		if _, err := db.Exec(txCtx,
			`update bots set status = 'waiting', status_detail = ?, last_active_at = now()
			 where id = cast(? as uuid)`,
			truncateRunes("有问题想问你："+question, 280), chat.Bot.ID,
		); err != nil {
			return err
		}
		_, err = db.Exec(txCtx,
			`insert into activity (workspace_id, bot_id, task_id, type, summary)
			 values (cast(? as uuid), cast(? as uuid), cast(? as uuid), 'inbox_requested', ?)`,
			chat.Bot.WorkspaceID, chat.Bot.ID, tc.TaskID,
			truncateRunes("有问题想问你："+question, 500),
		)
		return err
	})
	if err != nil {
		return nil, err
	}
	NotifyInboxItemAsync(ctx, itemID)

	status := "pending"
	var answer *string
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	deadline := time.NewTimer(72 * time.Hour)
	defer deadline.Stop()
poll:
	for {
		rows, err := db.Select[struct {
			Status string  `db:"status"`
			Answer *string `db:"answer"`
		}](ctx,
			`select status::text, answer from inbox_items where id = cast(? as uuid)`,
			itemID,
		)
		if err != nil {
			return nil, err
		}
		if len(rows) > 0 {
			status = rows[0].Status
			answer = rows[0].Answer
			if status != "pending" {
				break
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			_, _ = db.Exec(ctx,
				`update inbox_items set status = 'expired' where id = cast(? as uuid) and status = 'pending'`,
				itemID,
			)
			status = "expired"
			break poll
		case <-ticker.C:
		}
	}

	_, _ = db.Exec(ctx, `update tasks set status = 'doing' where id = cast(? as uuid)`, tc.TaskID)
	_, _ = db.Exec(ctx, `update runs set status = 'running' where id = cast(? as uuid)`, tc.RunID)
	_, _ = db.Exec(ctx,
		`update bots set status = 'working', status_detail = ?, last_active_at = now()
		 where id = cast(? as uuid)`,
		truncateRunes("正在处理“"+tc.TaskTitle+"”", 280), chat.Bot.ID,
	)
	if status == "answered" && answer != nil {
		_, _ = db.Exec(ctx,
			`insert into activity (workspace_id, bot_id, task_id, type, summary)
			 values (cast(? as uuid), cast(? as uuid), cast(? as uuid), 'inbox_answered', ?)`,
			chat.Bot.WorkspaceID, chat.Bot.ID, tc.TaskID,
			truncateRunes("已收到你对“"+question+"”的答复", 500),
		)
		return map[string]any{"answered": true, "answer": *answer}, nil
	}
	note := "用户跳过了这个问题。请自行判断，或者停止并向用户说明原因。"
	if status == "expired" {
		note = "72 小时内没有收到答复。请自行判断，或者停止并向用户说明原因。"
	}
	return map[string]any{"answered": false, "note": note}, nil
}

func canDelegate(bot AgentBot) bool {
	if bot.Role == "head" {
		return true
	}
	if bot.Role != "lead" {
		return false
	}
	for _, key := range bot.ToolKeys {
		if key == "assign_task" {
			return true
		}
	}
	return false
}

func objectSchema(properties map[string]any, required []string) map[string]any {
	schema := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func stringArg(args map[string]any, key string) string {
	value, _ := args[key].(string)
	return value
}

func routineDescription(expression string) string {
	fields := strings.Fields(expression)
	if len(fields) != 5 {
		return "cron " + expression
	}
	if fields[0] == "*" && fields[1] == "*" && fields[2] == "*" && fields[3] == "*" && fields[4] == "*" {
		return "每分钟"
	}
	if fields[0] == "0" && fields[1] == "*" && fields[2] == "*" && fields[3] == "*" && fields[4] == "*" {
		return "每小时"
	}
	if fields[2] == "*" && fields[3] == "*" {
		var minute, hour int
		if _, err := fmt.Sscanf(fields[0], "%d", &minute); err == nil {
			if _, err := fmt.Sscanf(fields[1], "%d", &hour); err == nil && minute >= 0 && minute < 60 && hour >= 0 && hour < 24 {
				clock := fmt.Sprintf("%02d:%02d", hour, minute)
				switch fields[4] {
				case "*":
					return "每天 · " + clock
				case "1-5":
					return "工作日 · " + clock
				}
			}
		}
		if strings.HasPrefix(fields[1], "*/") {
			return "每 " + strings.TrimPrefix(fields[1], "*/") + " 小时"
		}
	}
	return "cron " + expression
}

func toolOutputJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return `{"error":"工具结果无法序列化"}`
	}
	return string(encoded)
}
