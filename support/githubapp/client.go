package githubapp

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/httpclient"
)

const (
	defaultAPIURL = "https://api.github.com"
	userAgent     = "dotty-github-app"
)

type Config struct {
	AppID         string
	Slug          string
	PrivateKey    string
	ClientID      string
	ClientSecret  string
	WebhookSecret string
	APIURL        string
}

type Client struct {
	Config  Config
	timeout time.Duration

	mu     sync.Mutex
	tokens map[string]cachedToken
}

type cachedToken struct {
	value   string
	expires time.Time
}

type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("GitHub %d: %s", e.Status, e.Message)
}

type Permissions map[string]string

var ReadPermissions = Permissions{
	"metadata": "read", "contents": "read", "issues": "read",
	"pull_requests": "read", "checks": "read",
}

type Repo struct {
	FullName        string  `json:"full_name"`
	Name            string  `json:"name"`
	Private         bool    `json:"private"`
	DefaultBranch   string  `json:"default_branch"`
	Description     *string `json:"description"`
	OpenIssuesCount int     `json:"open_issues_count"`
	PushedAt        *string `json:"pushed_at"`
	Archived        bool    `json:"archived"`
	Owner           struct {
		Login string `json:"login"`
	} `json:"owner"`
}

type Installation struct {
	ID      int64 `json:"id"`
	Account *struct {
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"account"`
	RepositorySelection string  `json:"repository_selection"`
	HTMLURL             string  `json:"html_url"`
	SuspendedAt         *string `json:"suspended_at"`
}

func New(config Config) *Client {
	if config.APIURL == "" {
		config.APIURL = defaultAPIURL
	}
	return &Client{
		Config:  config,
		timeout: 30 * time.Second,
		tokens:  map[string]cachedToken{},
	}
}

func (c *Client) Configured() bool {
	return c != nil &&
		strings.TrimSpace(c.Config.AppID) != "" &&
		strings.TrimSpace(c.Config.Slug) != "" &&
		strings.TrimSpace(c.Config.PrivateKey) != "" &&
		strings.TrimSpace(c.Config.ClientID) != "" &&
		strings.TrimSpace(c.Config.ClientSecret) != ""
}

func ValidateConfig(config Config) error {
	appID := strings.TrimSpace(config.AppID)
	if id, err := strconv.ParseInt(appID, 10, 64); err != nil || id <= 0 {
		return fmt.Errorf("App ID 必须是 GitHub 提供的数字 ID")
	}
	slug := strings.TrimSpace(config.Slug)
	if !appSlugPattern.MatchString(slug) {
		return fmt.Errorf("App slug 只能包含小写字母、数字和连字符，且不能以连字符开头或结尾")
	}
	if strings.TrimSpace(config.PrivateKey) == "" {
		return fmt.Errorf("请填写 GitHub App 私钥")
	}
	if _, err := New(config).privateKey(); err != nil {
		return err
	}
	if strings.TrimSpace(config.ClientID) == "" {
		return fmt.Errorf("请填写 Client ID")
	}
	if strings.TrimSpace(config.ClientSecret) == "" {
		return fmt.Errorf("请填写 Client Secret")
	}
	if strings.TrimSpace(config.WebhookSecret) == "" {
		return fmt.Errorf("请填写 Webhook Secret")
	}
	return nil
}

func (c *Client) Slug() string {
	return strings.TrimSpace(c.Config.Slug)
}

func (c *Client) API(ctx context.Context, token, method, path string, body any, query map[string]string) ([]byte, error) {
	endpoint := path
	if !strings.HasPrefix(path, "http://") && !strings.HasPrefix(path, "https://") {
		endpoint = strings.TrimRight(c.Config.APIURL, "/") + path
	}
	if token == "app" {
		jwt, err := c.appJWT(ctx)
		if err != nil {
			return nil, err
		}
		token = jwt
	}
	request := httpclient.Accept("application/vnd.github+json").
		Header("X-GitHub-Api-Version", "2022-11-28").
		UserAgent(userAgent).
		Timeout(c.timeout)
	if token != "" {
		request = request.Token(token)
	}
	if body != nil {
		request = request.JSON(body)
	}
	if len(query) > 0 {
		values := url.Values{}
		for key, value := range query {
			if value != "" {
				values.Set(key, value)
			}
		}
		request = request.Query(values)
	}
	response, err := request.Send(ctx, method, endpoint)
	if err != nil {
		return nil, err
	}
	if response.Status == http.StatusNoContent {
		return nil, nil
	}
	if !response.Successful() {
		var failure struct {
			Message string `json:"message"`
		}
		failure, _ = response.JSON[struct {
			Message string `json:"message"`
		}]()
		if failure.Message == "" {
			failure.Message = http.StatusText(response.Status)
		}
		return nil, &APIError{Status: response.Status, Message: failure.Message}
	}
	return response.Body, nil
}

func (c *Client) InstallationToken(ctx context.Context, installationID, repo string, permissions Permissions) (string, error) {
	permissionJSON, _ := json.Marshal(permissions)
	key := installationID + "|" + repo + "|" + string(permissionJSON)
	c.mu.Lock()
	if cached, ok := c.tokens[key]; ok && cached.expires.Sub(date.Now(ctx)) > 5*time.Minute {
		c.mu.Unlock()
		return cached.value, nil
	}
	c.mu.Unlock()

	body := map[string]any{}
	if repo != "" {
		body["repositories"] = []string{repo}
	}
	if len(permissions) > 0 {
		body["permissions"] = permissions
	}
	payload, err := c.API(ctx, "app", http.MethodPost,
		"/app/installations/"+url.PathEscape(installationID)+"/access_tokens", body, nil)
	if err != nil {
		return "", err
	}
	var result struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(payload, &result); err != nil {
		return "", err
	}
	c.mu.Lock()
	c.tokens[key] = cachedToken{value: result.Token, expires: result.ExpiresAt}
	c.mu.Unlock()
	return result.Token, nil
}

func (c *Client) Installation(ctx context.Context, id string) (Installation, error) {
	payload, err := c.API(ctx, "app", http.MethodGet, "/app/installations/"+url.PathEscape(id), nil, nil)
	if err != nil {
		return Installation{}, err
	}
	var installation Installation
	err = json.Unmarshal(payload, &installation)
	return installation, err
}

func (c *Client) InstallationRepos(ctx context.Context, installationID string) ([]Repo, error) {
	token, err := c.InstallationToken(ctx, installationID, "", Permissions{"metadata": "read"})
	if err != nil {
		return nil, err
	}
	var repos []Repo
	for page := 1; page <= 3; page++ {
		payload, err := c.API(ctx, token, http.MethodGet, "/installation/repositories", nil, map[string]string{
			"per_page": "100", "page": strconv.Itoa(page),
		})
		if err != nil {
			return nil, err
		}
		var result struct {
			Repositories []Repo `json:"repositories"`
			TotalCount   int    `json:"total_count"`
		}
		if err := json.Unmarshal(payload, &result); err != nil {
			return nil, err
		}
		repos = append(repos, result.Repositories...)
		if len(repos) >= result.TotalCount || len(result.Repositories) < 100 {
			break
		}
	}
	return repos, nil
}

func (c *Client) UserToken(ctx context.Context, code string) (string, error) {
	response, err := httpclient.JSON(map[string]string{
		"client_id": c.Config.ClientID, "client_secret": c.Config.ClientSecret, "code": code,
	}).AcceptJSON().UserAgent(userAgent).Timeout(c.timeout).
		Post(ctx, "https://github.com/login/oauth/access_token")
	if err != nil {
		return "", err
	}
	var result struct {
		AccessToken      string `json:"access_token"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	result, err = response.JSON[struct {
		AccessToken      string `json:"access_token"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}]()
	if err != nil {
		if !response.Successful() {
			return "", &APIError{Status: response.Status, Message: response.Text()}
		}
		return "", err
	}
	if result.AccessToken == "" {
		if result.ErrorDescription != "" {
			return "", fmt.Errorf("%s", result.ErrorDescription)
		}
		return "", fmt.Errorf("GitHub 未能完成登录")
	}
	return result.AccessToken, nil
}

func (c *Client) UserInstallations(ctx context.Context, userToken string) ([]Installation, error) {
	payload, err := c.API(ctx, userToken, http.MethodGet, "/user/installations", nil, map[string]string{"per_page": "100"})
	if err != nil {
		return nil, err
	}
	var result struct {
		Installations []Installation `json:"installations"`
	}
	err = json.Unmarshal(payload, &result)
	return result.Installations, err
}

func (c *Client) appJWT(ctx context.Context) (string, error) {
	key, err := c.privateKey()
	if err != nil {
		return "", err
	}
	now := date.Now(ctx).Unix()
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	payload, _ := json.Marshal(map[string]any{"iat": now - 60, "exp": now + 9*60, "iss": c.Config.AppID})
	unsigned := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

func (c *Client) privateKey() (*rsa.PrivateKey, error) {
	raw := strings.TrimSpace(c.Config.PrivateKey)
	if len(raw) >= 2 && ((raw[0] == '"' && raw[len(raw)-1] == '"') || (raw[0] == '\'' && raw[len(raw)-1] == '\'')) {
		raw = raw[1 : len(raw)-1]
	}
	raw = strings.ReplaceAll(raw, "\\r", "")
	raw = strings.ReplaceAll(raw, "\\n", "\n")
	if !strings.Contains(raw, "-----BEGIN") {
		if decoded, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(raw), "")); err == nil {
			raw = string(decoded)
		}
	}
	block, _ := pem.Decode([]byte(raw))
	if block == nil {
		return nil, fmt.Errorf("GitHub App 私钥不是有效的 PEM")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("无法解析 GitHub App 私钥")
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("GitHub App 私钥不是 RSA 私钥")
	}
	return key, nil
}

func ValidWebhookSignature(secret string, payload []byte, signature string) bool {
	if secret == "" || !strings.HasPrefix(signature, "sha256=") {
		return false
	}
	given, err := hex.DecodeString(strings.TrimPrefix(signature, "sha256="))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return hmac.Equal(given, mac.Sum(nil))
}

var repoPattern = regexp.MustCompile(`^([A-Za-z0-9_.-]{1,100})/([A-Za-z0-9_.-]{1,100})$`)
var appSlugPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,98}[a-z0-9])?$`)

func ParseRepo(value string) (owner, name, full string, ok bool) {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "https://github.com/")
	value = strings.TrimSuffix(value, ".git")
	match := repoPattern.FindStringSubmatch(value)
	if match == nil {
		return "", "", "", false
	}
	return match[1], match[2], match[1] + "/" + match[2], true
}
