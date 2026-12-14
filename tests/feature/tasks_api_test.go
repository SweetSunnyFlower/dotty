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
		`insert into activity (workspace_id, bot_id, task_id, type, summary)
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
}
