package deepseek

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/laraveltest"
)

func TestClientHasRequestTimeout(t *testing.T) {
	client := New("test-key", "")
	if client.timeout <= 0 {
		t.Fatal("DeepSeek client must have an overall request timeout")
	}
}

func TestStreamStepAccumulatesContentReasoningAndToolCalls(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("missing bearer token")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["model"] != "deepseek-chat" || body["stream"] != true {
			t.Errorf("unexpected request: %#v", body)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"reasoning_content":"先想"},"finish_reason":null}]}`)
		fmt.Fprintln(w)
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"你"},"finish_reason":null}]}`)
		fmt.Fprintln(w)
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"好"},"finish_reason":null}]}`)
		fmt.Fprintln(w)
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"create_task","arguments":"{\"title\":"}}]},"finish_reason":null}]}`)
		fmt.Fprintln(w)
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"测试\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":12,"completion_tokens":7,"total_tokens":19}}`)
		fmt.Fprintln(w)
		fmt.Fprintln(w, "data: [DONE]")
		fmt.Fprintln(w)
	}))
	defer server.Close()

	appClient := newTestApplication(t)
	client := New("test-key", server.URL)
	var text, reasoning string
	result, err := client.StreamStep(
		appClient.Context(),
		"deepseek-chat",
		[]Message{{Role: "user", Content: "hi"}},
		nil,
		func(delta string) error { text += delta; return nil },
		func(delta string) error { reasoning += delta; return nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	if text != "你好" || reasoning != "先想" {
		t.Fatalf("text=%q reasoning=%q", text, reasoning)
	}
	if result.Content != "你好" || result.Reasoning != "先想" {
		t.Fatalf("unexpected result: %#v", result)
	}
	if len(result.ToolCalls) != 1 {
		t.Fatalf("tool calls = %d", len(result.ToolCalls))
	}
	call := result.ToolCalls[0]
	if call.ID != "call_1" || call.Function.Name != "create_task" || call.Function.Arguments != `{"title":"测试"}` {
		t.Fatalf("unexpected tool call: %#v", call)
	}
	if result.Usage.PromptTokens != 12 || result.Usage.CompletionTokens != 7 || result.FinishReason != "tool_calls" {
		t.Fatalf("unexpected metadata: %#v", result)
	}
}

func TestStreamStepReturnsAPIErrorWithoutRetryingClientErrors(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		http.Error(w, `{"error":{"message":"bad key"}}`, http.StatusUnauthorized)
	}))
	defer server.Close()

	appClient := newTestApplication(t)
	client := New("bad-key", server.URL)
	_, err := client.StreamStep(appClient.Context(), "deepseek-chat", []Message{{Role: "user", Content: "hi"}}, nil, nil, nil)
	if err == nil {
		t.Fatal("expected an error")
	}
	if requests != 1 {
		t.Fatalf("requests = %d, want 1", requests)
	}
}

func newTestApplication(t *testing.T) *laraveltest.Client {
	return laraveltest.New(t,
		laravel.Options{Drivers: []db.Driver{postgres.Driver}},
		laraveltest.Env(map[string]string{"MAIL_MAILER": "log"}),
	)
}
