package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createTasksTable(ctx context.Context) error {
	return schema.Create(ctx, "tasks", func(table *schema.Blueprint) {
		uuidID(table)
		table.ForeignUUID("workspace_id").References("workspaces").CascadeOnDelete()
		table.String("title").Length(200)
		table.Text("body").Default("")
		table.Enum("status", "backlog", "doing", "waiting_on_me", "done", "failed", "cancelled").Default("backlog")
		table.ForeignUUID("assignee_bot_id").Nullable().References("bots").NullOnDelete()
		table.ForeignUUID("created_by_bot_id").Nullable().References("bots").NullOnDelete()
		table.ForeignUUID("parent_task_id").Nullable().References("tasks").CascadeOnDelete()
		table.Integer("depth").Default(0)
		table.Enum("source", "web", "routine", "bot").Default("web")
		table.JSONB("result").Nullable()
		table.Double("position").Default(0)
		table.ForeignUUID("routine_id").Nullable().References("routines").NullOnDelete()
		table.String("idempotency_key").Length(240).Nullable().Unique()
		addTimestamps(table)
		table.Index("workspace_id", "status")
		table.Index("assignee_bot_id")
		table.Index("parent_task_id")
		table.Index("routine_id")
	})
}
