package models

import (
	"time"

	"go.laravel.com/db"
)

type Activity struct {
	ID          string                   `json:"id" db:",uuid"`
	WorkspaceID string                   `json:"workspaceId"`
	BotID       *string                  `json:"botId"`
	TaskID      *string                  `json:"taskId"`
	Type        string                   `json:"type"`
	Summary     string                   `json:"summary"`
	Payload     *db.JSON[map[string]any] `json:"payload"`
	CreatedAt   time.Time                `json:"createdAt"`
}

func (Activity) TableName() string { return "activity" }
