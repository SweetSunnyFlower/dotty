package events

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/services"
	"app/support/api"
	"app/support/backendauth"
)

type change struct {
	Table       string  `json:"table"`
	Operation   string  `json:"op"`
	WorkspaceID string  `json:"workspaceId"`
	BotID       *string `json:"botId,omitempty"`
	TaskID      *string `json:"taskId,omitempty"`
}

func Stream(r *web.Request) *web.Response {
	workspaceID := r.URL.Query().Get("workspace")
	if _, err := uuid.Parse(workspaceID); err != nil {
		return api.Error(http.StatusBadRequest, "工作空间不存在。")
	}
	owned, err := db.Select[int](r,
		`select 1 from workspaces where id = cast(? as uuid) and owner_id = cast(? as uuid)`,
		workspaceID, backendauth.UserID(r),
	)
	if err != nil {
		return web.Fail(err)
	}
	if len(owned) == 0 {
		return api.Error(http.StatusNotFound, "工作空间不存在。")
	}

	databaseURL := services.From(r).DatabaseURL
	if databaseURL == "" {
		return api.Error(http.StatusServiceUnavailable, "实时事件需要 DATABASE_URL。")
	}

	return web.StreamEvents(func(send func(web.Event) error) error {
		conn, err := pgx.Connect(r, databaseURL)
		if err != nil {
			return err
		}
		defer conn.Close(context.Background())

		if _, err := conn.Exec(r, "listen dotty_events"); err != nil {
			return err
		}
		if err := send(web.Event{Name: "ready", Data: map[string]string{"workspaceId": workspaceID}}); err != nil {
			return err
		}

		streamContext, cancel := context.WithCancel(r)
		defer cancel()
		notifications := make(chan *pgconn.Notification)
		readErrors := make(chan error, 1)
		go func() {
			for {
				notification, err := conn.WaitForNotification(streamContext)
				if err != nil {
					readErrors <- err
					return
				}
				select {
				case notifications <- notification:
				case <-streamContext.Done():
					return
				}
			}
		}()

		heartbeat := time.NewTicker(15 * time.Second)
		defer heartbeat.Stop()

		for {
			select {
			case <-r.Done():
				return nil
			case err := <-readErrors:
				if r.Err() != nil {
					return nil
				}
				return err
			case notification := <-notifications:
				var payload change
				if err := json.Unmarshal([]byte(notification.Payload), &payload); err != nil {
					continue
				}
				if payload.WorkspaceID != workspaceID {
					continue
				}
				if err := send(web.Event{Name: "change", Data: payload}); err != nil {
					return err
				}
			case <-heartbeat.C:
				if err := send(web.Event{Name: "heartbeat", Data: date.Now(r).Unix()}); err != nil {
					return err
				}
			}
		}
	})
}
