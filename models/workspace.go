package models

import "time"

type Workspace struct {
	ID                       string    `json:"id" db:",uuid"`
	OwnerID                  string    `json:"ownerId"`
	Name                     string    `json:"name"`
	Icon                     string    `json:"icon" db:",default"`
	Season                   string    `json:"season" db:",default"`
	DailySpendCapCents       int       `json:"dailySpendCapCents" db:",default"`
	DailyEngineeringCapCents int       `json:"dailyEngineeringCapCents" db:",default"`
	DailyTaskCap             int       `json:"dailyTaskCap" db:",default"`
	CreatedAt                time.Time `json:"createdAt"`
	UpdatedAt                time.Time `json:"updatedAt"`
}
