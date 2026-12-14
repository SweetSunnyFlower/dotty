package actions

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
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
	token := uuid.NewString()
	var itemID string
	err := db.Transaction(ctx, func(txCtx context.Context) error {
		created, err := db.SelectOne[string](txCtx,
			`insert into inbox_items (
			   workspace_id, bot_id, task_id, run_id, kind, action, tool_key,
			   title, preview, input, waitpoint_token_id
			 ) values (
			   cast(? as uuid), cast(? as uuid), cast(? as uuid), cast(? as uuid),
			   'approval', cast(? as inbox_action), ?, ?, cast(? as jsonb), cast(? as jsonb), ?
			 ) returning id::text`,
			chat.Bot.WorkspaceID, chat.Bot.ID, tc.TaskID, tc.RunID,
			request.Action, truncateRunes(request.Tool, 120), truncateRunes(title, 200),
			db.NewJSON(preview), db.NewJSON(request.Args), token,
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
			truncateRunes("等待你批准："+title, 280), chat.Bot.ID,
		); err != nil {
			return err
		}
		_, err = db.Exec(txCtx,
			`insert into activity (workspace_id, bot_id, task_id, type, summary)
			 values (cast(? as uuid), cast(? as uuid), cast(? as uuid), 'inbox_requested', ?)`,
			chat.Bot.WorkspaceID, chat.Bot.ID, tc.TaskID,
			truncateRunes("等待你批准："+title, 500),
		)
		return err
	})
	if err != nil {
		return ApprovalDecision{}, err
	}
	NotifyInboxItemAsync(ctx, itemID)

	status := "pending"
	var input, edited, answer any
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	deadline := time.NewTimer(72 * time.Hour)
	defer deadline.Stop()

	for {
		rows, err := db.Select[struct {
			Status string                   `db:"status"`
			Input  *db.JSON[map[string]any] `db:"input"`
			Edited *db.JSON[map[string]any] `db:"edited_payload"`
			Answer *string                  `db:"answer"`
		}](ctx,
			`select status::text, input, edited_payload, answer
			 from inbox_items where id = cast(? as uuid)`,
			itemID,
		)
		if err != nil {
			return ApprovalDecision{}, err
		}
		if len(rows) > 0 {
			status = rows[0].Status
			if rows[0].Input != nil {
				input = rows[0].Input.V
			}
			if rows[0].Edited != nil {
				edited = rows[0].Edited.V
			}
			if rows[0].Answer != nil {
				answer = *rows[0].Answer
			}
			if status != "pending" {
				break
			}
		}
		select {
		case <-ctx.Done():
			return ApprovalDecision{}, ctx.Err()
		case <-deadline.C:
			_, _ = db.Exec(ctx,
				`update inbox_items set status = 'expired' where id = cast(? as uuid) and status = 'pending'`,
				itemID,
			)
			status = "expired"
			goto decided
		case <-ticker.C:
		}
	}

decided:
	_, _ = db.Exec(ctx, `update tasks set status = 'doing' where id = cast(? as uuid)`, tc.TaskID)
	_, _ = db.Exec(ctx, `update runs set status = 'running' where id = cast(? as uuid)`, tc.RunID)
	_, _ = db.Exec(ctx,
		`update bots set status = 'working', status_detail = ?, last_active_at = now()
		 where id = cast(? as uuid)`,
		truncateRunes("正在处理“"+tc.TaskTitle+"”", 280), chat.Bot.ID,
	)

	if status == "approved" {
		_ = logTaskActivity(ctx, chat.Bot.WorkspaceID, chat.Bot.ID, tc.TaskID, "inbox_approved",
			"已获得你对“"+title+"”的批准")
		args, _ := edited.(map[string]any)
		if args == nil {
			args, _ = input.(map[string]any)
		}
		if args == nil {
			args = request.Args
		}
		return ApprovalDecision{Approved: true, Args: args}, nil
	}
	if status == "expired" {
		_ = logTaskActivity(ctx, chat.Bot.WorkspaceID, chat.Bot.ID, tc.TaskID, "inbox_expired",
			"“"+title+"”等待超时，未收到你的答复")
		return ApprovalDecision{
			Approved: false,
			Reason:   "用户在 72 小时内没有答复，因此没有执行这个操作。不要重试，请在报告中说明。",
		}, nil
	}
	_ = logTaskActivity(ctx, chat.Bot.WorkspaceID, chat.Bot.ID, tc.TaskID, "inbox_rejected",
		"用户拒绝执行“"+title+"”")
	note := ""
	if text, ok := answer.(string); ok && strings.TrimSpace(text) != "" {
		note = " 用户备注：" + text
	}
	return ApprovalDecision{
		Approved: false,
		Reason:   fmt.Sprintf("用户拒绝了这个操作，因此没有执行。不要重试或绕过，请在报告中说明。%s", note),
	}, nil
}
