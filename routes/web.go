package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	authhandler "app/handlers/auth"
	"app/handlers/bots"
	"app/handlers/channels"
	"app/handlers/channeltests"
	"app/handlers/chat"
	"app/handlers/departmentorders"
	"app/handlers/departments"
	githubhandler "app/handlers/github"
	"app/handlers/inboxaccessdeclines"
	"app/handlers/inboxaccessgrants"
	"app/handlers/inboxaccesshandoffs"
	"app/handlers/inboxanswers"
	"app/handlers/inboxapprovals"
	"app/handlers/inboxskips"
	"app/handlers/pages"
	"app/handlers/routineenabled"
	"app/handlers/routineruns"
	"app/handlers/routines"
	"app/handlers/sandboxarchives"
	"app/handlers/settings"
	"app/handlers/taskretries"
	"app/handlers/taskstatuses"
	"app/handlers/verification"
	"app/handlers/workspaces"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", pages.Landing)

	guest := route.Middleware(auth.RedirectIfAuthenticated{})
	guest.Get("/login", authhandler.Options).Name("login")
	guest.Post("/login", authhandler.Login).
		Middleware(middleware.ThrottlePerMinute(10).WithBucket("login"))
	guest.Post("/register", authhandler.Register).
		Middleware(middleware.ThrottlePerMinute(10).WithBucket("register"))
	route.Post("/logout", authhandler.Logout)

	account := route.Middleware(auth.Authenticate{})
	account.Get("/email/verify", verification.Notice).Name("verification.notice")
	account.Post("/email/verification-notification", verification.Resend).
		Middleware(middleware.ThrottlePerMinute(6).WithBucket("verification-resend"))
	account.Get("/email/verify/{id}/{hash}", verification.Verify).Name("verification.verify").
		Middleware(middleware.ThrottlePerMinute(6).WithBucket("verification-verify"))

	verified := route.Middleware(auth.Authenticate{}, auth.RequireVerifiedEmail{}).
		Where("workspace", routing.UUID).
		Where("department", routing.UUID).
		Where("bot", routing.UUID).
		Where("routine", routing.UUID).
		Where("task", routing.UUID).
		Where("item", routing.UUID).
		Where("sandbox", routing.UUID)
	verified.Get("/workspace", pages.WorkspaceIndex).Name("dashboard")
	verified.Get("/workspace/new", pages.NewWorkspace)
	verified.Post("/workspace", workspaces.Store)
	verified.Get("/workspace/{workspace}", pages.Office)
	verified.Get("/workspace/{workspace}/boards", pages.Boards)
	verified.Patch("/workspace/{workspace}/settings", settings.Update)
	verified.Delete("/workspace/{workspace}", settings.Destroy)
	verified.Post("/workspace/{workspace}/departments", departments.Store)
	verified.Post("/workspace/{workspace}/departments/order", departmentorders.Store)
	verified.Patch("/workspace/{workspace}/departments/{department}", departments.Update)
	verified.Delete("/workspace/{workspace}/departments/{department}", departments.Destroy)
	verified.Post("/workspace/{workspace}/bots", bots.Store)
	verified.Patch("/workspace/{workspace}/bots/{bot}", bots.Update)
	verified.Delete("/workspace/{workspace}/bots/{bot}", bots.Destroy)
	verified.Post("/workspace/{workspace}/bots/{bot}/messages/new", chat.StartThread)
	verified.Post("/workspace/{workspace}/bots/{bot}/chat", chat.Stream).
		Middleware(middleware.ThrottlePerMinute(20).WithBucket("chat"))
	verified.Post("/workspace/{workspace}/routines", routines.Store)
	verified.Patch("/workspace/{workspace}/routines/{routine}", routines.Update)
	verified.Patch("/workspace/{workspace}/routines/{routine}/enabled", routineenabled.Update)
	verified.Delete("/workspace/{workspace}/routines/{routine}", routines.Destroy)
	verified.Post("/workspace/{workspace}/routines/{routine}/run", routineruns.Store)
	verified.Patch("/workspace/{workspace}/tasks/{task}/status", taskstatuses.Update)
	verified.Post("/workspace/{workspace}/tasks/{task}/retry", taskretries.Store)
	verified.Post("/workspace/{workspace}/inbox/{item}/approval", inboxapprovals.Store)
	verified.Post("/workspace/{workspace}/inbox/{item}/answer", inboxanswers.Store)
	verified.Post("/workspace/{workspace}/inbox/{item}/skip", inboxskips.Store)
	verified.Post("/workspace/{workspace}/inbox/{item}/access/grant", inboxaccessgrants.Store)
	verified.Post("/workspace/{workspace}/inbox/{item}/access/handoff", inboxaccesshandoffs.Store)
	verified.Post("/workspace/{workspace}/inbox/{item}/access/decline", inboxaccessdeclines.Store)
	verified.Put("/workspace/{workspace}/channels/{provider}", channels.Update).
		Middleware(middleware.ThrottlePerMinute(20).WithBucket("channel-connect"))
	verified.Post("/workspace/{workspace}/channels/{provider}/test", channeltests.Store).
		Middleware(middleware.ThrottlePerMinute(20).WithBucket("channel-test"))
	verified.Delete("/workspace/{workspace}/channels/{provider}", channels.Destroy)
	verified.Put("/workspace/{workspace}/github/config", githubhandler.UpdateConfig).
		Middleware(middleware.ThrottlePerMinute(20).WithBucket("github-config"))
	verified.Delete("/workspace/{workspace}/github/config", githubhandler.DestroyConfig)
	verified.Delete("/workspace/{workspace}/github", githubhandler.Unlink)
	verified.Get("/workspace/{workspace}/sandboxes/{sandbox}/archive", sandboxarchives.Show)
	verified.Get("/api/github/install", githubhandler.Install)
	verified.Get("/api/github/callback", githubhandler.Callback)

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
