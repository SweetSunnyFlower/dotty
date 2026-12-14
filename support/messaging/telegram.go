package messaging

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const telegramAPI = "https://api.telegram.org/bot"

type TelegramClient struct {
	Token string
	HTTP  *http.Client
}

func NewTelegram(token string) *TelegramClient {
	return &TelegramClient{Token: token, HTTP: &http.Client{Timeout: 20 * time.Second}}
}

func (c *TelegramClient) Configured() bool {
	return c.Token != ""
}

func ValidTelegramSecret(expected, actual string) bool {
	if expected == "" || actual == "" || len(expected) != len(actual) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(expected), []byte(actual)) == 1
}

func (c *TelegramClient) SendMessage(ctx context.Context, chatID int64, text string, buttons [][]map[string]any) error {
	body := map[string]any{"chat_id": chatID, "text": text, "disable_web_page_preview": true}
	if len(buttons) > 0 {
		body["reply_markup"] = map[string]any{"inline_keyboard": buttons}
	}
	var payload struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	if err := c.call(ctx, "sendMessage", body, &payload); err != nil {
		return err
	}
	if !payload.OK {
		return fmt.Errorf("Telegram 消息发送失败：%s", payload.Description)
	}
	return nil
}

func (c *TelegramClient) AnswerCallback(ctx context.Context, callbackID, text string) error {
	var payload struct {
		OK bool `json:"ok"`
	}
	return c.call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": callbackID, "text": text}, &payload)
}

func (c *TelegramClient) call(ctx context.Context, method string, body any, output any) error {
	if c.Token == "" {
		return fmt.Errorf("Telegram 尚未配置")
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, telegramAPI+c.Token+"/"+method, bytes.NewReader(encoded))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("Telegram API 返回 HTTP %d", response.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(output)
}
