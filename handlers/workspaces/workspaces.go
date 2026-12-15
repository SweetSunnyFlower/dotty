package workspaces

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/policies"
	"app/support/api"
	"app/support/backendauth"
)

type createInput struct {
	Name     string `json:"name"`
	Icon     string `json:"icon"`
	TimeZone string `json:"timezone"`
}

func (f *createInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(60)).Label("工作空间名称"),
		rule.Field(&f.Icon, rule.Required, rule.Max(16)).Label("图标"),
		rule.Field(&f.TimeZone, rule.Max(64)).Label("时区"),
	)
}

var icons = map[string]bool{
	"🏢": true, "🏠": true, "🏰": true, "🏭": true, "🚀": true, "🌱": true,
	"🧪": true, "📚": true, "🎨": true, "🛠️": true, "☕": true, "🌙": true,
	"🦊": true, "🐝": true, "⚡": true, "🎯": true,
}

func Store(r *web.Request) *web.Response {
	input, err := r.Validate[createInput]()
	if err != nil {
		return web.Fail(err)
	}
	input.Name = strings.Join(strings.Fields(strings.TrimSpace(input.Name)), " ")
	input.Icon = strings.TrimSpace(input.Icon)
	input.TimeZone = strings.TrimSpace(input.TimeZone)
	if !icons[input.Icon] {
		return api.RequestError(r, http.StatusUnprocessableEntity, "请选择有效的图标。", "icon")
	}
	if input.TimeZone != "" {
		if _, err := time.LoadLocation(input.TimeZone); err != nil {
			return api.RequestError(r, http.StatusUnprocessableEntity, "时区无效。", "timezone")
		}
	}
	if err := auth.Authorize(r, policies.CreateWorkspace()); err != nil {
		return web.Fail(err)
	}

	var id string
	err = db.Transaction(r, func(ctx context.Context) error {
		userID := backendauth.UserID(ctx)
		if _, err := db.Exec(ctx, `select set_config('app.user_id', ?, true)`, userID); err != nil {
			return err
		}
		if input.TimeZone != "" {
			if _, err := db.Table("profiles").Upsert(ctx, []db.Values{{
				"user_id": userID, "timezone": input.TimeZone,
			}}, []string{"user_id"}, []string{"timezone"}); err != nil {
				return err
			}
		}
		created, err := db.SelectOne[string](ctx,
			`select public.create_workspace(p_name => ?, p_icon => ?)::text`,
			input.Name, input.Icon,
		)
		if err != nil {
			return err
		}
		id = created
		return nil
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && strings.Contains(pgErr.Message, "Workspace limit") {
			return api.RequestError(r, http.StatusUnprocessableEntity, "你已达到 10 个工作空间的上限。", "name")
		}
		return web.Fail(err)
	}
	actions.BroadcastWorkspaceChange(r, id, "workspaces", "created", nil, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true, "id": id}, "", "/workspace/"+id)
}
