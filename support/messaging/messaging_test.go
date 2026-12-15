package messaging

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
)

func TestValidateChannelConfig(t *testing.T) {
	valid := map[string]string{
		ProviderWeCom:    "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test-key",
		ProviderDingTalk: "https://oapi.dingtalk.com/robot/send?access_token=test-token",
		ProviderFeishu:   "https://open.feishu.cn/open-apis/bot/v2/hook/12345678-abcd",
	}
	for provider, raw := range valid {
		got, err := ValidateChannelConfig(provider, raw, "")
		if err != nil || got != raw {
			t.Fatalf("%s: got %q, err = %v", provider, got, err)
		}
	}

	invalid := []struct {
		provider string
		url      string
	}{
		{ProviderWeCom, "http://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=x"},
		{ProviderWeCom, "https://example.com/cgi-bin/webhook/send?key=x"},
		{ProviderWeCom, "https://qyapi.weixin.qq.com/cgi-bin/webhook/send"},
		{ProviderDingTalk, "https://oapi.dingtalk.com/robot/send"},
		{ProviderDingTalk, "https://evil.example/robot/send?access_token=x"},
		{ProviderFeishu, "https://open.feishu.cn/open-apis/bot/v2/hook/"},
		{ProviderFeishu, "https://open.larksuite.com/open-apis/bot/v2/hook/12345678"},
		{"telegram", "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=x"},
	}
	for _, item := range invalid {
		if _, err := ValidateChannelConfig(item.provider, item.url, ""); err == nil {
			t.Fatalf("expected %s %q to be rejected", item.provider, item.url)
		}
	}
}

func TestWeComWebhookSendsMarkdown(t *testing.T) {
	app := newTestApplication(t)
	httpclienttest.New(app).Respond("qyapi.weixin.qq.com/*", httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
		if !strings.Contains(req.URL, "key=test-key") {
			t.Fatalf("unexpected URL: %s", req.URL)
		}
		body := req.Data()
		markdown, _ := body["markdown"].(map[string]any)
		content, _ := markdown["content"].(string)
		if body["msgtype"] != "markdown" || !strings.Contains(content, "任务完成") || !strings.Contains(content, "打开任务") {
			t.Fatalf("unexpected payload: %#v", body)
		}
		return httpclienttest.JSON(map[string]any{"errcode": 0, "errmsg": "ok"})
	}))

	client := NewWebhookClient()
	err := client.Send(app.Context(), ProviderWeCom, WebhookConfig{
		URL: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test-key",
	}, Notification{
		Title: "Dotty 通知", Text: "任务完成", LinkTitle: "打开任务", LinkURL: "https://dotty.test/workspace/w1?board=1",
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDingTalkWebhookSignsAndUsesActionCard(t *testing.T) {
	const timestamp = int64(1700000000000)
	const secret = "SEC-test-secret"
	app := newTestApplication(t)
	httpclienttest.New(app).Respond("oapi.dingtalk.com/*", httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
		parsed, err := url.Parse(req.URL)
		if err != nil {
			t.Fatal(err)
		}
		query := parsed.Query()
		if query.Get("timestamp") != "1700000000000" || query.Get("sign") != signDingTalk(secret, timestamp) {
			t.Fatalf("unexpected signature query: %s", parsed.RawQuery)
		}
		body := req.Data()
		card, _ := body["actionCard"].(map[string]any)
		if body["msgtype"] != "actionCard" || card["singleURL"] != "https://dotty.test/workspace/w1#waiting" {
			t.Fatalf("unexpected payload: %#v", body)
		}
		return httpclienttest.JSON(map[string]any{"errcode": "0", "errmsg": "ok"})
	}))

	client := &WebhookClient{Now: func(context.Context) time.Time { return time.UnixMilli(timestamp) }}
	err := client.Send(app.Context(), ProviderDingTalk, WebhookConfig{
		URL: "https://oapi.dingtalk.com/robot/send?access_token=test-token", Secret: secret,
	}, Notification{
		Title: "待你审批", Text: "**发送周报**", LinkTitle: "打开 Dotty 处理", LinkURL: "https://dotty.test/workspace/w1#waiting",
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestFeishuWebhookSignsInteractiveCard(t *testing.T) {
	const timestamp = int64(1700000000)
	const secret = "feishu-secret"
	app := newTestApplication(t)
	httpclienttest.New(app).Respond("open.feishu.cn/*", httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
		body := req.Data()
		if body["msg_type"] != "interactive" || body["timestamp"] != "1700000000" || body["sign"] != signFeishu(secret, timestamp) {
			t.Fatalf("unexpected payload: %#v", body)
		}
		return httpclienttest.JSON(map[string]any{"code": 0, "msg": "success"})
	}))

	client := &WebhookClient{Now: func(context.Context) time.Time { return time.Unix(timestamp, 0) }}
	err := client.Send(app.Context(), ProviderFeishu, WebhookConfig{
		URL: "https://open.feishu.cn/open-apis/bot/v2/hook/12345678-abcd", Secret: secret,
	}, Notification{
		Title: "Dotty 通知", Text: "任务完成", LinkTitle: "查看任务", LinkURL: "https://dotty.test/workspace/w1?board=1",
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWeComReturnsAPIError(t *testing.T) {
	app := newTestApplication(t)
	httpclienttest.New(app).Respond("qyapi.weixin.qq.com/*",
		httpclienttest.JSON(map[string]any{"errcode": 93000, "errmsg": "invalid webhook url"}))

	client := NewWebhookClient()
	err := client.Send(app.Context(), ProviderWeCom, WebhookConfig{
		URL: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test-key",
	}, Notification{Title: "测试", Text: "消息"})
	if err == nil || !strings.Contains(err.Error(), "93000") {
		t.Fatalf("expected API error, got %v", err)
	}
}

func newTestApplication(t *testing.T) *laraveltest.Client {
	return laraveltest.New(t,
		laravel.Options{Drivers: []db.Driver{postgres.Driver}},
		laraveltest.Env(map[string]string{"MAIL_MAILER": "log"}),
	)
}

func TestSignaturesDependOnSecret(t *testing.T) {
	if signDingTalk("a", 1) == signDingTalk("b", 1) {
		t.Fatal("DingTalk signatures should depend on the secret")
	}
	if signFeishu("a", 1) == signFeishu("b", 1) {
		t.Fatal("Feishu signatures should depend on the secret")
	}
}
