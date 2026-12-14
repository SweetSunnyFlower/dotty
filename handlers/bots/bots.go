package bots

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

var (
	hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	appKey   = regexp.MustCompile(`^(\*|[a-z0-9_-]{1,64})$`)
	shapes   = map[string]bool{
		"sphere":   true,
		"cube":     true,
		"capsule":  true,
		"cylinder": true,
		"cone":     true,
		"diamond":  true,
	}
	roles = map[string]bool{"head": true, "lead": true, "worker": true}
)

type Input struct {
	Name         string   `json:"name"`
	DepartmentID string   `json:"departmentId"`
	Role         string   `json:"role"`
	Shape        string   `json:"shape"`
	Color        string   `json:"color"`
	Instructions string   `json:"instructions"`
	Tools        []string `json:"tools"`
	Apps         []string `json:"apps"`
	Model        string   `json:"model"`
}

func Store(r *web.Request) *web.Response {
	return save(r, "")
}

func Update(r *web.Request) *web.Response {
	return save(r, r.PathValue("bot"))
}

func save(r *web.Request, botID string) *web.Response {
	var input Input
	if err := r.BindInto(&input); err != nil {
		return web.Fail(err)
	}
	if message := validate(&input); message != "" {
		return api.Error(http.StatusUnprocessableEntity, message)
	}
	workspaceID := r.PathValue("workspace")
	if !validUUID(workspaceID) || (botID != "" && !validUUID(botID)) {
		return api.Error(http.StatusNotFound, "Bot 或工作空间不存在。")
	}
	if !ownsWorkspace(r, workspaceID) {
		return api.Error(http.StatusNotFound, "Bot 或工作空间不存在。")
	}

	var botArg any
	if botID != "" {
		botArg = botID
	}
	if input.Apps == nil {
		input.Apps = []string{}
	}
	if input.Tools == nil {
		input.Tools = []string{}
	}
	avatar := map[string]string{
		"shape": input.Shape,
		"color": strings.ToLower(input.Color),
	}

	var id string
	err := db.Transaction(r, func(ctx context.Context) error {
		if _, err := db.Exec(ctx, `select set_config('app.user_id', ?, true)`, backendauth.UserID(ctx)); err != nil {
			return err
		}
		saved, err := db.SelectOne[string](ctx,
			`select public.save_bot(
			   p_workspace_id => cast(? as uuid),
			   p_bot_id => cast(? as uuid),
			   p_department_id => cast(? as uuid),
			   p_role => cast(? as bot_role),
			   p_name => ?,
			   p_instructions => ?,
			   p_tool_keys => ?,
			   p_avatar => cast(? as jsonb),
			   p_model => ?,
			   p_app_keys => ?
			 )::text`,
			workspaceID,
			botArg,
			input.DepartmentID,
			input.Role,
			input.Name,
			input.Instructions,
			input.Tools,
			db.NewJSON(avatar),
			input.Model,
			input.Apps,
		)
		if err != nil {
			return err
		}
		id = saved
		return nil
	})
	if err != nil {
		return fail(err)
	}
	return web.JSON(map[string]any{"ok": true, "id": id})
}

func Destroy(r *web.Request) *web.Response {
	workspaceID := r.PathValue("workspace")
	botID := r.PathValue("bot")
	if !validUUID(workspaceID) || !validUUID(botID) {
		return api.Error(http.StatusNotFound, "Bot 不存在。")
	}
	result, err := db.Exec(r,
		`delete from bots b
		 where b.id = cast(? as uuid)
		   and b.workspace_id = cast(? as uuid)
		   and b.role <> 'head'
		   and exists (
		     select 1 from workspaces w
		     where w.id = b.workspace_id and w.owner_id = cast(? as uuid)
		   )`,
		botID, workspaceID, backendauth.UserID(r),
	)
	if err != nil {
		return fail(err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return web.Fail(err)
	}
	if deleted == 0 {
		return api.Error(http.StatusUnprocessableEntity, "总裁 Bot 不能删除。")
	}
	return api.OK()
}

func validate(input *Input) string {
	input.Name = strings.TrimSpace(input.Name)
	input.Instructions = strings.TrimSpace(input.Instructions)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 60 {
		return "请填写 Bot 名称，最多 60 个字符"
	}
	if !validUUID(input.DepartmentID) {
		return "请选择楼层"
	}
	if !roles[input.Role] {
		return "Bot 角色无效"
	}
	if !shapes[input.Shape] || !hexColor.MatchString(input.Color) {
		return "请选择头像样式和颜色"
	}
	if utf8.RuneCountInString(input.Instructions) > 4000 {
		return "职责说明不能超过 4,000 个字符"
	}
	if len(input.Tools) > 40 {
		return "工具数量不能超过 40 个"
	}
	if len(input.Apps) > 50 {
		return "应用数量不能超过 50 个"
	}
	for _, key := range input.Apps {
		if !appKey.MatchString(key) {
			return "未知应用"
		}
	}
	if input.Model != "deepseek-chat" && input.Model != "deepseek-reasoner" {
		return "请选择有效的模型"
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

func validUUID(value string) bool {
	_, err := uuid.Parse(value)
	return err == nil
}

func fail(err error) *web.Response {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		message := pgErr.Message
		switch {
		case strings.Contains(message, "exactly one Head bot"):
			message = "一个工作空间只能有一个总裁 Bot。"
		case strings.Contains(message, "Head bot must sit"):
			message = "总裁 Bot 必须位于总裁办公室。"
		case strings.Contains(message, "Head bot's role"):
			message = "总裁 Bot 的角色不能修改。"
		case strings.Contains(message, "Head bot can't be deleted"):
			message = "总裁 Bot 不能删除。"
		case strings.Contains(message, "Bot not found"):
			message = "这个 Bot 已不存在。"
		}
		return api.Error(http.StatusUnprocessableEntity, message)
	}
	return web.Fail(err)
}
