package browserauth

import (
	"net/http"

	"go.laravel.com/web"

	"app/models"
	"app/support/api"
	"app/support/backendauth"
)

type Inject struct{}

func (Inject) Handle(r *web.Request, next web.Next) *web.Response {
	user := models.CurrentUser(r)
	if user == nil {
		return next(r)
	}
	return next(r.WithContext(backendauth.WithUserID(r.Context(), user.ID)))
}

type Require struct{}

func (Require) Handle(r *web.Request, next web.Next) *web.Response {
	user := models.CurrentUser(r)
	if user == nil {
		return api.Error(http.StatusUnauthorized, "会话已过期，请重新登录。")
	}
	return next(r.WithContext(backendauth.WithUserID(r.Context(), user.ID)))
}
