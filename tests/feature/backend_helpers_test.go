package feature_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/support/backendauth"
	"app/tests"
)

const testBackendSecret = "flower-bot-test-secret"

func newBackendClient(t testing.TB) *laraveltest.Client {
	return tests.New(t, laraveltest.Env(map[string]string{
		"BACKEND_SHARED_SECRET": testBackendSecret,
	}))
}

func newAgentClient(t testing.TB, deepSeekURL string) *laraveltest.Client {
	return tests.New(t, laraveltest.Env(map[string]string{
		"BACKEND_SHARED_SECRET": testBackendSecret,
		"DEEPSEEK_API_KEY":      "test-key",
		"DEEPSEEK_BASE_URL":     deepSeekURL,
	}))
}

func signed(client *laraveltest.Client, userID, method, requestURI string) *laraveltest.Client {
	timestamp, signature := backendauth.Sign(
		testBackendSecret,
		userID,
		method,
		requestURI,
		date.Now(client.Context()),
	)
	return client.
		WithHeader(backendauth.HeaderUserID, userID).
		WithHeader(backendauth.HeaderTimestamp, timestamp).
		WithHeader(backendauth.HeaderSignature, signature)
}

func createUser(t testing.TB, client *laraveltest.Client, email string) string {
	t.Helper()
	id, err := db.SelectOne[string](client.Context(),
		`insert into users (name, email, password) values (?, ?, '') returning id::text`,
		"Test User", email,
	)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func createWorkspace(t testing.TB, client *laraveltest.Client, ownerID, name string) string {
	t.Helper()
	id, err := db.SelectOne[string](client.Context(),
		`insert into workspaces (owner_id, name, icon) values (cast(? as uuid), ?, '🏢') returning id::text`,
		ownerID, name,
	)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func createDepartment(t testing.TB, client *laraveltest.Client, workspaceID, name string, floor int) string {
	t.Helper()
	id, err := db.SelectOne[string](client.Context(),
		`insert into departments (workspace_id, name, kind, floor_index, color, description)
		 values (cast(? as uuid), ?, 'custom', ?, '#5c8fd6', '测试楼层')
		 returning id::text`,
		workspaceID, name, floor,
	)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func createHeadDepartment(t testing.TB, client *laraveltest.Client, workspaceID, name string) string {
	t.Helper()
	id, err := db.SelectOne[string](client.Context(),
		`insert into departments (workspace_id, name, kind, floor_index, color, description)
		 values (cast(? as uuid), ?, 'head', 1, '#5c8fd6', '总裁办公室')
		 returning id::text`,
		workspaceID, name,
	)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func createBot(t testing.TB, client *laraveltest.Client, workspaceID, departmentID, name string) string {
	t.Helper()
	id, err := db.SelectOne[string](client.Context(),
		`insert into bots (
		   workspace_id, department_id, role, name, instructions, tool_keys, app_keys,
		   avatar, model, status, status_detail
		 ) values (
		   cast(? as uuid), cast(? as uuid), 'worker', ?, '', '[]'::jsonb, '[]'::jsonb,
		   cast(? as jsonb), 'deepseek-chat', 'resting', 'Resting'
		 ) returning id::text`,
		workspaceID, departmentID, name, `{"shape":"sphere","color":"#5c8fd6"}`,
	)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func createTask(t testing.TB, client *laraveltest.Client, workspaceID, botID, title, status, parentID string) string {
	t.Helper()
	var parent any
	if parentID != "" {
		parent = parentID
	}
	id, err := db.SelectOne[string](client.Context(),
		`insert into tasks (workspace_id, title, body, status, assignee_bot_id, parent_task_id, source)
		 values (cast(? as uuid), ?, '任务说明', ?, cast(? as uuid), cast(? as uuid), 'web')
		 returning id::text`,
		workspaceID, title, status, botID, parent,
	)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

type fakeCompletion func(call int, body map[string]any) (int, []string)

type fakeDeepSeekServer struct {
	Server *httptest.Server
	mu     sync.Mutex
	calls  int
	Bodies []map[string]any
}

func newFakeDeepSeek(t testing.TB, reply fakeCompletion) *fakeDeepSeekServer {
	t.Helper()
	fake := &fakeDeepSeekServer{}
	fake.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode DeepSeek request: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		fake.mu.Lock()
		fake.calls++
		call := fake.calls
		fake.Bodies = append(fake.Bodies, body)
		fake.mu.Unlock()
		status, chunks := reply(call, body)
		if status != http.StatusOK {
			http.Error(w, `{"error":{"message":"forced failure"}}`, status)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, chunk := range chunks {
			if _, err := fmt.Fprintln(w, chunk); err != nil {
				t.Errorf("write SSE chunk: %v", err)
				return
			}
		}
	}))
	t.Cleanup(fake.Server.Close)
	return fake
}

func sseText(text, finishReason string, promptTokens, completionTokens int) []string {
	return []string{
		fmt.Sprintf(`data: {"choices":[{"delta":{"content":%q},"finish_reason":null}]}`, text), "",
		fmt.Sprintf(
			`data: {"choices":[{"delta":{"content":""},"finish_reason":%q}],"usage":{"prompt_tokens":%d,"completion_tokens":%d,"total_tokens":%d}}`,
			finishReason, promptTokens, completionTokens, promptTokens+completionTokens,
		), "",
		"data: [DONE]", "",
	}
}

func sseToolCall(id, name, arguments string) []string {
	encodedArgs, _ := json.Marshal(arguments)
	return []string{
		fmt.Sprintf(
			`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":%q,"type":"function","function":{"name":%q,"arguments":%s}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":20,"completion_tokens":8,"total_tokens":28}}`,
			id, name, encodedArgs,
		), "",
		"data: [DONE]", "",
	}
}

type sseToolInvocation struct {
	ID        string
	Name      string
	Arguments string
}

func sseToolCalls(invocations ...sseToolInvocation) []string {
	toolCalls := make([]map[string]any, 0, len(invocations))
	for index, call := range invocations {
		toolCalls = append(toolCalls, map[string]any{
			"index": index, "id": call.ID, "type": "function",
			"function": map[string]any{"name": call.Name, "arguments": call.Arguments},
		})
	}
	payload, _ := json.Marshal(map[string]any{
		"choices": []map[string]any{{
			"delta": map[string]any{"tool_calls": toolCalls}, "finish_reason": "tool_calls",
		}},
		"usage": map[string]any{"prompt_tokens": 20, "completion_tokens": 8, "total_tokens": 28},
	})
	return []string{"data: " + string(payload), "", "data: [DONE]", ""}
}
