package office

import (
	"net/http"

	"go.laravel.com/web"

	"app/actions"
	"app/support/api"
	"app/support/backendauth"
)

func Index(r *web.Request) *web.Response {
	workspaces, err := actions.ListWorkspaces(r, backendauth.UserID(r))
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(workspaces)
}

func Show(r *web.Request) *web.Response {
	userID := backendauth.UserID(r)
	if userID == "" {
		return api.Error(http.StatusUnauthorized, "请先登录。")
	}
	snapshot, found, err := actions.SnapshotFor(r, userID, r.PathValue("workspace"))
	if err != nil {
		return web.Fail(err)
	}
	if !found {
		return api.Error(http.StatusNotFound, "未找到办公室")
	}
	return web.JSON(snapshot)
}
