package bots

import (
	"net/http"
	"regexp"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/support/api"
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
	return save(r, nil)
}

func Update(r *web.Request) *web.Response {
	id := r.PathValue("bot")
	return save(r, &id)
}

func save(r *web.Request, botID *string) *web.Response {
	input, err := r.Validate[Input]()
	if err != nil {
		return web.Fail(err)
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Instructions = strings.TrimSpace(input.Instructions)
	if input.Name == "" {
		return api.RequestError(r, http.StatusUnprocessableEntity, "请填写 Bot 名称，最多 60 个字符", "name")
	}
	workspaceID := r.PathValue("workspace")
	if _, err := actions.AuthorizeWorkspace(r, workspaceID); err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "Bot 或工作空间不存在。", "")
		}
		return web.Fail(err)
	}
	if input.Apps == nil {
		input.Apps = []string{}
	}
	if input.Tools == nil {
		input.Tools = []string{}
	}
	id, err := actions.SaveBot(r, workspaceID, botID, actions.BotInput{
		Name: input.Name, DepartmentID: input.DepartmentID, Role: input.Role,
		Shape: input.Shape, Color: input.Color, Instructions: input.Instructions,
		Tools: input.Tools, Apps: input.Apps, Model: input.Model,
	})
	if err != nil {
		if status, message, ok := actions.Failure(err); ok {
			return api.RequestError(r, status, message, "")
		}
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "Bot 或工作空间不存在。", "")
		}
		return web.Fail(err)
	}
	operation := "created"
	if botID != nil {
		operation = "updated"
	}
	actions.BroadcastWorkspaceChange(r, workspaceID, "bots", operation, &id, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true, "id": id}, "", "")
}

func Destroy(r *web.Request) *web.Response {
	workspaceID := r.PathValue("workspace")
	botID := r.PathValue("bot")
	if _, err := actions.AuthorizeWorkspace(r, workspaceID); err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "Bot 不存在。", "")
		}
		return web.Fail(err)
	}
	if err := actions.DeleteBot(r, workspaceID, botID); err != nil {
		if status, message, ok := actions.Failure(err); ok {
			return api.RequestError(r, status, message, "")
		}
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "Bot 不存在。", "")
		}
		return web.Fail(err)
	}
	actions.BroadcastWorkspaceChange(r, workspaceID, "bots", "deleted", &botID, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
}
