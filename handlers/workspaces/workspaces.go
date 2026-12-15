package workspaces

import (
	"net/http"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/policies"
	"app/support/api"
)

type createInput struct {
	Name     string `json:"name"`
	Icon     string `json:"icon"`
	TimeZone string `json:"timezone"`
}

func (f *createInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(60)).Label("工作空间名称"),
		rule.Field(&f.Icon, rule.Required, rule.Max(16)).Label("图标"),
		rule.Field(&f.TimeZone, rule.Max(64), rule.When(f.TimeZone != "", rule.Timezone)).Label("时区"),
	)
}

var icons = map[string]bool{
	"🏢": true, "🏠": true, "🏰": true, "🏭": true, "🚀": true, "🌱": true,
	"🧪": true, "📚": true, "🎨": true, "🛠️": true, "☕": true, "🌙": true,
	"🦊": true, "🐝": true, "⚡": true, "🎯": true,
}

func Store(r *web.Request) *web.Response {
	input, err := r.Validate[createInput]()
	if err != nil {
		return web.Fail(err)
	}
	input.Name = strings.Join(strings.Fields(strings.TrimSpace(input.Name)), " ")
	input.Icon = strings.TrimSpace(input.Icon)
	input.TimeZone = strings.TrimSpace(input.TimeZone)
	if !icons[input.Icon] {
		return api.RequestError(r, http.StatusUnprocessableEntity, "请选择有效的图标。", "icon")
	}
	if err := auth.Authorize(r, policies.CreateWorkspace()); err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if user == nil {
		return web.Abort(http.StatusUnauthorized)
	}
	id, err := actions.CreateWorkspace(r, user.ID, input.Name, input.Icon, input.TimeZone)
	if err != nil {
		if status, message, ok := actions.Failure(err); ok {
			return api.RequestError(r, status, message, "name")
		}
		return web.Fail(err)
	}
	actions.BroadcastWorkspaceChange(r, id, "workspaces", "created", nil, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true, "id": id}, "", "/workspace/"+id)
}
