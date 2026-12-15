package models

import "time"

type CodeRun struct {
	ID           string     `json:"id" db:",uuid"`
	WorkspaceID  string     `json:"workspaceId"`
	TaskID       *string    `json:"taskId"`
	BotID        *string    `json:"botId"`
	JobID        *string    `json:"jobId"`
	Repo         string     `json:"repo"`
	BaseRef      *string    `json:"baseRef"`
	Branch       *string    `json:"branch"`
	IssueNumber  *int       `json:"issueNumber"`
	PRNumber     *int       `json:"prNumber"`
	PRURL        *string    `json:"prUrl" db:"pr_url"`
	PRState      *string    `json:"prState"`
	Instructions string     `json:"instructions"`
	Status       string     `json:"status" db:",default"`
	Tests        *string    `json:"tests"`
	TestCommand  *string    `json:"testCommand"`
	TestOutput   *string    `json:"testOutput"`
	Summary      *string    `json:"summary"`
	FilesChanged *int       `json:"filesChanged"`
	Additions    *int       `json:"additions"`
	Deletions    *int       `json:"deletions"`
	Steps        int        `json:"steps" db:",default"`
	CostCents    float64    `json:"costCents" db:",default"`
	Error        *string    `json:"error"`
	CreatedAt    time.Time  `json:"createdAt"`
	FinishedAt   *time.Time `json:"finishedAt"`
}
