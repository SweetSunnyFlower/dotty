package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createSandboxSessionsTable(ctx context.Context) error {
	return schema.Create(ctx, "sandbox_sessions", func(table *schema.Blueprint) {
		uuidID(table)
		table.ForeignUUID("workspace_id").References("workspaces").CascadeOnDelete()
		table.ForeignUUID("bot_id").Unique().References("bots").CascadeOnDelete()
		addTimestamps(table)
		table.Index("workspace_id")
	})
}
