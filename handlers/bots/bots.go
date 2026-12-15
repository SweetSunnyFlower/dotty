package bots

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"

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

var (
	hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	appKey   = regexp.MustCompile(`^(\*|[a-z0-9_-]{1,64})$`)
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

func (f *Input) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(60)).Label("Bot 名称"),
		rule.Field(&f.DepartmentID, rule.Required, rule.UUID).Label("楼层"),
		rule.Field(&f.Role, rule.Required, rule.In("head", "lead", "worker")).Label("角色"),
		rule.Field(&f.Shape, rule.Required, rule.In("sphere", "cube", "capsule", "cylinder", "cone", "diamond")).Label("头像样式"),
		rule.Field(&f.Color, rule.Required, rule.Regex(hexColor.String())).Label("头像颜色"),
		rule.Field(&f.Instructions, rule.Max(4000)).Label("职责说明"),
		rule.Field(&f.Tools, rule.Max(40), rule.Each(rule.Regex(`^[a-z0-9_.-]{1,64}$`))).Label("工具"),
		rule.Field(&f.Apps, rule.Max(50), rule.Each(rule.Regex(appKey.String()))).Label("应用"),
		rule.Field(&f.Model, rule.Required, rule.In("deepseek-chat", "deepseek-reasoner")).Label("模型"),
	)
}

func Store(r *web.Request) *web.Response {
	return save(r, "")
}

func Update(r *web.Request) *web.Response {
	return save(r, r.PathValue("bot"))
}

func save(r *web.Request, botID string) *web.Response {
	input, err := r.Validate[Input]()
	if err != nil {
		return web.Fail(err)
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Instructions = strings.TrimSpace(input.Instructions)
	if message := validate(&input); message != "" {
		return api.RequestError(r, http.StatusUnprocessableEntity, message, "name")
	}
	workspaceID := r.PathValue("workspace")
	if !validUUID(workspaceID) || (botID != "" && !validUUID(botID)) {
		return api.RequestError(r, http.StatusNotFound, "Bot 或工作空间不存在。", "")
	}
	if _, err := actions.AuthorizeWorkspace(r, workspaceID); err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "Bot 或工作空间不存在。", "")
		}
		return web.Fail(err)
	}
	if botID != "" {
		bot, err := model.Find[models.Bot](r, botID)
		if err != nil || bot.WorkspaceID != workspaceID {
			if err != nil && !db.IsNotFound(err) {
				return web.Fail(err)
			}
			return api.RequestError(r, http.StatusNotFound, "Bot 或工作空间不存在。", "")
		}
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
	err = db.Transaction(r, func(ctx context.Context) error {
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
		return fail(r, err)
	}
	operation := "created"
	if botID != "" {
		operation = "updated"
	}
	actions.BroadcastWorkspaceChange(r, workspaceID, "bots", operation, &id, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true, "id": id}, "", "")
}

func Destroy(r *web.Request) *web.Response {
	workspaceID := r.PathValue("workspace")
	botID := r.PathValue("bot")
	if !validUUID(workspaceID) || !validUUID(botID) {
		return api.RequestError(r, http.StatusNotFound, "Bot 不存在。", "")
	}
	if _, err := actions.AuthorizeWorkspace(r, workspaceID); err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "Bot 不存在。", "")
		}
		return web.Fail(err)
	}
	bot, err := model.Find[models.Bot](r, botID)
	if err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "Bot 不存在。", "")
		}
		return web.Fail(err)
	}
	if bot.WorkspaceID != workspaceID {
		return api.RequestError(r, http.StatusNotFound, "Bot 不存在。", "")
	}
	if bot.Role == "head" {
		return api.RequestError(r, http.StatusUnprocessableEntity, "总裁 Bot 不能删除。", "")
	}
	if err := model.Delete(r, &bot); err != nil {
		return fail(r, err)
	}
	actions.BroadcastWorkspaceChange(r, workspaceID, "bots", "deleted", &botID, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
}

func validate(input *Input) string {
	if strings.TrimSpace(input.Name) == "" {
		return "请填写 Bot 名称，最多 60 个字符"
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
		return api.RequestError(r, http.StatusUnprocessableEntity, message, "")
	}
	return web.Fail(err)
}
