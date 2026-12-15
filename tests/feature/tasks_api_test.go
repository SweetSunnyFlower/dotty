package feature_test

import (
	"net/http"
	"testing"

	"go.laravel.com/db"
)

func TestTaskThreadAndStatusUpdate(t *testing.T) {
	client := newBackendClient(t)
	userID := createUser(t, client, "tasks@example.com")
	workspaceID := createWorkspace(t, client, userID, "任务办公室")
	departmentID := createDepartment(t, client, workspaceID, "工程部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "工程师")
	rootID := createTask(t, client, workspaceID, botID, "实现功能", "doing", "")
	childID := createTask(t, client, workspaceID, botID, "补测试", "backlog", rootID)

	if _, err := db.Exec(client.Context(),
		`insert into activities (workspace_id, bot_id, task_id, type, summary)
		 values (cast(? as uuid), cast(? as uuid), cast(? as uuid), 'run_started', '开始处理')`,
		workspaceID, botID, rootID,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(client.Context(),
		`insert into messages (workspace_id, bot_id, role, parts, ui_id)
		 values (cast(? as uuid), cast(? as uuid), 'assistant', cast(? as jsonb), ?)`,
		workspaceID, botID, `[{"type":"text","text":"实现完成"}]`, "task-"+rootID+"-report",
	); err != nil {
		t.Fatal(err)
	}

	uri := "/api/v1/tasks/" + rootID
	signed(client, userID, http.MethodGet, uri).GetJSON(uri).
		AssertOK().
		AssertJSONPath("task.id", rootID).
		AssertJSONCount("subtasks", 1).
		AssertJSONPath("subtasks.0.id", childID).
		AssertJSONCount("thread", 2).
		AssertJSONPath("thread.1.kind", "report").
		AssertJSONPath("thread.1.text", "实现完成")

	statusURI := "/api/v1/tasks/" + rootID + "/status"
	request := signed(client, userID, http.MethodPatch, statusURI)
	request.PatchJSON(statusURI, map[string]any{"status": "failed"}).AssertUnprocessable()
	request.PatchJSON(statusURI, map[string]any{"status": "done"}).AssertOK()

	status, err := db.SelectOne[string](client.Context(),
		`select status::text from tasks where id = cast(? as uuid)`,
		rootID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if status != "done" {
		t.Fatalf("task status = %q, want done", status)
	}
}

func TestTaskEndpointsHideOtherWorkspaces(t *testing.T) {
	client := newBackendClient(t)
	ownerID := createUser(t, client, "task-owner@example.com")
	otherID := createUser(t, client, "task-other@example.com")
	workspaceID := createWorkspace(t, client, ownerID, "拥有者办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")
	taskID := createTask(t, client, workspaceID, botID, "私有任务", "doing", "")

	uri := "/api/v1/tasks/" + taskID
	signed(client, otherID, http.MethodGet, uri).GetJSON(uri).AssertNotFound()

	statusURI := "/api/v1/tasks/" + taskID + "/status"
	signed(client, otherID, http.MethodPatch, statusURI).
		PatchJSON(statusURI, map[string]any{"status": "done"}).
		AssertNotFound()
	retryURI := "/api/v1/tasks/" + taskID + "/retry"
	signed(client, otherID, http.MethodPost, retryURI).
		PostJSON(retryURI, map[string]any{}).
		AssertNotFound()
}

func TestManualTaskStatusChangesRespectWorkerState(t *testing.T) {
	client := newBackendClient(t)
	userID := createUser(t, client, "task-state@example.com")
	workspaceID := createWorkspace(t, client, userID, "状态办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")
	taskID := createTask(t, client, workspaceID, botID, "手动任务", "backlog", "")
	uri := "/api/v1/tasks/" + taskID + "/status"
	request := signed(client, userID, http.MethodPatch, uri)

	request.PatchJSON(uri, map[string]any{"status": "doing"}).AssertUnprocessable()
	request.PatchJSON(uri, map[string]any{"status": "waiting_on_me"}).AssertUnprocessable()
	request.PatchJSON(uri, map[string]any{"status": "done"}).AssertOK()
	status, err := db.SelectOne[string](client.Context(),
		`select status::text from tasks where id = cast(? as uuid)`, taskID)
	if err != nil || status != "done" {
		t.Fatalf("task status=%q err=%v", status, err)
	}

	request.PatchJSON(uri, map[string]any{"status": "backlog"}).AssertOK()
	status, err = db.SelectOne[string](client.Context(),
		`select status::text from tasks where id = cast(? as uuid)`, taskID)
	if err != nil || status != "backlog" {
		t.Fatalf("reopened task status=%q err=%v", status, err)
	}
	jobs, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from jobs
		 where payload::jsonb->>'job' = 'agents.run'
		   and payload::jsonb->'data'->>'taskId' = ?`, taskID)
	if err != nil || jobs != 1 {
		t.Fatalf("reopened task jobs=%d err=%v", jobs, err)
	}

	activeID := createTask(t, client, workspaceID, botID, "运行中任务", "doing", "")
	if _, err := db.Exec(client.Context(),
		`insert into runs (workspace_id, task_id, bot_id, job_id, status, started_at)
		 values (cast(? as uuid), cast(? as uuid), cast(? as uuid), gen_random_uuid()::text, 'running', now())`,
		workspaceID, activeID, botID,
	); err != nil {
		t.Fatal(err)
	}
	activeURI := "/api/v1/tasks/" + activeID + "/status"
	active := signed(client, userID, http.MethodPatch, activeURI)
	active.PatchJSON(activeURI, map[string]any{"status": "done"}).AssertStatus(http.StatusConflict)
	active.PatchJSON(activeURI, map[string]any{"status": "backlog"}).AssertStatus(http.StatusConflict)
}
