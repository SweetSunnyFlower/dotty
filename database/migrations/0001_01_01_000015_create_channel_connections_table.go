package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createChannelConnectionsTable(ctx context.Context) error {
	return schema.Create(ctx, "channel_connections", func(table *schema.Blueprint) {
		table.UUID("workspace_id")
		table.Enum("provider", "wecom", "dingtalk", "feishu")
		table.String("name").Length(80).Default("")
		table.Text("webhook_url")
		table.Text("signing_secret").Default("")
		table.Timestamp("last_tested_at").Nullable()
		addTimestamps(table)
		table.Primary("workspace_id", "provider")
		table.Foreign("workspace_id").References("workspaces").CascadeOnDelete()
	})
}
