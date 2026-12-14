package services

import (
	"context"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/support/deepseek"
	"app/support/githubapp"
	"app/support/mailer"
	"app/support/messaging"
	"app/support/queue"
)

type Services struct {
	BackendAuthSecret  string
	DatabaseURL        string
	DeepSeek           *deepseek.Client
	Queue              *queue.Client
	Mailer             *mailer.Client
	SiteURL            string
	ChatPublicURL      string
	TelegramToken      string
	TelegramUsername   string
	TelegramWebhookID  string
	SlackClientID      string
	SlackClientSecret  string
	SlackSigningSecret string
	SlackEncryptionKey string
	Telegram           *messaging.TelegramClient
	Slack              *messaging.SlackClient
	GitHub             *githubapp.Client
	SearchURL          string
	SearchEngines      string
	SandboxEnabled     bool
	SandboxRoot        string
	ContainerBin       string
	SandboxNode        string
	SandboxPython      string
	SandboxGolang      string
	SandboxRust        string
	SandboxRuby        string
}

func New(env *config.Env, app *laravel.App) Services {
	secret := env.String("BACKEND_SHARED_SECRET", "")
	mailUser := env.String("SMTP_USER", "")
	mailFrom := env.String("EMAIL_FROM", mailUser)
	siteURL := strings.TrimRight(env.String("APP_URL", "http://localhost:8000"), "/")
	chatPublicURL := strings.TrimRight(env.String("CHAT_PUBLIC_URL", siteURL), "/")
	telegramToken := env.String("TELEGRAM_BOT_TOKEN", "")
	telegramUsername := strings.TrimPrefix(env.String("TELEGRAM_BOT_USERNAME", ""), "@")
	telegramWebhookID := env.String("TELEGRAM_WEBHOOK_SECRET_TOKEN", "")
	slackClientID := env.String("SLACK_CLIENT_ID", "")
	slackClientSecret := env.String("SLACK_CLIENT_SECRET", "")
	slackSigningSecret := env.String("SLACK_SIGNING_SECRET", "")
	slackEncryptionKey := env.String("SLACK_ENCRYPTION_KEY", "")
	return Services{
		BackendAuthSecret: secret,
		DatabaseURL:       env.String("DATABASE_URL", ""),
		DeepSeek: deepseek.New(
			env.String("DEEPSEEK_API_KEY", ""),
			env.String("DEEPSEEK_BASE_URL", ""),
		),
		Queue: queue.New(),
		Mailer: mailer.New(
			env.String("SMTP_HOST", ""),
			env.Int("SMTP_PORT", 587),
			mailUser,
			env.String("SMTP_PASS", ""),
			mailFrom,
		),
		SiteURL:            siteURL,
		ChatPublicURL:      chatPublicURL,
		TelegramToken:      telegramToken,
		TelegramUsername:   telegramUsername,
		TelegramWebhookID:  telegramWebhookID,
		SlackClientID:      slackClientID,
		SlackClientSecret:  slackClientSecret,
		SlackSigningSecret: slackSigningSecret,
		SlackEncryptionKey: slackEncryptionKey,
		Telegram:           messaging.NewTelegram(telegramToken),
		Slack:              messaging.NewSlack(slackClientID, slackClientSecret, slackSigningSecret, slackEncryptionKey),
		GitHub: githubapp.New(githubapp.Config{
			AppID:         env.String("GITHUB_APP_ID", ""),
			Slug:          env.String("GITHUB_APP_SLUG", ""),
			PrivateKey:    env.String("GITHUB_APP_PRIVATE_KEY", ""),
			ClientID:      env.String("GITHUB_CLIENT_ID", ""),
			ClientSecret:  env.String("GITHUB_CLIENT_SECRET", ""),
			WebhookSecret: env.String("GITHUB_WEBHOOK_SECRET", ""),
			APIURL:        env.String("GITHUB_API_URL", ""),
		}),
		SearchURL:      env.String("SEARXNG_URL", ""),
		SearchEngines:  env.String("SEARXNG_ENGINES", ""),
		SandboxEnabled: env.Bool("SANDBOX_ENABLED", false),
		SandboxRoot:    env.String("DOTTY_SANDBOX_ROOT", ""),
		ContainerBin:   env.String("CONTAINER_BIN", "docker"),
		SandboxNode:    env.String("SANDBOX_NODE_IMAGE", "dotty-sandbox-node:latest"),
		SandboxPython:  env.String("SANDBOX_PYTHON_IMAGE", "dotty-sandbox-python:latest"),
		SandboxGolang:  env.String("SANDBOX_GOLANG_IMAGE", "dotty-sandbox-golang:latest"),
		SandboxRust:    env.String("SANDBOX_RUST_IMAGE", "dotty-sandbox-rust:latest"),
		SandboxRuby:    env.String("SANDBOX_RUBY_IMAGE", "dotty-sandbox-ruby:latest"),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
