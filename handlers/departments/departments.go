package departments

import (
	"net/http"
	"strings"
	"unicode/utf8"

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
	Name        string `json:"name"`
	Color       string `json:"color"`
	Description string `json:"description"`
	Kind        string `json:"kind"`
}

func (f *Input) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(40)).Label("楼层名称"),
		rule.Field(&f.Color, rule.Required, rule.Regex(`^#[0-9a-fA-F]{6}$`)).Label("颜色"),
		rule.Field(&f.Description, rule.Max(280)).Label("楼层说明"),
		rule.Field(&f.Kind, rule.Required, rule.In("custom", "assistant", "research", "engineering")).Label("楼层类型"),
	)
}

type deleteInput struct {
	MoveBotsTo *string `json:"moveBotsTo"`
}

func (f *deleteInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.MoveBotsTo, rule.UUID).Label("Bot 移动目标楼层"))
}

func Store(r *web.Request) *web.Response {
	input, err := r.Validate[Input]()
	if err != nil {
		return web.Fail(err)
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
	if message := validate(&input); message != "" {
		return api.RequestError(r, http.StatusUnprocessableEntity, message, "name")
	}
	workspaceID := r.PathValue("workspace")
	if _, err := actions.AuthorizeWorkspace(r, workspaceID); err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "工作空间不存在。", "")
		}
		return web.Fail(err)
	}
	department, err := actions.CreateDepartment(r, workspaceID, input.Name, input.Color, input.Description, input.Kind)
	if err != nil {
		return fail(r, err, "工作空间不存在。")
	}
	actions.BroadcastWorkspaceChange(r, workspaceID, "departments", "created", nil, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true, "id": department.ID}, "", "")
}

func Update(r *web.Request) *web.Response {
	input, err := r.Validate[Input]()
	if err != nil {
		return web.Fail(err)
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
	if message := validate(&input); message != "" {
		return api.RequestError(r, http.StatusUnprocessableEntity, message, "name")
	}
	workspaceID := r.PathValue("workspace")
	if _, err := actions.AuthorizeWorkspace(r, workspaceID); err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "这个楼层已不存在。", "")
		}
		return web.Fail(err)
	}
	department, err := model.Find[models.Department](r, r.PathValue("department"))
	if err != nil || department.WorkspaceID != workspaceID {
		if err != nil && !db.IsNotFound(err) {
			return web.Fail(err)
		}
		return api.RequestError(r, http.StatusNotFound, "这个楼层已不存在。", "")
	}
	values := db.Values{"name": input.Name, "color": input.Color, "description": input.Description}
	if department.Kind != "head" {
		values["kind"] = input.Kind
	}
	if err := model.Update(r, &department, values); err != nil {
		return web.Fail(err)
	}
	actions.BroadcastWorkspaceChange(r, workspaceID, "departments", "updated", nil, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true, "id": department.ID}, "", "")
}

func Destroy(r *web.Request) *web.Response {
	workspaceID := r.PathValue("workspace")
	if _, err := actions.AuthorizeWorkspace(r, workspaceID); err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "楼层不存在。", "")
		}
		return web.Fail(err)
	}
	return destroy(r, workspaceID, r.PathValue("department"))
}

func destroy(r *web.Request, workspaceID, departmentID string) *web.Response {
	input, err := r.Validate[deleteInput]()
	if err != nil {
		return web.Fail(err)
	}
	if err := actions.DeleteDepartment(r, workspaceID, departmentID, input.MoveBotsTo); err != nil {
		return fail(r, err, "楼层不存在。")
	}
	actions.BroadcastWorkspaceChange(r, workspaceID, "departments", "deleted", nil, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
}

func validate(input *Input) string {
	if strings.TrimSpace(input.Name) == "" || utf8.RuneCountInString(input.Name) > 40 {
		return "请填写楼层名称，最多 40 个字符"
	}
	return ""
}

func fail(r *web.Request, err error, notFound string) *web.Response {
	if db.IsNotFound(err) {
		return api.RequestError(r, http.StatusNotFound, notFound, "")
	}
	if status, message, ok := actions.Failure(err); ok {
		return api.RequestError(r, status, message, "")
	}
	return web.Fail(err)
}
