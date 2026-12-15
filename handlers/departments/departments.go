package departments

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/support/api"
	"app/support/backendauth"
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

type orderInput struct {
	BottomUp []string `json:"bottomUp"`
}

func (f *orderInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.BottomUp, rule.Max(20), rule.Each(rule.UUID)).Label("楼层顺序"),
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

	var id string
	err = db.Transaction(r, func(ctx context.Context) error {
		if _, err := db.Exec(ctx, `select set_config('app.user_id', ?, true)`, backendauth.UserID(ctx)); err != nil {
			return err
		}
		created, err := db.SelectOne[string](ctx,
			`select public.create_department(
			   p_workspace_id => cast(? as uuid),
			   p_name => ?,
			   p_color => ?,
			   p_description => ?,
			   p_kind => cast(? as department_kind)
			 )::text`,
			workspaceID, input.Name, input.Color, input.Description, input.Kind,
		)
		if err != nil {
			return err
		}
		id = created
		return nil
	})
	if err != nil {
		return fail(r, err)
	}
	actions.BroadcastWorkspaceChange(r, workspaceID, "departments", "created", nil, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true, "id": id}, "", "")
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
	departmentID := r.PathValue("department")
	if !validUUID(workspaceID) || !validUUID(departmentID) {
		return api.RequestError(r, http.StatusNotFound, "这个楼层已不存在。", "")
	}
	if _, err := actions.AuthorizeWorkspace(r, workspaceID); err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "这个楼层已不存在。", "")
		}
		return web.Fail(err)
	}
	department, err := model.Find[models.Department](r, departmentID)
	if err != nil {
		return fail(r, err)
	}
	if department.WorkspaceID != workspaceID {
		return api.RequestError(r, http.StatusNotFound, "这个楼层已不存在。", "")
	}
	values := db.Values{"name": input.Name, "color": input.Color, "description": input.Description}
	if department.Kind != "head" {
		values["kind"] = input.Kind
	}
	if err := model.Update(r, &department, values); err != nil {
		return fail(r, err)
	}
	actions.BroadcastWorkspaceChange(r, workspaceID, "departments", "updated", nil, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true, "id": departmentID}, "", "")
}

func Reorder(r *web.Request) *web.Response {
	input, err := r.Validate[orderInput]()
	if err != nil {
		return web.Fail(err)
	}
	if len(input.BottomUp) > 20 {
		return api.RequestError(r, http.StatusUnprocessableEntity, "楼层顺序无效。", "")
	}
	for _, id := range input.BottomUp {
		if !validUUID(id) {
			return api.RequestError(r, http.StatusUnprocessableEntity, "楼层顺序无效。", "")
		}
	}
	workspaceID := r.PathValue("workspace")
	if _, err := actions.AuthorizeWorkspace(r, workspaceID); err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "工作空间不存在。", "")
		}
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if _, err := db.Exec(ctx, `select set_config('app.user_id', ?, true)`, backendauth.UserID(ctx)); err != nil {
			return err
		}
		_, err := db.Exec(ctx,
			`select public.reorder_departments(p_workspace_id => cast(? as uuid), p_bottom_up => ?)`,
			workspaceID, input.BottomUp,
		)
		return err
	})
	if err != nil {
		return fail(r, err)
	}
	actions.BroadcastWorkspaceChange(r, workspaceID, "departments", "reordered", nil, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
}

func Destroy(r *web.Request) *web.Response {
	workspaceID := r.PathValue("workspace")
	departmentID := r.PathValue("department")
	if !validUUID(workspaceID) || !validUUID(departmentID) {
		return api.RequestError(r, http.StatusNotFound, "楼层不存在。", "")
	}
	if _, err := actions.AuthorizeWorkspace(r, workspaceID); err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "楼层不存在。", "")
		}
		return web.Fail(err)
	}
	department, err := model.Find[models.Department](r, departmentID)
	if err != nil || department.WorkspaceID != workspaceID {
		if err != nil && !db.IsNotFound(err) {
			return web.Fail(err)
		}
		return api.RequestError(r, http.StatusNotFound, "楼层不存在。", "")
	}
	return destroy(r, workspaceID, departmentID)
}

func DestroyByID(r *web.Request) *web.Response {
	departmentID := r.PathValue("department")
	if !validUUID(departmentID) {
		return api.RequestError(r, http.StatusNotFound, "楼层不存在。", "")
	}
	department, err := model.Find[models.Department](r, departmentID)
	if err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "楼层不存在。", "")
		}
		return web.Fail(err)
	}
	if _, err := actions.AuthorizeWorkspace(r, department.WorkspaceID); err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "楼层不存在。", "")
		}
		return web.Fail(err)
	}
	if department.WorkspaceID == "" {
		return api.RequestError(r, http.StatusNotFound, "楼层不存在。", "")
	}
	return destroy(r, department.WorkspaceID, departmentID)
}

func destroy(r *web.Request, workspaceID, departmentID string) *web.Response {
	input, err := r.Validate[deleteInput]()
	if err != nil {
		return web.Fail(err)
	}
	var moveTo any
	if input.MoveBotsTo != nil && strings.TrimSpace(*input.MoveBotsTo) != "" {
		if !validUUID(*input.MoveBotsTo) {
			return api.RequestError(r, http.StatusUnprocessableEntity, "请选择 Bot 要移动到的楼层。", "")
		}
		moveTo = *input.MoveBotsTo
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if _, err := db.Exec(ctx, `select set_config('app.user_id', ?, true)`, backendauth.UserID(ctx)); err != nil {
			return err
		}
		_, err := db.Exec(ctx,
			`select public.delete_department(p_department_id => cast(? as uuid), p_move_bots_to => cast(? as uuid))`,
			departmentID, moveTo,
		)
		return err
	})
	if err != nil {
		return fail(r, err)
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

func validUUID(value string) bool {
	_, err := uuid.Parse(value)
	return err == nil
}

func fail(r *web.Request, err error) *web.Response {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		message := pgErr.Message
		switch {
		case strings.Contains(message, "Head office floor can't be deleted"):
			message = "总裁办公室楼层不能删除。"
		case strings.Contains(message, "Head office"):
			message = "总裁办公室必须保持在最顶层。"
		case strings.Contains(message, "The new order"):
			message = "楼层顺序无效，请刷新后重试。"
		case strings.Contains(message, "Pick another floor"):
			message = "请选择当前工作空间内的其他楼层。"
		}
		return api.RequestError(r, http.StatusUnprocessableEntity, message, "")
	}
	return web.Fail(err)
}
