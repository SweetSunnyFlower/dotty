package tasks

import (
	"errors"
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/actions"
	"app/support/api"
)

func Show(r *web.Request) *web.Response {
	payload, err := actions.TaskDetail(r, r.PathValue("task"))
	if err != nil {
		if db.IsNotFound(err) || isDenied(err) {
			return api.RequestError(r, http.StatusNotFound, "任务不存在，或者你没有访问权限。", "")
		}
		return web.Fail(err)
	}
	return web.JSON(payload)
}

func isDenied(err error) bool {
	_, denied := errors.AsType[*auth.Denial](err)
	return denied
}
