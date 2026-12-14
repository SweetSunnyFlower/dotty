package actions

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"

	"app/services"
	"app/support/deepseek"
	"app/support/githubapp"
)

const perRunCapCents = 200

type codeSession struct {
	root         string
	workspace    string
	container    string
	containerBin string
	image        string
	runtime      string
}

func runCodeTaskTool(chat *AgentContext, tc ToolContext) AgentTool {
	return AgentTool{
		Spec: ToolSpec{
			Name: "run_code_task",
			Description: "修改 GitHub 仓库中的代码：克隆到隔离沙箱，Agent 编辑文件并运行命令，Dotty 随后测试、提交、推送并打开草稿 PR。" +
				"请给出完整要求，包含仓库、Issue/PR 编号和要改什么。",
			Parameters: objectSchema(map[string]any{
				"repo":         map[string]any{"type": "string", "minLength": 3, "maxLength": 201, "description": `"owner/name"`},
				"instructions": map[string]any{"type": "string", "minLength": 10, "maxLength": 8000, "description": "要改什么、如何验证以及全部细节"},
				"issue":        map[string]any{"type": "integer", "minimum": 1, "description": "Issue 编号，可选"},
				"pr":           map[string]any{"type": "integer", "minimum": 1, "description": "已有 Pull Request 编号，可选"},
				"baseBranch":   map[string]any{"type": "string", "maxLength": 200, "description": "基础分支，可选"},
			}, []string{"repo", "instructions"}),
		},
		Execute: func(ctx context.Context, args map[string]any) (any, error) {
			return executeCodeRun(ctx, chat, tc, args)
		},
	}
}

func executeCodeRun(ctx context.Context, chat *AgentContext, tc ToolContext, args map[string]any) (result any, returnErr error) {
	svc := services.From(ctx)
	if !svc.SandboxEnabled {
		return map[string]any{"ok": false, "error": "代码沙箱尚未启用，请设置 SANDBOX_ENABLED=true。"}, nil
	}
	repo := stringArg(args, "repo")
	instructions := strings.TrimSpace(stringArg(args, "instructions"))
	owner, name, full, ok := githubapp.ParseRepo(repo)
	if !ok || len(instructions) < 10 {
		return map[string]any{"ok": false, "error": "仓库名称或任务说明无效。"}, nil
	}
	issueNumber := intArg(args, "issue", 0)
	prNumber := intArg(args, "pr", 0)
	baseBranch := strings.TrimSpace(stringArg(args, "baseBranch"))

	client, installationID, err := githubClient(ctx, chat)
	if err != nil {
		return githubFailure(err, full), nil
	}
	readToken, err := client.InstallationToken(ctx, installationID, name, githubapp.ReadPermissions)
	if err != nil {
		return githubFailure(err, full), nil
	}
	writeToken, err := client.InstallationToken(ctx, installationID, name, githubapp.Permissions{
		"metadata": "read", "contents": "write", "pull_requests": "write", "issues": "write",
	})
	if err != nil {
		return githubFailure(err, full), nil
	}

	var meta struct {
		DefaultBranch string `json:"default_branch"`
		Archived      bool   `json:"archived"`
	}
	metaPayload, err := client.API(ctx, readToken, http.MethodGet, "/repos/"+owner+"/"+name, nil, nil)
	if err != nil {
		return githubFailure(err, full), nil
	}
	_ = json.Unmarshal(metaPayload, &meta)
	if meta.Archived {
		return map[string]any{"ok": false, "error": full + " 已归档，不能修改。"}, nil
	}

	cloneRef := baseBranch
	if cloneRef == "" {
		cloneRef = meta.DefaultBranch
	}
	var existingPRURL string
	var existingPRBranch string
	if prNumber > 0 {
		payload, err := client.API(ctx, readToken, http.MethodGet, "/repos/"+owner+"/"+name+"/pulls/"+strconv.Itoa(prNumber), nil, nil)
		if err != nil {
			return githubFailure(err, full), nil
		}
		var pr struct {
			State   string `json:"state"`
			HTMLURL string `json:"html_url"`
			Head    struct {
				Ref  string `json:"ref"`
				Repo *struct {
					FullName string `json:"full_name"`
				} `json:"repo"`
			} `json:"head"`
			Base struct {
				Ref string `json:"ref"`
			} `json:"base"`
		}
		_ = json.Unmarshal(payload, &pr)
		if pr.State != "open" || pr.Head.Repo == nil || pr.Head.Repo.FullName != full || !strings.HasPrefix(pr.Head.Ref, "dotty/") {
			return map[string]any{"ok": false, "error": "Dotty 只能更新自己创建的、仍然打开的 Pull Request。"}, nil
		}
		existingPRURL = pr.HTMLURL
		existingPRBranch = pr.Head.Ref
		cloneRef = pr.Head.Ref
	}

	remaining, err := engineeringBudgetRemaining(ctx, chat.Bot.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if remaining < 5 {
		return map[string]any{"ok": false, "error": "今日工程额度已用完，请明天再试或提高额度。"}, nil
	}

	var taskID any
	if tc.TaskID != "" {
		taskID = tc.TaskID
	}
	codeRunID, err := db.SelectOne[string](ctx,
		`insert into code_runs (
		   workspace_id, task_id, bot_id, job_id, repo, issue_number, pr_number, instructions
		 ) values (
		   cast(? as uuid), cast(? as uuid), cast(? as uuid), ?, ?, ?, ?, ?
		 ) returning id::text`,
		chat.Bot.WorkspaceID, taskID, chat.Bot.ID, tc.RunID, full,
		nullablePositive(issueNumber), nullablePositive(prNumber), truncateRunes(instructions, 20000),
	)
	if err != nil {
		return map[string]any{"ok": false, "error": "启动代码运行失败，请稍后重试。"}, nil
	}

	costCents := 0.0
	steps := 0
	fail := func(message string) (any, error) {
		_, _ = db.Exec(ctx,
			`update code_runs set status = 'failed', error = ?, steps = ?, cost_cents = ?, finished_at = now()
			 where id = cast(? as uuid)`,
			truncateRunes(message, 2000), steps, costCents, codeRunID,
		)
		_ = logTaskActivity(ctx, chat.Bot.WorkspaceID, chat.Bot.ID, tc.TaskID, "code_run_failed",
			truncateRunes("代码运行失败："+message, 500))
		return map[string]any{"ok": false, "error": message, "costCents": costCents}, nil
	}

	rootBase := svc.SandboxRoot
	if rootBase == "" {
		rootBase = os.TempDir()
	}
	root, err := os.MkdirTemp(rootBase, "dotty-code-*")
	if err != nil {
		return fail("无法创建临时工作目录。")
	}
	defer os.RemoveAll(root)

	basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + readToken))
	cloneURL := "https://github.com/" + owner + "/" + name + ".git"
	if _, err := runGit(ctx, root, basic, "clone", "--depth", "1", "--branch", cloneRef, cloneURL, "repo"); err != nil {
		return fail("克隆仓库失败：" + err.Error())
	}
	repoDir := filepath.Join(root, "repo")
	if err := appendLocalExcludes(repoDir); err != nil {
		return fail("配置沙箱排除规则失败：" + err.Error())
	}
	if prNumber > 0 {
		_, _ = git(repoDir, basic, "fetch", "--depth", "1", "origin", cloneRef)
		_, _ = git(repoDir, basic, "checkout", cloneRef)
	}

	contextText := instructions
	if issueNumber > 0 {
		if payload, err := client.API(ctx, readToken, http.MethodGet,
			"/repos/"+owner+"/"+name+"/issues/"+strconv.Itoa(issueNumber), nil, nil); err == nil {
			var issue struct {
				Title string `json:"title"`
				Body  string `json:"body"`
			}
			_ = json.Unmarshal(payload, &issue)
			contextText += "\n\nIssue #" + strconv.Itoa(issueNumber) + ": " + issue.Title + "\n" + issue.Body
		}
	}
	if prNumber > 0 {
		preview, err := pullRequestPreview(ctx, githubRepoAuth{token: readToken, owner: owner, name: name, full: full}, prNumber, "squash")
		if err == nil {
			contextText += fmt.Sprintf("\n\nPull Request #%d: %v", prNumber, preview["title"])
		}
	}

	image, runtimeName := sandboxImage(repoDir, *svc)
	containerName := "dotty-code-" + randomHex(6)
	containerArgs := []string{
		"run", "-d", "--name", containerName,
		"--network", "none", "--memory", "2g", "--cpus", "1", "--pids-limit", "256",
		"--read-only", "--tmpfs", "/tmp:rw,size=512m",
		"--security-opt", "no-new-privileges", "--cap-drop", "ALL",
		"--env", "HOME=/tmp/home",
		"-v", repoDir + ":/workspace", "-w", "/workspace", image,
		"sh", "-c", "mkdir -p /tmp/home && exec tail -f /dev/null",
	}
	if output, err := exec.CommandContext(ctx, svc.ContainerBin, containerArgs...).CombinedOutput(); err != nil {
		return fail("启动代码沙箱失败：" + strings.TrimSpace(string(output)))
	}
	session := codeSession{
		root: root, workspace: repoDir, container: containerName,
		containerBin: svc.ContainerBin, image: image, runtime: runtimeName,
	}
	defer exec.Command(svc.ContainerBin, "rm", "-f", containerName).Run()

	summary, err := codeAgentLoop(ctx, session, chat, contextText, &steps, &costCents)
	if err != nil {
		return fail(err.Error())
	}
	testCommand := detectTestCommand(session)
	tests := "none"
	testOutput := ""
	if testCommand != "" {
		output, err := session.run(ctx, 15*time.Minute, testCommand)
		testOutput = truncateRunes(output, 8000)
		if err != nil {
			tests = "failed"
		} else {
			tests = "passed"
		}
	}

	if _, err := git(repoDir, "", "add", "-A"); err != nil {
		return fail("收集代码变更失败：" + err.Error())
	}
	statusOutput, _ := git(repoDir, "", "status", "--porcelain")
	if strings.TrimSpace(statusOutput) == "" {
		_, _ = db.Exec(ctx,
			`update code_runs set status = 'no_changes', tests = ?, test_command = ?, test_output = ?,
			 summary = ?, steps = ?, cost_cents = ?, finished_at = now() where id = cast(? as uuid)`,
			tests, testCommand, testOutput, truncateRunes(summary, 8000), steps, costCents, codeRunID,
		)
		return map[string]any{
			"ok": true, "status": "no_changes", "summary": summary, "tests": tests,
			"costCents": costCents,
			"note":      "没有任何文件变更，所以没有创建 Pull Request。请在报告中说明原因。",
		}, nil
	}

	filesChanged, additions, deletions := diffStats(repoDir)
	branch := existingPRBranch
	if branch == "" {
		slug := slugify(truncateRunes(strings.Split(instructions, "\n")[0], 40))
		suffix := tc.TaskID
		if len(suffix) > 8 {
			suffix = suffix[:8]
		}
		branch = "dotty/" + slug + "-" + suffix
	}
	if _, err := git(repoDir, "", "checkout", "-B", branch); err != nil {
		return fail("创建分支失败：" + err.Error())
	}
	if _, err := git(repoDir, "",
		"-c", "user.name=Dotty", "-c", "user.email=dotty@users.noreply.github.com",
		"commit", "-m", "Dotty: "+truncateRunes(strings.Split(instructions, "\n")[0], 72)); err != nil {
		return fail("提交代码失败：" + err.Error())
	}
	writeBasic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + writeToken))
	if _, err := runGit(ctx, repoDir, writeBasic, "push", "origin", "HEAD:refs/heads/"+branch); err != nil {
		return fail("推送分支失败：" + err.Error())
	}

	prURL := existingPRURL
	prTitle := ""
	if prNumber == 0 {
		prTitle = "Dotty: " + truncateRunes(strings.Split(instructions, "\n")[0], 80)
		body := fmt.Sprintf("%s\n\n## 测试\n- 结果：%s\n- 命令：%s\n\n由 Dotty 沙箱生成。", summary, tests, testCommand)
		payload, err := client.API(ctx, writeToken, http.MethodPost, "/repos/"+owner+"/"+name+"/pulls",
			map[string]any{"title": prTitle, "head": branch, "base": meta.DefaultBranch, "body": body, "draft": true}, nil)
		if err != nil {
			return fail("创建草稿 PR 失败：" + err.Error())
		}
		var created struct {
			Number  int    `json:"number"`
			HTMLURL string `json:"html_url"`
		}
		_ = json.Unmarshal(payload, &created)
		prNumber = created.Number
		prURL = created.HTMLURL
	}
	_, _ = db.Exec(ctx,
		`update code_runs set status = 'succeeded', branch = ?, pr_number = ?, pr_url = ?, pr_state = 'open',
		 tests = ?, test_command = ?, test_output = ?, summary = ?, files_changed = ?, additions = ?,
		 deletions = ?, steps = ?, cost_cents = ?, finished_at = now() where id = cast(? as uuid)`,
		branch, nullablePositive(prNumber), prURL, tests, testCommand, testOutput,
		truncateRunes(summary, 8000), filesChanged, additions, deletions, steps, costCents, codeRunID,
	)
	_ = logTaskActivity(ctx, chat.Bot.WorkspaceID, chat.Bot.ID, tc.TaskID, "code",
		fmt.Sprintf("代码运行完成，Pull Request #%d", prNumber))
	return map[string]any{
		"ok": true, "status": "succeeded", "summary": summary, "prUrl": prURL, "prNumber": prNumber,
		"branch": branch, "tests": tests, "testCommand": testCommand, "testOutput": testOutput,
		"filesChanged": filesChanged, "costCents": round4(costCents),
		"note": "请在报告中给出 Pull Request 链接" + map[bool]string{true: "，说明测试失败和关键错误", false: ""}[tests == "failed"] + "以及修改内容。合并前需要用户批准。",
	}, nil
}

func codeAgentLoop(ctx context.Context, session codeSession, chat *AgentContext, task string, steps *int, cost *float64) (string, error) {
	system := fmt.Sprintf(`你是 Dotty 的工程 Bot，正在一个无网络的 %s 代码沙箱中工作。
仓库位于 /workspace。请检查代码、完成修改并运行必要测试。只修改仓库内文件，不要尝试读取凭据或访问网络。
完成后调用 finish 给出简短总结。`, session.runtime)
	messages := []deepseek.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: task},
	}
	tools := codeAgentTools()
	lastText := ""
	for *steps < 40 {
		result, err := services.From(ctx).DeepSeek.StreamStep(ctx, chat.Bot.Model, messages, tools, nil, nil)
		if err != nil {
			return "", err
		}
		*steps++
		*cost = round4(*cost + estimateStepCostCents(chat.Bot.Model, result.Usage))
		lastText = result.Content
		assistant := deepseek.Message{Role: "assistant"}
		if result.Content != "" {
			assistant.Content = result.Content
		}
		if len(result.ToolCalls) > 0 {
			assistant.ToolCalls = result.ToolCalls
		}
		messages = append(messages, assistant)
		if len(result.ToolCalls) == 0 {
			break
		}
		for _, call := range result.ToolCalls {
			args, parseErr := parseToolArguments(call.Function.Arguments)
			var output any
			if call.Function.Name == "finish" {
				summary := stringArg(args, "summary")
				if strings.TrimSpace(summary) == "" {
					summary = lastText
				}
				if strings.TrimSpace(summary) == "" {
					summary = "代码修改完成。"
				}
				return summary, nil
			}
			if parseErr != nil {
				output = map[string]any{"ok": false, "error": "工具参数不是有效的 JSON。"}
			} else {
				output = session.executeTool(ctx, call.Function.Name, args)
			}
			messages = append(messages, deepseek.Message{
				Role: "tool", Name: call.Function.Name, ToolCallID: call.ID, Content: toolOutputJSON(output),
			})
		}
	}
	if strings.TrimSpace(lastText) == "" {
		lastText = "代码修改完成。"
	}
	return lastText, nil
}

func codeAgentTools() []deepseek.Tool {
	specs := []ToolSpec{
		{Name: "run_command", Description: "在沙箱仓库目录运行 shell 命令", Parameters: objectSchema(map[string]any{
			"command": map[string]any{"type": "string"}, "timeoutSeconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 900, "default": 120},
		}, []string{"command"})},
		{Name: "list_files", Description: "列出仓库文件", Parameters: objectSchema(map[string]any{"path": map[string]any{"type": "string", "default": "."}}, nil)},
		{Name: "search", Description: "在仓库中搜索文本", Parameters: objectSchema(map[string]any{"query": map[string]any{"type": "string"}}, []string{"query"})},
		{Name: "read_file", Description: "读取仓库文件", Parameters: objectSchema(map[string]any{"path": map[string]any{"type": "string"}}, []string{"path"})},
		{Name: "write_file", Description: "创建或覆盖仓库文件", Parameters: objectSchema(map[string]any{"path": map[string]any{"type": "string"}, "content": map[string]any{"type": "string"}}, []string{"path", "content"})},
		{Name: "edit_file", Description: "替换文件中的文本", Parameters: objectSchema(map[string]any{
			"path": map[string]any{"type": "string"}, "old_string": map[string]any{"type": "string"}, "new_string": map[string]any{"type": "string"},
			"replace_all": map[string]any{"type": "boolean", "default": false},
		}, []string{"path", "old_string", "new_string"})},
		{Name: "finish", Description: "完成代码修改并返回总结", Parameters: objectSchema(map[string]any{"summary": map[string]any{"type": "string"}}, []string{"summary"})},
	}
	tools := make([]deepseek.Tool, 0, len(specs))
	for _, spec := range specs {
		tools = append(tools, deepseek.Tool{Type: "function", Function: deepseek.ToolFunctionSpec{
			Name: spec.Name, Description: spec.Description, Parameters: spec.Parameters,
		}})
	}
	return tools
}

func (s codeSession) executeTool(ctx context.Context, name string, args map[string]any) any {
	switch name {
	case "run_command":
		timeout := time.Duration(intArg(args, "timeoutSeconds", 120)) * time.Second
		output, err := s.run(ctx, timeout, stringArg(args, "command"))
		if err != nil {
			return map[string]any{"ok": false, "exitCode": 1, "output": output, "error": err.Error()}
		}
		return map[string]any{"ok": true, "exitCode": 0, "output": truncateRunes(output, 12000)}
	case "list_files":
		path := stringArg(args, "path")
		if path == "" {
			path = "."
		}
		output, err := s.runArgs(ctx, 30*time.Second,
			[]string{"sh", "-c", `find "$1" -maxdepth 4 -not -path '*/.git/*' | head -300`, "dotty", path})
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		return map[string]any{"ok": true, "files": output}
	case "search":
		query := stringArg(args, "query")
		output, err := s.runArgs(ctx, 30*time.Second, []string{"sh", "-c", `grep -R -n -F -- "$1" . | head -200`, "dotty", query})
		if err != nil && output == "" {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		return map[string]any{"ok": true, "matches": truncateRunes(output, 12000)}
	case "read_file":
		content, err := s.readFile(ctx, stringArg(args, "path"))
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		return map[string]any{"ok": true, "content": truncateRunes(content, 40000)}
	case "write_file":
		if err := s.writeFile(ctx, stringArg(args, "path"), stringArg(args, "content")); err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		return map[string]any{"ok": true}
	case "edit_file":
		path := stringArg(args, "path")
		content, err := s.readFile(ctx, path)
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		oldText := stringArg(args, "old_string")
		newText := stringArg(args, "new_string")
		if oldText == "" || !strings.Contains(content, oldText) {
			return map[string]any{"ok": false, "error": "找不到要替换的原文。"}
		}
		replaceAll, _ := args["replace_all"].(bool)
		if replaceAll {
			content = strings.ReplaceAll(content, oldText, newText)
		} else {
			content = strings.Replace(content, oldText, newText, 1)
		}
		if err := s.writeFile(ctx, path, content); err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		return map[string]any{"ok": true}
	default:
		return map[string]any{"ok": false, "error": "未知工具：" + name}
	}
}

func (s codeSession) run(ctx context.Context, timeout time.Duration, command string) (string, error) {
	return s.runArgs(ctx, timeout, []string{"sh", "-c", command})
}

func (s codeSession) runArgs(ctx context.Context, timeout time.Duration, command []string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := append([]string{"exec", s.container}, command...)
	output, err := exec.CommandContext(runCtx, s.containerBin, args...).CombinedOutput()
	return string(output), err
}

func (s codeSession) readFile(ctx context.Context, path string) (string, error) {
	if !safeRepoPath(path) {
		return "", fmt.Errorf("路径必须位于仓库内")
	}
	return s.runArgs(ctx, 30*time.Second, []string{"sh", "-c", `cat -- "$1"`, "dotty", path})
}

func (s codeSession) writeFile(ctx context.Context, path, content string) error {
	if !safeRepoPath(path) {
		return fmt.Errorf("路径必须位于仓库内")
	}
	runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, s.containerBin, "exec", "-i", s.container,
		"sh", "-c", `mkdir -p "$(dirname "$1")" && cat > "$1"`, "dotty", path)
	cmd.Stdin = strings.NewReader(content)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s", strings.TrimSpace(stderr.String()))
	}
	return nil
}

func safeRepoPath(path string) bool {
	clean := filepath.Clean(path)
	return path != "" && clean != "." && !filepath.IsAbs(clean) && clean != ".." && !strings.HasPrefix(clean, "../")
}

func sandboxImage(repo string, svc services.Services) (string, string) {
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(repo, name))
		return err == nil
	}
	switch {
	case exists("package.json"):
		return svc.SandboxNode, "Node.js"
	case exists("pyproject.toml") || exists("requirements.txt"):
		return svc.SandboxPython, "Python"
	case exists("go.mod"):
		return svc.SandboxGolang, "Go"
	case exists("Cargo.toml"):
		return svc.SandboxRust, "Rust"
	case exists("Gemfile"):
		return svc.SandboxRuby, "Ruby"
	default:
		return svc.SandboxNode, "通用"
	}
}

func detectTestCommand(session codeSession) string {
	exists := func(name string) bool {
		return safeRepoPath(name) && sessionHasFile(session, name)
	}
	switch {
	case exists("package.json"):
		content, _ := session.readFile(context.Background(), "package.json")
		if strings.Contains(content, `"test"`) && !strings.Contains(content, "no test specified") {
			return "npm test"
		}
	case exists("go.mod"):
		return "go test ./..."
	case exists("pyproject.toml") || exists("pytest.ini"):
		return "pytest -q"
	case exists("Cargo.toml"):
		return "cargo test"
	case exists("Gemfile"):
		return "bundle exec rspec"
	}
	return ""
}

func sessionHasFile(session codeSession, name string) bool {
	output, err := session.runArgs(context.Background(), 10*time.Second, []string{"sh", "-c", `test -f "$1"`, "dotty", name})
	return err == nil && output == ""
}

func git(dir, basicAuth string, args ...string) (string, error) {
	return runGit(context.Background(), dir, basicAuth, args...)
}

func runGit(ctx context.Context, dir, basicAuth string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	if basicAuth != "" {
		cmd.Env = append(cmd.Env,
			"GIT_CONFIG_COUNT=1",
			"GIT_CONFIG_KEY_0=http.https://github.com/.extraheader",
			"GIT_CONFIG_VALUE_0=Authorization: Basic "+basicAuth,
		)
	}
	output, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(output)), err
}

func appendLocalExcludes(repo string) error {
	excludePath := filepath.Join(repo, ".git", "info", "exclude")
	file, err := os.OpenFile(excludePath, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = file.WriteString("\nnode_modules/\n.venv/\nvenv/\n__pycache__/\n.pytest_cache/\ntarget/\n.next/\n.turbo/\ncoverage/\n.DS_Store/\n")
	return err
}

func diffStats(repo string) (files, additions, deletions int) {
	output, _ := git(repo, "", "diff", "--cached", "--numstat")
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		files++
		if n, err := strconv.Atoi(fields[0]); err == nil {
			additions += n
		}
		if n, err := strconv.Atoi(fields[1]); err == nil {
			deletions += n
		}
	}
	return
}

var slugPattern = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(value string) string {
	slug := slugPattern.ReplaceAllString(strings.ToLower(value), "-")
	slug = strings.Trim(slug, "-")
	if slug == "" {
		slug = "change"
	}
	if len(slug) > 36 {
		slug = slug[:36]
	}
	return slug
}

func engineeringBudgetRemaining(ctx context.Context, workspaceID string) (float64, error) {
	capCents, err := db.SelectOne[float64](ctx,
		`select daily_engineering_cap_cents::float8 from workspaces where id = cast(? as uuid)`, workspaceID)
	if err != nil {
		return 0, err
	}
	now := time.Now().UTC()
	since := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	spent, err := db.SelectOne[float64](ctx,
		`select coalesce(sum(cost_cents), 0)::float8 from code_runs
		 where workspace_id = cast(? as uuid) and created_at >= ?`, workspaceID, since)
	if err != nil {
		return 0, err
	}
	return min(perRunCapCents, capCents-spent), nil
}

func nullablePositive(value int) any {
	if value > 0 {
		return value
	}
	return nil
}
