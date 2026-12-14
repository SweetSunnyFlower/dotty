package feature_test

import (
	"net/http"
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
	ensureTestQueue(t, client)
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
		`select count(*)::int from pgboss.job where name = 'bot-run' and data->>'taskId' is not null`)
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
		   cast(? as uuid), cast(? as uuid), 'head', '幕僚长', '', array[]::text[], array[]::text[],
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
