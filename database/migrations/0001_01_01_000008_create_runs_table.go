package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createRunsTable(ctx context.Context) error {
	return schema.Create(ctx, "runs", func(table *schema.Blueprint) {
		uuidID(table)
		table.ForeignUUID("workspace_id").References("workspaces").CascadeOnDelete()
		table.ForeignUUID("task_id").Nullable().References("tasks").NullOnDelete()
		table.ForeignUUID("bot_id").Nullable().References("bots").NullOnDelete()
		table.String("job_id").Length(64).Nullable()
		table.Enum("status", "queued", "running", "waiting", "completed", "failed").Default("queued")
		table.Integer("input_tokens").Default(0)
		table.Integer("output_tokens").Default(0)
		table.Decimal("cost_cents", 12, 4).Default(0)
		table.JSONB("agent_state").Nullable()
		table.Integer("steps").Default(0)
		table.Timestamp("started_at").Nullable()
		table.Timestamp("ended_at").Nullable()
		table.Text("error").Nullable()
		table.Timestamp("created_at").UseCurrent()
		table.Index("workspace_id", "created_at")
		table.Index("task_id")
		table.Index("bot_id")
		table.Index("job_id")
	})
}
