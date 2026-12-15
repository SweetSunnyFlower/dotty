package routes

import (
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/apps"
	"app/handlers/bots"
	"app/handlers/channels"
	"app/handlers/channeltests"
	"app/handlers/chat"
	"app/handlers/departmentorders"
	"app/handlers/departments"
	"app/handlers/github"
	"app/handlers/health"
	"app/handlers/inboxaccessdeclines"
	"app/handlers/inboxaccessgrants"
	"app/handlers/inboxaccesshandoffs"
	"app/handlers/inboxanswers"
	"app/handlers/inboxapprovals"
	"app/handlers/inboxskips"
	"app/handlers/monitoring"
	"app/handlers/office"
	"app/handlers/routineenabled"
	"app/handlers/routineruns"
	"app/handlers/routines"
	"app/handlers/sandboxarchives"
	"app/handlers/settings"
	"app/handlers/taskretries"
	"app/handlers/tasks"
	"app/handlers/taskstatuses"
	"app/handlers/workspaces"
	"app/models"
	"app/support/backendauth"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/version", version)
	route.Get("/metrics", monitoring.Metrics)
	route.Post("/webhooks/github", github.Webhook)

	v1 := route.Prefix("/v1")
	v1.Get("/health", health.Show)

	secured := v1.Middleware(auth.Via[models.User](backendauth.User)).
		Where("workspace", routing.UUID).
		Where("department", routing.UUID).
		Where("bot", routing.UUID).
		Where("routine", routing.UUID).
		Where("task", routing.UUID).
		Where("item", routing.UUID).
		Where("sandbox", routing.UUID)
	registerSecured(secured)
}

func registerSecured(secured *routing.Router) {
	secured.Get("/workspaces", office.Index)
	secured.Get("/workspaces/{workspace}/apps", apps.Index)
	secured.Get("/workspaces/{workspace}/github", github.Status)
	secured.Delete("/workspaces/{workspace}/github", github.Unlink)
	secured.Put("/workspaces/{workspace}/github/config", github.UpdateConfig).
		Middleware(middleware.ThrottlePerMinute(20).WithBucket("github-config"))
	secured.Delete("/workspaces/{workspace}/github/config", github.DestroyConfig)
	secured.Post("/workspaces", workspaces.Store)
	secured.Get("/workspaces/{workspace}/office", office.Show)
	secured.Get("/workspaces/{workspace}/channels", channels.Index)
	secured.Put("/workspaces/{workspace}/channels/{provider}", channels.Update).
		Middleware(middleware.ThrottlePerMinute(20).WithBucket("channel-connect"))
	secured.Post("/workspaces/{workspace}/channels/{provider}/test", channeltests.Store).
		Middleware(middleware.ThrottlePerMinute(20).WithBucket("channel-test"))
	secured.Delete("/workspaces/{workspace}/channels/{provider}", channels.Destroy)
	secured.Get("/workspaces/{workspace}/settings", settings.Show)
	secured.Patch("/workspaces/{workspace}/settings", settings.Update)
	secured.Delete("/workspaces/{workspace}", settings.Destroy)
	secured.Post("/workspaces/{workspace}/departments", departments.Store)
	secured.Patch("/workspaces/{workspace}/departments/{department}", departments.Update)
	secured.Post("/workspaces/{workspace}/departments/order", departmentorders.Store)
	secured.Delete("/workspaces/{workspace}/departments/{department}", departments.Destroy)
	secured.Post("/workspaces/{workspace}/bots", bots.Store)
	secured.Patch("/workspaces/{workspace}/bots/{bot}", bots.Update)
	secured.Delete("/workspaces/{workspace}/bots/{bot}", bots.Destroy)
	secured.Post("/workspaces/{workspace}/routines", routines.Store)
	secured.Patch("/workspaces/{workspace}/routines/{routine}", routines.Update)
	secured.Patch("/routines/{routine}/enabled", routineenabled.Update)
	secured.Delete("/routines/{routine}", routines.Destroy)
	secured.Post("/routines/{routine}/run", routineruns.Store)
	secured.Get("/tasks/{task}", tasks.Show)
	secured.Get("/sandboxes/{sandbox}/archive", sandboxarchives.Show)
	secured.Post("/bots/{bot}/chat", chat.Stream).
		Middleware(middleware.ThrottlePerMinute(20).WithBucket("chat"))
	secured.Get("/bots/{bot}/messages", chat.Thread)
	secured.Post("/bots/{bot}/messages/new", chat.StartThread)
	secured.Patch("/tasks/{task}/status", taskstatuses.Update)
	secured.Post("/tasks/{task}/retry", taskretries.Store)
	secured.Post("/inbox/{item}/approval", inboxapprovals.Store)
	secured.Post("/inbox/{item}/answer", inboxanswers.Store)
	secured.Post("/inbox/{item}/skip", inboxskips.Store)
	secured.Post("/inbox/{item}/access/grant", inboxaccessgrants.Store)
	secured.Post("/inbox/{item}/access/handoff", inboxaccesshandoffs.Store)
	secured.Post("/inbox/{item}/access/decline", inboxaccessdeclines.Store)
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version})
}
