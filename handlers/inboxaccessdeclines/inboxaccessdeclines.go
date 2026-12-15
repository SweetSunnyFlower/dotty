package inboxaccessdeclines

import (
	"go.laravel.com/web"

	"app/actions"
	"app/support/api"
)

func Store(r *web.Request) *web.Response {
	return result(r, actions.DeclineAccess(r, r.PathValue("item")))
}

func result(r *web.Request, err error) *web.Response {
	if err == nil {
		return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
	}
	if status, message, ok := actions.Failure(err); ok {
		return api.RequestError(r, status, message, "")
	}
	return web.Fail(err)
}
