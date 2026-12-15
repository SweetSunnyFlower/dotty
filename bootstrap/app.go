package bootstrap

import (
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/jobs"
	"app/listeners"
	"app/models"
	"app/resources"
	"app/routes"
	"app/services"
	"app/support/mailer"
	"app/support/prommetrics"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Web:      routes.Web,
			API:      routes.API,
			Channels: routes.Channels,
			Health:   "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Global.Append(prommetrics.Observe{})
			m.Web.Append(auth.Session[models.User]{})

			m.Web.Append(inertia.Middleware{
				Share:     shareProps,
				ErrorPage: "Error",
			})
		},
		Views: resources.Views,

		Drivers:    []db.Driver{postgres.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,

		Commands:  commands.All,
		Schedule:  commands.Schedule,
		Listeners: listeners.All,
		Jobs:      jobs.All,

		Services: laravel.BuildServices(services.New),
		Register: registerMailers,
		Users: []laravel.UserProvider{
			laravel.Users[models.User](models.Users{}),
		},
	}
}

func shareProps(r *web.Request) (inertia.Props, error) {
	user := models.CurrentUser(r)
	if user == nil {
		return inertia.Props{}, nil
	}
	return inertia.Props{
		"auth": map[string]any{
			"user": map[string]any{"id": user.ID, "name": user.Name, "email": user.Email},
		},
	}, nil
}

func registerMailers(app *laravel.Registrar) error {
	env := app.Env()
	cfg := app.Config()
	port := env.Int("MAIL_PORT", 587)
	pass := strings.TrimSpace(env.String("MAIL_PASSWORD", ""))
	from := strings.TrimSpace(cfg.Mail.FromAddress)
	qqUser := strings.TrimSpace(env.String("MAIL_USERNAME", ""))
	if qqUser == "" {
		qqUser = from
	}
	app.Mailer("qq", &mailer.SMTP{Host: "smtp.qq.com", Port: port, User: qqUser, Pass: pass})
	user := strings.TrimSpace(env.String("MAIL_USERNAME", ""))
	if user == "" && pass != "" {
		user = from
	}
	generic := &mailer.SMTP{
		Host: strings.TrimSpace(env.String("MAIL_HOST", "")),
		Port: port,
		User: user,
		Pass: pass,
	}
	app.Mailer("email", generic)
	app.Mailer("smtp", generic)
	return nil
}
