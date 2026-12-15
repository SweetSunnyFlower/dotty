package models

import (
	"time"

	"go.laravel.com/db"
)

type InboxItem struct {
	ID               string                   `json:"id" db:",uuid"`
	WorkspaceID      string                   `json:"workspaceId"`
	BotID            *string                  `json:"botId"`
	TaskID           *string                  `json:"taskId"`
	RunID            *string                  `json:"runId"`
	Kind             string                   `json:"kind"`
	Action           *string                  `json:"action"`
	ToolKey          *string                  `json:"toolKey"`
	Title            string                   `json:"title"`
	Preview          db.JSON[map[string]any]  `json:"preview" db:",default"`
	Input            *db.JSON[map[string]any] `json:"input"`
	EditedPayload    *db.JSON[map[string]any] `json:"editedPayload"`
	Answer           *string                  `json:"answer"`
	Status           string                   `json:"status" db:",default"`
	WaitpointTokenID *string                  `json:"waitpointTokenId"`
	DecidedVia       *string                  `json:"decidedVia"`
	DecidedAt        *time.Time               `json:"decidedAt"`
	ResumeJobID      *string                  `json:"resumeJobId"`
	ResumeState      *db.JSON[map[string]any] `json:"resumeState"`
	CreatedAt        time.Time                `json:"createdAt"`
}
