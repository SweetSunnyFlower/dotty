package apps

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/actions"
)

func Index(r *web.Request) *web.Response {
	apps, err := List(r, r.PathValue("workspace"))
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"apps": apps, "error": nil})
}

func List(ctx context.Context, workspaceID string) ([]map[string]any, error) {
	if _, err := actions.AuthorizeWorkspace(ctx, workspaceID); err != nil {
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
