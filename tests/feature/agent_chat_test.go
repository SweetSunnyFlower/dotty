package feature_test

import (
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/db"

	"app/actions"
)

func TestChatHTTPRouteStreamsUIMessageProtocol(t *testing.T) {
	fake := newFakeDeepSeek(t, func(call int, body map[string]any) (int, []string) {
		return http.StatusOK, sseText("流式回复", "stop", 7, 3)
	})
	client := newAgentClient(t, fake.Server.URL)
	userID := createUser(t, client, "chat-http@example.com")
	workspaceID := createWorkspace(t, client, userID, "流式办公室")
	departmentID := createDepartment(t, client, workspaceID, "助理部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "助理")
	uri := "/api/v1/bots/" + botID + "/chat"

	signed(client, userID, http.MethodPost, uri).
		PostJSON(uri, map[string]any{
			"message": map[string]any{
				"id": "http-user-1", "role": "user",
				"parts": []map[string]any{{"type": "text", "text": "给我一个流式回复"}},
			},
		}).
		AssertOK().
		AssertHeader("X-Vercel-AI-UI-Message-Stream", "v1").
		AssertSee(`"type":"start"`).
		AssertSee(`"type":"text-delta"`).
		AssertSee(`"type":"finish"`).
		AssertSee("data: [DONE]")
}

func TestChatStreamsTextAndPersistsAssistantMessage(t *testing.T) {
	fake := newFakeDeepSeek(t, func(call int, body map[string]any) (int, []string) {
		return http.StatusOK, sseText("你好，我是你的同事。", "stop", 9, 4)
	})
	client := newAgentClient(t, fake.Server.URL)
	userID := createUser(t, client, "chat@example.com")
	workspaceID := createWorkspace(t, client, userID, "聊天办公室")
	departmentID := createDepartment(t, client, workspaceID, "助理部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "助理")

	var events []map[string]any
	err := actions.RunChatStream(client.Context(), userID, botID, actions.ChatInputMessage{
		ID: "user-msg-1", Role: "user",
		Parts: []map[string]any{{"type": "text", "text": "你好"}},
	}, func(event map[string]any) error {
		events = append(events, event)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	assertEventType(t, events, "start")
	assertEventType(t, events, "start-step")
	assertEventType(t, events, "text-start")
	assertEventType(t, events, "text-delta")
	assertEventType(t, events, "text-end")
	assertEventType(t, events, "finish")

	rows, err := db.Select[struct {
		Role  string                    `db:"role"`
		Parts db.JSON[[]map[string]any] `db:"parts"`
	}](client.Context(),
		`select role::text, parts from messages
		 where bot_id = cast(? as uuid) and role = 'assistant'
		 order by created_at desc limit 1`,
		botID,
	)
	if err != nil || len(rows) != 1 {
		t.Fatalf("assistant rows=%d err=%v", len(rows), err)
	}
	if got := textFromStoredParts(rows[0].Parts.V); got != "你好，我是你的同事。" {
		t.Fatalf("stored text = %q", got)
	}
	status, err := db.SelectOne[string](client.Context(),
		`select status::text from bots where id = cast(? as uuid)`, botID)
	if err != nil || status != "resting" {
		t.Fatalf("bot status=%q err=%v", status, err)
	}
}

func TestChatThreadLoadAndNewChatDivider(t *testing.T) {
	client := newBackendClient(t)
	userID := createUser(t, client, "thread@example.com")
	workspaceID := createWorkspace(t, client, userID, "线程办公室")
	departmentID := createDepartment(t, client, workspaceID, "助理部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "助理")
	if _, err := db.Exec(client.Context(),
		`insert into messages (workspace_id, bot_id, role, parts, ui_id, created_at) values
		 (cast(? as uuid), cast(? as uuid), 'user', '[{"type":"text","text":"第一条"}]'::jsonb, 'u1', now() - interval '2 seconds'),
		 (cast(? as uuid), cast(? as uuid), 'assistant', '[{"type":"text","text":"回复"}]'::jsonb, 'a1', now() - interval '1 second')`,
		workspaceID, botID, workspaceID, botID,
	); err != nil {
		t.Fatal(err)
	}

	threadURI := "/api/v1/bots/" + botID + "/messages"
	signed(client, userID, http.MethodGet, threadURI).GetJSON(threadURI).
		AssertOK().
		AssertJSONPath("ok", true).
		AssertJSONCount("messages", 2).
		AssertJSONPath("messages.0.id", "u1")

	newURI := "/api/v1/bots/" + botID + "/messages/new"
	signed(client, userID, http.MethodPost, newURI).PostJSON(newURI, map[string]any{}).
		AssertOK().
		AssertJSONPath("divider.metadata.divider", true)

	signed(client, userID, http.MethodGet, threadURI).GetJSON(threadURI).
		AssertOK().
		AssertJSONCount("messages", 3).
		AssertJSONPath("messages.2.metadata.divider", true)
}

func TestChatCanCreateTaskThroughNativeToolLoop(t *testing.T) {
	fake := newFakeDeepSeek(t, func(call int, body map[string]any) (int, []string) {
		if call == 1 {
			return http.StatusOK, sseToolCall("call_create", "create_task",
				`{"title":"整理项目文档","details":"列出主要模块"}`)
		}
		return http.StatusOK, sseText("任务已创建。", "stop", 18, 6)
	})
	client := newAgentClient(t, fake.Server.URL)
	userID := createUser(t, client, "chat-tools@example.com")
	workspaceID := createWorkspace(t, client, userID, "工具办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")

	var events []map[string]any
	err := actions.RunChatStream(client.Context(), userID, botID, actions.ChatInputMessage{
		ID: "user-msg-2", Role: "user",
		Parts: []map[string]any{{"type": "text", "text": "整理项目文档"}},
	}, func(event map[string]any) error {
		events = append(events, event)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	assertEventType(t, events, "tool-input-available")
	assertEventType(t, events, "tool-output-available")
	assertEventType(t, events, "finish")

	var taskTitle, source, createdBy string
	if err := db.From(client.Context()).QueryRowContext(client.Context(),
		`select title, source::text, created_by_bot_id::text
		 from tasks where workspace_id = $1::uuid`,
		workspaceID,
	).Scan(&taskTitle, &source, &createdBy); err != nil {
		t.Fatal(err)
	}
	if taskTitle != "整理项目文档" || source != "web" || createdBy != botID {
		t.Fatalf("task = %q/%q/%q", taskTitle, source, createdBy)
	}
	jobCount, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from jobs
		 where payload::jsonb->>'job' = 'agents.run'
		   and payload::jsonb->'data'->>'taskId' is not null`)
	if err != nil || jobCount != 1 {
		t.Fatalf("queued jobs=%d err=%v", jobCount, err)
	}

	if len(fake.Bodies) != 2 {
		t.Fatalf("DeepSeek calls = %d, want 2", len(fake.Bodies))
	}
	messages, _ := fake.Bodies[1]["messages"].([]any)
	foundTool := false
	for _, raw := range messages {
		message, _ := raw.(map[string]any)
		if message["role"] == "tool" && message["tool_call_id"] == "call_create" {
			foundTool = true
		}
	}
	if !foundTool {
		t.Fatal("second DeepSeek call did not receive the tool result")
	}

	assistant, err := db.SelectOne[struct {
		Parts db.JSON[[]map[string]any] `db:"parts"`
	}](client.Context(),
		`select parts from messages where bot_id = cast(? as uuid) and role = 'assistant'
		 order by created_at desc limit 1`,
		botID,
	)
	if err != nil {
		t.Fatal(err)
	}
	hasToolPart, hasTextPart := false, false
	for _, part := range assistant.Parts.V {
		if part["type"] == "tool-create_task" && part["state"] == "output-available" {
			hasToolPart = true
		}
		if part["type"] == "text" && part["text"] == "任务已创建。" {
			hasTextPart = true
		}
	}
	if !hasToolPart || !hasTextPart {
		t.Fatalf("persisted parts missing tool/text: %#v", assistant.Parts.V)
	}

	var replayEvents []map[string]any
	if err := actions.RunChatStream(client.Context(), userID, botID, actions.ChatInputMessage{
		ID: "user-msg-2", Role: "user",
		Parts: []map[string]any{{"type": "text", "text": "整理项目文档"}},
	}, func(event map[string]any) error {
		replayEvents = append(replayEvents, event)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	assertEventType(t, replayEvents, "finish")
	if len(fake.Bodies) != 2 {
		t.Fatalf("duplicate chat request called DeepSeek: %d", len(fake.Bodies))
	}
	if count, _ := db.SelectOne[int](client.Context(),
		`select count(*)::int from tasks where workspace_id = cast(? as uuid)`, workspaceID); count != 1 {
		t.Fatalf("duplicate chat request created %d tasks, want 1", count)
	}
	if count, _ := db.SelectOne[int](client.Context(),
		`select count(*)::int from jobs
		 where payload::jsonb->>'job' = 'agents.run'
		   and payload::jsonb->'data'->>'taskId' is not null`); count != 1 {
		t.Fatalf("duplicate chat request queued %d jobs, want 1", count)
	}
}

func TestChatRecordsUsageAndRespectsDailySpendCap(t *testing.T) {
	fake := newFakeDeepSeek(t, func(call int, body map[string]any) (int, []string) {
		return http.StatusOK, sseText("有答案。", "stop", 1000, 500)
	})
	client := newAgentClient(t, fake.Server.URL)
	userID := createUser(t, client, "chat-usage@example.com")
	workspaceID := createWorkspace(t, client, userID, "用量办公室")
	departmentID := createDepartment(t, client, workspaceID, "助理部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "助理")

	if err := actions.RunChatStream(client.Context(), userID, botID, actions.ChatInputMessage{
		ID: "chat-usage-1", Role: "user", Parts: []map[string]any{{"type": "text", "text": "你好"}},
	}, func(map[string]any) error { return nil }); err != nil {
		t.Fatal(err)
	}
	usage, err := db.SelectOne[struct {
		Count int     `db:"count"`
		Cost  float64 `db:"cost"`
	}](client.Context(),
		`select count(*)::int, coalesce(sum(cost_cents), 0)::float8 as cost
		 from ai_usages where workspace_id = cast(? as uuid) and kind = 'chat'`,
		workspaceID,
	)
	if err != nil || usage.Count != 1 || usage.Cost <= 0 {
		t.Fatalf("chat usage = %#v, err=%v", usage, err)
	}

	if _, err := db.Exec(client.Context(),
		`update workspaces set daily_spend_cap_cents = 0 where id = cast(? as uuid)`, workspaceID); err != nil {
		t.Fatal(err)
	}
	var blockedEvents []map[string]any
	if err := actions.RunChatStream(client.Context(), userID, botID, actions.ChatInputMessage{
		ID: "chat-usage-2", Role: "user", Parts: []map[string]any{{"type": "text", "text": "还能聊吗"}},
	}, func(event map[string]any) error {
		blockedEvents = append(blockedEvents, event)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	assertEventType(t, blockedEvents, "error")
	if fake.calls != 1 {
		t.Fatalf("DeepSeek calls = %d, want 1 when cap is exhausted", fake.calls)
	}
	count, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from ai_usages where workspace_id = cast(? as uuid) and kind = 'chat'`,
		workspaceID,
	)
	if err != nil || count != 1 {
		t.Fatalf("usage rows after cap = %d, err=%v", count, err)
	}
}

func TestChatRetryReplaysStoredReplyWithoutAnotherModelCall(t *testing.T) {
	fake := newFakeDeepSeek(t, func(call int, body map[string]any) (int, []string) {
		return http.StatusOK, sseText("只回答一次。", "stop", 10, 5)
	})
	client := newAgentClient(t, fake.Server.URL)
	userID := createUser(t, client, "chat-retry@example.com")
	workspaceID := createWorkspace(t, client, userID, "重试办公室")
	departmentID := createDepartment(t, client, workspaceID, "助理部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "助理")
	input := actions.ChatInputMessage{
		ID: "chat-retry-1", Role: "user", Parts: []map[string]any{{"type": "text", "text": "你好"}},
	}
	if err := actions.RunChatStream(client.Context(), userID, botID, input, func(map[string]any) error { return nil }); err != nil {
		t.Fatal(err)
	}
	var events []map[string]any
	if err := actions.RunChatStream(client.Context(), userID, botID, input, func(event map[string]any) error {
		events = append(events, event)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	assertEventType(t, events, "text-delta")
	assertEventType(t, events, "finish")
	if fake.calls != 1 {
		t.Fatalf("DeepSeek calls = %d, want 1", fake.calls)
	}
	assistants, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from messages where bot_id = cast(? as uuid) and role = 'assistant'`, botID)
	if err != nil || assistants != 1 {
		t.Fatalf("assistant messages=%d err=%v", assistants, err)
	}
	usage, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from ai_usages where workspace_id = cast(? as uuid) and kind = 'chat'`, workspaceID)
	if err != nil || usage != 1 {
		t.Fatalf("usage rows=%d err=%v", usage, err)
	}
}

func TestChatCanRequestAppAccessAndOwnerCanGrantIt(t *testing.T) {
	fake := newFakeDeepSeek(t, func(call int, body map[string]any) (int, []string) {
		if call == 1 {
			return http.StatusOK, sseToolCall("call_access", "request_app_access",
				`{"app":"github","why":"读取项目仓库并检查 Issue"}`)
		}
		return http.StatusOK, sseText("已提交 GitHub 权限申请。", "stop", 14, 6)
	})
	client := newAgentClient(t, fake.Server.URL)
	userID := createUser(t, client, "access-grant@example.com")
	workspaceID := createWorkspace(t, client, userID, "权限办公室")
	departmentID := createHeadDepartment(t, client, workspaceID, "总控办公室")
	botID := createBot(t, client, workspaceID, departmentID, "工程师")

	if err := actions.RunChatStream(client.Context(), userID, botID, actions.ChatInputMessage{
		ID: "access-chat-1", Role: "user",
		Parts: []map[string]any{{"type": "text", "text": "读取项目仓库并检查 Issue"}},
	}, func(map[string]any) error { return nil }); err != nil {
		t.Fatal(err)
	}
	item, err := db.SelectOne[struct {
		ID      string                  `db:"id"`
		Kind    string                  `db:"kind"`
		ToolKey *string                 `db:"tool_key"`
		Status  string                  `db:"status"`
		Preview db.JSON[map[string]any] `db:"preview"`
	}](client.Context(),
		`select id::text, kind::text, tool_key, status::text, preview
		 from inbox_items where workspace_id = cast(? as uuid) and kind = 'access' limit 1`,
		workspaceID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if item.Kind != "access" || item.ToolKey == nil || *item.ToolKey != "github" || item.Status != "pending" {
		t.Fatalf("access item = %#v", item)
	}
	if item.Preview.V["app"] != "github" || item.Preview.V["connected"] != false {
		t.Fatalf("access preview = %#v", item.Preview.V)
	}

	if err := db.Table("connections").Insert(client.Context(), db.Values{
		"workspace_id": workspaceID, "provider": "github", "external_id": "123",
		"meta": db.NewJSON(map[string]any{"account": "e2e"}), "status": "active",
	}); err != nil {
		t.Fatal(err)
	}
	uri := "/api/v1/inbox/" + item.ID + "/access/grant"
	signed(client, userID, http.MethodPost, uri).PostJSON(uri, map[string]any{}).AssertOK()

	keys, err := db.SelectOne[string](client.Context(),
		`select app_keys::text from bots where id = cast(? as uuid)`, botID)
	if err != nil || !strings.Contains(keys, `"github"`) {
		t.Fatalf("bot app_keys = %q, err = %v", keys, err)
	}
	status, err := db.SelectOne[string](client.Context(),
		`select status::text from inbox_items where id = cast(? as uuid)`, item.ID)
	if err != nil || status != "approved" {
		t.Fatalf("access status = %q, err = %v", status, err)
	}
}

func TestAppAccessCanBeHandedOffOrDeclined(t *testing.T) {
	fake := newFakeDeepSeek(t, func(call int, body map[string]any) (int, []string) {
		if call%2 == 1 {
			return http.StatusOK, sseToolCall("call_access", "request_app_access",
				`{"app":"github","why":"查看仓库的 Pull Request"}`)
		}
		return http.StatusOK, sseText("已提交权限申请。", "stop", 12, 5)
	})
	client := newAgentClient(t, fake.Server.URL)
	userID := createUser(t, client, "access-handoff@example.com")
	workspaceID := createWorkspace(t, client, userID, "权限移交办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	requesterID := createBot(t, client, workspaceID, departmentID, "研究员")
	targetID := createBot(t, client, workspaceID, departmentID, "审核员")
	if _, err := db.Exec(client.Context(),
		`update bots set app_keys = '["github"]'::jsonb where id = cast(? as uuid)`, targetID); err != nil {
		t.Fatal(err)
	}

	requestAccess := func(messageID string) string {
		t.Helper()
		if err := actions.RunChatStream(client.Context(), userID, requesterID, actions.ChatInputMessage{
			ID: messageID, Role: "user",
			Parts: []map[string]any{{"type": "text", "text": "查看仓库的 Pull Request"}},
		}, func(map[string]any) error { return nil }); err != nil {
			t.Fatal(err)
		}
		id, err := db.SelectOne[string](client.Context(),
			`select id::text from inbox_items
			 where workspace_id = cast(? as uuid) and bot_id = cast(? as uuid)
			   and kind = 'access' and status = 'pending' order by created_at desc limit 1`,
			workspaceID, requesterID)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}

	handoffItemID := requestAccess("access-chat-handoff")
	handoffURI := "/api/v1/inbox/" + handoffItemID + "/access/handoff"
	signed(client, userID, http.MethodPost, handoffURI).
		PostJSON(handoffURI, map[string]any{"botId": targetID}).AssertOK()
	task, err := db.SelectOne[struct {
		Title    string `db:"title"`
		Assignee string `db:"assignee"`
	}](client.Context(),
		`select title, assignee_bot_id::text as assignee from tasks
		 where workspace_id = cast(? as uuid) and assignee_bot_id = cast(? as uuid)
		 order by created_at desc limit 1`, workspaceID, targetID)
	if err != nil || task.Title != "查看仓库的 Pull Request" || task.Assignee != targetID {
		t.Fatalf("handoff task = %#v, err = %v", task, err)
	}

	declineItemID := requestAccess("access-chat-decline")
	declineURI := "/api/v1/inbox/" + declineItemID + "/access/decline"
	signed(client, userID, http.MethodPost, declineURI).PostJSON(declineURI, map[string]any{}).AssertOK()
	status, err := db.SelectOne[string](client.Context(),
		`select status::text from inbox_items where id = cast(? as uuid)`, declineItemID)
	if err != nil || status != "rejected" {
		t.Fatalf("declined access status = %q, err = %v", status, err)
	}
}

func TestRoutineProposalApprovalCreatesRoutine(t *testing.T) {
	fake := newFakeDeepSeek(t, func(call int, body map[string]any) (int, []string) {
		if call == 1 {
			return http.StatusOK, sseToolCall("call_routine", "propose_routine",
				`{"name":"每日早报","bot":"研究员","cron":"0 8 * * *","prompt":"汇总今天的行业新闻"}`)
		}
		return http.StatusOK, sseText("已提交，等待你确认。", "stop", 20, 8)
	})
	client := newAgentClient(t, fake.Server.URL)
	userID := createUser(t, client, "routine-proposal@example.com")
	workspaceID := createWorkspace(t, client, userID, "提议办公室")
	researchDepartmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	_ = createBot(t, client, workspaceID, researchDepartmentID, "研究员")
	headDepartmentID, err := db.SelectOne[string](client.Context(),
		`insert into departments (workspace_id, name, kind, floor_index, color, description)
		 values (cast(? as uuid), '总裁办公室', 'head', 2, '#5c8fd6', '总裁办公室')
		 returning id::text`,
		workspaceID,
	)
	if err != nil {
		t.Fatal(err)
	}
	headBotID, err := db.SelectOne[string](client.Context(),
		`insert into bots (
		   workspace_id, department_id, role, name, instructions, tool_keys, app_keys,
		   avatar, model, status, status_detail
		 ) values (
		   cast(? as uuid), cast(? as uuid), 'head', '幕僚长', '', '[]'::jsonb, '[]'::jsonb,
		   cast(? as jsonb), 'deepseek-chat', 'resting', 'Resting'
		 ) returning id::text`,
		workspaceID, headDepartmentID, `{"shape":"sphere","color":"#5c8fd6"}`,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := actions.RunChatStream(client.Context(), userID, headBotID, actions.ChatInputMessage{
		ID: "user-routine", Role: "user",
		Parts: []map[string]any{{"type": "text", "text": "每天早上给我新闻简报"}},
	}, func(map[string]any) error { return nil }); err != nil {
		t.Fatal(err)
	}
	itemID, err := db.SelectOne[string](client.Context(),
		`select id::text from inbox_items
		 where workspace_id = cast(? as uuid) and action = 'create_routine' and status = 'pending'`,
		workspaceID,
	)
	if err != nil {
		t.Fatal(err)
	}

	approvalURI := "/api/v1/inbox/" + itemID + "/approval"
	signed(client, userID, http.MethodPost, approvalURI).
		PostJSON(approvalURI, map[string]any{
			"decision": "approve",
			"edits":    []map[string]string{{"name": "每日新闻早报"}},
		}).
		AssertOK()

	routine, err := db.SelectOne[struct {
		Name    string `db:"name"`
		Enabled bool   `db:"enabled"`
		HasNext bool   `db:"has_next"`
	}](client.Context(),
		`select name, enabled, next_run_at is not null as has_next
		 from routines where workspace_id = cast(? as uuid)`,
		workspaceID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if routine.Name != "每日新闻早报" || !routine.Enabled || !routine.HasNext {
		t.Fatalf("routine = %#v", routine)
	}
	signed(client, userID, http.MethodPost, approvalURI).
		PostJSON(approvalURI, map[string]any{"decision": "approve"}).
		AssertStatus(http.StatusConflict)
}

func assertEventType(t *testing.T, events []map[string]any, eventType string) {
	t.Helper()
	for _, event := range events {
		if event["type"] == eventType {
			return
		}
	}
	t.Fatalf("event %q not found in %#v", eventType, events)
}

func textFromStoredParts(parts []map[string]any) string {
	result := ""
	for _, part := range parts {
		if part["type"] == "text" {
			value, _ := part["text"].(string)
			result += value
		}
	}
	return result
}
