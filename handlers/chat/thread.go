package chat

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/support/api"
	"app/support/backendauth"
)

type threadRow struct {
	ID        string                    `db:"id"`
	UIID      *string                   `db:"ui_id"`
	Role      string                    `db:"role"`
	Kind      string                    `db:"kind"`
	Parts     db.JSON[[]map[string]any] `db:"parts"`
	CreatedAt time.Time                 `db:"created_at"`
}

func Thread(r *web.Request) *web.Response {
	botID := r.PathValue("bot")
	if _, err := uuid.Parse(botID); err != nil {
		return api.Error(http.StatusNotFound, "Bot 不存在。")
	}
	rows, err := db.Select[threadRow](r,
		`select m.id::text, m.ui_id, m.role::text, m.kind, m.parts, m.created_at
		 from messages m
		 join bots b on b.id = m.bot_id
		 join workspaces w on w.id = b.workspace_id
		 where m.bot_id = cast(? as uuid) and w.owner_id = cast(? as uuid)
		 order by m.created_at desc
		 limit 200`,
		botID, backendauth.UserID(r),
	)
	if err != nil {
		return web.Fail(err)
	}
	messages := make([]map[string]any, 0, len(rows))
	for index := len(rows) - 1; index >= 0; index-- {
		row := rows[index]
		id := row.ID
		if row.UIID != nil && *row.UIID != "" {
			id = *row.UIID
		}
		parts := row.Parts.V
		metadata := map[string]any{"createdAt": row.CreatedAt}
		if row.Kind == "divider" {
			parts = []map[string]any{}
			metadata["divider"] = true
		}
		messages = append(messages, map[string]any{
			"id": id, "role": row.Role, "parts": parts, "metadata": metadata,
		})
	}
	return web.JSON(map[string]any{"ok": true, "messages": messages})
}

func StartThread(r *web.Request) *web.Response {
	botID := r.PathValue("bot")
	if _, err := uuid.Parse(botID); err != nil {
		return api.Error(http.StatusNotFound, "Bot 不存在。")
	}
	bots, err := db.Select[string](r,
		`select b.workspace_id::text
		 from bots b
		 join workspaces w on w.id = b.workspace_id
		 where b.id = cast(? as uuid) and w.owner_id = cast(? as uuid)`,
		botID, backendauth.UserID(r),
	)
	if err != nil {
		return web.Fail(err)
	}
	if len(bots) == 0 {
		return api.Error(http.StatusNotFound, "Bot 不存在，或者你没有访问权限。")
	}
	created, err := db.Select[struct {
		ID        string    `db:"id"`
		CreatedAt time.Time `db:"created_at"`
	}](r,
		`insert into messages (workspace_id, bot_id, role, kind, parts, channel)
		 values (cast(? as uuid), cast(? as uuid), 'system', 'divider', '[]'::jsonb, 'web')
		 returning id::text, created_at`,
		bots[0], botID,
	)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{
		"ok": true,
		"divider": map[string]any{
			"id": created[0].ID, "role": "system", "parts": []map[string]any{},
			"metadata": map[string]any{"createdAt": created[0].CreatedAt, "divider": true},
		},
	})
}
