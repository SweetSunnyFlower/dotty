package github

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/services"
	"app/support/api"
	"app/support/backendauth"
	"app/support/githubapp"
)

const installCookie = "dotty_gh_install"

type installState struct {
	Workspace string `json:"w"`
	User      string `json:"u"`
	Origin    string `json:"o"`
	Expires   int64  `json:"e"`
}

type installQuery struct {
	Workspace string `json:"workspace"`
}

type callbackQuery struct {
	State          string `json:"state"`
	Error          string `json:"error"`
	SetupAction    string `json:"setup_action"`
	Code           string `json:"code"`
	InstallationID string `json:"installation_id"`
}

type connectionRow struct {
	ExternalID string                  `db:"external_id"`
	Meta       db.JSON[map[string]any] `db:"meta"`
	Status     string                  `db:"status"`
}

func Status(r *web.Request) *web.Response {
	workspaceID := r.PathValue("workspace")
	userID := backendauth.UserID(r)
	status, err := ReadStatus(r, workspaceID, userID)
	if err != nil {
		if db.IsNotFound(err) {
			return api.Error(http.StatusNotFound, "工作空间不存在。")
		}
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"ok": true, "status": status})
}

func ReadStatus(ctx context.Context, workspaceID, userID string) (map[string]any, error) {
	if !owned(ctx, workspaceID, userID) {
		return nil, &db.NotFoundError{Table: "workspaces"}
	}
	app, err := actions.GitHubAppState(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	rows, err := db.Table("connections").
		Select("external_id", "meta", "status").
		WhereEq("workspace_id", workspaceID).
		WhereEq("provider", "github").
		Limit(1).
		Get[connectionRow](ctx)
	if err != nil {
		return nil, err
	}
	if !app.Configured || len(rows) == 0 {
		return map[string]any{"configured": app.Configured, "app": app, "link": nil}, nil
	}
	row := rows[0]
	var repos []string
	repoCount := 0
	if client, err := actions.GitHubClient(ctx, workspaceID); err == nil && row.Status == "active" {
		if items, err := client.InstallationRepos(ctx, row.ExternalID); err == nil {
			for _, repo := range items {
				repos = append(repos, repo.FullName)
			}
			repoCount = len(repos)
			if len(repos) > 6 {
				repos = repos[:6]
			}
		} else {
			repos = nil
			repoCount = -1
		}
	}
	var repoValue any = repos
	var countValue any = repoCount
	if repoCount < 0 {
		repoValue = nil
		countValue = nil
	}
	meta := row.Meta.V
	link := map[string]any{
		"account":   meta["account"],
		"selection": fallback(meta["repository_selection"], "all"),
		"manageUrl": fallback(meta["html_url"], "https://github.com/settings/installations"),
		"status":    row.Status,
		"repos":     repoValue,
		"repoCount": countValue,
	}
	return map[string]any{"configured": app.Configured, "app": app, "link": link}, nil
}

func UpdateConfig(r *web.Request) *web.Response {
	input, err := r.Validate[actions.GitHubAppInput]()
	if err != nil {
		return web.Fail(err)
	}
	err = actions.SaveGitHubApp(r, r.PathValue("workspace"), backendauth.UserID(r), input)
	if err == nil {
		actions.BroadcastWorkspaceChange(r, r.PathValue("workspace"), "github", "updated", nil, nil)
	}
	return respond(r, err)
}

func DestroyConfig(r *web.Request) *web.Response {
	err := actions.DeleteGitHubApp(r, r.PathValue("workspace"), backendauth.UserID(r))
	if err == nil {
		actions.BroadcastWorkspaceChange(r, r.PathValue("workspace"), "github", "deleted", nil, nil)
	}
	return respond(r, err)
}

func Unlink(r *web.Request) *web.Response {
	workspaceID := r.PathValue("workspace")
	if !owned(r, workspaceID, backendauth.UserID(r)) {
		return api.RequestError(r, http.StatusNotFound, "工作空间不存在。", "")
	}
	_, err := db.Table("connections").
		WhereEq("workspace_id", workspaceID).
		WhereEq("provider", "github").
		Delete(r)
	if err != nil {
		return web.Fail(err)
	}
	actions.BroadcastWorkspaceChange(r, workspaceID, "github", "deleted", nil, nil)
	return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
}

func Install(r *web.Request) *web.Response {
	query, err := r.Query[installQuery]()
	if err != nil {
		return web.Fail(err)
	}
	workspaceID := query.Workspace
	user := models.CurrentUser(r)
	if user == nil {
		return web.Redirect("/login")
	}
	back := func(status string) *web.Response {
		return web.Redirect("/workspace/" + url.PathEscape(workspaceID) + "?settings=connectors&github=" + status)
	}
	if workspaceID == "" || !owned(r, workspaceID, user.ID) {
		return web.Abort(http.StatusNotFound)
	}
	client, err := actions.GitHubClient(r, workspaceID)
	if errors.Is(err, actions.ErrGitHubAppNotConfigured) {
		return back("not-configured")
	}
	if err != nil {
		return web.Fail(err)
	}
	state, err := signInstallState(client.Config.ClientSecret, installState{
		Workspace: workspaceID,
		User:      user.ID,
		Origin:    strings.TrimRight(services.From(r).SiteURL, "/"),
		Expires:   date.Now(r).Add(30 * time.Minute).Unix(),
	})
	if err != nil {
		return web.Fail(err)
	}
	target := "https://github.com/apps/" + url.PathEscape(client.Slug()) + "/installations/new?state=" + url.QueryEscape(state)
	cookie := &http.Cookie{
		Name: installCookie, Value: state, Path: "/api/github",
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: strings.HasPrefix(services.From(r).SiteURL, "https://"),
		MaxAge: 30 * 60,
	}
	return web.Redirect(target).WithCookie(cookie)
}

func Callback(r *web.Request) *web.Response {
	query, err := r.Query[callbackQuery]()
	if err != nil {
		return web.Fail(err)
	}
	rawState := query.State
	if rawState == "" {
		if cookie, err := r.Cookie(installCookie); err == nil {
			rawState = cookie.Value
		}
	}
	workspaceID := installStateWorkspace(rawState)
	if workspaceID == "" {
		return web.Text("GitHub 连接链接无效，请从设置中重新开始。").WithStatus(http.StatusBadRequest)
	}
	client, err := actions.GitHubClient(r, workspaceID)
	if err != nil {
		return web.Text("尚未保存 GitHub App 配置，请先在设置中填写并保存。").WithStatus(http.StatusBadRequest)
	}
	state, ok := verifyInstallState(client.Config.ClientSecret, rawState, date.Now(r))
	if !ok {
		return web.Text("GitHub 连接链接已过期，请从设置中重新开始。").WithStatus(http.StatusBadRequest)
	}
	back := func(status string) *web.Response {
		return web.Redirect(state.Origin + "/workspace/" + url.PathEscape(state.Workspace) + "?settings=connectors&github=" + status).
			WithoutCookie(installCookie)
	}
	if query.Error != "" {
		return back("cancelled")
	}
	if query.SetupAction == "request" {
		return back("requested")
	}
	code := query.Code
	if code == "" || !owned(r, state.Workspace, state.User) {
		return back("failed")
	}
	token, err := client.UserToken(r, code)
	if err != nil {
		return back("failed")
	}
	installations, err := client.UserInstallations(r, token)
	if err != nil {
		return back("failed")
	}
	installationID := query.InstallationID
	var selected *githubapp.Installation
	for index := range installations {
		item := installations[index]
		if installationID != "" {
			if strconv.FormatInt(item.ID, 10) == installationID {
				selected = &item
				break
			}
		} else if len(installations) == 1 {
			selected = &item
		}
	}
	if selected == nil {
		return back("failed")
	}
	installation, err := client.Installation(r, strconv.FormatInt(selected.ID, 10))
	if err != nil {
		return back("failed")
	}
	status := "active"
	if installation.SuspendedAt != nil {
		status = "needs_reconnect"
	}
	meta := map[string]any{
		"account":              nil,
		"account_type":         nil,
		"repository_selection": installation.RepositorySelection,
		"html_url":             installation.HTMLURL,
	}
	if installation.Account != nil {
		meta["account"] = installation.Account.Login
		meta["account_type"] = installation.Account.Type
	}
	_, err = db.Table("connections").Upsert(r, []db.Values{{
		"workspace_id": state.Workspace, "provider": "github",
		"external_id": strconv.FormatInt(installation.ID, 10), "status": status, "meta": db.NewJSON(meta),
	}}, []string{"workspace_id", "provider"}, []string{"external_id", "status", "meta"})
	if err != nil {
		return back("failed")
	}
	actions.BroadcastWorkspaceChange(r, state.Workspace, "github", "connected", nil, nil)
	return back("connected")
}

func Webhook(r *web.Request) *web.Response {
	payload, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
	if err != nil {
		return api.Error(http.StatusBadRequest, "无法读取 webhook。")
	}
	valid, err := actions.VerifyGitHubWebhook(r, payload, r.Header.Get("X-Hub-Signature-256"))
	if err != nil {
		return web.Fail(err)
	}
	if !valid {
		return api.Error(http.StatusUnauthorized, "webhook 签名无效。")
	}
	var event struct {
		Action       string `json:"action"`
		Installation *struct {
			ID int64 `json:"id"`
		} `json:"installation"`
	}
	if err := json.Unmarshal(payload, &event); err != nil {
		return api.Error(http.StatusBadRequest, "webhook 内容无效。")
	}
	if event.Installation == nil {
		return web.NoContent()
	}
	status := ""
	switch event.Action {
	case "deleted", "suspend":
		status = "needs_reconnect"
	case "created", "unsuspend":
		status = "active"
	case "new_permissions_accepted":
		status = "active"
	}
	if status != "" {
		workspaceIDs, _ := db.Table("connections").
			WhereEq("provider", "github").
			WhereEq("external_id", strconv.FormatInt(event.Installation.ID, 10)).
			Pluck[string](r, "workspace_id")
		_, _ = db.Table("connections").
			WhereEq("provider", "github").
			WhereEq("external_id", strconv.FormatInt(event.Installation.ID, 10)).
			Update(r, db.Values{"status": status})
		for _, workspaceID := range workspaceIDs {
			actions.BroadcastWorkspaceChange(r, workspaceID, "github", "updated", nil, nil)
		}
	}
	return web.NoContent()
}

func signInstallState(secret string, state installState) (string, error) {
	payload, err := json.Marshal(state)
	if err != nil {
		return "", err
	}
	data := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("github-install:" + data))
	return data + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

func installStateWorkspace(raw string) string {
	data, _, ok := strings.Cut(raw, ".")
	if !ok {
		return ""
	}
	decoded, err := base64.RawURLEncoding.DecodeString(data)
	if err != nil {
		return ""
	}
	var state installState
	if json.Unmarshal(decoded, &state) != nil {
		return ""
	}
	return state.Workspace
}

func verifyInstallState(secret, raw string, now time.Time) (installState, bool) {
	if secret == "" || raw == "" {
		return installState{}, false
	}
	data, givenText, ok := strings.Cut(raw, ".")
	if !ok {
		return installState{}, false
	}
	given, err := base64.RawURLEncoding.DecodeString(givenText)
	if err != nil {
		return installState{}, false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("github-install:" + data))
	if !hmac.Equal(given, mac.Sum(nil)) {
		return installState{}, false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(data)
	if err != nil {
		return installState{}, false
	}
	var state installState
	if err := json.Unmarshal(decoded, &state); err != nil {
		return installState{}, false
	}
	return state, state.Expires > now.Unix()
}

func owned(ctx context.Context, workspaceID, userID string) bool {
	workspace, ok, err := actions.OwnedWorkspace(ctx, workspaceID, userID)
	return err == nil && ok && workspace.OwnerID == userID
}

func fallback(value any, defaultValue string) any {
	if value == nil || value == "" {
		return defaultValue
	}
	return value
}

func respond(r *web.Request, err error) *web.Response {
	if err == nil {
		return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
	}
	if status, message, ok := actions.Failure(err); ok {
		return api.RequestError(r, status, message, "")
	}
	return web.Fail(err)
}
