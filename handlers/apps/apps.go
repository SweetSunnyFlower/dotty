package apps

import (
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/support/backendauth"
)

func Index(r *web.Request) *web.Response {
	workspaceID := r.PathValue("workspace")
	rows, err := db.Select[string](r,
		`select c.provider::text
		 from connections c
		 join workspaces w on w.id = c.workspace_id
		 where c.workspace_id = cast(? as uuid) and w.owner_id = cast(? as uuid)
		   and c.provider = 'github' and c.status = 'active'`,
		workspaceID, backendauth.UserID(r),
	)
	if err != nil {
		return web.Fail(err)
	}
	apps := []map[string]any{}
	if len(rows) > 0 {
		apps = append(apps, map[string]any{
			"slug": "github", "name": "GitHub", "logo": "https://logos.composio.dev/api/github",
		})
	}
	return web.JSON(map[string]any{"apps": apps, "error": nil})
}
