package chat

import (
	"net/http"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/support/api"
)

func Thread(r *web.Request) *web.Response {
	messages, err := actions.ChatThread(r, r.PathValue("bot"))
	if err != nil {
		if db.IsNotFound(err) {
			return api.Error(http.StatusNotFound, "Bot 不存在。")
		}
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"ok": true, "messages": messages})
}

func StartThread(r *web.Request) *web.Response {
	botID := r.PathValue("bot")
	if _, err := uuid.Parse(botID); err != nil {
		return api.RequestError(r, http.StatusNotFound, "Bot 不存在。", "")
	}
	bot, err := model.Find[models.Bot](r, botID)
	if err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "Bot 不存在，或者你没有访问权限。", "")
		}
		return web.Fail(err)
	}
	if _, err := actions.AuthorizeWorkspace(r, bot.WorkspaceID); err != nil {
		return web.Fail(err)
	}
	divider := models.Message{
		WorkspaceID: bot.WorkspaceID, BotID: bot.ID, Role: "system", Kind: "divider",
		Parts: db.NewJSON([]map[string]any{}), Channel: "web",
	}
	if err := model.Create(r, &divider); err != nil {
		return web.Fail(err)
	}
	botIDCopy := bot.ID
	actions.BroadcastWorkspaceChange(r, bot.WorkspaceID, "messages", "created", &botIDCopy, nil)
	return api.RequestSuccess(r, map[string]any{
		"ok": true,
		"divider": map[string]any{
			"id": divider.ID, "role": "system", "parts": []map[string]any{},
			"metadata": map[string]any{"createdAt": divider.CreatedAt, "divider": true},
		},
	}, "", "")
}
