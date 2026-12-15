package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createMessagesTable(ctx context.Context) error {
	return schema.Create(ctx, "messages", func(table *schema.Blueprint) {
		uuidID(table)
		table.ForeignUUID("workspace_id").References("workspaces").CascadeOnDelete()
		table.ForeignUUID("bot_id").References("bots").CascadeOnDelete()
		table.Enum("role", "user", "assistant", "system")
		table.Enum("kind", "message", "divider").Default("message")
		table.JSONB("parts").Default("[]")
		table.String("channel").Length(16).Default("web")
		table.String("ui_id").Length(64).Nullable()
		table.Timestamp("created_at").UseCurrent()
		table.Unique("bot_id", "ui_id")
		table.Index("bot_id", "created_at")
		table.Index("workspace_id")
	})
}
