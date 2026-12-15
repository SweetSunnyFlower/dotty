package models

import (
	"time"

	"go.laravel.com/db"
)

type Avatar struct {
	Shape string `json:"shape"`
	Color string `json:"color"`
}

type Bot struct {
	ID           string            `json:"id" db:",uuid"`
	WorkspaceID  string            `json:"workspaceId"`
	DepartmentID string            `json:"departmentId"`
	Role         string            `json:"role" db:",default"`
	Name         string            `json:"name"`
	Instructions string            `json:"instructions" db:",default"`
	ToolKeys     db.JSON[[]string] `json:"toolKeys" db:",default"`
	AppKeys      db.JSON[[]string] `json:"appKeys" db:",default"`
	Model        string            `json:"model" db:",default"`
	Avatar       db.JSON[Avatar]   `json:"avatar" db:",default"`
	Status       string            `json:"status" db:",default"`
	StatusDetail string            `json:"statusDetail" db:",default"`
	LastActiveAt *time.Time        `json:"lastActiveAt"`
	CreatedAt    time.Time         `json:"createdAt"`
	UpdatedAt    time.Time         `json:"updatedAt"`
}
