package actions

import (
	"context"

	"go.laravel.com/db"
)

func ConnectedApps(ctx context.Context, workspaceID string) ([]map[string]any, error) {
	if _, err := AuthorizeWorkspace(ctx, workspaceID); err != nil {
		return nil, err
	}
	rows, err := db.Table("connections").
		WhereEq("workspace_id", workspaceID).
		WhereEq("provider", "github").
		WhereEq("status", "active").
		Pluck[string](ctx, "provider")
	if err != nil {
		return nil, err
	}
	apps := []map[string]any{}
	if len(rows) > 0 {
		apps = append(apps, map[string]any{
			"slug": "github", "name": "GitHub", "logo": "https://logos.composio.dev/api/github",
		})
	}
	return apps, nil
}
