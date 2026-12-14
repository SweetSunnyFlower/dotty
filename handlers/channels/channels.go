package channels

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/services"
	"app/support/api"
	"app/support/backendauth"
	"app/support/messaging"
)

func Index(r *web.Request) *web.Response {
	result, err := actions.ChannelStatus(r, r.PathValue("workspace"), backendauth.UserID(r))
	if err != nil {
		return api.Error(http.StatusNotFound, err.Error())
	}
	return web.JSON(result)
}

func CreateTelegramLink(r *web.Request) *web.Response {
	link, err := actions.CreateTelegramLink(r, r.PathValue("workspace"), backendauth.UserID(r))
	if err != nil {
		return api.Error(http.StatusUnprocessableEntity, err.Error())
	}
	return web.JSON(map[string]any{"ok": true, "url": link})
}

func Unlink(r *web.Request) *web.Response {
	if err := actions.UnlinkChannel(
		r, r.PathValue("workspace"), backendauth.UserID(r), r.PathValue("provider"),
	); err != nil {
		return api.Error(http.StatusUnprocessableEntity, err.Error())
	}
	return api.OK()
}

func TelegramWebhook(r *web.Request) *web.Response {
	svc := services.From(r)
	if svc.TelegramToken == "" || svc.TelegramWebhookID == "" {
		return web.Text("服务端尚未配置 Telegram。").WithStatus(http.StatusServiceUnavailable)
	}
	if !messaging.ValidTelegramSecret(
		svc.TelegramWebhookID, r.Header.Get("X-Telegram-Bot-Api-Secret-Token"),
	) {
		return web.Text("invalid webhook secret").WithStatus(http.StatusUnauthorized)
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		return web.Text("invalid request body").WithStatus(http.StatusBadRequest)
	}
	r.Background(func(ctx context.Context) error {
		return actions.ProcessTelegramUpdate(ctx, raw)
	})
	return api.OK()
}

func SlackWebhook(r *web.Request) *web.Response {
	svc := services.From(r)
	if !svc.Slack.Configured() {
		return web.Text("服务端尚未配置 Slack。").WithStatus(http.StatusServiceUnavailable)
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		return web.Text("invalid request body").WithStatus(http.StatusBadRequest)
	}
	if !svc.Slack.VerifySignature(
		r.Header.Get("X-Slack-Request-Timestamp"),
		r.Header.Get("X-Slack-Signature"),
		raw,
	) {
		return web.Text("invalid signature").WithStatus(http.StatusUnauthorized)
	}
	payload, err := actions.ParseSlackWebhook(raw)
	if err != nil {
		return web.Text("invalid payload").WithStatus(http.StatusBadRequest)
	}
	if payload.Kind == "challenge" {
		return web.JSON(map[string]string{"challenge": payload.Challenge})
	}
	if r.Header.Get("X-Slack-Retry-Num") != "" {
		return api.OK()
	}
	r.Background(func(ctx context.Context) error {
		return actions.ProcessSlackWebhook(ctx, payload)
	})
	return api.OK()
}

type slackInstallState struct {
	Workspace string `json:"w"`
	User      string `json:"u"`
	Origin    string `json:"o"`
	Expires   int64  `json:"e"`
}

func SlackInstall(r *web.Request) *web.Response {
	svc := services.From(r)
	workspaceID := r.URL.Query().Get("workspace")
	user := models.CurrentUser(r)
	if user == nil {
		return web.Redirect("/login")
	}
	origin := strings.TrimRight(svc.SiteURL, "/")
	back := func(status string) *web.Response {
		return web.Redirect(origin + "/workspace/" + url.PathEscape(workspaceID) + "?settings=channels&slack=" + status)
	}
	if !owned(r, workspaceID, user.ID) {
		return web.Text("工作空间不存在。").WithStatus(http.StatusNotFound)
	}
	if !svc.Slack.Configured() {
		return back("not-configured")
	}
	if !strings.HasPrefix(svc.ChatPublicURL, "https://") {
		return back("no-public-url")
	}
	state, err := signSlackState(svc.SlackClientSecret, slackInstallState{
		Workspace: workspaceID, User: user.ID, Origin: origin,
		Expires: time.Now().Add(15 * time.Minute).Unix(),
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.Redirect(svc.Slack.AuthorizeURL(state, slackRedirectURI(svc)))
}

func SlackOAuth(r *web.Request) *web.Response {
	svc := services.From(r)
	state, ok := verifySlackState(svc.SlackClientSecret, r.URL.Query().Get("state"))
	if !ok {
		return web.Text("Slack 安装链接已过期，请从 Dotty 设置重新开始。").WithStatus(http.StatusBadRequest)
	}
	back := func(status string) *web.Response {
		return web.Redirect(state.Origin + "/workspace/" + url.PathEscape(state.Workspace) + "?settings=channels&slack=" + status)
	}
	if !svc.Slack.Configured() {
		return back("not-configured")
	}
	if r.URL.Query().Get("error") != "" {
		return back("cancelled")
	}
	code := r.URL.Query().Get("code")
	if code == "" || !owned(r, state.Workspace, state.User) {
		return back("failed")
	}
	install, err := svc.Slack.ExchangeCode(r, code, slackRedirectURI(svc))
	if err != nil {
		return back("failed")
	}
	if err := actions.SaveSlackInstallation(r, install.TeamID, messaging.SlackInstallation{
		BotToken: install.BotToken, BotUserID: install.BotUserID, TeamName: install.TeamName,
	}); err != nil {
		return back("failed")
	}
	if err := actions.SaveSlackLink(r, state.Workspace, install.TeamID, install.UserID, install.TeamName); err != nil {
		return back("failed")
	}
	if channel, err := svc.Slack.OpenDM(r, install.BotToken, install.UserID); err == nil {
		_, _ = svc.Slack.PostMessage(r, install.BotToken, messaging.SlackMessage{
			Channel: channel,
			Text:    "👋 Dotty 已连接。直接在这里发消息，总控 Bot 会接手处理；以 @ 加 Bot 名称开头可以和指定 Bot 对话。审批和问题会以按钮形式显示在这里。",
		})
	}
	return back("connected")
}

func slackRedirectURI(svc *services.Services) string {
	return strings.TrimRight(svc.ChatPublicURL, "/") + "/api/slack/oauth"
}

func signSlackState(secret string, state slackInstallState) (string, error) {
	encoded, err := json.Marshal(state)
	if err != nil {
		return "", err
	}
	data := base64.RawURLEncoding.EncodeToString(encoded)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(data))
	return data + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

func verifySlackState(secret, value string) (slackInstallState, bool) {
	if secret == "" {
		return slackInstallState{}, false
	}
	data, signature, ok := strings.Cut(value, ".")
	if !ok {
		return slackInstallState{}, false
	}
	given, err := base64.RawURLEncoding.DecodeString(signature)
	if err != nil {
		return slackInstallState{}, false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(data))
	if !hmac.Equal(given, mac.Sum(nil)) {
		return slackInstallState{}, false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(data)
	if err != nil {
		return slackInstallState{}, false
	}
	var state slackInstallState
	if err := json.Unmarshal(decoded, &state); err != nil || state.Expires <= time.Now().Unix() {
		return slackInstallState{}, false
	}
	return state, true
}

func owned(r *web.Request, workspaceID, userID string) bool {
	rows, err := db.Select[int](r,
		`select 1 from workspaces where id = cast(? as uuid) and owner_id = cast(? as uuid)`,
		workspaceID, userID,
	)
	return err == nil && len(rows) > 0
}
