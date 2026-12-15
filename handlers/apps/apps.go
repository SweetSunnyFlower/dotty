package apps

import (
	"go.laravel.com/web"

	"app/actions"
)

func Index(r *web.Request) *web.Response {
	apps, err := actions.ConnectedApps(r, r.PathValue("workspace"))
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"apps": apps, "error": nil})
}
