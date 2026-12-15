package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createRoutinesTable(ctx context.Context) error {
	return schema.Create(ctx, "routines", func(table *schema.Blueprint) {
		uuidID(table)
		table.ForeignUUID("workspace_id").References("workspaces").CascadeOnDelete()
		table.ForeignUUID("bot_id").References("bots").CascadeOnDelete()
		table.String("name").Length(80)
		table.String("cron").Length(100)
		table.String("timezone").Length(64).Default("UTC")
		table.Text("prompt").Default("")
		table.Boolean("enabled").Default(true)
		table.Timestamp("next_run_at").Nullable()
		addTimestamps(table)
		table.Index("workspace_id")
		table.Index("bot_id")
		table.Index("next_run_at")
	})
}
