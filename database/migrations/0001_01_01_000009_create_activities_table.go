package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createActivitiesTable(ctx context.Context) error {
	return schema.Create(ctx, "activities", func(table *schema.Blueprint) {
		uuidID(table)
		table.ForeignUUID("workspace_id").References("workspaces").CascadeOnDelete()
		table.ForeignUUID("bot_id").Nullable().References("bots").NullOnDelete()
		table.ForeignUUID("task_id").Nullable().References("tasks").NullOnDelete()
		table.String("type").Length(64)
		table.String("summary").Length(500)
		table.JSONB("payload").Nullable()
		table.Timestamp("created_at").UseCurrent()
		table.Index("workspace_id", "created_at")
		table.Index("bot_id")
		table.Index("task_id")
	})
}
