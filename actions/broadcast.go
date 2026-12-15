package actions

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/event"

	"app/events"
)

// BroadcastWorkspaceChange refreshes authorized office pages through the
// framework's broadcasting pipeline. A delivery failure is reported but never
// turns an already committed operation into an HTTP failure.
func BroadcastWorkspaceChange(ctx context.Context, workspaceID, table, operation string, botID, taskID *string) {
	if workspaceID == "" || ctx.Err() != nil {
		return
	}
	err := event.Dispatch(ctx, events.WorkspaceChanged{
		WorkspaceID: workspaceID,
		Table:       table,
		Operation:   operation,
		BotID:       botID,
		TaskID:      taskID,
	})
	if err != nil && ctx.Err() == nil {
		laravel.Report(ctx, err)
	}
}
