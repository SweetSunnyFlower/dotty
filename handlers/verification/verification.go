package verification

import (
	"errors"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"app/models"
	verifysupport "app/support/verification"
)

func Notice(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if user == nil {
		return web.Redirect("/login")
	}
	if user.HasVerifiedEmail() {
		return auth.RedirectIntended("/workspace")
	}
	return inertia.Render("Auth/VerifyEmail", inertia.Props{"email": user.Email})
}

func Resend(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if user == nil {
		return web.Redirect("/login")
	}
	if user.HasVerifiedEmail() {
		return auth.RedirectIntended("/workspace")
	}
	if err := verifysupport.Send(r, user); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "status", "验证邮件已重新发送，请查收（包括垃圾邮件）。")
	return web.Back()
}

func Verify(r *web.Request) *web.Response {
	_, err := auth.VerifyEmail[models.User](r)
	switch {
	case errors.Is(err, urls.ErrExpired), errors.Is(err, urls.ErrInvalidSignature),
		errors.Is(err, auth.ErrInvalidVerificationLink):
		inertia.Flash(r, "status", "验证链接无效或已过期，请重新发送验证邮件。")
		return web.RedirectRoute("verification.notice")
	case err != nil:
		return web.Fail(err)
	}
	inertia.Flash(r, "status", "邮箱验证成功，可以开始使用办公室了。")
	return auth.RedirectIntended("/workspace")
}
