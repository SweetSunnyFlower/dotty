package feature_test

import (
	"net/http"
	"testing"

	"go.laravel.com/db"
)

func TestOfficeSnapshotRequiresTrustedIdentity(t *testing.T) {
	client := newBackendClient(t)
	client.GetJSON("/api/v1/workspaces/00000000-0000-0000-0000-000000000000/office").
		AssertUnauthorized()
}

func TestCreateWorkspaceBuildsStarterOffice(t *testing.T) {
	client := newBackendClient(t)
	userID := createUser(t, client, "new-workspace@example.com")
	uri := "/api/v1/workspaces"

	workspaceID := signed(client, userID, http.MethodPost, uri).
		PostJSON(uri, map[string]any{
			"name": "新办公室", "icon": "🚀", "timezone": "Asia/Shanghai",
		}).
		AssertOK().
		JSON[map[string]any]()["id"].(string)
	season, err := db.SelectOne[string](client.Context(),
		`select season from workspaces where id = cast(? as uuid)`, workspaceID)
	if err != nil || season != "summer" {
		t.Fatalf("starter season = %q, err=%v", season, err)
	}

	departments, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from departments where workspace_id = cast(? as uuid)`,
		workspaceID,
	)
	if err != nil || departments != 4 {
		t.Fatalf("starter departments = %d, want 4 (err=%v)", departments, err)
	}
	bots, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from bots where workspace_id = cast(? as uuid)`,
		workspaceID,
	)
	if err != nil || bots != 7 {
		t.Fatalf("starter bots = %d, want 7 (err=%v)", bots, err)
	}
	timeZone, err := db.SelectOne[string](client.Context(),
		`select timezone from users where id = cast(? as uuid)`,
		userID,
	)
	if err != nil || timeZone != "Asia/Shanghai" {
		t.Fatalf("timezone = %q, err=%v", timeZone, err)
	}
}

func TestOfficeSnapshotReturnsOnlyTheOwnedWorkspace(t *testing.T) {
	client := newBackendClient(t)
	userID := createUser(t, client, "owner@example.com")
	otherUserID := createUser(t, client, "other@example.com")
	workspaceID := createWorkspace(t, client, userID, "我的办公室")
	otherWorkspaceID := createWorkspace(t, client, otherUserID, "别人的办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")
	taskID := createTask(t, client, workspaceID, botID, "查询金价", "done", "")

	if _, err := db.Exec(client.Context(),
		`update users set timezone = 'Asia/Shanghai' where id = cast(? as uuid)`,
		userID,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(client.Context(),
		`update tasks set result = cast(? as jsonb) where id = cast(? as uuid)`,
		`{"summary":"黄金价格为 680 元/克"}`, taskID,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(client.Context(),
		`insert into inbox_items (workspace_id, bot_id, task_id, kind, action, title, preview)
		 values (cast(? as uuid), cast(? as uuid), cast(? as uuid), 'approval', 'send', '发送邮件', cast(? as jsonb))`,
		workspaceID, botID, taskID, `{"text":"请确认收件人","calls":[{"tool":"send_email"}]}`,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(client.Context(),
		`insert into activities (workspace_id, bot_id, task_id, type, summary)
		 values (cast(? as uuid), cast(? as uuid), cast(? as uuid), 'run_finished', '任务已完成')`,
		workspaceID, botID, taskID,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(client.Context(),
		`insert into routines (workspace_id, bot_id, name, cron, timezone, prompt, enabled, next_run_at)
		 values (cast(? as uuid), cast(? as uuid), '早报', '0 8 * * 1-5', 'Asia/Shanghai', '汇总新闻', true, now() + interval '1 hour')`,
		workspaceID, botID,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(client.Context(),
		`insert into code_runs (workspace_id, task_id, bot_id, repo, instructions, status, pr_number, pr_url, tests)
		 values (cast(? as uuid), cast(? as uuid), cast(? as uuid), 'acme/app', 'fix bug', 'succeeded', 12, 'https://github.com/acme/app/pull/12', 'passed')`,
		workspaceID, taskID, botID,
	); err != nil {
		t.Fatal(err)
	}

	uri := "/api/v1/workspaces/" + workspaceID + "/office"
	signed(client, userID, http.MethodGet, uri).GetJSON(uri).
		AssertOK().
		AssertJSONPath("workspace.id", workspaceID).
		AssertJSONCount("workspaces", 1).
		AssertJSONPath("workspaces.0.id", workspaceID).
		AssertJSONPath("departments.0.name", "研究部").
		AssertJSONPath("bots.0.name", "研究员").
		AssertJSONPath("tasks.0.result", "黄金价格为 680 元/克").
		AssertJSONPath("tasks.0.code.prNumber", 12).
		AssertJSONPath("inbox.0.title", "发送邮件").
		AssertJSONPath("routines.0.schedule", "工作日 · 08:00").
		AssertJSONPath("activity.0.text", "任务已完成").
		AssertJSONPath("timeZone", "Asia/Shanghai")

	signed(client, otherUserID, http.MethodGet, uri).GetJSON(uri).AssertNotFound()
	if otherWorkspaceID == workspaceID {
		t.Fatal("fixtures must use different workspaces")
	}
}

func TestOfficeSnapshotRejectsTamperedSignature(t *testing.T) {
	client := newBackendClient(t)
	userID := createUser(t, client, "tamper@example.com")
	workspaceID := createWorkspace(t, client, userID, "测试办公室")
	uri := "/api/v1/workspaces/" + workspaceID + "/office"

	client.
		WithHeader("X-Dotty-User-ID", userID).
		WithHeader("X-Dotty-Timestamp", "1").
		WithHeader("X-Dotty-Signature", "invalid").
		GetJSON(uri).
		AssertUnauthorized()
}
