package feature_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"

	"app/actions"
	"app/support/queue"
)

func TestBotWorkerRunsToolLoopAndPersistsReport(t *testing.T) {
	fake := newFakeDeepSeek(t, func(call int, body map[string]any) (int, []string) {
		if call == 1 {
			return http.StatusOK, sseToolCall("call_child", "create_task",
				`{"title":"子任务","details":"由后台 worker 创建"}`)
		}
		return http.StatusOK, sseText("根任务已经完成。", "stop", 22, 9)
	})
	client := newAgentClient(t, fake.Server.URL)
	ensureTestQueue(t, client)
	userID := createUser(t, client, "worker@example.com")
	workspaceID := createWorkspace(t, client, userID, "后台办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")
	taskID := createTask(t, client, workspaceID, botID, "根任务", "backlog", "")

	job := queue.Job{
		ID: uuid.NewString(), Name: "bot-run",
		Data:       db.NewJSON(map[string]any{"taskId": taskID}),
		RetryLimit: 2, RetryDelay: 5, RetryBackoff: true,
	}
	output, retryErr := actions.ProcessBotJob(client.Context(), job)
	if retryErr != nil {
		t.Fatal(retryErr)
	}
	if got, _ := output.(map[string]any)["status"]; got != "done" {
		t.Fatalf("job output = %#v", output)
	}

	root, err := db.SelectOne[struct {
		Status string                  `db:"status"`
		Result db.JSON[map[string]any] `db:"result"`
	}](client.Context(),
		`select status::text, result from tasks where id = cast(? as uuid)`, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if root.Status != "done" || root.Result.V["summary"] != "根任务已经完成。" {
		t.Fatalf("root task = %#v", root)
	}

	child, err := db.SelectOne[struct {
		ParentID string `db:"parent_task_id"`
	}](client.Context(),
		`select parent_task_id::text from tasks
		 where workspace_id = cast(? as uuid) and title = '子任务'`,
		workspaceID,
	)
	if err != nil || child.ParentID != taskID {
		t.Fatalf("child parent=%q err=%v", child.ParentID, err)
	}

	run, err := db.SelectOne[struct {
		Status string  `db:"status"`
		Steps  int     `db:"steps"`
		JobID  *string `db:"job_id"`
	}](client.Context(),
		`select status::text, steps, job_id from runs where task_id = cast(? as uuid)`,
		taskID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "completed" || run.Steps != 2 || run.JobID == nil || *run.JobID != job.ID {
		t.Fatalf("run = %#v", run)
	}

	report, err := db.SelectOne[struct {
		UIID string `db:"ui_id"`
	}](client.Context(),
		`select ui_id from messages
		 where bot_id = cast(? as uuid) and role = 'assistant'
		   and ui_id like ?`,
		botID, "task-"+taskID+"-%",
	)
	if err != nil || !strings.HasPrefix(report.UIID, "task-"+taskID+"-") {
		t.Fatalf("report ui_id=%q err=%v", report.UIID, err)
	}
}

func TestBotWorkerReturnsRetryableDeepSeekFailure(t *testing.T) {
	fake := newFakeDeepSeek(t, func(call int, body map[string]any) (int, []string) {
		return http.StatusInternalServerError, nil
	})
	client := newAgentClient(t, fake.Server.URL)
	userID := createUser(t, client, "worker-fail@example.com")
	workspaceID := createWorkspace(t, client, userID, "失败办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")
	taskID := createTask(t, client, workspaceID, botID, "会失败的任务", "backlog", "")

	job := queue.Job{
		ID: uuid.NewString(), Name: "bot-run",
		Data:       db.NewJSON(map[string]any{"taskId": taskID}),
		RetryLimit: 2, RetryDelay: 5, RetryBackoff: true,
	}
	_, retryErr := actions.ProcessBotJob(client.Context(), job)
	if retryErr == nil {
		t.Fatal("expected a retryable error")
	}
	status, err := db.SelectOne[string](client.Context(),
		`select status::text from tasks where id = cast(? as uuid)`, taskID)
	if err != nil || status != "failed" {
		t.Fatalf("task status=%q err=%v", status, err)
	}
	runStatus, err := db.SelectOne[string](client.Context(),
		`select status::text from runs where task_id = cast(? as uuid)`, taskID)
	if err != nil || runStatus != "failed" {
		t.Fatalf("run status=%q err=%v", runStatus, err)
	}
	if len(fake.Bodies) != 3 {
		t.Fatalf("DeepSeek attempts=%d, want 3", len(fake.Bodies))
	}
}

func TestAskUserPausesWorkerUntilInboxAnswer(t *testing.T) {
	fake := newFakeDeepSeek(t, func(call int, body map[string]any) (int, []string) {
		if call == 1 {
			return http.StatusOK, sseToolCall("call_ask", "ask_user",
				`{"question":"请选择方案？","context":"A 较快，B 更完整"}`)
		}
		return http.StatusOK, sseText("已按照你的选择继续。", "stop", 24, 8)
	})
	client := newAgentClient(t, fake.Server.URL)
	userID := createUser(t, client, "worker-ask@example.com")
	workspaceID := createWorkspace(t, client, userID, "问答办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")
	taskID := createTask(t, client, workspaceID, botID, "需要选择的任务", "backlog", "")

	job := queue.Job{
		ID: uuid.NewString(), Name: "bot-run",
		Data:       db.NewJSON(map[string]any{"taskId": taskID}),
		RetryLimit: 2, RetryDelay: 5, RetryBackoff: true,
	}
	resultCh := make(chan error, 1)
	go func() {
		_, err := actions.ProcessBotJob(client.Context(), job)
		resultCh <- err
	}()

	var itemID string
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		id, err := db.SelectOne[string](client.Context(),
			`select id::text from inbox_items
			 where task_id = cast(? as uuid) and kind = 'question' and status = 'pending'
			 limit 1`,
			taskID,
		)
		if err == nil && id != "" {
			itemID = id
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if itemID == "" {
		t.Fatal("question inbox item was not created")
	}
	if _, err := db.Exec(client.Context(),
		`update inbox_items set status = 'answered', answer = '选 A', decided_via = 'web', decided_at = now()
		 where id = cast(? as uuid)`,
		itemID,
	); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-resultCh:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not resume after answer")
	}
	status, err := db.SelectOne[string](client.Context(),
		`select status::text from tasks where id = cast(? as uuid)`, taskID)
	if err != nil || status != "done" {
		t.Fatalf("task status=%q err=%v", status, err)
	}
	answered, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from activity
		 where task_id = cast(? as uuid) and type = 'inbox_answered'`,
		taskID,
	)
	if err != nil || answered != 1 {
		t.Fatalf("inbox_answered count=%d err=%v", answered, err)
	}
}
