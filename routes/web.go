package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	authhandler "app/handlers/auth"
	channelshandler "app/handlers/channels"
	githubhandler "app/handlers/github"
	"app/handlers/pages"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", pages.Landing)

	route.Get("/login", authhandler.Options).Name("login")
	route.Post("/login", authhandler.Login).
		Middleware(middleware.ThrottlePerMinute(10).WithBucket("login"))
	route.Post("/register", authhandler.Register).
		Middleware(middleware.ThrottlePerMinute(10).WithBucket("register"))
	route.Post("/auth/resend", authhandler.Resend).
		Middleware(middleware.ThrottlePerMinute(3).WithBucket("verification-email"))
	route.Get("/auth/verify", authhandler.Verify)
	route.Get("/auth/verified", pages.Verified)
	route.Post("/logout", authhandler.Logout)

	signedIn := route.Middleware(auth.Authenticate{})
	signedIn.Get("/workspace", pages.WorkspaceIndex)
	signedIn.Get("/workspace/new", pages.NewWorkspace)
	signedIn.Get("/workspace/{workspace}", pages.Office)
	signedIn.Get("/workspace/{workspace}/boards", pages.Boards)
	signedIn.Get("/api/github/install", githubhandler.Install)
	signedIn.Get("/api/github/callback", githubhandler.Callback)
	signedIn.Get("/api/slack/install", channelshandler.SlackInstall)
	route.Get("/api/slack/oauth", channelshandler.SlackOAuth)

	BrowserAPI(route, cfg)

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
