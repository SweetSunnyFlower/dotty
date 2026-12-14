package actions

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"go.laravel.com/db"

	"app/services"
	"app/support/deepseek"
)

type ChatInputMessage struct {
	ID      string
	Role    string
	Parts   []map[string]any
	Channel string
}

type UIEvent func(map[string]any) error

var (
	ErrChatNotFound = errors.New("Bot 不存在，或者你没有访问权限。")
	ErrChatInput    = errors.New("消息必须是文字，且不超过 4,000 个字符。")
	ErrNoDeepSeek   = errors.New("聊天需要 DeepSeek API Key，请在 .env 中添加 DEEPSEEK_API_KEY。")
)

type agentToolbox struct {
	native map[string]AgentTool
}

func RunChatStream(
	ctx context.Context,
	userID, botID string,
	input ChatInputMessage,
	emit UIEvent,
) error {
	if _, err := uuid.Parse(botID); err != nil {
		return ErrChatNotFound
	}
	client := services.From(ctx).DeepSeek
	if !client.Configured() {
		return ErrNoDeepSeek
	}
	if !validChatInput(input) {
		return ErrChatInput
	}

	chat, err := LoadAgentContext(ctx, botID, userID)
	if err != nil {
		return err
	}
	if chat == nil {
		return ErrChatNotFound
	}

	history, err := LoadChatHistory(ctx, botID, input.ID)
	if err != nil {
		return err
	}
	if err := SaveUserMessage(ctx, chat.Bot, StoredMessage{
		ID: input.ID, Role: input.Role, Parts: input.Parts, Channel: input.Channel,
	}); err != nil {
		return fmt.Errorf("保存消息失败，请检查网络后重试: %w", err)
	}

	toolbox, err := buildAgentToolbox(ctx, chat, ToolContext{
		Mode: "chat", UserID: userID, Source: "web",
	})
	if err != nil {
		return err
	}

	now := time.Now()
	systemPrompt := BuildInstructions(chat, now)
	modelMessages := []deepseek.Message{{Role: "system", Content: systemPrompt}}
	modelMessages = append(modelMessages, ConvertStoredHistory(history)...)
	modelMessages = append(modelMessages, deepseek.Message{
		Role: "user", Content: textFromParts(input.Parts),
	})

	chatDetail := "正在回复你"
	if chat.Bot.Role == "head" {
		chatDetail = "正在规划你的请求"
	}
	claimed, err := db.Exec(ctx,
		`update bots set status = 'working', status_detail = ?, last_active_at = now()
		 where id = cast(? as uuid) and status = 'resting'`,
		chatDetail, chat.Bot.ID,
	)
	wasResting := false
	if err == nil {
		if count, _ := claimed.RowsAffected(); count > 0 {
			wasResting = true
		}
	}
	restore := func() {
		if !wasResting {
			return
		}
		_, _ = db.Exec(ctx,
			`update bots
			 set status = 'resting', status_detail = '休息中', last_active_at = now()
			 where id = cast(? as uuid) and status = 'working' and status_detail = ?`,
			chat.Bot.ID, chatDetail,
		)
	}
	defer restore()

	messageID := "msg" + randomHex(8)
	channel := input.Channel
	if channel == "" {
		channel = "web"
	}
	_ = emit(map[string]any{"type": "start", "messageId": messageID})

	assistantParts := []map[string]any{}
	finishReason := "stop"
	stepCount := 0
	maxSteps := 8
	for step := 0; step < maxSteps; step++ {
		if err := ctx.Err(); err != nil {
			return nil
		}
		stepCount++
		_ = emit(map[string]any{"type": "start-step"})
		assistantParts = append(assistantParts, map[string]any{"type": "step-start"})

		textID := fmt.Sprintf("txt_%d_%s", step, randomHex(3))
		reasoningID := fmt.Sprintf("rsn_%d_%s", step, randomHex(3))
		textOpen := false
		reasoningOpen := false

		result, streamErr := client.StreamStep(
			ctx,
			chat.Bot.Model,
			modelMessages,
			toolbox.deepSeekTools(),
			func(delta string) error {
				if !textOpen {
					if err := emit(map[string]any{"type": "text-start", "id": textID}); err != nil {
						return err
					}
					textOpen = true
				}
				return emit(map[string]any{"type": "text-delta", "id": textID, "delta": delta})
			},
			func(delta string) error {
				if !reasoningOpen {
					if err := emit(map[string]any{"type": "reasoning-start", "id": reasoningID}); err != nil {
						return err
					}
					reasoningOpen = true
				}
				return emit(map[string]any{"type": "reasoning-delta", "id": reasoningID, "delta": delta})
			},
		)
		if textOpen {
			_ = emit(map[string]any{"type": "text-end", "id": textID})
		}
		if reasoningOpen {
			_ = emit(map[string]any{"type": "reasoning-end", "id": reasoningID})
		}
		if streamErr != nil {
			if ctx.Err() != nil {
				return nil
			}
			message := friendlyAIError(streamErr)
			_ = emit(map[string]any{"type": "error", "errorText": message})
			return nil
		}

		if result.Reasoning != "" {
			assistantParts = append(assistantParts, map[string]any{
				"type": "reasoning", "text": result.Reasoning, "state": "done",
			})
		}
		if result.Content != "" {
			assistantParts = append(assistantParts, map[string]any{
				"type": "text", "text": result.Content, "state": "done",
			})
		}

		assistantMessage := deepseek.Message{Role: "assistant"}
		if result.Content != "" {
			assistantMessage.Content = result.Content
		}
		if len(result.ToolCalls) > 0 {
			assistantMessage.ToolCalls = result.ToolCalls
		}
		modelMessages = append(modelMessages, assistantMessage)

		if len(result.ToolCalls) == 0 {
			finishReason = "stop"
			break
		}

		for _, call := range result.ToolCalls {
			args, parseErr := parseToolArguments(call.Function.Arguments)
			inputValue := any(args)
			if parseErr != nil {
				inputValue = call.Function.Arguments
			}
			_ = emit(map[string]any{
				"type": "tool-input-start", "toolCallId": call.ID, "toolName": call.Function.Name,
			})
			if call.Function.Arguments != "" {
				_ = emit(map[string]any{
					"type": "tool-input-delta", "toolCallId": call.ID, "inputTextDelta": call.Function.Arguments,
				})
			}
			if parseErr != nil {
				errorText := "工具参数不是有效的 JSON。"
				_ = emit(map[string]any{
					"type": "tool-input-error", "toolCallId": call.ID, "toolName": call.Function.Name,
					"input": inputValue, "errorText": errorText,
				})
				assistantParts = append(assistantParts, map[string]any{
					"type": "tool-" + call.Function.Name, "toolCallId": call.ID,
					"state": "output-error", "input": inputValue, "errorText": errorText,
				})
				modelMessages = append(modelMessages, deepseek.Message{
					Role: "tool", Name: call.Function.Name, ToolCallID: call.ID,
					Content: toolOutputJSON(map[string]any{"ok": false, "error": errorText}),
				})
				continue
			}

			_ = emit(map[string]any{
				"type": "tool-input-available", "toolCallId": call.ID,
				"toolName": call.Function.Name, "input": args,
			})

			output, executeErr := toolbox.execute(ctx, call.Function.Name, args)
			if executeErr != nil {
				if ctx.Err() != nil {
					return nil
				}
				errorText := friendlyToolError(executeErr)
				_ = emit(map[string]any{
					"type": "tool-output-error", "toolCallId": call.ID, "errorText": errorText,
				})
				assistantParts = append(assistantParts, map[string]any{
					"type": "tool-" + call.Function.Name, "toolCallId": call.ID,
					"state": "output-error", "input": args, "errorText": errorText,
				})
				modelMessages = append(modelMessages, deepseek.Message{
					Role: "tool", Name: call.Function.Name, ToolCallID: call.ID,
					Content: toolOutputJSON(map[string]any{"ok": false, "error": errorText}),
				})
				continue
			}

			_ = emit(map[string]any{
				"type": "tool-output-available", "toolCallId": call.ID, "output": output,
			})
			assistantParts = append(assistantParts, map[string]any{
				"type": "tool-" + call.Function.Name, "toolCallId": call.ID,
				"state": "output-available", "input": args, "output": output,
			})
			modelMessages = append(modelMessages, deepseek.Message{
				Role: "tool", Name: call.Function.Name, ToolCallID: call.ID,
				Content: toolOutputJSON(output),
			})
		}

		if step == maxSteps-1 {
			finishReason = "length"
		} else {
			finishReason = "tool-calls"
		}
	}

	if len(assistantParts) > 0 {
		_, err = db.Exec(ctx,
			`insert into messages (workspace_id, bot_id, role, parts, channel, ui_id)
			 values (cast(? as uuid), cast(? as uuid), 'assistant', cast(? as jsonb), ?, ?)
			 on conflict (bot_id, ui_id) where ui_id is not null do nothing`,
			chat.Bot.WorkspaceID, chat.Bot.ID, db.NewJSON(assistantParts), channel, messageID,
		)
		if err != nil {
			_ = emit(map[string]any{"type": "error", "errorText": "回复已生成，但保存聊天记录失败，请重试。"})
		}
	}
	_, _ = db.Exec(ctx,
		`update bots set last_active_at = now() where id = cast(? as uuid)`,
		chat.Bot.ID,
	)
	_ = emit(map[string]any{"type": "finish", "finishReason": finishReason})
	_ = stepCount
	return nil
}

func buildAgentToolbox(ctx context.Context, chat *AgentContext, tc ToolContext) (*agentToolbox, error) {
	_ = ctx
	nativeList := BuildNativeTools(chat, tc)
	toolbox := &agentToolbox{
		native: make(map[string]AgentTool, len(nativeList)),
	}
	for _, tool := range nativeList {
		toolbox.native[tool.Spec.Name] = tool
	}
	return toolbox, nil
}

func (t *agentToolbox) deepSeekTools() []deepseek.Tool {
	tools := make([]deepseek.Tool, 0, len(t.native))
	for _, tool := range t.native {
		tools = append(tools, deepseek.Tool{
			Type: "function",
			Function: deepseek.ToolFunctionSpec{
				Name: tool.Spec.Name, Description: tool.Spec.Description, Parameters: tool.Spec.Parameters,
			},
		})
	}
	return tools
}

func (t *agentToolbox) execute(ctx context.Context, name string, args map[string]any) (any, error) {
	if tool, ok := t.native[name]; ok {
		return tool.Execute(ctx, args)
	}
	return nil, fmt.Errorf("工具 %q 不存在或当前 Bot 无权使用", name)
}

func parseToolArguments(raw string) (map[string]any, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return map[string]any{}, nil
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		return nil, err
	}
	if args == nil {
		args = map[string]any{}
	}
	return args, nil
}

func validChatInput(input ChatInputMessage) bool {
	if input.ID == "" || len(input.ID) > 64 || input.Role != "user" {
		return false
	}
	if len(input.Parts) < 1 || len(input.Parts) > 4 {
		return false
	}
	total := 0
	for _, part := range input.Parts {
		partType, _ := part["type"].(string)
		text, _ := part["text"].(string)
		if partType != "text" || text == "" || utf8.RuneCountInString(text) > 4000 {
			return false
		}
		total++
	}
	return total > 0
}

func ValidateChatInput(input ChatInputMessage) bool {
	return validChatInput(input)
}

func randomHex(size int) string {
	buffer := make([]byte, size)
	if _, err := rand.Read(buffer); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(buffer)
}

func friendlyAIError(err error) string {
	var apiErr *deepseek.APIError
	if errors.As(err, &apiErr) {
		if apiErr.Status == http.StatusUnauthorized || apiErr.Status == http.StatusForbidden {
			return "DeepSeek 拒绝了 API Key，请检查 DEEPSEEK_API_KEY。"
		}
		if apiErr.Status >= 500 || apiErr.Status == http.StatusTooManyRequests {
			return "DeepSeek 暂时不可用，请稍后重试。"
		}
	}
	text := err.Error()
	if strings.Contains(text, "fetch failed") || strings.Contains(text, "connection refused") ||
		strings.Contains(text, "no such host") || strings.Contains(text, "timeout") {
		return "无法连接 AI 服务，请检查网络后重试。"
	}
	if strings.Contains(text, "context canceled") {
		return "回复已取消。"
	}
	return "回复时出了点问题，请重试。"
}

func friendlyToolError(err error) string {
	text := err.Error()
	if text == "" {
		return "工具执行失败。"
	}
	return truncateRunes(text, 400)
}
