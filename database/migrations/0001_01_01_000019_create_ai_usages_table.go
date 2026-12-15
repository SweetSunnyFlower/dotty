package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createAIUsagesTable(ctx context.Context) error {
	return schema.Create(ctx, "ai_usages", func(table *schema.Blueprint) {
		uuidID(table)
		table.ForeignUUID("workspace_id").References("workspaces").CascadeOnDelete()
		table.Enum("kind", "chat", "run", "code")
		table.String("reference_id").Length(255).Nullable()
		table.String("idempotency_key").Length(255).Unique()
		table.String("model").Length(64)
		table.Integer("input_tokens").Default(0)
		table.Integer("output_tokens").Default(0)
		table.Decimal("cost_cents", 12, 4).Default(0)
		table.Timestamp("created_at").UseCurrent()
		table.Index("workspace_id", "created_at")
		table.Index("workspace_id", "kind", "created_at")
	})
}
