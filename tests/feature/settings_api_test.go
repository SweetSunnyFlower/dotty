package feature_test

import (
	"net/http"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/actions"
)

func TestWorkspaceSettingsReadUpdateAndDelete(t *testing.T) {
	client := newBackendClient(t)
	userID := createUser(t, client, "settings@example.com")
	workspaceID := createWorkspace(t, client, userID, "设置办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")
	taskID := createTask(t, client, workspaceID, botID, "测试任务", "doing", "")

	if _, err := db.Exec(client.Context(),
		`insert into ai_usages (
		   workspace_id, kind, reference_id, idempotency_key, model,
		   input_tokens, output_tokens, cost_cents, created_at
		 ) values
		   (cast(? as uuid), 'run', ?, 'settings-test-run', 'deepseek-chat', 100, 50, 125.5, now()),
		   (cast(? as uuid), 'code', ?, 'settings-test-code', 'deepseek-chat', 0, 0, 75.25, now())`,
		workspaceID, taskID, workspaceID, taskID,
	); err != nil {
		t.Fatal(err)
	}

	uri := "/api/v1/workspaces/" + workspaceID + "/settings"
	signed(client, userID, http.MethodGet, uri).GetJSON(uri).
		AssertOK().
		AssertJSONPath("settings.name", "设置办公室").
		AssertJSONPath("settings.season", "summer").
		AssertJSONPath("settings.perRunCapCents", 200).
		AssertJSONPath("settings.today.spentCents", 125.5).
		AssertJSONPath("settings.today.engineeringCents", 75.25).
		AssertJSONPath("settings.today.tasks", 1)

	signed(client, userID, http.MethodPatch, uri).PatchJSON(uri, map[string]any{
		"name":                "新办公室",
		"icon":                "🚀",
		"season":              "winter",
		"dailySpendCap":       12.5,
		"dailyEngineeringCap": 20,
		"dailyTaskCap":        80,
		"timezone":            "Asia/Shanghai",
	}).AssertOK()

	var name, season string
	var spendCap, engineeringCap, taskCap int
	if err := db.From(client.Context()).QueryRowContext(client.Context(),
		`select name, season, daily_spend_cap_cents, daily_engineering_cap_cents, daily_task_cap
		 from workspaces where id = $1::uuid`, workspaceID,
	).Scan(&name, &season, &spendCap, &engineeringCap, &taskCap); err != nil {
		t.Fatal(err)
	}
	if name != "新办公室" || season != "winter" || spendCap != 1250 || engineeringCap != 2000 || taskCap != 80 {
		t.Fatalf("workspace was not updated: %q %q %d %d %d", name, season, spendCap, engineeringCap, taskCap)
	}
	signed(client, userID, http.MethodGet, uri).GetJSON(uri).
		AssertOK().
		AssertJSONPath("settings.season", "winter")
	officeURI := "/api/v1/workspaces/" + workspaceID + "/office"
	signed(client, userID, http.MethodGet, officeURI).GetJSON(officeURI).
		AssertOK().
		AssertJSONPath("workspace.season", "winter")
	signed(client, userID, http.MethodPatch, uri).PatchJSON(uri, map[string]any{
		"name": "新办公室", "icon": "🚀", "season": "monsoon",
		"dailySpendCap": 12.5, "dailyEngineeringCap": 20, "dailyTaskCap": 80, "timezone": "Asia/Shanghai",
	}).AssertUnprocessable()
	timeZone, err := db.SelectOne[string](client.Context(),
		`select timezone from users where id = cast(? as uuid)`,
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
			"name": "越权", "icon": "🏢", "season": "summer", "dailySpendCap": 1,
			"dailyEngineeringCap": 1, "dailyTaskCap": 1, "timezone": "UTC",
		}).
		AssertNotFound()
}

func TestDailyUsageResetsAtUserLocalMidnight(t *testing.T) {
	client := newBackendClient(t)
	userID := createUser(t, client, "timezone@example.com")
	workspaceID := createWorkspace(t, client, userID, "时区办公室")
	if _, err := db.Exec(client.Context(),
		`update users set timezone = 'Asia/Shanghai' where id = cast(? as uuid)`,
		userID,
	); err != nil {
		t.Fatal(err)
	}
	beforeMidnight := time.Date(2026, 12, 14, 15, 59, 0, 0, time.UTC)
	afterMidnight := time.Date(2026, 12, 14, 16, 1, 0, 0, time.UTC)
	if _, err := db.Exec(client.Context(),
		`insert into ai_usages (
		   workspace_id, kind, reference_id, idempotency_key, model, input_tokens, output_tokens, cost_cents, created_at
		 ) values
		   (cast(? as uuid), 'chat', 'old', 'tz-old', 'deepseek-chat', 1, 1, 300, ?),
		   (cast(? as uuid), 'run', 'new', 'tz-new', 'deepseek-chat', 1, 1, 20, ?)`,
		workspaceID, beforeMidnight, workspaceID, afterMidnight,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(client.Context(),
		`insert into tasks (workspace_id, title, created_at) values
		   (cast(? as uuid), '旧任务', ?),
		   (cast(? as uuid), '新任务', ?)`,
		workspaceID, beforeMidnight, workspaceID, afterMidnight,
	); err != nil {
		t.Fatal(err)
	}

	client.TravelTo(time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC))
	uri := "/api/v1/workspaces/" + workspaceID + "/settings"
	signed(client, userID, http.MethodGet, uri).GetJSON(uri).
		AssertOK().
		AssertJSONPath("settings.timezone", "Asia/Shanghai").
		AssertJSONPath("settings.today.spentCents", 20.0).
		AssertJSONPath("settings.today.tasks", 1)
}

func TestWorkspaceDeletionCascadesStarterBuilding(t *testing.T) {
	client := newBackendClient(t)
	userID := createUser(t, client, "starter-delete@example.com")
	workspaceID, err := actions.CreateWorkspace(client.Context(), userID, "带总控的办公室", "🚀", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if count, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from bots where workspace_id = cast(? as uuid)`, workspaceID); err != nil || count != 7 {
		t.Fatalf("starter bots=%d err=%v", count, err)
	}

	uri := "/api/v1/workspaces/" + workspaceID
	signed(client, userID, http.MethodDelete, uri).
		DeleteJSON(uri, map[string]any{"confirmName": "带总控的办公室"}).
		AssertOK()
	if count, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from workspaces where id = cast(? as uuid)`, workspaceID); err != nil || count != 0 {
		t.Fatalf("workspace count=%d err=%v", count, err)
	}
	if count, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from bots where workspace_id = cast(? as uuid)`, workspaceID); err != nil || count != 0 {
		t.Fatalf("bots after cascade=%d err=%v", count, err)
	}
}
