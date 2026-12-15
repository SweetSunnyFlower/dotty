package messaging

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/httpclient"
)

const (
	ProviderWeCom    = "wecom"
	ProviderDingTalk = "dingtalk"
	ProviderFeishu   = "feishu"
)

type WebhookConfig struct {
	URL    string
	Secret string
}

type Notification struct {
	Title     string
	Text      string
	LinkTitle string
	LinkURL   string
}

type WebhookClient struct {
	Now func(context.Context) time.Time
}

func NewWebhookClient() *WebhookClient {
	return &WebhookClient{Now: date.Now}
}

func ValidChannelProvider(provider string) bool {
	switch provider {
	case ProviderWeCom, ProviderDingTalk, ProviderFeishu:
		return true
	default:
		return false
	}
}

func ChannelProviderName(provider string) string {
	switch provider {
	case ProviderWeCom:
		return "企业微信"
	case ProviderDingTalk:
		return "钉钉"
	case ProviderFeishu:
		return "飞书"
	default:
		return provider
	}
}

func ValidateChannelConfig(provider, rawURL, secret string) (string, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if !ValidChannelProvider(provider) {
		return "", errors.New("不支持的渠道。")
	}
	if len([]rune(strings.TrimSpace(secret))) > 512 {
		return "", errors.New("签名密钥过长。")
	}
	rawURL = strings.TrimSpace(rawURL)
	if len(rawURL) > 2400 {
		return "", errors.New("Webhook 地址过长。")
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.Port() != "" || u.Fragment != "" {
		return "", errors.New("请填写有效的官方 HTTPS Webhook 地址。")
	}

	switch provider {
	case ProviderWeCom:
		key := strings.TrimSpace(u.Query().Get("key"))
		if !strings.EqualFold(u.Hostname(), "qyapi.weixin.qq.com") || u.Path != "/cgi-bin/webhook/send" || key == "" {
			return "", errors.New("请填写企业微信群机器人的 Webhook 地址。")
		}
		return "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?" + url.Values{"key": {key}}.Encode(), nil
	case ProviderDingTalk:
		token := strings.TrimSpace(u.Query().Get("access_token"))
		if !strings.EqualFold(u.Hostname(), "oapi.dingtalk.com") || u.Path != "/robot/send" || token == "" {
			return "", errors.New("请填写钉钉群自定义机器人的 Webhook 地址。")
		}
		return "https://oapi.dingtalk.com/robot/send?" + url.Values{"access_token": {token}}.Encode(), nil
	case ProviderFeishu:
		const prefix = "/open-apis/bot/v2/hook/"
		if !strings.EqualFold(u.Hostname(), "open.feishu.cn") || !strings.HasPrefix(u.Path, prefix) || len(strings.TrimPrefix(u.Path, prefix)) < 8 {
			return "", errors.New("请填写飞书群自定义机器人的 Webhook 地址。")
		}
		return "https://open.feishu.cn" + u.Path, nil
	default:
		return "", errors.New("不支持的渠道。")
	}
}

func (c *WebhookClient) Send(ctx context.Context, provider string, config WebhookConfig, notice Notification) error {
	endpoint, err := ValidateChannelConfig(provider, config.URL, config.Secret)
	if err != nil {
		return err
	}
	config.URL = endpoint
	config.Secret = strings.TrimSpace(config.Secret)
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case ProviderWeCom:
		return c.sendWeCom(ctx, config, notice)
	case ProviderDingTalk:
		return c.sendDingTalk(ctx, config, notice)
	case ProviderFeishu:
		return c.sendFeishu(ctx, config, notice)
	default:
		return errors.New("不支持的渠道。")
	}
}

func postJSON[T any](ctx context.Context, endpoint string, payload any) (T, error) {
	var output T
	response, err := httpclient.JSON(payload).
		AcceptJSON().
		Timeout(10*time.Second).
		RedactURL().
		Post(ctx, endpoint)
	if err != nil {
		return output, fmt.Errorf("网络请求失败：%w", err)
	}
	if !response.Successful() {
		return output, fmt.Errorf("HTTP %d：%s", response.Status, truncateRunes(strings.TrimSpace(response.Text()), 160))
	}
	output, err = response.JSON[T]()
	if err != nil {
		return output, fmt.Errorf("无法解析响应：%w", err)
	}
	return output, nil
}

func (c *WebhookClient) now(ctx context.Context) time.Time {
	if c.Now != nil {
		return c.Now(ctx)
	}
	return date.Now(ctx)
}

func markdownNotice(notice Notification) string {
	parts := make([]string, 0, 3)
	if title := strings.TrimSpace(notice.Title); title != "" {
		parts = append(parts, "**"+title+"**")
	}
	if text := strings.TrimSpace(notice.Text); text != "" {
		parts = append(parts, text)
	}
	if notice.LinkURL != "" && notice.LinkTitle != "" {
		parts = append(parts, fmt.Sprintf("[%s](%s)", notice.LinkTitle, notice.LinkURL))
	}
	return strings.Join(parts, "\n\n")
}

func truncateRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit-1]) + "…"
}

func truncateUTF8(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	if limit <= len("…") {
		return ""
	}
	cut := limit - len("…")
	for cut > 0 && !utf8RuneStart(value[cut]) {
		cut--
	}
	return value[:cut] + "…"
}

func utf8RuneStart(b byte) bool {
	return b&0xC0 != 0x80
}
