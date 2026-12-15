package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createBotsTable(ctx context.Context) error {
	return schema.Create(ctx, "bots", func(table *schema.Blueprint) {
		uuidID(table)
		table.ForeignUUID("workspace_id").References("workspaces").CascadeOnDelete()
		table.ForeignUUID("department_id").References("departments").CascadeOnDelete()
		table.Enum("role", "head", "lead", "worker").Default("worker")
		table.String("name").Length(60)
		table.Text("instructions").Default("")
		table.JSONB("tool_keys").Default("[]")
		table.JSONB("app_keys").Default("[]")
		table.String("model").Length(64).Default("deepseek-chat")
		table.JSONB("avatar").Default(`{"shape":"sphere","color":"#5c8fd6"}`)
		table.Enum("status", "working", "waiting", "resting", "error").Default("resting")
		table.String("status_detail").Length(280).Default("休息中")
		table.Timestamp("last_active_at").Nullable()
		addTimestamps(table)
		table.Index("workspace_id")
		table.Index("department_id")
	})
}
