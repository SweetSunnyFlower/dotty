package models

import "time"

type SandboxSession struct {
	ID          string    `json:"id" db:",uuid"`
	WorkspaceID string    `json:"workspaceId"`
	BotID       string    `json:"botId"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}
