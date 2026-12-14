package routines

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/robfig/cron/v3"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/actions"
	"app/support/api"
	"app/support/backendauth"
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

type enabledInput struct {
	Enabled *bool `json:"enabled"`
}

type routineRow struct {
	ID          string `db:"id"`
	WorkspaceID string `db:"workspace_id"`
	Cron        string `db:"cron"`
	TimeZone    string `db:"timezone"`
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
	if !validUUID(workspaceID) || !ownsWorkspace(r, workspaceID) {
		return api.Error(http.StatusNotFound, "工作空间不存在。")
	}
	if !botBelongsToWorkspace(r, input.BotID, workspaceID) {
		return api.Error(http.StatusUnprocessableEntity, "这个 Bot 不属于当前工作空间。")
	}
	count, err := db.SelectOne[int](r,
		`select count(*)::int from routines where workspace_id = cast(? as uuid)`,
		workspaceID,
	)
	if err != nil {
		return web.Fail(err)
	}
	if count >= maxRoutines {
		return api.Error(http.StatusUnprocessableEntity, "一个工作空间最多可以有 50 个例行任务。")
	}
	next, err := nextRun(r, input.Enabled, input.Cron, input.TimeZone)
	if err != nil {
		return api.Error(http.StatusUnprocessableEntity, "这不是有效的计划时间。")
	}
	id, err := db.SelectOne[string](r,
		`insert into routines (workspace_id, bot_id, name, cron, timezone, prompt, enabled, next_run_at)
		 values (cast(? as uuid), cast(? as uuid), ?, ?, ?, ?, ?, ?)
		 returning id::text`,
		workspaceID, input.BotID, input.Name, input.Cron, input.TimeZone, input.Prompt, input.Enabled, next,
	)
	if err != nil {
		return web.Fail(err)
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
	routineID := r.PathValue("routine")
	if !validUUID(workspaceID) || !validUUID(routineID) {
		return api.Error(http.StatusNotFound, "这个例行任务已不存在。")
	}
	if !ownsWorkspace(r, workspaceID) || !botBelongsToWorkspace(r, input.BotID, workspaceID) {
		return api.Error(http.StatusUnprocessableEntity, "这个 Bot 不属于当前工作空间。")
	}
	next, err := nextRun(r, input.Enabled, input.Cron, input.TimeZone)
	if err != nil {
		return api.Error(http.StatusUnprocessableEntity, "这不是有效的计划时间。")
	}
	rows, err := db.Select[string](r,
		`update routines r
		 set bot_id = cast(? as uuid), name = ?, cron = ?, timezone = ?,
		     prompt = ?, enabled = ?, next_run_at = ?
		 where r.id = cast(? as uuid)
		   and r.workspace_id = cast(? as uuid)
		   and exists (
		     select 1 from workspaces w
		     where w.id = r.workspace_id and w.owner_id = cast(? as uuid)
		   )
		 returning r.id::text`,
		input.BotID, input.Name, input.Cron, input.TimeZone, input.Prompt,
		input.Enabled, next, routineID, workspaceID, backendauth.UserID(r),
	)
	if err != nil {
		return web.Fail(err)
	}
	if len(rows) == 0 {
		return api.Error(http.StatusNotFound, "这个例行任务已不存在。")
	}
	return web.JSON(map[string]any{"ok": true, "id": routineID})
}

func UpdateEnabled(r *web.Request) *web.Response {
	var input enabledInput
	if err := r.BindInto(&input); err != nil {
		return web.Fail(err)
	}
	if input.Enabled == nil {
		return api.Error(http.StatusUnprocessableEntity, "请选择是否启用。")
	}
	routineID := r.PathValue("routine")
	rows, err := db.Select[routineRow](r,
		`select r.id::text, r.workspace_id::text, r.cron, r.timezone
		 from routines r
		 join workspaces w on w.id = r.workspace_id
		 where r.id = cast(? as uuid) and w.owner_id = cast(? as uuid)`,
		routineID, backendauth.UserID(r),
	)
	if err != nil {
		return web.Fail(err)
	}
	if len(rows) == 0 {
		return api.Error(http.StatusNotFound, "这个例行任务已不存在。")
	}
	next, err := nextRun(r, *input.Enabled, rows[0].Cron, rows[0].TimeZone)
	if err != nil {
		return api.Error(http.StatusUnprocessableEntity, "这个计划之后不会再运行，请先修改时间。")
	}
	if *input.Enabled && next == nil {
		return api.Error(http.StatusUnprocessableEntity, "这个计划之后不会再运行，请先修改时间。")
	}
	_, err = db.Exec(r,
		`update routines set enabled = ?, next_run_at = ? where id = cast(? as uuid)`,
		*input.Enabled, next, routineID,
	)
	if err != nil {
		return web.Fail(err)
	}
	return api.OK()
}

func Destroy(r *web.Request) *web.Response {
	result, err := db.Exec(r,
		`delete from routines r
		 where r.id = cast(? as uuid)
		   and exists (
		     select 1 from workspaces w
		     where w.id = r.workspace_id and w.owner_id = cast(? as uuid)
		   )`,
		r.PathValue("routine"), backendauth.UserID(r),
	)
	if err != nil {
		return web.Fail(err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return web.Fail(err)
	}
	if deleted == 0 {
		return api.Error(http.StatusNotFound, "这个例行任务已不存在。")
	}
	return api.OK()
}

func RunNow(r *web.Request) *web.Response {
	routineID := r.PathValue("routine")
	rows, err := db.Select[struct {
		ID          string `db:"id"`
		WorkspaceID string `db:"workspace_id"`
		BotID       string `db:"bot_id"`
		Name        string `db:"name"`
		Prompt      string `db:"prompt"`
		Cron        string `db:"cron"`
		TimeZone    string `db:"timezone"`
	}](r,
		`select r.id::text, r.workspace_id::text, r.bot_id::text, r.name, r.prompt, r.cron, r.timezone
		 from routines r
		 join workspaces w on w.id = r.workspace_id
		 where r.id = cast(? as uuid) and w.owner_id = cast(? as uuid)`,
		routineID, backendauth.UserID(r),
	)
	if err != nil {
		return web.Fail(err)
	}
	if len(rows) == 0 {
		return api.Error(http.StatusNotFound, "这个例行任务已不存在。")
	}
	row := rows[0]
	now := date.Now(r)
	result, err := actions.StartRoutineRun(r, actions.RoutineRef{
		ID: row.ID, WorkspaceID: row.WorkspaceID, BotID: row.BotID,
		Name: row.Name, Prompt: row.Prompt, Cron: row.Cron, TimeZone: row.TimeZone,
	}, now, fmt.Sprintf("now-%d", now.UnixNano()))
	if err != nil {
		return web.Fail(err)
	}
	if !result.OK {
		return api.Error(http.StatusUnprocessableEntity, fmt.Sprintf("运行失败：%s。", result.Reason))
	}
	return web.JSON(map[string]any{"ok": true, "id": result.TaskID})
}

func validate(input *Input) string {
	input.Name = strings.TrimSpace(input.Name)
	input.Prompt = strings.TrimSpace(input.Prompt)
	input.Cron = strings.TrimSpace(input.Cron)
	input.TimeZone = strings.TrimSpace(input.TimeZone)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 80 {
		return "请填写例行任务名称，最多 80 个字符"
	}
	if !validUUID(input.BotID) {
		return "请选择 Bot"
	}
	if len(strings.Fields(input.Cron)) != 5 {
		return "请使用 5 段格式：分 时 日 月 星期（例如 0 8 * * 1-5）。"
	}
	if input.TimeZone == "" || len(input.TimeZone) > 64 {
		return "请从列表中选择有效时区"
	}
	if _, err := time.LoadLocation(input.TimeZone); err != nil {
		return "请从列表中选择有效时区"
	}
	if utf8.RuneCountInString(input.Prompt) < 3 || utf8.RuneCountInString(input.Prompt) > 4000 {
		return "请说明 Bot 每次要做什么，最多 4,000 个字符"
	}
	return ""
}

func nextRun(ctx context.Context, enabled bool, expression, timeZone string) (*time.Time, error) {
	if !enabled {
		return nil, nil
	}
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	schedule, err := parser.Parse("CRON_TZ=" + timeZone + " " + expression)
	if err != nil {
		return nil, err
	}
	location, err := time.LoadLocation(timeZone)
	if err != nil {
		return nil, err
	}
	next := schedule.Next(date.Now(ctx).In(location))
	return &next, nil
}

func ownsWorkspace(r *web.Request, workspaceID string) bool {
	rows, err := db.Select[int](r,
		`select 1 from workspaces where id = cast(? as uuid) and owner_id = cast(? as uuid)`,
		workspaceID, backendauth.UserID(r),
	)
	return err == nil && len(rows) > 0
}

func botBelongsToWorkspace(r *web.Request, botID, workspaceID string) bool {
	rows, err := db.Select[int](r,
		`select 1 from bots where id = cast(? as uuid) and workspace_id = cast(? as uuid)`,
		botID, workspaceID,
	)
	return err == nil && len(rows) > 0
}

func validUUID(value string) bool {
	_, err := uuid.Parse(value)
	return err == nil
}
