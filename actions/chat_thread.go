package actions

import (
	"context"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

func ChatThread(ctx context.Context, botID string) ([]map[string]any, error) {
	if _, err := uuid.Parse(botID); err != nil {
		return nil, &db.NotFoundError{Table: "bots"}
	}
	bot, err := model.Find[models.Bot](ctx, botID)
	if err != nil {
		return nil, err
	}
	if _, err := AuthorizeWorkspace(ctx, bot.WorkspaceID); err != nil {
		return nil, err
	}
	rows, err := model.Query[models.Message]().
		WhereEq("bot_id", botID).
		Latest("created_at").
		Limit(200).
		Get(ctx)
	if err != nil {
		return nil, err
	}
	messages := make([]map[string]any, 0, len(rows))
	for index := len(rows) - 1; index >= 0; index-- {
		row := rows[index]
		id := row.ID
		if row.UIID != nil && *row.UIID != "" {
			id = *row.UIID
		}
		parts := row.Parts.V
		metadata := map[string]any{"createdAt": row.CreatedAt}
		if row.Kind == "divider" {
			parts = []map[string]any{}
			metadata["divider"] = true
		}
		messages = append(messages, map[string]any{
			"id": id, "role": row.Role, "parts": parts, "metadata": metadata,
		})
	}
	return messages, nil
}
