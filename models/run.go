package models

import (
	"time"

	"go.laravel.com/db"
)

type Run struct {
	ID           string                   `json:"id" db:",uuid"`
	WorkspaceID  string                   `json:"workspaceId"`
	TaskID       *string                  `json:"taskId"`
	BotID        *string                  `json:"botId"`
	JobID        *string                  `json:"jobId"`
	Status       string                   `json:"status" db:",default"`
	InputTokens  int                      `json:"inputTokens" db:",default"`
	OutputTokens int                      `json:"outputTokens" db:",default"`
	CostCents    float64                  `json:"costCents" db:",default"`
	Steps        int                      `json:"steps" db:",default"`
	AgentState   *db.JSON[map[string]any] `json:"agentState"`
	StartedAt    *time.Time               `json:"startedAt"`
	EndedAt      *time.Time               `json:"endedAt"`
	Error        *string                  `json:"error"`
	CreatedAt    time.Time                `json:"createdAt"`
}
