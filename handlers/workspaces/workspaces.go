package workspaces

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/support/api"
	"app/support/backendauth"
)

type createInput struct {
	Name     string `json:"name"`
	Icon     string `json:"icon"`
	TimeZone string `json:"timezone"`
}

var icons = map[string]bool{
	"🏢": true, "🏠": true, "🏰": true, "🏭": true, "🚀": true, "🌱": true,
	"🧪": true, "📚": true, "🎨": true, "🛠️": true, "☕": true, "🌙": true,
	"🦊": true, "🐝": true, "⚡": true, "🎯": true,
}

func Store(r *web.Request) *web.Response {
	var input createInput
	if err := r.BindInto(&input); err != nil {
		return web.Fail(err)
	}
	input.Name = strings.Join(strings.Fields(strings.TrimSpace(input.Name)), " ")
	input.Icon = strings.TrimSpace(input.Icon)
	input.TimeZone = strings.TrimSpace(input.TimeZone)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 60 {
		return api.Error(http.StatusUnprocessableEntity, "请填写工作空间名称，最多 60 个字符。")
	}
	if !icons[input.Icon] {
		return api.Error(http.StatusUnprocessableEntity, "请选择有效的图标。")
	}
	if input.TimeZone != "" {
		if len(input.TimeZone) > 64 {
			return api.Error(http.StatusUnprocessableEntity, "时区无效。")
		}
		if _, err := time.LoadLocation(input.TimeZone); err != nil {
			return api.Error(http.StatusUnprocessableEntity, "时区无效。")
		}
	}

	var id string
	err := db.Transaction(r, func(ctx context.Context) error {
		userID := backendauth.UserID(ctx)
		if _, err := db.Exec(ctx, `select set_config('app.user_id', ?, true)`, userID); err != nil {
			return err
		}
		if input.TimeZone != "" {
			if _, err := db.Exec(ctx,
				`insert into profiles (user_id, timezone)
				 values (cast(? as uuid), ?)
				 on conflict (user_id) do update set timezone = excluded.timezone`,
				userID, input.TimeZone,
			); err != nil {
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
			return api.Error(http.StatusUnprocessableEntity, "你已达到 10 个工作空间的上限。")
		}
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"ok": true, "id": id})
}
