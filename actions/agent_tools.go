package actions

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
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
	TurnID       string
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

func BuildNativeTools(ctx context.Context, chat *AgentContext, tc ToolContext) []AgentTool {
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
				note, err := model.Query[models.BotNote]().WhereEq("bot_id", bot.ID).First(ctx)
				if err != nil {
					if db.IsNotFound(err) {
						return map[string]any{"notes": ""}, nil
					}
					return nil, err
				}
				return map[string]any{"notes": note.Content}, nil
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
				now := date.Now(ctx)
				_, _, err := model.UpdateOrCreate[models.BotNote](ctx,
					db.Values{"bot_id": bot.ID},
					db.Values{"workspace_id": bot.WorkspaceID, "content": content, "updated_at": now},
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
	return appendCapabilityTools(ctx, tools, chat, tc)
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

	idempotencyKey := ""
	if callID := toolCallIDFromContext(ctx); callID != "" {
		base := tc.TaskID
		if base == "" {
			base = tc.TurnID
		}
		if base != "" {
			idempotencyKey = truncateRunes("create_task:"+base+":"+callID, 240)
		}
	}
	if idempotencyKey != "" {
		existing, err := loadIdempotentTask(ctx, chat.Bot.WorkspaceID, idempotencyKey)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			return existing, nil
		}
	}

	now := date.Now(ctx)
	startOfDay := LocalDayStart(now, chat.TimeZone)
	count, err := model.Query[models.Task]().
		WhereEq("workspace_id", chat.Bot.WorkspaceID).
		WhereGe("created_at", startOfDay).
		Count(ctx)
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
	var parentTask *string
	if tc.ParentTaskID != "" {
		parentTask = &tc.ParentTaskID
	}
	source := tc.Source
	if tc.ParentTaskID != "" {
		source = "bot"
	}
	if source == "" {
		source = "web"
	}

	taskID := uuid.NewString()
	insertValues := db.Values{
		"id": taskID, "workspace_id": chat.Bot.WorkspaceID, "title": title, "body": details,
		"status": "backlog", "assignee_bot_id": target.ID, "created_by_bot_id": chat.Bot.ID,
		"source": source, "depth": depth,
	}
	if parentTask != nil {
		insertValues["parent_task_id"] = *parentTask
	}
	if idempotencyKey != "" {
		insertValues["idempotency_key"] = idempotencyKey
	}
	inserted, err := db.Table("tasks").InsertOrIgnore(ctx, insertValues)
	if err != nil {
		return map[string]any{"ok": false, "error": "创建任务失败，请重试。"}, nil
	}
	if inserted == 0 {
		existing, loadErr := loadIdempotentTask(ctx, chat.Bot.WorkspaceID, idempotencyKey)
		if loadErr != nil {
			return nil, loadErr
		}
		if existing != nil {
			return existing, nil
		}
		return map[string]any{"ok": false, "error": "创建任务失败，请重试。"}, nil
	}
	assigneeID := target.ID
	BroadcastWorkspaceChange(ctx, chat.Bot.WorkspaceID, "tasks", "created", &assigneeID, &taskID)

	started := false
	if _, err := EnqueueBotRun(ctx, TaskRef{
		ID: taskID, WorkspaceID: chat.Bot.WorkspaceID, AssigneeBotID: target.ID,
	}); err == nil {
		started = true
	}
	return map[string]any{
		"ok": true, "taskId": taskID, "title": title, "assignee": target.Name, "started": started,
	}, nil
}

func loadIdempotentTask(ctx context.Context, workspaceID, key string) (map[string]any, error) {
	task, err := model.Query[models.Task]().
		WhereEq("workspace_id", workspaceID).
		WhereEq("idempotency_key", key).
		First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	assignee := ""
	if task.AssigneeBotID != nil {
		if bot, lookupErr := model.Find[models.Bot](ctx, *task.AssigneeBotID); lookupErr == nil {
			assignee = bot.Name
		}
	}
	return map[string]any{
		"ok": true, "taskId": task.ID, "title": task.Title,
		"assignee": assignee, "started": false, "idempotent": true,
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
	var taskID *string
	if tc.TaskID != "" {
		taskID = &tc.TaskID
	}
	var runID *string
	if tc.RunID != "" {
		runID = &tc.RunID
	}
	action, toolKey := "create_routine", "propose_routine"
	inputJSON := db.NewJSON(input)
	item := models.InboxItem{
		WorkspaceID: chat.Bot.WorkspaceID, BotID: &chat.Bot.ID, TaskID: taskID, RunID: runID,
		Kind: "approval", Action: &action, ToolKey: &toolKey,
		Title: truncateRunes("新建例行任务："+name, 200), Preview: db.NewJSON(preview), Input: &inputJSON,
	}
	if err := model.Create(ctx, &item); err != nil {
		return map[string]any{"ok": false, "error": "暂时无法把提议放进“待我处理”。"}, nil
	}
	botID := chat.Bot.ID
	BroadcastWorkspaceChange(ctx, chat.Bot.WorkspaceID, "inbox_items", "created", &botID, taskID)
	NotifyInboxItemAsync(ctx, item.ID)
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
	token := waitpointToken(ctx, tc)
	preview := map[string]any{"text": details}
	var itemID string
	created := false
	alreadyDecided := false
	err := db.Transaction(ctx, func(txCtx context.Context) error {
		candidateID := uuid.NewString()
		inserted, err := db.Table("inbox_items").InsertOrIgnore(txCtx, db.Values{
			"id": candidateID, "workspace_id": chat.Bot.WorkspaceID, "bot_id": chat.Bot.ID,
			"task_id": tc.TaskID, "run_id": tc.RunID, "kind": "question",
			"title": truncateRunes(question, 200), "preview": db.NewJSON(preview), "waitpoint_token_id": token,
		})
		if err != nil {
			return err
		}
		if inserted > 0 {
			itemID = candidateID
			created = true
		} else {
			existing, err := model.Query[models.InboxItem]().WhereEq("waitpoint_token_id", token).First(txCtx)
			if err != nil {
				return err
			}
			itemID = existing.ID
			alreadyDecided = existing.Status != "pending"
			if alreadyDecided {
				return nil
			}
		}
		if _, err := model.Query[models.Task]().WhereEq("id", tc.TaskID).Update(txCtx, db.Values{"status": "waiting_on_me"}); err != nil {
			return err
		}
		if _, err := model.Query[models.Run]().WhereEq("id", tc.RunID).Update(txCtx, db.Values{"status": "waiting"}); err != nil {
			return err
		}
		if _, err := model.Query[models.Bot]().WhereEq("id", chat.Bot.ID).Update(txCtx, db.Values{
			"status": "waiting", "status_detail": truncateRunes("有问题想问你："+question, 280), "last_active_at": date.Now(txCtx),
		}); err != nil {
			return err
		}
		if !created {
			return nil
		}
		err = model.Create(txCtx, &models.Activity{
			WorkspaceID: chat.Bot.WorkspaceID, BotID: &chat.Bot.ID, TaskID: &tc.TaskID,
			Type: "inbox_requested", Summary: truncateRunes("有问题想问你："+question, 500),
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	botID := chat.Bot.ID
	BroadcastWorkspaceChange(ctx, chat.Bot.WorkspaceID, "inbox_items", "created", &botID, &tc.TaskID)
	if created {
		NotifyInboxItemAsync(ctx, itemID)
	}
	return nil, &agentSuspendedError{ItemID: itemID, Kind: "question", AlreadyDecided: alreadyDecided}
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
