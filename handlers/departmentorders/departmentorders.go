package departmentorders

import (
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/support/api"
)

type Input struct {
	BottomUp []string `json:"bottomUp"`
}

func (f *Input) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.BottomUp, rule.Max(20), rule.Each(rule.UUID)).Label("楼层顺序"),
	)
}

func Store(r *web.Request) *web.Response {
	input, err := r.Validate[Input]()
	if err != nil {
		return web.Fail(err)
	}
	workspaceID := r.PathValue("workspace")
	if _, err := actions.AuthorizeWorkspace(r, workspaceID); err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "工作空间不存在。", "")
		}
		return web.Fail(err)
	}
	if err := actions.ReorderDepartments(r, workspaceID, input.BottomUp); err != nil {
		if status, message, ok := actions.Failure(err); ok {
			return api.RequestError(r, status, message, "")
		}
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "工作空间不存在。", "")
		}
		return web.Fail(err)
	}
	actions.BroadcastWorkspaceChange(r, workspaceID, "departments", "reordered", nil, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
}
