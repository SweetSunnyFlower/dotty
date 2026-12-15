package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addSeasonToWorkspacesTable(ctx context.Context) error {
	return schema.Alter(ctx, "workspaces", func(table *schema.Blueprint) {
		table.Enum("season", "spring", "summer", "autumn", "winter").Default("summer")
	})
}
