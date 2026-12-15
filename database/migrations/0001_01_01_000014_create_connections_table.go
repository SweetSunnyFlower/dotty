package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createConnectionsTable(ctx context.Context) error {
	return schema.Create(ctx, "connections", func(table *schema.Blueprint) {
		uuidID(table)
		table.ForeignUUID("workspace_id").References("workspaces").CascadeOnDelete()
		table.String("provider").Length(32)
		table.String("external_id").Length(255).Nullable()
		table.JSONB("meta").Default("{}")
		table.Enum("status", "active", "needs_reconnect").Default("active")
		addTimestamps(table)
		table.Unique("workspace_id", "provider")
		table.Index("provider", "external_id")
	})
}
