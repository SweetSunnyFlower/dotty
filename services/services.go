package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/httpclient"

	"app/support/deepseek"
	"app/support/messaging"
	"app/support/publicweb"
)

type Services struct {
	BackendAuthSecret string
	DeepSeek          *deepseek.Client
	SiteURL           string
	Channels          *messaging.WebhookClient
	SearchURL         string
	SearchEngines     string
	PublicHTTP        *httpclient.Client
	SandboxEnabled    bool
	SandboxRoot       string
	ContainerBin      string
	SandboxImage      string
}

func New(env *config.Env, app *laravel.App) Services {
	secret := env.String("BACKEND_SHARED_SECRET", "")
	siteURL := app.Config().App.URL
	return Services{
		BackendAuthSecret: secret,
		DeepSeek: deepseek.New(
			env.String("DEEPSEEK_API_KEY", ""),
			env.String("DEEPSEEK_BASE_URL", ""),
		),
		SiteURL:        siteURL,
		Channels:       messaging.NewWebhookClient(),
		SearchURL:      env.String("SEARXNG_URL", ""),
		SearchEngines:  env.String("SEARXNG_ENGINES", ""),
		PublicHTTP:     publicweb.Client(),
		SandboxEnabled: env.Bool("SANDBOX_ENABLED", false),
		SandboxRoot:    env.String("DOTTY_SANDBOX_ROOT", ""),
		ContainerBin:   env.String("CONTAINER_BIN", "docker"),
		SandboxImage:   env.String("SANDBOX_IMAGE", "localhost/dotty-sandbox:latest"),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
