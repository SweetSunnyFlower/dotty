package models

import (
	"time"

	"go.laravel.com/db"
)

type Task struct {
	ID             string                   `json:"id" db:",uuid"`
	WorkspaceID    string                   `json:"workspaceId"`
	Title          string                   `json:"title"`
	Body           string                   `json:"body" db:",default"`
	Status         string                   `json:"status" db:",default"`
	AssigneeBotID  *string                  `json:"assigneeBotId"`
	CreatedByBotID *string                  `json:"createdByBotId"`
	ParentTaskID   *string                  `json:"parentTaskId"`
	Depth          int                      `json:"depth" db:",default"`
	Source         string                   `json:"source" db:",default"`
	Result         *db.JSON[map[string]any] `json:"result"`
	Position       float64                  `json:"position" db:",default"`
	RoutineID      *string                  `json:"routineId"`
	IdempotencyKey *string                  `json:"idempotencyKey"`
	CreatedAt      time.Time                `json:"createdAt"`
	UpdatedAt      time.Time                `json:"updatedAt"`
}
