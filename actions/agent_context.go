package actions

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/support/deepseek"
)

type AgentBot struct {
	ID           string
	WorkspaceID  string
	DepartmentID string
	Role         string
	Name         string
	Instructions string
	ToolKeys     []string
	AppKeys      []string
	Model        string
}

type AgentFloor struct {
	ID          string
	Name        string
	FloorIndex  int
	Description string
	Kind        string
}

type AgentBotRef struct {
	ID           string
	Name         string
	Role         string
	DepartmentID string
	Instructions string
	AppKeys      []string
}

type OpenTask struct {
	ID            string
	Title         string
	Status        string
	AssigneeBotID *string
	UpdatedAt     time.Time
}

type AgentContext struct {
	Bot          AgentBot
	Workspace    string
	OwnerID      string
	DailyTaskCap int
	TimeZone     string
	Floors       []AgentFloor
	Bots         []AgentBotRef
	Notes        string
	OpenTasks    []OpenTask
}

type StoredMessage struct {
	ID      string
	Role    string
	Parts   []map[string]any
	Channel string
}

func LoadAgentContext(ctx context.Context, botID, ownerID string) (*AgentContext, error) {
	if _, err := uuid.Parse(botID); err != nil {
		return nil, nil
	}
	bot, err := model.Find[models.Bot](ctx, botID)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}

	workspace, err := WorkspaceByID(ctx, bot.WorkspaceID)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if ownerID != "" && workspace.OwnerID != ownerID {
		return nil, nil
	}

	floors, err := model.Query[models.Department]().
		WhereEq("workspace_id", bot.WorkspaceID).
		OrderByDesc("floor_index").
		Get(ctx)
	if err != nil {
		return nil, err
	}
	botRefs, err := model.Query[models.Bot]().
		WhereEq("workspace_id", bot.WorkspaceID).
		Get(ctx)
	if err != nil {
		return nil, err
	}
	notes, err := model.Query[models.BotNote]().WhereEq("bot_id", bot.ID).Get(ctx)
	if err != nil {
		return nil, err
	}

	openTasks, err := loadOpenTasks(ctx, bot.WorkspaceID, bot.ID, bot.Role == "head")
	if err != nil {
		return nil, err
	}

	context := &AgentContext{
		Bot: AgentBot{
			ID:           bot.ID,
			WorkspaceID:  bot.WorkspaceID,
			DepartmentID: bot.DepartmentID,
			Role:         bot.Role,
			Name:         bot.Name,
			Instructions: bot.Instructions,
			ToolKeys:     nonNil(bot.ToolKeys),
			AppKeys:      nonNil(bot.AppKeys),
			Model:        bot.Model,
		},
		Workspace:    workspace.Name,
		OwnerID:      workspace.OwnerID,
		DailyTaskCap: workspace.DailyTaskCap,
		TimeZone:     "UTC",
		Notes:        "",
		OpenTasks:    openTasks,
	}
	if len(notes) > 0 {
		context.Notes = notes[0].Content
	}
	for _, floor := range floors {
		context.Floors = append(context.Floors, AgentFloor{
			ID:          floor.ID,
			Name:        floor.Name,
			FloorIndex:  floor.FloorIndex,
			Description: floor.Description,
			Kind:        floor.Kind,
		})
	}
	for _, ref := range botRefs {
		context.Bots = append(context.Bots, AgentBotRef{
			ID:           ref.ID,
			Name:         ref.Name,
			Role:         ref.Role,
			DepartmentID: ref.DepartmentID,
			Instructions: ref.Instructions,
			AppKeys:      nonNil(ref.AppKeys),
		})
	}
	zones, err := db.Table("profiles").WhereEq("user_id", context.OwnerID).Pluck[string](ctx, "timezone")
	if err != nil {
		return nil, err
	}
	if len(zones) > 0 && zones[0] != "" {
		context.TimeZone = zones[0]
	}
	return context, nil
}

func loadOpenTasks(ctx context.Context, workspaceID, botID string, head bool) ([]OpenTask, error) {
	query := model.Query[models.Task]().
		WhereEq("workspace_id", workspaceID).
		WhereIn("status", []string{"backlog", "doing", "waiting_on_me"})
	if !head {
		query = query.WhereEq("assignee_bot_id", botID)
	}
	rows, err := query.Latest("updated_at").Limit(25).Get(ctx)
	if err != nil {
		return nil, err
	}
	tasks := make([]OpenTask, 0, len(rows))
	for _, row := range rows {
		tasks = append(tasks, OpenTask{
			ID: row.ID, Title: row.Title, Status: row.Status,
			AssigneeBotID: row.AssigneeBotID, UpdatedAt: row.UpdatedAt,
		})
	}
	return tasks, nil
}

func BuildInstructions(ctx *AgentContext, now time.Time) string {
	bot := ctx.Bot
	role := map[string]string{"head": "总控 Bot", "lead": "主管 Bot", "worker": "执行 Bot"}[bot.Role]
	if role == "" {
		role = bot.Role
	}
	floorNames := map[string]string{}
	var team strings.Builder
	for _, floor := range ctx.Floors {
		floorNames[floor.ID] = floor.Name
		fmt.Fprintf(&team, "\n- %dF %s", floor.FloorIndex, floor.Name)
		if floor.Description != "" {
			fmt.Fprintf(&team, "（%s）", floor.Description)
		}
		fmt.Fprint(&team, "：")
		members := []string{}
		for _, member := range ctx.Bots {
			if member.DepartmentID == floor.ID {
				name := map[string]string{"head": "总控 Bot", "lead": "主管 Bot", "worker": "执行 Bot"}[member.Role]
				item := member.Name + "（" + name + "）"
				if member.Instructions != "" {
					item += " — " + truncateRunes(member.Instructions, 120)
				}
				members = append(members, item)
			}
		}
		if len(members) == 0 {
			fmt.Fprint(&team, "暂无 Bot")
		} else {
			fmt.Fprint(&team, strings.Join(members, "；"))
		}
	}

	statusNames := map[string]string{
		"backlog": "待处理", "doing": "进行中", "waiting_on_me": "等待用户处理",
	}
	var tasks strings.Builder
	if len(ctx.OpenTasks) == 0 {
		tasks.WriteString("- 无")
	} else {
		for index, task := range ctx.OpenTasks {
			if index > 0 {
				tasks.WriteString("\n")
			}
			assignee := "未分配"
			for _, botRef := range ctx.Bots {
				if task.AssigneeBotID != nil && botRef.ID == *task.AssigneeBotID {
					assignee = botRef.Name
					break
				}
			}
			fmt.Fprintf(&tasks, "- [%s] %s → %s", statusNames[task.Status], task.Title, assignee)
		}
	}

	location, err := time.LoadLocation(ctx.TimeZone)
	if err != nil {
		location = time.Local
	}
	weekday := [...]string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}[now.In(location).Weekday()]
	dateText := now.In(location).Format("2006年1月2日")

	roleLine := "你负责协调楼层工作，把适合其他 Bot 的任务分派出去。"
	if bot.Role == "head" {
		roleLine = "你是总控 Bot：把用户需求整理成计划，并把任务分派给最合适的 Bot。"
	} else if bot.Role == "worker" {
		roleLine = fmt.Sprintf("你在“%s”楼层工作。", floorNames[bot.DepartmentID])
	}

	parts := []string{
		fmt.Sprintf("你是 %s，是“%s”中的 AI 同事。这是一间由用户独自管理的 AI Bot 办公室。", bot.Name, ctx.Workspace),
		"默认使用简体中文回复。只有用户明确要求其他语言时，才切换语言。",
		roleLine,
	}
	if bot.Instructions != "" {
		parts = append(parts, "用户对你的职责说明："+bot.Instructions)
	}
	parts = append(parts,
		fmt.Sprintf("今天是 %s %s（时区：%s）。", dateText, weekday, ctx.TimeZone),
		"",
		"办公室楼层（从顶层开始）：",
		strings.TrimPrefix(team.String(), "\n"),
		"",
		func() string {
			if bot.Role == "head" {
				return "整个办公室的未完成任务："
			}
			return "你的未完成任务："
		}(),
		tasks.String(),
		"",
	)
	if ctx.Notes != "" {
		parts = append(parts, "你的笔记（用于跨对话记忆）：\n"+truncateRunes(ctx.Notes, 4000))
	} else {
		parts = append(parts, "你还没有笔记。")
	}
	parts = append(parts,
		"",
		"工作规则：",
		"- 像可靠同事一样简洁、友好地交流，使用短段落或项目符号。",
		"- 简单问题直接回答。真正需要执行的工作要用 create_task 创建任务，不要在聊天里假装已经完成。",
		"- 只有 create_task 返回成功时，才能说任务已经创建或分派；任务会立即在后台运行，结果显示在任务看板和聊天中。",
		"- 任何发送、支付、发布、删除或合并操作，都必须先获得用户批准，不能绕过审批。",
		"- 只使用当前向模型提供的工具。需要未提供的应用时，调用 request_app_access，不要声称已有权限。",
		"- 笔记保持简短有用，只记录偏好、用户事实和持续上下文。",
	)
	if bot.Role == "head" {
		parts = append(parts,
			"- 你是规划者：研究、邮件、编程、查价格等需要动手的工作应交给执行 Bot。",
			"- 遇到重复任务时可用 propose_routine；用户批准后才会创建例行任务。",
		)
	}
	return strings.Join(parts, "\n")
}

func BuildRunInstructions(ctx *AgentContext, now time.Time, title, body string, depth int, createdBy string) string {
	parts := []string{
		BuildInstructions(ctx, now),
		"",
		"你现在正在后台处理这个任务，用户不会实时观看：",
		"任务：" + title,
	}
	if body != "" {
		parts = append(parts, "详情："+body)
	}
	if createdBy != "" {
		parts = append(parts, "分派人："+createdBy)
	} else {
		parts = append(parts, "分派人：用户")
	}
	parts = append(parts,
		"",
		"使用工具完成工作，最后给用户一份简短报告：做了什么、结果如何、后续需要什么。",
		"只做工具允许你做的事情。无法完成时明确说明缺少什么。",
	)
	if depth < 3 && (ctx.Bot.Role == "head" || ctx.Bot.Role == "lead") {
		parts = append(parts, "如果部分工作明显属于其他 Bot，用 create_task 分派并说明谁在做什么。")
	} else {
		parts = append(parts, "自己完成工作，不要为其他 Bot 创建任务。")
	}
	return strings.Join(parts, "\n")
}

func ConvertStoredHistory(rows []StoredMessage) []deepseek.Message {
	messages := []deepseek.Message{}
	for _, row := range rows {
		if row.Role == "user" {
			messages = append(messages, deepseek.Message{Role: "user", Content: textFromParts(row.Parts)})
			continue
		}
		if row.Role == "assistant" {
			messages = append(messages, assistantPartsToMessages(row.Parts)...)
		}
	}
	return messages
}

func assistantPartsToMessages(parts []map[string]any) []deepseek.Message {
	var messages []deepseek.Message
	var text strings.Builder
	var toolCalls []deepseek.ToolCall
	var toolResults []deepseek.Message

	flush := func() {
		if text.Len() == 0 && len(toolCalls) == 0 {
			return
		}
		message := deepseek.Message{Role: "assistant"}
		if text.Len() > 0 {
			message.Content = text.String()
		}
		if len(toolCalls) > 0 {
			message.ToolCalls = append([]deepseek.ToolCall(nil), toolCalls...)
		}
		messages = append(messages, message)
		messages = append(messages, toolResults...)
		text.Reset()
		toolCalls = nil
		toolResults = nil
	}

	for _, part := range parts {
		partType, _ := part["type"].(string)
		switch {
		case partType == "step-start":
			flush()
		case partType == "text":
			value, _ := part["text"].(string)
			text.WriteString(value)
		case strings.HasPrefix(partType, "tool-"):
			name := strings.TrimPrefix(partType, "tool-")
			if name == "dynamic-tool" {
				name, _ = part["toolName"].(string)
			}
			id, _ := part["toolCallId"].(string)
			if id == "" {
				id = fmt.Sprintf("history_call_%d", len(messages)+len(toolCalls))
			}
			input := part["input"]
			encoded, _ := json.Marshal(input)
			toolCalls = append(toolCalls, deepseek.ToolCall{
				ID:   id,
				Type: "function",
				Function: deepseek.FunctionCall{
					Name:      name,
					Arguments: string(encoded),
				},
			})
			output := part["output"]
			if state, _ := part["state"].(string); state == "output-error" {
				output = map[string]any{"error": part["errorText"]}
			}
			outputJSON, _ := json.Marshal(output)
			toolResults = append(toolResults, deepseek.Message{
				Role:       "tool",
				Name:       name,
				ToolCallID: id,
				Content:    string(outputJSON),
			})
		}
	}
	flush()
	return messages
}

func textFromParts(parts []map[string]any) string {
	var values []string
	for _, part := range parts {
		if partType, _ := part["type"].(string); partType == "text" {
			if text, _ := part["text"].(string); text != "" {
				values = append(values, text)
			}
		}
	}
	return strings.Join(values, "\n")
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func LoadChatHistory(ctx context.Context, botID, excludeUIID string) ([]StoredMessage, error) {
	var divider *time.Time
	latest, err := model.Query[models.Message]().
		WhereEq("bot_id", botID).
		WhereEq("kind", "divider").
		Latest("created_at").
		First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return nil, err
	}
	if err == nil {
		divider = &latest.CreatedAt
	}

	query := model.Query[models.Message]().
		WhereEq("bot_id", botID).
		WhereEq("kind", "message")
	if divider != nil {
		query = query.WhereGt("created_at", *divider)
	}
	rows, err := query.Latest("created_at").Limit(40).Get(ctx)
	if err != nil {
		return nil, err
	}
	history := make([]StoredMessage, 0, len(rows))
	for index := len(rows) - 1; index >= 0; index-- {
		row := rows[index]
		id := row.ID
		if row.UIID != nil && *row.UIID != "" {
			id = *row.UIID
		}
		if id == excludeUIID {
			continue
		}
		history = append(history, StoredMessage{ID: id, Role: row.Role, Parts: row.Parts.V})
	}
	return history, nil
}

func SaveUserMessage(ctx context.Context, bot AgentBot, message StoredMessage) (bool, error) {
	channel := message.Channel
	if channel == "" {
		channel = "web"
	}
	inserted, err := db.Table("messages").InsertOrIgnore(ctx, db.Values{
		"workspace_id": bot.WorkspaceID,
		"bot_id":       bot.ID,
		"role":         "user",
		"parts":        db.NewJSON(message.Parts),
		"channel":      channel,
		"ui_id":        message.ID,
	})
	if err != nil {
		return false, err
	}
	if inserted > 0 {
		botID := bot.ID
		BroadcastWorkspaceChange(ctx, bot.WorkspaceID, "messages", "created", &botID, nil)
	}
	return inserted > 0, err
}

func LoadChatBotForUser(ctx context.Context, botID, userID string) (*AgentContext, error) {
	return LoadAgentContext(ctx, botID, userID)
}
