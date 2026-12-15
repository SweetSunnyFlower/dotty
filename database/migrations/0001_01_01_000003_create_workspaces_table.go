package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createWorkspacesTable(ctx context.Context) error {
	return schema.Create(ctx, "workspaces", func(table *schema.Blueprint) {
		uuidID(table)
		table.ForeignUUID("owner_id").References("users").CascadeOnDelete()
		table.String("name").Length(60)
		table.String("icon").Length(16).Default("🏢")
		table.Integer("daily_spend_cap_cents").Default(500)
		table.Integer("daily_engineering_cap_cents").Default(1000)
		table.Integer("daily_task_cap").Default(50)
		table.Check("workspaces_spend_cap_check", "daily_spend_cap_cents between 0 and 100000")
		table.Check("workspaces_engineering_cap_check", "daily_engineering_cap_cents between 0 and 100000")
		table.Check("workspaces_task_cap_check", "daily_task_cap between 0 and 1000")
		addTimestamps(table)
		table.Index("owner_id")
	})
}
