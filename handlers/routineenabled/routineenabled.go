package routineenabled

import (
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/support/api"
)

type Input struct {
	Enabled *bool `json:"enabled"`
}

func (f *Input) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Enabled, rule.Required).Label("启用状态"))
}

func Update(r *web.Request) *web.Response {
	input, err := r.Validate[Input]()
	if err != nil {
		return web.Fail(err)
	}
	if input.Enabled == nil {
		return api.RequestError(r, http.StatusUnprocessableEntity, "请选择是否启用。", "enabled")
	}
	routine, err := model.FromRoute[models.Routine](r, "routine")
	if err != nil {
		return web.Fail(err)
	}
	if workspaceID := r.PathValue("workspace"); workspaceID != "" && routine.WorkspaceID != workspaceID {
		return api.RequestError(r, http.StatusNotFound, "这个例行任务已不存在。", "")
	}
	if _, err := actions.AuthorizeWorkspace(r, routine.WorkspaceID); err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "这个例行任务已不存在。", "")
		}
		return web.Fail(err)
	}
	next, err := actions.RoutineNextRun(r, *input.Enabled, routine.Cron, routine.Timezone)
	if err != nil || (*input.Enabled && next == nil) {
		return api.RequestError(r, http.StatusUnprocessableEntity, "这个计划之后不会再运行，请先修改时间。", "")
	}
	if err := model.Update(r, &routine, db.Values{"enabled": *input.Enabled, "next_run_at": next}); err != nil {
		return web.Fail(err)
	}
	actions.BroadcastWorkspaceChange(r, routine.WorkspaceID, "routines", "updated", &routine.BotID, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
}
