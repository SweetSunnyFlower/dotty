package actions

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/queue"

	"app/services"
	"app/support/messaging"
)

type ChannelInput struct {
	WebhookURL    string `json:"webhookUrl"`
	SigningSecret string `json:"signingSecret"`
	Name          string `json:"name"`
}

type channelLink struct {
	WorkspaceID   string
	Provider      string
	WebhookURL    string
	SigningSecret string
}

type channelConnection struct {
	Provider      string `db:"provider"`
	Name          string `db:"name"`
	WebhookURL    string `db:"webhook_url"`
	SigningSecret string `db:"signing_secret"`
}

func ChannelStatus(ctx context.Context, workspaceID, userID string) (map[string]any, error) {
	if _, ok, err := ownedWorkspaceName(ctx, workspaceID, userID); err != nil {
		return nil, err
	} else if !ok {
		return nil, userError(http.StatusNotFound, "工作空间不存在。")
	}
	rows, err := db.Table("channel_connections").
		Select("provider", "name").
		WhereEq("workspace_id", workspaceID).
		Get[channelConnection](ctx)
	if err != nil {
		return nil, err
	}
	channels := map[string]any{
		messaging.ProviderWeCom:    map[string]any{"connected": false, "name": nil},
		messaging.ProviderDingTalk: map[string]any{"connected": false, "name": nil},
		messaging.ProviderFeishu:   map[string]any{"connected": false, "name": nil},
	}
	for _, row := range rows {
		if !messaging.ValidChannelProvider(row.Provider) {
			continue
		}
		channels[row.Provider] = map[string]any{
			"connected": true,
			"name":      nullableText(row.Name),
		}
	}
	return map[string]any{
		"ok": true,
		"status": map[string]any{
			"stateReady": true,
			"channels":   channels,
		},
	}, nil
}

func SaveChannel(ctx context.Context, workspaceID, userID, provider string, input ChannelInput) error {
	provider, err := normalizeChannelProvider(provider)
	if err != nil {
		return err
	}
	workspaceName, ok, err := ownedWorkspaceName(ctx, workspaceID, userID)
	if err != nil {
		return err
	}
	if !ok {
		return userError(http.StatusNotFound, "工作空间不存在。")
	}
	input.Name = strings.TrimSpace(input.Name)
	if len([]rune(input.Name)) > 80 {
		return userError(http.StatusUnprocessableEntity, "群名称不能超过 80 个字符。")
	}
	input.SigningSecret = strings.TrimSpace(input.SigningSecret)
	endpoint, err := messaging.ValidateChannelConfig(provider, input.WebhookURL, input.SigningSecret)
	if err != nil {
		return userError(http.StatusUnprocessableEntity, err.Error())
	}
	svc := services.From(ctx)
	notice := connectionTestNotification(workspaceID, workspaceName, provider, svc.SiteURL)
	if err := svc.Channels.Send(ctx, provider, messaging.WebhookConfig{URL: endpoint, Secret: input.SigningSecret}, notice); err != nil {
		return userError(http.StatusUnprocessableEntity, err.Error())
	}
	now := date.Now(ctx)
	_, err = db.Table("channel_connections").Upsert(ctx, []db.Values{{
		"workspace_id": workspaceID, "provider": provider, "name": input.Name,
		"webhook_url": endpoint, "signing_secret": input.SigningSecret,
		"last_tested_at": now, "updated_at": now,
	}}, []string{"workspace_id", "provider"}, []string{"name", "webhook_url", "signing_secret", "last_tested_at", "updated_at"})
	return err
}

func TestChannel(ctx context.Context, workspaceID, userID, provider string) error {
	provider, err := normalizeChannelProvider(provider)
	if err != nil {
		return err
	}
	workspaceName, ok, err := ownedWorkspaceName(ctx, workspaceID, userID)
	if err != nil {
		return err
	}
	if !ok {
		return userError(http.StatusNotFound, "工作空间不存在。")
	}
	rows, err := db.Table("channel_connections").
		Select("provider", "name", "webhook_url", "signing_secret").
		WhereEq("workspace_id", workspaceID).
		WhereEq("provider", provider).
		Get[channelConnection](ctx)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return userError(http.StatusNotFound, "这个渠道尚未连接。")
	}
	connection := rows[0]
	svc := services.From(ctx)
	notice := connectionTestNotification(workspaceID, workspaceName, provider, svc.SiteURL)
	if err := svc.Channels.Send(ctx, provider, messaging.WebhookConfig{
		URL: connection.WebhookURL, Secret: connection.SigningSecret,
	}, notice); err != nil {
		return userError(http.StatusUnprocessableEntity, err.Error())
	}
	now := date.Now(ctx)
	_, err = db.Table("channel_connections").
		WhereEq("workspace_id", workspaceID).
		WhereEq("provider", provider).
		Update(ctx, db.Values{"last_tested_at": now, "updated_at": now})
	return err
}

func UnlinkChannel(ctx context.Context, workspaceID, userID, provider string) error {
	provider, err := normalizeChannelProvider(provider)
	if err != nil {
		return err
	}
	if _, ok, err := ownedWorkspaceName(ctx, workspaceID, userID); err != nil {
		return err
	} else if !ok {
		return userError(http.StatusNotFound, "工作空间不存在。")
	}
	_, err = db.Table("channel_connections").
		WhereEq("workspace_id", workspaceID).
		WhereEq("provider", provider).
		Delete(ctx)
	return err
}

type DeliverInboxNotification struct {
	ItemID string `json:"itemId"`
}

func (DeliverInboxNotification) JobName() string { return "channels.inbox" }

func (DeliverInboxNotification) JobOptions() queue.Options {
	return queue.Options{Tries: 4, Backoff: []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute}}
}

func (j DeliverInboxNotification) Handle(ctx context.Context) error {
	return notifyInboxItem(ctx, j.ItemID)
}

func notifyInboxItem(ctx context.Context, itemID string) error {
	rows, err := db.Table("inbox_items as i").
		LeftJoin("bots as b", "b.id", "=", "i.bot_id").
		Select("i.workspace_id", "i.kind", "i.action", "i.title", "i.preview", "b.name as bot_name").
		WhereEq("i.id", itemID).
		Limit(1).
		Get[struct {
		WorkspaceID string                  `db:"workspace_id"`
		Kind        string                  `db:"kind"`
		Action      *string                 `db:"action"`
		Title       string                  `db:"title"`
		Preview     db.JSON[map[string]any] `db:"preview"`
		BotName     *string                 `db:"bot_name"`
	}](ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	item := rows[0]
	botName := "Bot"
	if item.BotName != nil && *item.BotName != "" {
		botName = *item.BotName
	}
	svc := services.From(ctx)
	notice := inboxNotification(item.WorkspaceID, svc.SiteURL, item.Kind, item.Action, item.Title, item.Preview.V, botName)
	return deliverChannelNotification(ctx, item.WorkspaceID, notice)
}

func NotifyInboxItemAsync(ctx context.Context, itemID string) {
	if _, err := queue.Dispatch(ctx, DeliverInboxNotification{ItemID: itemID}); err != nil && ctx.Err() == nil {
		laravel.Report(ctx, err)
	}
}

type DeliverTaskCompletedNotification struct {
	WorkspaceID string `json:"workspaceId"`
	TaskID      string `json:"taskId"`
	BotName     string `json:"botName"`
	Title       string `json:"title"`
	Report      string `json:"report"`
}

func (DeliverTaskCompletedNotification) JobName() string { return "channels.task-completed" }

func (DeliverTaskCompletedNotification) JobOptions() queue.Options {
	return queue.Options{Tries: 4, Backoff: []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute}}
}

func (j DeliverTaskCompletedNotification) Handle(ctx context.Context) error {
	return notifyTaskCompleted(ctx, j.WorkspaceID, j.TaskID, j.BotName, j.Title, j.Report)
}

func notifyTaskCompleted(ctx context.Context, workspaceID, taskID, botName, title, report string) error {
	svc := services.From(ctx)
	base := strings.TrimRight(svc.SiteURL, "/")
	notice := messaging.Notification{
		Title:     "Dotty · 任务已完成",
		Text:      fmt.Sprintf("**%s 已完成：%s**\n\n%s", botName, title, report),
		LinkTitle: "查看任务",
		LinkURL:   base + "/workspace/" + url.PathEscape(workspaceID) + "?board=1&task=" + url.QueryEscape(taskID),
	}
	return deliverChannelNotification(ctx, workspaceID, notice)
}

func NotifyTaskCompletedAsync(ctx context.Context, workspaceID, taskID, botName, title, report string) {
	_, err := queue.Dispatch(ctx, DeliverTaskCompletedNotification{
		WorkspaceID: workspaceID, TaskID: taskID, BotName: botName, Title: title, Report: report,
	})
	if err != nil && ctx.Err() == nil {
		laravel.Report(ctx, err)
	}
}

func deliverChannelNotification(ctx context.Context, workspaceID string, notice messaging.Notification) error {
	links, err := linksForWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	svc := services.From(ctx)
	var failures []error
	for _, link := range links {
		if err := svc.Channels.Send(ctx, link.Provider, messaging.WebhookConfig{
			URL: link.WebhookURL, Secret: link.SigningSecret,
		}, notice); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", link.Provider, err))
		}
	}
	return errors.Join(failures...)
}

func linksForWorkspace(ctx context.Context, workspaceID string) ([]channelLink, error) {
	rows, err := db.Table("channel_connections").
		Select("provider", "name", "webhook_url", "signing_secret").
		WhereEq("workspace_id", workspaceID).
		Get[channelConnection](ctx)
	if err != nil {
		return nil, err
	}
	links := make([]channelLink, 0, len(rows))
	for _, row := range rows {
		if !messaging.ValidChannelProvider(row.Provider) {
			continue
		}
		links = append(links, channelLink{
			WorkspaceID: workspaceID, Provider: row.Provider,
			WebhookURL: row.WebhookURL, SigningSecret: row.SigningSecret,
		})
	}
	return links, nil
}

func inboxNotification(workspaceID, siteURL, kind string, action *string, title string, preview map[string]any, botName string) messaging.Notification {
	base := strings.TrimRight(siteURL, "/")
	notice := messaging.Notification{
		LinkTitle: "打开 Dotty 处理",
		LinkURL:   base + "/workspace/" + url.PathEscape(workspaceID) + "#waiting",
	}
	switch kind {
	case "question":
		notice.Title = "Dotty · 待你回答"
		notice.Text = "❓ **" + botName + " 向你提问**\n\n" + title
		if details := stringValue(preview["text"]); details != "" {
			notice.Text += "\n\n" + details
		}
	case "access":
		notice.Title = "Dotty · 权限申请"
		appName := stringValue(preview["app_name"])
		if appName == "" {
			appName = "GitHub"
		}
		notice.Text = "🔑 **" + botName + " 需要 " + appName + "**\n\n" + title
	default:
		notice.Title = "Dotty · 待你审批"
		verb := "执行操作"
		if action != nil {
			if labels := map[string]string{
				"send": "发送", "pay": "支付", "publish": "发布", "delete": "删除",
				"merge": "合并", "create_bot": "添加 Bot", "create_department": "添加楼层",
				"create_routine": "创建例行任务",
			}; labels[*action] != "" {
				verb = labels[*action]
			}
		}
		notice.Text = "✋ **" + botName + " 想要" + verb + "**\n\n" + title
	}
	return notice
}

func connectionTestNotification(workspaceID, workspaceName, provider, siteURL string) messaging.Notification {
	base := strings.TrimRight(siteURL, "/")
	return messaging.Notification{
		Title:     "Dotty · 渠道连接成功",
		Text:      fmt.Sprintf("已成功连接 **%s**，工作空间：**%s**。\n\n后续的任务报告、审批待办和提问提醒会推送到这里。", messaging.ChannelProviderName(provider), workspaceName),
		LinkTitle: "打开办公室",
		LinkURL:   base + "/workspace/" + url.PathEscape(workspaceID),
	}
}

func normalizeChannelProvider(provider string) (string, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if !messaging.ValidChannelProvider(provider) {
		return "", userError(http.StatusUnprocessableEntity, "不支持的渠道。")
	}
	return provider, nil
}

func ownedWorkspaceName(ctx context.Context, workspaceID, userID string) (string, bool, error) {
	workspace, ok, err := OwnedWorkspace(ctx, workspaceID, userID)
	if err != nil {
		return "", false, err
	}
	if !ok {
		return "", false, nil
	}
	return workspace.Name, true, nil
}

func nullableText(value any) any {
	text := stringValue(value)
	if text == "" {
		return nil
	}
	return text
}

func stringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return ""
	}
}
