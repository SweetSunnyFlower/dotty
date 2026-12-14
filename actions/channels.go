package actions

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/rate"

	"app/services"
	"app/support/backendauth"
	"app/support/messaging"
)

const (
	chatStatePrefix = "chat-sdk"
	slackInstallKey = "slack:installation:"
	answerPrefix    = "dotty:awaiting-answer"
)

type channelLink struct {
	WorkspaceID string
	OwnerID     string
	Provider    string
	ExternalID  string
	Meta        map[string]any
}

type ChannelTurnResult struct {
	BotName string
	IsHead  bool
	Reply   string
}

type channelBot struct {
	ID   string `db:"id"`
	Name string `db:"name"`
	Role string `db:"role"`
}

func ChannelStatus(ctx context.Context, workspaceID, userID string) (map[string]any, error) {
	if !ownedWorkspace(ctx, workspaceID, userID) {
		return nil, errors.New("工作空间不存在。")
	}
	rows, err := db.Select[struct {
		Provider string                  `db:"provider"`
		Meta     db.JSON[map[string]any] `db:"meta"`
	}](ctx,
		`select provider::text, meta from connections
		 where workspace_id = cast(? as uuid) and status = 'active'
		   and provider in ('telegram', 'slack')`,
		workspaceID,
	)
	if err != nil {
		return nil, err
	}
	var telegramMeta, slackMeta map[string]any
	for _, row := range rows {
		switch row.Provider {
		case "telegram":
			telegramMeta = row.Meta.V
		case "slack":
			slackMeta = row.Meta.V
		}
	}
	svc := services.From(ctx)
	var telegramLinked, slackLinked any
	if telegramMeta != nil {
		telegramLinked = map[string]any{"username": nullableText(telegramMeta["username"])}
	}
	if slackMeta != nil {
		slackLinked = map[string]any{"teamName": nullableText(slackMeta["team_name"])}
	}
	botUsername := any(nil)
	if svc.TelegramUsername != "" {
		botUsername = svc.TelegramUsername
	}
	return map[string]any{
		"ok": true,
		"status": map[string]any{
			"stateReady": svc.DatabaseURL != "",
			"publicUrl":  strings.HasPrefix(svc.ChatPublicURL, "https://"),
			"telegram": map[string]any{
				"configured":  telegramConfigured(svc),
				"botUsername": botUsername,
				"linked":      telegramLinked,
			},
			"slack": map[string]any{
				"configured": slackConfigured(svc),
				"linked":     slackLinked,
			},
		},
	}, nil
}

func CreateTelegramLink(ctx context.Context, workspaceID, userID string) (string, error) {
	svc := services.From(ctx)
	if !telegramConfigured(svc) {
		return "", errors.New("服务端尚未配置 Telegram，请参考 .env.example 中的聊天渠道配置。")
	}
	if !ownedWorkspace(ctx, workspaceID, userID) {
		return "", errors.New("工作空间不存在。")
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	code := base64.RawURLEncoding.EncodeToString(raw)
	if _, err := db.Exec(ctx,
		`insert into telegram_link_codes (code, user_id, workspace_id)
		 values (?, cast(? as uuid), cast(? as uuid))`,
		code, userID, workspaceID,
	); err != nil {
		return "", err
	}
	return "https://t.me/" + svc.TelegramUsername + "?start=" + code, nil
}

func UnlinkChannel(ctx context.Context, workspaceID, userID, provider string) error {
	if provider != "telegram" && provider != "slack" {
		return errors.New("不支持的聊天渠道。")
	}
	if !ownedWorkspace(ctx, workspaceID, userID) {
		return errors.New("工作空间不存在。")
	}
	if provider == "slack" {
		rows, _ := db.Select[string](ctx,
			`select external_id from connections
			 where workspace_id = cast(? as uuid) and provider = 'slack'`,
			workspaceID,
		)
		if len(rows) > 0 {
			_ = deleteSlackInstallation(ctx, rows[0])
		}
	}
	_, err := db.Exec(ctx,
		`delete from connections where workspace_id = cast(? as uuid) and provider = cast(? as connection_provider)`,
		workspaceID, provider,
	)
	return err
}

func LinkTelegramAccount(ctx context.Context, code, telegramUserID, username string, chatID int64) (string, string, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return "", "", errors.New("缺少关联码。")
	}
	var workspaceName, headName string
	err := db.Transaction(ctx, func(txCtx context.Context) error {
		rows, err := db.Select[struct {
			WorkspaceID string `db:"workspace_id"`
			UserID      string `db:"user_id"`
			Workspace   string `db:"name"`
		}](txCtx,
			`select c.workspace_id::text, c.user_id::text, w.name
			 from telegram_link_codes c
			 join workspaces w on w.id = c.workspace_id and w.owner_id = c.user_id
			 where c.code = ? and c.expires_at > now()`,
			code,
		)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return errors.New("这个关联链接已过期，请在 Dotty 的“设置 → 渠道”中重新创建。")
		}
		row := rows[0]
		workspaceName = row.Workspace
		if _, err := db.Exec(txCtx,
			`delete from connections
			 where provider = 'telegram' and (external_id = ? or workspace_id = cast(? as uuid))`,
			telegramUserID, row.WorkspaceID,
		); err != nil {
			return err
		}
		meta := map[string]any{"channel_id": strconv.FormatInt(chatID, 10), "username": username}
		if _, err := db.Exec(txCtx,
			`insert into connections (workspace_id, provider, external_id, meta, status)
			 values (cast(? as uuid), 'telegram', ?, cast(? as jsonb), 'active')`,
			row.WorkspaceID, telegramUserID, db.NewJSON(meta),
		); err != nil {
			return err
		}
		if _, err := db.Exec(txCtx, `delete from telegram_link_codes where code = ?`, code); err != nil {
			return err
		}
		names, _ := db.Select[string](txCtx,
			`select name from bots where workspace_id = cast(? as uuid) and role = 'head' order by created_at limit 1`,
			row.WorkspaceID,
		)
		if len(names) > 0 {
			headName = names[0]
		}
		return nil
	})
	return workspaceName, headName, err
}

func TelegramLinkForUser(ctx context.Context, telegramUserID string) (*channelLink, error) {
	return findChannelLink(ctx, "telegram", telegramUserID, "")
}

func SaveSlackInstallation(ctx context.Context, teamID string, install messaging.SlackInstallation) error {
	svc := services.From(ctx)
	encrypted, err := svc.Slack.EncryptToken(install.BotToken)
	if err != nil {
		return err
	}
	value, err := json.Marshal(map[string]any{
		"botToken":  encrypted,
		"botUserId": install.BotUserID,
		"teamName":  install.TeamName,
	})
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx,
		`insert into chat_state_cache (key_prefix, cache_key, value, expires_at)
		 values (?, ?, ?, null)
		 on conflict (key_prefix, cache_key) do update
		 set value = excluded.value, expires_at = null, updated_at = now()`,
		chatStatePrefix, slackInstallKey+teamID, string(value),
	)
	return err
}

func LoadSlackInstallation(ctx context.Context, teamID string) (messaging.SlackInstallation, error) {
	rows, err := db.Select[string](ctx,
		`select value from chat_state_cache
		 where key_prefix = ? and cache_key = ? and (expires_at is null or expires_at > now())`,
		chatStatePrefix, slackInstallKey+teamID,
	)
	if err != nil || len(rows) == 0 {
		return messaging.SlackInstallation{}, errors.New("Slack 尚未安装或安装信息已失效。")
	}
	var raw struct {
		BotToken  json.RawMessage `json:"botToken"`
		BotUserID string          `json:"botUserId"`
		TeamName  string          `json:"teamName"`
	}
	if err := json.Unmarshal([]byte(rows[0]), &raw); err != nil {
		return messaging.SlackInstallation{}, err
	}
	var token string
	if err := json.Unmarshal(raw.BotToken, &token); err != nil {
		var encrypted messaging.EncryptedValue
		if err := json.Unmarshal(raw.BotToken, &encrypted); err != nil {
			return messaging.SlackInstallation{}, err
		}
		token, err = services.From(ctx).Slack.DecryptToken(encrypted)
		if err != nil {
			return messaging.SlackInstallation{}, err
		}
	}
	return messaging.SlackInstallation{BotToken: token, BotUserID: raw.BotUserID, TeamName: raw.TeamName}, nil
}

func SaveSlackLink(ctx context.Context, workspaceID, teamID, userID, teamName string) error {
	return db.Transaction(ctx, func(txCtx context.Context) error {
		if _, err := db.Exec(txCtx,
			`delete from connections
			 where provider = 'slack' and (external_id = ? or workspace_id = cast(? as uuid))`,
			teamID, workspaceID,
		); err != nil {
			return err
		}
		_, err := db.Exec(txCtx,
			`insert into connections (workspace_id, provider, external_id, meta, status)
			 values (cast(? as uuid), 'slack', ?, cast(? as jsonb), 'active')`,
			workspaceID, teamID,
			db.NewJSON(map[string]any{"user_id": userID, "team_name": teamName}),
		)
		return err
	})
}

func deleteSlackInstallation(ctx context.Context, teamID string) error {
	_, err := db.Exec(ctx,
		`delete from chat_state_cache where key_prefix = ? and cache_key = ?`,
		chatStatePrefix, slackInstallKey+teamID,
	)
	return err
}

func ChannelLinkForSlack(ctx context.Context, teamID, userID string) (*channelLink, error) {
	return findChannelLink(ctx, "slack", teamID, userID)
}

func findChannelLink(ctx context.Context, provider, externalID, slackUserID string) (*channelLink, error) {
	rows, err := db.Select[struct {
		WorkspaceID string                  `db:"workspace_id"`
		OwnerID     string                  `db:"owner_id"`
		Provider    string                  `db:"provider"`
		ExternalID  string                  `db:"external_id"`
		Meta        db.JSON[map[string]any] `db:"meta"`
	}](ctx,
		`select c.workspace_id::text, w.owner_id::text, c.provider::text, c.external_id, c.meta
		 from connections c
		 join workspaces w on w.id = c.workspace_id
		 where c.provider = cast(? as connection_provider)
		   and c.external_id = ? and c.status = 'active'`,
		provider, externalID,
	)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	row := rows[0]
	if provider == "slack" {
		linkedUser, _ := row.Meta.V["user_id"].(string)
		if linkedUser == "" || linkedUser != slackUserID {
			return nil, nil
		}
	}
	return &channelLink{
		WorkspaceID: row.WorkspaceID, OwnerID: row.OwnerID, Provider: row.Provider,
		ExternalID: row.ExternalID, Meta: row.Meta.V,
	}, nil
}

func ChannelBotList(ctx context.Context, workspaceID string) []string {
	rows, err := db.Select[struct {
		Name string `db:"name"`
		Role string `db:"role"`
	}](ctx,
		`select name, role::text from bots where workspace_id = cast(? as uuid) order by created_at`,
		workspaceID,
	)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		label := row.Name
		if row.Role == "head" {
			label += "（默认接收消息）"
		}
		names = append(names, "• "+label)
	}
	return names
}

func RunChannelTurn(ctx context.Context, workspaceID, ownerID, text, via string) ChannelTurnResult {
	text = strings.TrimSpace(text)
	if text == "" {
		return ChannelTurnResult{BotName: "Dotty", IsHead: true, Reply: "目前只支持文字消息。"}
	}
	if _, err := rate.Attempt(ctx, "chat:workspace:"+workspaceID, rate.PerMinute(20)); err != nil {
		return ChannelTurnResult{BotName: "Dotty", IsHead: true, Reply: "消息发送过于频繁，请稍后重试。"}
	}
	bots, err := db.Select[channelBot](ctx,
		`select id::text, name, role::text from bots
		 where workspace_id = cast(? as uuid) order by created_at`,
		workspaceID,
	)
	if err != nil || len(bots) == 0 {
		return ChannelTurnResult{BotName: "Dotty", IsHead: true, Reply: "这个工作空间还没有 Bot。"}
	}
	selected, routedText := routeChannelMessage(text, bots)
	botID, botName, role := "", "", ""
	if selected != nil {
		botID, botName, role = selected.ID, selected.Name, selected.Role
	} else {
		for _, bot := range bots {
			if bot.Role == "head" {
				botID, botName, role = bot.ID, bot.Name, bot.Role
				break
			}
		}
	}
	if botID == "" {
		return ChannelTurnResult{BotName: "Dotty", IsHead: true, Reply: "这个工作空间没有可接收消息的 Bot。"}
	}
	message := ChatInputMessage{
		ID: via + "-" + uuid.NewString()[:16], Role: "user",
		Parts:   []map[string]any{{"type": "text", "text": truncateRunes(routedText, 4000)}},
		Channel: via,
	}
	var reply strings.Builder
	streamErr := RunChatStream(ctx, ownerID, botID, message, func(event map[string]any) error {
		switch event["type"] {
		case "text-delta":
			if delta, ok := event["delta"].(string); ok {
				reply.WriteString(delta)
			}
		case "error":
			if text, ok := event["errorText"].(string); ok && reply.Len() == 0 {
				reply.WriteString(text)
			}
		}
		return nil
	})
	textReply := strings.TrimSpace(reply.String())
	if streamErr != nil {
		if errors.Is(streamErr, ErrNoDeepSeek) {
			textReply = "聊天需要 DeepSeek API Key，请在服务端环境变量中添加 DEEPSEEK_API_KEY。"
		} else if textReply == "" {
			textReply = "回复时出了点问题，请稍后重试。"
		}
	}
	if textReply == "" {
		textReply = "已完成。"
	}
	return ChannelTurnResult{BotName: botName, IsHead: role == "head", Reply: truncateRunes(textReply, 3800)}
}

func routeChannelMessage(text string, bots []channelBot) (*channelBot, string) {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "@") {
		return nil, trimmed
	}
	after := strings.ToLower(trimmed[1:])
	ordered := append([]channelBot(nil), bots...)
	sort.SliceStable(ordered, func(i, j int) bool { return len(ordered[i].Name) > len(ordered[j].Name) })
	for _, bot := range ordered {
		name := strings.ToLower(bot.Name)
		if !strings.HasPrefix(after, name) {
			continue
		}
		rest := after[len(name):]
		if rest != "" && !strings.ContainsRune(" \t\r\n,:", rune(rest[0])) {
			continue
		}
		selected := bot
		remainder := strings.TrimLeft(trimmed[1+len(bot.Name):], " \t\r\n,:")
		return &selected, remainder
	}
	return nil, trimmed
}

func NotifyInboxItem(ctx context.Context, itemID string) {
	rows, err := db.Select[struct {
		WorkspaceID string                  `db:"workspace_id"`
		Kind        string                  `db:"kind"`
		Action      *string                 `db:"action"`
		Title       string                  `db:"title"`
		Preview     db.JSON[map[string]any] `db:"preview"`
		BotName     string                  `db:"bot_name"`
	}](ctx,
		`select i.workspace_id::text, i.kind::text, i.action::text, i.title, i.preview,
		        coalesce(b.name, 'Bot') as bot_name
		 from inbox_items i left join bots b on b.id = i.bot_id
		 where i.id = cast(? as uuid)`,
		itemID,
	)
	if err != nil || len(rows) == 0 {
		return
	}
	item := rows[0]
	links, _ := linksForWorkspace(ctx, item.WorkspaceID, "")
	for _, link := range links {
		text, buttons := inboxMessage(item.Kind, item.Action, item.Title, item.Preview.V, item.BotName, itemID)
		if link.Provider == "telegram" {
			chatID, _ := strconv.ParseInt(fmt.Sprint(link.Meta["channel_id"]), 10, 64)
			if chatID != 0 {
				_ = services.From(ctx).Telegram.SendMessage(ctx, chatID, text, buttons)
			}
			continue
		}
		blocks := slackActionBlocks(itemID, item.Kind, item.Action, item.Title, text)
		_ = postToSlackLink(ctx, link, text, blocks)
	}
}

func NotifyInboxItemAsync(ctx context.Context, itemID string) {
	laravel.Background(ctx, func(background context.Context) error {
		NotifyInboxItem(background, itemID)
		return nil
	})
}

func NotifyWorkspace(ctx context.Context, workspaceID, text, only string) {
	links, _ := linksForWorkspace(ctx, workspaceID, only)
	for _, link := range links {
		text := truncateRunes(text, 3800)
		if link.Provider == "telegram" {
			chatID, _ := strconv.ParseInt(fmt.Sprint(link.Meta["channel_id"]), 10, 64)
			if chatID != 0 {
				_ = services.From(ctx).Telegram.SendMessage(ctx, chatID, text, nil)
			}
			continue
		}
		_ = postToSlackLink(ctx, link, text, nil)
	}
}

func NotifyWorkspaceAsync(ctx context.Context, workspaceID, text, only string) {
	laravel.Background(ctx, func(background context.Context) error {
		NotifyWorkspace(background, workspaceID, text, only)
		return nil
	})
}

func linksForWorkspace(ctx context.Context, workspaceID, only string) ([]channelLink, error) {
	query := `select c.workspace_id::text, w.owner_id::text, c.provider::text, c.external_id, c.meta
	          from connections c join workspaces w on w.id = c.workspace_id
	          where c.workspace_id = cast(? as uuid) and c.status = 'active'
	            and c.provider in ('telegram', 'slack')`
	args := []any{workspaceID}
	if only != "" {
		query += ` and c.provider = cast(? as connection_provider)`
		args = append(args, only)
	}
	rows, err := db.Select[struct {
		WorkspaceID string                  `db:"workspace_id"`
		OwnerID     string                  `db:"owner_id"`
		Provider    string                  `db:"provider"`
		ExternalID  string                  `db:"external_id"`
		Meta        db.JSON[map[string]any] `db:"meta"`
	}](ctx, query, args...)
	if err != nil {
		return nil, err
	}
	links := make([]channelLink, 0, len(rows))
	for _, row := range rows {
		links = append(links, channelLink{
			WorkspaceID: row.WorkspaceID, OwnerID: row.OwnerID, Provider: row.Provider,
			ExternalID: row.ExternalID, Meta: row.Meta.V,
		})
	}
	return links, nil
}

func postToSlackLink(ctx context.Context, link channelLink, text string, blocks []map[string]any) error {
	install, err := LoadSlackInstallation(ctx, link.ExternalID)
	if err != nil {
		return err
	}
	channel, threadTS := slackDestination(link.Meta)
	if channel == "" {
		userID := stringValue(link.Meta["user_id"])
		if userID == "" {
			return errors.New("Slack 关联缺少安装用户。")
		}
		channel, err = services.From(ctx).Slack.OpenDM(ctx, install.BotToken, userID)
		if err != nil {
			return err
		}
	}
	_, err = services.From(ctx).Slack.PostMessage(ctx, install.BotToken, messaging.SlackMessage{
		Channel: channel, ThreadTS: threadTS, Text: text, Blocks: blocks,
	})
	return err
}

func slackDestination(meta map[string]any) (string, string) {
	threadID := stringValue(meta["thread_id"])
	if threadID == "" {
		return "", ""
	}
	channel, root, found := strings.Cut(threadID, ":")
	if !found {
		return threadID, ""
	}
	return channel, root
}

func inboxMessage(kind string, action *string, title string, preview map[string]any, botName, itemID string) (string, [][]map[string]any) {
	if kind == "question" {
		text := "❓ " + botName + " 向你提问\n\n" + title
		if details := stringValue(preview["text"]); details != "" {
			text += "\n\n" + details
		}
		return text, [][]map[string]any{{
			{"text": "回答", "callback_data": "an:" + itemID},
			{"text": "跳过", "callback_data": "sk:" + itemID},
		}}
	}
	if kind == "access" {
		appName := stringValue(preview["app_name"])
		if appName == "" {
			appName = "GitHub"
		}
		text := "🔑 " + botName + " 需要 " + appName + "\n\n" + title
		return text, [][]map[string]any{{
			{"text": "授予权限", "callback_data": "ga:" + itemID},
			{"text": "暂不", "callback_data": "no:" + itemID},
		}}
	}
	verb := "执行操作"
	if action != nil {
		verb = map[string]string{
			"send": "发送", "pay": "支付", "publish": "发布", "delete": "删除",
			"merge": "合并", "create_bot": "添加 Bot", "create_department": "添加楼层",
			"create_routine": "创建例行任务",
		}[*action]
		if verb == "" {
			verb = "执行操作"
		}
	}
	return "✋ " + botName + " 想要" + verb + "\n\n" + title, [][]map[string]any{{
		{"text": "批准", "callback_data": "ap:" + itemID},
		{"text": "拒绝", "callback_data": "rj:" + itemID},
	}}
}

func slackActionBlocks(itemID, kind string, action *string, title, text string) []map[string]any {
	elements := []map[string]any{}
	if kind == "question" {
		elements = append(elements,
			slackButton("回答", "an", itemID, "primary"),
			slackButton("跳过", "sk", itemID, ""),
		)
	} else if kind == "access" {
		elements = append(elements,
			slackButton("授予权限", "ga", itemID, "primary"),
			slackButton("暂不", "no", itemID, "danger"),
		)
	} else {
		label := "批准"
		if action != nil && *action == "merge" {
			label = "合并"
		}
		elements = append(elements,
			slackButton(label, "ap", itemID, "primary"),
			slackButton("拒绝", "rj", itemID, "danger"),
		)
	}
	return []map[string]any{
		{"type": "section", "text": map[string]any{"type": "mrkdwn", "text": truncateRunes(text, 2900)}},
		{"type": "actions", "elements": elements},
	}
}

func slackButton(label, id, value, style string) map[string]any {
	element := map[string]any{
		"type": "button", "action_id": id, "value": value,
		"text": map[string]any{"type": "plain_text", "text": label},
	}
	if style != "" {
		element["style"] = style
	}
	return element
}

func DecideChannelInbox(ctx context.Context, link channelLink, action, itemID, answer string) string {
	if _, err := uuid.Parse(itemID); err != nil {
		return "事项不存在。"
	}
	rows, err := db.Select[string](ctx,
		`select workspace_id::text from inbox_items where id = cast(? as uuid)`,
		itemID,
	)
	if err != nil || len(rows) == 0 || rows[0] != link.WorkspaceID {
		return "事项不存在，或者不属于当前工作空间。"
	}
	authCtx := backendauth.WithUserID(ctx, link.OwnerID)
	var errDecision error
	switch action {
	case "ap":
		errDecision = DecideApproval(authCtx, itemID, ApprovalInput{Decision: "approve"})
	case "rj":
		errDecision = DecideApproval(authCtx, itemID, ApprovalInput{Decision: "reject"})
	case "an":
		// The caller stores the pending answer after sending this prompt.
	case "ans":
		errDecision = AnswerQuestion(authCtx, itemID, answer)
	case "sk":
		errDecision = SkipQuestion(authCtx, itemID)
	case "ga":
		errDecision = GrantAppAccess(authCtx, itemID)
	case "no":
		errDecision = DeclineAccess(authCtx, itemID)
	default:
		if strings.HasPrefix(action, "h") {
			index, parseErr := strconv.Atoi(strings.TrimPrefix(action, "h"))
			if parseErr == nil {
				botID, holderErr := accessHolderBotID(ctx, itemID, index)
				if holderErr != nil {
					return holderErr.Error()
				}
				errDecision = HandOffForApp(authCtx, itemID, botID)
			}
		} else {
			return "未知操作。"
		}
	}
	if errDecision != nil {
		if _, message, ok := Failure(errDecision); ok {
			return message
		}
		return "操作失败，请稍后重试。"
	}
	message := map[string]string{
		"ap": "已批准，Bot 会继续执行。", "rj": "已拒绝，没有执行操作。",
		"sk": "已跳过，Bot 会自行判断。", "ga": "权限已授予。",
		"no": "已取消，Bot 会继续处理。",
	}[action]
	if message == "" && strings.HasPrefix(action, "h") {
		return "已移交，Bot 会继续处理。"
	}
	return message
}

func accessHolderBotID(ctx context.Context, itemID string, index int) (string, error) {
	rows, err := db.Select[db.JSON[map[string]any]](ctx,
		`select preview from inbox_items where id = cast(? as uuid)`,
		itemID,
	)
	if err != nil || len(rows) == 0 {
		return "", errors.New("这个事项已不存在。")
	}
	holders, _ := rows[0].V["holders"].([]any)
	if index < 0 || index >= len(holders) {
		return "", errors.New("这个 Bot 已不可用。")
	}
	holder, _ := holders[index].(map[string]any)
	id := stringValue(holder["id"])
	if id == "" {
		return "", errors.New("这个 Bot 已不可用。")
	}
	return id, nil
}

func SavePendingAnswer(ctx context.Context, key, itemID string) error {
	_, err := db.Exec(ctx,
		`insert into chat_state_cache (key_prefix, cache_key, value, expires_at)
		 values (?, ?, ?, now() + interval '15 minutes')
		 on conflict (key_prefix, cache_key) do update
		 set value = excluded.value, expires_at = excluded.expires_at, updated_at = now()`,
		answerPrefix, key, itemID,
	)
	return err
}

func TakePendingAnswer(ctx context.Context, key string) string {
	rows, err := db.Select[string](ctx,
		`delete from chat_state_cache
		 where key_prefix = ? and cache_key = ? and expires_at > now()
		 returning value`,
		answerPrefix, key,
	)
	if err != nil || len(rows) == 0 {
		return ""
	}
	return rows[0]
}

func SaveSlackThread(ctx context.Context, link channelLink, threadID string) {
	if stringValue(link.Meta["thread_id"]) == threadID {
		return
	}
	meta := cloneMap(link.Meta)
	meta["thread_id"] = threadID
	_, _ = db.Exec(ctx,
		`update connections set meta = cast(? as jsonb)
		 where provider = 'slack' and external_id = ? and workspace_id = cast(? as uuid)`,
		db.NewJSON(meta), link.ExternalID, link.WorkspaceID,
	)
}

func ownedWorkspace(ctx context.Context, workspaceID, userID string) bool {
	if _, err := uuid.Parse(workspaceID); err != nil {
		return false
	}
	rows, err := db.Select[int](ctx,
		`select 1 from workspaces where id = cast(? as uuid) and owner_id = cast(? as uuid)`,
		workspaceID, userID,
	)
	return err == nil && len(rows) > 0
}

func telegramConfigured(svc *services.Services) bool {
	return svc.DatabaseURL != "" && svc.TelegramToken != "" &&
		svc.TelegramWebhookID != "" && svc.TelegramUsername != ""
}

func slackConfigured(svc *services.Services) bool {
	return svc.Slack.Configured()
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
	case json.Number:
		return typed.String()
	default:
		return ""
	}
}

func cloneMap(source map[string]any) map[string]any {
	clone := make(map[string]any, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}
