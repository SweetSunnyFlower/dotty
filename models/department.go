package models

import "time"

type Department struct {
	ID          string    `json:"id" db:",uuid"`
	WorkspaceID string    `json:"workspaceId"`
	Name        string    `json:"name"`
	Kind        string    `json:"kind" db:",default"`
	FloorIndex  int       `json:"floorIndex"`
	Color       *string   `json:"color"`
	Description string    `json:"description" db:",default"`
	CreatedAt   time.Time `json:"createdAt"`
}
