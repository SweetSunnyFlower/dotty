package channeltests

import (
	"go.laravel.com/web"

	"app/actions"
	"app/support/api"
	"app/support/backendauth"
)

func Store(r *web.Request) *web.Response {
	err := actions.TestChannel(r, r.PathValue("workspace"), backendauth.UserID(r), r.PathValue("provider"))
	if err == nil {
		return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
	}
	if status, message, ok := actions.Failure(err); ok {
		return api.RequestError(r, status, message, "")
	}
	return web.Fail(err)
}
