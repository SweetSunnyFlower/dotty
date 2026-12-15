package taskretries

import (
	"errors"
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/actions"
	"app/support/api"
)

func Store(r *web.Request) *web.Response {
	ok, err := actions.RetryTask(r, r.PathValue("task"))
	if err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "任务不存在，或者你没有访问权限。", "")
		}
		if _, denied := errors.AsType[*auth.Denial](err); denied {
			return api.RequestError(r, http.StatusNotFound, "任务不存在，或者你没有访问权限。", "")
		}
		return api.RequestError(r, http.StatusUnprocessableEntity, err.Error(), "")
	}
	if !ok {
		return api.RequestError(r, http.StatusServiceUnavailable, "后台任务队列尚未启用。", "")
	}
	return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
}
