package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createWatchesTable(ctx context.Context) error {
	return schema.Create(ctx, "watches", func(table *schema.Blueprint) {
		uuidID(table)
		table.ForeignUUID("workspace_id").References("workspaces").CascadeOnDelete()
		table.ForeignUUID("bot_id").References("bots").CascadeOnDelete()
		table.String("url").Length(2048)
		table.String("target").Length(500).Default("")
		table.Double("last_value").Nullable()
		table.Double("threshold").Nullable()
		table.Timestamp("last_checked_at").Nullable()
		table.Timestamp("created_at").UseCurrent()
		table.Index("workspace_id")
		table.Index("bot_id")
	})
}
