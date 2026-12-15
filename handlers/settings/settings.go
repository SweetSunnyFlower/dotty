package settings

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"go.laravel.com/auth"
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

type UpdateInput struct {
	Name                string          `json:"name"`
	Icon                string          `json:"icon"`
	Season              string          `json:"season"`
	DailySpendCap       numeric.Decimal `json:"dailySpendCap"`
	DailyEngineeringCap numeric.Decimal `json:"dailyEngineeringCap"`
	DailyTaskCap        int             `json:"dailyTaskCap"`
	TimeZone            string          `json:"timezone"`
}

func (f *UpdateInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(60)).Label("工作空间名称"),
		rule.Field(&f.Icon, rule.Required, rule.Max(16)).Label("图标"),
		rule.Field(&f.Season, rule.Required, rule.In("spring", "summer", "autumn", "winter")).Label("季节主题"),
		rule.Field(&f.DailySpendCap, rule.Required, rule.Min(0), rule.Max(1000)).Label("费用上限"),
		rule.Field(&f.DailyEngineeringCap, rule.Required, rule.Min(0), rule.Max(1000)).Label("工程上限"),
		rule.Field(&f.DailyTaskCap, rule.Integer, rule.Between(0, 1000)).Label("任务上限"),
		rule.Field(&f.TimeZone, rule.Required, rule.Timezone, rule.Max(64)).Label("时区"),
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
	settings, err := actions.ReadWorkspaceSettings(r, workspaceID)
	if err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "工作空间不存在。", "")
		}
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"ok": true, "settings": settings})
}

func Update(r *web.Request) *web.Response {
	input, err := r.Validate[UpdateInput]()
	if err != nil {
		return web.Fail(err)
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Icon = strings.TrimSpace(input.Icon)
	input.TimeZone = strings.TrimSpace(input.TimeZone)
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
			"season":                      input.Season,
			"daily_spend_cap_cents":       decimalCents(input.DailySpendCap),
			"daily_engineering_cap_cents": decimalCents(input.DailyEngineeringCap),
			"daily_task_cap":              input.DailyTaskCap,
		}); err != nil {
			return err
		}
		user, err := model.Find[models.User](ctx, backendauth.UserID(ctx))
		if err != nil {
			return err
		}
		return model.Update(ctx, &user, db.Values{"timezone": input.TimeZone})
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
	if err := model.Delete(r, workspace); err != nil {
		return web.Fail(err)
	}
	return api.RequestSuccess(r, map[string]any{"ok": true}, "", "/workspace")
}
