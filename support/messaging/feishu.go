package messaging

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
)

func (c *WebhookClient) sendFeishu(ctx context.Context, config WebhookConfig, notice Notification) error {
	title := truncateRunes(strings.TrimSpace(notice.Title), 60)
	if title == "" {
		title = "Dotty 通知"
	}
	elements := make([]map[string]any, 0, 2)
	if text := strings.TrimSpace(notice.Text); text != "" {
		elements = append(elements, map[string]any{
			"tag":     "markdown",
			"content": truncateUTF8(text, 12000),
		})
	}
	if notice.LinkURL != "" && notice.LinkTitle != "" {
		elements = append(elements, map[string]any{
			"tag": "action",
			"actions": []map[string]any{{
				"tag":  "button",
				"type": "primary",
				"text": map[string]any{"tag": "plain_text", "content": truncateRunes(notice.LinkTitle, 30)},
				"url":  notice.LinkURL,
			}},
		})
	}
	payload := map[string]any{
		"msg_type": "interactive",
		"card": map[string]any{
			"config": map[string]any{"wide_screen_mode": true},
			"header": map[string]any{
				"title":    map[string]any{"tag": "plain_text", "content": title},
				"template": "blue",
			},
			"elements": elements,
		},
	}
	if config.Secret != "" {
		timestamp := c.now(ctx).Unix()
		payload["timestamp"] = strconv.FormatInt(timestamp, 10)
		payload["sign"] = signFeishu(config.Secret, timestamp)
	}
	type response struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	result, err := postJSON[response](ctx, config.URL, payload)
	if err != nil {
		return fmt.Errorf("飞书发送失败：%w", err)
	}
	if result.Code != 0 {
		return fmt.Errorf("飞书发送失败：%s（%d）", result.Msg, result.Code)
	}
	return nil
}

func signFeishu(secret string, timestamp int64) string {
	stringToSign := strconv.FormatInt(timestamp, 10) + "\n" + secret
	mac := hmac.New(sha256.New, []byte(stringToSign))
	mac.Write(nil)
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}
