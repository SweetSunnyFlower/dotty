package settings

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/numeric"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/policies"
	"app/support/api"
	"app/support/backendauth"
)

const perRunCapCents = 200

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
	Name                string          `json:"name"`
	Icon                string          `json:"icon"`
	DailySpendCap       numeric.Decimal `json:"dailySpendCap"`
	DailyEngineeringCap numeric.Decimal `json:"dailyEngineeringCap"`
	DailyTaskCap        int             `json:"dailyTaskCap"`
	TimeZone            string          `json:"timezone"`
}

func (f *UpdateInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(60)).Label("工作空间名称"),
		rule.Field(&f.Icon, rule.Required, rule.Max(16)).Label("图标"),
		rule.Field(&f.DailySpendCap, rule.Required, rule.Min(0), rule.Max(1000)).Label("费用上限"),
		rule.Field(&f.DailyEngineeringCap, rule.Required, rule.Min(0), rule.Max(1000)).Label("工程上限"),
		rule.Field(&f.DailyTaskCap, rule.Integer, rule.Between(0, 1000)).Label("任务上限"),
		rule.Field(&f.TimeZone, rule.Required, rule.Max(64)).Label("时区"),
	)
}

type deleteInput struct {
	ConfirmName string `json:"confirmName"`
}

func (f *deleteInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.ConfirmName, rule.Required, rule.Max(60)).Label("确认名称"))
}

func Show(r *web.Request) *web.Response {
	workspaceID := r.PathValue("workspace")
	settings, err := Read(r, workspaceID)
	if err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "工作空间不存在。", "")
		}
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"ok": true, "settings": settings})
}

func Read(ctx context.Context, workspaceID string) (Settings, error) {
	workspace, err := actions.WorkspaceByID(ctx, workspaceID)
	if err != nil {
		return Settings{}, err
	}
	if err := auth.Authorize(ctx, policies.ViewWorkspace(workspace)); err != nil {
		return Settings{}, err
	}
	usage, err := actions.DailyUsageForWorkspace(ctx, workspaceID, date.Now(ctx))
	if err != nil {
		return Settings{}, err
	}
	return Settings{
		Name:                  workspace.Name,
		Icon:                  workspace.Icon,
		DailySpendCapCents:    workspace.DailySpendCapCents,
		DailyEngineeringCents: workspace.DailyEngineeringCapCents,
		PerRunCapCents:        perRunCapCents,
		DailyTaskCap:          workspace.DailyTaskCap,
		TimeZone:              usage.TimeZone,
		Today: Usage{
			SpentCents:       usage.SpentCents,
			EngineeringCents: usage.EngineeringCents,
			Tasks:            usage.Tasks,
		},
	}, nil
}

func Update(r *web.Request) *web.Response {
	input, err := r.Validate[UpdateInput]()
	if err != nil {
		return web.Fail(err)
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Icon = strings.TrimSpace(input.Icon)
	input.TimeZone = strings.TrimSpace(input.TimeZone)
	if _, err := time.LoadLocation(input.TimeZone); err != nil {
		return api.RequestError(r, http.StatusUnprocessableEntity, "请从列表中选择有效时区", "timezone")
	}

	workspaceID := r.PathValue("workspace")
	workspace, err := actions.WorkspaceByID(r, workspaceID)
	if err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "工作空间不存在。", "")
		}
		return web.Fail(err)
	}
	if err := auth.Authorize(r, policies.ManageWorkspace(workspace)); err != nil {
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := model.Update(ctx, workspace, db.Values{
			"name":                        input.Name,
			"icon":                        input.Icon,
			"daily_spend_cap_cents":       decimalCents(input.DailySpendCap),
			"daily_engineering_cap_cents": decimalCents(input.DailyEngineeringCap),
			"daily_task_cap":              input.DailyTaskCap,
		}); err != nil {
			return err
		}
		_, err = db.Table("profiles").Upsert(ctx, []db.Values{{
			"user_id": backendauth.UserID(ctx), "timezone": input.TimeZone,
		}}, []string{"user_id"}, []string{"timezone"})
		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	actions.BroadcastWorkspaceChange(r, workspaceID, "workspaces", "updated", nil, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
}

func decimalCents(value numeric.Decimal) int {
	cents, _ := strconv.Atoi(value.Mul(numeric.FromInt(100)).Round(0).String())
	return cents
}

func Destroy(r *web.Request) *web.Response {
	input, err := r.Validate[deleteInput]()
	if err != nil {
		return web.Fail(err)
	}
	workspaceID := r.PathValue("workspace")
	workspace, err := actions.WorkspaceByID(r, workspaceID)
	if err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "工作空间不存在。", "")
		}
		return web.Fail(err)
	}
	if err := auth.Authorize(r, policies.DeleteWorkspace(workspace)); err != nil {
		return web.Fail(err)
	}
	if strings.TrimSpace(input.ConfirmName) != workspace.Name {
		return api.RequestError(r, http.StatusUnprocessableEntity, "请准确输入工作空间名称后再删除。", "confirmName")
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		// Bots and departments are removed by the workspaces cascade after rows that
		// reference them are gone; deleting the Head bot manually would trip its guard.
		deletes := []func() error{
			func() error { return deleteWorkspaceRows[models.CodeRun](ctx, workspaceID) },
			func() error { return deleteWorkspaceRows[models.InboxItem](ctx, workspaceID) },
			func() error { return deleteWorkspaceRows[models.Activity](ctx, workspaceID) },
			func() error { return deleteWorkspaceRows[models.Run](ctx, workspaceID) },
			func() error { return deleteWorkspaceRows[models.Message](ctx, workspaceID) },
			func() error { return deleteWorkspaceRows[models.BotNote](ctx, workspaceID) },
			func() error { return deleteWorkspaceRows[models.Watch](ctx, workspaceID) },
			func() error { return deleteWorkspaceRows[models.Routine](ctx, workspaceID) },
			func() error { return deleteWorkspaceRows[models.Task](ctx, workspaceID) },
		}
		for _, deleteRows := range deletes {
			if err := deleteRows(); err != nil {
				return err
			}
		}
		if err := model.Delete(ctx, workspace); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return web.Fail(err)
	}
	return api.RequestSuccess(r, map[string]any{"ok": true}, "", "/workspace")
}

func deleteWorkspaceRows[T any](ctx context.Context, workspaceID string) error {
	_, err := model.Query[T]().WhereEq("workspace_id", workspaceID).Delete(ctx)
	return err
}
