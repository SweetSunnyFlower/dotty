package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createBotNotesTable(ctx context.Context) error {
	return schema.Create(ctx, "bot_notes", func(table *schema.Blueprint) {
		uuidID(table)
		table.ForeignUUID("workspace_id").References("workspaces").CascadeOnDelete()
		table.ForeignUUID("bot_id").Unique().References("bots").CascadeOnDelete()
		table.Text("content").Default("")
		addTimestamps(table)
		table.Index("workspace_id")
	})
}
