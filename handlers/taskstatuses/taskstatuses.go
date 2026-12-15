package taskstatuses

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/policies"
	"app/support/api"
)

type Input struct {
	Status string `json:"status"`
}

func (f *Input) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Status, rule.Required, rule.In("backlog", "doing", "waiting_on_me", "done")),
	)
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[Input]()
	if err != nil {
		return web.Fail(err)
	}
	if form.Status == "doing" || form.Status == "waiting_on_me" {
		return api.RequestError(r, http.StatusUnprocessableEntity, "“进行中”和“待我处理”由 Bot 和审批流程自动维护。", "")
	}
	task, err := model.FromRoute[models.Task](r, "task")
	if err != nil {
		return web.Fail(err)
	}
	workspace, err := actions.WorkspaceByID(r, task.WorkspaceID)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, policies.ManageWorkspace(workspace)); err != nil {
		return api.RequestError(r, http.StatusNotFound, "任务不存在，或者你没有访问权限。", "")
	}
	current := task.Status
	active, err := model.Query[models.Run]().
		WhereEq("task_id", task.ID).
		WhereIn("status", []string{"queued", "running", "waiting"}).
		Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	if active {
		return api.RequestError(r, http.StatusConflict, "任务仍在处理中，请等待 Bot 完成或使用重试操作。", "")
	}

	switch form.Status {
	case "done":
		if current == "done" {
			return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
		}
		if current == "waiting_on_me" {
			return api.RequestError(r, http.StatusConflict, "请先在“待我处理”中处理审批或问题。", "")
		}
		if err := model.Update(r, &task, db.Values{"status": "done"}); err != nil {
			return web.Fail(err)
		}
		actions.BroadcastWorkspaceChange(r, task.WorkspaceID, "tasks", "updated", task.AssigneeBotID, &task.ID)
		return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
	case "backlog":
		if current == "backlog" {
			return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
		}
		if current == "waiting_on_me" {
			return api.RequestError(r, http.StatusConflict, "请先在“待我处理”中处理审批或问题。", "")
		}
		ok, err := actions.RetryTask(r, task.ID)
		if err != nil {
			return api.RequestError(r, http.StatusUnprocessableEntity, err.Error(), "")
		}
		if !ok {
			return api.RequestError(r, http.StatusServiceUnavailable, "后台任务队列尚未启用。", "")
		}
		return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
	default:
		return api.RequestError(r, http.StatusUnprocessableEntity, "任务状态无效。", "")
	}
}
