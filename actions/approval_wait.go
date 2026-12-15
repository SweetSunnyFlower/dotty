package actions

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

type ApprovalCall struct {
	Tool  string         `json:"tool"`
	App   string         `json:"app"`
	Label string         `json:"label"`
	Args  map[string]any `json:"args"`
}

type ApprovalRequest struct {
	Tool   string
	Action string
	App    string
	Label  string
	Title  string
	Reason string
	Args   map[string]any
	Calls  []ApprovalCall
	PR     map[string]any
}

type ApprovalDecision struct {
	Approved bool
	Args     map[string]any
	Reason   string
}

func WaitForApproval(ctx context.Context, chat *AgentContext, tc ToolContext, request ApprovalRequest) (ApprovalDecision, error) {
	if tc.Mode != "run" || tc.TaskID == "" || tc.RunID == "" {
		return ApprovalDecision{}, userError(http.StatusBadRequest, "等待批准只能在后台任务中进行。")
	}
	title := request.Title
	if title == "" {
		title = request.App + "：" + request.Label
	}
	if len(request.Calls) == 0 {
		request.Calls = []ApprovalCall{{
			Tool: request.Tool, App: request.App, Label: request.Label, Args: request.Args,
		}}
	}
	preview := map[string]any{
		"text":  truncateRunes(request.Reason, 500),
		"calls": request.Calls,
	}
	if request.PR != nil {
		preview["pr"] = request.PR
	}

	token := waitpointToken(ctx, tc)
	itemID := ""
	created := false
	alreadyDecided := false
	err := db.Transaction(ctx, func(txCtx context.Context) error {
		candidateID := uuid.NewString()
		inserted, err := db.Table("inbox_items").InsertOrIgnore(txCtx, db.Values{
			"id": candidateID, "workspace_id": chat.Bot.WorkspaceID, "bot_id": chat.Bot.ID,
			"task_id": tc.TaskID, "run_id": tc.RunID, "kind": "approval", "action": request.Action,
			"tool_key": truncateRunes(request.Tool, 120), "title": truncateRunes(title, 200),
			"preview": db.NewJSON(preview), "input": db.NewJSON(request.Args), "waitpoint_token_id": token,
		})
		if err != nil {
			return err
		}
		if inserted > 0 {
			itemID = candidateID
			created = true
		} else {
			existing, err := model.Query[models.InboxItem]().
				WhereEq("waitpoint_token_id", token).
				First(txCtx)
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
			"status": "waiting", "status_detail": truncateRunes("等待你批准："+title, 280), "last_active_at": date.Now(txCtx),
		}); err != nil {
			return err
		}
		if !created {
			return nil
		}
		err = model.Create(txCtx, &models.Activity{
			WorkspaceID: chat.Bot.WorkspaceID, BotID: &chat.Bot.ID, TaskID: &tc.TaskID,
			Type: "inbox_requested", Summary: truncateRunes("等待你批准："+title, 500),
		})
		return err
	})
	if err != nil {
		return ApprovalDecision{}, err
	}
	botID := chat.Bot.ID
	BroadcastWorkspaceChange(ctx, chat.Bot.WorkspaceID, "inbox_items", "created", &botID, &tc.TaskID)
	if created {
		NotifyInboxItemAsync(ctx, itemID)
	}
	return ApprovalDecision{}, &agentSuspendedError{
		ItemID: itemID, Kind: "approval", AlreadyDecided: alreadyDecided,
	}
}
