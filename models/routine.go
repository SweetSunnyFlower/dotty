package models

import "time"

type Routine struct {
	ID          string     `json:"id" db:",uuid"`
	WorkspaceID string     `json:"workspaceId"`
	BotID       string     `json:"botId"`
	Name        string     `json:"name"`
	Cron        string     `json:"cron"`
	Timezone    string     `json:"timezone" db:",default"`
	Prompt      string     `json:"prompt" db:",default"`
	Enabled     bool       `json:"enabled"`
	NextRunAt   *time.Time `json:"nextRunAt"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}
