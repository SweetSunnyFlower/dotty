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
	"app/handlers/chat"
	"app/handlers/departments"
	"app/handlers/github"
	"app/handlers/health"
	"app/handlers/inbox"
	"app/handlers/monitoring"
	"app/handlers/office"
	"app/handlers/routines"
	"app/handlers/sandboxes"
	"app/handlers/settings"
	"app/handlers/tasks"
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

	secured := v1.Middleware(auth.Via[models.User](backendauth.User))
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
	secured.Post("/workspaces/{workspace}/channels/{provider}/test", channels.Test).
		Middleware(middleware.ThrottlePerMinute(20).WithBucket("channel-test"))
	secured.Delete("/workspaces/{workspace}/channels/{provider}", channels.Unlink)
	secured.Get("/workspaces/{workspace}/settings", settings.Show)
	secured.Patch("/workspaces/{workspace}/settings", settings.Update)
	secured.Delete("/workspaces/{workspace}", settings.Destroy)
	secured.Post("/workspaces/{workspace}/departments", departments.Store)
	secured.Patch("/workspaces/{workspace}/departments/{department}", departments.Update)
	secured.Post("/workspaces/{workspace}/departments/order", departments.Reorder)
	secured.Delete("/workspaces/{workspace}/departments/{department}", departments.Destroy)
	secured.Delete("/departments/{department}", departments.DestroyByID)
	secured.Post("/workspaces/{workspace}/bots", bots.Store)
	secured.Patch("/workspaces/{workspace}/bots/{bot}", bots.Update)
	secured.Delete("/workspaces/{workspace}/bots/{bot}", bots.Destroy)
	secured.Post("/workspaces/{workspace}/routines", routines.Store)
	secured.Patch("/workspaces/{workspace}/routines/{routine}", routines.Update)
	secured.Patch("/routines/{routine}/enabled", routines.UpdateEnabled)
	secured.Delete("/routines/{routine}", routines.Destroy)
	secured.Post("/routines/{routine}/run", routines.RunNow)
	secured.Get("/tasks/{task}", tasks.Show)
	secured.Get("/sandboxes/{sandbox}/archive", sandboxes.Archive)
	secured.Post("/bots/{bot}/chat", chat.Stream).
		Middleware(middleware.ThrottlePerMinute(20).WithBucket("chat"))
	secured.Get("/bots/{bot}/messages", chat.Thread)
	secured.Post("/bots/{bot}/messages/new", chat.StartThread)
	secured.Patch("/tasks/{task}/status", tasks.UpdateStatus)
	secured.Post("/tasks/{task}/retry", tasks.Retry)
	secured.Post("/inbox/{item}/approval", inbox.DecideApproval)
	secured.Post("/inbox/{item}/answer", inbox.AnswerQuestion)
	secured.Post("/inbox/{item}/skip", inbox.SkipQuestion)
	secured.Post("/inbox/{item}/access/grant", inbox.GrantAccess)
	secured.Post("/inbox/{item}/access/handoff", inbox.HandOffAccess)
	secured.Post("/inbox/{item}/access/decline", inbox.DeclineAccess)
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version})
}
