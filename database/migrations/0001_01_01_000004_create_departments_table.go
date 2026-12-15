package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createDepartmentsTable(ctx context.Context) error {
	return schema.Create(ctx, "departments", func(table *schema.Blueprint) {
		uuidID(table)
		table.ForeignUUID("workspace_id").References("workspaces").CascadeOnDelete()
		table.String("name").Length(40)
		table.Enum("kind", "head", "assistant", "research", "engineering", "custom").Default("custom")
		table.Integer("floor_index")
		table.String("color").Length(7).Nullable()
		table.String("description").Length(280).Default("")
		table.Timestamp("created_at").UseCurrent()
		table.Check("departments_floor_index_check", "floor_index between 1 and 20")
		table.Index("workspace_id")
	})
}
