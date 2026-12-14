package settings

import (
	"context"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/support/api"
	"app/support/backendauth"
)

const perRunCapCents = 200

type workspaceRow struct {
	Name                  string `db:"name"`
	Icon                  string `db:"icon"`
	DailySpendCapCents    int    `db:"daily_spend_cap_cents"`
	DailyEngineeringCents int    `db:"daily_engineering_cap_cents"`
	DailyTaskCap          int    `db:"daily_task_cap"`
}

type Settings struct {
	Name                  string `json:"name"`
	Icon                  string `json:"icon"`
	DailySpendCapCents    int    `json:"dailySpendCapCents"`
	DailyEngineeringCents int    `json:"dailyEngineeringCapCents"`
	PerRunCapCents        int    `json:"perRunCapCents"`
	DailyTaskCap          int    `json:"dailyTaskCap"`
	TimeZone              string `json:"timezone"`
	Today                 Usage  `json:"today"`
}

type Usage struct {
	SpentCents       float64 `json:"spentCents"`
	EngineeringCents float64 `json:"engineeringCents"`
	Tasks            int     `json:"tasks"`
}

type UpdateInput struct {
	Name                string  `json:"name"`
	Icon                string  `json:"icon"`
	DailySpendCap       float64 `json:"dailySpendCap"`
	DailyEngineeringCap float64 `json:"dailyEngineeringCap"`
	DailyTaskCap        int     `json:"dailyTaskCap"`
	TimeZone            string  `json:"timezone"`
}

type deleteInput struct {
	ConfirmName string `json:"confirmName"`
}

func Show(r *web.Request) *web.Response {
	workspaceID := r.PathValue("workspace")
	workspaces, err := db.Select[workspaceRow](r,
		`select name, icon, daily_spend_cap_cents, daily_engineering_cap_cents, daily_task_cap
		 from workspaces
		 where id = cast(? as uuid) and owner_id = cast(? as uuid)`,
		workspaceID, backendauth.UserID(r),
	)
	if err != nil {
		return web.Fail(err)
	}
	if len(workspaces) == 0 {
		return api.Error(http.StatusNotFound, "工作空间不存在。")
	}

	workspace := workspaces[0]
	timeZone, err := loadTimeZone(r, backendauth.UserID(r))
	if err != nil {
		return web.Fail(err)
	}
	since := date.Now(r).UTC().Truncate(24 * time.Hour)

	spent, err := db.SelectOne[float64](r,
		`select coalesce(sum(cost_cents), 0)::float8 from runs
		 where workspace_id = cast(? as uuid) and created_at >= ?`,
		workspaceID, since,
	)
	if err != nil {
		return web.Fail(err)
	}
	engineering, err := db.SelectOne[float64](r,
		`select coalesce(sum(cost_cents), 0)::float8 from code_runs
		 where workspace_id = cast(? as uuid) and created_at >= ?`,
		workspaceID, since,
	)
	if err != nil {
		return web.Fail(err)
	}
	tasks, err := db.SelectOne[int](r,
		`select count(*)::int from tasks
		 where workspace_id = cast(? as uuid) and created_at >= ?`,
		workspaceID, since,
	)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{
		"ok": true,
		"settings": Settings{
			Name:                  workspace.Name,
			Icon:                  workspace.Icon,
			DailySpendCapCents:    workspace.DailySpendCapCents,
			DailyEngineeringCents: workspace.DailyEngineeringCents,
			PerRunCapCents:        perRunCapCents,
			DailyTaskCap:          workspace.DailyTaskCap,
			TimeZone:              timeZone,
			Today: Usage{
				SpentCents:       spent,
				EngineeringCents: engineering,
				Tasks:            tasks,
			},
		},
	})
}

func Update(r *web.Request) *web.Response {
	var input UpdateInput
	if err := r.BindInto(&input); err != nil {
		return web.Fail(err)
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Icon = strings.TrimSpace(input.Icon)
	input.TimeZone = strings.TrimSpace(input.TimeZone)
	if message := validate(input); message != "" {
		return api.Error(http.StatusUnprocessableEntity, message)
	}
	if _, err := time.LoadLocation(input.TimeZone); err != nil {
		return api.Error(http.StatusUnprocessableEntity, "请从列表中选择有效时区")
	}

	workspaceID := r.PathValue("workspace")
	err := db.Transaction(r, func(ctx context.Context) error {
		result, err := db.Exec(ctx,
			`update workspaces
			 set name = ?, icon = ?, daily_spend_cap_cents = ?,
			     daily_engineering_cap_cents = ?, daily_task_cap = ?
			 where id = cast(? as uuid) and owner_id = cast(? as uuid)`,
			input.Name,
			input.Icon,
			int(math.Round(input.DailySpendCap*100)),
			int(math.Round(input.DailyEngineeringCap*100)),
			input.DailyTaskCap,
			workspaceID,
			backendauth.UserID(ctx),
		)
		if err != nil {
			return err
		}
		updated, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if updated == 0 {
			return &apiError{status: http.StatusNotFound, message: "工作空间不存在。"}
		}
		_, err = db.Exec(ctx,
			`insert into profiles (user_id, timezone)
			 values (cast(? as uuid), ?)
			 on conflict (user_id) do update set timezone = excluded.timezone`,
			backendauth.UserID(ctx), input.TimeZone,
		)
		return err
	})
	if err != nil {
		if typed, ok := err.(*apiError); ok {
			return api.Error(typed.status, typed.message)
		}
		return web.Fail(err)
	}
	return api.OK()
}

func Destroy(r *web.Request) *web.Response {
	var input deleteInput
	if err := r.BindInto(&input); err != nil {
		return web.Fail(err)
	}
	workspaceID := r.PathValue("workspace")
	names, err := db.Select[string](r,
		`select name from workspaces
		 where id = cast(? as uuid) and owner_id = cast(? as uuid)`,
		workspaceID, backendauth.UserID(r),
	)
	if err != nil {
		return web.Fail(err)
	}
	if len(names) == 0 {
		return api.Error(http.StatusNotFound, "工作空间不存在。")
	}
	if strings.TrimSpace(input.ConfirmName) != names[0] {
		return api.Error(http.StatusUnprocessableEntity, "请准确输入工作空间名称后再删除。")
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		workspaceTables := []string{
			"code_runs",
			"inbox_items",
			"activity",
			"runs",
			"messages",
			"bot_notes",
			"watches",
			"routines",
			"tasks",
			"bots",
			"departments",
		}
		for _, table := range workspaceTables {
			if _, err := db.Exec(ctx,
				`delete from `+table+` where workspace_id = cast(? as uuid)`,
				workspaceID,
			); err != nil {
				return err
			}
		}
		_, err := db.Exec(ctx,
			`delete from workspaces where id = cast(? as uuid) and owner_id = cast(? as uuid)`,
			workspaceID, backendauth.UserID(ctx),
		)
		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	return api.OK()
}

func validate(input UpdateInput) string {
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 60 {
		return "请填写工作空间名称，最多 60 个字符"
	}
	if input.Icon == "" || utf8.RuneCountInString(input.Icon) > 16 {
		return "请选择图标"
	}
	if input.DailySpendCap < 0 || input.DailySpendCap > 1000 {
		return "预算不能为负数，每天最多 $1,000"
	}
	if input.DailyEngineeringCap < 0 || input.DailyEngineeringCap > 1000 {
		return "工程预算不能为负数，每天最多 $1,000"
	}
	if input.DailyTaskCap < 0 || input.DailyTaskCap > 1000 {
		return "每日任务数必须在 0 到 1,000 之间"
	}
	return ""
}

func loadTimeZone(ctx context.Context, userID string) (string, error) {
	values, err := db.Select[string](ctx,
		`select timezone from profiles where user_id = cast(? as uuid)`,
		userID,
	)
	if err != nil {
		return "", err
	}
	if len(values) == 0 || values[0] == "" {
		return "UTC", nil
	}
	return values[0], nil
}

type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string {
	return e.message
}
