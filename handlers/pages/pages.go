package pages

import (
	"encoding/json"
	"net/http"
	"net/url"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/handlers/office"
	"app/models"
)

func Landing(r *web.Request) *web.Response {
	return inertia.Render("Landing", inertia.Props{
		"signedIn": models.CurrentUser(r) != nil,
	})
}

func WorkspaceIndex(r *web.Request) *web.Response {
	response := office.Index(r)
	if response.Status >= 400 {
		return response
	}
	var workspaces []office.Workspace
	if err := json.Unmarshal(response.Body, &workspaces); err != nil {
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
	response := office.Index(r)
	if response.Status >= 400 {
		return response
	}
	var workspaces []office.Workspace
	if err := json.Unmarshal(response.Body, &workspaces); err != nil {
		return web.Fail(err)
	}
	props := inertia.Props{"firstTime": len(workspaces) == 0}
	if len(workspaces) > 0 {
		props["cancelHref"] = "/workspace/" + workspaces[0].ID
	}
	return inertia.Render("Workspace/New", props)
}

func Office(r *web.Request) *web.Response {
	response := office.Show(r)
	if response.Status == http.StatusNotFound {
		return web.Abort(http.StatusNotFound)
	}
	if response.Status >= 400 {
		return web.Abort(response.Status)
	}
	var snapshot office.Snapshot
	if err := json.Unmarshal(response.Body, &snapshot); err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	props := inertia.Props{"snapshot": snapshot}
	if user != nil {
		props["user"] = map[string]any{"id": user.ID, "name": user.Name, "email": user.Email}
	}
	return inertia.Render("Office", props)
}

func Boards(r *web.Request) *web.Response {
	return web.Redirect("/workspace/" + url.PathEscape(r.PathValue("workspace")) + "?board=1")
}

func Verified(r *web.Request) *web.Response {
	return inertia.Render("Auth/Verified", inertia.Props{})
}
