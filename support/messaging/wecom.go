package messaging

import (
	"context"
	"fmt"
)

func (c *WebhookClient) sendWeCom(ctx context.Context, config WebhookConfig, notice Notification) error {
	payload := map[string]any{
		"msgtype":  "markdown",
		"markdown": map[string]any{"content": truncateUTF8(markdownNotice(notice), 4096)},
	}
	type response struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	result, err := postJSON[response](ctx, config.URL, payload)
	if err != nil {
		return fmt.Errorf("企业微信发送失败：%w", err)
	}
	if result.ErrCode != 0 {
		return fmt.Errorf("企业微信发送失败：%s（%d）", result.ErrMsg, result.ErrCode)
	}
	return nil
}
