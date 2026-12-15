package messaging

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

func (c *WebhookClient) sendDingTalk(ctx context.Context, config WebhookConfig, notice Notification) error {
	endpoint, err := url.Parse(config.URL)
	if err != nil {
		return err
	}
	if config.Secret != "" {
		timestamp := c.now(ctx).UnixMilli()
		query := endpoint.Query()
		query.Set("timestamp", strconv.FormatInt(timestamp, 10))
		query.Set("sign", signDingTalk(config.Secret, timestamp))
		endpoint.RawQuery = query.Encode()
	}

	title := truncateRunes(strings.TrimSpace(notice.Title), 64)
	if title == "" {
		title = "Dotty 通知"
	}
	text := truncateUTF8(markdownNotice(notice), 18000)
	var payload map[string]any
	if notice.LinkURL != "" && notice.LinkTitle != "" {
		payload = map[string]any{
			"msgtype": "actionCard",
			"actionCard": map[string]any{
				"title":          title,
				"text":           text,
				"singleTitle":    truncateRunes(notice.LinkTitle, 30),
				"singleURL":      notice.LinkURL,
				"btnOrientation": "1",
			},
		}
	} else {
		payload = map[string]any{
			"msgtype":  "markdown",
			"markdown": map[string]any{"title": title, "text": text},
		}
	}
	type response struct {
		ErrCode any    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	result, err := postJSON[response](ctx, endpoint.String(), payload)
	if err != nil {
		return fmt.Errorf("钉钉发送失败：%w", err)
	}
	code := ""
	switch value := result.ErrCode.(type) {
	case string:
		code = strings.TrimSpace(value)
	case float64:
		code = strconv.FormatFloat(value, 'f', -1, 64)
	case int:
		code = strconv.Itoa(value)
	}
	if code != "" && code != "0" {
		return fmt.Errorf("钉钉发送失败：%s（%s）", result.ErrMsg, code)
	}
	return nil
}

func signDingTalk(secret string, timestamp int64) string {
	stringToSign := strconv.FormatInt(timestamp, 10) + "\n" + secret
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(stringToSign))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}
