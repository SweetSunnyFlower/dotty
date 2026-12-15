package feature_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/actions"
	"app/models"
	sandboxfs "app/support/sandbox"
	"app/tests"
)

func TestSandboxTaskWithoutGitHubWritesFilesAndOffersDownload(t *testing.T) {
	args, err := json.Marshal(map[string]any{
		"path": "output/result.txt", "content": "sandbox works\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	fake := newFakeDeepSeek(t, func(call int, _ map[string]any) (int, []string) {
		switch call {
		case 1:
			return http.StatusOK, sseToolCall("call_sandbox", "run_sandbox_task",
				`{"instructions":"在工作目录生成 output/result.txt，内容为 sandbox works，并运行命令读取验证。"}`)
		case 2:
			return http.StatusOK, sseToolCall("call_write", "write_file", string(args))
		case 3:
			return http.StatusOK, sseToolCall("call_run", "run_command",
				`{"command":"test -f output/result.txt && cat output/result.txt"}`)
		case 4:
			return http.StatusOK, sseToolCall("call_finish", "finish",
				`{"summary":"已生成 output/result.txt 并验证内容。"}`)
		default:
			return http.StatusOK, sseText("沙箱文件已生成，可以下载。", "stop", 28, 12)
		}
	})
	container, state := fakeContainerBinary(t)
	root := t.TempDir()
	client := sandboxTestClient(t, fake.Server.URL, container, root, state)
	userID := createUser(t, client, "sandbox-chat@example.com")
	workspaceID := createWorkspace(t, client, userID, "沙箱办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "文件助手")

	var events []map[string]any
	if err := actions.RunChatStream(client.Context(), userID, botID, actions.ChatInputMessage{
		ID: "sandbox-user-1", Role: "user",
		Parts: []map[string]any{{"type": "text", "text": "生成一个文件并验证"}},
	}, func(event map[string]any) error {
		events = append(events, event)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	assertEventType(t, events, "tool-output-available")
	if fake.calls != 5 {
		t.Fatalf("DeepSeek calls = %d, want 5", fake.calls)
	}
	if !toolOffered(fake.Bodies[0], "run_sandbox_task") {
		t.Fatal("run_sandbox_task was not offered to the chat model")
	}

	output := lastToolOutput(t, client, botID, "run_sandbox_task")
	if ok, _ := output["ok"].(bool); !ok {
		t.Fatalf("sandbox output = %#v", output)
	}
	sessionID, _ := output["sandboxId"].(string)
	if sessionID == "" {
		t.Fatalf("sandbox id missing: %#v", output)
	}
	if got, _ := output["downloadUrl"].(string); got != "/workspace/"+workspaceID+"/sandboxes/"+sessionID+"/archive" {
		t.Fatalf("downloadUrl = %q", got)
	}
	if count, _ := output["fileCount"].(float64); count < 1 {
		t.Fatalf("fileCount = %v, output = %#v", output["fileCount"], output)
	}
	files, _ := output["files"].([]any)
	if !containsString(files, "output/result.txt") {
		t.Fatalf("files = %#v", files)
	}

	stored, err := os.ReadFile(filepath.Join(sandboxfs.Directory(root, workspaceID, sessionID), "output", "result.txt"))
	if err != nil || string(stored) != "sandbox works\n" {
		t.Fatalf("sandbox file = %q, err = %v", stored, err)
	}
	sessionBot, err := db.SelectOne[string](client.Context(),
		`select bot_id::text from sandbox_sessions where id = cast(? as uuid)`, sessionID)
	if err != nil || sessionBot != botID {
		t.Fatalf("sandbox session bot = %q, err = %v", sessionBot, err)
	}
	usage, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from ai_usages
		 where workspace_id = cast(? as uuid) and kind = 'code' and reference_id = ?`,
		workspaceID, sessionID)
	if err != nil || usage != 3 {
		t.Fatalf("sandbox AI usage = %d, err = %v", usage, err)
	}
}

func TestSandboxToolIsHiddenWhenDisabled(t *testing.T) {
	fake := newFakeDeepSeek(t, func(int, map[string]any) (int, []string) {
		return http.StatusOK, sseText("未使用沙箱。", "stop", 8, 4)
	})
	client := tests.New(t, laraveltest.Env(map[string]string{
		"DEEPSEEK_API_KEY":  "test-key",
		"DEEPSEEK_BASE_URL": fake.Server.URL,
		"SANDBOX_ENABLED":   "false",
	}))
	userID := createUser(t, client, "sandbox-off@example.com")
	workspaceID := createWorkspace(t, client, userID, "无沙箱办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "助理")

	if err := actions.RunChatStream(client.Context(), userID, botID, actions.ChatInputMessage{
		ID: "sandbox-off-user", Role: "user",
		Parts: []map[string]any{{"type": "text", "text": "你好"}},
	}, func(map[string]any) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if toolOffered(fake.Bodies[0], "run_sandbox_task") {
		t.Fatal("run_sandbox_task should not be offered when the sandbox is disabled")
	}
}

func TestSandboxArchiveOnlyAllowsWorkspaceOwner(t *testing.T) {
	root := t.TempDir()
	client := tests.New(t, laraveltest.Env(map[string]string{
		"DOTTY_SANDBOX_ROOT": root,
	}))
	ownerID := createUser(t, client, "sandbox-owner@example.com")
	otherID := createUser(t, client, "sandbox-other@example.com")
	workspaceID := createWorkspace(t, client, ownerID, "下载沙箱")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "文件助手")
	sessionID, err := db.SelectOne[string](client.Context(),
		`insert into sandbox_sessions (workspace_id, bot_id)
		 values (cast(? as uuid), cast(? as uuid)) returning id::text`,
		workspaceID, botID)
	if err != nil {
		t.Fatal(err)
	}
	dir := sandboxfs.Directory(root, workspaceID, sessionID)
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "hello.txt"), []byte("hello sandbox"), 0o644); err != nil {
		t.Fatal(err)
	}

	uri := "/workspace/" + workspaceID + "/sandboxes/" + sessionID + "/archive"
	client.NewBrowser().WithoutRedirects().Get(uri).AssertRedirect("/login")
	verifiedAt := date.Now(client.Context())
	response := client.ActingAs(&models.User{ID: ownerID, Email: "sandbox-owner@example.com", EmailVerifiedAt: &verifiedAt}).
		Get(uri).
		AssertOK().
		AssertDownload("dotty-sandbox-" + sessionID[:8] + ".zip")
	reader, err := zip.NewReader(bytes.NewReader([]byte(response.Body)), int64(len(response.Body)))
	if err != nil {
		t.Fatal(err)
	}
	if len(reader.File) != 1 || reader.File[0].Name != "docs/hello.txt" {
		t.Fatalf("archive entries = %#v", reader.File)
	}
	client.NewBrowser().ActingAs(&models.User{ID: otherID, Email: "sandbox-other@example.com", EmailVerifiedAt: &verifiedAt}).
		Get(uri).
		AssertNotFound()
}

func TestSandboxRunsInRealDockerWhenEnabled(t *testing.T) {
	if os.Getenv("DOTTY_SANDBOX_INTEGRATION") != "1" {
		t.Skip("set DOTTY_SANDBOX_INTEGRATION=1 to run the Docker integration test")
	}
	fileArgs, _ := json.Marshal(map[string]any{
		"path": "hello.py", "content": "print('sandbox-ok')\n",
	})
	fake := newFakeDeepSeek(t, func(call int, _ map[string]any) (int, []string) {
		switch call {
		case 1:
			return http.StatusOK, sseToolCall("call_sandbox", "run_sandbox_task",
				`{"instructions":"在沙箱中创建 hello.py，运行 python3 hello.py 验证输出为 sandbox-ok。"}`)
		case 2:
			return http.StatusOK, sseToolCall("call_write", "write_file", string(fileArgs))
		case 3:
			return http.StatusOK, sseToolCall("call_run", "run_command", `{"command":"python3 hello.py"}`)
		case 4:
			return http.StatusOK, sseToolCall("call_finish", "finish",
				`{"summary":"已创建 hello.py，并通过 python3 hello.py 验证输出 sandbox-ok。"}`)
		default:
			return http.StatusOK, sseText("沙箱执行和验证已完成。", "stop", 24, 10)
		}
	})
	root := t.TempDir()
	client := tests.New(t, laraveltest.Env(map[string]string{
		"DEEPSEEK_API_KEY":      "test-key",
		"DEEPSEEK_BASE_URL":     fake.Server.URL,
		"SANDBOX_ENABLED":       "true",
		"CONTAINER_BIN":         "docker",
		"SANDBOX_IMAGE":         "localhost/dotty-sandbox:latest",
		"DOTTY_SANDBOX_ROOT":    root,
		"BACKEND_SHARED_SECRET": testBackendSecret,
	}))
	userID := createUser(t, client, "sandbox-docker@example.com")
	workspaceID := createWorkspace(t, client, userID, "真实沙箱办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "文件助手")

	if err := actions.RunChatStream(client.Context(), userID, botID, actions.ChatInputMessage{
		ID: "sandbox-docker-user", Role: "user",
		Parts: []map[string]any{{"type": "text", "text": "在沙箱里创建并运行 Python 文件"}},
	}, func(map[string]any) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if fake.calls != 5 {
		t.Fatalf("DeepSeek calls = %d, want 5", fake.calls)
	}
	output := lastToolOutput(t, client, botID, "run_sandbox_task")
	if ok, _ := output["ok"].(bool); !ok {
		t.Fatalf("sandbox output = %#v", output)
	}
	sessionID, _ := output["sandboxId"].(string)
	content, err := os.ReadFile(filepath.Join(sandboxfs.Directory(root, workspaceID, sessionID), "hello.py"))
	if err != nil || string(content) != "print('sandbox-ok')\n" {
		t.Fatalf("hello.py = %q, err = %v", content, err)
	}
	if !bodyHasToolResult(fake.Bodies[3], "sandbox-ok") {
		t.Fatal("nested agent did not receive the real command output")
	}
}

func sandboxTestClient(t testing.TB, deepSeekURL, containerBin, root, state string) *laraveltest.Client {
	t.Helper()
	t.Setenv("FAKE_DOCKER_STATE", state)
	return tests.New(t, laraveltest.Env(map[string]string{
		"DEEPSEEK_API_KEY":   "test-key",
		"DEEPSEEK_BASE_URL":  deepSeekURL,
		"SANDBOX_ENABLED":    "true",
		"CONTAINER_BIN":      containerBin,
		"SANDBOX_IMAGE":      "localhost/dotty-sandbox:latest",
		"DOTTY_SANDBOX_ROOT": root,
	}))
}

func fakeContainerBinary(t testing.TB) (string, string) {
	t.Helper()
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "docker")
	script := `#!/bin/sh
set -eu
state="${FAKE_DOCKER_STATE:?}"
cmd="${1:-}"
shift || true
case "$cmd" in
image)
  exit 0
  ;;
run)
  name=""
  host=""
  while [ "$#" -gt 0 ]; do
    case "$1" in
      -d|--read-only)
        shift
        ;;
      --name)
        name="$2"
        shift 2
        ;;
      -v)
        host="${2%%:*}"
        shift 2
        ;;
      --network|--memory|--cpus|--pids-limit|--tmpfs|--security-opt|--cap-drop|--env|-w)
        shift 2
        ;;
      *)
        break
        ;;
    esac
  done
  if [ -z "$name" ] || [ -z "$host" ]; then
    exit 1
  fi
  mkdir -p "$state/$name"
  printf '%s' "$host" > "$state/$name/workspace"
  ;;
exec)
  if [ "${1:-}" = "-i" ]; then
    shift
  fi
  name="$1"
  shift
  host="$(cat "$state/$name/workspace")"
  cd "$host"
  exec "$@"
  ;;
rm)
  while [ "$#" -gt 0 ]; do
    case "$1" in
      -f)
        shift
        ;;
      *)
        rm -rf "$state/$1"
        shift
        ;;
    esac
  done
  ;;
*)
  exit 1
  ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, state
}

func toolOffered(body map[string]any, name string) bool {
	tools, _ := body["tools"].([]any)
	for _, raw := range tools {
		tool, _ := raw.(map[string]any)
		function, _ := tool["function"].(map[string]any)
		if function["name"] == name {
			return true
		}
	}
	return false
}

func lastToolOutput(t testing.TB, client *laraveltest.Client, botID, toolName string) map[string]any {
	t.Helper()
	rows, err := db.Select[struct {
		Parts db.JSON[[]map[string]any] `db:"parts"`
	}](client.Context(),
		`select parts from messages
		 where bot_id = cast(? as uuid) and role = 'assistant'
		 order by created_at desc limit 1`,
		botID)
	if err != nil || len(rows) == 0 {
		t.Fatalf("assistant message not found: %v", err)
	}
	for _, part := range rows[0].Parts.V {
		if part["type"] != "tool-"+toolName || part["state"] != "output-available" {
			continue
		}
		output, _ := part["output"].(map[string]any)
		if output != nil {
			return output
		}
	}
	t.Fatalf("tool output %q not found in %#v", toolName, rows[0].Parts.V)
	return nil
}

func bodyHasToolResult(body map[string]any, text string) bool {
	messages, _ := body["messages"].([]any)
	for _, raw := range messages {
		message, _ := raw.(map[string]any)
		content, _ := message["content"].(string)
		if message["role"] == "tool" && strings.Contains(content, text) {
			return true
		}
	}
	return false
}

func containsString(values []any, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
