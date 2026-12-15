package routineruns

import (
	"fmt"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/support/api"
)

func Store(r *web.Request) *web.Response {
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
	result, err := actions.StartRoutineRun(r, actions.RoutineRef{
		ID: routine.ID, WorkspaceID: routine.WorkspaceID, BotID: routine.BotID,
		Name: routine.Name, Prompt: routine.Prompt, Cron: routine.Cron, TimeZone: routine.Timezone,
	}, date.Now(r))
	if err != nil {
		return web.Fail(err)
	}
	if !result.OK {
		return api.RequestError(r, http.StatusUnprocessableEntity, fmt.Sprintf("运行失败：%s。", result.Reason), "")
	}
	return api.RequestSuccess(r, map[string]any{"ok": true, "id": result.TaskID}, "", "")
}
