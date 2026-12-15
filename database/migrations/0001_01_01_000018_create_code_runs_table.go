package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createCodeRunsTable(ctx context.Context) error {
	return schema.Create(ctx, "code_runs", func(table *schema.Blueprint) {
		uuidID(table)
		table.ForeignUUID("workspace_id").References("workspaces").CascadeOnDelete()
		table.ForeignUUID("task_id").Nullable().References("tasks").NullOnDelete()
		table.ForeignUUID("bot_id").Nullable().References("bots").NullOnDelete()
		table.String("job_id").Length(64).Nullable()
		table.String("repo").Length(201)
		table.String("base_ref").Length(255).Nullable()
		table.String("branch").Length(255).Nullable()
		table.Integer("issue_number").Nullable()
		table.Integer("pr_number").Nullable()
		table.Text("pr_url").Nullable()
		table.Text("instructions")
		table.Enum("status", "running", "succeeded", "no_changes", "failed").Default("running")
		table.Enum("tests", "passed", "failed", "none").Nullable()
		table.Text("test_command").Nullable()
		table.Text("test_output").Nullable()
		table.Text("summary").Nullable()
		table.Integer("files_changed").Nullable()
		table.Integer("additions").Nullable()
		table.Integer("deletions").Nullable()
		table.Integer("steps").Default(0)
		table.Decimal("cost_cents", 12, 4).Default(0)
		table.Text("error").Nullable()
		table.Enum("pr_state", "open", "merged", "closed").Nullable()
		table.Timestamp("created_at").UseCurrent()
		table.Timestamp("finished_at").Nullable()
		table.Index("workspace_id", "created_at")
		table.Index("task_id")
		table.Index("bot_id")
	})
}
