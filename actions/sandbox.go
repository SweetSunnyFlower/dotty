package actions

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/process"

	"app/models"
	"app/services"
	"app/support/deepseek"
	sandboxfs "app/support/sandbox"
)

const sandboxRuntimeName = "多语言（Node.js、Python、Go、Rust、Ruby）"

type sandboxRunSpec struct {
	SystemPrompt   string
	Task           string
	BudgetCents    float64
	UsageReference string
	UsageKeyPrefix string
	MaxSteps       int
	Steps          *int
	Cost           *float64
	DefaultSummary string
}

func runSandboxTaskTool(chat *AgentContext, tc ToolContext) AgentTool {
	return AgentTool{
		Spec: ToolSpec{
			Name: "run_sandbox_task",
			Description: "在隔离且无网络的多语言沙箱（Node.js、Python、Go、Rust、Ruby）中创建、读取和修改文件，并运行命令验证结果。" +
				"适合不依赖 GitHub 的脚本、数据处理、文档生成和小型项目；文件会在该 Bot 的沙箱中保留，并可打包下载。" +
				"请给出完整、可独立执行的说明，包含文件位置、期望产物和验证方式。",
			Parameters: objectSchema(map[string]any{
				"instructions": map[string]any{
					"type": "string", "minLength": 5, "maxLength": 12000,
					"description": "要完成的文件操作或代码任务，以及期望产物和验证方式",
				},
				"reset": map[string]any{
					"type": "boolean", "default": false,
					"description": "用户明确要求清空或重置该 Bot 的沙箱时设为 true",
				},
			}, []string{"instructions"}),
		},
		Execute: func(ctx context.Context, args map[string]any) (any, error) {
			return executeSandboxTask(ctx, chat, tc, args)
		},
	}
}

func executeSandboxTask(ctx context.Context, chat *AgentContext, tc ToolContext, args map[string]any) (any, error) {
	svc := services.From(ctx)
	if !svc.SandboxEnabled {
		return map[string]any{"ok": false, "error": "沙箱尚未启用，请设置 SANDBOX_ENABLED=true。"}, nil
	}
	instructions := strings.TrimSpace(stringArg(args, "instructions"))
	if count := utf8.RuneCountInString(instructions); count < 5 || count > 12000 {
		return map[string]any{"ok": false, "error": "沙箱任务说明需要 5 到 12,000 个字符。"}, nil
	}

	remaining, err := engineeringBudgetRemaining(ctx, chat.Bot.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if remaining < 5 {
		return map[string]any{"ok": false, "error": "今日工程额度已用完，请明天再试或提高额度。"}, nil
	}

	sessionID, err := ensureSandboxSession(ctx, chat)
	if err != nil {
		return map[string]any{"ok": false, "error": "无法初始化沙箱，请稍后重试。"}, nil
	}
	dir := sandboxfs.Directory(svc.SandboxRoot, chat.Bot.WorkspaceID, sessionID)
	if reset, _ := args["reset"].(bool); reset {
		if err := os.RemoveAll(dir); err != nil {
			return map[string]any{"ok": false, "error": "无法重置沙箱：" + err.Error(), "sandboxId": sessionID}, nil
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return map[string]any{"ok": false, "error": "无法创建沙箱工作目录：" + err.Error(), "sandboxId": sessionID}, nil
	}

	session, err := startSandboxContainer(ctx, *svc, dir, "dotty-sandbox")
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error(), "sandboxId": sessionID}, nil
	}
	defer session.stop(ctx)

	scope := tc.TurnID
	if scope == "" {
		scope = tc.RunID
	}
	if scope == "" {
		scope = tc.TaskID
	}
	if scope == "" {
		scope = randomHex(ctx, 4)
	}
	callID := toolCallIDFromContext(ctx)
	if callID == "" {
		callID = randomHex(ctx, 4)
	}
	usageKeyPrefix := fmt.Sprintf("sandbox:%s:%s", sessionID, truncateRunes(scope+":"+callID, 160))
	system := fmt.Sprintf(`你是 Dotty 的文件与代码执行助手，正在一个无网络的 %s 隔离沙箱中工作。
工作目录是 /workspace，该 Bot 之前生成的文件会保留在这里。请实际创建或修改文件，并在需要时运行命令验证结果。
只操作 /workspace 内的文件，不要尝试读取系统凭据、访问网络或控制容器。依赖安装无法联网，请优先使用标准库和镜像中预装的工具。
完成后调用 finish，说明生成或修改了哪些文件、执行了哪些验证，以及仍存在的问题。`, session.runtime)

	steps := 0
	cost := 0.0
	summary, runErr := runSandboxAgent(ctx, session, chat, sandboxRunSpec{
		SystemPrompt: system, Task: instructions, BudgetCents: remaining,
		UsageReference: sessionID, UsageKeyPrefix: usageKeyPrefix,
		MaxSteps: 40, Steps: &steps, Cost: &cost, DefaultSummary: "沙箱任务完成。",
	})
	files, truncated := sandboxfs.List(dir)
	if runErr != nil {
		return map[string]any{
			"ok": false, "sandboxId": sessionID, "error": runErr.Error(),
			"files": files, "fileCount": len(files), "filesTruncated": truncated,
			"costCents": round4(cost),
		}, nil
	}

	result := map[string]any{
		"ok": true, "sandboxId": sessionID, "summary": summary,
		"files": files, "fileCount": len(files), "filesTruncated": truncated,
		"costCents": round4(cost),
	}
	if len(files) > 0 {
		result["downloadUrl"] = "/workspace/" + chat.Bot.WorkspaceID + "/sandboxes/" + sessionID + "/archive"
		result["note"] = "产物已保存在该 Bot 的沙箱中。请在回复里提供 downloadUrl，并简要说明生成的文件和验证结果。"
	}
	return result, nil
}

func ensureSandboxSession(ctx context.Context, chat *AgentContext) (string, error) {
	session, _, err := model.UpdateOrCreate[models.SandboxSession](ctx,
		db.Values{"bot_id": chat.Bot.ID},
		db.Values{"workspace_id": chat.Bot.WorkspaceID, "updated_at": date.Now(ctx)},
	)
	if err != nil {
		return "", err
	}
	return session.ID, nil
}

func startSandboxContainer(ctx context.Context, svc services.Services, hostDir, namePrefix string) (sandboxSession, error) {
	containerBin := strings.TrimSpace(svc.ContainerBin)
	if containerBin == "" {
		containerBin = "docker"
	}
	image := strings.TrimSpace(svc.SandboxImage)
	if image == "" {
		image = "localhost/dotty-sandbox:latest"
	}
	if _, err := process.Timeout(30*time.Second).EnsureSuccessful().Run(ctx, containerBin, "image", "inspect", image); err != nil {
		return sandboxSession{}, fmt.Errorf("沙箱镜像不可用：%s，请先运行 CONTAINER_BIN=docker deploy/sandbox/build.sh", image)
	}

	containerName := namePrefix + "-" + randomHex(ctx, 6)
	args := []string{
		"run", "-d", "--name", containerName,
		"--network", "none", "--memory", "2g", "--cpus", "1", "--pids-limit", "256",
		"--read-only", "--tmpfs", "/tmp:rw,exec,size=512m",
		"--security-opt", "no-new-privileges", "--cap-drop", "ALL",
		"--env", "HOME=/tmp/home",
		"-v", hostDir + ":/workspace", "-w", "/workspace", image,
		"sh", "-c", "mkdir -p /tmp/home && exec tail -f /dev/null",
	}
	if _, err := process.Timeout(60*time.Second).EnsureSuccessful().Run(ctx, containerBin, args...); err != nil {
		return sandboxSession{}, fmt.Errorf("启动沙箱失败：%w", err)
	}
	return sandboxSession{
		workspace: hostDir, container: containerName,
		containerBin: containerBin, runtime: sandboxRuntimeName,
	}, nil
}

func (s sandboxSession) stop(ctx context.Context) {
	if s.container == "" {
		return
	}
	_, _ = process.Timeout(10*time.Second).Run(context.WithoutCancel(ctx), s.containerBin, "rm", "-f", s.container)
}

func runSandboxAgent(ctx context.Context, session sandboxSession, chat *AgentContext, spec sandboxRunSpec) (string, error) {
	if spec.MaxSteps <= 0 {
		spec.MaxSteps = 40
	}
	steps := spec.Steps
	if steps == nil {
		local := 0
		steps = &local
	}
	cost := spec.Cost
	if cost == nil {
		local := 0.0
		cost = &local
	}
	defaultSummary := strings.TrimSpace(spec.DefaultSummary)
	if defaultSummary == "" {
		defaultSummary = "沙箱任务完成。"
	}

	messages := []deepseek.Message{
		{Role: "system", Content: spec.SystemPrompt},
		{Role: "user", Content: spec.Task},
	}
	tools := sandboxAgentTools()
	lastText := ""
	for *steps < spec.MaxSteps {
		result, err := services.From(ctx).DeepSeek.StreamStep(ctx, chat.Bot.Model, messages, tools, nil, nil)
		if err != nil {
			return "", err
		}
		nextStep := *steps + 1
		stepCents := estimateStepCostCents(chat.Bot.Model, result.Usage)
		key := fmt.Sprintf("%s:%d", spec.UsageKeyPrefix, nextStep)
		if err := recordAIUsage(ctx, chat.Bot.WorkspaceID, usageKindCode, spec.UsageReference,
			key, chat.Bot.Model, result.Usage, stepCents); err != nil {
			return "", err
		}
		*steps = nextStep
		*cost = round4(*cost + stepCents)
		if *cost >= spec.BudgetCents {
			return "", fmt.Errorf("沙箱运行已达到费用上限（$%.2f）", spec.BudgetCents/100)
		}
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
				summary := strings.TrimSpace(stringArg(args, "summary"))
				if summary == "" {
					summary = strings.TrimSpace(lastText)
				}
				if summary == "" {
					summary = defaultSummary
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
		return defaultSummary, nil
	}
	return lastText, nil
}
