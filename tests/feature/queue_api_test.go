package feature_test

import (
	"net/http"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/actions"
)

func TestRetryTaskEnqueuesFrameworkJob(t *testing.T) {
	client := newBackendClient(t)
	userID := createUser(t, client, "retry@example.com")
	workspaceID := createWorkspace(t, client, userID, "重试办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")
	taskID := createTask(t, client, workspaceID, botID, "失败任务", "failed", "")

	uri := "/api/v1/tasks/" + taskID + "/retry"
	signed(client, userID, http.MethodPost, uri).PostJSON(uri, map[string]any{}).AssertOK()

	status, err := db.SelectOne[string](client.Context(),
		`select status::text from tasks where id = cast(? as uuid)`, taskID)
	if err != nil || status != "backlog" {
		t.Fatalf("task status=%q err=%v", status, err)
	}
	job, err := db.SelectOne[struct {
		ID     string `db:"id"`
		Name   string `db:"name"`
		TaskID string `db:"task_id"`
	}](client.Context(),
		`select payload::jsonb->>'id' as id,
		        payload::jsonb->>'job' as name,
		        payload::jsonb->'data'->>'taskId' as task_id
		 from jobs
		 where payload::jsonb->>'job' = 'agents.run'
		   and payload::jsonb->'data'->>'taskId' = ?
		 limit 1`,
		taskID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if job.Name != "agents.run" || job.TaskID != taskID {
		t.Fatalf("queued job = %#v", job)
	}
	run, err := db.SelectOne[struct {
		Status string  `db:"status"`
		JobID  *string `db:"job_id"`
	}](client.Context(),
		`select status::text, job_id from runs where task_id = cast(? as uuid)`, taskID)
	if err != nil || run.Status != "queued" || run.JobID == nil || *run.JobID != job.ID {
		t.Fatalf("queued run = %#v, err = %v", run, err)
	}
}

func TestRunRoutineNowCreatesTaskAndQueuesWorkerJob(t *testing.T) {
	client := newBackendClient(t)
	userID := createUser(t, client, "run-now@example.com")
	workspaceID := createWorkspace(t, client, userID, "例行办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")
	routineID, err := db.SelectOne[string](client.Context(),
		`insert into routines (workspace_id, bot_id, name, cron, timezone, prompt, enabled, next_run_at)
		 values (cast(? as uuid), cast(? as uuid), '每日研究', '0 8 * * 1-5', 'Asia/Shanghai',
		         '汇总行业新闻', true, now() + interval '1 day')
		 returning id::text`,
		workspaceID, botID,
	)
	if err != nil {
		t.Fatal(err)
	}
	uri := "/api/v1/routines/" + routineID + "/run"
	taskID := signed(client, userID, http.MethodPost, uri).
		PostJSON(uri, map[string]any{}).
		AssertOK().
		JSON[map[string]any]()["id"].(string)

	task, err := db.SelectOne[struct {
		Status    string  `db:"status"`
		Source    string  `db:"source"`
		RoutineID *string `db:"routine_id"`
	}](client.Context(),
		`select status::text, source::text, routine_id::text from tasks where id = cast(? as uuid)`,
		taskID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != "backlog" || task.Source != "routine" || task.RoutineID == nil || *task.RoutineID != routineID {
		t.Fatalf("task = %#v", task)
	}
	count, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from jobs
		 where payload::jsonb->>'job' = 'agents.run'
		   and payload::jsonb->'data'->>'taskId' = ?`,
		taskID,
	)
	if err != nil || count != 1 {
		t.Fatalf("queued jobs=%d err=%v", count, err)
	}
	runCount, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from runs where task_id = cast(? as uuid) and status = 'queued'`, taskID)
	if err != nil || runCount != 1 {
		t.Fatalf("queued runs=%d err=%v", runCount, err)
	}
}

func TestDispatchDueRoutinesClaimsEachSlotOnce(t *testing.T) {
	client := newAgentClient(t, "http://127.0.0.1:1")
	userID := createUser(t, client, "dispatch@example.com")
	workspaceID := createWorkspace(t, client, userID, "调度办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")
	dueAt := date.Now(client.Context()).Add(-time.Minute)
	routineID, err := db.SelectOne[string](client.Context(),
		`insert into routines (workspace_id, bot_id, name, cron, timezone, prompt, enabled, next_run_at)
		 values (cast(? as uuid), cast(? as uuid), '每分钟任务', '* * * * *', 'UTC',
		         '执行检查', true, ?)
		 returning id::text`,
		workspaceID, botID, dueAt,
	)
	if err != nil {
		t.Fatal(err)
	}

	due, started, err := actions.DispatchDueRoutines(client.Context(), date.Now(client.Context()))
	if err != nil {
		t.Fatal(err)
	}
	if due != 1 || started != 1 {
		t.Fatalf("due=%d started=%d", due, started)
	}
	_, secondStarted, err := actions.DispatchDueRoutines(client.Context(), date.Now(client.Context()))
	if err != nil {
		t.Fatal(err)
	}
	if secondStarted != 0 {
		t.Fatalf("second dispatch started %d routines, want 0", secondStarted)
	}
	taskCount, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from tasks where routine_id = cast(? as uuid)`, routineID)
	if err != nil || taskCount != 1 {
		t.Fatalf("tasks=%d err=%v", taskCount, err)
	}
	nextRun, err := db.SelectOne[bool](client.Context(),
		`select next_run_at > now() from routines where id = cast(? as uuid)`, routineID)
	if err != nil || !nextRun {
		t.Fatalf("next_run_at was not advanced, err=%v", err)
	}
}
