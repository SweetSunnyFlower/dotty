package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"app/services"
	"app/support/messaging"
)

const privateChannelNote = "你好，我是 Dotty。这个 Bot 仅限私有使用。请打开 Dotty →“设置”→“渠道”，点击“连接 Telegram”。"

type telegramUpdate struct {
	Message *struct {
		Chat struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		} `json:"chat"`
		From struct {
			ID        int64  `json:"id"`
			Username  string `json:"username"`
			FirstName string `json:"first_name"`
		} `json:"from"`
		Text string `json:"text"`
	} `json:"message"`
	CallbackQuery *struct {
		ID   string `json:"id"`
		Data string `json:"data"`
		From struct {
			ID       int64  `json:"id"`
			Username string `json:"username"`
		} `json:"from"`
		Message *struct {
			Chat struct {
				ID int64 `json:"id"`
			} `json:"chat"`
		} `json:"message"`
	} `json:"callback_query"`
}

func ProcessTelegramUpdate(ctx context.Context, raw []byte) error {
	svc := services.From(ctx)
	if !telegramConfigured(svc) {
		return errors.New("Telegram 尚未配置")
	}
	var update telegramUpdate
	if err := json.Unmarshal(raw, &update); err != nil {
		return err
	}
	if update.CallbackQuery != nil {
		return processTelegramCallback(ctx, update.CallbackQuery)
	}
	if update.Message == nil {
		return nil
	}
	message := update.Message
	telegramUserID := strconv.FormatInt(message.From.ID, 10)
	text := strings.TrimSpace(message.Text)
	if strings.HasPrefix(text, "/start") {
		code := strings.TrimSpace(strings.TrimPrefix(text, "/start"))
		if code != "" {
			workspaceName, headName, err := LinkTelegramAccount(
				ctx, code, telegramUserID, message.From.Username, message.Chat.ID,
			)
			if err != nil {
				return svc.Telegram.SendMessage(ctx, message.Chat.ID, err.Error(), nil)
			}
			if headName == "" {
				headName = "总控 Bot"
			}
			return svc.Telegram.SendMessage(ctx, message.Chat.ID,
				fmt.Sprintf("✅ 已关联到 %s。\n\n直接发消息即可，%s 会接手处理。以 @ 加 Bot 名称开头可以直接联系指定 Bot。输入 /help 查看 Bot 列表。",
					workspaceName, headName), nil)
		}
		link, _ := TelegramLinkForUser(ctx, telegramUserID)
		if link == nil {
			return svc.Telegram.SendMessage(ctx, message.Chat.ID, privateChannelNote, nil)
		}
		return svc.Telegram.SendMessage(ctx, message.Chat.ID, "关联成功。直接发消息即可。输入 /help 查看 Bot 列表。", nil)
	}
	link, err := TelegramLinkForUser(ctx, telegramUserID)
	if err != nil {
		return err
	}
	if link == nil {
		return svc.Telegram.SendMessage(ctx, message.Chat.ID, privateChannelNote, nil)
	}
	if strings.EqualFold(text, "/help") {
		list := strings.Join(ChannelBotList(ctx, link.WorkspaceID), "\n")
		return svc.Telegram.SendMessage(ctx, message.Chat.ID,
			"直接发消息给默认 Bot，或以 @ 加 Bot 名称开头：\n\n"+list, nil)
	}
	if text == "" {
		return svc.Telegram.SendMessage(ctx, message.Chat.ID, "目前只支持文字消息。", nil)
	}
	answerKey := "telegram:" + strconv.FormatInt(message.Chat.ID, 10)
	if itemID := TakePendingAnswer(ctx, answerKey); itemID != "" {
		result := DecideChannelInbox(ctx, *link, "ans", itemID, text)
		return svc.Telegram.SendMessage(ctx, message.Chat.ID, result, nil)
	}
	result := RunChannelTurn(ctx, link.WorkspaceID, link.OwnerID, text, "telegram")
	reply := result.Reply
	if !result.IsHead {
		reply = result.BotName + "：" + reply
	}
	return svc.Telegram.SendMessage(ctx, message.Chat.ID, reply, nil)
}

func processTelegramCallback(ctx context.Context, callback *struct {
	ID   string `json:"id"`
	Data string `json:"data"`
	From struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	} `json:"from"`
	Message *struct {
		Chat struct {
			ID int64 `json:"id"`
		} `json:"chat"`
	} `json:"message"`
}) error {
	svc := services.From(ctx)
	if callback.Message == nil {
		return nil
	}
	chatID := callback.Message.Chat.ID
	link, _ := TelegramLinkForUser(ctx, strconv.FormatInt(callback.From.ID, 10))
	if link == nil {
		_ = svc.Telegram.AnswerCallback(ctx, callback.ID, "只有已关联的账户才能处理这个事项。")
		return nil
	}
	action, itemID, ok := strings.Cut(callback.Data, ":")
	if !ok || action == "" || itemID == "" {
		_ = svc.Telegram.AnswerCallback(ctx, callback.ID, "按钮数据无效。")
		return nil
	}
	if action == "an" {
		if err := SavePendingAnswer(ctx, "telegram:"+strconv.FormatInt(chatID, 10), itemID); err != nil {
			_ = svc.Telegram.AnswerCallback(ctx, callback.ID, "保存回答状态失败。")
			return err
		}
		_ = svc.Telegram.AnswerCallback(ctx, callback.ID, "请在下一条消息中发送答复。")
		return svc.Telegram.SendMessage(ctx, chatID, "✍️ 请在下一条消息中发送你的答复。", nil)
	}
	result := DecideChannelInbox(ctx, *link, action, itemID, "")
	short := "已处理"
	if len([]rune(result)) > 180 {
		short = "已处理，详情请查看对话。"
	} else {
		short = result
	}
	_ = svc.Telegram.AnswerCallback(ctx, callback.ID, short)
	return svc.Telegram.SendMessage(ctx, chatID, result, nil)
}

type SlackWebhook struct {
	Kind      string
	Challenge string
	TeamID    string
	Event     *SlackEvent
	Action    *SlackActionEvent
}

type SlackEvent struct {
	Type        string `json:"type"`
	Subtype     string `json:"subtype"`
	BotID       string `json:"bot_id"`
	User        string `json:"user"`
	Text        string `json:"text"`
	Channel     string `json:"channel"`
	ChannelType string `json:"channel_type"`
	TS          string `json:"ts"`
	ThreadTS    string `json:"thread_ts"`
}

type SlackActionEvent struct {
	TeamID      string `json:"-"`
	UserID      string
	ActionID    string
	Value       string
	Channel     string
	ResponseURL string
	RootTS      string
}

func ParseSlackWebhook(raw []byte) (*SlackWebhook, error) {
	body := raw
	if strings.Contains(string(raw), "payload=") && !json.Valid(raw) {
		form, err := url.ParseQuery(string(raw))
		if err != nil {
			return nil, err
		}
		body = []byte(form.Get("payload"))
	}
	var envelope struct {
		Type      string      `json:"type"`
		Challenge string      `json:"challenge"`
		TeamID    string      `json:"team_id"`
		Event     *SlackEvent `json:"event"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, err
	}
	switch envelope.Type {
	case "url_verification":
		return &SlackWebhook{Kind: "challenge", Challenge: envelope.Challenge}, nil
	case "event_callback":
		if envelope.Event == nil {
			return &SlackWebhook{Kind: "ignore"}, nil
		}
		event := envelope.Event
		if event.BotID != "" || event.User == "" || (event.Type != "app_mention" && !(event.Type == "message" && event.ChannelType == "im")) {
			return &SlackWebhook{Kind: "ignore", TeamID: envelope.TeamID}, nil
		}
		return &SlackWebhook{Kind: "event", TeamID: envelope.TeamID, Event: event}, nil
	case "block_actions":
		var interaction struct {
			Team struct {
				ID string `json:"id"`
			} `json:"team"`
			User struct {
				ID string `json:"id"`
			} `json:"user"`
			Channel struct {
				ID string `json:"id"`
			} `json:"channel"`
			Container struct {
				ThreadTS string `json:"thread_ts"`
			} `json:"container"`
			Message struct {
				TS string `json:"ts"`
			} `json:"message"`
			ResponseURL string `json:"response_url"`
			Actions     []struct {
				ActionID string `json:"action_id"`
				Value    string `json:"value"`
			} `json:"actions"`
		}
		if err := json.Unmarshal(body, &interaction); err != nil {
			return nil, err
		}
		if len(interaction.Actions) == 0 {
			return &SlackWebhook{Kind: "ignore"}, nil
		}
		root := interaction.Container.ThreadTS
		if root == "" {
			root = interaction.Message.TS
		}
		return &SlackWebhook{
			Kind: "action", TeamID: interaction.Team.ID,
			Action: &SlackActionEvent{
				TeamID: interaction.Team.ID, UserID: interaction.User.ID,
				ActionID: interaction.Actions[0].ActionID, Value: interaction.Actions[0].Value,
				Channel: interaction.Channel.ID, ResponseURL: interaction.ResponseURL, RootTS: root,
			},
		}, nil
	default:
		return &SlackWebhook{Kind: "ignore"}, nil
	}
}

func ProcessSlackWebhook(ctx context.Context, webhook *SlackWebhook) error {
	if webhook == nil || webhook.Kind == "challenge" || webhook.Kind == "ignore" {
		return nil
	}
	svc := services.From(ctx)
	if !slackConfigured(svc) {
		return errors.New("Slack 尚未配置")
	}
	if webhook.Kind == "action" {
		return processSlackAction(ctx, webhook.TeamID, webhook.Action)
	}
	if webhook.Kind == "event" && webhook.Event != nil {
		return processSlackEvent(ctx, webhook.TeamID, webhook.Event)
	}
	return nil
}

func processSlackEvent(ctx context.Context, teamID string, event *SlackEvent) error {
	link, err := ChannelLinkForSlack(ctx, teamID, event.User)
	if err != nil {
		return err
	}
	rootTS := event.ThreadTS
	if rootTS == "" {
		rootTS = event.TS
	}
	channelKey := linkKey("slack", teamID, event.Channel, rootTS)
	text := strings.TrimSpace(event.Text)
	if event.Type == "app_mention" {
		text = strings.TrimSpace(slackMentionPattern.ReplaceAllString(text, ""))
	}
	if link == nil {
		return sendSlackWithoutLink(ctx, teamID, event, "只有将 Dotty 添加到这个 Slack 工作区的安装者可以与其交互。")
	}
	SaveSlackThread(ctx, *link, event.Channel+":"+rootTS)
	if itemID := TakePendingAnswer(ctx, channelKey); itemID != "" {
		result := DecideChannelInbox(ctx, *link, "ans", itemID, text)
		return postSlackReply(ctx, *link, event.Channel, rootTS, result)
	}
	if text == "" {
		return postSlackReply(ctx, *link, event.Channel, rootTS, "目前只支持文字消息。")
	}
	result := RunChannelTurn(ctx, link.WorkspaceID, link.OwnerID, text, "slack")
	reply := result.Reply
	if !result.IsHead {
		reply = "*" + result.BotName + ":* " + reply
	}
	return postSlackReply(ctx, *link, event.Channel, rootTS, reply)
}

func processSlackAction(ctx context.Context, teamID string, action *SlackActionEvent) error {
	if action == nil {
		return nil
	}
	if action.TeamID != "" {
		teamID = action.TeamID
	}
	link, _ := ChannelLinkForSlack(ctx, teamID, action.UserID)
	if link == nil {
		return respondSlackAction(ctx, action, "只有已关联的账户才能处理这个事项。", false)
	}
	if action.ActionID == "an" {
		channelKey := linkKey("slack", teamID, action.Channel, action.RootTS)
		if err := SavePendingAnswer(ctx, channelKey, action.Value); err != nil {
			return err
		}
		return respondSlackAction(ctx, action, "请在当前对话中发送你的答复。", true)
	}
	result := DecideChannelInbox(ctx, *link, action.ActionID, action.Value, "")
	return respondSlackAction(ctx, action, result, true)
}

func postSlackReply(ctx context.Context, link channelLink, channel, rootTS, text string) error {
	install, err := LoadSlackInstallation(ctx, link.ExternalID)
	if err != nil {
		return err
	}
	_, err = services.From(ctx).Slack.PostMessage(ctx, install.BotToken, messaging.SlackMessage{
		Channel: channel, ThreadTS: rootTS, Text: truncateRunes(text, 3800),
	})
	return err
}

func sendSlackWithoutLink(ctx context.Context, teamID string, event *SlackEvent, text string) error {
	install, err := LoadSlackInstallation(ctx, teamID)
	if err != nil {
		return nil
	}
	root := event.ThreadTS
	if root == "" {
		root = event.TS
	}
	_, _ = services.From(ctx).Slack.PostMessage(ctx, install.BotToken, messaging.SlackMessage{
		Channel: event.Channel, ThreadTS: root, Text: text,
	})
	return nil
}

func respondSlackAction(ctx context.Context, action *SlackActionEvent, text string, replace bool) error {
	if action.ResponseURL != "" {
		return services.From(ctx).Slack.Respond(ctx, action.ResponseURL, text, replace)
	}
	return nil
}

var slackMentionPattern = regexp.MustCompile(`<@[A-Z0-9]+>`)

func linkKey(provider, teamID, channel, root string) string {
	return provider + ":" + teamID + ":" + channel + ":" + root
}
