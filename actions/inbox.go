package actions

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

const approvalLifetime = 72 * time.Hour

type InboxError struct {
	Status  int
	Message string
}

func (e *InboxError) Error() string {
	return e.Message
}

type ApprovalInput struct {
	Decision string              `json:"decision"`
	Edits    []map[string]string `json:"edits"`
	Note     string              `json:"note"`
}

type itemRow = models.InboxItem

func DecideApproval(ctx context.Context, itemID string, input ApprovalInput) error {
	item, err := pendingItem(ctx, itemID, "approval")
	if err != nil {
		return err
	}
	if input.Decision != "approve" && input.Decision != "reject" {
		return userError(http.StatusUnprocessableEntity, "审批决定无效。")
	}

	if input.Decision == "reject" {
		note := strings.TrimSpace(input.Note)
		if utf8.RuneCountInString(note) > 4000 {
			return userError(http.StatusUnprocessableEntity, "备注不能超过 4,000 个字符。")
		}
		if note == "" {
			return decideAndMaybeResume(ctx, item, db.Values{"status": "rejected", "answer": nil, "edited_payload": nil})
		}
		return decideAndMaybeResume(ctx, item, db.Values{"status": "rejected", "answer": note, "edited_payload": nil})
	}

	var edited map[string]any
	if len(input.Edits) > 0 && (item.Action == nil || *item.Action != "merge") {
		if len(input.Edits) > 20 {
			return userError(http.StatusUnprocessableEntity, "修改内容无效。")
		}
		original := map[string]any{}
		if item.Input != nil {
			original = item.Input.V
		}
		next, err := applyEdits(original, input.Edits)
		if err != nil {
			return userError(http.StatusUnprocessableEntity, "修改内容无效。")
		}
		if !jsonEqual(original, next) {
			edited = next
		}
	}

	if item.Action != nil && *item.Action == "create_routine" {
		proposal := map[string]any{}
		if item.Input != nil {
			proposal = item.Input.V
		}
		if edited != nil {
			proposal = edited
		}
		return approveRoutine(ctx, item, proposal, edited)
	}
	if edited == nil {
		return decideAndMaybeResume(ctx, item, db.Values{"status": "approved", "edited_payload": nil})
	}
	return decideAndMaybeResume(ctx, item, db.Values{"status": "approved", "edited_payload": db.NewJSON(edited)})
}

func AnswerQuestion(ctx context.Context, itemID, answer string) error {
	text := strings.TrimSpace(answer)
	if text == "" || utf8.RuneCountInString(text) > 4000 {
		return userError(http.StatusUnprocessableEntity, "请输入答复，最多 4,000 个字符。")
	}
	item, err := pendingItem(ctx, itemID, "question")
	if err != nil {
		return err
	}
	return decideAndMaybeResume(ctx, item, db.Values{"status": "answered", "answer": text})
}

func SkipQuestion(ctx context.Context, itemID string) error {
	item, err := pendingItem(ctx, itemID, "question")
	if err != nil {
		return err
	}
	return decideAndMaybeResume(ctx, item, db.Values{"status": "rejected", "answer": nil})
}

func DeclineAccess(ctx context.Context, itemID string) error {
	item, err := pendingItem(ctx, itemID, "access")
	if err != nil {
		return err
	}
	return decideAndMaybeResume(ctx, item, db.Values{"status": "rejected", "answer": nil})
}

func pendingItem(ctx context.Context, itemID, kind string) (itemRow, error) {
	if _, err := uuid.Parse(itemID); err != nil {
		return itemRow{}, userError(http.StatusNotFound, "事项不存在。")
	}
	item, err := model.Find[models.InboxItem](ctx, itemID)
	if err != nil {
		if db.IsNotFound(err) {
			return itemRow{}, userError(http.StatusNotFound, "事项不存在，或者你没有访问权限。")
		}
		return itemRow{}, err
	}
	if _, err := AuthorizeWorkspace(ctx, item.WorkspaceID); err != nil {
		if _, denied := errors.AsType[*auth.Denial](err); denied || db.IsNotFound(err) {
			return itemRow{}, userError(http.StatusNotFound, "事项不存在，或者你没有访问权限。")
		}
		return itemRow{}, err
	}
	if item.Kind != kind {
		return itemRow{}, userError(http.StatusConflict, "事项类型不匹配，请刷新页面。")
	}
	if item.Status != "pending" {
		return itemRow{}, userError(http.StatusConflict, "这个事项已经处理过了。")
	}
	if date.Now(ctx).Sub(item.CreatedAt) > approvalLifetime {
		return itemRow{}, userError(http.StatusGone, "这个事项已过期，Bot 已经继续执行。")
	}
	return item, nil
}

func GrantAppAccess(ctx context.Context, itemID string) error {
	item, err := pendingItem(ctx, itemID, "access")
	if err != nil {
		return err
	}
	slug := accessSlug(item)
	if slug != "github" {
		return userError(http.StatusNotImplemented, "Composio 连接器未迁移，仅支持 GitHub App。")
	}
	if item.BotID == nil {
		return userError(http.StatusNotFound, "这个 Bot 已不存在。")
	}
	connections, err := db.Table("connections").
		WhereEq("workspace_id", item.WorkspaceID).
		WhereEq("provider", "github").
		WhereEq("status", "active").
		Count(ctx)
	if err != nil {
		return err
	}
	if connections == 0 {
		return userError(http.StatusUnprocessableEntity, "请先连接 GitHub，然后再授予权限。")
	}
	bot, err := model.Find[models.Bot](ctx, *item.BotID)
	if err != nil {
		if db.IsNotFound(err) {
			return userError(http.StatusNotFound, "这个 Bot 已不存在。")
		}
		return err
	}
	if bot.WorkspaceID != item.WorkspaceID {
		return userError(http.StatusNotFound, "这个 Bot 已不存在。")
	}
	keys := append([]string{}, bot.AppKeys.V...)
	if !hasAppKey(keys, slug) {
		keys = append(keys, slug)
	}
	err = db.Transaction(ctx, func(txCtx context.Context) error {
		if err := model.Update(txCtx, &bot, db.Values{"app_keys": db.NewJSON(keys)}); err != nil {
			return err
		}
		if err := decide(txCtx, item.ID, db.Values{"status": "approved", "edited_payload": nil}); err != nil {
			return err
		}
		return resumeWaitingRun(txCtx, item)
	})
	if err == nil {
		botID := bot.ID
		BroadcastWorkspaceChange(ctx, item.WorkspaceID, "inbox_items", "updated", &botID, item.TaskID)
	}
	return err
}

func HandOffForApp(ctx context.Context, itemID, botID string) error {
	if _, err := uuid.Parse(botID); err != nil {
		return userError(http.StatusUnprocessableEntity, "请选择 Bot。")
	}
	item, err := pendingItem(ctx, itemID, "access")
	if err != nil {
		return err
	}
	slug := accessSlug(item)
	if slug != "github" {
		return userError(http.StatusNotImplemented, "Composio 连接器未迁移，仅支持 GitHub App。")
	}
	target, err := model.Find[models.Bot](ctx, botID)
	if err != nil {
		if db.IsNotFound(err) {
			return userError(http.StatusUnprocessableEntity, "请选择这个工作空间里的另一个 Bot。")
		}
		return err
	}
	if target.WorkspaceID != item.WorkspaceID || (item.BotID != nil && *item.BotID == botID) {
		return userError(http.StatusUnprocessableEntity, "请选择这个工作空间里的另一个 Bot。")
	}
	if !hasAppKey(target.AppKeys.V, slug) {
		return userError(http.StatusUnprocessableEntity, target.Name+" 也没有 GitHub 的访问权限。")
	}
	handoff := map[string]any{"handoff": map[string]any{"botId": botID, "botName": target.Name}}
	if item.WaitpointTokenID != nil && *item.WaitpointTokenID != "" {
		return decideAndMaybeResume(ctx, item, db.Values{"status": "answered", "edited_payload": db.NewJSON(handoff)})
	}

	err = db.Transaction(ctx, func(txCtx context.Context) error {
		if err := decide(txCtx, item.ID, db.Values{"status": "answered", "edited_payload": db.NewJSON(handoff)}); err != nil {
			return err
		}
		why, _ := item.Preview.V["why"].(string)
		appName, _ := item.Preview.V["appName"].(string)
		if why == "" {
			why = "使用 " + appName
		}
		var requester *string
		if item.BotID != nil {
			value := *item.BotID
			requester = &value
		}
		task := models.Task{
			WorkspaceID: item.WorkspaceID, Title: truncateRunes(strings.TrimSpace(why), 200),
			Body: "通过待我处理移交给 " + target.Name, Status: "backlog",
			AssigneeBotID: &botID, CreatedByBotID: requester, Source: "web",
		}
		if err := model.Create(txCtx, &task); err != nil {
			return err
		}
		_, err = EnqueueBotRun(txCtx, TaskRef{ID: task.ID, WorkspaceID: item.WorkspaceID, AssigneeBotID: botID})
		return err
	})
	if err == nil {
		targetID := botID
		BroadcastWorkspaceChange(ctx, item.WorkspaceID, "inbox_items", "updated", &targetID, item.TaskID)
	}
	return err
}

func accessSlug(item itemRow) string {
	if item.ToolKey != nil && *item.ToolKey != "" {
		return strings.ToLower(strings.TrimSpace(*item.ToolKey))
	}
	if slug, _ := item.Preview.V["app"].(string); slug != "" {
		return strings.ToLower(strings.TrimSpace(slug))
	}
	return ""
}

func hasAppKey(keys []string, slug string) bool {
	for _, key := range keys {
		if key == "*" || strings.EqualFold(key, slug) {
			return true
		}
	}
	return false
}

func approveRoutine(ctx context.Context, item itemRow, proposal map[string]any, edited map[string]any) error {
	name, _ := proposal["name"].(string)
	botName, _ := proposal["bot"].(string)
	cronText, _ := proposal["cron"].(string)
	timeZone, _ := proposal["timezone"].(string)
	prompt, _ := proposal["prompt"].(string)
	name = strings.TrimSpace(name)
	botName = strings.TrimSpace(botName)
	cronText = strings.Join(strings.Fields(strings.TrimSpace(cronText)), " ")
	timeZone = strings.TrimSpace(timeZone)
	prompt = strings.TrimSpace(prompt)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return userError(http.StatusUnprocessableEntity, "请填写例行任务名称，最多 80 个字符。")
	}
	if prompt == "" || utf8.RuneCountInString(prompt) < 3 || utf8.RuneCountInString(prompt) > 4000 {
		return userError(http.StatusUnprocessableEntity, "请说明 Bot 每次要做什么，最多 4,000 个字符。")
	}
	if timeZone == "" {
		timeZone = "UTC"
	}
	next, err := NextRoutineTime(cronText, timeZone, date.Now(ctx))
	if err != nil || next == nil {
		return userError(http.StatusUnprocessableEntity, "这个计划之后不会再运行。")
	}
	bot, err := model.Query[models.Bot]().
		WhereEq("workspace_id", item.WorkspaceID).
		WhereRaw("lower(name) = lower(?)", botName).
		First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return userError(http.StatusUnprocessableEntity, "找不到名为“"+botName+"”的 Bot，请修改 Bot 名称。")
		}
		return err
	}

	err = db.Transaction(ctx, func(txCtx context.Context) error {
		var editedArg any
		if edited != nil {
			editedArg = db.NewJSON(edited)
		}
		updated, err := model.Query[models.InboxItem]().
			WhereEq("id", item.ID).
			WhereEq("status", "pending").
			Update(txCtx, db.Values{
				"status": "approved", "edited_payload": editedArg,
				"decided_via": "web", "decided_at": date.Now(txCtx),
			})
		if err != nil {
			return err
		}
		if updated == 0 {
			return userError(http.StatusConflict, "这个事项已经处理过了。")
		}
		if err := model.Create(txCtx, &models.Routine{
			WorkspaceID: item.WorkspaceID, BotID: bot.ID, Name: name, Cron: cronText,
			Timezone: timeZone, Prompt: prompt, Enabled: true, NextRunAt: next,
		}); err != nil {
			return userError(http.StatusUnprocessableEntity, "创建例行任务失败，请检查名称、时间和 Bot 设置。")
		}
		return nil
	})
	if err == nil {
		botID := bot.ID
		BroadcastWorkspaceChange(ctx, item.WorkspaceID, "routines", "created", &botID, item.TaskID)
	}
	return err
}

func decide(ctx context.Context, itemID string, values db.Values) error {
	values["decided_via"] = "web"
	values["decided_at"] = date.Now(ctx)
	updated, err := model.Query[models.InboxItem]().
		WhereEq("id", itemID).
		WhereEq("status", "pending").
		Update(ctx, values)
	if err != nil {
		return err
	}
	if updated == 0 {
		return userError(http.StatusConflict, "这个事项已经处理过了。")
	}
	return nil
}

func decideAndMaybeResume(ctx context.Context, item itemRow, values db.Values) error {
	err := db.Transaction(ctx, func(txCtx context.Context) error {
		if err := decide(txCtx, item.ID, values); err != nil {
			return err
		}
		return resumeWaitingRun(txCtx, item)
	})
	if err == nil {
		BroadcastWorkspaceChange(ctx, item.WorkspaceID, "inbox_items", "updated", item.BotID, item.TaskID)
	}
	return err
}

func resumeWaitingRun(ctx context.Context, item itemRow) error {
	if item.RunID == nil || *item.RunID == "" || item.TaskID == nil || *item.TaskID == "" ||
		item.WaitpointTokenID == nil || *item.WaitpointTokenID == "" {
		return nil
	}
	task, err := model.Find[models.Task](ctx, *item.TaskID)
	if err != nil || task.AssigneeBotID == nil {
		return err
	}
	jobID, err := EnqueueBotResume(ctx, TaskRef{
		ID: *item.TaskID, WorkspaceID: task.WorkspaceID, AssigneeBotID: *task.AssigneeBotID,
	}, item.ID)
	if err != nil {
		return err
	}
	if jobID == "" {
		return errors.New("无法重新排队已决定的后台任务")
	}
	if _, err := model.Query[models.Run]().
		WhereEq("id", *item.RunID).
		WhereEq("status", "waiting").
		Update(ctx, db.Values{"status": "queued", "job_id": jobID, "error": nil, "ended_at": nil}); err != nil {
		return err
	}
	if _, err := model.Query[models.Task]().
		WhereEq("id", *item.TaskID).
		WhereEq("status", "waiting_on_me").
		Update(ctx, db.Values{"status": "doing"}); err != nil {
		return err
	}
	if err := model.Update(ctx, &models.Bot{ID: *task.AssigneeBotID},
		db.Values{"status": "working", "status_detail": "正在继续处理…", "last_active_at": date.Now(ctx)}); err != nil {
		return err
	}
	_, err = model.Query[models.InboxItem]().WhereEq("id", item.ID).Update(ctx, db.Values{"resume_job_id": jobID})
	return err
}

func ExpireStaleInbox(ctx context.Context) (int, error) {
	items, err := model.Query[models.InboxItem]().
		WhereEq("status", "pending").
		WhereLt("created_at", date.Now(ctx).Add(-approvalLifetime)).
		Oldest("created_at").
		Limit(100).
		Get(ctx)
	if err != nil {
		return 0, err
	}
	expired := 0
	for _, item := range items {
		err := db.Transaction(ctx, func(txCtx context.Context) error {
			changed, err := model.Query[models.InboxItem]().
				WhereEq("id", item.ID).
				WhereEq("status", "pending").
				Update(txCtx, db.Values{"status": "expired"})
			if err != nil || changed == 0 {
				return err
			}
			expired++
			return resumeWaitingRun(txCtx, item)
		})
		if err != nil {
			return expired, err
		}
		BroadcastWorkspaceChange(ctx, item.WorkspaceID, "inbox_items", "expired", item.BotID, item.TaskID)
	}
	return expired, nil
}

func applyEdits(input map[string]any, edits []map[string]string) (map[string]any, error) {
	encoded, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	var copy map[string]any
	if err := json.Unmarshal(encoded, &copy); err != nil {
		return nil, err
	}

	targets := make([]map[string]any, 0)
	if tools, ok := copy["tools"].([]any); ok {
		for _, raw := range tools {
			tool, _ := raw.(map[string]any)
			arguments, _ := tool["arguments"].(map[string]any)
			if arguments == nil {
				arguments = map[string]any{}
			}
			targets = append(targets, arguments)
		}
	} else {
		targets = append(targets, copy)
	}

	for index, edit := range edits {
		if index >= len(targets) {
			break
		}
		for key, value := range edit {
			existing, ok := targets[index][key].(string)
			if !ok {
				continue
			}
			if utf8.RuneCountInString(existing) > 20000 {
				continue
			}
			runes := []rune(value)
			if len(runes) > 20000 {
				value = string(runes[:20000])
			}
			targets[index][key] = value
		}
	}
	return copy, nil
}

func jsonEqual(left, right any) bool {
	a, _ := json.Marshal(left)
	b, _ := json.Marshal(right)
	return string(a) == string(b)
}

func userError(status int, message string) error {
	return &InboxError{Status: status, Message: message}
}

func Failure(err error) (int, string, bool) {
	var target *InboxError
	if errors.As(err, &target) {
		return target.Status, target.Message, true
	}
	return 0, "", false
}
