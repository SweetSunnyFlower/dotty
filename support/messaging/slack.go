package messaging

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const slackAPI = "https://slack.com/api/"

type SlackClient struct {
	ClientID      string
	ClientSecret  string
	SigningSecret string
	EncryptionKey string
	HTTP          *http.Client
}

type SlackInstallation struct {
	BotToken  string `json:"botToken"`
	BotUserID string `json:"botUserId"`
	TeamName  string `json:"teamName"`
}

type EncryptedValue struct {
	IV   string `json:"iv"`
	Data string `json:"data"`
	Tag  string `json:"tag"`
}

func NewSlack(clientID, clientSecret, signingSecret, encryptionKey string) *SlackClient {
	return &SlackClient{
		ClientID: clientID, ClientSecret: clientSecret,
		SigningSecret: signingSecret, EncryptionKey: encryptionKey,
		HTTP: &http.Client{Timeout: 20 * time.Second},
	}
}

func (c *SlackClient) Configured() bool {
	return c.ClientID != "" && c.ClientSecret != "" && c.SigningSecret != "" && c.EncryptionKey != ""
}

func (c *SlackClient) VerifySignature(timestamp, signature string, body []byte) bool {
	if c.SigningSecret == "" || timestamp == "" || signature == "" {
		return false
	}
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || time.Since(time.Unix(seconds, 0)).Abs() > 5*time.Minute {
		return false
	}
	mac := hmac.New(sha256.New, []byte(c.SigningSecret))
	mac.Write([]byte("v0:" + timestamp + ":"))
	mac.Write(body)
	expected := "v0=" + hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(signature))
}

func (c *SlackClient) EncryptToken(token string) (*EncryptedValue, error) {
	key, err := decodeEncryptionKey(c.EncryptionKey)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, 12)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nil, nonce, []byte(token), nil)
	tagStart := len(sealed) - gcm.Overhead()
	return &EncryptedValue{
		IV:   base64.StdEncoding.EncodeToString(nonce),
		Data: base64.StdEncoding.EncodeToString(sealed[:tagStart]),
		Tag:  base64.StdEncoding.EncodeToString(sealed[tagStart:]),
	}, nil
}

func (c *SlackClient) DecryptToken(value EncryptedValue) (string, error) {
	key, err := decodeEncryptionKey(c.EncryptionKey)
	if err != nil {
		return "", err
	}
	nonce, err := base64.StdEncoding.DecodeString(value.IV)
	if err != nil {
		return "", err
	}
	data, err := base64.StdEncoding.DecodeString(value.Data)
	if err != nil {
		return "", err
	}
	tag, err := base64.StdEncoding.DecodeString(value.Tag)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, 12)
	if err != nil {
		return "", err
	}
	plain, err := gcm.Open(nil, nonce, append(data, tag...), nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func (c *SlackClient) AuthorizeURL(state, redirectURI string) string {
	values := url.Values{}
	values.Set("client_id", c.ClientID)
	values.Set("scope", strings.Join([]string{
		"app_mentions:read", "channels:history", "groups:history", "chat:write",
		"im:history", "im:read", "im:write", "users:read", "reactions:write",
	}, ","))
	values.Set("redirect_uri", redirectURI)
	values.Set("state", state)
	return "https://slack.com/oauth/v2/authorize?" + values.Encode()
}

type SlackOAuthResult struct {
	BotToken  string
	BotUserID string
	TeamID    string
	TeamName  string
	UserID    string
}

func (c *SlackClient) ExchangeCode(ctx context.Context, code, redirectURI string) (SlackOAuthResult, error) {
	form := url.Values{}
	form.Set("client_id", c.ClientID)
	form.Set("client_secret", c.ClientSecret)
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, slackAPI+"oauth.v2.access", strings.NewReader(form.Encode()))
	if err != nil {
		return SlackOAuthResult{}, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := c.httpClient().Do(request)
	if err != nil {
		return SlackOAuthResult{}, err
	}
	defer response.Body.Close()
	var payload struct {
		OK                  bool   `json:"ok"`
		Error               string `json:"error"`
		AccessToken         string `json:"access_token"`
		BotUserID           string `json:"bot_user_id"`
		IsEnterpriseInstall bool   `json:"is_enterprise_install"`
		Team                *struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"team"`
		AuthedUser *struct {
			ID string `json:"id"`
		} `json:"authed_user"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&payload); err != nil {
		return SlackOAuthResult{}, err
	}
	if !payload.OK || payload.AccessToken == "" || payload.Team == nil || payload.AuthedUser == nil {
		if payload.IsEnterpriseInstall {
			return SlackOAuthResult{}, errors.New("暂不支持企业级全组织安装，请将 Dotty 安装到单个 Slack 工作区")
		}
		return SlackOAuthResult{}, fmt.Errorf("Slack 返回错误：%s", payload.Error)
	}
	return SlackOAuthResult{
		BotToken: payload.AccessToken, BotUserID: payload.BotUserID,
		TeamID: payload.Team.ID, TeamName: payload.Team.Name, UserID: payload.AuthedUser.ID,
	}, nil
}

type SlackMessage struct {
	Channel  string
	ThreadTS string
	Text     string
	Blocks   []map[string]any
}

func (c *SlackClient) PostMessage(ctx context.Context, token string, message SlackMessage) (string, error) {
	body := map[string]any{"channel": message.Channel, "text": message.Text, "mrkdwn": true}
	if message.ThreadTS != "" {
		body["thread_ts"] = message.ThreadTS
	}
	if len(message.Blocks) > 0 {
		body["blocks"] = message.Blocks
	}
	var payload struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		TS    string `json:"ts"`
	}
	if err := c.call(ctx, token, "chat.postMessage", body, &payload); err != nil {
		return "", err
	}
	if !payload.OK {
		return "", fmt.Errorf("Slack 消息发送失败：%s", payload.Error)
	}
	return payload.TS, nil
}

func (c *SlackClient) OpenDM(ctx context.Context, token, userID string) (string, error) {
	var payload struct {
		OK      bool   `json:"ok"`
		Error   string `json:"error"`
		Channel struct {
			ID string `json:"id"`
		} `json:"channel"`
	}
	if err := c.call(ctx, token, "conversations.open", map[string]any{"users": userID}, &payload); err != nil {
		return "", err
	}
	if !payload.OK || payload.Channel.ID == "" {
		return "", fmt.Errorf("Slack 会话打开失败：%s", payload.Error)
	}
	return payload.Channel.ID, nil
}

func (c *SlackClient) Respond(ctx context.Context, responseURL, text string, replaceOriginal bool) error {
	body := map[string]any{"text": text, "replace_original": replaceOriginal}
	encoded, err := json.Marshal(body)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, responseURL, bytes.NewReader(encoded))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := c.httpClient().Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("Slack 响应失败：HTTP %d", response.StatusCode)
	}
	return nil
}

func (c *SlackClient) call(ctx context.Context, token, method string, body any, output any) error {
	encoded, err := json.Marshal(body)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, slackAPI+method, bytes.NewReader(encoded))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json; charset=utf-8")
	response, err := c.httpClient().Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("Slack API 返回 HTTP %d", response.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(output)
}

func (c *SlackClient) httpClient() *http.Client {
	if c.HTTP == nil {
		c.HTTP = &http.Client{Timeout: 20 * time.Second}
	}
	return c.HTTP
}

func decodeEncryptionKey(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) == 64 {
		key, err := hex.DecodeString(raw)
		if err == nil {
			return key, nil
		}
	}
	key, err := base64.StdEncoding.DecodeString(raw)
	if err == nil && len(key) == 32 {
		return key, nil
	}
	return nil, errors.New("SLACK_ENCRYPTION_KEY 必须是 32 字节的十六进制或 Base64 密钥")
}
