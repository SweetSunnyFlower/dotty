package actions

import (
	"context"
	"errors"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/support/deepseek"
)

type agentHandoff struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type agentRunState struct {
	Messages        []deepseek.Message  `json:"messages"`
	Steps           int                 `json:"steps"`
	InputTokens     int                 `json:"inputTokens"`
	OutputTokens    int                 `json:"outputTokens"`
	RunCents        float64             `json:"runCents"`
	Round           int                 `json:"round"`
	AccessGrants    int                 `json:"accessGrants"`
	FinalText       string              `json:"finalText,omitempty"`
	PendingCall     *deepseek.ToolCall  `json:"pendingCall,omitempty"`
	RemainingCalls  []deepseek.ToolCall `json:"remainingCalls,omitempty"`
	PendingItemID   string              `json:"pendingItemId,omitempty"`
	Handoff         *agentHandoff       `json:"handoff,omitempty"`
	AbortedForSpend bool                `json:"abortedForSpend,omitempty"`
}

type resumeInboxItem struct {
	ID            string                   `db:"id"`
	TaskID        *string                  `db:"task_id"`
	RunID         *string                  `db:"run_id"`
	Kind          string                   `db:"kind"`
	Action        *string                  `db:"action"`
	Status        string                   `db:"status"`
	Title         string                   `db:"title"`
	Preview       db.JSON[map[string]any]  `db:"preview"`
	Input         *db.JSON[map[string]any] `db:"input"`
	EditedPayload *db.JSON[map[string]any] `db:"edited_payload"`
	Answer        *string                  `db:"answer"`
}

func loadAgentRunState(ctx context.Context, runID string) (*agentRunState, error) {
	row, err := db.Table("runs").
		Select("agent_state").
		WhereEq("id", runID).
		First[struct {
		State *db.JSON[agentRunState] `db:"agent_state"`
	}](ctx)
	if err != nil {
		return nil, err
	}
	if row.State == nil {
		return nil, errors.New("后台任务的续跑状态不存在")
	}
	return &row.State.V, nil
}

func saveAgentRunState(ctx context.Context, runID string, state *agentRunState) error {
	_, err := model.Query[models.Run]().WhereEq("id", runID).Update(ctx, db.Values{"agent_state": db.NewJSON(state)})
	return err
}

func loadResumeInboxItem(ctx context.Context, itemID string) (resumeInboxItem, error) {
	item, err := model.Find[models.InboxItem](ctx, itemID)
	if err != nil {
		return resumeInboxItem{}, err
	}
	return resumeInboxItem{
		ID: item.ID, TaskID: item.TaskID, RunID: item.RunID, Kind: item.Kind, Action: item.Action,
		Status: item.Status, Title: item.Title, Preview: item.Preview, Input: item.Input,
		EditedPayload: item.EditedPayload, Answer: item.Answer,
	}, nil
}

func persistAgentSuspension(ctx context.Context, runID string, state *agentRunState, suspended *agentSuspendedError) (any, bool, error) {
	if suspended.AlreadyDecided {
		return map[string]any{"status": "superseded", "inboxItemId": suspended.ItemID}, true, nil
	}
	if err := saveAgentRunState(ctx, runID, state); err != nil {
		return nil, false, err
	}
	resumeState := map[string]any{
		"runId":          runID,
		"pendingCall":    state.PendingCall,
		"remainingCalls": state.RemainingCalls,
	}
	_, err := model.Query[models.InboxItem]().WhereEq("id", suspended.ItemID).Update(ctx, db.Values{"resume_state": db.NewJSON(resumeState)})
	if err != nil {
		return nil, false, err
	}
	return map[string]any{"status": "waiting", "inboxItemId": suspended.ItemID}, false, nil
}

func runAgentToolCalls(
	ctx context.Context,
	toolbox *agentToolbox,
	state *agentRunState,
	chat *AgentContext,
	task botTaskRow,
	calls []deepseek.ToolCall,
) (*agentSuspendedError, error) {
	for index, call := range calls {
		args, parseErr := parseToolArguments(call.Function.Arguments)
		var output any
		if parseErr != nil {
			output = map[string]any{"ok": false, "error": "工具参数不是有效的 JSON。"}
		} else {
			var executeErr error
			output, executeErr = toolbox.execute(withToolCallID(ctx, call.ID), call.Function.Name, args)
			if suspended, ok := agentSuspension(executeErr); ok {
				state.PendingCall = &calls[index]
				state.RemainingCalls = append([]deepseek.ToolCall(nil), calls[index+1:]...)
				state.PendingItemID = suspended.ItemID
				return suspended, nil
			}
			if executeErr != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				output = map[string]any{"ok": false, "error": friendlyToolError(executeErr)}
			}
		}
		appendAgentToolResult(ctx, state, chat, task, call, args, output)
	}
	return nil, nil
}

func resumePendingAgentCall(
	ctx context.Context,
	toolbox *agentToolbox,
	state *agentRunState,
	chat *AgentContext,
	task botTaskRow,
	item resumeInboxItem,
) (*agentSuspendedError, error) {
	if state.PendingCall == nil {
		return nil, errors.New("后台任务的续跑位置不存在")
	}
	call := *state.PendingCall
	args, _ := parseToolArguments(call.Function.Arguments)
	output, err := resumeToolOutput(ctx, chat, item, call, args)
	if err != nil {
		output = map[string]any{"ok": false, "error": friendlyToolError(err)}
	}
	appendAgentToolResult(ctx, state, chat, task, call, args, output)
	state.PendingCall = nil
	state.PendingItemID = ""
	if state.Handoff != nil {
		state.RemainingCalls = nil
		return nil, nil
	}
	remaining := state.RemainingCalls
	state.RemainingCalls = nil
	return runAgentToolCalls(ctx, toolbox, state, chat, task, remaining)
}

func appendAgentToolResult(
	ctx context.Context,
	state *agentRunState,
	chat *AgentContext,
	task botTaskRow,
	call deepseek.ToolCall,
	args map[string]any,
	output any,
) {
	if result, ok := output.(map[string]any); ok {
		if granted, _ := result["granted"].(bool); granted {
			state.AccessGrants++
		}
		if targetID, _ := result["handoffBotId"].(string); targetID != "" {
			targetName, _ := result["handedOff"].(string)
			state.Handoff = &agentHandoff{ID: targetID, Name: targetName}
		}
	}
	state.Messages = append(state.Messages, deepseek.Message{
		Role:       "tool",
		Name:       call.Function.Name,
		ToolCallID: call.ID,
		Content:    toolOutputJSON(output),
	})
	if summary := describeToolResult(call.Function.Name, args, output); summary != "" {
		_ = logTaskActivity(ctx, task.WorkspaceID, chat.Bot.ID, task.ID, "tool", summary)
	}
}

func resumeToolOutput(ctx context.Context, chat *AgentContext, item resumeInboxItem, call deepseek.ToolCall, originalArgs map[string]any) (any, error) {
	taskID := ""
	if item.TaskID != nil {
		taskID = *item.TaskID
	}
	args := originalArgs
	if item.EditedPayload != nil {
		args = item.EditedPayload.V
	} else if item.Input != nil {
		args = item.Input.V
	}
	if args == nil {
		args = originalArgs
	}
	if item.Kind == "question" {
		if item.Status == "answered" && item.Answer != nil {
			_ = logTaskActivity(ctx, chat.Bot.WorkspaceID, chat.Bot.ID, taskID, "inbox_answered",
				truncateRunes("已收到你对“"+item.Title+"”的答复", 500))
			return map[string]any{"answered": true, "answer": *item.Answer}, nil
		}
		note := "用户跳过了这个问题。请自行判断，或者停止并向用户说明原因。"
		if item.Status == "expired" {
			note = "72 小时内没有收到答复。请自行判断，或者停止并向用户说明原因。"
		}
		return map[string]any{"answered": false, "note": note}, nil
	}
	if item.Kind == "access" {
		app, _ := item.Preview.V["app"].(string)
		appName, _ := item.Preview.V["appName"].(string)
		if appName == "" {
			appName = strings.ToUpper(app[:min(len(app), 1)]) + app[min(len(app), 1):]
		}
		switch item.Status {
		case "approved":
			_ = logTaskActivity(ctx, chat.Bot.WorkspaceID, chat.Bot.ID, taskID, "inbox_approved",
				truncateRunes("已获得你对使用 "+appName+" 的授权", 500))
			return map[string]any{
				"ok": true, "granted": true, "app": app, "appName": appName,
				"note": "用户已授予 " + appName + " 访问权限，工具集已刷新，请继续完成任务。",
			}, nil
		case "answered":
			botID := ""
			botName := "其他 Bot"
			if item.EditedPayload != nil {
				if handoff, ok := item.EditedPayload.V["handoff"].(map[string]any); ok {
					botID, _ = handoff["botId"].(string)
					if name, ok := handoff["botName"].(string); ok && name != "" {
						botName = name
					}
				}
			}
			if botID == "" {
				return map[string]any{"ok": false, "error": "权限申请已移交，但缺少目标 Bot 信息。"}, nil
			}
			_ = logTaskActivity(ctx, chat.Bot.WorkspaceID, chat.Bot.ID, taskID, "inbox_answered",
				truncateRunes("已将任务移交给 "+botName, 500))
			return map[string]any{
				"ok": true, "handedOff": botName, "handoffBotId": botID,
				"note": "用户已将任务移交给 " + botName + "，请不要继续处理。",
			}, nil
		case "expired":
			_ = logTaskActivity(ctx, chat.Bot.WorkspaceID, chat.Bot.ID, taskID, "inbox_expired",
				truncateRunes("“"+item.Title+"”等待超时", 500))
			return map[string]any{
				"ok":   false,
				"note": "用户在 72 小时内没有处理 " + appName + " 权限申请。不要重试或绕过，请说明受限情况并尽量在无该权限的情况下完成任务。",
			}, nil
		default:
			_ = logTaskActivity(ctx, chat.Bot.WorkspaceID, chat.Bot.ID, taskID, "inbox_rejected",
				truncateRunes("你暂未授予 "+appName+" 权限", 500))
			return map[string]any{
				"ok":   false,
				"note": "用户没有授予 " + appName + " 权限。不要再次请求或绕过，请尽力在无该权限的情况下继续，或说明限制。",
			}, nil
		}
	}

	if item.Status == "approved" {
		_ = logTaskActivity(ctx, chat.Bot.WorkspaceID, chat.Bot.ID, taskID, "inbox_approved",
			truncateRunes("已获得你对“"+item.Title+"”的批准", 500))
		switch call.Function.Name {
		case "send_email":
			return sendEmailApproved(ctx, args)
		case "GITHUB_CREATE_COMMENT":
			return createGitHubComment(ctx, chat, args)
		case "GITHUB_MERGE_PULL_REQUEST":
			preview, _ := item.Preview.V["pr"].(map[string]any)
			if preview == nil {
				return map[string]any{"ok": false, "error": "缺少合并预览，未执行合并。"}, nil
			}
			return mergeGitHubPullRequest(ctx, chat, preview, args)
		default:
			return map[string]any{"ok": false, "error": "无法恢复的待批准操作：" + call.Function.Name}, nil
		}
	}

	if item.Status == "expired" {
		_ = logTaskActivity(ctx, chat.Bot.WorkspaceID, chat.Bot.ID, taskID, "inbox_expired",
			truncateRunes("“"+item.Title+"”等待超时，未收到你的答复", 500))
		return map[string]any{
			"ok": false, "error": "用户在 72 小时内没有答复，因此没有执行这个操作。不要重试或绕过，请在报告中说明。",
		}, nil
	}
	_ = logTaskActivity(ctx, chat.Bot.WorkspaceID, chat.Bot.ID, taskID, "inbox_rejected",
		truncateRunes("用户拒绝执行“"+item.Title+"”", 500))
	note := "用户拒绝了这个操作，因此没有执行。不要重试或绕过，请在报告中说明。"
	if item.Answer != nil && strings.TrimSpace(*item.Answer) != "" {
		note += " 用户备注：" + strings.TrimSpace(*item.Answer)
	}
	return map[string]any{"ok": false, "error": note}, nil
}
