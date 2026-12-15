package routines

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

const maxRoutines = 50

type Input struct {
	Name     string `json:"name"`
	BotID    string `json:"botId"`
	Cron     string `json:"cron"`
	TimeZone string `json:"timezone"`
	Prompt   string `json:"prompt"`
	Enabled  bool   `json:"enabled"`
}

func (f *Input) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(80)).Label("例行任务名称"),
		rule.Field(&f.BotID, rule.Required, rule.UUID).Label("Bot"),
		rule.Field(&f.Cron, rule.Required, rule.Max(100), rule.Regex(`^\s*\S+(\s+\S+){4}\s*$`)).Label("计划"),
		rule.Field(&f.TimeZone, rule.Required, rule.Timezone, rule.Max(64)).Label("时区"),
		rule.Field(&f.Prompt, rule.Required, rule.Min(3), rule.Max(4000)).Label("任务说明"),
	)
}

func Store(r *web.Request) *web.Response {
	input, err := r.Validate[Input]()
	if err != nil {
		return web.Fail(err)
	}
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
	if !botBelongsToWorkspace(r, input.BotID, workspaceID) {
		return api.RequestError(r, http.StatusUnprocessableEntity, "这个 Bot 不属于当前工作空间。", "")
	}
	count, err := model.Query[models.Routine]().WhereEq("workspace_id", workspaceID).Count(r)
	if err != nil {
		return web.Fail(err)
	}
	if count >= maxRoutines {
		return api.RequestError(r, http.StatusUnprocessableEntity, "一个工作空间最多可以有 50 个例行任务。", "")
	}
	next, err := actions.RoutineNextRun(r, input.Enabled, input.Cron, input.TimeZone)
	if err != nil {
		return api.RequestError(r, http.StatusUnprocessableEntity, "这不是有效的计划时间。", "")
	}
	routine := models.Routine{
		WorkspaceID: workspaceID, BotID: input.BotID, Name: input.Name,
		Cron: input.Cron, Timezone: input.TimeZone, Prompt: input.Prompt,
		Enabled: input.Enabled, NextRunAt: next,
	}
	if err := model.Create(r, &routine); err != nil {
		return web.Fail(err)
	}
	actions.BroadcastWorkspaceChange(r, workspaceID, "routines", "created", &routine.BotID, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true, "id": routine.ID}, "", "")
}

func Update(r *web.Request) *web.Response {
	input, err := r.Validate[Input]()
	if err != nil {
		return web.Fail(err)
	}
	if message := validate(&input); message != "" {
		return api.RequestError(r, http.StatusUnprocessableEntity, message, "name")
	}
	workspaceID := r.PathValue("workspace")
	routineID := r.PathValue("routine")
	if _, err := actions.AuthorizeWorkspace(r, workspaceID); err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "这个例行任务已不存在。", "")
		}
		return web.Fail(err)
	}
	if !botBelongsToWorkspace(r, input.BotID, workspaceID) {
		return api.RequestError(r, http.StatusUnprocessableEntity, "这个 Bot 不属于当前工作空间。", "")
	}
	next, err := actions.RoutineNextRun(r, input.Enabled, input.Cron, input.TimeZone)
	if err != nil {
		return api.RequestError(r, http.StatusUnprocessableEntity, "这不是有效的计划时间。", "")
	}
	routine, err := model.Find[models.Routine](r, routineID)
	if err != nil || routine.WorkspaceID != workspaceID {
		if err != nil && !db.IsNotFound(err) {
			return web.Fail(err)
		}
		return api.RequestError(r, http.StatusNotFound, "这个例行任务已不存在。", "")
	}
	if err := model.Update(r, &routine, db.Values{
		"bot_id": input.BotID, "name": input.Name, "cron": input.Cron, "timezone": input.TimeZone,
		"prompt": input.Prompt, "enabled": input.Enabled, "next_run_at": next,
	}); err != nil {
		return web.Fail(err)
	}
	actions.BroadcastWorkspaceChange(r, routine.WorkspaceID, "routines", "updated", &routine.BotID, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true, "id": routineID}, "", "")
}

func Destroy(r *web.Request) *web.Response {
	routineID := r.PathValue("routine")
	routine, err := model.Find[models.Routine](r, routineID)
	if err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "这个例行任务已不存在。", "")
		}
		return web.Fail(err)
	}
	if _, err := actions.AuthorizeWorkspace(r, routine.WorkspaceID); err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "这个例行任务已不存在。", "")
		}
		return web.Fail(err)
	}
	if err := model.Delete(r, &routine); err != nil {
		return web.Fail(err)
	}
	actions.BroadcastWorkspaceChange(r, routine.WorkspaceID, "routines", "deleted", &routine.BotID, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
}

func validate(input *Input) string {
	input.Name = strings.TrimSpace(input.Name)
	input.Prompt = strings.TrimSpace(input.Prompt)
	input.Cron = strings.TrimSpace(input.Cron)
	input.TimeZone = strings.TrimSpace(input.TimeZone)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 80 {
		return "请填写例行任务名称，最多 80 个字符"
	}
	if len(strings.Fields(input.Cron)) != 5 {
		return "请使用 5 段格式：分 时 日 月 星期（例如 0 8 * * 1-5）。"
	}
	if utf8.RuneCountInString(input.Prompt) < 3 || utf8.RuneCountInString(input.Prompt) > 4000 {
		return "请说明 Bot 每次要做什么，最多 4,000 个字符"
	}
	return ""
}

func botBelongsToWorkspace(r *web.Request, botID, workspaceID string) bool {
	bot, err := model.Find[models.Bot](r, botID)
	return err == nil && bot.WorkspaceID == workspaceID
}
