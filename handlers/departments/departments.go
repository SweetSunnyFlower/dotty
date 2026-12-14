package departments

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/support/api"
	"app/support/backendauth"
)

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

type Input struct {
	Name        string `json:"name"`
	Color       string `json:"color"`
	Description string `json:"description"`
	Kind        string `json:"kind"`
}

type orderInput struct {
	BottomUp []string `json:"bottomUp"`
}

type deleteInput struct {
	MoveBotsTo *string `json:"moveBotsTo"`
}

func Store(r *web.Request) *web.Response {
	var input Input
	if err := r.BindInto(&input); err != nil {
		return web.Fail(err)
	}
	if message := validate(&input); message != "" {
		return api.Error(http.StatusUnprocessableEntity, message)
	}
	workspaceID := r.PathValue("workspace")
	if !validUUID(workspaceID) {
		return api.Error(http.StatusNotFound, "工作空间不存在。")
	}
	if !ownsWorkspace(r, workspaceID) {
		return api.Error(http.StatusNotFound, "工作空间不存在。")
	}

	var id string
	err := db.Transaction(r, func(ctx context.Context) error {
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
		return fail(err)
	}
	return web.JSON(map[string]any{"ok": true, "id": id})
}

func Update(r *web.Request) *web.Response {
	var input Input
	if err := r.BindInto(&input); err != nil {
		return web.Fail(err)
	}
	if message := validate(&input); message != "" {
		return api.Error(http.StatusUnprocessableEntity, message)
	}
	workspaceID := r.PathValue("workspace")
	departmentID := r.PathValue("department")
	if !validUUID(workspaceID) || !validUUID(departmentID) {
		return api.Error(http.StatusNotFound, "这个楼层已不存在。")
	}
	updated, err := db.Select[string](r,
		`update departments d
		 set name = ?, color = ?, description = ?,
		     kind = case when d.kind = 'head' then d.kind else cast(? as department_kind) end
		 where d.id = cast(? as uuid)
		   and d.workspace_id = cast(? as uuid)
		   and exists (
		     select 1 from workspaces w
		     where w.id = d.workspace_id and w.owner_id = cast(? as uuid)
		   )
		 returning d.id::text`,
		input.Name, input.Color, input.Description, input.Kind,
		departmentID, workspaceID, backendauth.UserID(r),
	)
	if err != nil {
		return fail(err)
	}
	if len(updated) == 0 {
		return api.Error(http.StatusNotFound, "这个楼层已不存在。")
	}
	return web.JSON(map[string]any{"ok": true, "id": departmentID})
}

func Reorder(r *web.Request) *web.Response {
	var input orderInput
	if err := r.BindInto(&input); err != nil {
		return web.Fail(err)
	}
	if len(input.BottomUp) > 20 {
		return api.Error(http.StatusUnprocessableEntity, "楼层顺序无效。")
	}
	for _, id := range input.BottomUp {
		if !validUUID(id) {
			return api.Error(http.StatusUnprocessableEntity, "楼层顺序无效。")
		}
	}
	workspaceID := r.PathValue("workspace")
	if !validUUID(workspaceID) || !ownsWorkspace(r, workspaceID) {
		return api.Error(http.StatusNotFound, "工作空间不存在。")
	}
	err := db.Transaction(r, func(ctx context.Context) error {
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
		return fail(err)
	}
	return api.OK()
}

func Destroy(r *web.Request) *web.Response {
	workspaceID := r.PathValue("workspace")
	departmentID := r.PathValue("department")
	if !validUUID(workspaceID) || !validUUID(departmentID) || !ownsDepartment(r, workspaceID, departmentID) {
		return api.Error(http.StatusNotFound, "楼层不存在。")
	}
	return destroy(r, workspaceID, departmentID)
}

func DestroyByID(r *web.Request) *web.Response {
	departmentID := r.PathValue("department")
	if !validUUID(departmentID) {
		return api.Error(http.StatusNotFound, "楼层不存在。")
	}
	workspaces, err := db.Select[string](r,
		`select d.workspace_id::text
		 from departments d
		 join workspaces w on w.id = d.workspace_id
		 where d.id = cast(? as uuid) and w.owner_id = cast(? as uuid)`,
		departmentID, backendauth.UserID(r),
	)
	if err != nil {
		return web.Fail(err)
	}
	if len(workspaces) == 0 {
		return api.Error(http.StatusNotFound, "楼层不存在。")
	}
	return destroy(r, workspaces[0], departmentID)
}

func destroy(r *web.Request, workspaceID, departmentID string) *web.Response {
	var input deleteInput
	if err := r.BindInto(&input); err != nil {
		return web.Fail(err)
	}
	var moveTo any
	if input.MoveBotsTo != nil && strings.TrimSpace(*input.MoveBotsTo) != "" {
		if !validUUID(*input.MoveBotsTo) {
			return api.Error(http.StatusUnprocessableEntity, "请选择 Bot 要移动到的楼层。")
		}
		moveTo = *input.MoveBotsTo
	}
	err := db.Transaction(r, func(ctx context.Context) error {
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
		return fail(err)
	}
	return api.OK()
}

func validate(input *Input) string {
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 40 {
		return "请填写楼层名称，最多 40 个字符"
	}
	if !hexColor.MatchString(input.Color) {
		return "请选择颜色"
	}
	if utf8.RuneCountInString(input.Description) > 280 {
		return "楼层说明不能超过 280 个字符"
	}
	if !map[string]bool{"custom": true, "assistant": true, "research": true, "engineering": true}[input.Kind] {
		return "楼层类型无效"
	}
	return ""
}

func ownsWorkspace(r *web.Request, workspaceID string) bool {
	rows, err := db.Select[int](r,
		`select 1 from workspaces where id = cast(? as uuid) and owner_id = cast(? as uuid)`,
		workspaceID, backendauth.UserID(r),
	)
	return err == nil && len(rows) > 0
}

func ownsDepartment(r *web.Request, workspaceID, departmentID string) bool {
	rows, err := db.Select[int](r,
		`select 1 from departments d
		 join workspaces w on w.id = d.workspace_id
		 where d.id = cast(? as uuid) and d.workspace_id = cast(? as uuid)
		   and w.owner_id = cast(? as uuid)`,
		departmentID, workspaceID, backendauth.UserID(r),
	)
	return err == nil && len(rows) > 0
}

func validUUID(value string) bool {
	_, err := uuid.Parse(value)
	return err == nil
}

func fail(err error) *web.Response {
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
		return api.Error(http.StatusUnprocessableEntity, message)
	}
	return web.Fail(err)
}
