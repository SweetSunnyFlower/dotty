package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createInboxItemsTable(ctx context.Context) error {
	return schema.Create(ctx, "inbox_items", func(table *schema.Blueprint) {
		uuidID(table)
		table.ForeignUUID("workspace_id").References("workspaces").CascadeOnDelete()
		table.ForeignUUID("bot_id").Nullable().References("bots").NullOnDelete()
		table.ForeignUUID("task_id").Nullable().References("tasks").NullOnDelete()
		table.ForeignUUID("run_id").Nullable().References("runs").NullOnDelete()
		table.Enum("kind", "approval", "question", "access")
		table.Enum("action", "send", "pay", "publish", "delete", "merge", "create_bot", "create_department", "create_routine").Nullable()
		table.String("tool_key").Length(120).Nullable()
		table.String("title").Length(200)
		table.JSONB("preview").Default("{}")
		table.JSONB("input").Nullable()
		table.JSONB("edited_payload").Nullable()
		table.Text("answer").Nullable()
		table.Enum("status", "pending", "approved", "rejected", "answered", "expired").Default("pending")
		table.String("waitpoint_token_id").Length(64).Nullable().Unique()
		table.String("decided_via").Length(32).Nullable()
		table.Timestamp("decided_at").Nullable()
		table.String("resume_job_id").Length(64).Nullable()
		table.JSONB("resume_state").Nullable()
		table.Timestamp("created_at").UseCurrent()
		table.Index("workspace_id", "status")
		table.Index("bot_id")
		table.Index("task_id")
		table.Index("run_id")
	})
}
