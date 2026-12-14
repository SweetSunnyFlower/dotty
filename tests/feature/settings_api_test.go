package feature_test

import (
	"net/http"
	"testing"

	"go.laravel.com/db"
)

func TestWorkspaceSettingsReadUpdateAndDelete(t *testing.T) {
	client := newBackendClient(t)
	userID := createUser(t, client, "settings@example.com")
	workspaceID := createWorkspace(t, client, userID, "设置办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")
	taskID := createTask(t, client, workspaceID, botID, "测试任务", "doing", "")

	if _, err := db.Exec(client.Context(),
		`insert into runs (workspace_id, task_id, bot_id, status, cost_cents, started_at)
		 values (cast(? as uuid), cast(? as uuid), cast(? as uuid), 'completed', 125.5, now())`,
		workspaceID, taskID, botID,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(client.Context(),
		`insert into code_runs (workspace_id, task_id, bot_id, repo, instructions, status, cost_cents)
		 values (cast(? as uuid), cast(? as uuid), cast(? as uuid), 'acme/app', 'test', 'succeeded', 75.25)`,
		workspaceID, taskID, botID,
	); err != nil {
		t.Fatal(err)
	}

	uri := "/api/v1/workspaces/" + workspaceID + "/settings"
	signed(client, userID, http.MethodGet, uri).GetJSON(uri).
		AssertOK().
		AssertJSONPath("settings.name", "设置办公室").
		AssertJSONPath("settings.perRunCapCents", 200).
		AssertJSONPath("settings.today.spentCents", 125.5).
		AssertJSONPath("settings.today.engineeringCents", 75.25).
		AssertJSONPath("settings.today.tasks", 1)

	signed(client, userID, http.MethodPatch, uri).PatchJSON(uri, map[string]any{
		"name":                "新办公室",
		"icon":                "🚀",
		"dailySpendCap":       12.5,
		"dailyEngineeringCap": 20,
		"dailyTaskCap":        80,
		"timezone":            "Asia/Shanghai",
	}).AssertOK()

	var name string
	var spendCap, engineeringCap, taskCap int
	if err := db.From(client.Context()).QueryRowContext(client.Context(),
		`select name, daily_spend_cap_cents, daily_engineering_cap_cents, daily_task_cap
		 from workspaces where id = $1::uuid`, workspaceID,
	).Scan(&name, &spendCap, &engineeringCap, &taskCap); err != nil {
		t.Fatal(err)
	}
	if name != "新办公室" || spendCap != 1250 || engineeringCap != 2000 || taskCap != 80 {
		t.Fatalf("workspace was not updated: %q %d %d %d", name, spendCap, engineeringCap, taskCap)
	}
	timeZone, err := db.SelectOne[string](client.Context(),
		`select timezone from profiles where user_id = cast(? as uuid)`,
		userID,
	)
	if err != nil || timeZone != "Asia/Shanghai" {
		t.Fatalf("timezone = %q, err = %v", timeZone, err)
	}

	deleteURI := "/api/v1/workspaces/" + workspaceID
	signed(client, userID, http.MethodDelete, deleteURI).
		DeleteJSON(deleteURI, map[string]any{"confirmName": "错误名称"}).
		AssertUnprocessable()
	signed(client, userID, http.MethodDelete, deleteURI).
		DeleteJSON(deleteURI, map[string]any{"confirmName": "新办公室"}).
		AssertOK()

	count, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from workspaces where id = cast(? as uuid)`,
		workspaceID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("workspace still exists: count=%d", count)
	}
}

func TestWorkspaceSettingsAreOwnerScoped(t *testing.T) {
	client := newBackendClient(t)
	ownerID := createUser(t, client, "settings-owner@example.com")
	otherID := createUser(t, client, "settings-other@example.com")
	workspaceID := createWorkspace(t, client, ownerID, "私有设置")

	uri := "/api/v1/workspaces/" + workspaceID + "/settings"
	signed(client, otherID, http.MethodGet, uri).GetJSON(uri).AssertNotFound()
	signed(client, otherID, http.MethodPatch, uri).
		PatchJSON(uri, map[string]any{
			"name": "越权", "icon": "🏢", "dailySpendCap": 1,
			"dailyEngineeringCap": 1, "dailyTaskCap": 1, "timezone": "UTC",
		}).
		AssertNotFound()
}
