package pages

import (
	"errors"
	"net/http"
	"net/url"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/handlers/apps"
	"app/handlers/channels"
	"app/handlers/chat"
	"app/handlers/github"
	"app/handlers/office"
	"app/handlers/settings"
	"app/handlers/tasks"
	"app/models"
)

func Landing(r *web.Request) *web.Response {
	return inertia.Render("Landing", inertia.Props{
		"signedIn": models.CurrentUser(r) != nil,
	})
}

func WorkspaceIndex(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if user == nil {
		return web.Redirect("/login")
	}
	workspaces, err := office.ListWorkspaces(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	if len(workspaces) == 0 {
		return web.Redirect("/workspace/new")
	}
	target := workspaces[0].ID
	if cookie, err := r.Cookie("dotty_last_ws"); err == nil {
		for _, workspace := range workspaces {
			if workspace.ID == cookie.Value {
				target = workspace.ID
				break
			}
		}
	}
	return web.Redirect("/workspace/" + target)
}

func NewWorkspace(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if user == nil {
		return web.Redirect("/login")
	}
	workspaces, err := office.ListWorkspaces(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	props := inertia.Props{"firstTime": len(workspaces) == 0}
	if len(workspaces) > 0 {
		props["cancelHref"] = "/workspace/" + workspaces[0].ID
	}
	return inertia.Render("Workspace/New", props)
}

type officeQuery struct {
	Task     string `json:"task"`
	Bot      string `json:"bot"`
	Settings string `json:"settings"`
}

func Office(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if user == nil {
		return web.Redirect("/login")
	}
	workspaceID := r.PathValue("workspace")
	snapshot, found, err := office.SnapshotFor(r, user.ID, workspaceID)
	if err != nil {
		return web.Fail(err)
	}
	if !found {
		return web.Abort(http.StatusNotFound)
	}
	query, err := r.Query[officeQuery]()
	if err != nil {
		return web.Fail(err)
	}
	props := inertia.Props{
		"snapshot": snapshot,
	}
	connectedApps, err := apps.List(r, workspaceID)
	if err != nil {
		return web.Fail(err)
	}
	props["connectedApps"] = connectedApps

	if query.Task != "" {
		detail, err := tasks.LoadDetail(r, query.Task)
		if err == nil {
			props["taskDetail"] = detail
		} else if db.IsNotFound(err) || isDenied(err) {
			props["taskDetail"] = map[string]any{"ok": false, "error": "任务不存在，或者你没有访问权限。"}
		} else {
			return web.Fail(err)
		}
	}
	if query.Bot != "" {
		bot, err := model.Find[models.Bot](r, query.Bot)
		if err != nil {
			if !db.IsNotFound(err) {
				return web.Fail(err)
			}
		} else if bot.WorkspaceID == workspaceID {
			messages, err := chat.LoadThread(r, query.Bot)
			if err != nil {
				return web.Fail(err)
			}
			props["thread"] = map[string]any{"botId": query.Bot, "messages": messages}
		}
	}
	if query.Settings != "" {
		workspaceSettings, err := settings.Read(r, workspaceID)
		if err != nil {
			return web.Fail(err)
		}
		channelStatus, err := channels.ReadStatus(r, workspaceID, user.ID)
		if err != nil {
			return web.Fail(err)
		}
		githubStatus, err := github.ReadStatus(r, workspaceID, user.ID)
		if err != nil {
			return web.Fail(err)
		}
		props["workspaceSettings"] = workspaceSettings
		props["channels"] = channelStatus
		props["github"] = githubStatus
	}
	return inertia.Render("Office", props)
}

func isDenied(err error) bool {
	_, denied := errors.AsType[*auth.Denial](err)
	return denied
}

func Boards(r *web.Request) *web.Response {
	return web.Redirect("/workspace/" + url.PathEscape(r.PathValue("workspace")) + "?board=1")
}
