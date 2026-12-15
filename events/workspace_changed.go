package events

import (
	"fmt"

	"go.laravel.com/broadcast"
)

// WorkspaceChanged tells open office pages that their server snapshot is stale.
type WorkspaceChanged struct {
	WorkspaceID string  `json:"workspaceId"`
	Table       string  `json:"table,omitempty"`
	Operation   string  `json:"operation,omitempty"`
	BotID       *string `json:"botId,omitempty"`
	TaskID      *string `json:"taskId,omitempty"`
}

func (e WorkspaceChanged) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{broadcast.Private(fmt.Sprintf("workspaces.%s", e.WorkspaceID))}
}

func (WorkspaceChanged) BroadcastAs() string { return "office.changed" }

func (WorkspaceChanged) BroadcastNow() bool { return true }
