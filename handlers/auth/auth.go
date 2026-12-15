package auth

import (
	"context"
	"net/http"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/support/api"
	"app/support/authhash"
	verifysupport "app/support/verification"
)

type loginInput struct {
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
	Next     string `json:"next"`
}

func (f *loginInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email).Label("邮箱"),
		rule.Field(&f.Password, rule.Required).Label("密码"),
	)
}

type registerInput struct {
	Name            string `json:"name"`
	Email           string `json:"email" transform:"lowercase"`
	Password        string `json:"password"`
	ConfirmPassword string `json:"confirmPassword"`
}

func (f *registerInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Max(80)).Label("名称"),
		rule.Field(&f.Email, rule.Required, rule.Email).Label("邮箱"),
		rule.Field(&f.Password, rule.Required, rule.Min(8), rule.Max(128), hash.Password).Label("密码"),
		rule.Field(&f.ConfirmPassword, rule.Same(&f.Password)).Label("确认密码"),
	)
}

type optionsQuery struct {
	Next  string `json:"next"`
	Error string `json:"error"`
}

func Options(r *web.Request) *web.Response {
	query, err := r.Query[optionsQuery]()
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Auth/Login", inertia.Props{
		"next":        safeNext(query.Next),
		"error":       query.Error,
		"envReady":    true,
		"signupReady": mailReady(r),
	})
}

func Login(r *web.Request) *web.Response {
	input, err := r.Validate[loginInput]()
	if err != nil {
		return web.Fail(err)
	}
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	provider := models.Users{}
	user, err := auth.Validate[models.User](r, input.Email, input.Password)
	if err != nil {
		return web.Fail(err)
	}
	if user == nil {
		legacy, err := provider.FindForLogin(r, input.Email)
		if err != nil {
			return web.Fail(err)
		}
		if legacy == nil || !authhash.Verify(legacy.Password, input.Password) {
			return api.RequestError(r, http.StatusUnauthorized, "邮箱或密码不正确。", "password")
		}
		if hashed, err := hash.Make(r, input.Password); err == nil {
			if err := provider.UpdatePassword(r, legacy, hashed); err != nil {
				return web.Fail(err)
			}
		}
		user = legacy
	}
	if err := auth.Login(r, user, false); err != nil {
		return web.Fail(err)
	}
	next := safeNext(input.Next)
	if r.ExpectsJSON() {
		return web.JSON(map[string]any{"ok": true, "next": next})
	}
	return auth.RedirectIntended(next)
}

func Register(r *web.Request) *web.Response {
	input, err := r.Validate[registerInput]()
	if err != nil {
		return web.Fail(err)
	}
	input.Name = strings.Join(strings.Fields(strings.TrimSpace(input.Name)), " ")
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	if input.Name == "" {
		input.Name = strings.Split(input.Email, "@")[0]
	}
	provider := models.Users{}
	existing, err := provider.FindForLogin(r, input.Email)
	if err != nil {
		return web.Fail(err)
	}
	if existing != nil {
		return api.RequestError(r, http.StatusConflict, "该邮箱已经注册，请直接登录。", "email")
	}
	hashed, err := hash.Make(r, input.Password)
	if err != nil {
		return web.Fail(err)
	}

	user := models.User{Name: input.Name, Email: input.Email, Password: hashed}
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := model.Create(ctx, &user); err != nil {
			return err
		}
		return model.Create(ctx, &models.Account{
			AccountID: user.ID, ProviderID: "credential", UserID: user.ID, Password: &hashed,
		})
	})
	if err != nil {
		return web.Fail(err)
	}
	if err := verifysupport.Send(r, &user); err != nil {
		return api.RequestError(r, http.StatusServiceUnavailable, "账户已创建，但验证邮件发送失败，请检查 MAIL_* 配置后重试。", "email")
	}
	if err := auth.Login(r, &user, false); err != nil {
		return web.Fail(err)
	}
	if r.ExpectsJSON() {
		return web.JSON(map[string]any{"ok": true, "verificationSent": true, "email": input.Email})
	}
	inertia.Flash(r, "status", "验证邮件已发送到你的邮箱，请点击邮件中的链接完成验证。")
	return web.RedirectRoute("verification.notice")
}

func Logout(r *web.Request) *web.Response {
	if err := auth.Logout(r); err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("login")
}

func mailReady(ctx context.Context) bool {
	cfg := config.From(ctx).Mail
	switch cfg.Mailer {
	case "resend":
		return strings.TrimSpace(cfg.Resend.Key) != ""
	case "qq", "email", "smtp", "log", "ses", "failover":
		return true
	default:
		return cfg.Mailer != ""
	}
}

func safeNext(next string) string {
	next = strings.TrimSpace(next)
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\r\n") {
		return "/workspace"
	}
	return next
}
