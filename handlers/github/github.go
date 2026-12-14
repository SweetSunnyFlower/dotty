package github

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/web"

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

type connectionRow struct {
	ExternalID string                  `db:"external_id"`
	Meta       db.JSON[map[string]any] `db:"meta"`
	Status     string                  `db:"status"`
}

func Status(r *web.Request) *web.Response {
	workspaceID := r.PathValue("workspace")
	rows, err := db.Select[connectionRow](r,
		`select external_id, meta, status::text
		 from connections c
		 join workspaces w on w.id = c.workspace_id
		 where c.workspace_id = cast(? as uuid) and c.provider = 'github'
		   and w.owner_id = cast(? as uuid)
		 limit 1`,
		workspaceID, backendauth.UserID(r),
	)
	if err != nil {
		return web.Fail(err)
	}
	client := services.From(r).GitHub
	if len(rows) == 0 {
		return web.JSON(map[string]any{
			"ok": true, "status": map[string]any{"configured": client.Configured(), "link": nil},
		})
	}
	row := rows[0]
	var repos []string
	repoCount := 0
	if client.Configured() && row.Status == "active" {
		if items, err := client.InstallationRepos(r, row.ExternalID); err == nil {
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
	return web.JSON(map[string]any{
		"ok": true, "status": map[string]any{"configured": client.Configured(), "link": link},
	})
}

func Unlink(r *web.Request) *web.Response {
	workspaceID := r.PathValue("workspace")
	_, err := db.Exec(r,
		`delete from connections c
		 where c.workspace_id = cast(? as uuid) and c.provider = 'github'
		   and exists (
		     select 1 from workspaces w
		     where w.id = c.workspace_id and w.owner_id = cast(? as uuid)
		   )`,
		workspaceID, backendauth.UserID(r),
	)
	if err != nil {
		return web.Fail(err)
	}
	return api.OK()
}

func Install(r *web.Request) *web.Response {
	workspaceID := r.URL.Query().Get("workspace")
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
	client := services.From(r).GitHub
	if !client.Configured() {
		return back("not-configured")
	}
	state, err := signInstallState(client.Config.ClientSecret, installState{
		Workspace: workspaceID,
		User:      user.ID,
		Origin:    strings.TrimRight(services.From(r).SiteURL, "/"),
		Expires:   time.Now().Add(30 * time.Minute).Unix(),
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
	client := services.From(r).GitHub
	rawState := r.URL.Query().Get("state")
	if rawState == "" {
		if cookie, err := r.Cookie(installCookie); err == nil {
			rawState = cookie.Value
		}
	}
	state, ok := verifyInstallState(client.Config.ClientSecret, rawState)
	if !ok {
		return web.Text("GitHub 连接链接已过期，请从设置中重新开始。").WithStatus(http.StatusBadRequest)
	}
	back := func(status string) *web.Response {
		return web.Redirect(state.Origin + "/workspace/" + url.PathEscape(state.Workspace) + "?settings=connectors&github=" + status).
			WithoutCookie(installCookie)
	}
	if !client.Configured() {
		return back("not-configured")
	}
	if r.URL.Query().Get("error") != "" {
		return back("cancelled")
	}
	if r.URL.Query().Get("setup_action") == "request" {
		return back("requested")
	}
	code := r.URL.Query().Get("code")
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
	installationID := r.URL.Query().Get("installation_id")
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
	_, err = db.Exec(r,
		`insert into connections (workspace_id, provider, external_id, status, meta)
		 values (cast(? as uuid), 'github', ?, cast(? as connection_status), cast(? as jsonb))
		 on conflict (workspace_id, provider) do update
		 set external_id = excluded.external_id,
		     status = excluded.status,
		     meta = excluded.meta`,
		state.Workspace, strconv.FormatInt(installation.ID, 10), status, db.NewJSON(meta),
	)
	if err != nil {
		return back("failed")
	}
	return back("connected")
}

func Webhook(r *web.Request) *web.Response {
	client := services.From(r).GitHub
	payload, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
	if err != nil {
		return api.Error(http.StatusBadRequest, "无法读取 webhook。")
	}
	if !githubapp.ValidWebhookSignature(client.Config.WebhookSecret, payload, r.Header.Get("X-Hub-Signature-256")) {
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
		_, _ = db.Exec(r,
			`update connections set status = cast(? as connection_status)
			 where provider = 'github' and external_id = ?`,
			status, strconv.FormatInt(event.Installation.ID, 10),
		)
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

func verifyInstallState(secret, raw string) (installState, bool) {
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
	return state, state.Expires > time.Now().Unix()
}

func owned(r *web.Request, workspaceID, userID string) bool {
	rows, err := db.Select[int](r,
		`select 1 from workspaces where id = cast(? as uuid) and owner_id = cast(? as uuid)`,
		workspaceID, userID,
	)
	return err == nil && len(rows) > 0
}

func fallback(value any, defaultValue string) any {
	if value == nil || value == "" {
		return defaultValue
	}
	return value
}
