package models

import "time"

type Watch struct {
	ID            string     `json:"id" db:",uuid"`
	WorkspaceID   string     `json:"workspaceId"`
	BotID         string     `json:"botId"`
	URL           string     `json:"url"`
	Target        string     `json:"target" db:",default"`
	LastValue     *float64   `json:"lastValue"`
	Threshold     *float64   `json:"threshold"`
	LastCheckedAt *time.Time `json:"lastCheckedAt"`
	CreatedAt     time.Time  `json:"createdAt"`
}
