package feature_test

import (
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/mailtest"

	"app/actions"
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
	userID := createUser(t, client, "worker@example.com")
	workspaceID := createWorkspace(t, client, userID, "后台办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")
	taskID := createTask(t, client, workspaceID, botID, "根任务", "backlog", "")

	client.Attempt(actions.RunBotTask{TaskID: taskID}).AssertSucceeded()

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
	if run.Status != "completed" || run.Steps != 2 || run.JobID == nil || *run.JobID == "" {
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
	usage, err := db.SelectOne[float64](client.Context(),
		`select coalesce(sum(cost_cents), 0)::float8 from ai_usages
		 where workspace_id = cast(? as uuid) and kind = 'run'`,
		workspaceID,
	)
	if err != nil || usage <= 0 {
		t.Fatalf("run usage=%f err=%v", usage, err)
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

	result := client.Attempt(actions.RunBotTask{TaskID: taskID}).AssertFailed()
	if !result.Retryable {
		t.Fatal("expected a retryable failure")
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

func TestAskUserSuspendsAndResumesFromInboxAnswer(t *testing.T) {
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

	client.Attempt(actions.RunBotTask{TaskID: taskID}).AssertSucceeded()
	if len(fake.Bodies) != 1 {
		t.Fatalf("DeepSeek calls = %d, want 1 before answer", len(fake.Bodies))
	}

	item, err := db.SelectOne[struct {
		ID          string  `db:"id"`
		ResumeJobID *string `db:"resume_job_id"`
		Status      string  `db:"status"`
	}](client.Context(),
		`select id::text, resume_job_id, status::text from inbox_items
		 where task_id = cast(? as uuid) and kind = 'question' and status = 'pending'
		 limit 1`,
		taskID,
	)
	if err != nil {
		t.Fatal(err)
	}
	state, err := db.SelectOne[string](client.Context(),
		`select coalesce(agent_state::text, '') from runs where task_id = cast(? as uuid)`, taskID)
	if err != nil || state == "" {
		t.Fatalf("run state was not persisted: %q, %v", state, err)
	}
	answerURI := "/api/v1/inbox/" + item.ID + "/answer"
	signed(client, userID, http.MethodPost, answerURI).
		PostJSON(answerURI, map[string]any{"answer": "选 A"}).AssertOK()
	resume, err := db.SelectOne[struct {
		Status      string  `db:"status"`
		ResumeJobID *string `db:"resume_job_id"`
	}](client.Context(),
		`select status::text, resume_job_id from inbox_items where id = cast(? as uuid)`, item.ID)
	if err != nil || resume.Status != "answered" || resume.ResumeJobID == nil || *resume.ResumeJobID == "" {
		t.Fatalf("answered inbox=%#v err=%v", resume, err)
	}
	client.Attempt(actions.RunBotTask{TaskID: taskID, ResumeItemID: item.ID}).AssertSucceeded()
	if len(fake.Bodies) != 2 {
		t.Fatalf("DeepSeek calls = %d, want 2 after resume", len(fake.Bodies))
	}

	status, err := db.SelectOne[string](client.Context(),
		`select status::text from tasks where id = cast(? as uuid)`, taskID)
	if err != nil || status != "done" {
		t.Fatalf("task status=%q err=%v", status, err)
	}
	answered, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from activities
		 where task_id = cast(? as uuid) and type = 'inbox_answered'`,
		taskID,
	)
	if err != nil || answered != 1 {
		t.Fatalf("inbox_answered count=%d err=%v", answered, err)
	}
}

func TestSendEmailApprovalSuspendsThenExecutesEditedPayload(t *testing.T) {
	fake := newFakeDeepSeek(t, func(call int, body map[string]any) (int, []string) {
		if call == 1 {
			return http.StatusOK, sseToolCall("call_email", "send_email",
				`{"to":"recipient@example.com","subject":"旧主题","text":"邮件正文"}`)
		}
		return http.StatusOK, sseText("邮件已经发送。", "stop", 24, 8)
	})
	client := newAgentClient(t, fake.Server.URL)
	sent := mailtest.New(client)

	userID := createUser(t, client, "worker-email@example.com")
	workspaceID := createWorkspace(t, client, userID, "邮件办公室")
	departmentID := createDepartment(t, client, workspaceID, "助理部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "助理")
	if _, err := db.Exec(client.Context(),
		`update bots set tool_keys = '["email.send"]'::jsonb where id = cast(? as uuid)`,
		botID,
	); err != nil {
		t.Fatal(err)
	}
	taskID := createTask(t, client, workspaceID, botID, "发送邮件", "backlog", "")
	client.Attempt(actions.RunBotTask{TaskID: taskID}).AssertSucceeded()
	if count := len(sent.Emails()); count != 0 {
		t.Fatalf("mail sent before approval: %d", count)
	}
	itemID, err := db.SelectOne[string](client.Context(),
		`select id::text from inbox_items
		 where task_id = cast(? as uuid) and kind = 'approval' and status = 'pending'`,
		taskID,
	)
	if err != nil {
		t.Fatal(err)
	}
	approvalURI := "/api/v1/inbox/" + itemID + "/approval"
	signed(client, userID, http.MethodPost, approvalURI).PostJSON(approvalURI, map[string]any{
		"decision": "approve",
		"edits":    []map[string]string{{"to": "approved@example.com"}},
	}).AssertOK()
	resumeJobID, err := db.SelectOne[string](client.Context(),
		`select resume_job_id from inbox_items where id = cast(? as uuid)`, itemID)
	if err != nil || resumeJobID == "" {
		t.Fatalf("resume_job_id=%q err=%v", resumeJobID, err)
	}
	client.Attempt(actions.RunBotTask{TaskID: taskID, ResumeItemID: itemID}).AssertSucceeded()
	emails := sent.Emails()
	if len(emails) != 1 {
		t.Fatalf("mail sends = %d, want 1", len(emails))
	}
	if !emails[0].HasTo("approved@example.com") || emails[0].Subject != "旧主题" {
		t.Fatalf("mail = %#v", emails[0])
	}
	approved, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from activities
		 where task_id = cast(? as uuid) and type = 'inbox_approved'`, taskID)
	if err != nil || approved != 1 {
		t.Fatalf("inbox_approved count=%d err=%v", approved, err)
	}
}

func TestBotWorkerRespectsZeroDailySpendCap(t *testing.T) {
	fake := newFakeDeepSeek(t, func(call int, body map[string]any) (int, []string) {
		return http.StatusOK, sseText("不应被调用", "stop", 10, 5)
	})
	client := newAgentClient(t, fake.Server.URL)
	userID := createUser(t, client, "worker-cap@example.com")
	workspaceID := createWorkspace(t, client, userID, "限额办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")
	taskID := createTask(t, client, workspaceID, botID, "超限任务", "backlog", "")
	if _, err := db.Exec(client.Context(),
		`update workspaces set daily_spend_cap_cents = 0 where id = cast(? as uuid)`, workspaceID); err != nil {
		t.Fatal(err)
	}
	client.Attempt(actions.RunBotTask{TaskID: taskID}).AssertSucceeded()
	if fake.calls != 0 {
		t.Fatalf("DeepSeek calls = %d, want 0", fake.calls)
	}
	count, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from ai_usages where workspace_id = cast(? as uuid)`, workspaceID)
	if err != nil || count != 0 {
		t.Fatalf("usage rows=%d err=%v", count, err)
	}
}

func TestExpiredQuestionResumesWithoutBlockingWorker(t *testing.T) {
	fake := newFakeDeepSeek(t, func(call int, body map[string]any) (int, []string) {
		if call == 1 {
			return http.StatusOK, sseToolCall("call_timeout", "ask_user",
				`{"question":"是否继续？","context":"超时测试"}`)
		}
		return http.StatusOK, sseText("未收到答复，已结束。", "stop", 18, 6)
	})
	client := newAgentClient(t, fake.Server.URL)
	userID := createUser(t, client, "worker-expire@example.com")
	workspaceID := createWorkspace(t, client, userID, "超时办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")
	taskID := createTask(t, client, workspaceID, botID, "等待回答的任务", "backlog", "")
	client.Attempt(actions.RunBotTask{TaskID: taskID}).AssertSucceeded()
	if _, err := db.Exec(client.Context(),
		`update inbox_items set created_at = now() - interval '73 hours'
		 where task_id = cast(? as uuid) and kind = 'question'`,
		taskID,
	); err != nil {
		t.Fatal(err)
	}
	expired, err := actions.ExpireStaleInbox(client.Context())
	if err != nil || expired != 1 {
		t.Fatalf("expired=%d err=%v", expired, err)
	}
	item, err := db.SelectOne[struct {
		ID          string `db:"id"`
		Status      string `db:"status"`
		ResumeJobID string `db:"resume_job_id"`
	}](client.Context(),
		`select id::text, status::text, resume_job_id from inbox_items
		 where task_id = cast(? as uuid) and kind = 'question'`, taskID)
	if err != nil || item.Status != "expired" || item.ResumeJobID == "" {
		t.Fatalf("item=%#v err=%v", item, err)
	}
	client.Attempt(actions.RunBotTask{TaskID: taskID, ResumeItemID: item.ID}).AssertSucceeded()
	status, err := db.SelectOne[string](client.Context(),
		`select status::text from tasks where id = cast(? as uuid)`, taskID)
	if err != nil || status != "done" {
		t.Fatalf("task status=%q err=%v", status, err)
	}
}

func TestBotWorkerRefreshesToolsAfterAccessGrant(t *testing.T) {
	fake := newFakeDeepSeek(t, func(call int, body map[string]any) (int, []string) {
		if call == 1 {
			return http.StatusOK, sseToolCall("call_access", "request_app_access",
				`{"app":"github","why":"检查项目仓库的 Pull Request"}`)
		}
		return http.StatusOK, sseText("GitHub 权限已生效，任务完成。", "stop", 22, 9)
	})
	client := newAgentClient(t, fake.Server.URL)
	userID := createUser(t, client, "worker-access@example.com")
	workspaceID := createWorkspace(t, client, userID, "后台权限办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")
	taskID := createTask(t, client, workspaceID, botID, "检查 Pull Request", "backlog", "")

	client.Attempt(actions.RunBotTask{TaskID: taskID}).AssertSucceeded()
	if len(fake.Bodies) != 1 || requestedToolNames(fake.Bodies[0])["GITHUB_LIST_REPOS"] {
		t.Fatalf("GitHub 工具不应在授权前出现")
	}
	itemID, err := db.SelectOne[string](client.Context(),
		`select id::text from inbox_items
		 where task_id = cast(? as uuid) and kind = 'access' and status = 'pending'`, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Table("connections").Insert(client.Context(), db.Values{
		"workspace_id": workspaceID, "provider": "github", "external_id": "123",
		"meta": db.NewJSON(map[string]any{"account": "e2e"}), "status": "active",
	}); err != nil {
		t.Fatal(err)
	}
	grantURI := "/api/v1/inbox/" + itemID + "/access/grant"
	signed(client, userID, http.MethodPost, grantURI).PostJSON(grantURI, map[string]any{}).AssertOK()

	client.Attempt(actions.RunBotTask{TaskID: taskID, ResumeItemID: itemID}).AssertSucceeded()
	if len(fake.Bodies) != 2 {
		t.Fatalf("DeepSeek calls = %d, want 2", len(fake.Bodies))
	}
	if !requestedToolNames(fake.Bodies[1])["GITHUB_LIST_REPOS"] {
		t.Fatal("授权后续跑的工具列表缺少 GITHUB_LIST_REPOS")
	}
	status, err := db.SelectOne[string](client.Context(),
		`select status::text from tasks where id = cast(? as uuid)`, taskID)
	if err != nil || status != "done" {
		t.Fatalf("task status=%q err=%v", status, err)
	}
}

func TestBotWorkerStopsAfterHandingOffAccessRequest(t *testing.T) {
	fake := newFakeDeepSeek(t, func(call int, body map[string]any) (int, []string) {
		if call == 1 {
			return http.StatusOK, sseToolCalls(
				sseToolInvocation{ID: "call_access", Name: "request_app_access", Arguments: `{"app":"github","why":"查看仓库发布状态"}`},
				sseToolInvocation{ID: "call_after", Name: "create_task", Arguments: `{"title":"不应执行的后续任务"}`},
			)
		}
		return http.StatusOK, sseText("不应再次调用模型。", "stop", 12, 5)
	})
	client := newAgentClient(t, fake.Server.URL)
	userID := createUser(t, client, "worker-handoff@example.com")
	workspaceID := createWorkspace(t, client, userID, "后台移交办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	requesterID := createBot(t, client, workspaceID, departmentID, "研究员")
	targetID := createBot(t, client, workspaceID, departmentID, "审核员")
	if _, err := db.Exec(client.Context(),
		`update bots set app_keys = '["github"]'::jsonb where id = cast(? as uuid)`, targetID); err != nil {
		t.Fatal(err)
	}
	taskID := createTask(t, client, workspaceID, requesterID, "查看仓库发布状态", "backlog", "")

	client.Attempt(actions.RunBotTask{TaskID: taskID}).AssertSucceeded()
	itemID, err := db.SelectOne[string](client.Context(),
		`select id::text from inbox_items
		 where task_id = cast(? as uuid) and kind = 'access' and status = 'pending'`, taskID)
	if err != nil {
		t.Fatal(err)
	}
	handoffURI := "/api/v1/inbox/" + itemID + "/access/handoff"
	signed(client, userID, http.MethodPost, handoffURI).
		PostJSON(handoffURI, map[string]any{"botId": targetID}).AssertOK()

	client.Attempt(actions.RunBotTask{TaskID: taskID, ResumeItemID: itemID}).AssertSucceeded()
	if len(fake.Bodies) != 1 {
		t.Fatalf("移交后 DeepSeek calls = %d, want 1", len(fake.Bodies))
	}
	task, err := db.SelectOne[struct {
		Status   string `db:"status"`
		Assignee string `db:"assignee"`
	}](client.Context(),
		`select status::text, assignee_bot_id::text as assignee from tasks where id = cast(? as uuid)`, taskID)
	if err != nil || task.Status != "backlog" || task.Assignee != targetID {
		t.Fatalf("handed off task=%#v err=%v", task, err)
	}
	unexpected, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from tasks where workspace_id = cast(? as uuid) and title = '不应执行的后续任务'`, workspaceID)
	if err != nil || unexpected != 0 {
		t.Fatalf("remaining tool calls created %d tasks, err=%v", unexpected, err)
	}
}

func requestedToolNames(body map[string]any) map[string]bool {
	names := map[string]bool{}
	tools, _ := body["tools"].([]any)
	for _, raw := range tools {
		tool, _ := raw.(map[string]any)
		function, _ := tool["function"].(map[string]any)
		name, _ := function["name"].(string)
		if name != "" {
			names[name] = true
		}
	}
	return names
}
