package feature_test

import (
	"net/http"
	"testing"

	"go.laravel.com/db"
)

func TestRoutineLifecycleAndScheduleValidation(t *testing.T) {
	client := newBackendClient(t)
	userID := createUser(t, client, "routine@example.com")
	workspaceID := createWorkspace(t, client, userID, "例行任务办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")
	uri := "/api/v1/workspaces/" + workspaceID + "/routines"

	signed(client, userID, http.MethodPost, uri).
		PostJSON(uri, map[string]any{
			"name": "坏计划", "botId": botID, "cron": "1 2 3 4 5 6",
			"timezone": "Asia/Shanghai", "prompt": "查询新闻", "enabled": true,
		}).
		AssertUnprocessable()

	routineID := signed(client, userID, http.MethodPost, uri).
		PostJSON(uri, map[string]any{
			"name": "新闻简报", "botId": botID, "cron": "* * * * *",
			"timezone": "Asia/Shanghai", "prompt": "汇总今天的重要新闻", "enabled": true,
		}).
		AssertOK().
		JSON[map[string]any]()["id"].(string)

	nextRun, err := db.SelectOne[bool](client.Context(),
		`select next_run_at is not null from routines where id = cast(? as uuid)`,
		routineID,
	)
	if err != nil || !nextRun {
		t.Fatalf("enabled routine must have next_run_at, err=%v", err)
	}

	enabledURI := "/api/v1/routines/" + routineID + "/enabled"
	signed(client, userID, http.MethodPatch, enabledURI).
		PatchJSON(enabledURI, map[string]any{"enabled": false}).
		AssertOK()
	nextRun, err = db.SelectOne[bool](client.Context(),
		`select next_run_at is not null from routines where id = cast(? as uuid)`,
		routineID,
	)
	if err != nil || nextRun {
		t.Fatalf("paused routine must clear next_run_at, err=%v", err)
	}
	signed(client, userID, http.MethodPatch, enabledURI).
		PatchJSON(enabledURI, map[string]any{"enabled": true}).
		AssertOK()

	updateURI := uri + "/" + routineID
	signed(client, userID, http.MethodPatch, updateURI).
		PatchJSON(updateURI, map[string]any{
			"name": "每日简报", "botId": botID, "cron": "0 8 * * 1-5",
			"timezone": "Asia/Shanghai", "prompt": "汇总今天的重要新闻", "enabled": true,
		}).
		AssertOK()

	deleteURI := "/api/v1/routines/" + routineID
	signed(client, userID, http.MethodDelete, deleteURI).DeleteJSON(deleteURI, nil).AssertOK()
	count, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from routines where id = cast(? as uuid)`,
		routineID,
	)
	if err != nil || count != 0 {
		t.Fatalf("routine still exists: count=%d err=%v", count, err)
	}
}

func TestRoutinesCannotBeManagedByAnotherUser(t *testing.T) {
	client := newBackendClient(t)
	ownerID := createUser(t, client, "routine-owner@example.com")
	otherID := createUser(t, client, "routine-other@example.com")
	workspaceID := createWorkspace(t, client, ownerID, "任务隔离")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")
	routineID, err := db.SelectOne[string](client.Context(),
		`insert into routines (workspace_id, bot_id, name, cron, timezone, prompt)
		 values (cast(? as uuid), cast(? as uuid), '私有任务', '0 8 * * *', 'UTC', '测试')
		 returning id::text`,
		workspaceID, botID,
	)
	if err != nil {
		t.Fatal(err)
	}

	enabledURI := "/api/v1/routines/" + routineID + "/enabled"
	signed(client, otherID, http.MethodPatch, enabledURI).
		PatchJSON(enabledURI, map[string]any{"enabled": true}).
		AssertNotFound()
	deleteURI := "/api/v1/routines/" + routineID
	signed(client, otherID, http.MethodDelete, deleteURI).
		DeleteJSON(deleteURI, nil).
		AssertNotFound()
}
