package chat

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/google/uuid"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/services"
	"app/support/api"
	"app/support/backendauth"
)

type incomingMessage struct {
	ID    string           `json:"id"`
	Role  string           `json:"role"`
	Parts []map[string]any `json:"parts"`
}

func (f *incomingMessage) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ID, rule.Required, rule.Max(64)).Label("消息 ID"),
		rule.Field(&f.Role, rule.Required, rule.In("user")).Label("消息角色"),
		rule.Field(&f.Parts, rule.Required, rule.Min(1), rule.Max(4)).Label("消息内容"),
	)
}

type incoming struct {
	Message incomingMessage `json:"message"`
}

func Stream(r *web.Request) *web.Response {
	botID := r.PathValue("bot")
	if _, err := uuid.Parse(botID); err != nil {
		return api.Error(http.StatusNotFound, "Bot 不存在。")
	}
	input, err := r.Validate[incoming]()
	if err != nil {
		return web.Fail(err)
	}
	message := actions.ChatInputMessage{
		ID: input.Message.ID, Role: input.Message.Role, Parts: input.Message.Parts,
	}
	if !actions.ValidateChatInput(message) {
		return api.Error(http.StatusBadRequest, "消息必须是文字，且不超过 4,000 个字符。")
	}
	if !services.From(r).DeepSeek.Configured() {
		return api.Error(http.StatusServiceUnavailable, "聊天需要 DeepSeek API Key，请在 .env 中添加 DEEPSEEK_API_KEY。")
	}

	userID := backendauth.UserID(r)
	botContext, err := actions.LoadAgentContext(r, botID, userID)
	if err != nil {
		return web.Fail(err)
	}
	if botContext == nil {
		return api.Error(http.StatusNotFound, "Bot 不存在，或者你没有访问权限。")
	}

	return web.Stream(func(w io.Writer) error {
		emit := func(event map[string]any) error {
			encoded, err := json.Marshal(event)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", encoded); err != nil {
				return err
			}
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			return nil
		}
		err := actions.RunChatStream(r, userID, botID, message, emit)
		if err != nil && r.Err() == nil {
			text := "回复时出了点问题，请重试。"
			if errors.Is(err, actions.ErrChatNotFound) {
				text = "Bot 不存在，或者你没有访问权限。"
			} else if errors.Is(err, actions.ErrChatInput) {
				text = "消息必须是文字，且不超过 4,000 个字符。"
			}
			_ = emit(map[string]any{"type": "error", "errorText": text})
		}
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
		return nil
	}).
		WithHeader("Content-Type", "text/event-stream; charset=utf-8").
		WithHeader("Cache-Control", "no-cache, no-transform").
		WithHeader("Connection", "keep-alive").
		WithHeader("X-Accel-Buffering", "no").
		WithHeader("X-Vercel-AI-UI-Message-Stream", "v1")
}
