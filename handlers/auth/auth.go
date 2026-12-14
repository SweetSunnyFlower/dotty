package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/support/api"
	"app/support/authhash"
)

type credentials struct {
	Name            string `json:"name"`
	Email           string `json:"email"`
	Password        string `json:"password"`
	ConfirmPassword string `json:"confirmPassword"`
	Next            string `json:"next"`
}

type emailInput struct {
	Email string `json:"email"`
}

func Options(r *web.Request) *web.Response {
	if models.CurrentUser(r) != nil {
		return web.Redirect("/workspace")
	}
	return inertia.Render("Auth/Login", inertia.Props{
		"next":        safeNext(r.URL.Query().Get("next")),
		"error":       r.URL.Query().Get("error"),
		"envReady":    true,
		"signupReady": services.From(r).Mailer.Configured(),
	})
}

func Login(r *web.Request) *web.Response {
	var input credentials
	if err := r.BindInto(&input); err != nil {
		return api.Error(http.StatusBadRequest, "登录信息格式不正确。")
	}
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	if input.Email == "" || input.Password == "" {
		return api.Error(http.StatusUnprocessableEntity, "请填写邮箱和密码。")
	}
	provider := models.Users{}
	user, err := provider.FindForLogin(r, input.Email)
	if err != nil {
		return web.Fail(err)
	}
	if user == nil || user.Password == "" || !authhash.Verify(user.Password, input.Password) {
		return api.Error(http.StatusUnauthorized, "邮箱或密码不正确。")
	}
	if !user.EmailVerified {
		if services.From(r).Mailer.Configured() {
			_ = sendVerification(r, user.Email, user.Name)
		}
		return web.JSON(map[string]any{
			"ok":               false,
			"error":            "邮箱尚未验证。验证邮件已发送，请查收（包括垃圾邮件）。",
			"verificationSent": services.From(r).Mailer.Configured(),
		}).WithStatus(http.StatusForbidden)
	}
	if err := auth.Login(r, user, false); err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"ok": true, "next": safeNext(input.Next)})
}

func Register(r *web.Request) *web.Response {
	var input credentials
	if err := r.BindInto(&input); err != nil {
		return api.Error(http.StatusBadRequest, "注册信息格式不正确。")
	}
	input.Name = strings.Join(strings.Fields(strings.TrimSpace(input.Name)), " ")
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	if input.Name == "" {
		input.Name = strings.Split(input.Email, "@")[0]
	}
	if !validEmail(input.Email) {
		return api.Error(http.StatusUnprocessableEntity, "邮箱格式不正确。")
	}
	if utf8.RuneCountInString(input.Name) > 80 {
		return api.Error(http.StatusUnprocessableEntity, "名称不能超过 80 个字符。")
	}
	if utf8.RuneCountInString(input.Password) < 8 || utf8.RuneCountInString(input.Password) > 128 {
		return api.Error(http.StatusUnprocessableEntity, "密码需要 8 到 128 个字符。")
	}
	if input.Password != input.ConfirmPassword {
		return api.Error(http.StatusUnprocessableEntity, "两次输入的密码不一致。")
	}
	provider := models.Users{}
	existing, err := provider.FindForLogin(r, input.Email)
	if err != nil {
		return web.Fail(err)
	}
	if existing != nil {
		return api.Error(http.StatusConflict, "该邮箱已经注册，请直接登录。")
	}
	hash, err := authhash.Hash(input.Password)
	if err != nil {
		return web.Fail(err)
	}

	err = db.Transaction(r, func(ctx context.Context) error {
		id, err := db.SelectOne[string](ctx,
			`insert into public."user" (name, email, email_verified)
			 values (?, ?, false) returning id::text`,
			input.Name, input.Email,
		)
		if err != nil {
			return err
		}
		_, err = db.Exec(ctx,
			`insert into public.account (account_id, provider_id, user_id, password)
			 values (?, 'credential', cast(? as uuid), ?)`,
			id, id, hash,
		)
		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	if err := sendVerification(r, input.Email, input.Name); err != nil {
		return api.Error(http.StatusServiceUnavailable, "账户已创建，但验证邮件发送失败，请检查 SMTP 配置后重发。")
	}
	return web.JSON(map[string]any{
		"ok": true, "verificationSent": true, "email": input.Email,
	})
}

func Resend(r *web.Request) *web.Response {
	var input emailInput
	if err := r.BindInto(&input); err != nil {
		return api.Error(http.StatusBadRequest, "邮箱格式不正确。")
	}
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	user, err := (models.Users{}).FindForLogin(r, input.Email)
	if err != nil {
		return web.Fail(err)
	}
	if user != nil && !user.EmailVerified {
		if err := sendVerification(r, user.Email, user.Name); err != nil {
			return api.Error(http.StatusServiceUnavailable, "验证邮件发送失败，请稍后重试。")
		}
	}
	return web.JSON(map[string]any{"ok": true})
}

func Verify(r *web.Request) *web.Response {
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if token == "" {
		return web.Redirect("/login?error=" + url.QueryEscape("验证链接无效或已过期。"))
	}
	tokenHash := hashToken(token)
	rows, err := db.Select[struct {
		Email string `db:"email"`
	}](r,
		`select substring(v.identifier from 14) as email
		 from public.verification v
		 join public."user" u on lower(u.email) = substring(v.identifier from 14)
		 where v.identifier like 'email-verify:%' and v.value = ? and v.expires_at > ?
		 limit 1`,
		tokenHash, date.Now(r),
	)
	if err != nil {
		return web.Fail(err)
	}
	if len(rows) == 0 {
		return web.Redirect("/login?error=" + url.QueryEscape("验证链接无效或已过期。"))
	}
	email := strings.ToLower(rows[0].Email)
	err = db.Transaction(r, func(ctx context.Context) error {
		if _, err := db.Exec(ctx,
			`update public."user" set email_verified = true, updated_at = ? where lower(email) = ?`,
			date.Now(ctx), email,
		); err != nil {
			return err
		}
		_, err := db.Exec(ctx,
			`delete from public.verification where identifier = ?`,
			"email-verify:"+email,
		)
		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	user, err := (models.Users{}).FindForLogin(r, email)
	if err != nil || user == nil {
		return web.Redirect("/login?error=" + url.QueryEscape("账户不存在。"))
	}
	if err := auth.Login(r, user, false); err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/workspace")
}

func Logout(r *web.Request) *web.Response {
	if err := auth.Logout(r); err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/login")
}

func sendVerification(ctx context.Context, email, name string) error {
	mailClient := services.From(ctx).Mailer
	if !mailClient.Configured() {
		return ErrSMTPNotConfigured
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	identifier := "email-verify:" + strings.ToLower(strings.TrimSpace(email))
	_, _ = db.Exec(ctx, `delete from public.verification where identifier = ?`, identifier)
	_, err := db.Exec(ctx,
		`insert into public.verification (identifier, value, expires_at)
		 values (?, ?, ?)`,
		identifier, hashToken(token), date.Now(ctx).Add(time.Hour),
	)
	if err != nil {
		return err
	}
	link := strings.TrimRight(services.From(ctx).SiteURL, "/") + "/auth/verify?token=" + url.QueryEscape(token)
	return mailClient.SendVerification(ctx, email, name, link)
}

var ErrSMTPNotConfigured = &simpleError{"SMTP 尚未配置"}

type simpleError struct{ message string }

func (e *simpleError) Error() string { return e.message }

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func validEmail(email string) bool {
	if email == "" || strings.ContainsAny(email, "\r\n") {
		return false
	}
	address, err := mail.ParseAddress(email)
	return err == nil && strings.EqualFold(address.Address, email)
}

func safeNext(next string) string {
	next = strings.TrimSpace(next)
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\r\n") {
		return "/workspace"
	}
	return next
}
