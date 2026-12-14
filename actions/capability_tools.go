package actions

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"go.laravel.com/db"
)

func appendCapabilityTools(tools []AgentTool, chat *AgentContext, tc ToolContext) []AgentTool {
	keys := map[string]bool{}
	for _, key := range chat.Bot.ToolKeys {
		keys[key] = true
	}

	if keys["email.send"] {
		tools = append(tools, AgentTool{
			Spec: ToolSpec{
				Name:        "send_email",
				Description: "通过 SMTP 发送一封纯文本邮件。聊天中不会直接发送；必须创建后台任务，并在用户批准后才能发送。",
				Parameters: objectSchema(map[string]any{
					"to":      map[string]any{"type": "string", "minLength": 3, "maxLength": 2000, "description": "收件人，多个地址用英文逗号分隔"},
					"cc":      map[string]any{"type": "string", "maxLength": 2000, "description": "抄送，可选"},
					"bcc":     map[string]any{"type": "string", "maxLength": 2000, "description": "密送，可选"},
					"subject": map[string]any{"type": "string", "minLength": 1, "maxLength": 200, "description": "邮件主题"},
					"text":    map[string]any{"type": "string", "minLength": 1, "maxLength": 20000, "description": "邮件的纯文本正文"},
				}, []string{"to", "subject", "text"}),
			},
			Execute: func(ctx context.Context, args map[string]any) (any, error) {
				return sendEmail(ctx, chat, tc, args)
			},
		})
	}

	if keys["web.search"] {
		tools = append(tools, AgentTool{
			Spec: ToolSpec{
				Name:        "web_search",
				Description: "通过自建 SearXNG 搜索公开网页。使用精确查询，并引用返回的 URL。",
				Parameters: objectSchema(map[string]any{
					"query": map[string]any{"type": "string", "minLength": 2, "maxLength": 500},
					"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 10, "default": 6},
				}, []string{"query"}),
			},
			Execute: func(ctx context.Context, args map[string]any) (any, error) {
				return searchWeb(ctx, stringArg(args, "query"), intArg(args, "limit", 6))
			},
		})
	}
	if keys["browser.extract"] {
		tools = append(tools, AgentTool{
			Spec: ToolSpec{
				Name:        "browser_extract",
				Description: "读取公开网页并返回正文。私有地址和本地地址会被阻止。",
				Parameters: objectSchema(map[string]any{
					"url":      map[string]any{"type": "string", "maxLength": 2048},
					"maxChars": map[string]any{"type": "integer", "minimum": 500, "maximum": 30000, "default": 12000},
				}, []string{"url"}),
			},
			Execute: func(ctx context.Context, args map[string]any) (any, error) {
				return extractPage(ctx, stringArg(args, "url"), intArg(args, "maxChars", 12000))
			},
		})
	}
	if keys["watch.add"] {
		tools = append(tools, AgentTool{
			Spec: ToolSpec{
				Name:        "watch_add",
				Description: "添加价格监控。每次检查都会读取公开页面并记录第一个可见价格。",
				Parameters: objectSchema(map[string]any{
					"url":       map[string]any{"type": "string", "maxLength": 2048},
					"target":    map[string]any{"type": "string", "maxLength": 500, "default": "第一个可见价格"},
					"threshold": map[string]any{"type": "number"},
				}, []string{"url"}),
			},
			Execute: func(ctx context.Context, args map[string]any) (any, error) {
				return addWatch(ctx, chat, args)
			},
		})
	}
	if keys["watch.check"] {
		tools = append(tools, AgentTool{
			Spec: ToolSpec{
				Name:        "watch_check",
				Description: "检查一个或全部启用的价格监控，返回价格以及是否跌破阈值。",
				Parameters: objectSchema(map[string]any{
					"watchId": map[string]any{"type": "string", "description": "价格监控 UUID，省略时检查全部"},
				}, nil),
			},
			Execute: func(ctx context.Context, args map[string]any) (any, error) {
				return checkWatches(ctx, chat, stringArg(args, "watchId"))
			},
		})
	}

	if hasGitHubAppKey(chat.Bot.AppKeys) {
		tools = append(tools, githubTools(chat, tc)...)
		if tc.Mode == "run" && canCode(chat) {
			tools = append(tools, runCodeTaskTool(chat, tc))
		}
	}
	return tools
}

func botHasTool(bot AgentBot, key string) bool {
	if bot.Role == "head" {
		return true
	}
	for _, item := range bot.ToolKeys {
		if item == key {
			return true
		}
	}
	return false
}

func hasGitHubAppKey(keys []string) bool {
	return hasAppKey(keys, "github")
}

func canCode(chat *AgentContext) bool {
	engineering := false
	for _, floor := range chat.Floors {
		if floor.ID == chat.Bot.DepartmentID {
			engineering = floor.Kind == "engineering"
			break
		}
	}
	return engineering && hasGitHubAppKey(chat.Bot.AppKeys)
}

func addWatch(ctx context.Context, chat *AgentContext, args map[string]any) (any, error) {
	urlValue := stringArg(args, "url")
	if _, err := validatePublicURL(urlValue); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	target := strings.TrimSpace(stringArg(args, "target"))
	if target == "" {
		target = "第一个可见价格"
	}
	var threshold any
	if value, ok := args["threshold"].(float64); ok {
		threshold = value
	}
	id, err := db.SelectOne[string](ctx,
		`insert into watches (workspace_id, bot_id, url, target, threshold)
		 values (cast(? as uuid), cast(? as uuid), ?, ?, ?)
		 returning id::text`,
		chat.Bot.WorkspaceID, chat.Bot.ID, urlValue, target, threshold,
	)
	if err != nil {
		return map[string]any{"ok": false, "error": "添加价格监控失败。"}, nil
	}
	return map[string]any{"ok": true, "watchId": id, "url": urlValue, "threshold": threshold}, nil
}

func checkWatches(ctx context.Context, chat *AgentContext, watchID string) (any, error) {
	type watchRow struct {
		ID        string   `db:"id"`
		URL       string   `db:"url"`
		Target    string   `db:"target"`
		LastValue *float64 `db:"last_value"`
		Threshold *float64 `db:"threshold"`
	}
	query := `select id::text, url, target, last_value::float8, threshold::float8
	          from watches
	          where workspace_id = cast(? as uuid) and bot_id = cast(? as uuid)`
	args := []any{chat.Bot.WorkspaceID, chat.Bot.ID}
	if watchID != "" {
		if _, err := uuid.Parse(watchID); err != nil {
			return map[string]any{"ok": false, "error": "价格监控不存在。"}, nil
		}
		query += ` and id = cast(? as uuid)`
		args = append(args, watchID)
	}
	watches, err := db.Select[watchRow](ctx, query, args...)
	if err != nil {
		return map[string]any{"ok": false, "error": "读取价格监控失败。"}, nil
	}
	checked := make([]map[string]any, 0, len(watches))
	for _, watch := range watches {
		page, err := extractPage(ctx, watch.URL, 30000)
		if err != nil {
			checked = append(checked, map[string]any{"watchId": watch.ID, "url": watch.URL, "error": err.Error()})
			continue
		}
		payload, _ := page.(map[string]any)
		text, _ := payload["text"].(string)
		prices := findPrices(text)
		value := firstPriceValue(prices)
		crossed := value != nil && watch.Threshold != nil && *value <= *watch.Threshold
		_, _ = db.Exec(ctx,
			`update watches set last_value = ?, last_checked_at = now()
			 where id = cast(? as uuid) and workspace_id = cast(? as uuid)`,
			value, watch.ID, chat.Bot.WorkspaceID,
		)
		checked = append(checked, map[string]any{
			"watchId": watch.ID, "url": watch.URL, "prices": prices,
			"value": value, "threshold": watch.Threshold, "crossed": crossed,
		})
	}
	return map[string]any{"ok": true, "checked": checked}, nil
}

func intArg(args map[string]any, key string, fallback int) int {
	switch value := args[key].(type) {
	case float64:
		return int(value)
	case int:
		return value
	default:
		return fallback
	}
}

func numberArg(args map[string]any, key string, fallback float64) float64 {
	switch value := args[key].(type) {
	case float64:
		return value
	case int:
		return float64(value)
	default:
		return fallback
	}
}
