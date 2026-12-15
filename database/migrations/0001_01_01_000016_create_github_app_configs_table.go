package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createGitHubAppConfigsTable(ctx context.Context) error {
	return schema.Create(ctx, "github_app_configs", func(table *schema.Blueprint) {
		table.UUID("workspace_id")
		table.Primary("workspace_id")
		table.Foreign("workspace_id").References("workspaces").CascadeOnDelete()
		table.String("app_id").Length(64)
		table.String("slug").Length(100)
		table.Text("private_key")
		table.String("client_id").Length(255)
		table.Text("client_secret")
		table.Text("webhook_secret")
		addTimestamps(table)
	})
}
