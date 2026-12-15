package actions

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	"app/support/githubapp"
)

var ErrGitHubAppNotConfigured = errors.New("尚未配置 GitHub App")

type GitHubAppInput struct {
	AppID         string `json:"appId"`
	Slug          string `json:"slug"`
	PrivateKey    string `json:"privateKey"`
	ClientID      string `json:"clientId"`
	ClientSecret  string `json:"clientSecret"`
	WebhookSecret string `json:"webhookSecret"`
}

func (f *GitHubAppInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.AppID, rule.Required, rule.Max(64)).Label("App ID"),
		rule.Field(&f.Slug, rule.Required, rule.Max(100)).Label("App slug"),
		rule.Field(&f.PrivateKey, rule.Max(32768)).Label("私钥"),
		rule.Field(&f.ClientID, rule.Required, rule.Max(255)).Label("Client ID"),
		rule.Field(&f.ClientSecret, rule.Max(1024)).Label("Client Secret"),
		rule.Field(&f.WebhookSecret, rule.Max(1024)).Label("Webhook Secret"),
	)
}

type GitHubAppInfo struct {
	Configured       bool   `json:"configured"`
	AppID            string `json:"appId"`
	Slug             string `json:"slug"`
	ClientID         string `json:"clientId"`
	HasPrivateKey    bool   `json:"hasPrivateKey"`
	HasClientSecret  bool   `json:"hasClientSecret"`
	HasWebhookSecret bool   `json:"hasWebhookSecret"`
}

type githubAppConfigRow struct {
	AppID         string `db:"app_id"`
	Slug          string `db:"slug"`
	PrivateKey    string `db:"private_key"`
	ClientID      string `db:"client_id"`
	ClientSecret  string `db:"client_secret"`
	WebhookSecret string `db:"webhook_secret"`
}

type githubConnectionRow struct {
	ExternalID string                  `db:"external_id"`
	Meta       db.JSON[map[string]any] `db:"meta"`
	Status     string                  `db:"status"`
}

func GitHubAppState(ctx context.Context, workspaceID string) (GitHubAppInfo, error) {
	row, ok, err := loadGitHubAppConfig(ctx, workspaceID)
	if err != nil || !ok {
		return GitHubAppInfo{}, err
	}
	return GitHubAppInfo{
		Configured:       true,
		AppID:            row.AppID,
		Slug:             row.Slug,
		ClientID:         row.ClientID,
		HasPrivateKey:    row.PrivateKey != "",
		HasClientSecret:  row.ClientSecret != "",
		HasWebhookSecret: row.WebhookSecret != "",
	}, nil
}

func GitHubStatus(ctx context.Context, workspaceID, userID string) (map[string]any, error) {
	if _, ok, err := OwnedWorkspace(ctx, workspaceID, userID); err != nil {
		return nil, err
	} else if !ok {
		return nil, &db.NotFoundError{Table: "workspaces"}
	}
	app, err := GitHubAppState(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	rows, err := db.Table("connections").
		Select("external_id", "meta", "status").
		WhereEq("workspace_id", workspaceID).
		WhereEq("provider", "github").
		Limit(1).
		Get[githubConnectionRow](ctx)
	if err != nil {
		return nil, err
	}
	if !app.Configured || len(rows) == 0 {
		return map[string]any{"configured": app.Configured, "app": app, "link": nil}, nil
	}
	row := rows[0]
	var repos []string
	repoCount := 0
	if client, err := GitHubClient(ctx, workspaceID); err == nil && row.Status == "active" {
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
		"selection": githubFallback(meta["repository_selection"], "all"),
		"manageUrl": githubFallback(meta["html_url"], "https://github.com/settings/installations"),
		"status":    row.Status,
		"repos":     repoValue,
		"repoCount": countValue,
	}
	return map[string]any{"configured": app.Configured, "app": app, "link": link}, nil
}

func githubFallback(value any, defaultValue string) any {
	if value == nil || value == "" {
		return defaultValue
	}
	return value
}

func GitHubClient(ctx context.Context, workspaceID string) (*githubapp.Client, error) {
	row, ok, err := loadGitHubAppConfig(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrGitHubAppNotConfigured
	}
	return githubapp.New(githubapp.Config{
		AppID:         row.AppID,
		Slug:          row.Slug,
		PrivateKey:    row.PrivateKey,
		ClientID:      row.ClientID,
		ClientSecret:  row.ClientSecret,
		WebhookSecret: row.WebhookSecret,
	}), nil
}

func SaveGitHubApp(ctx context.Context, workspaceID, userID string, input GitHubAppInput) error {
	if _, ok, err := ownedWorkspaceName(ctx, workspaceID, userID); err != nil {
		return err
	} else if !ok {
		return userError(http.StatusNotFound, "工作空间不存在。")
	}
	existing, hasExisting, err := loadGitHubAppConfig(ctx, workspaceID)
	if err != nil {
		return err
	}
	input.AppID = strings.TrimSpace(input.AppID)
	input.Slug = strings.TrimSpace(input.Slug)
	input.PrivateKey = strings.TrimSpace(input.PrivateKey)
	input.ClientID = strings.TrimSpace(input.ClientID)
	input.ClientSecret = strings.TrimSpace(input.ClientSecret)
	input.WebhookSecret = strings.TrimSpace(input.WebhookSecret)
	if hasExisting {
		if input.PrivateKey == "" {
			input.PrivateKey = existing.PrivateKey
		}
		if input.ClientSecret == "" {
			input.ClientSecret = existing.ClientSecret
		}
		if input.WebhookSecret == "" {
			input.WebhookSecret = existing.WebhookSecret
		}
	}
	if len(input.AppID) > 64 || len(input.Slug) > 100 || len(input.PrivateKey) > 32768 || len(input.ClientID) > 255 || len(input.ClientSecret) > 1024 || len(input.WebhookSecret) > 1024 {
		return userError(http.StatusUnprocessableEntity, "GitHub App 配置内容过长。")
	}
	config := githubapp.Config{
		AppID:         input.AppID,
		Slug:          input.Slug,
		PrivateKey:    input.PrivateKey,
		ClientID:      input.ClientID,
		ClientSecret:  input.ClientSecret,
		WebhookSecret: input.WebhookSecret,
	}
	if err := githubapp.ValidateConfig(config); err != nil {
		return userError(http.StatusUnprocessableEntity, err.Error())
	}
	err = db.Transaction(ctx, func(txCtx context.Context) error {
		if hasExisting && existing.AppID != config.AppID {
			if _, err := db.Table("connections").WhereEq("workspace_id", workspaceID).WhereEq("provider", "github").Delete(txCtx); err != nil {
				return err
			}
		}
		now := date.Now(txCtx)
		_, err := db.Table("github_app_configs").Upsert(txCtx, []db.Values{{
			"workspace_id": workspaceID, "app_id": config.AppID, "slug": config.Slug,
			"private_key": config.PrivateKey, "client_id": config.ClientID,
			"client_secret": config.ClientSecret, "webhook_secret": config.WebhookSecret,
			"updated_at": now,
		}}, []string{"workspace_id"}, []string{
			"app_id", "slug", "private_key", "client_id", "client_secret", "webhook_secret", "updated_at",
		})
		return err
	})
	return err
}

func DeleteGitHubApp(ctx context.Context, workspaceID, userID string) error {
	if _, ok, err := ownedWorkspaceName(ctx, workspaceID, userID); err != nil {
		return err
	} else if !ok {
		return userError(http.StatusNotFound, "工作空间不存在。")
	}
	return db.Transaction(ctx, func(txCtx context.Context) error {
		if _, err := db.Table("connections").WhereEq("workspace_id", workspaceID).WhereEq("provider", "github").Delete(txCtx); err != nil {
			return err
		}
		_, err := db.Table("github_app_configs").WhereEq("workspace_id", workspaceID).Delete(txCtx)
		return err
	})
}

func VerifyGitHubWebhook(ctx context.Context, payload []byte, signature string) (bool, error) {
	rows, err := db.Table("github_app_configs").
		Select("app_id", "slug", "private_key", "client_id", "client_secret", "webhook_secret").
		Get[githubAppConfigRow](ctx)
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		if githubapp.ValidWebhookSignature(row.WebhookSecret, payload, signature) {
			return true, nil
		}
	}
	return false, nil
}

func loadGitHubAppConfig(ctx context.Context, workspaceID string) (githubAppConfigRow, bool, error) {
	if _, err := uuid.Parse(workspaceID); err != nil {
		return githubAppConfigRow{}, false, nil
	}
	row, err := db.Table("github_app_configs").
		Select("app_id", "slug", "private_key", "client_id", "client_secret", "webhook_secret").
		WhereEq("workspace_id", workspaceID).
		First[githubAppConfigRow](ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return githubAppConfigRow{}, false, nil
		}
		return githubAppConfigRow{}, false, err
	}
	return row, true, nil
}
