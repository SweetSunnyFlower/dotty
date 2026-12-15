package models

import "time"

type BotNote struct {
	ID          string    `json:"id" db:",uuid"`
	WorkspaceID string    `json:"workspaceId"`
	BotID       string    `json:"botId"`
	Content     string    `json:"content" db:",default"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}
