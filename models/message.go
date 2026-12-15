package models

import (
	"time"

	"go.laravel.com/db"
)

type Message struct {
	ID          string                    `json:"id" db:",uuid"`
	WorkspaceID string                    `json:"workspaceId"`
	BotID       string                    `json:"botId"`
	Role        string                    `json:"role"`
	Kind        string                    `json:"kind" db:",default"`
	Parts       db.JSON[[]map[string]any] `json:"parts" db:",default"`
	Channel     string                    `json:"channel" db:",default"`
	UIID        *string                   `json:"uiId" db:"ui_id"`
	CreatedAt   time.Time                 `json:"createdAt"`
}
