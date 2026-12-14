package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"

	authhandler "app/handlers/auth"
	"app/handlers/channels"
	"app/support/browserauth"
)

func BrowserAPI(route *routing.Router, cfg *config.Config) {
	api := route.Prefix("/api/browser/v1")
	api.Post("/login", authhandler.Login).
		Middleware(middleware.ThrottlePerMinute(10).WithBucket("login"))
	api.Post("/auth/register", authhandler.Register).
		Middleware(middleware.ThrottlePerMinute(10).WithBucket("register"))
	api.Post("/auth/resend", authhandler.Resend).
		Middleware(middleware.ThrottlePerMinute(3).WithBucket("verification-email"))
	secured := api.Middleware(browserauth.Require{})
	registerSecured(secured)
	secured.Get("/workspaces/{workspace}/channels", channels.Index)
	secured.Post("/workspaces/{workspace}/channels/telegram-link", channels.CreateTelegramLink).
		Middleware(middleware.ThrottlePerMinute(20).WithBucket("channel-connect"))
	secured.Delete("/workspaces/{workspace}/channels/{provider}", channels.Unlink)
}
