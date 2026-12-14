package routes

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/apps"
	"app/handlers/bots"
	"app/handlers/channels"
	"app/handlers/chat"
	"app/handlers/departments"
	"app/handlers/events"
	"app/handlers/github"
	"app/handlers/health"
	"app/handlers/inbox"
	"app/handlers/monitoring"
	"app/handlers/office"
	"app/handlers/routines"
	"app/handlers/settings"
	"app/handlers/tasks"
	"app/handlers/workspaces"
	"app/support/backendauth"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/version", version)
	route.Get("/metrics", monitoring.Metrics)
	route.Post("/webhooks/github", github.Webhook)
	route.Post("/webhooks/telegram", channels.TelegramWebhook).
		Middleware(middleware.ThrottlePerMinute(300).WithBucket("webhook"))
	route.Post("/webhooks/slack", channels.SlackWebhook).
		Middleware(middleware.ThrottlePerMinute(300).WithBucket("webhook"))

	v1 := route.Prefix("/v1")
	v1.Get("/health", health.Show)

	secured := v1.Middleware(backendauth.Verify{})
	registerSecured(secured)
}

func registerSecured(secured *routing.Router) {
	secured.Get("/workspaces", office.Index)
	secured.Get("/workspaces/{workspace}/apps", apps.Index)
	secured.Get("/workspaces/{workspace}/github", github.Status)
	secured.Delete("/workspaces/{workspace}/github", github.Unlink)
	secured.Post("/workspaces", workspaces.Store)
	secured.Get("/workspaces/{workspace}/office", office.Show)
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
	secured.Get("/events", events.Stream)
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version})
}
