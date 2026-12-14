package actions

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/support/backendauth"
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

type itemRow struct {
	ID               string                   `db:"id"`
	WorkspaceID      string                   `db:"workspace_id"`
	BotID            *string                  `db:"bot_id"`
	Kind             string                   `db:"kind"`
	Action           *string                  `db:"action"`
	Status           string                   `db:"status"`
	Title            string                   `db:"title"`
	ToolKey          *string                  `db:"tool_key"`
	Preview          db.JSON[map[string]any]  `db:"preview"`
	Input            *db.JSON[map[string]any] `db:"input"`
	CreatedAt        time.Time                `db:"created_at"`
	WaitpointTokenID *string                  `db:"waitpoint_token_id"`
}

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
			return decide(ctx, item.ID, `status = 'rejected', answer = null, edited_payload = null`)
		}
		return decide(ctx, item.ID, `status = 'rejected', answer = ?, edited_payload = null`, note)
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
		return decide(ctx, item.ID, `status = 'approved', edited_payload = null`)
	}
	return decide(ctx, item.ID, `status = 'approved', edited_payload = cast(? as jsonb)`, db.NewJSON(edited))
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
	return decide(ctx, item.ID, `status = 'answered', answer = ?`, text)
}

func SkipQuestion(ctx context.Context, itemID string) error {
	item, err := pendingItem(ctx, itemID, "question")
	if err != nil {
		return err
	}
	return decide(ctx, item.ID, `status = 'rejected', answer = null`)
}

func DeclineAccess(ctx context.Context, itemID string) error {
	item, err := pendingItem(ctx, itemID, "access")
	if err != nil {
		return err
	}
	return decide(ctx, item.ID, `status = 'rejected', answer = null`)
}

func pendingItem(ctx context.Context, itemID, kind string) (itemRow, error) {
	if _, err := uuid.Parse(itemID); err != nil {
		return itemRow{}, userError(http.StatusNotFound, "事项不存在。")
	}
	items, err := db.Select[itemRow](ctx,
		`select i.id::text, i.workspace_id::text, i.bot_id::text,
		        i.kind::text, i.action::text, i.status::text, i.title, i.tool_key,
		        i.preview, i.input, i.created_at, i.waitpoint_token_id
		 from inbox_items i
		 join workspaces w on w.id = i.workspace_id
		 where i.id = cast(? as uuid) and w.owner_id = cast(? as uuid)`,
		itemID, backendauth.UserID(ctx),
	)
	if err != nil {
		return itemRow{}, err
	}
	if len(items) == 0 {
		return itemRow{}, userError(http.StatusNotFound, "事项不存在，或者你没有访问权限。")
	}
	item := items[0]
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
	connections, err := db.Select[int](ctx,
		`select 1 from connections
		 where workspace_id = cast(? as uuid) and provider = 'github' and status = 'active'`,
		item.WorkspaceID,
	)
	if err != nil {
		return err
	}
	if len(connections) == 0 {
		return userError(http.StatusUnprocessableEntity, "请先连接 GitHub，然后再授予权限。")
	}
	appKeys, err := db.Select[[]string](ctx,
		`select app_keys from bots where id = cast(? as uuid) and workspace_id = cast(? as uuid)`,
		*item.BotID, item.WorkspaceID,
	)
	if err != nil {
		return err
	}
	if len(appKeys) == 0 {
		return userError(http.StatusNotFound, "这个 Bot 已不存在。")
	}
	keys := appKeys[0]
	if !hasAppKey(keys, slug) {
		keys = append(keys, slug)
	}
	return db.Transaction(ctx, func(txCtx context.Context) error {
		if _, err := db.Exec(txCtx,
			`update bots set app_keys = ? where id = cast(? as uuid) and workspace_id = cast(? as uuid)`,
			keys, *item.BotID, item.WorkspaceID,
		); err != nil {
			return err
		}
		return decide(txCtx, item.ID, `status = 'approved', edited_payload = null`)
	})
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
	target, err := db.Select[struct {
		Name    string   `db:"name"`
		AppKeys []string `db:"app_keys"`
	}](ctx,
		`select name, app_keys from bots
		 where id = cast(? as uuid) and workspace_id = cast(? as uuid)`,
		botID, item.WorkspaceID,
	)
	if err != nil {
		return err
	}
	if len(target) == 0 || (item.BotID != nil && *item.BotID == botID) {
		return userError(http.StatusUnprocessableEntity, "请选择这个工作空间里的另一个 Bot。")
	}
	if !hasAppKey(target[0].AppKeys, slug) {
		return userError(http.StatusUnprocessableEntity, target[0].Name+" 也没有 GitHub 的访问权限。")
	}
	handoff := map[string]any{"handoff": map[string]any{"botId": botID, "botName": target[0].Name}}
	if item.WaitpointTokenID != nil && *item.WaitpointTokenID != "" {
		return decide(ctx, item.ID, `status = 'answered', edited_payload = cast(? as jsonb)`, db.NewJSON(handoff))
	}

	return db.Transaction(ctx, func(txCtx context.Context) error {
		if err := decide(txCtx, item.ID, `status = 'answered', edited_payload = cast(? as jsonb)`, db.NewJSON(handoff)); err != nil {
			return err
		}
		why, _ := item.Preview.V["why"].(string)
		appName, _ := item.Preview.V["appName"].(string)
		if why == "" {
			why = "使用 " + appName
		}
		var requester any
		if item.BotID != nil {
			requester = *item.BotID
		}
		taskID, err := db.SelectOne[string](txCtx,
			`insert into tasks (
			   workspace_id, title, body, status, assignee_bot_id, created_by_bot_id, source
			 ) values (
			   cast(? as uuid), ?, ?, 'backlog', cast(? as uuid), cast(? as uuid), 'web'
			 ) returning id::text`,
			item.WorkspaceID, truncateRunes(strings.TrimSpace(why), 200),
			"通过待我处理移交给 "+target[0].Name, botID, requester,
		)
		if err != nil {
			return err
		}
		_, err = EnqueueBotRun(txCtx, TaskRef{ID: taskID, WorkspaceID: item.WorkspaceID, AssigneeBotID: botID}, "")
		return err
	})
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
	bots, err := db.Select[string](ctx,
		`select id::text from bots
		 where workspace_id = cast(? as uuid) and lower(name) = lower(?)
		 limit 1`,
		item.WorkspaceID, botName,
	)
	if err != nil {
		return err
	}
	if len(bots) == 0 {
		return userError(http.StatusUnprocessableEntity, "找不到名为“"+botName+"”的 Bot，请修改 Bot 名称。")
	}

	return db.Transaction(ctx, func(txCtx context.Context) error {
		var editedArg any
		if edited != nil {
			editedArg = db.NewJSON(edited)
		}
		result, err := db.Exec(txCtx,
			`update inbox_items i
			 set status = 'approved', edited_payload = cast(? as jsonb),
			     decided_via = 'web', decided_at = ?
			 where i.id = cast(? as uuid)
			   and i.status = 'pending'
			   and exists (
			     select 1 from workspaces w
			     where w.id = i.workspace_id and w.owner_id = cast(? as uuid)
			   )`,
			editedArg, date.Now(txCtx), item.ID, backendauth.UserID(txCtx),
		)
		if err != nil {
			return err
		}
		updated, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if updated == 0 {
			return userError(http.StatusConflict, "这个事项已经处理过了。")
		}
		_, err = db.Exec(txCtx,
			`insert into routines (
			   workspace_id, bot_id, name, cron, timezone, prompt, enabled, next_run_at
			 ) values (
			   cast(? as uuid), cast(? as uuid), ?, ?, ?, ?, true, ?
			 )`,
			item.WorkspaceID, bots[0], name, cronText, timeZone, prompt, *next,
		)
		if err != nil {
			return userError(http.StatusUnprocessableEntity, "创建例行任务失败，请检查名称、时间和 Bot 设置。")
		}
		return nil
	})
}

func decide(ctx context.Context, itemID, assignments string, args ...any) error {
	queryArgs := append(args, date.Now(ctx), itemID, backendauth.UserID(ctx))
	result, err := db.Exec(ctx,
		`update inbox_items i
		 set `+assignments+`, decided_via = 'web', decided_at = ?
		 where i.id = cast(? as uuid)
		   and i.status = 'pending'
		   and exists (
		     select 1 from workspaces w
		     where w.id = i.workspace_id and w.owner_id = cast(? as uuid)
		   )`,
		queryArgs...,
	)
	if err != nil {
		return err
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if updated == 0 {
		return userError(http.StatusConflict, "这个事项已经处理过了。")
	}
	return nil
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
