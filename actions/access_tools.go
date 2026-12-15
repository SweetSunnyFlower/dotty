package actions

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

func requestAppAccessTool(chat *AgentContext, tc ToolContext) AgentTool {
	return AgentTool{
		Spec: ToolSpec{
			Name:        "request_app_access",
			Description: "当工作需要你没有权限的应用时，向用户申请访问权限。目前支持 GitHub（app 填 github）。聊天中只创建待处理申请；后台任务会暂停等待用户决定。",
			Parameters: objectSchema(map[string]any{
				"app": map[string]any{
					"type":        "string",
					"enum":        []string{"github"},
					"description": "应用标识，目前仅支持 github",
				},
				"why": map[string]any{
					"type":        "string",
					"minLength":   3,
					"maxLength":   500,
					"description": "需要使用该应用完成什么工作",
				},
			}, []string{"app", "why"}),
		},
		Execute: func(ctx context.Context, args map[string]any) (any, error) {
			return requestAppAccess(ctx, chat, tc, stringArg(args, "app"), stringArg(args, "why"))
		},
	}
}

func requestAppAccess(ctx context.Context, chat *AgentContext, tc ToolContext, app, why string) (any, error) {
	app = strings.ToLower(strings.TrimSpace(app))
	if app != "github" {
		return map[string]any{"ok": false, "error": "目前仅支持申请 GitHub 访问权限。"}, nil
	}
	why = strings.TrimSpace(why)
	if count := utf8.RuneCountInString(why); count < 3 || count > 500 {
		return map[string]any{"ok": false, "error": "权限申请原因需要 3 到 500 个字符。"}, nil
	}
	appName := "GitHub"

	connections, err := db.Table("connections").
		WhereEq("workspace_id", chat.Bot.WorkspaceID).
		WhereEq("provider", app).
		WhereEq("status", "active").
		Count(ctx)
	if err != nil {
		return nil, err
	}
	connected := connections > 0
	if connected && hasAppKey(chat.Bot.AppKeys, app) {
		return map[string]any{
			"ok": true, "alreadyGranted": true,
			"note": "你已经拥有 " + appName + " 访问权限，请直接使用已提供的工具。",
		}, nil
	}

	holders, err := appAccessHolders(ctx, chat.Bot.WorkspaceID, chat.Bot.ID, app)
	if err != nil {
		return nil, err
	}
	preview := map[string]any{
		"app": app, "appName": appName, "connected": connected,
		"holders": holders, "why": why,
	}
	title := truncateRunes("申请使用 "+appName, 200)
	runMode := tc.Mode == "run" && tc.TaskID != "" && tc.RunID != ""
	var waitpointTokenID *string
	if runMode {
		token := waitpointToken(ctx, tc)
		waitpointTokenID = &token
	}

	itemID := ""
	created := false
	alreadyDecided := false
	err = db.Transaction(ctx, func(txCtx context.Context) error {
		if runMode {
			candidateID := uuid.NewString()
			inserted, err := db.Table("inbox_items").InsertOrIgnore(txCtx, db.Values{
				"id": candidateID, "workspace_id": chat.Bot.WorkspaceID, "bot_id": chat.Bot.ID,
				"task_id": nullableString(tc.TaskID), "run_id": nullableString(tc.RunID),
				"kind": "access", "tool_key": app, "title": title,
				"preview": db.NewJSON(preview), "waitpoint_token_id": *waitpointTokenID,
			})
			if err != nil {
				return err
			}
			if inserted > 0 {
				itemID = candidateID
				created = true
			} else {
				existing, err := model.Query[models.InboxItem]().
					WhereEq("waitpoint_token_id", *waitpointTokenID).First(txCtx)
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
				"status": "waiting", "status_detail": truncateRunes("等待你授权："+appName, 280),
				"last_active_at": date.Now(txCtx),
			}); err != nil {
				return err
			}
			if !created {
				return nil
			}
			return model.Create(txCtx, &models.Activity{
				WorkspaceID: chat.Bot.WorkspaceID, BotID: &chat.Bot.ID, TaskID: &tc.TaskID,
				Type: "inbox_requested", Summary: truncateRunes("申请使用 "+appName+"："+why, 500),
			})
		}

		existing, err := model.Query[models.InboxItem]().
			WhereEq("workspace_id", chat.Bot.WorkspaceID).
			WhereEq("bot_id", chat.Bot.ID).
			WhereEq("kind", "access").
			WhereEq("tool_key", app).
			WhereEq("status", "pending").
			First(txCtx)
		if err == nil {
			itemID = existing.ID
			return nil
		}
		if !db.IsNotFound(err) {
			return err
		}
		botID := chat.Bot.ID
		item := models.InboxItem{
			WorkspaceID: chat.Bot.WorkspaceID, BotID: &botID, Kind: "access", ToolKey: &app,
			Title: title, Preview: db.NewJSON(preview),
		}
		if err := model.Create(txCtx, &item); err != nil {
			return err
		}
		itemID = item.ID
		created = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	botID := chat.Bot.ID
	if created {
		BroadcastWorkspaceChange(ctx, chat.Bot.WorkspaceID, "inbox_items", "created", &botID, nullableStringPtr(tc.TaskID))
		NotifyInboxItemAsync(ctx, itemID)
	}
	if runMode {
		return nil, &agentSuspendedError{ItemID: itemID, Kind: "access", AlreadyDecided: alreadyDecided}
	}
	return map[string]any{
		"ok": true, "status": "pending", "app": app, "appName": appName, "connected": connected,
		"itemId": itemID,
		"note":   "权限申请已放入“待我处理”，正在等待用户决定。请告诉用户需要授权，不要声称已经获得权限。",
	}, nil
}

func appAccessHolders(ctx context.Context, workspaceID, requesterID, app string) ([]map[string]string, error) {
	rows, err := model.Query[models.Bot]().
		WhereEq("workspace_id", workspaceID).
		Oldest("created_at").
		Get(ctx)
	if err != nil {
		return nil, err
	}
	holders := make([]map[string]string, 0)
	for _, bot := range rows {
		if bot.ID == requesterID || !hasAppKey(bot.AppKeys.V, app) {
			continue
		}
		holders = append(holders, map[string]string{"id": bot.ID, "name": bot.Name})
		if len(holders) == 3 {
			break
		}
	}
	return holders, nil
}

func nullableStringPtr(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
